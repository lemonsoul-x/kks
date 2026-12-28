package deck_test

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
	"kks/internal/service"

	"kks/internal/deck"
)

func TestWelcome(t *testing.T) {
	a := deck.NewWindowApp()
	a.RestoreConfig(t.TempDir(), nil)
	tt := ui.NewTester(a.View, 900, 600)
	settleView(tt)
	if !tt.HasText("选择配置文件") || tt.HasText("概览") || a.StartupError != "" {
		t.Fatal(tt.Texts(), a.StartupError)
	}
	if tt.HasText("体验演示") || a.Client != nil || a.Mgr != nil || len(a.Pods) > 0 || len(a.Samples) > 0 {
		t.Fatal("未选择配置时应停留在启动页，不能加载集群或指标")
	}
	if _, err := os.Stat(a.CacheFile); !os.IsNotExist(err) {
		t.Fatal("未连接时不应写入配置路径")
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
	a := deck.NewWindowApp()
	a.RestoreConfig(dir, nil)
	invalid := filepath.Join(dir, "bad")
	if err := os.WriteFile(invalid, []byte("not a config"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBECONFIG", path)
	if service.ConfigPaths()[0] != path {
		t.Fatal("未优先检查环境变量")
	}
	a.LocalConfigs = service.DiscoverConfigs([]string{invalid, dir, path, path, filepath.Join(dir, "missing")})
	if len(a.LocalConfigs) != 1 || a.LocalConfigs[0].Name != "K3s · local" {
		t.Fatal(a.LocalConfigs)
	}
	tt := ui.NewTester(a.View, 900, 600)
	settleView(tt)
	requireText(t, tt, "直接连接", "K3s · local")
	a.ConnectConfig(a.LocalConfigs[0].Path)
	data, err := os.ReadFile(a.CacheFile)
	if err != nil || string(data) != path {
		t.Fatal("缓存应只包含路径", err)
	}
	b := deck.NewWindowApp()
	b.RestoreConfig(dir, nil)
	if b.Client == nil || b.Client.Config().Name != "local" {
		t.Fatal("未恢复配置", b.StartupError)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	old := b.Client
	if b.OpenConfig(path) == nil || b.Client != old {
		t.Fatal("加载失败应保留当前集群")
	}
	c := deck.NewWindowApp()
	c.RestoreConfig(dir, nil)
	if c.Mgr != nil || c.StartupError == "" {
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
	a.RestoreConfig(dir, nil)
	if err := a.RememberConfig(path); err != nil {
		t.Fatal(err)
	}
	client := a.Client
	a.OpenPage("/settings")
	tt := ui.NewTester(a.View, 900, 600)
	a.LogCache.Key, a.YAMLCache.Key = "old", "old"
	tt.Scroll(450, 300, 0, 200)
	mustClick(t, tt, "清除缓存")
	if a.Client != client || a.LogCache.Key != "" || a.YAMLCache.Key != "" {
		t.Fatal("应清除详情缓存并保留连接")
	}
	if _, err := os.Stat(a.CacheFile); !os.IsNotExist(err) {
		t.Fatal("路径缓存未删除")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "original" {
		t.Fatal("配置文件不应变化")
	}
	b := deck.NewWindowApp()
	b.RestoreConfig(dir, nil)
	if b.Mgr != nil || b.StartupError != "" {
		t.Fatal("重启应返回选择页")
	}
}

func TestRefreshAll(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.View, 900, 600)
	a.Search = "api"
	a.Pods = nil
	a.Nodes = nil
	a.Namespaces = nil
	a.Events = nil
	a.Clusters = nil
	a.Deployments = nil
	a.YAMLCache.Key, a.LogCache.Key = "old", "old"
	mustClick(t, tt, "刷新全部数据")
	if len(a.Pods) == 0 || len(a.Nodes) == 0 || len(a.Namespaces) == 0 || len(a.Events) == 0 || len(a.Clusters) == 0 || a.Deployments == nil {
		t.Fatal("未重新获取所有资源")
	}
	if a.Search != "api" || a.Router.Path() != "/overview" || a.YAMLCache.Key != "" || a.LogCache.Key != "" {
		t.Fatal("应保留页面和筛选并清除详情缓存")
	}
}

func TestWelcomeIconStable(t *testing.T) {
	a := deck.NewWindowApp()
	tt := ui.NewTester(a.View, 900, 600)
	settleView(tt)
	icon := mustFind(t, tt, "集群核心")
	tt.Move(icon.X+icon.W/2, icon.Y+icon.H/2)
	a.Connecting = true
	settleView(tt)
	requireText(t, tt, "正在加载集群资源…")
	a.Connecting = false
	tt.Move(0, 0)
	tt.Frame()
	if r, _ := tt.Find("集群核心"); r != icon {
		t.Fatal("悬停和连接时启动图标应保持固定")
	}
}

func TestLocalConfigHover(t *testing.T) {
	a := deck.NewWindowApp()
	a.LocalConfigs = []service.LocalConfig{{Name: "Kubernetes · local", Path: "/config"}, {Name: "K3s · default", Path: "/k3s.yaml"}}
	tt := ui.NewTester(a.View, 900, 600)
	tt.SetScale(1)
	settleView(tt)
	first, _ := tt.Find(a.LocalConfigs[0].Name)
	second, _ := tt.Find(a.LocalConfigs[1].Name)
	settle := func() { tt.Frame(); tt.Advance(time.Second); tt.Frame() }
	pixel := func() uint32 { r, _, _, _ := tt.Image().At(230, int(first.Y)+5).RGBA(); return r }
	before := pixel()
	tt.Move(first.X+10, first.Y+5)
	settle()
	if pixel() == before {
		t.Fatal("悬停应高亮配置")
	}
	button, _ := tt.Find("直接连接 " + a.LocalConfigs[0].Name)
	tt.Move(button.X+10, button.Y+10)
	settle()
	if pixel() == before {
		t.Fatal("移到连接按钮时应保持高亮")
	}
	if r, _ := tt.Find(a.LocalConfigs[1].Name); r != second {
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
		a.SetDark(p.Dark)
		a.Notice = "缓存已清除"
		tt := ui.NewTester(a.View, 900, 600)
		tt.SetScale(1)
		tt.Advance(400 * time.Millisecond)
		tt.Frame()
		r := mustFind(t, tt, "缓存已清除")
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
	client := &testMetricsClient{a.Client, errors.New("暂时不可用")}
	a.Client = client
	a.Samples = nil
	a.Refresh()
	if a.MetricsErr == "" || len(a.Samples) != 0 || a.Notice != "集群资源已刷新，暂时无法获取利用率" {
		t.Fatal(a.MetricsErr, a.Notice)
	}
	client.err = nil
	a.Refresh()
	if a.MetricsErr != "" || len(a.Samples) != 1 || a.Samples[0].CPU <= 0 || a.Samples[0].Mem <= 0 {
		t.Fatal(a.MetricsErr, a.Samples)
	}
	client.err = errors.New("暂时不可用")
	a.Refresh()
	if len(a.Samples) != 1 {
		t.Fatal("采样失败不应清空已有数据")
	}
}

func TestMetricsCache(t *testing.T) {
	dir := t.TempDir()
	a := deck.NewWindowApp()
	a.RestoreConfig(dir, nil)
	a.Client = &testMetricsClient{ClusterClient: newTestCluster("one")}
	now := time.Now()
	a.Samples = []service.UsageSample{{At: now.Add(-2 * time.Hour), CPU: .4}, {At: now.Add(-time.Minute), CPU: .3, Mem: .6}}
	a.SaveSamples()
	b := deck.NewWindowApp()
	b.RestoreConfig(dir, nil)
	b.Client = &testMetricsClient{ClusterClient: newTestCluster("two")}
	b.RestoreSamples()
	if len(b.Samples) != 0 {
		t.Fatal("集群缓存混用")
	}
	b.Client = a.Client
	b.RestoreSamples()
	if len(b.Samples) != 1 || b.Samples[0].CPU != .3 || b.Samples[0].Mem != .6 {
		t.Fatal(b.Samples)
	}
	b.ClearCache()
	b.RestoreSamples()
	if len(b.Samples) != 0 {
		t.Fatal("清除缓存后仍恢复了历史")
	}
}

func TestPodActionCancel(t *testing.T) {
	a := newLoadedApp()
	p := a.Pods[0]
	other := p
	other.Namespace = "other"
	a.Pods = append(a.Pods, other)
	a.OpenPage("/pod/other/" + p.Name)
	a.PodAction = deck.PodActionState{Confirm: true, Action: "删除", Title: "删除 Pod", Plan: k8s.PodAction{Message: "other/" + p.Name}}
	tt := ui.NewTester(a.View, 900, 600)
	requireText(t, tt, "Pod · other", "取消")
	mustClick(t, tt, "取消")
	if a.PodAction.Confirm || a.PodAction.Busy {
		t.Fatal("取消不应启动操作")
	}
}

func TestPodListActions(t *testing.T) {
	a := newLoadedApp()
	a.Client = &testMetricsClient{ClusterClient: a.Client}
	a.OpenPage("/pods")
	pod := &a.Pods[0]
	pod.UID = "test-uid"
	for i := range pod.OwnerReferences {
		pod.OwnerReferences[i].Controller = new(true)
		pod.OwnerReferences[i].UID = "owner"
	}
	tt := ui.NewTester(a.View, 1440, 900)
	target := pod.Namespace + "/" + pod.Name
	for _, action := range []string{"重启", "删除"} {
		mustClick(t, tt, "操作 Pod "+target)
		tt.Frame()
		// 每次打开菜单都在播展开动画（动画进行中会持续请求新帧），播完应静止。
		if !tt.FramePending() {
			t.Error("菜单展开动画没有播放")
		}
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
		mustClick(t, tt, action+" Pod")
		tt.Frame()
		if !a.PodAction.Confirm || !tt.HasText(target) || a.Router.Path() != "/pods" {
			t.Fatalf("操作应在原列表确认目标 %q，实际 %v", target, tt.Texts())
		}
		mustClick(t, tt, "取消")
		tt.Frame()
	}
	mustClick(t, tt, pod.Name+" "+pod.Namespace)
	if a.Router.Path() != "/pod/"+target {
		t.Fatal("点击数据区应进入详情")
	}
}

// TestPodSelection 验证右键菜单选中、批量操作条与全选/取消。
func TestPodSelection(t *testing.T) {
	a := newLoadedApp()
	a.Client = &testMetricsClient{ClusterClient: a.Client}
	a.OpenPage("/pods")
	tt := ui.NewTester(a.View, 1440, 900)
	// 找一个 Job 的 Pod：重启/停止不支持，删除可以，用于验证禁用。
	var job *corev1.Pod
	for i := range a.Pods {
		if strings.Contains(a.Pods[i].Name, "job") {
			job = &a.Pods[i]
			break
		}
	}
	if job == nil {
		t.Fatal("测试数据里没有 Job Pod")
	}
	job.UID = "test-uid"
	// 右键只弹菜单，不直接改选区。
	if err := tt.RightClick(job.Name + " " + job.Namespace); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.PodSelected(job) || tt.HasText("已选 1 个 Pod") {
		t.Fatal("右键本身不应选中或出现批量条")
	}
	if !tt.HasText("选中 Pod") || !tt.HasText("全选") {
		t.Fatal("右键菜单应有「选中 Pod」和「全选」")
	}
	// 点「选中 Pod」后才选中并出现批量操作条。
	mustClick(t, tt, "选中 Pod")
	tt.Frame()
	if !a.PodSelected(job) || !tt.HasText("已选 1 个 Pod") {
		t.Fatal("点「选中 Pod」应选中该行并出现批量条")
	}
	// Job 不支持重启/停止：按钮禁用，点了不应弹确认。
	mustClick(t, tt, "重启选中")
	tt.Frame()
	if a.PodAction.Confirm {
		t.Fatal("不可重启的 Pod 不应弹批量确认")
	}
	// 删除可用：弹确认后取消。
	mustClick(t, tt, "删除选中")
	tt.Frame()
	if !a.PodAction.Confirm || !tt.HasText("删除 1 个") {
		t.Fatal("删除应弹批量确认")
	}
	mustClick(t, tt, "取消")
	tt.Frame()
	if a.PodAction.Confirm || a.PodAction.Busy {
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
	mustClick(t, tt, "取消选中")
	tt.Frame()
	if a.PodSelected(job) || !tt.HasText("筛选状态") {
		t.Fatal("取消选中应回到筛选栏")
	}
	// 重新选中后用批量条的「取消选择」清空。
	if err := tt.RightClick(job.Name + " " + job.Namespace); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	mustClick(t, tt, "选中 Pod")
	tt.Frame()
	mustClick(t, tt, "取消选择")
	tt.Frame()
	if len(a.PodSel) != 0 || !tt.HasText("筛选状态") {
		t.Fatal("取消选择应清空选区并回到筛选栏")
	}
	// 右键菜单里的全选。
	if err := tt.RightClick(a.Pods[0].Name + " " + a.Pods[0].Namespace); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	mustClick(t, tt, "全选")
	tt.Frame()
	if got, want := len(a.SelectedPods()), len(a.Pods); got != want {
		t.Fatalf("全选应选中 %d 个，实际 %d", want, got)
	}
	mustClick(t, tt, "取消选择")
	tt.Frame()
	if len(a.PodSel) != 0 {
		t.Fatal("取消选择应清空选区")
	}
}

// TestPodBatchActions 验证勾选两个 Pod 后批量重启：确认一次、逐个执行、汇报并清空选区。
func TestPodBatchActions(t *testing.T) {
	a := newLoadedApp()
	a.Client = &testMetricsClient{ClusterClient: a.Client}
	a.OpenPage("/pods")
	for i := 0; i < 2; i++ {
		a.Pods[i].UID = "test-uid"
		for j := range a.Pods[i].OwnerReferences {
			a.Pods[i].OwnerReferences[j].Controller = new(true)
			a.Pods[i].OwnerReferences[j].UID = "owner"
		}
	}
	tt := ui.NewTester(a.View, 1440, 900)
	first, second := &a.Pods[0], &a.Pods[1]
	// 菜单里选中第一个，再勾上第二个。
	if err := tt.RightClick(first.Name + " " + first.Namespace); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	mustClick(t, tt, "选中 Pod")
	tt.Frame()
	mustClick(t, tt, "选中 Pod "+second.Namespace+"/"+second.Name)
	tt.Frame()
	if got := len(a.SelectedPods()); got != 2 {
		t.Fatalf("应选中 2 个，实际 %d", got)
	}
	// 批量重启：一次确认，按钮带数量。
	mustClick(t, tt, "重启选中")
	tt.Frame()
	if !a.PodAction.Confirm || !tt.HasText("重启 2 个") {
		t.Fatalf("应弹批量确认，实际 %v", tt.Texts())
	}
	mustClick(t, tt, "重启 2 个")
	for i := 0; i < 40 && (a.PodAction.Busy || a.PodAction.Confirm); i++ {
		tt.Advance(50 * time.Millisecond)
		tt.Frame()
	}
	tt.Frame()
	if a.PodAction.Busy || a.PodAction.Confirm {
		t.Fatal("批量操作未完成")
	}
	if len(a.PodSel) != 0 || !tt.HasText("筛选状态") {
		t.Error("完成后应清空选区并回到筛选栏")
	}
	// 两个驱逐请求都发到了集群。
	evictions := 0
	for _, act := range a.Client.Kubernetes().(*testCluster).Actions() {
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
	a.RestoreConfig(dir, nil)
	if err := a.RememberConfig(path); err != nil {
		t.Fatal(err)
	}
	a.OpenPage("/settings")
	tt := ui.NewTester(a.View, 900, 600)
	for i := 0; i < 2; i++ {
		mustClick(t, tt, "返回启动页")
		tt.Frame()
		settleView(tt)
		if a.Client != nil || a.Mgr != nil || !tt.HasText("选择配置文件") || len(a.LocalConfigs) == 0 || a.LocalConfigs[0].Path != path || !tt.HasText("上次使用 · Kubernetes · private") {
			t.Fatal(tt.Texts())
		}
		for _, cfg := range a.LocalConfigs[1:] {
			if cfg.Path == path {
				t.Fatal("重复配置")
			}
		}
		a.Mgr = &testManager{current: "prod-eu-01"}
		a.ConnectCurrent()
		tt.Frame()
		settleView(tt)
		if !tt.HasText("概览") || a.Router.Path() != "/overview" {
			t.Fatal(tt.Texts())
		}
		a.OpenPage("/settings")
		tt.Frame()
		settleView(tt)
		t.Setenv("KUBECONFIG", path)
	}
}

func TestWelcomeTitleBarRightInset(t *testing.T) {
	a := deck.NewWindowApp()
	a.RestoreConfig(t.TempDir(), nil)
	const width = 900
	tt := ui.NewTester(a.View, width, 600)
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
