package k8s_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"

	"kks/internal/k8s"
)

type metricsTransport func(*http.Request) (*http.Response, error)

func (f metricsTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func metricsClient(t *testing.T, status *int, resource, metrics, summary string) k8s.MetricsSource {
	t.Helper()
	api, err := kubernetes.NewForConfig(&rest.Config{Host: "https://test.invalid", Transport: metricsTransport(func(r *http.Request) (*http.Response, error) {
		code := 200
		var data string
		switch r.URL.Path {
		case "/apis/metrics.k8s.io/v1beta1/" + resource:
			code = *status
			data = metrics
		case "/api/v1/nodes":
			data = `{"kind":"NodeList","apiVersion":"v1","items":[{"metadata":{"name":"local"}}]}`
		case "/api/v1/nodes/local/proxy/stats/summary":
			data = summary
		default:
			t.Fatalf("非预期请求 %s", r.URL.Path)
		}
		return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(data))}, nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	return k8s.NewClusterClient(k8s.Config{}, api, nil, "").(k8s.MetricsSource)
}

func TestMetricsRecovery(t *testing.T) {
	status := 404
	c := metricsClient(t, &status, "nodes",
		`{"items":[{"usage":{"cpu":"325000000n","memory":"2Mi"}}]}`,
		`{"node":{"cpu":{"usageNanoCores":250000000},"memory":{"workingSetBytes":1024}}}`)
	u, err := c.NodeMetrics(context.Background())
	if err != nil || u.Cores != .25 || u.MemBytes != 1024 {
		t.Fatal(u, err)
	}
	status = 200
	u, err = c.NodeMetrics(context.Background())
	if err != nil || u.Cores != .325 || u.MemBytes != 2<<20 {
		t.Fatal(u, err)
	}
	status = 403
	if _, err = c.NodeMetrics(context.Background()); err == nil {
		t.Fatal("无权限时不应返回零用量")
	}
}

func TestPodMetrics(t *testing.T) {
	status := 200
	c := metricsClient(t, &status, "pods",
		`{"items":[{"metadata":{"namespace":"default","name":"web"},"containers":[
    {"name":"app","usage":{"cpu":"250000000n","memory":"100Mi"}},{"usage":{"cpu":"50m","memory":"28Mi"}},{"name":"partial","usage":{"cpu":"1"}}
  ]}]}`,
		`{"pods":[{"podRef":{"namespace":"orders","name":"worker"},"cpu":{"usageNanoCores":150000000},"memory":{"workingSetBytes":536870912},
    "containers":[{"name":"job","cpu":{"usageNanoCores":100000000},"memory":{"workingSetBytes":123}}]}]}`)
	usage, err := c.PodMetrics(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if web := usage["default/web"]; web.Containers["app"].Cores != .25 || web.Containers["app"].MemBytes != 100<<20 || web.Cores != .3 || web.MemBytes != 128<<20 {
		t.Fatalf("应汇总各容器用量，实际 %+v", web)
	}
	status = 404 // 无 metrics-server：退回 kubelet 统计里的 Pod 段。
	usage, err = c.PodMetrics(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if w := usage["orders/worker"]; w.Cores != .15 || w.MemBytes != 512<<20 || w.Containers["job"] != (k8s.ContainerUsage{Cores: .1, MemBytes: 123}) {
		t.Fatalf("应读取 kubelet 统计，实际 %+v", w)
	}
	if _, ok := usage["default/web"]; ok {
		t.Fatal("退回统计后不应残留 metrics API 的结果")
	}
	status = 403
	if _, err = c.PodMetrics(context.Background()); err == nil {
		t.Fatal("无权限时不应返回用量")
	}
}
