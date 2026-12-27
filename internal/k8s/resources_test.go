package k8s

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/rest"
)

// coerceToRuntime 将对象列表转换为 runtime.Object 切片，供 fake client 使用。
func coerceToRuntime(objs ...interface{}) []runtime.Object {
	out := make([]runtime.Object, 0, len(objs))
	for _, o := range objs {
		out = append(out, o.(runtime.Object))
	}
	return out
}

// fakeCluster 构造一个内嵌 fake client 的 ClusterClient，供只读查询测试。
func fakeCluster(objs ...interface{}) ClusterClient {
	return &clusterClient{
		cfg:    Config{Name: "test", Host: "https://fake", Namespace: "default"},
		client: fake.NewClientset(coerceToRuntime(objs...)...),
	}
}

func TestListPods(t *testing.T) {
	cc := fakeCluster(
		&corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "a", Namespace: "default"}},
		&corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "b", Namespace: "default"}},
	)
	pods, err := ListPods(context.Background(), cc, "default")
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
	err := listPages(context.Background(), func(_ context.Context, opts metav1.ListOptions) (tokenPage, error) {
		if opts.Limit != listPageSize {
			t.Errorf("每页应带 limit=%d，实际 %d", listPageSize, opts.Limit)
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
	pod, err := GetPod(context.Background(), cc, "default", "web")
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
	ns, err := ListNamespaces(context.Background(), cc)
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

func TestStreamLogOptions(t *testing.T) {
	api, err := kubernetes.NewForConfig(&rest.Config{Host: "https://test.invalid", Transport: metricsTransport(func(r *http.Request) (*http.Response, error) {
		q := r.URL.Query()
		if q.Get("container") != "app" || q.Get("follow") != "true" || q.Get("timestamps") != "true" || q.Get("tailLines") != "500" || q.Get("sinceTime") != "2026-01-01T00:00:00Z" {
			t.Errorf("流参数错误 %v", q)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("line"))}, nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	since := metav1.NewTime(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	tail := int64(500)
	rc, err := PodLogs(t.Context(), &clusterClient{client: api}, "ns", "p", PodLogsOptions{Container: "app", Follow: true, Timestamps: true, TailLines: &tail, SinceTime: &since})
	if err != nil {
		t.Fatal(err)
	}
	rc.Close()
}
