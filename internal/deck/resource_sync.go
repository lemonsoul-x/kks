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

func (a *App) startResourceWatch() {
	ctx, cancel := context.WithCancel(context.Background())
	a.WatchCancel = cancel
	win := a.win
	go a.monitorHealth(ctx)
	go k8s.WatchResources(ctx, a.Client, func(batch k8s.ResourceChanges) {
		if batch.Events != nil {
			domain.SortEvents(batch.Events)
		}
		win.Update(func() {
			// 切换集群时，主线程队列里可能还有旧集群的回调。
			if ctx.Err() == nil {
				a.ApplyChanges(batch)
			}
		})
	})
}

func (a *App) stopResourceWatch() {
	if a.WatchCancel != nil {
		a.WatchCancel()
		a.WatchCancel = nil
	}
}

func (a *App) MergeWatched(data *service.Snapshot, before service.Versions) {
	service.MergeWatched(data, a.Snapshot, a.Versions, before)
}

func (a *App) ApplyChanges(b k8s.ResourceChanges) {
	next := service.ApplyChanges(a.Snapshot, &a.Versions, b)
	// 单个资源恢复时，保留其他尚未同步成功的错误。
	var failed []string
	for _, name := range strings.Split(a.Notifications.Failed, "、") {
		if name == "Pod" && b.Pods == nil || name == "节点" && b.Nodes == nil || name == "事件" && b.Events == nil {
			failed = append(failed, name)
		}
	}
	a.UpdateHealth(next, failed, false)
}

// 同名重建后不能复用上一个 Pod 的日志、编辑状态和批量操作选区。
func (a *App) invalidatePodDetails(pods []corev1.Pod) {
	logKey, _, _ := strings.Cut(a.LogCache.Key, "#")
	if logKey == "" && a.YAMLCache.Key == "" && !a.YAMLEdit.Active && len(a.PodSel) == 0 && len(a.PodUsage) == 0 {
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
		if key == a.YAMLCache.Key && (replaced || old.ResourceVersion != p.ResourceVersion) {
			a.YAMLCache.Clear()
		}
		if replaced {
			delete(a.PodSel, key)
			delete(a.PodUsage, key)
			delete(a.Trends, key)
			if key == logKey {
				a.resetLogs()
			}
			if key == a.YAMLEdit.Key {
				a.cancelPodYAMLEdit()
			}
		}
	}
}

// 每分钟校准健康数据，保留连接故障告警，也覆盖代理未及时转发事件的情况。
func (a *App) monitorHealth(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			a.win.Update(func() {
				if ctx.Err() != nil || a.Refreshing {
					return
				}
				before, client, revision := a.Versions, a.Client, a.Notifications.Revision
				next := a.Snapshot
				go func() {
					poll, cancel := context.WithTimeout(ctx, 5*time.Second)
					defer cancel()
					failed := next.LoadHealth(poll, client)
					a.win.Update(func() {
						if ctx.Err() != nil || revision != a.Notifications.Revision {
							return
						}
						a.MergeWatched(&next, before)
						a.UpdateHealth(next, failed, false)
					})
				}()
			})
		}
	}
}
