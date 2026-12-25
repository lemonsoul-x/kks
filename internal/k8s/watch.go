package k8s

import (
	"context"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	apps "k8s.io/client-go/informers/apps/v1"
	core "k8s.io/client-go/informers/core/v1"
	"k8s.io/client-go/tools/cache"
)

// ResourceChanges 只包含发生变化的资源类型。nil 表示没变化，空切片表示已全部删除。
// 切片独立，嵌套字段与 Informer 共享，只能读取。
type ResourceChanges struct {
	Pods        []corev1.Pod
	PodHistory  map[types.UID][]string
	Nodes       []corev1.Node
	Events      []corev1.Event
	Namespaces  []corev1.Namespace
	Deployments []appsv1.Deployment
}

// 缓存无固定顺序，先按命名空间和名称排序，避免每次刷新都打乱列表。
func snapshot[T any](inf cache.SharedIndexInformer) []T {
	objects := inf.GetStore().List()
	slices.SortFunc(objects, func(x, y any) int {
		a, b := x.(metav1.Object), y.(metav1.Object)
		if n := strings.Compare(a.GetNamespace(), b.GetNamespace()); n != 0 {
			return n
		}
		return strings.Compare(a.GetName(), b.GetName())
	})
	out := make([]T, len(objects))
	for i, obj := range objects {
		out[i] = *obj.(*T)
	}
	return out
}

// WatchResources 为当前集群的每种资源建立一个独立的监听。
// client-go 负责版本续传和过期重建。Watch 被拒绝时，反射器退避后重新 List 并重试 Watch。
func WatchResources(ctx context.Context, client ClusterClient, publish func(ResourceChanges)) {
	c := client.Kubernetes()
	wake := make(chan struct{}, 1)
	var collect []func(*ResourceChanges)
	// 先记录每次实际观察到的变化，再合并绘制，避免丢失同一窗口内的中间状态。
	var historyMu sync.Mutex
	history := make(map[types.UID][]string)
	start := func(inf cache.SharedIndexInformer, read func(*ResourceChanges, cache.SharedIndexInformer)) {
		var dirty atomic.Bool
		mark := func() {
			if dirty.Swap(true) {
				return
			}
			select {
			case wake <- struct{}{}:
			default:
			}
		}
		collect = append(collect, func(batch *ResourceChanges) {
			if dirty.Swap(false) && inf.HasSynced() {
				read(batch, inf)
			}
		})
		inf.SetTransform(func(obj any) (any, error) {
			if meta, ok := obj.(metav1.Object); ok {
				meta.SetManagedFields(nil)
			}
			if node, ok := obj.(*corev1.Node); ok {
				node.Status.Images = nil
			}
			return obj, nil
		})
		inf.AddEventHandler(cache.ResourceEventHandlerFuncs{
			AddFunc: func(any) { mark() },
			UpdateFunc: func(old, next any) {
				if pod, ok := next.(*corev1.Pod); ok && pod.UID != "" && old.(*corev1.Pod).UID == pod.UID {
					from, to := PodStatusText(old.(*corev1.Pod)), PodStatusText(pod)
					if from != to {
						historyMu.Lock()
						steps := history[pod.UID]
						if len(steps) == 0 {
							steps = []string{from}
						}
						steps = append(steps, to)
						history[pod.UID] = steps[max(0, len(steps)-6):]
						historyMu.Unlock()
					}
				}
				rv := next.(metav1.Object).GetResourceVersion()
				if rv == "" || rv != old.(metav1.Object).GetResourceVersion() {
					mark()
				}
			},
			DeleteFunc: func(any) { mark() },
		})
		go inf.RunWithContext(ctx)
		// 首次同步的结果可能为空，此时不会收到任何新增事件。
		go func() {
			if cache.WaitForCacheSync(ctx.Done(), inf.HasSynced) {
				mark()
			}
		}()
	}
	start(core.NewPodInformer(c, "", 0, nil), func(b *ResourceChanges, i cache.SharedIndexInformer) {
		historyMu.Lock()
		defer historyMu.Unlock()
		b.Pods = snapshot[corev1.Pod](i)
		b.PodHistory = make(map[types.UID][]string, len(history))
		for j := range b.Pods {
			uid := b.Pods[j].UID
			if steps := history[uid]; len(steps) > 0 {
				b.PodHistory[uid] = steps
			}
		}
		history = maps.Clone(b.PodHistory)
	})
	start(core.NewNodeInformer(c, 0, nil), func(b *ResourceChanges, i cache.SharedIndexInformer) { b.Nodes = snapshot[corev1.Node](i) })
	start(core.NewEventInformer(c, "", 0, nil), func(b *ResourceChanges, i cache.SharedIndexInformer) { b.Events = snapshot[corev1.Event](i) })
	start(core.NewNamespaceInformer(c, 0, nil), func(b *ResourceChanges, i cache.SharedIndexInformer) { b.Namespaces = snapshot[corev1.Namespace](i) })
	start(apps.NewDeploymentInformer(c, "", 0, nil), func(b *ResourceChanges, i cache.SharedIndexInformer) { b.Deployments = snapshot[appsv1.Deployment](i) })
	for {
		select {
		case <-ctx.Done():
			return
		case <-wake:
		}
		// 固定时间窗口，持续扩缩容也不会无限延后发布。
		select {
		case <-ctx.Done():
			return
		case <-time.After(250 * time.Millisecond):
		}
		var batch ResourceChanges
		for _, f := range collect {
			f(&batch)
		}
		if batch.Pods != nil || batch.Nodes != nil || batch.Events != nil || batch.Namespaces != nil || batch.Deployments != nil {
			publish(batch)
		}
	}
}
