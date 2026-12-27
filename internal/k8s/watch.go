package k8s

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	apps "k8s.io/client-go/informers/apps/v1"
	core "k8s.io/client-go/informers/core/v1"
	"k8s.io/client-go/tools/cache"
)

// ResourceChanges 每种资源的首批是完整列表，随后使用 Delta。空列表表示清空。
// 切片独立，嵌套字段与 Informer 共享，只能读取。
type ResourceChanges struct {
	Delta       ResourceDelta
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

// Changes 中 nil 值表示删除。对象来自 Informer，只读，不能修改其嵌套字段。
type Changes[T any] map[string]*T
type ResourceDelta struct {
	Pods        Changes[corev1.Pod]
	Nodes       Changes[corev1.Node]
	Events      Changes[corev1.Event]
	Namespaces  Changes[corev1.Namespace]
	Deployments Changes[appsv1.Deployment]
}

func (d ResourceDelta) empty() bool {
	return len(d.Pods)+len(d.Nodes)+len(d.Events)+len(d.Namespaces)+len(d.Deployments) == 0
}

type watchQueue struct {
	wake    chan struct{}
	collect []func(*ResourceChanges)
}

// 每个监听器独立记录脏键。消费时从当前缓存重新取值，处理同一窗口内的删除重建和墓碑。
func watchType[T any](ctx context.Context, q *watchQueue, inf cache.SharedIndexInformer, fields func(*ResourceChanges) (*[]T, *Changes[T])) {
	var mu sync.Mutex
	pending := make(map[string]struct{})
	full := true
	dirty := false
	var history map[types.UID][]string
	if _, pods := any((*T)(nil)).(*corev1.Pod); pods {
		history = make(map[types.UID][]string)
	}
	signal := func() {
		if dirty {
			return
		}
		dirty = true
		select {
		case q.wake <- struct{}{}:
		default:
		}
	}
	mark := func(old, obj any, deleted bool) {
		key, err := cache.DeletionHandlingMetaNamespaceKeyFunc(obj)
		mu.Lock()
		defer mu.Unlock()
		if err != nil {
			full = true
			signal()
			return
		}
		if deleted {
			if tomb, ok := obj.(cache.DeletedFinalStateUnknown); ok {
				obj = tomb.Obj
			}
			if p, ok := obj.(*corev1.Pod); ok {
				delete(history, p.UID)
			}
		} else if prev, ok := old.(*corev1.Pod); ok {
			pod := obj.(*corev1.Pod)
			if prev.UID != pod.UID {
				delete(history, prev.UID)
			} else if pod.UID != "" {
				from, to := PodStatusText(prev), PodStatusText(pod)
				if from != to {
					steps := history[pod.UID]
					if len(steps) == 0 {
						steps = []string{from}
					}
					steps = append(steps, to)
					history[pod.UID] = steps[max(0, len(steps)-6):]
				}
			}
		}
		if !full {
			pending[key] = struct{}{}
		}
		signal()
	}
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
		AddFunc: func(obj any) { mark(nil, obj, false) },
		UpdateFunc: func(old, next any) {
			a, b := old.(metav1.Object), next.(metav1.Object)
			if b.GetResourceVersion() == "" || a.GetResourceVersion() != b.GetResourceVersion() || a.GetUID() != b.GetUID() {
				mark(old, next, false)
			}
		},
		DeleteFunc: func(obj any) { mark(nil, obj, true) },
	})
	q.collect = append(q.collect, func(batch *ResourceChanges) {
		mu.Lock()
		if !dirty || !inf.HasSynced() {
			dirty = false
			mu.Unlock()
			return
		}
		keys, reset := pending, full
		pending = make(map[string]struct{})
		dirty, full = false, false
		mu.Unlock()
		list, delta := fields(batch)
		if !reset {
			edits := make(Changes[T], len(keys))
			for key := range keys {
				obj, ok, err := inf.GetStore().GetByKey(key)
				if err != nil {
					reset = true
					break
				}
				if ok {
					edits[key] = obj.(*T)
				} else {
					edits[key] = nil
				}
			}
			if !reset && len(edits) > 0 {
				*delta = edits
			}
		}
		if reset {
			*list = snapshot[T](inf)
		}
		if history == nil || (batch.Pods == nil && batch.Delta.Pods == nil) {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		batch.PodHistory = make(map[types.UID][]string)
		add := func(p *corev1.Pod) {
			if p != nil && len(history[p.UID]) > 0 {
				batch.PodHistory[p.UID] = slices.Clone(history[p.UID])
			}
		}
		for i := range batch.Pods {
			add(&batch.Pods[i])
		}
		for _, p := range batch.Delta.Pods {
			add(p)
		}
	})
	go inf.RunWithContext(ctx)
	go func() {
		if cache.WaitForCacheSync(ctx.Done(), inf.HasSynced) {
			mu.Lock()
			signal()
			mu.Unlock()
		}
	}()
}

// WatchResources 由 client-go 处理断线续传和重新列举。首次空列表也会发布。
func WatchResources(ctx context.Context, client ClusterClient, publish func(ResourceChanges)) {
	c := client.Kubernetes()
	q := &watchQueue{wake: make(chan struct{}, 1)}
	watchType(ctx, q, core.NewPodInformer(c, "", 0, nil), func(b *ResourceChanges) (*[]corev1.Pod, *Changes[corev1.Pod]) { return &b.Pods, &b.Delta.Pods })
	watchType(ctx, q, core.NewNodeInformer(c, 0, nil), func(b *ResourceChanges) (*[]corev1.Node, *Changes[corev1.Node]) { return &b.Nodes, &b.Delta.Nodes })
	watchType(ctx, q, core.NewEventInformer(c, "", 0, nil), func(b *ResourceChanges) (*[]corev1.Event, *Changes[corev1.Event]) { return &b.Events, &b.Delta.Events })
	watchType(ctx, q, core.NewNamespaceInformer(c, 0, nil), func(b *ResourceChanges) (*[]corev1.Namespace, *Changes[corev1.Namespace]) {
		return &b.Namespaces, &b.Delta.Namespaces
	})
	watchType(ctx, q, apps.NewDeploymentInformer(c, "", 0, nil), func(b *ResourceChanges) (*[]appsv1.Deployment, *Changes[appsv1.Deployment]) {
		return &b.Deployments, &b.Delta.Deployments
	})

	for {
		select {
		case <-ctx.Done():
			return
		case <-q.wake:
		}
		// 固定时间窗口，持续扩缩容也不会无限延后发布。
		select {
		case <-ctx.Done():
			return
		case <-time.After(250 * time.Millisecond):
		}
		var batch ResourceChanges
		for _, f := range q.collect {
			f(&batch)
		}
		if !batch.Delta.empty() || batch.Pods != nil || batch.Nodes != nil || batch.Events != nil || batch.Namespaces != nil || batch.Deployments != nil {
			publish(batch)
		}
	}
}
