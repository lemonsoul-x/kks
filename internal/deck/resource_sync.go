package deck

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"

	"kks/internal/k8s"
)

func (a *app) startResourceWatch() {
	ctx, cancel := context.WithCancel(context.Background())
	a.watchCancel = cancel
	win := a.win
	go a.monitorHealth(ctx)
	go k8s.WatchResources(ctx, a.client, func(batch k8s.ResourceChanges) {
		if batch.Events != nil {
			sortEvents(batch.Events)
		}
		win.Update(func() {
			// 切换集群时，主线程队列里可能还有旧集群的回调。
			if ctx.Err() == nil {
				a.applyChanges(batch)
			}
		})
	})
}

func (a *app) stopResourceWatch() {
	if a.watchCancel != nil {
		a.watchCancel()
		a.watchCancel = nil
	}
}

func sortEvents(events []corev1.Event) {
	if len(events) < 2 {
		return
	}
	// 比较时只搬动时间与下标。同一时间按输入顺序排列。
	type eventIndex struct {
		at     time.Time
		source int
	}
	order := make([]eventIndex, len(events))
	for i := range events {
		order[i] = eventIndex{eventTime(events[i]), i}
	}
	slices.SortFunc(order, func(x, y eventIndex) int {
		if n := y.at.Compare(x.at); n != 0 {
			return n
		}
		return cmp.Compare(x.source, y.source)
	})
	// 按置换环原地移动事件。完成一个位置后将其来源改为自身，避免重复处理。
	for i := range order {
		if order[i].source == i {
			continue
		}
		saved := events[i]
		dest := i
		for order[dest].source != i {
			src := order[dest].source
			events[dest] = events[src]
			order[dest].source = dest
			dest = src
		}
		events[dest] = saved
		order[dest].source = dest
	}
}

// 手动刷新还会等待指标采样，期间已收到更新的资源沿用最新快照。
type resourceVersions struct{ pods, nodes, events, namespaces, deployments uint64 }

func (a *app) mergeWatched(data *resources, before resourceVersions) {
	v := a.versions
	if v.pods != before.pods {
		data.pods = a.pods
		data.podHistory = a.podHistory
	}
	if v.nodes != before.nodes {
		data.nodes = a.nodes
	}
	if v.events != before.events {
		data.events = a.events
	}
	if v.namespaces != before.namespaces {
		data.namespaces = a.namespaces
	}
	if v.deployments != before.deployments {
		data.deployments = a.deployments
	}
}

func (a *app) applyChanges(b k8s.ResourceChanges) {
	diff := a.mergeDelta(&b)
	next := a.resources
	if b.Pods != nil {
		next.pods = b.Pods
		next.podHistory = b.PodHistory
		a.versions.pods++
	}
	if b.Nodes != nil {
		next.nodes = b.Nodes
		a.versions.nodes++
	}
	if b.Events != nil {
		next.events = b.Events
		a.versions.events++
	}
	if b.Namespaces != nil {
		next.namespaces = b.Namespaces
		a.versions.namespaces++
	}
	if b.Deployments != nil {
		next.deployments = &appsv1.DeploymentList{Items: b.Deployments}
		a.versions.deployments++
	}
	// 单个资源恢复时，保留其他尚未同步成功的错误。
	var failed []string
	for _, name := range strings.Split(a.notifications.failed, "、") {
		if name == "Pod" && b.Pods == nil || name == "节点" && b.Nodes == nil || name == "事件" && b.Events == nil {
			failed = append(failed, name)
		}
	}
	before := a.resources
	a.updateHealthDiff(next, failed, false, diff)
	if diff != nil && sameBatch(before.pods, b.Pods) {
		before.pods = diff.before
	} else if diff != nil {
		// 数组更换后重新绑定所有行，不能保留上一数组的指针。
		b.Delta.Pods = nil
	}
	a.resourcesChanged(before, b)
}

// 同名重建后不能复用上一个 Pod 的日志、编辑状态和批量操作选区。
func (a *app) invalidatePodDetails(previous, pods []corev1.Pod) {
	logKey, _, _ := strings.Cut(a.logCache.key, "#")
	if logKey == "" && a.yamlCache.key == "" && !a.yamlEdit.active && len(a.podSel) == 0 && len(a.podUsage) == 0 {
		return
	}
	current := make(map[string]*corev1.Pod, len(pods))
	for i := range pods {
		current[podKey(&pods[i])] = &pods[i]
	}
	for i := range previous {
		old := &previous[i]
		key := podKey(old)
		p := current[key]
		replaced := p == nil || old.UID != p.UID
		if !replaced && a.yamlEdit.active && key == a.yamlEdit.key && old.ResourceVersion != p.ResourceVersion {
			a.yamlEdit.versionChanged()
		}
		if key == a.yamlCache.key && (replaced || old.ResourceVersion != p.ResourceVersion) {
			a.yamlCache = podDetailCache{}
		}
		if replaced {
			if a.mainView != nil {
				delete(a.mainView.podStatus, key)
			}
			delete(a.podSel, key)
			delete(a.podUsage, key)
			delete(a.trends, key)
			if key == logKey {
				a.logCache = podDetailCache{}
			}
			if key == a.yamlEdit.key {
				a.cancelPodYAMLEdit()
			}
		}
	}
}

// 每分钟校准健康数据，保留连接故障告警，也覆盖代理未及时转发事件的情况。
func (a *app) monitorHealth(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			a.win.Update(func() {
				if ctx.Err() != nil || a.refreshing {
					return
				}
				before, client, revision := a.versions, a.client, a.notifications.revision
				next := a.resources
				go func() {
					poll, cancel := context.WithTimeout(ctx, 5*time.Second)
					defer cancel()
					failed := next.loadLists(poll, client, false)
					a.win.Update(func() {
						if ctx.Err() != nil || revision != a.notifications.revision {
							return
						}
						a.mergeWatched(&next, before)
						previous := a.resources
						a.updateHealth(next, failed, false)
						a.resourcesChanged(previous, k8s.ResourceChanges{Pods: next.pods, Nodes: next.nodes, Events: next.events})
					})
				}()
			})
		}
	}
}
