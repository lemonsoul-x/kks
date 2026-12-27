// Package k8s 封装对 Kubernetes 集群的访问。
//
// 设计原则：
//   - 本包不依赖任何 UI 框架（mygo/ui），可独立测试。
//   - Pod 写操作与查询分离，确认后才执行。
//   - 预留多集群：通过 ClusterClient 接口抽象，未来多集群只需
//     维护 map[string]ClusterClient，无需改动 UI 层。
package k8s

import (
	"context"
	"encoding/json"
	"fmt"
	"io"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"sigs.k8s.io/yaml"

	"kks/internal/i18n"
)

// Config 描述一个可连接的集群配置。
type Config struct {
	// Account 是上下文引用的凭据名称。
	Account string
	// Name 是集群显示名（通常为 context 名）。
	Name string
	// Host 是 API Server 地址。
	Host string
	// Namespace 是默认命名空间。
	Namespace string
}

// ClusterClient 是对单个集群访问能力的抽象。
// 未来多集群时，上层持有 map[string]ClusterClient。
type ClusterClient interface {
	// Config 返回集群元信息。
	Config() Config
	// Kubernetes 返回底层 typed client，供资源查询使用。
	Kubernetes() kubernetes.Interface
	// PodLogs 读取指定 Pod 的日志流，返回的 io.ReadCloser 由调用方 Close。
	PodLogs(ctx context.Context, ns, name string, opts PodLogsOptions) (io.ReadCloser, error)
	// PodYAML 返回 Pod 的 YAML 清单。
	PodYAML(ctx context.Context, ns, name string) (string, error)
	// Close 释放资源。
	Close()
}

// ClusterUsage 是集群当前的实时资源用量（各节点用量之和，metrics-server 口径）。
type ClusterUsage struct {
	// Cores 是 CPU 用量，单位核。
	Cores float64
	// MemBytes 是内存用量，单位字节。
	MemBytes int64
}

// PodUsage 是单个 Pod 当前的实时资源用量（各容器用量之和，metrics-server 口径）。
type PodUsage struct {
	Containers map[string]ContainerUsage
	// Cores 是 CPU 用量，单位核。
	Cores float64
	// MemBytes 是内存 working set，单位字节。
	MemBytes int64
}

type ContainerUsage struct {
	Cores    float64
	MemBytes int64
}

// MetricsSource 是 ClusterClient 的可选能力：集群部署了 metrics-server 才能
// 提供实时用量。mock 客户端不实现它，UI 层用生成的演示曲线代替。
type MetricsSource interface {
	// NodeMetrics 汇总所有节点的当前用量。
	NodeMetrics(ctx context.Context) (ClusterUsage, error)
	// PodMetrics 汇总所有 Pod 的当前用量，键为「命名空间/名称」。
	PodMetrics(ctx context.Context) (map[string]PodUsage, error)
}

// clusterClient 是 ClusterClient 的默认实现。
type clusterClient struct {
	restConfig     *rest.Config
	kubeconfigPath string
	cfg            Config
	client         kubernetes.Interface
}

// Config 实现 ClusterClient。
func (c *clusterClient) Config() Config { return c.cfg }

// Kubernetes 实现 ClusterClient。
func (c *clusterClient) Kubernetes() kubernetes.Interface { return c.client }

// PodLogs 实现 ClusterClient：从真实集群流式读取日志。
func (c *clusterClient) PodLogs(ctx context.Context, ns, name string, opts PodLogsOptions) (io.ReadCloser, error) {
	return PodLogs(ctx, c, ns, name, opts)
}

// PodYAML 实现 ClusterClient：拉取 Pod 并序列化为 YAML。
func (c *clusterClient) PodYAML(ctx context.Context, ns, name string) (string, error) {
	return PodYAML(ctx, c, ns, name)
}

// PodYAML 取 Pod 的完整对象并序列化成 YAML，真实集群和 mock 共用。
func PodYAML(ctx context.Context, c ClusterClient, ns, name string) (string, error) {
	pod, err := GetPod(ctx, c, ns, name)
	if err != nil {
		return "", fmt.Errorf(i18n.T("获取 Pod: %w"), err)
	}
	pod = pod.DeepCopy()
	if pod.APIVersion == "" {
		pod.APIVersion = "v1"
	}
	if pod.Kind == "" {
		pod.Kind = "Pod"
	}
	b, err := yaml.Marshal(pod)
	if err != nil {
		return "", fmt.Errorf(i18n.T("序列化 YAML: %w"), err)
	}
	return string(b), nil
}

// nodeMetricsList 对应 metrics.k8s.io 的 NodeMetricsList，只声明用到的用量字段。
type nodeMetricsList struct {
	Items []struct {
		Usage struct {
			CPU    *resource.Quantity `json:"cpu"`
			Memory *resource.Quantity `json:"memory"`
		} `json:"usage"`
	} `json:"items"`
}

// NodeMetrics 实现 MetricsSource：聚合 metrics.k8s.io 的节点用量。
// 不引入 metrics 客户端依赖，复用现有 REST client 直接请求并手工解析。
func (c *clusterClient) NodeMetrics(ctx context.Context) (ClusterUsage, error) {
	return c.nodeMetrics(ctx, func() MetricsSample { return c.summaryMetrics(ctx) })
}

func (c *clusterClient) nodeMetrics(ctx context.Context, summary func() MetricsSample) (ClusterUsage, error) {
	raw, err := c.client.CoreV1().RESTClient().Get().
		AbsPath("/apis/metrics.k8s.io/v1beta1/nodes").SetHeader("Accept", "application/json").DoRaw(ctx)
	if apierrors.IsNotFound(err) || apierrors.IsServiceUnavailable(err) {
		return summary().nodes()
	}
	if apierrors.IsForbidden(err) {
		return ClusterUsage{}, fmt.Errorf(i18n.T("无权读取节点指标：%w"), err)
	}
	if err != nil {
		return ClusterUsage{}, err
	}
	var list nodeMetricsList
	if err := json.Unmarshal(raw, &list); err != nil {
		return ClusterUsage{}, fmt.Errorf(i18n.T("解析节点指标: %w"), err)
	}
	if len(list.Items) == 0 {
		return summary().nodes()
	}
	var u ClusterUsage
	for i := range list.Items {
		usage := list.Items[i].Usage
		if usage.CPU == nil || usage.Memory == nil {
			return summary().nodes()
		}
		u.Cores += usage.CPU.AsApproximateFloat64()
		u.MemBytes += usage.Memory.Value()
	}
	return u, nil
}

// podMetricsList 对应 metrics.k8s.io 的 PodMetricsList，只声明用到的用量字段。
type podMetricsList struct {
	Items []struct {
		Metadata struct {
			Namespace string `json:"namespace"`
			Name      string `json:"name"`
		} `json:"metadata"`
		Containers []struct {
			Name  string `json:"name"`
			Usage struct {
				CPU    *resource.Quantity `json:"cpu"`
				Memory *resource.Quantity `json:"memory"`
			} `json:"usage"`
		} `json:"containers"`
	} `json:"items"`
}

// PodMetrics 实现 MetricsSource：聚合 metrics.k8s.io 的各 Pod 用量（容器之和）。
func (c *clusterClient) PodMetrics(ctx context.Context) (map[string]PodUsage, error) {
	return c.podMetrics(ctx, func() MetricsSample { return c.summaryMetrics(ctx) })
}

func (c *clusterClient) podMetrics(ctx context.Context, summary func() MetricsSample) (map[string]PodUsage, error) {
	raw, err := c.client.CoreV1().RESTClient().Get().
		AbsPath("/apis/metrics.k8s.io/v1beta1/pods").SetHeader("Accept", "application/json").DoRaw(ctx)
	if apierrors.IsNotFound(err) || apierrors.IsServiceUnavailable(err) {
		return summary().pods()
	}
	if apierrors.IsForbidden(err) {
		return nil, fmt.Errorf(i18n.T("无权读取 Pod 指标：%w"), err)
	}
	if err != nil {
		return nil, err
	}
	var list podMetricsList
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf(i18n.T("解析 Pod 指标: %w"), err)
	}
	if len(list.Items) == 0 {
		return summary().pods()
	}
	usage := make(map[string]PodUsage, len(list.Items))
	for i := range list.Items {
		item := &list.Items[i]
		if item.Metadata.Namespace == "" || item.Metadata.Name == "" {
			continue
		}
		u := PodUsage{Containers: map[string]ContainerUsage{}}
		valid := false
		for j := range item.Containers {
			cu := &item.Containers[j].Usage
			if cu.CPU == nil || cu.Memory == nil {
				continue // 个别容器缺指标时按其余容器求和。
			}
			valid = true
			if name := item.Containers[j].Name; name != "" {
				u.Containers[name] = ContainerUsage{cu.CPU.AsApproximateFloat64(), cu.Memory.Value()}
			}
			u.Cores += cu.CPU.AsApproximateFloat64()
			u.MemBytes += cu.Memory.Value()
		}
		if valid {
			usage[item.Metadata.Namespace+"/"+item.Metadata.Name] = u
		}
	}
	return usage, nil
}

func (c *clusterClient) Close() {}

// Loader 负责从 kubeconfig 加载集群。
type Loader struct {
	// KubeconfigPath 为空时使用默认规则（~/.kube/config 及 KUBECONFIG 环境变量）。
	KubeconfigPath string
	// Context 指定使用哪个 context；为空时使用 current-context。
	Context string
}

// Load 加载单个集群（当前 context 或指定 context）。
func (l *Loader) Load() (ClusterClient, error) {
	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	if l.KubeconfigPath != "" {
		rules.ExplicitPath = l.KubeconfigPath
	}
	overrides := &clientcmd.ConfigOverrides{}
	if l.Context != "" {
		overrides.CurrentContext = l.Context
	}

	clientCfg := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(rules, overrides)

	// 解析原始配置以拿到 context 名与 namespace。
	raw, err := clientCfg.RawConfig()
	if err != nil {
		return nil, fmt.Errorf(i18n.T("加载 kubeconfig: %w"), err)
	}

	restCfg, err := clientCfg.ClientConfig()
	if err != nil {
		return nil, fmt.Errorf(i18n.T("构建 rest 配置: %w"), err)
	}

	cs, err := kubernetes.NewForConfig(restCfg)
	if err != nil {
		return nil, fmt.Errorf(i18n.T("创建 client: %w"), err)
	}

	ctxName := l.Context
	if ctxName == "" {
		ctxName = raw.CurrentContext
	}
	if ctxName == "" {
		return nil, fmt.Errorf("%s", i18n.T("kubeconfig 中未设置 current-context"))
	}
	ns := raw.Contexts[ctxName].Namespace
	if ns == "" {
		ns = "default"
	}

	return &clusterClient{
		restConfig:     restCfg,
		kubeconfigPath: l.KubeconfigPath,
		cfg: Config{
			Name:      ctxName,
			Account:   raw.Contexts[ctxName].AuthInfo,
			Host:      restCfg.Host,
			Namespace: ns,
		},
		client: cs,
	}, nil
}

// ListContexts 列出 kubeconfig 中所有可用的 context（供多集群切换用）。
func (l *Loader) ListContexts() ([]string, error) {
	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	if l.KubeconfigPath != "" {
		rules.ExplicitPath = l.KubeconfigPath
	}
	raw, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(rules, &clientcmd.ConfigOverrides{}).RawConfig()
	if err != nil {
		return nil, fmt.Errorf(i18n.T("加载 kubeconfig: %w"), err)
	}
	names := make([]string, 0, len(raw.Contexts))
	for name := range raw.Contexts {
		names = append(names, name)
	}
	return names, nil
}
