package deck

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"kks/internal/domain"
	"kks/internal/service"
)

func TestPodLifecycleOrder(t *testing.T) {
	now := time.Now()
	a := newApp()
	a.ensurePods(nil)
	a.router = ui.NewRouter("/pods")
	a.Pods = []corev1.Pod{
		{ObjectMeta: metav1.ObjectMeta{Name: "a-old", Namespace: "test", CreationTimestamp: metav1.NewTime(now.Add(-time.Hour))}, Status: corev1.PodStatus{Phase: corev1.PodFailed}},
		{ObjectMeta: metav1.ObjectMeta{Name: "z-new", Namespace: "test", CreationTimestamp: metav1.NewTime(now)}, Status: corev1.PodStatus{Phase: corev1.PodPending}},
	}
	tt := ui.NewTester(a.view, 1440, 900)
	tt.Frame()
	before, ok := tt.Find("z-new")
	if !ok || a.sortedPods()[0].Name != "z-new" {
		t.Fatal("新 Pod 未置顶")
	}
	p := &a.Pods[1]
	p.Status.Phase = corev1.PodRunning
	p.Status.ContainerStatuses = []corev1.ContainerStatus{{Ready: true}}
	p.Status.Conditions = []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionFalse}}
	tt.Frame()
	if !tt.HasText("Not ready") || domain.PodProblemAt(*p, now) || !domain.PodProblemAt(*p, now.Add(31*time.Second)) {
		t.Fatal("未正确区分就绪门控和启动宽限期")
	}
	if len(a.filteredPods("Running")) != 1 {
		t.Fatal("筛选未沿用原始阶段")
	}
	p.Status.Conditions[0].Status = corev1.ConditionTrue
	tt.Frame()
	after, ok := tt.Find("z-new")
	if !tt.HasText("Running") || !ok || before.Y != after.Y {
		t.Fatal("就绪后列表发生跳动")
	}
	if err := tt.Click("状态"); err != nil {
		t.Fatal(err)
	}
	if a.sortedPods()[0].Name != "a-old" {
		t.Fatal("状态排序未优先展示异常")
	}
}

func TestPodInitFailure(t *testing.T) {
	p := corev1.Pod{ObjectMeta: metav1.ObjectMeta{CreationTimestamp: metav1.Now()}}
	p.Status.Phase = corev1.PodPending
	p.Status.ContainerStatuses = []corev1.ContainerStatus{{State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "PodInitializing"}}}}
	p.Status.InitContainerStatuses = []corev1.ContainerStatus{{State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "ImagePullBackOff"}}}}
	if domain.PodStatusText(p) != "ImagePullBackOff" || service.PodAlertAt(p, time.Now()) != service.LevelCritical {
		t.Fatal("初始化失败被正常启动状态掩盖")
	}
	p.DeletionTimestamp = &p.CreationTimestamp
	if domain.PodStatusText(p) != "Terminating" || domain.PodProblem(p) {
		t.Fatal("删除中不应误报故障")
	}
}
