package k8s_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"

	core "k8s.io/api/core/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"

	"kks/internal/k8s"
)

func TestPodTrafficScope(t *testing.T) {
	api, err := kubernetes.NewForConfig(&rest.Config{Host: "https://test.invalid", Transport: metricsTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/api/v1/nodes/node1/proxy/stats/summary" {
			t.Fatal(r.URL.Path)
		}
		data := `{"pods":[{"podRef":{"uid":"old"},"network":{"time":"2026-12-23T02:00:00Z","rxBytes":4,"txBytes":2}},{"podRef":{"uid":"current"},"network":{"time":"2026-12-23T02:00:00Z","rxBytes":42,"txBytes":0}}]}`
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(data))}, nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	c := k8s.NewClusterClient(k8s.Config{}, api, nil, "")
	pod := &core.Pod{}
	pod.Spec.NodeName = "node1"
	pod.UID = "current"
	stats, err := k8s.ReadPodTraffic(t.Context(), c, pod)
	if err != nil || *stats.RxBytes != 42 || *stats.TxBytes != 0 {
		t.Fatal(stats, err)
	}
	pod.UID = "missing"
	if _, err = k8s.ReadPodTraffic(t.Context(), c, pod); err == nil {
		t.Fatal("缺少网络统计不应被视为零流量")
	}
}

func TestPodTerminalLifecycle(t *testing.T) {
	if _, err := k8s.OpenPodTerminal(fakeCluster(), &core.Pod{}, "app", "/bin/sh", false, nil); err == nil {
		t.Fatal("未配置 REST 连接时不应启动终端")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	local, remote := net.Pipe()
	defer remote.Close()
	term := k8s.NewPodTerminal(local, ctx, cancel)
	term.Resize(80, 24)
	term.Resize(100, 35)
	if size := term.Next(); size.Width != 100 || size.Height != 35 {
		t.Fatal(size)
	}
	term.Close()
	if term.Next() != nil {
		t.Fatal("关闭终端应停止尺寸同步")
	}
}
