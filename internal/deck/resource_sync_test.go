package deck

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
)

func TestResourceWatchMerge(t *testing.T) {
	a := newWindowApp()
	a.PodsLoaded = true
	a.setNotificationMode(service.NotifyOff)
	a.notifications.failed = "Pod、节点"
	before := a.versions
	pod := corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "default", UID: "1"}}
	a.applyChanges(k8s.ResourceChanges{Pods: []corev1.Pod{pod}})
	if len(a.Pods) != 1 || a.notifications.failed != "节点" {
		t.Fatal("关闭通知后应继续独立同步各类资源")
	}
	old := service.Snapshot{Nodes: []corev1.Node{{}}}
	a.mergeWatched(&old, before)
	if len(old.Pods) != 1 || len(old.Nodes) != 1 {
		t.Fatal("旧查询覆盖了监听结果或遗漏未变化的资源")
	}
	key := domain.PodKey(&pod)
	a.logCache.key = key + "#main"
	a.yamlCache.key = key
	a.yamlEdit = podYAMLEditState{yamlEditor: yamlEditor{key: key, active: true}}
	a.setPodSel(&pod, true)
	pod.ResourceVersion = "2"
	a.applyChanges(k8s.ResourceChanges{Pods: []corev1.Pod{pod}})
	if !a.yamlEdit.active || a.yamlCache.key != "" {
		t.Fatal("状态变化应保留草稿并失效只读缓存")
	}
	pod.UID = "2"
	a.applyChanges(k8s.ResourceChanges{Pods: []corev1.Pod{pod}})
	if a.yamlEdit.active || a.logCache.key != "" || a.podSelected(&pod) {
		t.Fatal("同名重建后仍保留旧 Pod 状态")
	}
	a.applyChanges(k8s.ResourceChanges{Pods: []corev1.Pod{}})
	if len(a.Pods) != 0 {
		t.Fatal("未清空列表")
	}
}

func TestResourceWatchClusterSwitch(t *testing.T) {
	a := newWindowApp()
	ctx, cancel := context.WithCancel(t.Context())
	a.watchCancel = cancel
	a.setNotificationMode(service.NotifyOff)
	if ctx.Err() != nil {
		t.Fatal("关闭通知中断了监听")
	}
	a.setClient(k8s.NewMockCluster("mock-cluster"), nil)
	if ctx.Err() == nil || a.watchCancel != nil {
		t.Fatal("切换集群没有释放旧监听")
	}
}

func TestClusterSwitchClearsActions(t *testing.T) {
	a := newApp()
	a.beginResourceYAMLEdit(nil, "Deployment", "default", "web", "kind: Deployment", nil)
	a.resEdit.draft = "旧草稿"
	a.applyModal = applyYAMLModalState{open: true, draft: "旧清单"}
	a.scaleModal.open, a.genericConfirm.open, a.createNSModal.open = true, true, true
	a.podSel = map[string]struct{}{"default/web": {}}
	a.setClient(k8s.NewMockCluster("B"), nil)
	if a.resEdit.active || a.resEdit.draft != "" || a.applyModal.open || a.applyModal.draft != "" ||
		a.scaleModal.open || a.genericConfirm.open || a.createNSModal.open || len(a.podSel) != 0 {
		t.Fatal("切换集群后仍保留旧草稿、操作弹窗或选区")
	}
}

func TestRefreshKeepsPodDraft(t *testing.T) {
	a := newApp()
	a.ensurePods(nil)
	key := domain.PodKey(&a.Pods[0])
	a.yamlEdit = podYAMLEditState{yamlEditor: yamlEditor{active: true, key: key, draft: "未保存"}}
	for _, manual := range []bool{true, false} {
		a.refreshResources(manual)
		if !a.yamlEdit.active || a.yamlEdit.draft != "未保存" {
			t.Fatalf("刷新丢失草稿，手动刷新=%v", manual)
		}
	}
}

func TestDetailReloadIgnoresOldResult(t *testing.T) {
	var cache podDetailCache
	queue := make(chan func(), 2)
	dispatch := func(fn func()) { queue <- fn }
	completed := 0
	done := func(error) { completed++ }
	key := "default/web"
	cache.load(key, time.Second, dispatch, func(ctx context.Context) (string, error) {
		<-ctx.Done()
		return "", ctx.Err()
	}, done)
	if cache.pending == nil || cache.pending.Err() != nil {
		t.Fatal("请求阻塞了渲染")
	}
	cache.clear()
	cache.load(key, time.Second, nil, func(context.Context) (string, error) { return "新内容", nil }, done)
	select {
	case apply := <-queue:
		apply()
	case <-time.After(2 * time.Second):
		t.Fatal("旧请求没有结束")
	}
	if cache.text != "新内容" || cache.err != nil || cache.pending != nil || completed != 1 {
		t.Fatal("旧请求覆盖了新缓存或重复触发回调")
	}
}

func TestDetailEventSeriesAge(t *testing.T) {
	a := newWindowApp()
	ev := &corev1.Event{Series: &corev1.EventSeries{LastObservedTime: metav1.NewMicroTime(time.Now().Add(-90 * time.Second))}}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { a.eventsPanel(c, &kit.LightPal, "事件", "", &a.eventState, []*corev1.Event{ev}) })
	}, 600, 300)
	tt.Frame()
	if !tt.HasText("1分钟前") {
		t.Fatalf("详情页未展示事件最近观测时间：%v", tt.Texts())
	}
}

func TestClusterTaskIgnoresPreviousClient(t *testing.T) {
	a := newApp()
	original := a.client
	a.runClusterTask(time.Second, func(ctx context.Context, client k8s.ClusterClient) func() {
		if _, ok := ctx.Deadline(); !ok || client != original {
			t.Fatal("请求未绑定原集群或缺少超时")
		}
		a.setClient(k8s.NewMockCluster("B"), nil)
		return func() { t.Fatal("切换集群后仍应用旧请求结果") }
	})
}
