package k8s

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

type metricsTransport func(*http.Request) (*http.Response, error)

func (f metricsTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestMetricsRecovery(t *testing.T) {
	status := 404
	api, err := kubernetes.NewForConfig(&rest.Config{Host: "https://test.invalid", Transport: metricsTransport(func(r *http.Request) (*http.Response, error) {
		code := 200
		var data string
		switch r.URL.Path {
		case "/apis/metrics.k8s.io/v1beta1/nodes":
			code = status
			data = `{"items":[{"usage":{"cpu":"325000000n","memory":"2Mi"}}]}`
		case "/api/v1/nodes":
			data = `{"kind":"NodeList","apiVersion":"v1","items":[{"metadata":{"name":"local"}}]}`
		case "/api/v1/nodes/local/proxy/stats/summary":
			data = `{"node":{"cpu":{"usageNanoCores":250000000},"memory":{"workingSetBytes":1024}}}`
		default:
			t.Fatalf("非预期请求 %s", r.URL.Path)
		}
		return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(data))}, nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	c := &clusterClient{client: api}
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
	api, err := kubernetes.NewForConfig(&rest.Config{Host: "https://test.invalid", Transport: metricsTransport(func(r *http.Request) (*http.Response, error) {
		code := 200
		var data string
		switch r.URL.Path {
		case "/apis/metrics.k8s.io/v1beta1/pods":
			code = status
			data = `{"items":[{"metadata":{"namespace":"default","name":"web"},"containers":[` +
				`{"name":"app","usage":{"cpu":"250000000n","memory":"100Mi"}},{"usage":{"cpu":"50m","memory":"28Mi"}}` +
				`]}]}`
		case "/api/v1/nodes":
			data = `{"kind":"NodeList","apiVersion":"v1","items":[{"metadata":{"name":"local"}}]}`
		case "/api/v1/nodes/local/proxy/stats/summary":
			data = `{"pods":[{"podRef":{"namespace":"orders","name":"worker"},"cpu":{"usageNanoCores":150000000},"memory":{"workingSetBytes":536870912}}]}`
		default:
			t.Fatalf("非预期请求 %s", r.URL.Path)
		}
		return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(data))}, nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	c := &clusterClient{client: api}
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
	if w := usage["orders/worker"]; w.Cores != .15 || w.MemBytes != 512<<20 {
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

func TestSampleMetricsSharesSummary(t *testing.T) {
	var lists, summaries atomic.Int32
	var denied atomic.Bool
	api, err := kubernetes.NewForConfig(&rest.Config{Host: "https://test.invalid", QPS: 1000, Burst: 100, Transport: metricsTransport(func(r *http.Request) (*http.Response, error) {
		status := 200
		var body string
		switch r.URL.Path {
		case "/apis/metrics.k8s.io/v1beta1/nodes", "/apis/metrics.k8s.io/v1beta1/pods":
			status = 404
			if denied.Load() {
				status = 403
			}
		case "/api/v1/nodes":
			lists.Add(1)
			body = `{"kind":"NodeList","apiVersion":"v1","items":[{"metadata":{"name":"n1"}},{"metadata":{"name":"n2"}}]}`
		case "/api/v1/nodes/n1/proxy/stats/summary", "/api/v1/nodes/n2/proxy/stats/summary":
			summaries.Add(1)
			body = strings.ReplaceAll(`{"node":{"cpu":{"usageNanoCores":1},"memory":{"workingSetBytes":1024}},"pods":[{"podRef":{"name":"NAME","namespace":"ns"},"cpu":{"usageNanoCores":1},"memory":{"workingSetBytes":1024}}]}`, "NAME", strings.Split(r.URL.Path, "/")[4])
		default:
			t.Errorf("未知请求：%s", r.URL.Path)
			status = 500
		}
		return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	c := &clusterClient{client: api}
	for i := int32(1); i <= 2; i++ {
		result := SampleMetrics(t.Context(), c)
		if result.NodeErr != nil || result.PodErr != nil || result.Cluster.MemBytes != 2048 || len(result.Pods) != 2 {
			t.Fatal(result)
		}
		if lists.Load() != i || summaries.Load() != 2*i {
			t.Fatalf("第 %d 轮重复读取摘要或复用过期结果", i)
		}
	}
	denied.Store(true)
	r := SampleMetrics(t.Context(), c)
	if r.NodeErr == nil || r.PodErr == nil || summaries.Load() != 4 || lists.Load() != 2 {
		t.Fatal("无权限时不应降级")
	}
}
