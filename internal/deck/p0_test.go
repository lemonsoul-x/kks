package deck

import (
	"context"
	"errors"
	"testing"

	"github.com/egoist/mygo/ui"

	"kks/internal/domain"
	"kks/internal/k8s"
)

func TestPodLogsPreviousAndOptions(t *testing.T) {
	a := newLoadedApp()
	a.router = ui.NewRouter("/pod/default/api-gateway-7d9f8c5b6d-2xq9d")
	a.detailTab = 2
	tt := ui.NewTester(a.view, 1280, 800)
	requireText(t, tt, "upstream auth service unhealthy")
	mustClick(t, tt, "日志行数")
	mustClick(t, tt, "1000 行")
	mustClick(t, tt, "日志时间范围")
	mustClick(t, tt, "最近 15 分钟")
	if a.logTail != 1000 || a.logSince != 900 {
		t.Fatal(a.logTail, a.logSince)
	}
	mustClick(t, tt, "上次容器")
	tt.Frame()
	if !a.logPrevious {
		t.Fatal("点击上次容器后 logPrevious 应为 true")
	}
	requireText(t, tt, "previous instance", "nil pointer dereference")
	mustClick(t, tt, "自动换行")
	tt.Frame()
	if a.logWrap {
		t.Fatal("点击自动换行后 logWrap 应为 false")
	}
}

func TestDeploymentDetailAndRevisions(t *testing.T) {
	a := newLoadedApp()
	a.router = ui.NewRouter("/deployments")
	tt := ui.NewTester(a.view, 1280, 800)
	mustClick(t, tt, "查看 api-gateway")
	settleView(tt)
	if a.router.Path() != "/deployment/default/api-gateway" {
		t.Fatalf("应进入部署详情页，实际 %s", a.router.Path())
	}
	requireText(t, tt, "api-gateway", "扩缩容", "滚动重启", "容器镜像", "api-gateway-7d9f8c5b6d-4xh2q")
	mustClick(t, tt, "扩缩容")
	tt.Frame()
	if !a.scaleModal.open || !tt.HasText("确认扩缩容") {
		t.Fatalf("应打开扩缩容弹窗，实际：%v", tt.Texts())
	}
	mustClick(t, tt, "取消")
	tt.Frame()

	mustClick(t, tt, "聚合日志")
	tt.Frame()
	requireText(t, tt, "upstream auth service unhealthy")

	mustClick(t, tt, "修订历史")
	tt.Frame()
	requireText(t, tt, "修订 #2", "当前版本", "修订 #1", "回滚到此版本")
}

func TestNodeDetailAndActions(t *testing.T) {
	a := newLoadedApp()
	a.router = ui.NewRouter("/nodes")
	tt := ui.NewTester(a.view, 1280, 800)
	mustClick(t, tt, "查看 node-01")
	settleView(tt)
	if a.router.Path() != "/node/node-01" {
		t.Fatalf("应进入节点详情页，实际 %s", a.router.Path())
	}
	requireText(t, tt, "node-01", "禁止调度", "驱逐节点", "节点概况", "容量与资源", "节点状况", "污点与标签")
	mustClick(t, tt, "YAML")
	tt.Frame()
	requireText(t, tt, "Node YAML", "编辑")
}

func TestCatalogStructuredViewsAndSecretDecode(t *testing.T) {
	a := newLoadedApp()
	a.openPage("/config")
	tt := ui.NewTester(a.view, 1280, 800)

	a.loadBrowser("/config", k8s.ResourceType{Name: "Secret", API: domain.CoreAPI, Resource: "secrets"}, "", "")
	tt.Frame()
	if tt.HasText("test-token") {
		t.Fatal("Secret 列表不应暴露明文密钥")
	}
	mustClick(t, tt, "查看 default/gateway-tls")
	tt.Frame()
	if !tt.HasText("解密查看") || tt.HasText("test-token") {
		t.Fatalf("解密前不应展示明文，实际：%v", tt.Texts())
	}
	mustClick(t, tt, "解密查看")
	tt.Frame()
	if !tt.HasText("API_TOKEN") || tt.HasText("test-token") {
		t.Fatalf("解密后默认应掩码显示键名，实际：%v", tt.Texts())
	}
	mustClick(t, tt, "显示")
	tt.Frame()
	requireText(t, tt, "test-token")

	a.openPage("/network")
	tt.Frame()
	mustClick(t, tt, "查看 default/api-gateway")
	tt.Frame()
	requireText(t, tt, "服务后端端点 (Endpoints)", "10.42.1.12:8080")

	a.openPage("/workloads")
	tt.Frame()
	mustClick(t, tt, "查看 default/payments-db")
	tt.Frame()
	requireText(t, tt, "扩缩容", "滚动重启")
}

func TestApplyYAMLModalAndNamespaceCreate(t *testing.T) {
	a := newLoadedApp()
	a.openPage("/namespaces")
	tt := ui.NewTester(a.view, 1280, 800)

	mustClick(t, tt, "新建命名空间")
	tt.Frame()
	if !a.createNSModal.open || !tt.HasText("命名空间名称") {
		t.Fatalf("应弹出新建命名空间对话框，实际：%v", tt.Texts())
	}
	mustClick(t, tt, "取消")
	tt.Frame()

	a.openApplyYAMLModal(nil)
	a.applyModal.draft = "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: test-cm\n"
	tt.Frame()
	mustClick(t, tt, "预检 (Dry-Run)")
	tt.Frame()
	if !a.applyModal.checked || len(a.applyModal.items) != 1 || a.applyModal.items[0].Name != "test-cm" {
		t.Fatalf("预检应识别出 ConfigMap/test-cm，实际 checked=%v items=%+v errs=%v", a.applyModal.checked, a.applyModal.items, a.applyModal.errors)
	}
	// 修改草稿后旧的预检状态应自动失效，避免误以为已校验通过。
	a.applyModal.draft += "data:\n  k: v\n"
	tt.Frame()
	if a.applyModal.checked || len(a.applyModal.items) != 0 {
		t.Fatal("修改 YAML 草稿后应清除旧的预检通过状态")
	}
}

func TestNodeDetailLabelsCollapse(t *testing.T) {
	a := newLoadedApp()
	if len(a.Nodes) == 0 {
		t.Fatal("测试环境应包含节点")
	}
	a.Nodes[0].Labels = map[string]string{
		"a": "1", "b": "2", "c": "3", "d": "4", "e": "5",
		"f": "6", "g": "7", "h": "8", "i": "9", "z-extra": "val-overflow",
	}
	a.router = ui.NewRouter("/node/" + a.Nodes[0].Name)
	tt := ui.NewTester(a.view, 1280, 800)
	if !tt.HasText("展开全部 10 个标签") || tt.HasText("val-overflow") {
		t.Fatalf("超过 8 个标签时应默认折叠并隐藏超出项，实际：%v", tt.Texts())
	}
	mustClick(t, tt, "展开全部 10 个标签")
	tt.Frame()
	requireText(t, tt, "收起标签", "val-overflow")
}

func (m *testCluster) ApplyManifest(_ context.Context, ns, raw string, dryRun bool) ([]k8s.ManifestApplyItem, error) {
	if !dryRun {
		return nil, errors.New("测试仅允许预检")
	}
	docs, err := k8s.ParseManifestDocuments(raw)
	if err != nil {
		return nil, err
	}
	var out []k8s.ManifestApplyItem
	for _, doc := range docs {
		out = append(out, k8s.ManifestApplyItem{Kind: doc.GetKind(), Namespace: doc.GetNamespace(), Name: doc.GetName(), Action: "dry-run"})
	}
	return out, nil
}
