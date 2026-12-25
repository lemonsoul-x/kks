package k8s

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/httpstream"
	"k8s.io/client-go/tools/portforward"
	"k8s.io/client-go/transport/spdy"

	"kube-deck/internal/i18n"
)

// ForwardPod 复用当前集群凭据，只在本机回环地址监听 TCP。
func ForwardPod(ctx context.Context, client ClusterClient, pod corev1.Pod, local, remote uint16, ready chan struct{}) error {
	c, ok := client.(*clusterClient)
	if !ok || c.restConfig == nil {
		return fmt.Errorf("%s", i18n.T("此连接不支持端口转发"))
	}
	if local == 0 || remote == 0 {
		return fmt.Errorf("%s", i18n.T("端口必须在 1 到 65535 之间"))
	}
	check, cancel := context.WithTimeout(ctx, 10*time.Second)
	current, err := GetPod(check, c, pod.Namespace, pod.Name)
	cancel()
	if err != nil {
		return err
	}
	if current.UID != pod.UID || current.DeletionTimestamp != nil || current.Status.Phase != corev1.PodRunning {
		return fmt.Errorf("%s", i18n.T("目标 Pod 已变化或不在运行，请刷新后重新选择"))
	}
	url := c.client.CoreV1().RESTClient().Post().Resource("pods").Namespace(pod.Namespace).Name(pod.Name).SubResource("portforward").URL()
	ws, err := portforward.NewSPDYOverWebsocketDialer(url, c.restConfig)
	if err != nil {
		return err
	}
	transport, upgrade, err := spdy.RoundTripperFor(c.restConfig)
	if err != nil {
		return err
	}
	legacy := spdy.NewDialer(upgrade, &http.Client{Transport: transport}, http.MethodPost, url)
	dialer := portforward.NewFallbackDialer(ws, legacy, func(err error) bool { return httpstream.IsUpgradeFailure(err) || httpstream.IsHTTPSProxyError(err) })
	ports := []string{fmt.Sprintf("%d:%d", local, remote)}
	pf, err := portforward.NewOnAddressesWithContext(ctx, dialer, []string{"127.0.0.1"}, ports, ready, io.Discard, io.Discard)
	if err != nil {
		return err
	}
	return pf.ForwardPorts()
}
