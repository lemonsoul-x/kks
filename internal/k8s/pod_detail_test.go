package k8s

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
	"k8s.io/client-go/tools/remotecommand"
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
	c := &clusterClient{client: api}
	pod := &core.Pod{}
	pod.Spec.NodeName = "node1"
	pod.UID = "current"
	stats, err := ReadPodTraffic(t.Context(), c, pod)
	if err != nil || *stats.RxBytes != 42 || *stats.TxBytes != 0 {
		t.Fatal(stats, err)
	}
	pod.UID = "missing"
	if _, err = ReadPodTraffic(t.Context(), c, pod); err == nil {
		t.Fatal("缺少网络统计不应被视为零流量")
	}
}

func TestPodTerminalLifecycle(t *testing.T) {
	if _, err := OpenPodTerminal(NewMockCluster("mock-cluster"), &core.Pod{}, "app", "/bin/sh", false, nil); err == nil {
		t.Fatal("演示集群不应启动终端")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	local, remote := net.Pipe()
	defer remote.Close()
	term := &PodTerminal{Conn: local, ctx: ctx, cancel: cancel, sizes: make(chan remotecommand.TerminalSize, 1)}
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
