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
	"sync"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/restmapper"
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

	applyMu    sync.Mutex
	dynClient  dynamic.Interface
	restMapper *restmapper.DeferredDiscoveryRESTMapper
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

// NodeUsageSource 是可选能力：按节点名返回各节点当前实时用量。
type NodeUsageSource interface {
	NodeUsageMap(ctx context.Context) (map[string]ClusterUsage, error)
}

// nodeMetricsList 对应 metrics.k8s.io 的 NodeMetricsList，只声明用到的用量字段。
type nodeMetricsList struct {
	Items []struct {
		Metadata struct {
			Name string `json:"name"`
		} `json:"metadata"`
		Usage struct {
			CPU    *resource.Quantity `json:"cpu"`
			Memory *resource.Quantity `json:"memory"`
		} `json:"usage"`
	} `json:"items"`
}

// NodeUsageMap 实现 NodeUsageSource：按节点名称返回各节点的 CPU/内存实时用量。
func (c *clusterClient) NodeUsageMap(ctx context.Context) (map[string]ClusterUsage, error) {
	items, err := c.fetchNodeMetricsItems(ctx)
	if err != nil {
		return nil, err
	}
	if items == nil {
		return c.summaryNodeUsageMap(ctx, false)
	}
	out := make(map[string]ClusterUsage, len(items))
	for i := range items {
		item := &items[i]
		if item.Metadata.Name == "" || item.Usage.CPU == nil || item.Usage.Memory == nil {
			continue
		}
		out[item.Metadata.Name] = ClusterUsage{
			Cores:    item.Usage.CPU.AsApproximateFloat64(),
			MemBytes: item.Usage.Memory.Value(),
		}
	}
	return out, nil
}

// fetchNodeMetricsItems 尝试从 metrics.k8s.io 读取节点指标；不可用或为空时返回 nil, nil 由调用方回退 kubelet summary。
func (c *clusterClient) fetchNodeMetricsItems(ctx context.Context) ([]struct {
	Metadata struct {
		Name string `json:"name"`
	} `json:"metadata"`
	Usage struct {
		CPU    *resource.Quantity `json:"cpu"`
		Memory *resource.Quantity `json:"memory"`
	} `json:"usage"`
}, error) {
	raw, err := c.client.CoreV1().RESTClient().Get().
		AbsPath("/apis/metrics.k8s.io/v1beta1/nodes").SetHeader("Accept", "application/json").DoRaw(ctx)
	if apierrors.IsNotFound(err) || apierrors.IsServiceUnavailable(err) {
		return nil, nil
	}
	if apierrors.IsForbidden(err) {
		return nil, fmt.Errorf(i18n.T("无权读取节点指标：%w"), err)
	}
	if err != nil {
		return nil, err
	}
	var list nodeMetricsList
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf(i18n.T("解析节点指标: %w"), err)
	}
	if len(list.Items) == 0 {
		return nil, nil
	}
	return list.Items, nil
}

func (c *clusterClient) summaryNodeUsageMap(ctx context.Context, strict bool) (map[string]ClusterUsage, error) {
	nodes, err := ListNodes(ctx, c)
	if err != nil {
		return nil, fmt.Errorf(i18n.T("无法列出节点：%w"), err)
	}
	if len(nodes.Items) == 0 {
		if strict {
			return nil, fmt.Errorf("%s", i18n.T("暂无节点可供采样"))
		}
		return map[string]ClusterUsage{}, nil
	}
	out := make(map[string]ClusterUsage, len(nodes.Items))
	for _, node := range nodes.Items {
		raw, err := c.client.CoreV1().RESTClient().Get().Resource("nodes").Name(node.Name).SubResource("proxy", "stats", "summary").SetHeader("Accept", "application/json").DoRaw(ctx)
		if err != nil {
			if strict {
				return nil, fmt.Errorf(i18n.T("指标服务不可用，读取节点 %s 统计失败：%w"), node.Name, err)
			}
			continue
		}
		var summary struct {
			Node struct {
				CPU    struct{ UsageNanoCores *uint64 }
				Memory struct{ WorkingSetBytes *int64 }
			}
		}
		if err := json.Unmarshal(raw, &summary); err != nil {
			if strict {
				return nil, fmt.Errorf(i18n.T("解析节点统计：%w"), err)
			}
			continue
		}
		cpu, mem := summary.Node.CPU.UsageNanoCores, summary.Node.Memory.WorkingSetBytes
		if cpu == nil || mem == nil {
			if strict {
				return nil, fmt.Errorf(i18n.T("节点 %s 暂无完整的 CPU 和内存指标"), node.Name)
			}
			continue
		}
		out[node.Name] = ClusterUsage{
			Cores:    float64(*cpu) / 1e9,
			MemBytes: *mem,
		}
	}
	return out, nil
}

// NodeMetrics 实现 MetricsSource：聚合 metrics.k8s.io 的节点用量。
// 不引入 metrics 客户端依赖，复用现有 REST client 直接请求并手工解析。
func (c *clusterClient) NodeMetrics(ctx context.Context) (ClusterUsage, error) {
	items, err := c.fetchNodeMetricsItems(ctx)
	if err != nil {
		return ClusterUsage{}, err
	}
	if items == nil {
		return c.summaryMetrics(ctx)
	}
	var u ClusterUsage
	for i := range items {
		usage := items[i].Usage
		if usage.CPU == nil || usage.Memory == nil {
			return c.summaryMetrics(ctx)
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
	raw, err := c.client.CoreV1().RESTClient().Get().
		AbsPath("/apis/metrics.k8s.io/v1beta1/pods").SetHeader("Accept", "application/json").DoRaw(ctx)
	if apierrors.IsNotFound(err) || apierrors.IsServiceUnavailable(err) {
		return c.podSummaryMetrics(ctx)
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
		return c.podSummaryMetrics(ctx)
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

// 未提供 Metrics API 时，通过各节点 kubelet 统计里的 Pod 段读取 Pod 用量。
func (c *clusterClient) podSummaryMetrics(ctx context.Context) (map[string]PodUsage, error) {
	nodes, err := ListNodes(ctx, c)
	if err != nil {
		return nil, fmt.Errorf(i18n.T("无法列出节点：%w"), err)
	}
	if len(nodes.Items) == 0 {
		return nil, fmt.Errorf("%s", i18n.T("暂无节点可供采样"))
	}
	usage := map[string]PodUsage{}
	for _, node := range nodes.Items {
		raw, err := c.client.CoreV1().RESTClient().Get().Resource("nodes").Name(node.Name).
			SubResource("proxy", "stats", "summary").SetHeader("Accept", "application/json").DoRaw(ctx)
		if err != nil {
			return nil, fmt.Errorf(i18n.T("指标服务不可用，读取节点 %s 统计失败：%w"), node.Name, err)
		}
		var summary struct {
			Pods []struct {
				Containers []struct {
					Name   string
					CPU    struct{ UsageNanoCores *uint64 }
					Memory struct{ WorkingSetBytes *int64 }
				}
				PodRef struct {
					Namespace string `json:"namespace"`
					Name      string `json:"name"`
				} `json:"podRef"`
				CPU struct {
					UsageNanoCores *uint64 `json:"usageNanoCores"`
				} `json:"cpu"`
				Memory struct {
					WorkingSetBytes *int64 `json:"workingSetBytes"`
				} `json:"memory"`
			} `json:"pods"`
		}
		if err := json.Unmarshal(raw, &summary); err != nil {
			return nil, fmt.Errorf(i18n.T("解析节点统计：%w"), err)
		}
		for _, p := range summary.Pods {
			if p.PodRef.Namespace == "" || p.PodRef.Name == "" ||
				p.CPU.UsageNanoCores == nil || p.Memory.WorkingSetBytes == nil {
				continue
			}
			containers := map[string]ContainerUsage{}
			for _, ct := range p.Containers {
				if ct.CPU.UsageNanoCores != nil && ct.Memory.WorkingSetBytes != nil {
					containers[ct.Name] = ContainerUsage{float64(*ct.CPU.UsageNanoCores) / 1e9, *ct.Memory.WorkingSetBytes}
				}
			}
			usage[p.PodRef.Namespace+"/"+p.PodRef.Name] = PodUsage{
				Containers: containers,
				Cores:      float64(*p.CPU.UsageNanoCores) / 1e9,
				MemBytes:   *p.Memory.WorkingSetBytes,
			}
		}
	}
	return usage, nil
}

// 未提供 Metrics API 时，通过当前连接读取各节点的 kubelet 统计。
func (c *clusterClient) summaryMetrics(ctx context.Context) (ClusterUsage, error) {
	perNode, err := c.summaryNodeUsageMap(ctx, true)
	if err != nil {
		return ClusterUsage{}, err
	}
	var u ClusterUsage
	for _, nu := range perNode {
		u.Cores += nu.Cores
		u.MemBytes += nu.MemBytes
	}
	return u, nil
}

// Close 实现 ClusterClient。typed client 本身无连接池需手动释放，
// 这里预留扩展点。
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
