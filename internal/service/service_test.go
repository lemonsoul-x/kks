package service

import (
	"path/filepath"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"

	"kks/internal/k8s"
)

func TestHealthChangesAndSeverity(t *testing.T) {
	now := time.Now()
	oldSnap := Snapshot{
		ObservedAt: now.Add(-time.Minute),
		Pods: []corev1.Pod{{
			ObjectMeta: metav1.ObjectMeta{Name: "api-1", Namespace: "prod", CreationTimestamp: metav1.NewTime(now.Add(-5 * time.Minute))},
			Status:     corev1.PodStatus{Phase: corev1.PodRunning},
		}},
	}
	nextSnap := Snapshot{
		ObservedAt: now,
		Pods: []corev1.Pod{{
			ObjectMeta: metav1.ObjectMeta{Name: "api-1", Namespace: "prod", CreationTimestamp: metav1.NewTime(now.Add(-5 * time.Minute))},
			Status: corev1.PodStatus{
				Phase: corev1.PodPending,
				ContainerStatuses: []corev1.ContainerStatus{{
					Name:  "app",
					State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff"}},
				}},
			},
		}},
	}

	msg, lvl, route := HealthChangesFor(oldSnap, nextSnap, LevelCritical)
	if msg == "" || lvl != LevelCritical || route != "/attention" {
		t.Fatalf("应识别为严重告警并路由至 /attention，实际 msg=%q lvl=%v route=%q", msg, lvl, route)
	}
	if !AllowsAlert(NotifyCritical, LevelCritical) || AllowsAlert(NotifyCritical, LevelWarning) {
		t.Fatal("仅严重模式过滤规则有误")
	}
}

func TestSamplesPersistenceAndWindow(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "metrics.json")
	now := time.Now().Truncate(time.Second)
	var samples []UsageSample
	for i := 0; i < MetricsWindow+5; i++ {
		samples = PushSample(samples, UsageSample{
			At:  now.Add(-time.Duration(MetricsWindow+5-i) * time.Second),
			CPU: 0.4,
			Mem: 0.5,
		})
	}
	if len(samples) != MetricsWindow {
		t.Fatalf("滑窗长度应固定为 %d，实际 %d", MetricsWindow, len(samples))
	}
	SaveSamples(file, samples)
	restored := RestoreSamples(file, now)
	if len(restored) == 0 {
		t.Fatal("应能从磁盘缓存恢复采样数据")
	}
}

func TestBuildGraphAndNeighborhood(t *testing.T) {
	snap := Snapshot{
		Pods: []corev1.Pod{{
			ObjectMeta: metav1.ObjectMeta{Name: "web-0", Namespace: "prod", Labels: map[string]string{"app": "web"}},
			Spec:       corev1.PodSpec{NodeName: "node-a", ServiceAccountName: "web-sa"},
			Status:     corev1.PodStatus{Phase: corev1.PodRunning},
		}},
	}
	topo := &k8s.Topology{
		Selectors: map[string][]k8s.SelectorRef{
			"prod": {{
				ObjectRef: GraphRef{Kind: "Service", Namespace: "prod", Name: "web-svc"},
				Selector:  labels.SelectorFromSet(labels.Set{"app": "web"}),
			}},
		},
	}
	g := BuildGraph(snap, topo)
	podRef := GraphRef{Kind: "Pod", Namespace: "prod", Name: "web-0"}
	levels := g.Neighborhood(podRef)
	if len(levels[1]) != 1 || levels[1][0].Name != "web-svc" {
		t.Fatalf("期望上游包含 web-svc，实际 %+v", levels[1])
	}
	if len(levels[3]) != 2 {
		t.Fatalf("期望下游包含 Node 与 ServiceAccount，实际 %+v", levels[3])
	}
}
