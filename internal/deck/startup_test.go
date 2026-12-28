package deck

import (
	"context"
	"errors"
	"kks/internal/k8s"
	"kks/internal/ui/kit"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/kubernetes/fake"
	"kks/internal/service"
)

func TestWelcome(t *testing.T) {
	a := newWindowApp()
	a.restoreConfig(t.TempDir(), nil)
	tt := ui.NewTester(a.view, 900, 600)
	tt.Advance(time.Second)
	tt.Frame()
	if !tt.HasText("选择配置文件") || tt.HasText("概览") || a.startupError != "" {
		t.Fatal(tt.Texts(), a.startupError)
	}
	if err := tt.Click("体验演示"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	tt.Frame()
	if !tt.HasText("概览") {
		t.Fatal(tt.Texts())
	}
	if _, err := os.Stat(a.cacheFile); !os.IsNotExist(err) {
		t.Fatal("演示不应写入配置路径")
	}
}

func TestConfigCache(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "k3s.yaml")
	const config = `apiVersion: v1
kind: Config
current-context: local
contexts:
- name: local
  context: {cluster: test, user: test}
clusters:
- name: test
  cluster: {server: "https://127.0.0.1:6443"}
users:
- name: test
  user: {token: example}
`
	if err := os.WriteFile(path, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	a := newWindowApp()
	a.restoreConfig(dir, nil)
	invalid := filepath.Join(dir, "bad")
	if err := os.WriteFile(invalid, []byte("not a config"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBECONFIG", path)
	if service.ConfigPaths()[0] != path {
		t.Fatal("未优先检查环境变量")
	}
	a.localConfigs = service.DiscoverConfigs([]string{invalid, dir, path, path, filepath.Join(dir, "missing")})
	if len(a.localConfigs) != 1 || a.localConfigs[0].Name != "K3s · local" {
		t.Fatal(a.localConfigs)
	}
	tt := ui.NewTester(a.view, 900, 600)
	tt.Advance(time.Second)
	tt.Frame()
	if !tt.HasText("直接连接") || !tt.HasText("K3s · local") {
		t.Fatal(tt.Texts())
	}
	a.connectConfig(a.localConfigs[0].Path)
	data, err := os.ReadFile(a.cacheFile)
	if err != nil || string(data) != path {
		t.Fatal("缓存应只包含路径", err)
	}
	b := newWindowApp()
	b.restoreConfig(dir, nil)
	if b.client == nil || b.client.Config().Name != "local" {
		t.Fatal("未恢复配置", b.startupError)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	old := b.client
	if b.openConfig(path) == nil || b.client != old {
		t.Fatal("加载失败应保留当前集群")
	}
	c := newWindowApp()
	c.restoreConfig(dir, nil)
	if c.mgr != nil || c.startupError == "" {
		t.Fatal("配置失效应提示重新选择")
	}
}

func TestClearCache(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config")
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	a := newApp()
	a.restoreConfig(dir, nil)
	if err := a.rememberConfig(path); err != nil {
		t.Fatal(err)
	}
	client := a.client
	a.openPage("/settings")
	tt := ui.NewTester(a.view, 900, 600)
	a.logCache.key, a.yamlCache.key = "old", "old"
	tt.Scroll(450, 300, 0, 200)
	if err := tt.Click("清除缓存"); err != nil {
		t.Fatal(err)
	}
	if a.client != client || a.logCache.key != "" || a.yamlCache.key != "" {
		t.Fatal("应清除详情缓存并保留连接")
	}
	if _, err := os.Stat(a.cacheFile); !os.IsNotExist(err) {
		t.Fatal("路径缓存未删除")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "original" {
		t.Fatal("配置文件不应变化")
	}
	b := newWindowApp()
	b.restoreConfig(dir, nil)
	if b.mgr != nil || b.startupError != "" {
		t.Fatal("重启应返回选择页")
	}
}

func TestRefreshAll(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, 900, 600)
	a.search = "api"
	a.Pods = nil
	a.Nodes = nil
	a.Namespaces = nil
	a.Events = nil
	a.clusters = nil
	a.Deployments = nil
	a.yamlCache.key, a.logCache.key = "old", "old"
	if err := tt.Click("刷新全部数据"); err != nil {
		t.Fatal(err)
	}
	if len(a.Pods) == 0 || len(a.Nodes) == 0 || len(a.Namespaces) == 0 || len(a.Events) == 0 || len(a.clusters) == 0 || a.Deployments == nil {
		t.Fatal("未重新获取所有资源")
	}
	if a.search != "api" || a.router.Path() != "/overview" || a.yamlCache.key != "" || a.logCache.key != "" {
		t.Fatal("应保留页面和筛选并清除详情缓存")
	}
}

func TestWelcomeIconStable(t *testing.T) {
	a := newWindowApp()
	tt := ui.NewTester(a.view, 900, 600)
	tt.Advance(time.Second)
	tt.Frame()
	icon, ok := tt.Find("集群核心")
	if !ok {
		t.Fatal("未显示集群核心")
	}
	tt.Move(icon.X+icon.W/2, icon.Y+icon.H/2)
	a.connecting = true
	tt.Advance(time.Second)
	tt.Frame()
	if !tt.HasText("正在加载集群资源…") {
		t.Fatal(tt.Texts())
	}
	a.connecting = false
	tt.Move(0, 0)
	tt.Frame()
	if r, _ := tt.Find("集群核心"); r != icon {
		t.Fatal("悬停和连接时启动图标应保持固定")
	}
}

func TestLocalConfigHover(t *testing.T) {
	a := newWindowApp()
	a.localConfigs = []service.LocalConfig{{Name: "Kubernetes · local", Path: "/config"}, {Name: "K3s · default", Path: "/k3s.yaml"}}
	tt := ui.NewTester(a.view, 900, 600)
	tt.SetScale(1)
	tt.Advance(time.Second)
	tt.Frame()
	first, _ := tt.Find(a.localConfigs[0].Name)
	second, _ := tt.Find(a.localConfigs[1].Name)
	settle := func() { tt.Frame(); tt.Advance(time.Second); tt.Frame() }
	pixel := func() uint32 { r, _, _, _ := tt.Image().At(230, int(first.Y)+5).RGBA(); return r }
	before := pixel()
	tt.Move(first.X+10, first.Y+5)
	settle()
	if pixel() == before {
		t.Fatal("悬停应高亮配置")
	}
	button, _ := tt.Find("直接连接 " + a.localConfigs[0].Name)
	tt.Move(button.X+10, button.Y+10)
	settle()
	if pixel() == before {
		t.Fatal("移到连接按钮时应保持高亮")
	}
	if r, _ := tt.Find(a.localConfigs[1].Name); r != second {
		t.Fatal("不应推移相邻配置")
	}
	tt.Move(5, 5)
	settle()
	if pixel() != before {
		t.Fatal("移出应恢复背景")
	}
}

func TestNoticeTheme(t *testing.T) {
	for _, p := range []*kit.Palette{&kit.LightPal, &kit.DarkPal} {
		a := newApp()
		a.setDark(p.Dark)
		a.notice = "缓存已清除"
		tt := ui.NewTester(a.view, 900, 600)
		tt.SetScale(1)
		tt.Advance(400 * time.Millisecond)
		tt.Frame()
		r, ok := tt.Find("缓存已清除")
		if !ok {
			t.Fatal("没有提示")
		}
		got := tt.Image().RGBAAt(int(r.X)-5, int(r.Y+r.H/2))
		if got.R != p.Sheet.R || got.G != p.Sheet.G || got.B != p.Sheet.B {
			t.Errorf("深色=%v 提示背景 %v，预期 %v", p.Dark, got, p.Sheet)
		}
	}
}

type testMetricsClient struct {
	k8s.ClusterClient
	err error
}

func (m *testMetricsClient) NodeMetrics(context.Context) (k8s.ClusterUsage, error) {
	return k8s.ClusterUsage{Cores: 1, MemBytes: 1 << 30}, m.err
}

func (m *testMetricsClient) PodMetrics(context.Context) (map[string]k8s.PodUsage, error) {
	return nil, m.err
}
func TestRefreshMetricsRecovery(t *testing.T) {
	a := newApp()
	client := &testMetricsClient{a.client, errors.New("暂时不可用")}
	a.client = client
	a.samples = nil
	a.refresh()
	if a.metricsErr == "" || len(a.samples) != 0 || a.notice != "集群资源已刷新，暂时无法获取利用率" {
		t.Fatal(a.metricsErr, a.notice)
	}
	client.err = nil
	a.refresh()
	if a.metricsErr != "" || len(a.samples) != 1 || a.samples[0].CPU <= 0 || a.samples[0].Mem <= 0 {
		t.Fatal(a.metricsErr, a.samples)
	}
	client.err = errors.New("暂时不可用")
	a.refresh()
	if len(a.samples) != 1 {
		t.Fatal("采样失败不应清空已有数据")
	}
}

func TestMetricsCache(t *testing.T) {
	dir := t.TempDir()
	a := newWindowApp()
	a.restoreConfig(dir, nil)
	a.client = &testMetricsClient{ClusterClient: k8s.NewMockCluster("one")}
	now := time.Now()
	a.samples = []service.UsageSample{{At: now.Add(-2 * time.Hour), CPU: .4}, {At: now.Add(-time.Minute), CPU: .3, Mem: .6}}
	a.saveSamples()
	b := newWindowApp()
	b.restoreConfig(dir, nil)
	b.client = &testMetricsClient{ClusterClient: k8s.NewMockCluster("two")}
	b.restoreSamples()
	if len(b.samples) != 0 {
		t.Fatal("集群缓存混用")
	}
	b.client = a.client
	b.restoreSamples()
	if len(b.samples) != 1 || b.samples[0].CPU != .3 || b.samples[0].Mem != .6 {
		t.Fatal(b.samples)
	}
	b.clearCache()
	b.restoreSamples()
	if len(b.samples) != 0 {
		t.Fatal("清除缓存后仍恢复了历史")
	}
}

func TestPodActionCancel(t *testing.T) {
	a := newApp()
	a.ensurePods(nil)
	p := a.Pods[0]
	other := p
	other.Namespace = "other"
	a.Pods = append(a.Pods, other)
	a.openPage("/pod/other/" + p.Name)
	a.podAction = podActionState{confirm: true, action: "删除", title: "删除 Pod", plan: k8s.PodAction{Message: "other/" + p.Name}}
	tt := ui.NewTester(a.view, 900, 600)
	if !tt.HasText("Pod · other") || !tt.HasText("取消") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	if a.podAction.confirm || a.podAction.busy {
		t.Fatal("取消不应启动操作")
	}
}

func TestPodListActions(t *testing.T) {
	a := newApp()
	a.ensurePods(nil)
	a.client = &testMetricsClient{ClusterClient: a.client}
	a.openPage("/pods")
	pod := &a.Pods[0]
	pod.UID = "test-uid"
	for i := range pod.OwnerReferences {
		pod.OwnerReferences[i].Controller = new(true)
		pod.OwnerReferences[i].UID = "owner"
	}
	tt := ui.NewTester(a.view, 1440, 900)
	target := pod.Namespace + "/" + pod.Name
	for _, action := range []string{"重启", "删除"} {
		if err := tt.Click("操作 Pod " + target); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		// 每次打开菜单都在播展开动画（动画进行中会持续请求新帧），播完应静止。
		if !tt.FramePending() {
			t.Error("菜单展开动画没有播放")
		}
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
		if err := tt.Click(action + " Pod"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !a.podAction.confirm || !tt.HasText(target) || a.router.Path() != "/pods" {
			t.Fatalf("操作应在原列表确认目标 %q，实际 %v", target, tt.Texts())
		}
		if err := tt.Click("取消"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	if err := tt.Click(pod.Name + " " + pod.Namespace); err != nil {
		t.Fatal(err)
	}
	if a.router.Path() != "/pod/"+target {
		t.Fatal("点击数据区应进入详情")
	}
}

// TestPodSelection 验证右键菜单选中、批量操作条与全选/取消。
func TestPodSelection(t *testing.T) {
	a := newApp()
	a.ensurePods(nil)
	a.client = &testMetricsClient{ClusterClient: a.client}
	a.openPage("/pods")
	tt := ui.NewTester(a.view, 1440, 900)
	// 找一个 Job 的 Pod：重启/停止不支持，删除可以，用于验证禁用。
	var job *corev1.Pod
	for i := range a.Pods {
		if strings.Contains(a.Pods[i].Name, "job") {
			job = &a.Pods[i]
			break
		}
	}
	if job == nil {
		t.Fatal("演示数据里没有 Job Pod")
	}
	job.UID = "test-uid"
	// 右键只弹菜单，不直接改选区。
	if err := tt.RightClick(job.Name + " " + job.Namespace); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.podSelected(job) || tt.HasText("已选 1 个 Pod") {
		t.Fatal("右键本身不应选中或出现批量条")
	}
	if !tt.HasText("选中 Pod") || !tt.HasText("全选") {
		t.Fatal("右键菜单应有「选中 Pod」和「全选」")
	}
	// 点「选中 Pod」后才选中并出现批量操作条。
	if err := tt.Click("选中 Pod"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.podSelected(job) || !tt.HasText("已选 1 个 Pod") {
		t.Fatal("点「选中 Pod」应选中该行并出现批量条")
	}
	// Job 不支持重启/停止：按钮禁用，点了不应弹确认。
	if err := tt.Click("重启选中"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.podAction.confirm {
		t.Fatal("不可重启的 Pod 不应弹批量确认")
	}
	// 删除可用：弹确认后取消。
	if err := tt.Click("删除选中"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.podAction.confirm || !tt.HasText("删除 1 个") {
		t.Fatal("删除应弹批量确认")
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.podAction.confirm || a.podAction.busy {
		t.Fatal("取消不应启动操作")
	}
	// 已选中的行右键变成「取消选中」。
	if err := tt.RightClick(job.Name + " " + job.Namespace); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("取消选中") {
		t.Fatal("已选中行的右键菜单应是「取消选中」")
	}
	if err := tt.Click("取消选中"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.podSelected(job) || !tt.HasText("筛选状态") {
		t.Fatal("取消选中应回到筛选栏")
	}
	// 重新选中后用批量条的「取消选择」清空。
	if err := tt.RightClick(job.Name + " " + job.Namespace); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("选中 Pod"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("取消选择"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.podSel) != 0 || !tt.HasText("筛选状态") {
		t.Fatal("取消选择应清空选区并回到筛选栏")
	}
	// 右键菜单里的全选。
	if err := tt.RightClick(a.Pods[0].Name + " " + a.Pods[0].Namespace); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("全选"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got, want := len(a.selectedPods()), len(a.Pods); got != want {
		t.Fatalf("全选应选中 %d 个，实际 %d", want, got)
	}
	if err := tt.Click("取消选择"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.podSel) != 0 {
		t.Fatal("取消选择应清空选区")
	}
}

// TestPodBatchActions 验证勾选两个 Pod 后批量重启：确认一次、逐个执行、汇报并清空选区。
func TestPodBatchActions(t *testing.T) {
	a := newApp()
	a.ensurePods(nil)
	a.client = &testMetricsClient{ClusterClient: a.client}
	a.openPage("/pods")
	for i := 0; i < 2; i++ {
		a.Pods[i].UID = "test-uid"
		for j := range a.Pods[i].OwnerReferences {
			a.Pods[i].OwnerReferences[j].Controller = new(true)
			a.Pods[i].OwnerReferences[j].UID = "owner"
		}
	}
	tt := ui.NewTester(a.view, 1440, 900)
	first, second := &a.Pods[0], &a.Pods[1]
	// 菜单里选中第一个，再勾上第二个。
	if err := tt.RightClick(first.Name + " " + first.Namespace); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("选中 Pod"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("选中 Pod " + second.Namespace + "/" + second.Name); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := len(a.selectedPods()); got != 2 {
		t.Fatalf("应选中 2 个，实际 %d", got)
	}
	// 批量重启：一次确认，按钮带数量。
	if err := tt.Click("重启选中"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.podAction.confirm || !tt.HasText("重启 2 个") {
		t.Fatalf("应弹批量确认，实际 %v", tt.Texts())
	}
	if err := tt.Click("重启 2 个"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 40 && (a.podAction.busy || a.podAction.confirm); i++ {
		tt.Advance(50 * time.Millisecond)
		tt.Frame()
	}
	tt.Frame()
	if a.podAction.busy || a.podAction.confirm {
		t.Fatal("批量操作未完成")
	}
	if len(a.podSel) != 0 || !tt.HasText("筛选状态") {
		t.Error("完成后应清空选区并回到筛选栏")
	}
	// 两个驱逐请求都发到了集群。
	evictions := 0
	for _, act := range a.client.Kubernetes().(*fake.Clientset).Actions() {
		if act.GetSubresource() == "eviction" {
			evictions++
		}
	}
	if evictions != 2 {
		t.Errorf("应执行 2 次驱逐，实际 %d", evictions)
	}
}

func TestReturnToWelcome(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("KUBECONFIG", "")
	path := filepath.Join(dir, "custom.yaml")
	if err := os.WriteFile(path, []byte(`apiVersion: v1
kind: Config
current-context: private
contexts:
- name: private
  context: {cluster: private}
clusters:
- name: private
  cluster: {server: "https://localhost:6443"}
`), 0600); err != nil {
		t.Fatal(err)
	}
	a := newApp()
	a.restoreConfig(dir, nil)
	if err := a.rememberConfig(path); err != nil {
		t.Fatal(err)
	}
	a.openPage("/settings")
	tt := ui.NewTester(a.view, 900, 600)
	for i := 0; i < 2; i++ {
		if err := tt.Click("返回启动页"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		if a.client != nil || a.mgr != nil || !tt.HasText("选择配置文件") || len(a.localConfigs) == 0 || a.localConfigs[0].Path != path || !tt.HasText("上次使用 · Kubernetes · private") {
			t.Fatal(tt.Texts())
		}
		for _, cfg := range a.localConfigs[1:] {
			if cfg.Path == path {
				t.Fatal("重复配置")
			}
		}
		if err := tt.Click("体验演示"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		if !tt.HasText("概览") || a.router.Path() != "/overview" {
			t.Fatal(tt.Texts())
		}
		a.openPage("/settings")
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		t.Setenv("KUBECONFIG", path)
	}
}

func TestWelcomeTitleBarRightInset(t *testing.T) {
	a := newWindowApp()
	a.restoreConfig(t.TempDir(), nil)
	const width = 900
	tt := ui.NewTester(a.view, width, 600)
	find := func(text string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(text)
		if !ok {
			t.Fatalf("未找到 %q：%v", text, tt.Texts())
		}
		return r
	}

	// macOS：左侧为红绿灯，右侧无窗口按钮。
	tt.SetTitleBar(ui.TitleBar{Height: 54, Left: 78, Right: 0})
	tt.Advance(time.Second)
	tt.Frame()
	macTitle := find("KKS")
	macLang := find("简体中文")
	if macTitle.X != 86 {
		t.Fatalf("macOS 标题左边缘应避开红绿灯为 86，实际 %.1f", macTitle.X)
	}

	// Windows：右侧为最小化/最大化/关闭按钮（共 138 DIP），语言选择器应完整避让。
	const rightControls = float32(138)
	tt.SetTitleBar(ui.TitleBar{Height: 54, Left: 0, Right: rightControls, Bottom: 54})
	tt.Frame()
	winTitle := find("KKS")
	winLang := find("简体中文")
	if winTitle.X != 20 {
		t.Fatalf("Windows 标题左边缘应为 20，实际 %.1f", winTitle.X)
	}
	// 下拉框内“简体中文”右侧还有 8pt 间距 + 14pt 箭头 + 12pt 内边距 = 34pt，总右边缘必须留在窗口按钮区左侧。
	triggerRight := winLang.X + winLang.W + 34
	if triggerRight > width-rightControls {
		t.Fatalf("Windows 启动页语言选择器右边缘 %.1f 与窗口按钮区 [%.1f, %d] 重叠", triggerRight, width-rightControls, width)
	}
	if shift := macLang.X - winLang.X; shift < rightControls-24 {
		t.Fatalf("Windows 启动页语言选择器未按窗口按钮宽度左移：mac=%.1f win=%.1f shift=%.1f", macLang.X, winLang.X, shift)
	}
}
