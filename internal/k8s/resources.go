package k8s

import (
	"context"
	"fmt"
	"io"
	"slices"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/util/validation"

	"kks/internal/i18n"
)

// ListPageSize 是分页查询的单页大小：大集群分块拉取，避免单次响应过大。
const ListPageSize = 500

// ListPages 按 continue token 循环拉取分页列表，items 逐页收条目。
func ListPages[L interface{ GetContinue() string }](ctx context.Context, fetch func(context.Context, metav1.ListOptions) (L, error), items func(L)) error {
	opts := metav1.ListOptions{Limit: ListPageSize}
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

func collectPages[L interface{ GetContinue() string }](ctx context.Context, fetch func(context.Context, metav1.ListOptions) (L, error), out L, appendPage func(L, L)) (L, error) {
	err := ListPages(ctx, fetch, func(page L) { appendPage(out, page) })
	if err != nil {
		var zero L
		return zero, err
	}
	return out, nil
}

// ListPods 列出指定命名空间的 Pod（ns 为空则全命名空间）。
func ListPods(ctx context.Context, c ClusterClient, ns string) (*corev1.PodList, error) {
	return collectPages(ctx, c.Kubernetes().CoreV1().Pods(ns).List, &corev1.PodList{}, func(out, page *corev1.PodList) {
		out.Items = append(out.Items, page.Items...)
	})
}

// GetPod 获取单个 Pod 详情。
func GetPod(ctx context.Context, c ClusterClient, ns, name string) (*corev1.Pod, error) {
	return c.Kubernetes().CoreV1().Pods(ns).Get(ctx, name, metav1.GetOptions{})
}

// ListNodes 列出所有节点。
func ListNodes(ctx context.Context, c ClusterClient) (*corev1.NodeList, error) {
	return collectPages(ctx, c.Kubernetes().CoreV1().Nodes().List, &corev1.NodeList{}, func(out, page *corev1.NodeList) {
		out.Items = append(out.Items, page.Items...)
	})
}

// ListNamespaces 列出所有命名空间。
func ListNamespaces(ctx context.Context, c ClusterClient) (*corev1.NamespaceList, error) {
	return collectPages(ctx, c.Kubernetes().CoreV1().Namespaces().List, &corev1.NamespaceList{}, func(out, page *corev1.NamespaceList) {
		out.Items = append(out.Items, page.Items...)
	})
}

// ListDeploymentDetails 列出指定命名空间的 Deployment 及其状态。
func ListDeploymentDetails(ctx context.Context, c ClusterClient, ns string) (*appsv1.DeploymentList, error) {
	return collectPages(ctx, c.Kubernetes().AppsV1().Deployments(ns).List, &appsv1.DeploymentList{}, func(out, page *appsv1.DeploymentList) {
		out.Items = append(out.Items, page.Items...)
	})
}

// ListEvents 列出指定命名空间的事件（按时间降序）。
func ListEvents(ctx context.Context, c ClusterClient, ns string) (*corev1.EventList, error) {
	el := &corev1.EventList{}
	err := ListPages(ctx, c.Kubernetes().CoreV1().Events(ns).List, func(page *corev1.EventList) {
		el.Items = append(el.Items, page.Items...)
	})
	if err != nil {
		return nil, fmt.Errorf(i18n.T("列出事件: %w"), err)
	}
	// Events 默认按时间升序，反转为降序便于「最近优先」展示。
	slices.Reverse(el.Items)
	return el, nil
}

// PodLogsOptions 描述读取日志的参数。
type PodLogsOptions struct {
	// Container 为空时读取 Pod 第一个容器。
	Container string
	// TailLines 为 nil 表示读取全部日志。
	TailLines *int64
	// SinceSeconds 非空时仅读取最近 N 秒内的日志。
	SinceSeconds *int64
	// Follow 为 true 时持续跟踪日志（需由调用方管理生命周期）。
	Follow bool
	// Previous 为 true 时读取容器上一次终止前的日志（排查 CrashLoopBackOff）。
	Previous bool
	// Timestamps 为 true 时由服务端在每行前附加 RFC3339Nano 时间戳，用于多容器日志按时间合并。
	Timestamps bool
}

// PodLogs 读取 Pod 日志流，返回的 io.ReadCloser 由调用方负责 Close。
// 仅支持流式读取，不一次性加载全部（避免大日志撑爆内存）。
func (c *clusterClient) PodLogs(ctx context.Context, ns, pod string, opts PodLogsOptions) (io.ReadCloser, error) {
	req := c.Kubernetes().CoreV1().Pods(ns).GetLogs(pod, &corev1.PodLogOptions{
		Container:    opts.Container,
		TailLines:    opts.TailLines,
		SinceSeconds: opts.SinceSeconds,
		Follow:       opts.Follow,
		Previous:     opts.Previous,
		Timestamps:   opts.Timestamps,
	})
	return req.Stream(ctx)
}

// CreateNamespace 创建新的命名空间。
func CreateNamespace(ctx context.Context, c ClusterClient, name string) (*corev1.Namespace, error) {
	if len(validation.IsDNS1123Label(name)) > 0 {
		return nil, fmt.Errorf("%s", i18n.T("命名空间名称无效"))
	}
	return c.Kubernetes().CoreV1().Namespaces().Create(ctx, &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{Name: name},
	}, metav1.CreateOptions{})
}

// DeleteNamespace 删除指定命名空间。
func DeleteNamespace(ctx context.Context, c ClusterClient, name string) error {
	return c.Kubernetes().CoreV1().Namespaces().Delete(ctx, name, metav1.DeleteOptions{})
}

// ServiceEndpoint 描述 Service 背后的单个端点目标。
type ServiceEndpoint struct {
	Address                                    string
	Port                                       int32
	Ready                                      bool
	TargetKind, TargetNS, TargetName, NodeName string
}

func endpoint(addr string, ready bool, node *string, ref *corev1.ObjectReference) ServiceEndpoint {
	e := ServiceEndpoint{Address: addr, Ready: ready}
	if node != nil {
		e.NodeName = *node
	}
	if ref != nil {
		e.TargetKind, e.TargetNS, e.TargetName = ref.Kind, ref.Namespace, ref.Name
	}
	return e
}

// ListServiceEndpoints 查询 Service 对应的后端地址（优先读取 EndpointSlice，回退至 Endpoints）。
func ListServiceEndpoints(ctx context.Context, c ClusterClient, ns, serviceName string) ([]ServiceEndpoint, error) {
	slices, err := c.Kubernetes().DiscoveryV1().EndpointSlices(ns).List(ctx, metav1.ListOptions{
		LabelSelector: labels.SelectorFromSet(labels.Set{"kubernetes.io/service-name": serviceName}).String(),
	})
	if err == nil && len(slices.Items) > 0 {
		var out []ServiceEndpoint
		for _, sl := range slices.Items {
			ports := sl.Ports
			if len(ports) == 0 {
				ports = []discoveryv1.EndpointPort{{}}
			}
			for _, ep := range sl.Endpoints {
				ready := ep.Conditions.Ready == nil || *ep.Conditions.Ready
				for _, addr := range ep.Addresses {
					base := endpoint(addr, ready, ep.NodeName, ep.TargetRef)
					for _, p := range ports {
						item := base
						if p.Port != nil {
							item.Port = *p.Port
						}
						out = append(out, item)
					}
				}
			}
		}
		return out, nil
	}
	// 回退到 CoreV1 Endpoints
	//nolint:staticcheck // 兼容老集群或无 EndpointSlice 场景
	eps, epErr := c.Kubernetes().CoreV1().Endpoints(ns).Get(ctx, serviceName, metav1.GetOptions{})
	if epErr != nil {
		if err != nil {
			return nil, epErr
		}
		return nil, nil
	}
	var out []ServiceEndpoint
	addAddresses := func(addrs []corev1.EndpointAddress, ports []corev1.EndpointPort, ready bool) {
		if len(ports) == 0 {
			ports = []corev1.EndpointPort{{}}
		}
		for _, a := range addrs {
			item := endpoint(a.IP, ready, a.NodeName, a.TargetRef)
			for _, p := range ports {
				item.Port = p.Port
				out = append(out, item)
			}
		}
	}
	for _, sub := range eps.Subsets {
		addAddresses(sub.Addresses, sub.Ports, true)
		addAddresses(sub.NotReadyAddresses, sub.Ports, false)
	}
	return out, nil
}
