package k8s_test

import (
	"os"
	"path/filepath"
	"testing"

	"kks/internal/k8s"
)

// writeKubeconfig 生成一个含多个 context 的临时 kubeconfig 文件。
func writeKubeconfig(t *testing.T) string {
	t.Helper()
	content := `apiVersion: v1
kind: Config
clusters:
- cluster:
    server: https://cluster-a.example.com:6443
  name: cluster-a
- cluster:
    server: https://cluster-b.example.com:6443
  name: cluster-b
contexts:
- context:
    cluster: cluster-a
    namespace: team-a
    user: user-a
  name: ctx-a
- context:
    cluster: cluster-b
    namespace: team-b
    user: user-b
  name: ctx-b
current-context: ctx-a
users:
- name: user-a
  user:
    token: dummy
- name: user-b
  user:
    token: dummy
`
	dir := t.TempDir()
	path := filepath.Join(dir, "config")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestManagerListClusters 验证 context 列举与 current-context 标记。
func TestManagerListClusters(t *testing.T) {
	path := writeKubeconfig(t)
	m := k8s.NewManager(path)

	clusters, err := m.ListClusters()
	if err != nil {
		t.Fatalf("ListClusters: %v", err)
	}
	if len(clusters) != 2 {
		t.Fatalf("期望 2 个 context，实际 %d", len(clusters))
	}
	byName := map[string]k8s.Cluster{}
	for _, c := range clusters {
		byName[c.Name] = c
	}
	if !byName["ctx-a"].Current {
		t.Error("ctx-a 应标记为 current-context")
	}
	if byName["ctx-b"].Current {
		t.Error("ctx-b 不应标记为 current-context")
	}
	if byName["ctx-a"].Server != "https://cluster-a.example.com:6443" {
		t.Errorf("ctx-a server 错误: %q", byName["ctx-a"].Server)
	}
	if byName["ctx-a"].Namespace != "team-a" {
		t.Errorf("ctx-a namespace 错误: %q", byName["ctx-a"].Namespace)
	}
}

// TestManagerLoadAndSwitch 验证按 context 加载集群与切换。
func TestManagerLoadAndSwitch(t *testing.T) {
	path := writeKubeconfig(t)
	m := k8s.NewManager(path)

	// 默认加载 current-context（ctx-a）。
	client, err := m.Load()
	if err != nil {
		t.Fatalf("Load 默认: %v", err)
	}
	if client.Config().Name != "ctx-a" {
		t.Errorf("默认应加载 ctx-a，实际 %q", client.Config().Name)
	}
	if client.Config().Namespace != "team-a" {
		t.Errorf("ctx-a namespace 应为 team-a，实际 %q", client.Config().Namespace)
	}

	// 切换到 ctx-b。
	m.SetContext("ctx-b")
	client2, err := m.Load()
	if err != nil {
		t.Fatalf("Load ctx-b: %v", err)
	}
	if client2.Config().Name != "ctx-b" {
		t.Errorf("切换后应加载 ctx-b，实际 %q", client2.Config().Name)
	}
	if client2.Config().Namespace != "team-b" {
		t.Errorf("ctx-b namespace 应为 team-b，实际 %q", client2.Config().Namespace)
	}
	if m.Context() != "ctx-b" {
		t.Errorf("Context() 应返回 ctx-b，实际 %q", m.Context())
	}
}

// TestManagerSetPathResetsContext 验证切换 kubeconfig 路径会重置 context。
func TestManagerSetPathResetsContext(t *testing.T) {
	m := k8s.NewManager("")
	m.SetContext("some-ctx")
	if m.Context() != "some-ctx" {
		t.Fatalf("设置 context 失败")
	}
	m.SetPath("/another/config")
	if m.Context() != "" {
		t.Errorf("切换路径后 context 应被清空，实际 %q", m.Context())
	}
	if m.Path() != "/another/config" {
		t.Errorf("Path 应更新，实际 %q", m.Path())
	}
}
