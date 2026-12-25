package deck

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"kks/internal/k8s"
)

func TestResourceWatchMerge(t *testing.T) {
	a := newWindowApp()
	a.podsLoaded = true
	a.setNotificationMode(notifyOff)
	a.notifications.failed = "Pod、节点"
	before := a.versions
	pod := corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "default", UID: "1"}}
	a.applyChanges(k8s.ResourceChanges{Pods: []corev1.Pod{pod}})
	if len(a.pods) != 1 || a.notifications.failed != "节点" {
		t.Fatal("关闭通知后应继续独立同步各类资源")
	}
	old := resources{nodes: []corev1.Node{{}}}
	a.mergeWatched(&old, before)
	if len(old.pods) != 1 || len(old.nodes) != 1 {
		t.Fatal("旧查询覆盖了监听结果或遗漏未变化的资源")
	}
	key := podKey(&pod)
	a.logCache.key = key + "#main"
	a.yamlCache.key = key
	a.yamlEdit = podYAMLEditState{key: key, active: true}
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
	if len(a.pods) != 0 {
		t.Fatal("未清空列表")
	}
}

func TestResourceWatchClusterSwitch(t *testing.T) {
	a := newWindowApp()
	ctx, cancel := context.WithCancel(t.Context())
	a.watchCancel = cancel
	a.setNotificationMode(notifyOff)
	if ctx.Err() != nil {
		t.Fatal("关闭通知中断了监听")
	}
	a.setClient(k8s.NewMock(), nil)
	if ctx.Err() == nil || a.watchCancel != nil {
		t.Fatal("切换集群没有释放旧监听")
	}
}
