package deck

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"

	"kks/internal/k8s"
)

type fakeApplyClient struct {
	cfg       k8s.Config
	client    *fake.Clientset
	dryRuns   []string
	applies   []string
	dryErr    error
	applyErr  error
	applyOut  string
	dryRunOut string
}

func (f *fakeApplyClient) Config() k8s.Config               { return f.cfg }
func (f *fakeApplyClient) Kubernetes() kubernetes.Interface { return f.client }
func (f *fakeApplyClient) PodLogs(context.Context, string, string, k8s.PodLogsOptions) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader("")), nil
}
func (f *fakeApplyClient) PodYAML(ctx context.Context, ns, name string) (string, error) {
	return k8s.PodYAML(ctx, f, ns, name)
}
func (f *fakeApplyClient) ApplyPodYAML(_ context.Context, _ string, rawYAML string, dryRun bool) (string, error) {
	if dryRun {
		f.dryRuns = append(f.dryRuns, rawYAML)
		if f.dryErr != nil {
			return "", f.dryErr
		}
		if f.dryRunOut != "" {
			return f.dryRunOut, nil
		}
		return "pod/web configured (server dry run)", nil
	}
	f.applies = append(f.applies, rawYAML)
	if f.applyErr != nil {
		return "", f.applyErr
	}
	if f.applyOut != "" {
		return f.applyOut, nil
	}
	return "pod/web configured", nil
}
func (f *fakeApplyClient) KubectlApplyCommand(ns string) string {
	return "kubectl --context " + f.cfg.Name + " -n " + ns + " apply -f -"
}

func newYAMLTestApp(t *testing.T) (*app, *fakeApplyClient, *ui.Tester) {
	t.Helper()
	pod := &corev1.Pod{
		TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "Pod"},
		ObjectMeta: metav1.ObjectMeta{
			Name:      "web",
			Namespace: "default",
			Labels:    map[string]string{"app": "web"},
			ManagedFields: []metav1.ManagedFieldsEntry{
				{Manager: "kubectl", Operation: metav1.ManagedFieldsOperationUpdate},
			},
		},
		Spec: corev1.PodSpec{
			RestartPolicy: corev1.RestartPolicyAlways,
			Containers: []corev1.Container{{
				Name:  "app",
				Image: "nginx:1.27",
			}},
		},
		Status: corev1.PodStatus{Phase: corev1.PodRunning, PodIP: "10.0.0.8"},
	}
	fc := &fakeApplyClient{
		cfg:    k8s.Config{Name: "staging", Host: "https://127.0.0.1:6443", Namespace: "default"},
		client: fake.NewClientset(pod),
	}
	a := newWindowApp()
	a.mgr = k8s.NewMockManager()
	a.setClient(fc, nil)
	a.ensurePods(nil)
	a.router = ui.NewRouter("/pod/default/web")
	a.detailTab = 1
	tt := ui.NewTester(a.view, 1200, 800)
	return a, fc, tt
}

// TestPodYAMLEditValidateAndConfirmApply 验证完整的 Pod YAML 编辑流程：
// 进入编辑 → 清理只读字段 → 本地不规范拦下不弹窗 → 服务端 dry-run 失败不弹窗 →
// 规范通过后二次弹窗确认 → 取消不执行 → 确认后执行 kubectl apply 并退出编辑态。
func TestPodYAMLEditValidateAndConfirmApply(t *testing.T) {
	a, fc, tt := newYAMLTestApp(t)

	// 1. 点击「编辑」进入编辑态，草稿已自动剔除 managedFields 和 status。
	if err := tt.Click("编辑"); err != nil {
		t.Fatalf("点击编辑按钮失败：%v", err)
	}
	tt.Frame()
	if !a.yamlEdit.active {
		t.Fatal("点击编辑后应进入 YAML 编辑态")
	}
	if strings.Contains(a.yamlEdit.draft, "managedFields") || strings.Contains(a.yamlEdit.draft, "10.0.0.8") {
		t.Fatalf("编辑草稿应清理只读字段，实际:\n%s", a.yamlEdit.draft)
	}
	// 编辑态按 Esc 不应误退出 Pod 详情页。
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.router.Path() != "/pod/default/web" || !a.yamlEdit.active {
		t.Fatalf("编辑态按 Esc 不应退出详情页，path=%s active=%v", a.router.Path(), a.yamlEdit.active)
	}

	// 2. 改为不规范 YAML（未知字段 + 错误 kind），点击「应用」应先被本地校验拦下，不弹窗也不调用 kubectl。
	a.yamlEdit.draft = "apiVersion: v1\nkind: Service\nmetadata:\n  name: web\n  namespace: default\n"
	tt.Frame()
	if err := tt.Click("应用"); err != nil {
		t.Fatalf("点击应用失败：%v", err)
	}
	tt.Frame()
	if a.yamlEdit.confirm {
		t.Fatal("本地规范未通过时不应弹出确认框")
	}
	if len(a.yamlEdit.errors) == 0 || !tt.HasText("规范未通过") {
		t.Fatalf("应展示规范检查未通过提示，errors=%v", a.yamlEdit.errors)
	}
	if len(fc.dryRuns) != 0 || len(fc.applies) != 0 {
		t.Fatalf("本地校验失败不应调用 kubectl，dry=%d apply=%d", len(fc.dryRuns), len(fc.applies))
	}

	// 3. 恢复合法 YAML 并修改镜像，但模拟服务端 dry-run 拒绝：仍不能弹出确认框，也不能真正 apply。
	a.resetPodYAMLEdit()
	a.yamlEdit.draft = strings.Replace(a.yamlEdit.draft, "nginx:1.27", "nginx:1.28", 1)
	fc.dryErr = errors.New("Pod spec immutable field changed")
	tt.Frame()
	if err := tt.Click("应用"); err != nil {
		t.Fatalf("点击应用失败：%v", err)
	}
	tt.Frame()
	if a.yamlEdit.confirm || len(fc.dryRuns) != 1 || len(fc.applies) != 0 {
		t.Fatalf("dry-run 失败不应弹窗或执行 apply，confirm=%v dry=%d apply=%d", a.yamlEdit.confirm, len(fc.dryRuns), len(fc.applies))
	}
	if !tt.HasText("服务端规范校验未通过") {
		t.Errorf("应展示服务端校验错误条，实际文本：%v", tt.Texts())
	}

	// 4. 服务端 dry-run 通过后，弹出二次确认弹窗，展示 kubectl apply 命令；此时仍未执行真正 apply。
	fc.dryErr = nil
	if err := tt.Click("应用"); err != nil {
		t.Fatalf("点击应用失败：%v", err)
	}
	tt.Frame()
	if !a.yamlEdit.confirm {
		t.Fatal("规范检查通过后应弹出二次确认框")
	}
	if len(fc.applies) != 0 {
		t.Fatal("用户点击确认前不得执行真正 kubectl apply")
	}
	if !tt.HasText("应用 Pod YAML · staging") || !tt.HasText("kubectl --context staging -n default apply -f -") || !tt.HasText("确认执行 apply") {
		t.Fatalf("二次确认弹窗缺少关键信息，实际：%v", tt.Texts())
	}

	// 5. 弹窗里点「取消」：关闭弹窗，保留编辑内容，不执行 apply。
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("点击取消失败：%v", err)
	}
	tt.Frame()
	if a.yamlEdit.confirm || !a.yamlEdit.active || len(fc.applies) != 0 {
		t.Fatalf("弹窗取消后应留在编辑态且不执行 apply，confirm=%v active=%v apply=%d", a.yamlEdit.confirm, a.yamlEdit.active, len(fc.applies))
	}

	// 6. 再次点「应用」并在二次弹窗点击「确认执行 apply」：真正执行 kubectl apply，退出编辑态。
	if err := tt.Click("应用"); err != nil {
		t.Fatalf("再次点击应用失败：%v", err)
	}
	tt.Frame()
	if err := tt.Click("确认执行 apply"); err != nil {
		t.Fatalf("点击确认执行 apply 失败：%v", err)
	}
	tt.Frame()
	if len(fc.applies) != 1 || !strings.Contains(fc.applies[0], "nginx:1.28") {
		t.Fatalf("应使用编辑后的 YAML 执行一次 kubectl apply，实际：%v", fc.applies)
	}
	if a.yamlEdit.active || a.yamlEdit.confirm {
		t.Fatalf("应用成功后应退出编辑态，active=%v confirm=%v", a.yamlEdit.active, a.yamlEdit.confirm)
	}
}

// TestPodYAMLEditApplyFailurePreservesDraft 验证 kubectl apply 执行失败时留在编辑态并保留草稿。
func TestPodYAMLEditApplyFailurePreservesDraft(t *testing.T) {
	a, fc, tt := newYAMLTestApp(t)
	fc.applyErr = errors.New("forbidden: pods is forbidden")

	if err := tt.Click("编辑"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	edited := strings.Replace(a.yamlEdit.draft, "nginx:1.27", "nginx:1.29", 1)
	a.yamlEdit.draft = edited
	tt.Frame()

	if err := tt.Click("应用"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("确认执行 apply"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	if !a.yamlEdit.active {
		t.Fatal("apply 失败后应留在编辑态，方便用户继续修改")
	}
	if a.yamlEdit.draft != edited {
		t.Fatal("apply 失败后不应丢失用户编辑内容")
	}
	if len(a.yamlEdit.errors) == 0 || !strings.Contains(a.yamlEdit.errors[0], "forbidden") {
		t.Fatalf("应展示 apply 失败原因，实际：%v", a.yamlEdit.errors)
	}
}

// TestPodYAMLEditDemoModeAllowsLocalCheckOnly 验证演示模式下可编辑并做本地规范检查，但不能触发集群 apply。
func TestPodYAMLEditDemoModeAllowsLocalCheckOnly(t *testing.T) {
	a := newApp()
	a.ensurePods(nil)
	pod := a.Pods[0]
	a.router = ui.NewRouter("/pod/" + pod.Namespace + "/" + pod.Name)
	a.detailTab = 1
	tt := ui.NewTester(a.view, 1200, 800)

	if err := tt.Click("编辑"); err != nil {
		t.Fatalf("演示模式应允许进入编辑态：%v", err)
	}
	tt.Frame()
	if err := tt.Click("检查规范"); err != nil {
		t.Fatalf("点击检查规范失败：%v", err)
	}
	tt.Frame()
	if a.yamlEdit.check.draft != a.yamlEdit.draft || !tt.HasText("规范已通过") {
		t.Fatalf("演示模式下合法 YAML 应通过本地规范检查，errors=%v", a.yamlEdit.errors)
	}
	// 点击「应用」被禁用，不会弹确认框。
	_ = tt.Click("应用")
	tt.Frame()
	if a.yamlEdit.confirm {
		t.Fatal("演示模式不应弹出集群应用确认框")
	}
	a.yamlEdit.draft += "\n# 修改"
	tt.Frame()
	if a.yamlEdit.check.draft != "" || tt.HasText("规范已通过") {
		t.Fatal("修改草稿后仍显示上一次校验结果")
	}
}

// TestPodYAMLEditLayoutAndTyping 验证编辑态工具栏对齐、键盘输入触发脏状态，以及切换 Pod 时重置编辑态。
func TestPodYAMLEditLayoutAndTyping(t *testing.T) {
	a, _, tt := newYAMLTestApp(t)

	if err := tt.Click("编辑"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// 工具栏按钮应水平对齐在同一行，高度一致。
	var rects []ui.Rect
	for _, label := range []string{"取消", "重置", "检查规范", "应用"} {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("未找到工具栏按钮 %q", label)
		}
		rects = append(rects, r)
	}
	for i := 1; i < len(rects); i++ {
		if rects[i].Y != rects[0].Y || rects[i].H != rects[0].H {
			t.Errorf("按钮 %d 与首按钮未对齐：got=%+v wantY=%v wantH=%v", i, rects[i], rects[0].Y, rects[0].H)
		}
		if rects[i].X <= rects[i-1].X {
			t.Errorf("按钮 %d 应在前一个按钮右侧：prev=%+v cur=%+v", i, rects[i-1], rects[i])
		}
	}

	// 进入编辑态后编辑器已自动聚焦，直接键入应更新草稿并显示「已修改」。
	before := a.yamlEdit.draft
	tt.Type("# note\n")
	tt.Frame()
	if a.yamlEdit.draft == before || !tt.HasText("已修改") {
		t.Fatalf("键入后应更新草稿并标记已修改，draftChanged=%v texts=%v", a.yamlEdit.draft != before, tt.Texts())
	}

	// 切换到其它 Pod 时应自动退出编辑态，不把当前草稿带过去。
	a.router.Push("/pod/default/other")
	tt.Frame()
	if a.yamlEdit.active && a.yamlEdit.key == "default/web" {
		// 切回 YAML 面板触发不同 Pod 时的自动清理。
		a.Pods = append(a.Pods, corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "other", Namespace: "default"}})
		tt.Frame()
		if a.yamlEdit.active {
			t.Fatal("切换到其他 Pod 后应重置旧 Pod 的 YAML 编辑态")
		}
	}
}
