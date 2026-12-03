package k8s

import (
	"context"
	"fmt"
	"io"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ListPods 列出指定命名空间的 Pod（ns 为空则全命名空间）。
func ListPods(ctx context.Context, c ClusterClient, ns string) (*corev1.PodList, error) {
	return c.Kubernetes().CoreV1().Pods(ns).List(ctx, metav1.ListOptions{})
}

// GetPod 获取单个 Pod 详情。
func GetPod(ctx context.Context, c ClusterClient, ns, name string) (*corev1.Pod, error) {
	return c.Kubernetes().CoreV1().Pods(ns).Get(ctx, name, metav1.GetOptions{})
}

// ListNodes 列出所有节点。
func ListNodes(ctx context.Context, c ClusterClient) (*corev1.NodeList, error) {
	return c.Kubernetes().CoreV1().Nodes().List(ctx, metav1.ListOptions{})
}

// ListNamespaces 列出所有命名空间。
func ListNamespaces(ctx context.Context, c ClusterClient) (*corev1.NamespaceList, error) {
	return c.Kubernetes().CoreV1().Namespaces().List(ctx, metav1.ListOptions{})
}

// ListServices 列出指定命名空间的 Service。
func ListServices(ctx context.Context, c ClusterClient, ns string) (*corev1.ServiceList, error) {
	return c.Kubernetes().CoreV1().Services(ns).List(ctx, metav1.ListOptions{})
}

// ListDeployments 列出指定命名空间的 Deployment。
func ListDeployments(ctx context.Context, c ClusterClient, ns string) ([]string, error) {
	dl, err := c.Kubernetes().AppsV1().Deployments(ns).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("列出 deployment: %w", err)
	}
	names := make([]string, 0, len(dl.Items))
	for _, d := range dl.Items {
		names = append(names, d.Name)
	}
	return names, nil
}

// ListEvents 列出指定命名空间的事件（按时间降序）。
func ListEvents(ctx context.Context, c ClusterClient, ns string) (*corev1.EventList, error) {
	el, err := c.Kubernetes().CoreV1().Events(ns).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("列出事件: %w", err)
	}
	// Events 默认按时间升序，反转为降序便于「最近优先」展示。
	for i, j := 0, len(el.Items)-1; i < j; i, j = i+1, j-1 {
		el.Items[i], el.Items[j] = el.Items[j], el.Items[i]
	}
	return el, nil
}

// PodLogsOptions 描述读取日志的参数。
type PodLogsOptions struct {
	// Container 为空时读取 Pod 第一个容器。
	Container string
	// TailLines 为 nil 表示读取全部日志。
	TailLines *int64
	// Follow 为 true 时持续跟踪日志（需由调用方管理生命周期）。
	Follow bool
}

// PodLogs 读取 Pod 日志流，返回的 io.ReadCloser 由调用方负责 Close。
// 仅支持流式读取，不一次性加载全部（避免大日志撑爆内存）。
func PodLogs(ctx context.Context, c ClusterClient, ns, pod string, opts PodLogsOptions) (io.ReadCloser, error) {
	req := c.Kubernetes().CoreV1().Pods(ns).GetLogs(pod, &corev1.PodLogOptions{
		Container: opts.Container,
		TailLines: opts.TailLines,
		Follow:    opts.Follow,
	})
	return req.Stream(ctx)
}
