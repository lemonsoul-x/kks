package k8s_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/httpstream"
	"k8s.io/apimachinery/pkg/util/httpstream/spdy"
	constants "k8s.io/apimachinery/pkg/util/portforward"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/portforward"

	"kks/internal/k8s"
)

// 模拟 API 服务，在本机验证握手、数据来回传输和取消监听。
func TestForwardLoopback(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/namespaces/default/pods/test":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"kind":"Pod","apiVersion":"v1","metadata":{"name":"test","namespace":"default","uid":"id"},"status":{"phase":"Running"}}`)
		case "/api/v1/namespaces/default/pods/test/portforward":
			u := websocket.Upgrader{Subprotocols: []string{constants.WebsocketsSPDYTunnelingPortForwardV1}}
			conn, err := u.Upgrade(w, r, nil)
			if err != nil {
				t.Error(err)
				return
			}
			defer conn.Close()
			s, err := spdy.NewServerConnection(portforward.NewTunnelingConnection("test", conn), func(stream httpstream.Stream, reply <-chan struct{}) error {
				if stream.Headers().Get(corev1.StreamType) == corev1.StreamTypeData {
					if stream.Headers().Get(corev1.PortHeader) != "8080" {
						t.Error("转发目标错误")
					}
					go func() { <-reply; io.Copy(stream, stream) }()
				}
				return nil
			})
			if err != nil {
				t.Error(err)
				return
			}
			defer s.Close()
			select {
			case <-s.CloseChan():
			case <-ctx.Done():
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	cfg := &rest.Config{Host: server.URL}
	client, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	c := k8s.NewClusterClient(k8s.Config{}, client, cfg, "")
	pod := corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "test", Namespace: "default", UID: "id"}}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	local := uint16(l.Addr().(*net.TCPAddr).Port)
	l.Close()
	ready := make(chan struct{})
	done := make(chan error, 1)
	go func() { done <- k8s.ForwardPod(ctx, c, pod, local, 8080, ready) }()
	select {
	case <-ready:
	case err := <-done:
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	conn, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err = io.WriteString(conn, "test"); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4)
	if _, err = io.ReadFull(conn, buf); err != nil || string(buf) != "test" {
		t.Fatal(err, string(buf))
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("未停止转发")
	}
	if conn, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
		conn.Close()
		t.Fatal("端口仍在监听")
	}
}
