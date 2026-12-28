package deck_test

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"kks/internal/domain"
	"kks/internal/k8s"
	"kks/internal/service"
	"kks/internal/ui/kit"

	"kks/internal/deck"
)

func TestResourceWatchMerge(t *testing.T) {
	a := deck.NewWindowApp()
	a.PodsLoaded = true
	a.SetNotificationMode(service.NotifyOff)
	a.Notifications.Failed = "Pod、节点"
	before := a.Versions
	pod := corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "default", UID: "1"}}
	a.ApplyChanges(k8s.ResourceChanges{Pods: []corev1.Pod{pod}})
	if len(a.Pods) != 1 || a.Notifications.Failed != "节点" {
		t.Fatal("关闭通知后应继续独立同步各类资源")
	}
	old := service.Snapshot{Nodes: []corev1.Node{{}}}
	a.MergeWatched(&old, before)
	if len(old.Pods) != 1 || len(old.Nodes) != 1 {
		t.Fatal("旧查询覆盖了监听结果或遗漏未变化的资源")
	}
	key := domain.PodKey(&pod)
	a.LogCache.Key = key + "#main"
	a.YAMLCache.Key = key
	a.YAMLEdit = deck.PodYAMLEditState{YAMLEditor: deck.YAMLEditor{Key: key, Active: true}}
	a.SetPodSel(&pod, true)
	pod.ResourceVersion = "2"
	a.ApplyChanges(k8s.ResourceChanges{Pods: []corev1.Pod{pod}})
	if !a.YAMLEdit.Active || a.YAMLCache.Key != "" {
		t.Fatal("状态变化应保留草稿并失效只读缓存")
	}
	pod.UID = "2"
	a.ApplyChanges(k8s.ResourceChanges{Pods: []corev1.Pod{pod}})
	if a.YAMLEdit.Active || a.LogCache.Key != "" || a.PodSelected(&pod) {
		t.Fatal("同名重建后仍保留旧 Pod 状态")
	}
	a.ApplyChanges(k8s.ResourceChanges{Pods: []corev1.Pod{}})
	if len(a.Pods) != 0 {
		t.Fatal("未清空列表")
	}
}

func TestResourceWatchClusterSwitch(t *testing.T) {
	a := deck.NewWindowApp()
	ctx, cancel := context.WithCancel(t.Context())
	a.WatchCancel = cancel
	a.SetNotificationMode(service.NotifyOff)
	if ctx.Err() != nil {
		t.Fatal("关闭通知中断了监听")
	}
	a.SetClient(newTestCluster("mock-cluster"), nil)
	if ctx.Err() == nil || a.WatchCancel != nil {
		t.Fatal("切换集群没有释放旧监听")
	}
}

func TestClusterSwitchClearsActions(t *testing.T) {
	a := newApp()
	a.BeginResourceYAMLEdit(nil, "Deployment", "default", "web", "kind: Deployment", nil)
	a.ResEdit.Draft = "旧草稿"
	a.ApplyModal = deck.ApplyYAMLModalState{Open: true, Draft: "旧清单"}
	a.ScaleModal.Open, a.GenericConfirm.Open, a.CreateNSModal.Open = true, true, true
	a.PodSel = map[string]struct{}{"default/web": {}}
	a.SetClient(newTestCluster("B"), nil)
	if a.ResEdit.Active || a.ResEdit.Draft != "" || a.ApplyModal.Open || a.ApplyModal.Draft != "" ||
		a.ScaleModal.Open || a.GenericConfirm.Open || a.CreateNSModal.Open || len(a.PodSel) != 0 {
		t.Fatal("切换集群后仍保留旧草稿、操作弹窗或选区")
	}
}

func TestRefreshKeepsPodDraft(t *testing.T) {
	a := newLoadedApp()
	key := domain.PodKey(&a.Pods[0])
	a.YAMLEdit = deck.PodYAMLEditState{YAMLEditor: deck.YAMLEditor{Active: true, Key: key, Draft: "未保存"}}
	for _, manual := range []bool{true, false} {
		a.RefreshResources(manual)
		if !a.YAMLEdit.Active || a.YAMLEdit.Draft != "未保存" {
			t.Fatalf("刷新丢失草稿，手动刷新=%v", manual)
		}
	}
}

func TestDetailReloadIgnoresOldResult(t *testing.T) {
	var cache deck.PodDetailCache
	queue := make(chan func(), 2)
	dispatch := func(fn func()) { queue <- fn }
	completed := 0
	done := func(error) { completed++ }
	key := "default/web"
	cache.Load(key, time.Second, dispatch, func(ctx context.Context) (string, error) {
		<-ctx.Done()
		return "", ctx.Err()
	}, done)
	if cache.Pending == nil || cache.Pending.Err() != nil {
		t.Fatal("请求阻塞了渲染")
	}
	cache.Clear()
	cache.Load(key, time.Second, nil, func(context.Context) (string, error) { return "新内容", nil }, done)
	select {
	case apply := <-queue:
		apply()
	case <-time.After(2 * time.Second):
		t.Fatal("旧请求没有结束")
	}
	if cache.Text != "新内容" || cache.Err != nil || cache.Pending != nil || completed != 1 {
		t.Fatal("旧请求覆盖了新缓存或重复触发回调")
	}
}

func TestDetailEventSeriesAge(t *testing.T) {
	a := deck.NewWindowApp()
	a.Events = []corev1.Event{{Series: &corev1.EventSeries{LastObservedTime: metav1.NewMicroTime(time.Now().Add(-90 * time.Second))}}}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { a.PodEventsPanel(c, &kit.LightPal, "", "") })
	}, 600, 300)
	tt.Frame()
	requireText(t, tt, "1分钟前")
}

func TestClusterTaskIgnoresPreviousClient(t *testing.T) {
	a := newApp()
	original := a.Client
	a.RunClusterTask(time.Second, func(ctx context.Context, client k8s.ClusterClient) func() {
		if _, ok := ctx.Deadline(); !ok || client != original {
			t.Fatal("请求未绑定原集群或缺少超时")
		}
		a.SetClient(newTestCluster("B"), nil)
		return func() { t.Fatal("切换集群后仍应用旧请求结果") }
	})
}
