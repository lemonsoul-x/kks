package k8s_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"

	"kks/internal/k8s"
)

// fakeCluster 构造一个内嵌 fake client 的 ClusterClient，供只读查询测试。
func fakeCluster(objs ...runtime.Object) k8s.ClusterClient {
	return k8s.NewClusterClient(
		k8s.Config{Name: "test", Host: "https://fake", Namespace: "default"},
		fake.NewClientset(objs...),
		nil,
		"",
	)
}

func TestListPods(t *testing.T) {
	cc := fakeCluster(
		&corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "a", Namespace: "default"}},
		&corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "b", Namespace: "default"}},
	)
	pods, err := k8s.ListPods(context.Background(), cc, "default")
	if err != nil {
		t.Fatalf("ListPods: %v", err)
	}
	if len(pods.Items) != 2 {
		t.Errorf("期望 2 个 Pod，实际 %d", len(pods.Items))
	}
}

type tokenPage struct{ token string }

func (p tokenPage) GetContinue() string { return p.token }

// TestListPages 验证按 continue token 翻页直到拉完，且每页带 limit。
func TestListPages(t *testing.T) {
	pages := []tokenPage{{"1"}, {"2"}, {""}}
	calls := 0
	var got []string
	err := k8s.ListPages(context.Background(), func(_ context.Context, opts metav1.ListOptions) (tokenPage, error) {
		if opts.Limit != k8s.ListPageSize {
			t.Errorf("每页应带 limit=%d，实际 %d", k8s.ListPageSize, opts.Limit)
		}
		if want := fmt.Sprint(calls); calls > 0 && opts.Continue != want {
			t.Errorf("第 %d 次请求应带 continue=%s，实际 %q", calls+1, want, opts.Continue)
		}
		p := pages[calls]
		calls++
		return p, nil
	}, func(p tokenPage) {
		got = append(got, p.token)
	})
	if err != nil || calls != 3 || len(got) != 3 {
		t.Fatalf("应翻 3 页拉完，实际调用 %d 次，收到 %v，err=%v", calls, got, err)
	}
}

func TestGetPod(t *testing.T) {
	cc := fakeCluster(
		&corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "default"}},
	)
	pod, err := k8s.GetPod(context.Background(), cc, "default", "web")
	if err != nil {
		t.Fatalf("GetPod: %v", err)
	}
	if pod.Name != "web" {
		t.Errorf("期望 pod 名 web，实际 %s", pod.Name)
	}
}

func TestListNamespaces(t *testing.T) {
	cc := fakeCluster(
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "ns1"}},
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "ns2"}},
	)
	ns, err := k8s.ListNamespaces(context.Background(), cc)
	if err != nil {
		t.Fatalf("ListNamespaces: %v", err)
	}
	if len(ns.Items) != 2 {
		t.Errorf("期望 2 个命名空间，实际 %d", len(ns.Items))
	}
}

func TestPodYAML(t *testing.T) {
	cc := fakeCluster(
		&corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "default"}},
	)
	y, err := cc.PodYAML(context.Background(), "default", "web")
	if err != nil {
		t.Fatalf("PodYAML: %v", err)
	}
	if !strings.Contains(y, "name: web") {
		t.Errorf("YAML 应包含 pod 名，实际: %q", y)
	}
}

func TestServiceEndpointFallback(t *testing.T) {
	ref := &corev1.ObjectReference{Kind: "Pod", Namespace: "default", Name: "web"}
	cc := fakeCluster(&corev1.Endpoints{
		ObjectMeta: metav1.ObjectMeta{Name: "svc", Namespace: "default"},
		Subsets: []corev1.EndpointSubset{{
			NotReadyAddresses: []corev1.EndpointAddress{{IP: "10.0.0.2", TargetRef: ref}},
			Ports:             []corev1.EndpointPort{{Port: 8080}},
		}},
	})
	got, err := k8s.ListServiceEndpoints(t.Context(), cc, "default", "svc")
	want := k8s.ServiceEndpoint{Address: "10.0.0.2", Port: 8080, TargetKind: "Pod", TargetNS: "default", TargetName: "web"}
	if err != nil || len(got) != 1 || got[0] != want {
		t.Fatalf("旧版端点回退失败：%+v，%v", got, err)
	}
}
