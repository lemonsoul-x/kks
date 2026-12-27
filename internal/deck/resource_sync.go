package deck

import (
	"context"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"

	"kks/internal/domain"
	"kks/internal/k8s"
	"kks/internal/service"
)

func (a *app) startResourceWatch() {
	ctx, cancel := context.WithCancel(context.Background())
	a.watchCancel = cancel
	win := a.win
	go a.monitorHealth(ctx)
	go k8s.WatchResources(ctx, a.client, func(batch k8s.ResourceChanges) {
		if batch.Events != nil {
			domain.SortEvents(batch.Events)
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

func (a *app) mergeWatched(data *service.Snapshot, before service.Versions) {
	service.MergeWatched(data, a.Snapshot, a.versions, before)
}

func (a *app) applyChanges(b k8s.ResourceChanges) {
	next := service.ApplyChanges(a.Snapshot, &a.versions, b)
	// 单个资源恢复时，保留其他尚未同步成功的错误。
	var failed []string
	for _, name := range strings.Split(a.notifications.failed, "、") {
		if name == "Pod" && b.Pods == nil || name == "节点" && b.Nodes == nil || name == "事件" && b.Events == nil {
			failed = append(failed, name)
		}
	}
	a.updateHealth(next, failed, false)
}

// 同名重建后不能复用上一个 Pod 的日志、编辑状态和批量操作选区。
func (a *app) invalidatePodDetails(pods []corev1.Pod) {
	logKey, _, _ := strings.Cut(a.logCache.key, "#")
	if logKey == "" && a.yamlCache.key == "" && !a.yamlEdit.active && len(a.podSel) == 0 && len(a.podUsage) == 0 {
		return
	}
	current := make(map[string]*corev1.Pod, len(pods))
	for i := range pods {
		current[domain.PodKey(&pods[i])] = &pods[i]
	}
	for i := range a.Pods {
		old := &a.Pods[i]
		key := domain.PodKey(old)
		p := current[key]
		replaced := p == nil || old.UID != p.UID
		if key == a.yamlCache.key && (replaced || old.ResourceVersion != p.ResourceVersion) {
			a.yamlCache.clear()
		}
		if replaced {
			delete(a.podSel, key)
			delete(a.podUsage, key)
			delete(a.trends, key)
			if key == logKey {
				a.resetLogs()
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
				next := a.Snapshot
				go func() {
					poll, cancel := context.WithTimeout(ctx, 5*time.Second)
					defer cancel()
					failed := next.LoadHealth(poll, client)
					a.win.Update(func() {
						if ctx.Err() != nil || revision != a.notifications.revision {
							return
						}
						a.mergeWatched(&next, before)
						a.updateHealth(next, failed, false)
					})
				}()
			})
		}
	}
}
