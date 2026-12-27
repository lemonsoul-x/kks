package k8s

import (
	"context"
	"fmt"
	"io"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"kks/internal/i18n"
)

// listPageSize 是分页查询的单页大小：大集群分块拉取，避免单次响应过大。
const listPageSize = 500

// listPages 按 continue token 循环拉取分页列表，items 逐页收条目。
func listPages[L interface{ GetContinue() string }](ctx context.Context, fetch func(context.Context, metav1.ListOptions) (L, error), items func(L)) error {
	opts := metav1.ListOptions{Limit: listPageSize}
	for {
		page, err := fetch(ctx, opts)
		if err != nil {
			return err
		}
		items(page)
		if opts.Continue = page.GetContinue(); opts.Continue == "" {
			return nil
		}
	}
}

// ListPods 列出指定命名空间的 Pod（ns 为空则全命名空间）。
func ListPods(ctx context.Context, c ClusterClient, ns string) (*corev1.PodList, error) {
	out := &corev1.PodList{}
	err := listPages(ctx, c.Kubernetes().CoreV1().Pods(ns).List, func(page *corev1.PodList) {
		out.Items = append(out.Items, page.Items...)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// GetPod 获取单个 Pod 详情。
func GetPod(ctx context.Context, c ClusterClient, ns, name string) (*corev1.Pod, error) {
	return c.Kubernetes().CoreV1().Pods(ns).Get(ctx, name, metav1.GetOptions{})
}

// ListNodes 列出所有节点。
func ListNodes(ctx context.Context, c ClusterClient) (*corev1.NodeList, error) {
	out := &corev1.NodeList{}
	err := listPages(ctx, c.Kubernetes().CoreV1().Nodes().List, func(page *corev1.NodeList) {
		out.Items = append(out.Items, page.Items...)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ListNamespaces 列出所有命名空间。
func ListNamespaces(ctx context.Context, c ClusterClient) (*corev1.NamespaceList, error) {
	out := &corev1.NamespaceList{}
	err := listPages(ctx, c.Kubernetes().CoreV1().Namespaces().List, func(page *corev1.NamespaceList) {
		out.Items = append(out.Items, page.Items...)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ListServices 列出指定命名空间的 Service。
func ListServices(ctx context.Context, c ClusterClient, ns string) (*corev1.ServiceList, error) {
	out := &corev1.ServiceList{}
	err := listPages(ctx, c.Kubernetes().CoreV1().Services(ns).List, func(page *corev1.ServiceList) {
		out.Items = append(out.Items, page.Items...)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ListDeploymentDetails 列出指定命名空间的 Deployment 及其状态。
func ListDeploymentDetails(ctx context.Context, c ClusterClient, ns string) (*appsv1.DeploymentList, error) {
	out := &appsv1.DeploymentList{}
	err := listPages(ctx, c.Kubernetes().AppsV1().Deployments(ns).List, func(page *appsv1.DeploymentList) {
		out.Items = append(out.Items, page.Items...)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ListDeployments 列出指定命名空间的 Deployment。
func ListDeployments(ctx context.Context, c ClusterClient, ns string) ([]string, error) {
	dl, err := ListDeploymentDetails(ctx, c, ns)
	if err != nil {
		return nil, fmt.Errorf(i18n.T("列出 deployment: %w"), err)
	}
	names := make([]string, 0, len(dl.Items))
	for _, d := range dl.Items {
		names = append(names, d.Name)
	}
	return names, nil
}

// ListEvents 列出指定命名空间的事件（按时间降序）。
func ListEvents(ctx context.Context, c ClusterClient, ns string) (*corev1.EventList, error) {
	el := &corev1.EventList{}
	err := listPages(ctx, c.Kubernetes().CoreV1().Events(ns).List, func(page *corev1.EventList) {
		el.Items = append(el.Items, page.Items...)
	})
	if err != nil {
		return nil, fmt.Errorf(i18n.T("列出事件: %w"), err)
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
	// SinceTime 用于日志断线续传，服务端可能按秒向下取整。
	SinceTime *metav1.Time
	// Timestamps 为 true 时由服务端在每行前附加 RFC3339Nano 时间戳，用于多容器日志按时间合并。
	Timestamps bool
}

// PodLogs 读取 Pod 日志流，返回的 io.ReadCloser 由调用方负责 Close。
// 仅支持流式读取，不一次性加载全部（避免大日志撑爆内存）。
func PodLogs(ctx context.Context, c ClusterClient, ns, pod string, opts PodLogsOptions) (io.ReadCloser, error) {
	req := c.Kubernetes().CoreV1().Pods(ns).GetLogs(pod, &corev1.PodLogOptions{
		Container:  opts.Container,
		TailLines:  opts.TailLines,
		Follow:     opts.Follow,
		SinceTime:  opts.SinceTime,
		Timestamps: opts.Timestamps,
	})
	return req.Stream(ctx)
}
