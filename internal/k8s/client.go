// Package k8s 封装对 Kubernetes 集群的只读访问。
//
// 设计原则：
//   - 本包不依赖任何 UI 框架（mygo/ui），可独立测试。
//   - 只读优先：仅提供 List/Get/Watch/Logs，不暴露写操作。
//   - 预留多集群：通过 ClusterClient 接口抽象，未来多集群只需
//     维护 map[string]ClusterClient，无需改动 UI 层。
package k8s

import (
	"context"
	"fmt"
	"io"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
	"sigs.k8s.io/yaml"
)

// Config 描述一个可连接的集群配置。
type Config struct {
	// Name 是集群显示名（通常为 context 名）。
	Name string
	// Host 是 API Server 地址。
	Host string
	// Namespace 是默认命名空间。
	Namespace string
}

// ClusterClient 是对单个集群只读能力的抽象。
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

// clusterClient 是 ClusterClient 的默认实现。
type clusterClient struct {
	cfg    Config
	client kubernetes.Interface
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
	pod, err := GetPod(ctx, c, ns, name)
	if err != nil {
		return "", fmt.Errorf("获取 Pod: %w", err)
	}
	b, err := yaml.Marshal(pod)
	if err != nil {
		return "", fmt.Errorf("序列化 YAML: %w", err)
	}
	return string(b), nil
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
		return nil, fmt.Errorf("加载 kubeconfig: %w", err)
	}

	restCfg, err := clientCfg.ClientConfig()
	if err != nil {
		return nil, fmt.Errorf("构建 rest 配置: %w", err)
	}

	cs, err := kubernetes.NewForConfig(restCfg)
	if err != nil {
		return nil, fmt.Errorf("创建 client: %w", err)
	}

	ctxName := l.Context
	if ctxName == "" {
		ctxName = raw.CurrentContext
	}
	if ctxName == "" {
		return nil, fmt.Errorf("kubeconfig 中未设置 current-context")
	}
	ns := raw.Contexts[ctxName].Namespace
	if ns == "" {
		ns = "default"
	}

	return &clusterClient{
		cfg: Config{
			Name:      ctxName,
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
		return nil, fmt.Errorf("加载 kubeconfig: %w", err)
	}
	names := make([]string, 0, len(raw.Contexts))
	for name := range raw.Contexts {
		names = append(names, name)
	}
	return names, nil
}
