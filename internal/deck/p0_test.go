package deck

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"kks/internal/domain"
	"kks/internal/k8s"
)

func TestPodLogsPreviousAndOptions(t *testing.T) {
	a := newApp()
	a.ensurePods(nil)
	a.router = ui.NewRouter("/pod/default/api-gateway-7d9f8c5b6d-2xq9d")
	a.detailTab = 2
	tt := ui.NewTester(a.view, 1280, 800)
	if !tt.HasText("upstream auth service unhealthy") {
		t.Fatalf("应展示当前容器日志，实际：%v", tt.Texts())
	}
	if err := tt.Click("上次容器"); err != nil {
		t.Fatalf("点击上次容器失败：%v", err)
	}
	tt.Frame()
	if !a.logPrevious {
		t.Fatal("点击上次容器后 logPrevious 应为 true")
	}
	if !tt.HasText("previous instance") || !tt.HasText("nil pointer dereference") {
		t.Fatalf("应展示上一次崩溃容器日志，实际：%v", tt.Texts())
	}
	if err := tt.Click("自动换行"); err != nil {
		t.Fatalf("点击自动换行失败：%v", err)
	}
	tt.Frame()
	if a.logWrap {
		t.Fatal("点击自动换行后 logWrap 应为 false")
	}
}

func TestDeploymentDetailAndRevisions(t *testing.T) {
	a := newApp()
	a.ensurePods(nil)
	a.router = ui.NewRouter("/deployments")
	tt := ui.NewTester(a.view, 1280, 800)
	if err := tt.Click("查看 api-gateway"); err != nil {
		t.Fatalf("点击部署行失败：%v", err)
	}
	tt.Advance(time.Second)
	tt.Frame()
	if a.router.Path() != "/deployment/default/api-gateway" {
		t.Fatalf("应进入部署详情页，实际 %s", a.router.Path())
	}
	for _, want := range []string{"api-gateway", "扩缩容", "滚动重启", "容器镜像", "api-gateway-7d9f8c5b6d-4xh2q"} {
		if !tt.HasText(want) {
			t.Fatalf("部署概览页缺少 %q，实际：%v", want, tt.Texts())
		}
	}
	if err := tt.Click("扩缩容"); err != nil {
		t.Fatalf("打开扩缩容弹窗失败：%v", err)
	}
	tt.Frame()
	if !a.scaleModal.open || !tt.HasText("确认扩缩容") {
		t.Fatalf("应打开扩缩容弹窗，实际：%v", tt.Texts())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("关闭扩缩容弹窗失败：%v", err)
	}
	tt.Frame()

	if err := tt.Click("聚合日志"); err != nil {
		t.Fatalf("切换聚合日志失败：%v", err)
	}
	tt.Frame()
	if !tt.HasText("upstream auth service unhealthy") {
		t.Fatalf("聚合日志应展示所属 Pod 日志，实际：%v", tt.Texts())
	}

	if err := tt.Click("修订历史"); err != nil {
		t.Fatalf("切换修订历史失败：%v", err)
	}
	tt.Frame()
	for _, want := range []string{"修订 #2", "当前版本", "修订 #1", "回滚到此版本"} {
		if !tt.HasText(want) {
			t.Fatalf("修订历史缺少 %q，实际：%v", want, tt.Texts())
		}
	}
}

func TestNodeDetailAndActions(t *testing.T) {
	a := newApp()
	a.ensurePods(nil)
	a.router = ui.NewRouter("/nodes")
	tt := ui.NewTester(a.view, 1280, 800)
	if err := tt.Click("查看 node-01"); err != nil {
		t.Fatalf("点击节点行失败：%v", err)
	}
	tt.Advance(time.Second)
	tt.Frame()
	if a.router.Path() != "/node/node-01" {
		t.Fatalf("应进入节点详情页，实际 %s", a.router.Path())
	}
	for _, want := range []string{"node-01", "禁止调度", "驱逐节点", "节点概况", "容量与资源", "节点状况", "污点与标签"} {
		if !tt.HasText(want) {
			t.Fatalf("节点详情页缺少 %q，实际：%v", want, tt.Texts())
		}
	}
	if err := tt.Click("YAML"); err != nil {
		t.Fatalf("切换节点 YAML 失败：%v", err)
	}
	tt.Frame()
	if !tt.HasText("Node YAML") || !tt.HasText("编辑") {
		t.Fatalf("节点 YAML 页签异常：%v", tt.Texts())
	}
}

func TestCatalogStructuredViewsAndSecretDecode(t *testing.T) {
	a := newApp()
	a.ensurePods(nil)
	a.openPage("/config")
	tt := ui.NewTester(a.view, 1280, 800)

	a.loadBrowser("/config", k8s.ResourceType{Name: "Secret", API: domain.CoreAPI, Resource: "secrets"}, "", "")
	tt.Frame()
	if tt.HasText("demo-token-2026") {
		t.Fatal("Secret 列表不应暴露明文密钥")
	}
	if err := tt.Click("查看 default/gateway-tls"); err != nil {
		t.Fatalf("打开 Secret 详情失败：%v", err)
	}
	tt.Frame()
	if !tt.HasText("解密查看") || tt.HasText("demo-token-2026") {
		t.Fatalf("解密前不应展示明文，实际：%v", tt.Texts())
	}
	if err := tt.Click("解密查看"); err != nil {
		t.Fatalf("点击解密查看失败：%v", err)
	}
	tt.Frame()
	if !tt.HasText("API_TOKEN") || tt.HasText("demo-token-2026") {
		t.Fatalf("解密后默认应掩码显示键名，实际：%v", tt.Texts())
	}
	if err := tt.Click("显示"); err != nil {
		t.Fatalf("点击显示明文失败：%v", err)
	}
	tt.Frame()
	if !tt.HasText("demo-token-2026") {
		t.Fatalf("点击显示后应展示明文，实际：%v", tt.Texts())
	}

	a.openPage("/network")
	tt.Frame()
	if err := tt.Click("查看 default/api-gateway"); err != nil {
		t.Fatalf("打开 Service 详情失败：%v", err)
	}
	tt.Frame()
	if !tt.HasText("服务后端端点 (Endpoints)") || !tt.HasText("10.42.1.12:8080") {
		t.Fatalf("Service 详情应展示 Endpoints，实际：%v", tt.Texts())
	}

	a.openPage("/workloads")
	tt.Frame()
	if err := tt.Click("查看 default/payments-db"); err != nil {
		t.Fatalf("打开 StatefulSet 详情失败：%v", err)
	}
	tt.Frame()
	if !tt.HasText("扩缩容") || !tt.HasText("滚动重启") {
		t.Fatalf("StatefulSet 详情应提供扩缩容和滚动重启，实际：%v", tt.Texts())
	}
}

func TestApplyYAMLModalAndNamespaceCreate(t *testing.T) {
	a := newApp()
	a.ensurePods(nil)
	a.openPage("/namespaces")
	tt := ui.NewTester(a.view, 1280, 800)

	if err := tt.Click("新建命名空间"); err != nil {
		t.Fatalf("打开新建命名空间弹窗失败：%v", err)
	}
	tt.Frame()
	if !a.createNSModal.open || !tt.HasText("命名空间名称") {
		t.Fatalf("应弹出新建命名空间对话框，实际：%v", tt.Texts())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("关闭命名空间弹窗失败：%v", err)
	}
	tt.Frame()

	a.openApplyYAMLModal(nil)
	a.applyModal.draft = "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: demo-cm\n"
	tt.Frame()
	if err := tt.Click("预检 (Dry-Run)"); err != nil {
		t.Fatalf("点击预检失败：%v", err)
	}
	tt.Frame()
	if !a.applyModal.checked || len(a.applyModal.items) != 1 || a.applyModal.items[0].Name != "demo-cm" {
		t.Fatalf("预检应识别出 ConfigMap/demo-cm，实际 checked=%v items=%+v errs=%v", a.applyModal.checked, a.applyModal.items, a.applyModal.errors)
	}
	// 修改草稿后旧的预检状态应自动失效，避免误以为已校验通过。
	a.applyModal.draft += "data:\n  k: v\n"
	tt.Frame()
	if a.applyModal.checked || len(a.applyModal.items) != 0 {
		t.Fatal("修改 YAML 草稿后应清除旧的预检通过状态")
	}
}

func TestNodeDetailLabelsCollapse(t *testing.T) {
	a := newApp()
	a.ensurePods(nil)
	if len(a.Nodes) == 0 {
		t.Fatal("演示环境应包含节点")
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
	if err := tt.Click("展开全部 10 个标签"); err != nil {
		t.Fatalf("点击展开标签失败：%v", err)
	}
	tt.Frame()
	if !tt.HasText("收起标签") || !tt.HasText("val-overflow") {
		t.Fatalf("展开后应展示全部标签与收起按钮，实际：%v", tt.Texts())
	}
}
