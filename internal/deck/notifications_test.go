package deck

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestNotificationPreferences(t *testing.T) {
	dir := t.TempDir()
	a := newApp()
	a.restoreConfig(dir, nil)
	cases := []struct {
		mode                    string
		info, warning, critical bool
	}{
		{notifyAll, true, true, true},
		{notifyWarnings, false, true, true},
		{notifyCritical, false, false, true},
		{notifyOff, false, false, false},
	}
	for _, tc := range cases {
		a.setNotificationMode(tc.mode)
		a.clearCache()
		b := newApp()
		b.restoreConfig(dir, nil)
		if b.notifications.mode != tc.mode ||
			b.notifications.allows(levelInfo) != tc.info ||
			b.notifications.allows(levelWarning) != tc.warning ||
			b.notifications.allows(levelCritical) != tc.critical {
			t.Fatalf("通知等级未生效 %q: mode=%q allows=(%v,%v,%v)", tc.mode, b.notifications.mode,
				b.notifications.allows(levelInfo), b.notifications.allows(levelWarning), b.notifications.allows(levelCritical))
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.notifications.cancel = cancel
	rev := a.notifications.revision
	a.setClient(a.client, nil)
	if ctx.Err() == nil || a.notifications.revision == rev {
		t.Fatal("切换集群未清理旧通知")
	}
}

func TestAlertLevelClassification(t *testing.T) {
	running := corev1.Pod{Status: corev1.PodStatus{Phase: corev1.PodRunning, ContainerStatuses: []corev1.ContainerStatus{{Ready: true}}}}
	completed := corev1.Pod{Status: corev1.PodStatus{Phase: corev1.PodSucceeded}}
	pending := corev1.Pod{Status: corev1.PodStatus{Phase: corev1.PodPending}}
	creating := corev1.Pod{Status: corev1.PodStatus{Phase: corev1.PodPending, ContainerStatuses: []corev1.ContainerStatus{{State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "ContainerCreating"}}}}}}
	unready := corev1.Pod{Status: corev1.PodStatus{Phase: corev1.PodRunning, ContainerStatuses: []corev1.ContainerStatus{{Ready: false}}}}
	restarts := corev1.Pod{Status: corev1.PodStatus{Phase: corev1.PodRunning, ContainerStatuses: []corev1.ContainerStatus{{Ready: true, RestartCount: 6}}}}
	failed := corev1.Pod{Status: corev1.PodStatus{Phase: corev1.PodFailed}}
	crashLoop := corev1.Pod{Status: corev1.PodStatus{Phase: corev1.PodPending, ContainerStatuses: []corev1.ContainerStatus{{State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff"}}}}}}
	imagePull := corev1.Pod{Status: corev1.PodStatus{Phase: corev1.PodPending, ContainerStatuses: []corev1.ContainerStatus{{State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "ImagePullBackOff"}}}}}}

	for _, tc := range []struct {
		name string
		pod  corev1.Pod
		want alertLevel
	}{
		{"Running", running, levelNone},
		{"Completed", completed, levelNone},
		{"Pending", pending, levelWarning},
		{"ContainerCreating", creating, levelWarning},
		{"Unready", unready, levelWarning},
		{"HighRestarts", restarts, levelWarning},
		{"Failed", failed, levelCritical},
		{"CrashLoopBackOff", crashLoop, levelCritical},
		{"ImagePullBackOff", imagePull, levelCritical},
	} {
		if got := podAlertLevel(tc.pod); got != tc.want {
			t.Errorf("podAlertLevel(%s) = %v, want %v", tc.name, got, tc.want)
		}
	}

	for _, tc := range []struct {
		name string
		ev   corev1.Event
		want alertLevel
	}{
		{"Normal", corev1.Event{Type: corev1.EventTypeNormal, Reason: "Started"}, levelNone},
		{"Warning", corev1.Event{Type: corev1.EventTypeWarning, Reason: "Unhealthy"}, levelWarning},
		{"OOMKilling", corev1.Event{Type: corev1.EventTypeWarning, Reason: "OOMKilling"}, levelCritical},
		{"Error", corev1.Event{Type: "Error", Reason: "BackOff"}, levelCritical},
	} {
		if got := eventAlertLevel(tc.ev); got != tc.want {
			t.Errorf("eventAlertLevel(%s) = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestNotificationChanges(t *testing.T) {
	meta := metav1.ObjectMeta{Name: "web", Namespace: "dev"}
	good := resources{podsLoaded: true, pods: []corev1.Pod{{ObjectMeta: meta, Status: corev1.PodStatus{Phase: corev1.PodRunning}}}, nodes: []corev1.Node{{ObjectMeta: meta, Status: corev1.NodeStatus{Conditions: []corev1.NodeCondition{{Type: corev1.NodeReady, Status: corev1.ConditionTrue}}}}}}
	bad := resources{podsLoaded: true, pods: []corev1.Pod{{ObjectMeta: meta, Status: corev1.PodStatus{Phase: corev1.PodFailed}}}, nodes: []corev1.Node{{ObjectMeta: meta}}, events: []corev1.Event{{ObjectMeta: meta, Type: corev1.EventTypeWarning, Message: "私密内容", Count: 1}}}
	for _, tt := range []struct {
		old, next resources
		want      string
		level     alertLevel
	}{
		{good, bad, "1 个 Pod 异常，1 个节点未就绪，1 条告警事件", levelCritical},
		{bad, bad, "", levelNone},
		{bad, good, "2 项已恢复", levelInfo},
		{bad, resources{}, "", levelNone},
	} {
		if got, level, _ := healthChanges(tt.old, tt.next); got != tt.want || level != tt.level {
			t.Errorf("%q %v (want %q %v)", got, level, tt.want, tt.level)
		}
	}

	// 按配置等级过滤：仅严重模式下，警告与恢复不触发；升级到严重后立即触发。
	pendingPod := corev1.Pod{ObjectMeta: meta, Status: corev1.PodStatus{Phase: corev1.PodPending}}
	crashPod := corev1.Pod{ObjectMeta: meta, Status: corev1.PodStatus{Phase: corev1.PodPending, ContainerStatuses: []corev1.ContainerStatus{{State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff"}}}}}}

	a := newApp()
	a.setNotificationMode(notifyCritical)
	a.connected(good, nil)
	a.notice = ""

	// Pending Pod + Warning Event 均为警告级：仅严重模式下不触发通知。
	warnState := resources{
		podsLoaded: true,
		pods:       []corev1.Pod{pendingPod},
		nodes:      good.nodes,
		events:     []corev1.Event{{ObjectMeta: meta, Type: corev1.EventTypeWarning, Count: 1}},
	}
	a.updateHealth(warnState, nil, false)
	if a.notice != "" {
		t.Fatalf("仅严重模式不应为警告级变化触发通知，实际 %q", a.notice)
	}

	// 同一 Pod 从 Pending（警告）升级到 CrashLoopBackOff（严重）：应触发严重通知。
	critState := resources{
		podsLoaded: true,
		pods:       []corev1.Pod{crashPod},
		nodes:      good.nodes,
		events:     warnState.events,
	}
	a.updateHealth(critState, nil, false)
	if a.notice != "1 个 Pod 异常" {
		t.Fatalf("从警告升级到严重应触发通知，实际 %q", a.notice)
	}

	// 恢复（信息级）在仅严重与警告及以上模式下都不触发通知。
	a.notice = ""
	a.setNotificationMode(notifyWarnings)
	a.updateHealth(good, nil, false)
	if a.notice != "" {
		t.Fatalf("警告及以上模式不应为恢复（信息级）触发通知，实际 %q", a.notice)
	}

	// 历史告警去重与递增触发（警告及以上模式应触发 Warning 事件）。
	a = newApp()
	a.setNotificationMode(notifyWarnings)
	a.connected(good, []string{"事件", "部署"})
	a.notice = ""
	next := good
	next.events = bad.events
	a.updateHealth(next, nil, false)
	if a.notice != "" {
		t.Fatal("历史告警重复发送", a.notice)
	}
	next.events = append([]corev1.Event(nil), bad.events...)
	next.events[0].Count++
	a.updateHealth(next, nil, false)
	if a.notice != "1 条告警事件" {
		t.Fatal(a.notice)
	}
}

func TestNotificationLevelSettingUI(t *testing.T) {
	a := newApp()
	a.openPage("/settings")
	tt := ui.NewTester(a.view, 1180, 760)
	if !tt.HasText("通知等级") {
		t.Fatalf("设置页应显示通知等级，实际: %q", tt.Texts())
	}
	for _, tc := range []struct {
		label, want string
	}{
		{"警告及以上", notifyWarnings},
		{"仅严重", notifyCritical},
		{"关闭", notifyOff},
		{"全部", notifyAll},
	} {
		if err := tt.Click(tc.label); err != nil {
			t.Fatalf("点击通知等级 %q 失败: %v", tc.label, err)
		}
		tt.Frame()
		if a.notifications.mode != tc.want {
			t.Fatalf("点击 %q 后 mode=%q, want %q", tc.label, a.notifications.mode, tc.want)
		}
	}
}

func TestManualRefreshResult(t *testing.T) {
	for _, tt := range []struct {
		failed  []string
		metrics bool
		message string
		level   alertLevel
	}{
		{nil, false, "已刷新集群数据", levelInfo},
		{nil, true, "集群资源已刷新，暂时无法获取利用率", levelWarning},
		{[]string{"部署"}, false, "刷新失败：部署", levelWarning},
		{[]string{"节点"}, false, "刷新失败：节点", levelCritical},
		{[]string{"节点"}, true, "刷新失败：节点、资源利用率", levelCritical},
	} {
		if msg, level := refreshResult(tt.failed, tt.metrics); msg != tt.message || level != tt.level {
			t.Errorf("%q %v (want %q %v)", msg, level, tt.message, tt.level)
		}
	}
}
