package domain_test

import (
	"errors"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"kks/internal/domain"
	"kks/internal/k8s"
)

func TestPodHealthAndResources(t *testing.T) {
	now := time.Now()
	freshPending := corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "web-0", Namespace: "prod", CreationTimestamp: metav1.NewTime(now.Add(-5 * time.Second))},
		Status:     corev1.PodStatus{Phase: corev1.PodPending},
	}
	if domain.PodProblemAt(freshPending, now) {
		t.Error("30 秒内新创建的 Pending Pod 不应判定为异常")
	}
	stalePending := freshPending
	stalePending.CreationTimestamp = metav1.NewTime(now.Add(-2 * time.Minute))
	if !domain.PodProblemAt(stalePending, now) {
		t.Error("超过 30 秒仍 Pending 的 Pod 应判定为需要关注")
	}

	completed := corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "job-1", Namespace: "prod"},
		Status:     corev1.PodStatus{Phase: corev1.PodSucceeded},
	}
	if domain.PodProblemAt(completed, now) {
		t.Error("Succeeded/Completed Pod 不应判定为异常")
	}

	pod := corev1.Pod{
		Spec: corev1.PodSpec{
			InitContainers: []corev1.Container{{
				Name: "init",
				Resources: corev1.ResourceRequirements{
					Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("500m")},
				},
			}},
			Containers: []corev1.Container{{
				Name: "app",
				Resources: corev1.ResourceRequirements{
					Requests: corev1.ResourceList{
						corev1.ResourceCPU:    resource.MustParse("250m"),
						corev1.ResourceMemory: resource.MustParse("128Mi"),
					},
				},
			}},
		},
	}
	if got := domain.PodCPURequest(pod); got != 500 {
		t.Errorf("init 容器 CPU 峰值 500m 应主导有效请求，实际 %d", got)
	}
	if got := domain.PodMemRequest(pod); got != 128<<20 {
		t.Errorf("内存请求应为 128Mi，实际 %d", got)
	}
}

func TestDescribeResourceAndLogTimestamp(t *testing.T) {
	obj := unstructured.Unstructured{
		Object: map[string]any{
			"metadata": map[string]any{"name": "web-sts"},
			"spec":     map[string]any{"replicas": int64(3)},
			"status":   map[string]any{"readyReplicas": int64(2)},
		},
	}
	row := domain.DescribeResource(k8s.ResourceType{Name: "StatefulSet", Resource: "statefulsets"}, obj)
	if row.Name != "web-sts" || row.Summary == "" {
		t.Fatalf("DescribeResource 解析失败: %+v", row)
	}

	ts, ok, disp := domain.ParseMergedLogTimestamp("2026-01-02T03:04:05.123456789Z INFO started")
	if !ok || ts.IsZero() || disp == "" {
		t.Fatalf("RFC3339Nano 时间戳解析失败: ok=%v ts=%v disp=%q", ok, ts, disp)
	}
}

func TestMergeLogs(t *testing.T) {
	err := errors.New("读取失败")
	results := []domain.LogResult{{Source: "a", Text: "无时间\n[12:00:01] 第一条"}, {Source: "b", Text: "[12:00:00] 更早\n[12:00:01] 第二条"}, {Err: err}}
	got, e := domain.MergeLogs(results)
	if e != nil || got != "b\t[12:00:00] 更早\na\t[12:00:01] 第一条\nb\t[12:00:01] 第二条\na\t无时间" {
		t.Fatalf("归并结果 %q，错误 %v", got, e)
	}
	if _, e = domain.MergeLogs(results[2:]); e != err {
		t.Fatal("全部失败时应返回首个错误")
	}
}
