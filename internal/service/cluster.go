package service

import (
	"os"
	"path/filepath"

	"k8s.io/client-go/tools/clientcmd"

	"kks/internal/k8s"
)

// ClusterManager 抽象「列举集群 + 按 context 加载」，真实 kubeconfig 与演示 mock 均实现它。
type ClusterManager interface {
	ListClusters() ([]k8s.Cluster, error)
	Load() (k8s.ClusterClient, error)
	Context() string
	SetContext(name string)
}

// LocalConfig 描述发现的本机 kubeconfig 候选项。
type LocalConfig struct {
	Name, Path string
}

// ConfigPaths 返回本机可能存在 kubeconfig 的标准候选路径列表。
func ConfigPaths() []string {
	paths := filepath.SplitList(os.Getenv("KUBECONFIG"))
	if home, err := os.UserHomeDir(); err == nil {
		paths = append(paths, filepath.Join(home, ".kube", "config"))
	}
	return append(paths, "/etc/rancher/k3s/k3s.yaml", "/etc/kubernetes/admin.conf")
}

// DiscoverConfigs 只读探测候选路径中的有效 kubeconfig，不触发认证插件或网络请求。
func DiscoverConfigs(paths []string) []LocalConfig {
	var configs []LocalConfig
	seen := make(map[string]bool)
	for _, path := range paths {
		if path == "" {
			continue
		}
		path, err := filepath.Abs(path)
		if err != nil || seen[path] {
			continue
		}
		seen[path] = true
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		raw, err := clientcmd.LoadFromFile(path)
		if err != nil || raw.CurrentContext == "" {
			continue
		}
		ctx := raw.Contexts[raw.CurrentContext]
		if ctx == nil {
			continue
		}
		cl := raw.Clusters[ctx.Cluster]
		if cl == nil || cl.Server == "" {
			continue
		}
		name := "Kubernetes"
		if filepath.Base(path) == "k3s.yaml" {
			name = "K3s"
		}
		configs = append(configs, LocalConfig{Name: name + " · " + raw.CurrentContext, Path: path})
	}
	return configs
}

// DiscoverWithLast 将上次记住的配置路径优先排在首位并执行自动发现。
func DiscoverWithLast(cacheFile string) []LocalConfig {
	paths := ConfigPaths()
	raw, err := os.ReadFile(cacheFile)
	last := string(raw)
	if err == nil && filepath.IsAbs(last) {
		last = filepath.Clean(last)
		paths = append([]string{last}, paths...)
	}
	configs := DiscoverConfigs(paths)
	if len(configs) > 0 && configs[0].Path == last {
		configs[0].Name = "上次使用 · " + configs[0].Name
	}
	return configs
}
