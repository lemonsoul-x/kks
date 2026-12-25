package k8s

import (
	"fmt"
	"sort"

	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/client-go/tools/clientcmd/api"

	"kube-deck/internal/i18n"
)

// Cluster 描述一个可切换的集群（对应 kubeconfig 中的一个 context）。
type Cluster struct {
	// Name 是 context 名。
	Name string
	// Server 是 API Server 地址。
	Server string
	// Namespace 是该 context 的默认命名空间。
	Namespace string
	// Current 标记该 context 是否为 kubeconfig 的 current-context。
	Current bool
}

// Manager 管理 kubeconfig 的加载、context 列举与集群切换。
// 它不依赖 UI，可独立测试。
type Manager struct {
	// path 是 kubeconfig 文件路径，空表示使用默认规则（~/.kube/config）。
	path string
	// current 是当前选中的 context 名，空表示使用 kubeconfig 的 current-context。
	current string
}

// NewManager 构造一个集群管理器。
// path 为空时使用默认 kubeconfig 加载规则。
func NewManager(path string) *Manager {
	return &Manager{path: path}
}

// Path 返回当前使用的 kubeconfig 路径（空表示默认规则）。
func (m *Manager) Path() string { return m.path }

// SetPath 切换 kubeconfig 文件路径，同时清空当前选中的 context，
// 以便下次加载时回落到新文件的 current-context。
func (m *Manager) SetPath(path string) {
	m.path = path
	m.current = ""
}

// SetContext 设置当前 context；空表示使用 current-context。
func (m *Manager) SetContext(name string) { m.current = name }

// Context 返回当前选中的 context（空表示 current-context）。
func (m *Manager) Context() string { return m.current }

// raw 加载 kubeconfig 原始配置。
func (m *Manager) raw() (*api.Config, error) {
	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	if m.path != "" {
		rules.ExplicitPath = m.path
	}
	raw, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(
		rules, &clientcmd.ConfigOverrides{},
	).RawConfig()
	if err != nil {
		return nil, fmt.Errorf(i18n.T("加载 kubeconfig: %w"), err)
	}
	return &raw, nil
}

// ListClusters 列出 kubeconfig 中所有 context，按名称排序，并标记 current-context。
func (m *Manager) ListClusters() ([]Cluster, error) {
	raw, err := m.raw()
	if err != nil {
		return nil, err
	}
	out := make([]Cluster, 0, len(raw.Contexts))
	for name, ctx := range raw.Contexts {
		c := Cluster{Name: name, Namespace: ctx.Namespace}
		if ctx.Cluster != "" {
			if cl, ok := raw.Clusters[ctx.Cluster]; ok {
				c.Server = cl.Server
			}
		}
		c.Current = name == raw.CurrentContext
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Load 加载当前集群（当前 context 或指定 context）。
func (m *Manager) Load() (ClusterClient, error) {
	return (&Loader{KubeconfigPath: m.path, Context: m.current}).Load()
}

// DescribePath 返回 kubeconfig 路径的人类可读描述（空路径显示默认值）。
func (m *Manager) DescribePath() string {
	if m.path == "" {
		return "~/.kube/config"
	}
	return m.path
}
