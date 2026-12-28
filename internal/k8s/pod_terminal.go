package k8s

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"time"

	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/httpstream"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/tools/remotecommand"

	"kks/internal/i18n"
)

// PodTerminal 将终端的读写、尺寸和关闭事件传给同一个远端会话。
type PodTerminal struct {
	net.Conn
	ctx    context.Context
	cancel context.CancelFunc
	sizes  chan remotecommand.TerminalSize
}

// NewPodTerminal 使用既有连接和上下文构造 PodTerminal。
func NewPodTerminal(conn net.Conn, ctx context.Context, cancel context.CancelFunc) *PodTerminal {
	return &PodTerminal{
		Conn:   conn,
		ctx:    ctx,
		cancel: cancel,
		sizes:  make(chan remotecommand.TerminalSize, 1),
	}
}

func (t *PodTerminal) Close() error { t.cancel(); return t.Conn.Close() }
func (t *PodTerminal) Resize(cols, rows int) error {
	size := remotecommand.TerminalSize{Width: uint16(cols), Height: uint16(rows)}
	select {
	case <-t.sizes:
	default:
	}
	select {
	case t.sizes <- size:
	default:
	}
	return nil
}
func (t *PodTerminal) Next() *remotecommand.TerminalSize {
	select {
	case <-t.ctx.Done():
		return nil
	case size := <-t.sizes:
		return &size
	}
}

// OpenPodTerminal 只在用户点击连接后创建会话，连接前重新检查 Pod 身份。
func OpenPodTerminal(client ClusterClient, pod *core.Pod, container, command string, attach bool, done func(error)) (*PodTerminal, error) {
	c, ok := client.(*clusterClient)
	if !ok || c.restConfig == nil {
		return nil, fmt.Errorf("%s", i18n.T("当前连接不支持容器终端"))
	}
	ns, name, uid := pod.Namespace, pod.Name, pod.UID
	req := c.client.CoreV1().RESTClient().Post().Namespace(ns).Resource("pods").Name(name)
	if attach {
		req.SubResource("attach").VersionedParams(&core.PodAttachOptions{Container: container, Stdin: true, Stdout: true, TTY: true}, scheme.ParameterCodec)
	} else {
		req.SubResource("exec").VersionedParams(&core.PodExecOptions{Container: container, Command: []string{command}, Stdin: true, Stdout: true, TTY: true}, scheme.ParameterCodec)
	}
	url := req.URL()
	ws, err := remotecommand.NewWebSocketExecutor(c.restConfig, http.MethodGet, url.String())
	if err != nil {
		return nil, err
	}
	spdy, err := remotecommand.NewSPDYExecutor(c.restConfig, http.MethodPost, url)
	if err != nil {
		return nil, err
	}
	exec, err := remotecommand.NewFallbackExecutor(ws, spdy, func(err error) bool { return httpstream.IsUpgradeFailure(err) || httpstream.IsHTTPSProxyError(err) })
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	local, remote := net.Pipe()
	t := &PodTerminal{local, ctx, cancel, make(chan remotecommand.TerminalSize, 1)}
	go func() {
		defer cancel()
		defer remote.Close()
		check, stop := context.WithTimeout(ctx, 10*time.Second)
		current, err := GetPod(check, c, ns, name)
		stop()
		if err == nil && (current.UID != uid || current.DeletionTimestamp != nil) {
			err = fmt.Errorf("%s", i18n.T("目标 Pod 已变化，请重新选择"))
		}
		if err == nil {
			err = exec.StreamWithContext(ctx, remotecommand.StreamOptions{Stdin: remote, Stdout: remote, Tty: true, TerminalSizeQueue: t})
		}
		if ctx.Err() == nil {
			done(err)
		}
	}()
	return t, nil
}
