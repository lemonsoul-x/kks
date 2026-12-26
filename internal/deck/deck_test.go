package deck

import (
	"fmt"
	"image/color"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
)

// TestView 验证视图能在无窗口环境下渲染：侧栏导航和概览的内容都在。
func TestView(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, 1100, 720)

	for _, want := range []string{"概览", "Pod", "节点", "命名空间", "需要关注", "最近事件"} {
		if !tt.HasText(want) {
			t.Errorf("概览页应显示 %q，实际文本: %q", want, tt.Texts())
		}
	}
}

// TestNavigateToPods 验证点击侧栏的 Pod 入口后进入列表页。
func TestNavigateToPods(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, 1100, 720)

	if err := tt.Click("Pod"); err != nil {
		t.Fatalf("点击 Pod 入口失败: %v", err)
	}
	if a.router.Path() != "/pods" {
		t.Errorf("应进入 Pod 列表页，实际 %q，文本: %q", a.router.Path(), tt.Texts())
	}
}

// TestSidebarIconSelection 验证主色随选中的导航项移动。
func TestSidebarIconSelection(t *testing.T) {
	const scale = 2
	a := newApp()
	tt := ui.NewTester(a.view, 1100, 720)
	tt.SetScale(scale)
	tt.SetDark(false)
	tt.Frame()

	check := func(label string, want style.Color) {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("找不到导航项 %q", label)
		}
		img := tt.Image()
		for y := int((r.Y + 8) * scale); y < int((r.Y+26)*scale); y++ {
			for x := int((r.X + 10) * scale); x < int((r.X+28)*scale); x++ {
				if img.RGBAAt(x, y) == (color.RGBA{want.R, want.G, want.B, want.A}) {
					return
				}
			}
		}
		t.Errorf("导航项 %q 的图标未使用预期颜色 %v", label, want)
	}

	check("概览", lightPal.accent)
	check("Pod", lightPal.mute)
	if err := tt.Click("Pod"); err != nil {
		t.Fatal(err)
	}
	check("概览", lightPal.accent)
	check("Pod", lightPal.mute)
	tt.Advance(pageMotion.Duration)
	tt.Frame()
	check("概览", lightPal.mute)
	check("Pod", lightPal.accent)
}

// TestMenuTabs 验证菜单栏面板页签：点击切换列表，选中色随页签移动。
func TestMenuTabs(t *testing.T) {
	const scale = 2
	a := newApp()
	tt := ui.NewTester(a.newMenuView(), 380, 440)
	tt.SetScale(scale)
	tt.SetDark(false)
	tt.Frame()

	check := func(label string, want style.Color) {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("找不到页签 %q", label)
		}
		img := tt.Image()
		for y := int(r.Y * scale); y < int((r.Y+r.H)*scale); y++ {
			for x := int(r.X * scale); x < int((r.X+r.W)*scale); x++ {
				if img.RGBAAt(x, y) == (color.RGBA{want.R, want.G, want.B, want.A}) {
					return
				}
			}
		}
		t.Errorf("页签 %q 未使用预期颜色 %v", label, want)
	}

	check("Pod", lightPal.accent)
	check("节点", lightPal.mute)
	if err := tt.Click("节点"); err != nil {
		t.Fatal(err)
	}
	if a.panel.tab != 1 {
		t.Fatalf("点击后应切到节点页签，实际 %d", a.panel.tab)
	}
	tt.Advance(pageMotion.Duration)
	tt.Frame()
	if !tt.HasText("集群节点") {
		t.Errorf("节点页签应显示节点摘要，实际文本: %q", tt.Texts())
	}
	check("Pod", lightPal.mute)
	check("节点", lightPal.accent)
}

// TestSlideTab 验证新页签从偏移位置滑回原位，减少动态效果时直接显示。
func TestSlideTab(t *testing.T) {
	for _, reduceMotion := range []bool{false, true} {
		tab := ui.NewSignal(0)
		tt := ui.NewTesterWith(func() {
			mountView(nil, func() {
				panel := ui.Box().Style(style.Width(32), style.Height(24), style.Background(style.RGB(255, 0, 0)))
				slideTab(panel, tab.Get())
			})
		}, 100, 60, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: reduceMotion}})
		visibleAtRest := func() bool {
			return tt.Image().RGBAAt(4, 12) == (color.RGBA{255, 0, 0, 255})
		}
		if !visibleAtRest() {
			t.Fatal("首次打开应直接显示页签")
		}
		for _, next := range []int{1, 0} {
			tab.Set(next)
			tt.Frame()
			if visibleAtRest() != reduceMotion {
				t.Errorf("切换到 %d 时位置错误，减少动态效果=%v", tab, reduceMotion)
			}
			tt.Advance(pageMotion.Duration)
			tt.Frame()
			if !visibleAtRest() {
				t.Errorf("切换到 %d 后没有滑回原位", tab)
			}
		}
	}
}

// TestShortcuts 验证 ⌘1–4 切换页签，详情页里 Esc 回到列表，其它页上 Esc 不做事。
func TestShortcuts(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, 1180, 760)

	tt.Key(ui.Cmd, ui.Key3)
	tt.Frame()
	if a.router.Path() != "/nodes" {
		t.Fatalf("⌘3 应切到节点页，实际 %q", a.router.Path())
	}
	tt.Key(ui.Cmd, ui.Key2)
	tt.Frame()
	if a.router.Path() != "/pods" {
		t.Fatalf("⌘2 应切到 Pod 页，实际 %q", a.router.Path())
	}

	a.router.Push("/pod/x")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.router.Path() != "/pods" {
		t.Errorf("详情页里 Esc 应回到 Pod 页，实际 %q", a.router.Path())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.router.Path() != "/pods" {
		t.Errorf("列表页上 Esc 不该离开，实际 %q", a.router.Path())
	}
}

// TestSwitchCluster 验证集群切换交互：点击集群切换器菜单选择另一集群后重连。
func TestSwitchCluster(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, 1180, 760)

	if !tt.HasText("prod-eu-01") {
		t.Fatalf("应显示初始集群 prod-eu-01，实际: %q", tt.Texts())
	}

	// 点击集群切换器（PopoverMenuButton）打开菜单，再点目标集群。
	if err := tt.Click("prod-eu-01"); err != nil {
		t.Fatalf("点击集群切换器失败: %v", err)
	}
	if err := tt.Click("staging-us-02"); err != nil {
		t.Fatalf("点击集群项失败: %v (texts: %q)", err, tt.Texts())
	}

	if !tt.HasText("staging-us-02") {
		t.Errorf("切换后应显示 staging-us-02，实际: %q", tt.Texts())
	}
}

// TestClusterURLAlignment 验证 URL 列在集群切换前后都对齐。
func TestClusterURLAlignment(t *testing.T) {
	a := newApp()
	a.router = ui.NewRouter("/clusters")
	tt := ui.NewTester(a.view, 900, 600)

	check := func() float32 {
		t.Helper()
		var x float32
		for i, cluster := range a.clusters {
			r, ok := tt.Find(cluster.Server)
			if !ok || r.W <= 0 {
				t.Fatalf("找不到集群 URL %q", cluster.Server)
			}
			if i == 0 {
				x = r.X
			} else if r.X != x {
				t.Errorf("URL %q 应和首行左对齐，实际 %.1f，首行 %.1f", cluster.Server, r.X, x)
			}
		}
		return x
	}

	before := check()
	if err := tt.Click(a.clusters[1].Server); err != nil {
		t.Fatal(err)
	}
	if a.mgr.Context() != a.clusters[1].Name {
		t.Fatalf("应切换到 %q，实际 %q", a.clusters[1].Name, a.mgr.Context())
	}
	if after := check(); after != before {
		t.Errorf("切换集群后 URL 列不应移动，实际 %.1f → %.1f", before, after)
	}
}

// TestPodDetail 验证进入 Pod 详情页后各信息模块与 tab 正常渲染。
func TestPodDetail(t *testing.T) {
	a := newApp()
	a.ensurePods()
	if len(a.pods) == 0 {
		t.Fatal("mock 应返回 Pod 数据")
	}
	a.router = ui.NewRouter("/pod/default/api-gateway-7d9f8c5b6d-4xh2q")

	tt := ui.NewTester(a.view, 1180, 760)
	// 各卡片按排查优先级排：概况、资源 → 容器 → 状况 → 归属、调度、卷与配置。
	for _, s := range []string{"概况", "资源", "容器", "Pod 状态条件", "所属控制器与元数据", "调度", "卷与配置", "重启次数", "服务质量等级（QoS）", "Burstable", "服务账号"} {
		if !tt.HasText(s) {
			t.Errorf("详情页应显示 %q，实际: %q", s, tt.Texts())
		}
	}
	// 归属：控制器和 app 标签。
	for _, s := range []string{"ReplicaSet / api-gateway-7d9f8c5b6d", "api-gateway"} {
		if !tt.HasText(s) {
			t.Errorf("详情页应显示 %q，实际: %q", s, tt.Texts())
		}
	}
	// 容器的探针；卷的来源和挂载；环境变量引用的 Secret（只有名字，没有值）。
	for _, s := range []string{"探针 · 存活 GET /healthz:8080 · 就绪 GET /ready:8080", "ConfigMap api-gateway-config", "app:/etc/app", "Secret api-gateway-creds"} {
		if !tt.HasText(s) {
			t.Errorf("详情页应显示 %q，实际: %q", s, tt.Texts())
		}
	}
	if tt.HasText("info") || tt.HasText("DB_PASSWORD") {
		t.Errorf("详情页不该展示环境变量的名字或值，实际: %q", tt.Texts())
	}
	// 资源：用量对着上限算占比（mock 的上限是 500m / 512Mi）。
	cpu := int64(a.podUsage["default/api-gateway-7d9f8c5b6d-4xh2q"].Cores*1000 + .5)
	mem := a.podUsage["default/api-gateway-7d9f8c5b6d-4xh2q"].MemBytes
	for _, s := range []string{
		fmt.Sprintf("占上限 %d%%", int(float64(cpu)/500*100+.5)),
		fmt.Sprintf("占上限 %d%%", int(float64(mem)/(512<<20)*100+.5)),
		fmt.Sprintf("用量 %dm · 请求 100m · 上限 500m", cpu),
	} {
		if !tt.HasText(s) {
			t.Errorf("资源卡片应显示 %q，实际: %q", s, tt.Texts())
		}
	}
	// 演示用量要和上限对得上：内存超过上限的容器早就被杀了，占比也不该动辄飘红。
	for _, pod := range a.pods {
		u, ok := a.podUsage[pod.Namespace+"/"+pod.Name]
		if ok && (int64(u.Cores*1000+.5) > podCPULimit(pod) || u.MemBytes > podMemLimit(pod)) {
			t.Errorf("%s 的演示用量超出上限：%+v", pod.Name, u)
		}
	}
	if !tt.HasText("日志") || !tt.HasText("YAML") || !tt.HasText("事件") {
		t.Errorf("详情页应显示日志/YAML/事件 tab，实际: %q", tt.Texts())
	}
}

// TestPodDetailCrashLoop 验证崩溃循环的 Pod：上次终止的原因和退出码摆出来，
// 没在运行的 Pod 没有用量，如实写明。
func TestPodDetailCrashLoop(t *testing.T) {
	a := newApp()
	a.ensurePods()
	a.router = ui.NewRouter("/pod/default/api-gateway-7d9f8c5b6d-2xq9d")
	tt := ui.NewTester(a.view, 1180, 760)
	for _, s := range []string{"上次终止 · Error · 退出码 1", "暂无用量数据", "请求 100m · 上限 500m"} {
		if !tt.HasText(s) {
			t.Errorf("崩溃循环的详情应显示 %q，实际: %q", s, tt.Texts())
		}
	}
	if tt.HasText("占上限") {
		t.Errorf("没有用量就不该有占比，实际: %q", tt.Texts())
	}
}

// TestPodDetailJob 验证跑批 Job 的详情：init 容器和重启策略这类模块级差异。
func TestPodDetailJob(t *testing.T) {
	a := newApp()
	a.ensurePods()
	a.router = ui.NewRouter("/pod/default/data-migrate-job-x7d2p")

	tt := ui.NewTester(a.view, 1180, 760)
	for _, s := range []string{"初始化容器", "wait-for-db", "Job / data-migrate-job", "Never", "Terminated · Completed"} {
		if !tt.HasText(s) {
			t.Errorf("Job 详情应显示 %q，实际: %q", s, tt.Texts())
		}
	}
	// 状态药丸贴住文字：容器行的定宽列默认会把子项拉宽到 170，文字靠左不居中。
	// 「Terminated · Completed」全页唯一（页头药丸是 Completed），Find 拿到的
	// 就是容器行药丸本身（tag 带 Label，先于它的文字注册）。
	r, ok := tt.Find("Terminated · Completed")
	if !ok {
		t.Fatal("找不到容器状态药丸")
	}
	if r.W >= 160 {
		t.Errorf("状态药丸应贴住文字（约 139），却被拉宽到 %.0f", r.W)
	}
}

// TestPodDetailLongTextFits 验证详情页放不下的长文本都省略在自己格子里，
// 不遮盖后面的内容：节点名（概况）、控制器名（归属的键值行）、超长标签芯片。
// 长节点名是单行无空格的串：MaxLines 的最低宽度是其中最长单词，
// 会把整行顶出格子；SingleLine 才能缩到省略号。
func TestPodDetailLongTextFits(t *testing.T) {
	a := newApp()
	a.ensurePods()
	const longNode = "k8s-node-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.internal"
	const longToken = "api123456789012345678901234567890123456789012345678901234567890"
	for i := range a.pods {
		p := &a.pods[i]
		p.Spec.NodeName = longNode
		p.OwnerReferences[0].Name = longToken
		if p.Labels == nil {
			p.Labels = map[string]string{}
		}
		// 键值都是 63 字符的纯字母数字：Kubernetes 允许的极限，没有任何断行机会。
		p.Labels["app.kubernetes.io/"+longToken] = longToken
	}
	a.router = ui.NewRouter("/pod/default/api-gateway-7d9f8c5b6d-4xh2q")
	const w = 1180
	tt := ui.NewTester(a.view, w, 760)

	// 概况：节点名格子不得越过右侧「就绪」格子的左边缘。
	node, ok := tt.Find(longNode)
	if !ok {
		t.Fatal("详情页应显示节点名")
	}
	if next, ok := tt.Find("就绪"); ok && node.X+node.W > next.X {
		t.Errorf("长节点名应省略在格子里，实际右缘 %.0f 越过了就绪格左缘 %.0f", node.X+node.W, next.X)
	}

	// 归属：控制器行与标签芯片都不得越过页面内容右缘（窗口宽减 20pt 页边距）。
	for _, s := range []string{"ReplicaSet / " + longToken, longToken} {
		// 标签芯片的键与值是同一个 63 字符串，Find 返回第一个命中的文本框即可。
		r, ok := tt.Find(s)
		if !ok {
			t.Fatalf("详情页应显示 %q", s)
		}
		if r.X+r.W > w-20 {
			t.Errorf("%q 右缘 %.0f 超出页面右缘 %d", s, r.X+r.W, w-20)
		}
	}
}

// TestDetailTabSwitch 验证详情页顶部页签：默认概览，点击切换下方内容面板。
func TestDetailTabSwitch(t *testing.T) {
	a := newApp()
	a.ensurePods()
	a.router = ui.NewRouter("/pod/default/api-gateway-7d9f8c5b6d-2xq9d")
	tt := ui.NewTester(a.view, 1180, 760)

	// 默认概览：信息模块都在。
	for _, s := range []string{"概况", "容器", "Pod 状态条件", "所属控制器与元数据", "调度"} {
		if !tt.HasText(s) {
			t.Fatalf("概览页签应显示 %q，实际: %q", s, tt.Texts())
		}
	}
	if err := tt.Click("日志"); err != nil {
		t.Fatal(err)
	}
	if a.detailTab != 2 || !tt.HasText("搜索日志") {
		t.Fatalf("点击日志应切到日志面板，实际页签 %d，文本 %q", a.detailTab, tt.Texts())
	}
	if err := tt.Click("事件"); err != nil {
		t.Fatal(err)
	}
	if a.detailTab != 3 {
		t.Fatalf("点击事件应切到事件面板，实际页签 %d", a.detailTab)
	}
}

// TestThemeToggle 验证右上角深浅色切换按钮能覆盖跟随系统。
func TestThemeToggle(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, 1180, 760)
	tt.SetDark(true) // 固定从深色开始，按钮显示「切换到浅色」。
	tt.Advance(themeMotion.Duration)
	tt.Frame()

	background := func() color.RGBA { return tt.Image().RGBAAt(4, 4) }
	dark := background()

	if a.darkOverride != nil {
		t.Fatalf("初始不应有主题覆盖，got %v", *a.darkOverride)
	}

	// 默认深色：点「切换到浅色」。
	if err := tt.Click("切换到浅色"); err != nil {
		t.Fatalf("点击切换到浅色失败: %v", err)
	}
	if a.darkOverride == nil || *a.darkOverride {
		t.Errorf("点击后应覆盖为浅色，got %v", a.darkOverride)
	}
	tt.Advance(themeMotion.Duration / 2)
	tt.Frame()
	middle := background()
	tt.Advance(themeMotion.Duration)
	tt.Frame()
	light := background()
	if want := lightPal.paper; light != (color.RGBA{want.R, want.G, want.B, want.A}) || middle.R <= dark.R || middle.R >= light.R {
		t.Errorf("主题背景应由深色过渡到浅色，实际 %v → %v → %v", dark, middle, light)
	}

	// 再点「切换到深色」。
	if err := tt.Click("切换到深色"); err != nil {
		t.Fatalf("点击切换到深色失败: %v", err)
	}
	if a.darkOverride == nil || !*a.darkOverride {
		t.Errorf("再次点击后应覆盖为深色，got %v", a.darkOverride)
	}
}

// TestSettingsAppearanceSelection 验证外观选中项使用柔和主色底，未选项跟随轨道底色。
func TestSettingsAppearanceSelection(t *testing.T) {
	a := newApp()
	a.router = ui.NewRouter("/settings")
	tt := ui.NewTester(a.view, 1180, 760)
	tt.SetDark(false)
	choices := []string{"跟随系统", "浅色", "深色"}

	check := func(selected string, p *pal) {
		t.Helper()
		img := tt.Image()
		for _, choice := range choices {
			r, ok := tt.Find(choice)
			if !ok {
				t.Fatalf("找不到外观选项 %q", choice)
			}
			want := p.paper2
			if choice == selected {
				want = p.active
			}
			got := img.RGBAAt(int(r.X)+5, int(r.Y+r.H/2))
			if got != (color.RGBA{want.R, want.G, want.B, want.A}) {
				t.Errorf("选中 %q 时，%q 背景颜色错误，实际 %v，期望 %v", selected, choice, got, want)
			}
		}
	}
	check("跟随系统", &lightPal)
	for _, selection := range []struct {
		label string
		pal   *pal
	}{{"浅色", &lightPal}, {"深色", &darkPal}, {"跟随系统", &lightPal}} {
		if err := tt.Click(selection.label); err != nil {
			t.Fatal(err)
		}
		tt.Advance(themeMotion.Duration)
		tt.Frame()
		check(selection.label, selection.pal)
	}
}

// TestYAMLSpans 验证 YAML 语法高亮：键名、用量、布尔、注释着色正确，拼回去是原样。
func TestYAMLSpans(t *testing.T) {
	p := &lightPal
	last := func(ln string) ui.Span {
		spans := yamlSpans(ln, p)
		return spans[len(spans)-1]
	}
	if s := yamlSpans("name: web", p)[0]; s.Text != "name" || style.Resolve(s.Style).TextColor() != p.key || style.Resolve(s.Style).FontWeight() != 500 {
		t.Errorf("叶子键应着键名色、中等字重，got %+v", s)
	}
	if s := yamlSpans("spec:", p)[0]; style.Resolve(s.Style).TextColor() != p.key || style.Resolve(s.Style).FontWeight() != 600 {
		t.Errorf("带内容块的键应加粗，got %+v", s)
	}
	// 冒号和列表横线淡化。
	if s := yamlSpans("name: web", p)[1]; s.Text != ": " || style.Resolve(s.Style).TextColor() != p.mute {
		t.Errorf("冒号应淡化，got %+v", s)
	}
	if s := yamlSpans("  - name: app", p)[1]; s.Text != "- " || style.Resolve(s.Style).TextColor() != p.mute {
		t.Errorf("列表横线应淡化，got %+v", s)
	}

	// 数字和 k8s 用量着色；非数字标量不按数字着色（apiVersion: v1）。
	for _, ln := range []string{"containerPort: 80", "cpu: 100m", "memory: 128Mi"} {
		if s := last(ln); style.Resolve(s.Style).TextColor() != p.warn {
			t.Errorf("%q 的值应按数字着色，got %+v", ln, s)
		}
	}
	if s := last("apiVersion: v1"); s.Text != "v1" || style.Resolve(s.Style).TextColor() == p.warn {
		t.Errorf("v1 不应按数字着色，got %+v", s)
	}
	var port ui.Span
	for _, s := range yamlSpans("port: 8080 # 备注", p) {
		if s.Text == "8080" {
			port = s
		}
	}
	if style.Resolve(port.Style).TextColor() != p.warn {
		t.Errorf("带行尾注释时值应按数字着色，got %+v", port)
	}

	// 布尔、空值、引号字符串。
	for ln, col := range map[string]style.Color{"ready: false": p.signal, "lastProbeTime: null": p.signal,
		"status: \"True\"": p.good, "note: FATAL auth: exiting": style.Color{}} {
		if s := last(ln); style.Resolve(s.Style).TextColor() != col {
			t.Errorf("%q 的值应着 %v，got %+v", ln, col, s)
		}
	}
	// 注释着色。
	if com := yamlSpans("# hello", p); len(com) != 1 || style.Resolve(com[0].Style).TextColor() != p.mute {
		t.Errorf("注释应着色，got %+v", com)
	}

	// 拼回去必须是原样：冒号和横线后面的空格、行尾空格不能丢。
	for _, ln := range []string{"  - name: app", "apiVersion: v1", "image: a/b:c # 备注", "key: |", "- http://x:8080/y", "  ", "key:  "} {
		var got strings.Builder
		for _, s := range yamlSpans(ln, p) {
			got.WriteString(s.Text)
		}
		if got.String() != ln {
			t.Errorf("着色后文字变了：%q -> %q", ln, got.String())
		}
	}

	// 搜索命中只加底色：文字的颜色和字重不变，大小写不敏感。
	hit := yamlHits([]ui.Span{{Text: "    image: nginx:1.25", Style: style.Of(style.TextColor(p.key), style.FontWeight(600))}}, "IMAGE", p)
	if len(hit) != 3 || hit[1].Text != "image" || style.Resolve(hit[1].Style).Background() == (style.Color{}) || style.Resolve(hit[1].Style).FontWeight() != 600 ||
		style.Resolve(hit[0].Style).Background() != (style.Color{}) || style.Resolve(hit[2].Style).Background() != (style.Color{}) {
		t.Errorf("搜索命中应加底色，实际: %+v", hit)
	}
}

// TestYAMLTree 验证按缩进分块：kubectl 输出里和键齐行的序列项属于键的内容，
// 列表项带着自己的字段和嵌套列表，块标量里的行都是正文。
func TestYAMLTree(t *testing.T) {
	ls := yamlTree("metadata:\n  name: web\nspec:\n  containers:\n  - name: app\n    image: nginx:1.25\n    ports:\n    - containerPort: 80\n  nodeSelector:\n    disk: ssd\nstatus:\n  phase: Running\n")
	want := []int{2, 2, 10, 8, 8, 6, 8, 8, 10, 10, 12, 12}
	if len(ls) != len(want) {
		t.Fatalf("应有 %d 行，实际 %d", len(want), len(ls))
	}
	for i, b := range want {
		if ls[i].block != b {
			t.Errorf("第 %d 行 %q 的内容块应到第 %d 行，实际 %d", i, ls[i].text, b, ls[i].block)
		}
	}
	if ls[4].key != "" || !ls[4].list || ls[1].key != "name" {
		t.Errorf("列表项和键应解析出来，got %+v / %+v", ls[4], ls[1])
	}

	ls = yamlTree("data:\n  app.conf: |\n    # 不是注释\n    key: value\n\n  next: 1\nother: 2\n")
	want = []int{6, 5, 3, 5, 5, 6, 7}
	for i, b := range want {
		if ls[i].block != b {
			t.Errorf("块标量：第 %d 行 %q 的内容块应到第 %d 行，实际 %d", i, ls[i].text, b, ls[i].block)
		}
	}
	for i, v := range []bool{false, false, true, true, true, false, false} {
		if ls[i].verbatim != v {
			t.Errorf("块标量：第 %d 行 verbatim 应为 %v", i, v)
		}
	}
}

// TestYAMLFold 验证详情页 YAML 的折叠：点箭头收起内容块并提示行数，再点展开；
// 叶子行和带箭头的行正文左对齐；搜索时不理会折叠；键盘能在箭头之间移动并切换。
func TestYAMLFold(t *testing.T) {
	a := newApp()
	a.ensurePods()
	pod := a.pods[0]
	y := "metadata:\n  name: web\n  labels:\n    app: web\nspec:\n  containers:\n  - name: app\n    image: nginx:1.25\n    ports:\n    - containerPort: 80\n  nodeSelector:\n    disk: ssd\nstatus:\n  phase: Running\n"
	a.yamlCache = podDetailCache{key: pod.Namespace + "/" + pod.Name, text: y}
	a.router = ui.NewRouter("/pod/" + pod.Namespace + "/" + pod.Name)
	a.detailTab = 1
	tt := ui.NewTester(a.view, 1180, 760)

	// 叶子行没有箭头，但正文和带箭头的行左对齐。
	leaf, ok := tt.Find("  name: web")
	if !ok {
		t.Fatalf("应显示完整 YAML，实际: %q", tt.Texts())
	}
	branch, _ := tt.Find("  labels:")
	if leaf.X != branch.X {
		t.Errorf("正文应左对齐，叶子行 x=%v，带箭头的行 x=%v", leaf.X, branch.X)
	}

	statusY := func() float32 {
		t.Helper()
		r, ok := tt.Find("  phase: Running")
		if !ok {
			t.Fatal("折叠过程中应始终显示后续状态行")
		}
		return r.Y
	}
	// 检查整个过渡，包括胶囊出现和消失的首尾帧。
	checkMotion := func(start, direction float32) float32 {
		t.Helper()
		previous := start
		var middle float32
		const step = 16 * time.Millisecond
		const frames = int(yamlFoldDuration / step)
		for frame := 0; frame <= frames+2; frame++ {
			tt.Frame()
			y := statusY()
			if (y-previous)*direction < -0.01 {
				t.Fatalf("第 %d 帧状态行反向跳动，位置从 %v 变为 %v", frame, previous, y)
			}
			if frame == frames/2 {
				middle = y
			}
			previous = y
		}
		return middle
	}
	expanded := statusY()
	if err := tt.Click("spec:"); err != nil {
		t.Fatalf("点 spec 的折叠箭头: %v", err)
	}
	closing := checkMotion(expanded, -1)
	tt.Advance(time.Second)
	tt.Frame()
	collapsed := statusY()
	if !(collapsed < closing && closing < expanded) {
		t.Fatalf("收起时状态行应逐渐上移，位置为 %v → %v → %v", expanded, closing, collapsed)
	}
	if tt.HasText("containers") || tt.HasText("image: nginx:1.25") {
		t.Errorf("收起 spec 后它的内容应隐藏，实际: %q", tt.Texts())
	}
	if !tt.HasText("⋯ 7 行") || !tt.HasText("phase: Running") {
		t.Errorf("收起后应提示隐藏的行数，其余部分照常显示，实际: %q", tt.Texts())
	}

	// 搜索结果是片段：即使节点收起着，命中行也要能看到。
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	tt.Type("image")
	tt.Frame()
	if !tt.HasText("image: nginx:1.25") || tt.HasText("⋯") {
		t.Errorf("搜索时不理会折叠，实际: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !tt.HasText("⋯ 7 行") {
		t.Errorf("关闭查找后应回到收起的状态，实际: %q", tt.Texts())
	}

	if err := tt.Click("spec:"); err != nil {
		t.Fatalf("再点一次展开: %v", err)
	}
	opening := checkMotion(collapsed, 1)
	tt.Advance(time.Second)
	tt.Frame()
	if !(collapsed < opening && opening < expanded) || statusY() != expanded {
		t.Fatalf("展开时状态行应逐渐回到原位，位置为 %v → %v → %v", collapsed, opening, statusY())
	}
	if !tt.HasText("containers") || tt.HasText("⋯") {
		t.Errorf("展开后内容应恢复，实际: %q", tt.Texts())
	}

	// 键盘：点过的箭头拿到焦点，上下键在箭头之间移动，回车和左右键切换。
	if err := tt.Click("metadata:"); err != nil {
		t.Fatalf("点 metadata 的折叠箭头: %v", err)
	}
	tt.Advance(time.Second)
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Key(0, ui.KeyUp)
	tt.Key(0, ui.KeyRight)
	tt.Advance(time.Second)
	tt.Frame()
	if tt.HasText("⋯ 3 行") || !tt.HasText("⋯ 7 行") || !tt.HasText("  labels:") {
		t.Errorf("上下键应移到相邻的箭头：metadata 展开、spec 收起，实际: %q", tt.Texts())
	}
}

// TestFilterYAML 验证 YAML 搜索：命中行带上下文，块之间用 ⋮ 分隔，大小写不敏感。
func TestFilterYAML(t *testing.T) {
	y := "l1\nl2\nl3\nl4\nl5\nl6\nl7\nl8\nl9"
	if got := filterYAML(y, "  "); got != y {
		t.Errorf("空关键词应返回原文，got %q", got)
	}
	if got, want := filterYAML(y, "L5"), "l3\nl4\nl5\nl6\nl7\n⋮"; got != want {
		t.Errorf("命中行应带上下两行，got %q，want %q", got, want)
	}
	if got, want := filterYAML(y, "l1"), "l1\nl2\nl3\n⋮"; got != want {
		t.Errorf("尾部截断的块应补 ⋮，got %q，want %q", got, want)
	}
	if got := filterYAML(y, "zzz"); got != "" {
		t.Errorf("无命中应为空，got %q", got)
	}
}

// TestYAMLSearch 验证详情页 YAML 面板：⌘F 打开右上角查找框，Esc 关闭并恢复全文。
func TestYAMLSearch(t *testing.T) {
	a := newApp()
	a.ensurePods()
	a.router = ui.NewRouter("/pod/default/api-gateway-7d9f8c5b6d-2xq9d")
	a.detailTab = 1
	tt := ui.NewTester(a.view, 1180, 760)
	if !tt.HasText("livenessProbe") {
		t.Fatalf("默认应显示完整 YAML，实际: %q", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	if !a.yamlFindOpen {
		t.Fatal("⌘F 应打开查找框")
	}
	tt.Type("image")
	tt.Frame()
	if !tt.HasText("image: registry.local/") || tt.HasText("readinessProbe") {
		t.Errorf("搜索后应只留命中行和上下文，实际: %q", tt.Texts())
	}
	// 搜索框非空时第一次 Esc 先清空（SearchField 自带行为），第二次才关闭查找框。
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.yamlSearch != "" {
		t.Errorf("第一次 Esc 应清空查找内容，实际 %q", a.yamlSearch)
	}
	if !a.yamlFindOpen {
		t.Error("第一次 Esc 不应关闭查找框")
	}
	path := a.router.Path()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.yamlFindOpen {
		t.Error("第二次 Esc 应关闭查找框")
	}
	if a.router.Path() != path {
		t.Errorf("查找框打开时 Esc 不应收起详情，实际路径 %q", a.router.Path())
	}
	if !tt.HasText("livenessProbe") {
		t.Errorf("关闭查找框应恢复完整 YAML，实际: %q", tt.Texts())
	}
}

// TestHighlightSpans 验证日志关键词高亮：命中段着色加粗，其余保持原色。
func TestHighlightSpans(t *testing.T) {
	base, hi := lightPal.ink2, lightPal.accent
	spans := highlightSpans("dial tcp: connection refused", "TCP", base, hi)
	if len(spans) != 3 || spans[1].Text != "tcp" || style.Resolve(spans[1].Style).TextColor() != hi || style.Resolve(spans[1].Style).FontWeight() != 700 {
		t.Fatalf("命中段应高亮，got %+v", spans)
	}
	if spans[0].Text != "dial " || style.Resolve(spans[0].Style).TextColor() != base || spans[2].Text != ": connection refused" {
		t.Errorf("其余部分应保持原色，got %+v", spans)
	}
	if spans := highlightSpans("plain line", "", base, hi); len(spans) != 1 || style.Resolve(spans[0].Style).TextColor() != base {
		t.Errorf("空关键词不应分段，got %+v", spans)
	}
}

// TestAttentionCard 验证概览页「需要关注」：异常 Pod 与未就绪节点置顶展示。
func TestAttentionCard(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, 1180, 760)
	a.ensurePods()

	// mock 里有 CrashLoopBackOff 的 Pod 和一个 NotReady 节点。
	if !tt.HasText("需要关注") {
		t.Fatalf("概览应显示「需要关注」，实际: %q", tt.Texts())
	}
	if err := tt.Click("查看警告"); err != nil {
		t.Fatalf("打开警告列表失败: %v", err)
	}
	if !tt.HasText("CrashLoopBackOff") {
		t.Errorf("应显示 CrashLoopBackOff 状态，实际: %q", tt.Texts())
	}
	if !tt.HasText("NotReady") {
		t.Errorf("应显示 NotReady 节点，实际: %q", tt.Texts())
	}
}

// TestPodListColumns 验证 Pod 列表展示真实状态（等待原因）、就绪数与节点列。
func TestPodListColumns(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, 1180, 760)
	a.ensurePods()
	a.router.Push("/pods")
	tt.Frame()
	if !tt.HasText("CrashLoopBackOff") {
		t.Errorf("状态列应显示等待原因 CrashLoopBackOff，实际: %q", tt.Texts())
	}
	if !tt.HasText("node-02") {
		t.Errorf("应显示节点列，实际: %q", tt.Texts())
	}
	// 就绪列 1/1 / 0/1。
	if !tt.HasText("1/1") || !tt.HasText("0/1") {
		t.Errorf("应显示就绪容器计数，实际: %q", tt.Texts())
	}

	// 表头与文字、数字都按列左对齐。
	head, _ := tt.Find("名称")
	name, _ := tt.Find("api-gateway-7d9f8c5b6d-2xq9d")
	if head.X != name.X {
		t.Errorf("表头「名称」应和名字左对齐：%.1f vs %.1f", head.X, name.X)
	}
	head, _ = tt.Find("重启")
	restarts, _ := tt.Find("14")
	if head.X != restarts.X {
		t.Errorf("表头「重启」应和数字左对齐：%.1f vs %.1f", head.X, restarts.X)
	}
}

// TestPodLongColumns 验证超长名称、命名空间和节点名不会把后面的列挤偏。
func TestPodLongColumns(t *testing.T) {
	for _, width := range []int{900, 1440, 1720} {
		a := newApp()
		a.ensurePods()
		a.router = ui.NewRouter("/pods")
		pod := &a.pods[0]
		pod.Name = strings.Repeat("workflow-stage.", 12) + "main"
		pod.Namespace = strings.Repeat("project-", 7) + "prod"
		pod.Spec.NodeName = strings.Repeat("worker.", 15) + "local"
		tt := ui.NewTester(a.view, float32(width), 720)
		check := func(title, value string) {
			t.Helper()
			head, ok := tt.Find(title)
			cell, found := tt.Find(value)
			if !ok || !found || cell.W <= 0 || head.X != cell.X || (title == "名称" && head.W != cell.W) {
				t.Errorf("窗口宽度 %d，%s 列错位，表头 %+v，数据 %+v", width, title, head, cell)
			}
		}
		check("名称", pod.Name)
		check("状态", "CrashLoopBackOff")
		if width == 900 {
			tt.Scroll(ui.Point{X: 500, Y: 300}, 450, 0)
			tt.Frame()
		}
		check("重启", "14")
	}
}

// TestResourceTableLayout 验证各资源列表使用同一套行高和列对齐。
func TestResourceTableLayout(t *testing.T) {
	tests := []struct{ route, header, first, second string }{
		{"/pods", "名称", "web-frontend-5k1qx-77b2m", "orders-worker-3b2c8f-5k1zx"},
		{"/nodes", "名称", "node-01", "node-02"},
		{"/namespaces", "名称", "default", "kube-system"},
		{"/clusters", "服务器地址", "https://10.0.1.1:6443", "https://10.0.2.1:6443"},
		{"/deployments", "名称", "api-gateway", "orders-worker"},
		{"/events", "对象", "api-gateway-7d9f8c5b6d-2xq9d", "orders-worker-3b2c8f-5k1zx"},
		{"/attention", "名称", "api-gateway-7d9f8c5b6d-2xq9d", "web-frontend-5k1qx-77b2m"},
	}
	for _, tc := range tests {
		t.Run(tc.route, func(t *testing.T) {
			a := newApp()
			a.router = ui.NewRouter(tc.route)
			tt := ui.NewTester(a.view, 1440, 900)
			head, headOK := tt.Find(tc.header)
			first, firstOK := tt.Find(tc.first)
			second, secondOK := tt.Find(tc.second)
			if !headOK || !firstOK || !secondOK {
				t.Fatalf("应显示表头和数据行，实际文本 %q", tt.Texts())
			}
			if head.X != first.X || head.X != second.X {
				t.Errorf("表头和数据行应左对齐，实际位置 %.1f、%.1f、%.1f", head.X, first.X, second.X)
			}
			if gap := second.Y - first.Y; gap <= 0 || int(gap+.5)%tableRowH != 0 {
				t.Errorf("行距应是 %d 的整数倍，实际 %.1f", tableRowH, gap)
			}
		})
	}
}

// TestSmallPodTableScroll 验证窄窗口横向滚动时，表头与数字列一起移动。
func TestSmallPodTableScroll(t *testing.T) {
	a := newApp()
	a.router = ui.NewRouter("/pods")
	tt := ui.NewTester(a.view, 900, 600)
	tt.Scroll(ui.Point{X: 500, Y: 300}, 450, 0)
	tt.Frame()
	head, headOK := tt.Find("重启")
	cell, cellOK := tt.Find("14")
	if !headOK || !cellOK || head.X != cell.X || head.X >= 880 {
		t.Fatalf("滚动后重启列应完整显示并左对齐，实际表头 %+v、数据 %+v", head, cell)
	}
}

// TestPodTableSearchLayout 验证筛选框等高，只保留全局刷新。
func TestPodTableSearchLayout(t *testing.T) {
	a := newApp()
	a.router = ui.NewRouter("/pods")
	tt := ui.NewTester(a.view, 900, 600)
	search, searchOK := tt.Find("搜索 Pod")
	head, headOK := tt.Find("名称")
	if !searchOK || !headOK || search.W != searchWidth || search.H != filterHeight || search.X != head.X-tablePadX-tableMarkW-tableGap {
		t.Fatalf("搜索框应使用短宽度并与表格左边缘对齐，实际搜索 %+v、表头 %+v", search, head)
	}

	for _, label := range []string{"筛选命名空间", "筛选状态"} {
		filter, ok := tt.Find(label)
		if !ok || filter.Y != search.Y || filter.H != search.H || filter.X <= search.X+search.W {
			t.Errorf("%q 应在搜索框右侧且等高，实际筛选 %+v、搜索 %+v", label, filter, search)
		}
	}
	if _, ok := tt.Find("刷新"); ok {
		t.Error("Pod 列表不应重复显示刷新按钮")
	}
	if _, ok := tt.Find("刷新全部数据"); !ok {
		t.Error("缺少全局刷新")
	}
}

func TestTableHeaderEdges(t *testing.T) {
	var state listState
	p := &lightPal
	tt := ui.NewTester(func() {
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(p.paper)).Children(func() {
			table(p, &state, []column{{title: "名称", grow: 1}}, 0, nil, "暂无数据")
		})
	}, 400, 160)
	for _, p = range []*pal{&lightPal, &darkPal, &darkGlassPal} {
		for _, scale := range []int{1, 2} {
			tt.SetScale(float32(scale))
			tt.Frame()
			img := tt.Image()
			y := tableHeadH / 2 * scale
			bg := img.RGBAAt(200*scale, y)
			paper := img.RGBAAt(0, y)
			if diff := int(bg.G) - int(paper.G); diff > -10 && diff < 10 {
				t.Errorf("表头 %v 与页面背景 %v 过于接近", bg, paper)
			}
			if img.RGBAAt(pageListInset*scale, 0) != paper {
				t.Error("表头左上角未按卡片圆角裁剪")
			}
			if img.RGBAAt(pageListInset*scale, y) != bg || img.RGBAAt((400-pageListInset)*scale-1, y) != bg || img.RGBAAt(200*scale, 0) != bg {
				t.Errorf("%d 倍缩放时表头底色未铺满卡片", scale)
			}
		}
	}
}

// TestPodTablePaint 验证浅色搜索框是白底，行分隔线延伸到最右列。
func TestPodTablePaint(t *testing.T) {
	const width, scale = 1440, 2
	a := newApp()
	a.router = ui.NewRouter("/pods")
	tt := ui.NewTester(a.view, float32(width), 900)
	tt.SetScale(scale)
	tt.SetDark(false)
	tt.Frame()

	search, _ := tt.Find("搜索 Pod")
	img := tt.Image()
	if got := img.RGBAAt(int((search.X+search.W-20)*scale), int((search.Y+search.H/2)*scale)); got != (color.RGBA{255, 255, 255, 255}) {
		t.Errorf("浅色搜索框应为白底，实际颜色 %v", got)
	}

	pods := a.sortedPods()
	row, _ := tt.Find(pods[0].Name)
	next, _ := tt.Find(pods[1].Name)
	line := lightPal.hair2
	for y := int((row.Y + row.H) * scale); y < int(next.Y*scale); y++ {
		if img.RGBAAt(int((search.X+4)*scale), y) == (color.RGBA{line.R, line.G, line.B, line.A}) {
			if got := img.RGBAAt((width-pageListInset-4)*scale, y); got != (color.RGBA{line.R, line.G, line.B, line.A}) {
				t.Errorf("行分隔线应延伸到最右列，实际颜色 %v", got)
			}
			return
		}
	}
	t.Error("未找到前两行之间的分隔线")
}

func TestNodeRolesDuringNavigation(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, 1180, 760)
	a.nodes[0].Labels = map[string]string{
		"node-role.kubernetes.io/worker":        "",
		"node-role.kubernetes.io/control-plane": "",
		"node-role.kubernetes.io/etcd":          "",
		"kubernetes.io/hostname":                "node-1",
	}
	a.openPage("/nodes")
	for frame := 0; frame <= 24; frame++ {
		tt.Frame()
		if !tt.HasText("control-plane,etcd,worker") {
			t.Fatalf("切换到节点页第 %d 帧角色顺序异常：%v", frame, tt.Texts())
		}
		tt.Advance(16 * time.Millisecond)
	}
}

// TestNodeListColumns 验证节点列表的版本、角色、IP 与可分配资源列。
func TestNodeListColumns(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, 1180, 760)
	a.ensurePods()
	a.router.Push("/nodes")
	tt.Frame()
	for _, want := range []string{"v1.31.2", "control-plane", "worker", "10.0.1.4", "32Gi", "NotReady"} {
		if !tt.HasText(want) {
			t.Errorf("节点页应显示 %q，实际: %q", want, tt.Texts())
		}
	}
}

// TestNamespacePage 验证命名空间页：状态、Pod 计数与「查看 Pod」跳转。
func TestNamespacePage(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, 1180, 760)
	a.ensurePods()
	a.router.Push("/namespaces")
	tt.Frame()
	if !tt.HasText("Active") || !tt.HasText("Terminating") {
		t.Errorf("命名空间页应显示状态，实际: %q", tt.Texts())
	}

	// 点击行的「查看 Pod」→ 按该命名空间过滤并跳到 Pod 列表
	//（多个同名按钮时命中第一行，即 default）。
	if err := tt.Click("查看 Pod"); err != nil {
		t.Fatalf("点击「查看 Pod」失败: %v", err)
	}
	if a.namespace != "default" {
		t.Errorf("点击后应设置命名空间过滤为 default，实际 %q", a.namespace)
	}
	if a.router.Path() != "/pods" {
		t.Errorf("点击后应跳到 Pod 列表，实际 %q", a.router.Path())
	}
}

// TestLogFilter 验证日志面板的搜索与仅警告/错误过滤。
func TestLogFilter(t *testing.T) {
	a := newApp()
	a.ensurePods()
	crash := "api-gateway-7d9f8c5b6d-2xq9d"
	a.router = ui.NewRouter("/pod/default/" + crash)
	a.detailTab = 2

	// 关键词过滤：只留含 FATAL 的行。
	a.logSearch = "FATAL"
	tt := ui.NewTester(a.view, 1180, 760)
	if !tt.HasText("FATAL") {
		t.Errorf("应显示 FATAL 行，实际: %q", tt.Texts())
	}
	if tt.HasText("connection refused") {
		t.Errorf("不含 FATAL 的行应被过滤，实际: %q", tt.Texts())
	}

	// 仅警告/错误：INFO 行被过滤，WARN/ERROR 保留。
	// 同一个 app 的列表状态只能交给一个渲染器，所以沿用上面那个。
	a.logSearch = ""
	a.logLevel = 1
	a.invalidate()
	tt.Frame()
	if !tt.HasText("ERROR") || !tt.HasText("WARN") {
		t.Errorf("应保留 WARN/ERROR 行，实际: %q", tt.Texts())
	}
	if tt.HasText("starting gateway server") {
		t.Errorf("INFO 行应被过滤，实际: %q", tt.Texts())
	}
}

// TestSortPods 验证点表头的「重启」：先从多到少，再点一次反过来。
func TestSortPods(t *testing.T) {
	a := newApp()
	a.ensurePods()
	tt := ui.NewTester(a.view, 1180, 760)
	a.router.Push("/pods")
	tt.Frame()

	if err := tt.Click("重启"); err != nil {
		t.Fatalf("点击「重启」表头失败: %v", err)
	}
	pods := a.sortedPods()
	if len(pods) < 2 || podRestarts(*pods[0]) < podRestarts(*pods[len(pods)-1]) {
		t.Fatalf("第一次点应按重启从多到少，实际 %v", restartsOf(pods))
	}
	if err := tt.Click("重启 ↓"); err != nil {
		t.Fatalf("再次点击「重启」表头失败: %v", err)
	}
	pods = a.sortedPods()
	if podRestarts(*pods[0]) > podRestarts(*pods[len(pods)-1]) {
		t.Fatalf("第二次点应反过来，实际 %v", restartsOf(pods))
	}
}

// TestSortPodsByAge 验证点「创建」表头：默认最新在前，再点一次反过来。
func TestSortPodsByAge(t *testing.T) {
	a := newApp()
	a.ensurePods()
	tt := ui.NewTester(a.view, 1180, 760)
	a.router.Push("/pods")
	tt.Frame()

	if err := tt.Click("创建"); err != nil {
		t.Fatalf("点击「创建」表头失败: %v", err)
	}
	pods := a.sortedPods()
	if len(pods) < 2 || pods[0].CreationTimestamp.Time.Before(pods[len(pods)-1].CreationTimestamp.Time) {
		t.Fatalf("第一次点应最新在前，实际 %v", createdOf(pods))
	}
	// 在窄窗口里将创建列完整滚入视口，再点击带排序箭头的表头。
	tt.Scroll(ui.Point{X: 500, Y: 300}, 180, 0)
	if err := tt.Click("创建 ↓"); err != nil {
		t.Fatalf("再次点击「创建」表头失败: %v", err)
	}
	pods = a.sortedPods()
	if pods[0].CreationTimestamp.Time.After(pods[len(pods)-1].CreationTimestamp.Time) {
		t.Fatalf("第二次点应反过来，实际 %v", createdOf(pods))
	}
}

// TestSortKeepsScroll 验证重排序后列表停在原滚动位置附近，而不是跟着原来顶部那个 Pod 滚走。
func TestSortKeepsScroll(t *testing.T) {
	a := newApp()
	a.ensurePods()
	tt := ui.NewTester(a.view, 1180, 420)
	a.router.Push("/pods")
	tt.Frame()

	// 窗口压矮让列表可滚动，往下滚两行。
	rect, ok := tt.Find("名称")
	if !ok {
		t.Fatalf("找不到表头")
	}
	tt.Scroll(ui.Point{X: rect.X + 50, Y: rect.Y + 100}, 0, 92)
	tt.Frame()
	first, _ := a.podState.Visible()
	if first == 0 {
		t.Skip("列表未滚动，环境异常")
	}

	// 点「创建」倒序：原来顶部那个 Pod 被排到最后，列表应留在原处。
	if err := tt.Click("创建"); err != nil {
		t.Fatalf("点击「创建」表头失败: %v", err)
	}
	tt.Frame()
	after, _ := a.podState.Visible()
	if after > first+1 || after < first-1 {
		t.Fatalf("重排序后滚动位置应停在 %d 附近，实际到了 %d", first, after)
	}
}

// TestPodUsageColumns 验证 Pod 列表的 CPU/内存列：演示数据渲染出格式化用量，
// 清空后退回 —，点「CPU」表头按用量从大到小排。
func TestPodUsageColumns(t *testing.T) {
	a := newApp()
	a.ensurePods()
	tt := ui.NewTester(a.view, 1180, 760)
	a.router.Push("/pods")
	tt.Frame()
	if !tt.HasText("CPU") || !tt.HasText("内存") {
		t.Fatalf("应有 CPU/内存列，实际: %q", tt.Texts())
	}
	count := func(s string) int {
		n := 0
		for _, text := range tt.Texts() {
			if text == s {
				n++
			}
		}
		return n
	}
	var cpu, mem string
	for _, pod := range a.pods {
		if u, ok := a.podUsage[pod.Namespace+"/"+pod.Name]; ok {
			cpu, mem = cpuText(u.Cores), memText(u.MemBytes)
			break
		}
	}
	if cpu == "" {
		t.Fatal("演示模式应生成 Pod 用量")
	}
	if count(cpu) < 1 || count(mem) < 1 {
		t.Errorf("列表应显示用量 %s / %s，实际: %q", cpu, mem, tt.Texts())
	}
	// 表头与数值按列左对齐。
	head, _ := tt.Find("CPU")
	if val, ok := tt.Find(cpu); !ok || head.X != val.X {
		t.Errorf("CPU 列应左对齐：%.1f vs %.1f", head.X, val.X)
	}
	// 没采到指标时退回 —，不再显示旧值。
	a.podUsage = nil
	a.invalidate()
	tt.Frame()
	if count(cpu) != 0 || count(mem) != 0 {
		t.Errorf("清空用量后不应显示旧值，实际: %q", tt.Texts())
	}
	// 点「CPU」表头：用量从大到小，没采到的排最后。
	a.podUsage = demoPodUsage(a.pods)
	a.invalidate()
	tt.Frame()
	if err := tt.Click("CPU"); err != nil {
		t.Fatalf("点击「CPU」表头失败: %v", err)
	}
	pods := a.sortedPods()
	if len(pods) < 2 {
		t.Fatal("演示数据不足")
	}
	if first, last := a.podUsageOf(pods[0]), a.podUsageOf(pods[len(pods)-1]); first.Cores < last.Cores {
		t.Errorf("点 CPU 后应从大到小排，实际首行 %.3f 末行 %.3f", first.Cores, last.Cores)
	}
}

func TestUsageText(t *testing.T) {
	cases := []struct {
		cores            float64
		bytes            int64
		wantCPU, wantMem string
	}{
		{0.05, 100 << 20, "50m", "100Mi"},
		{0.999, 1<<30 + 512<<20, "999m", "2Gi"},
		{1.5, 3 << 30, "2", "3Gi"},
		{2, 512, "2", "1Ki"},
	}
	for _, tc := range cases {
		if got := cpuText(tc.cores); got != tc.wantCPU {
			t.Errorf("cpuText(%v) = %q, want %q", tc.cores, got, tc.wantCPU)
		}
		if got := memText(tc.bytes); got != tc.wantMem {
			t.Errorf("memText(%v) = %q, want %q", tc.bytes, got, tc.wantMem)
		}
	}
}

// TestPodStatusFilter 验证 Pod 页的状态筛选：下拉里是 Kubernetes 定义的 Pod 阶段
// （Succeeded 用 kubectl 的叫法显示为 Completed）；选 Pending 后列表只剩这个阶段的 Pod
// （CrashLoopBackOff 的 Pod 阶段也是 Pending），Completed 只剩跑完的 Job 且不算异常，
// 选回「全部状态」就都回来。
func TestPodStatusFilter(t *testing.T) {
	a := newApp()
	a.ensurePods()
	tt := ui.NewTester(a.view, 1180, 760)
	a.router.Push("/pods")
	tt.Frame()

	// 打开状态下拉：选项都在里面。
	if err := tt.Click("筛选状态"); err != nil {
		t.Fatalf("点击状态下拉失败: %v", err)
	}
	tt.Frame()
	for _, st := range podStatusOptions {
		if !tt.HasText(st) {
			t.Errorf("下拉里应有状态 %q，实际: %q", st, tt.Texts())
		}
	}

	// 高亮在「全部状态」上，下方向键移到第一个阶段，回车选中。
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()

	want := podStatusOptions[0]
	if a.status != want {
		t.Fatalf("应选中 %q，实际 %q", want, a.status)
	}
	got, total := a.sortedPods(), 0
	for _, p := range a.pods {
		if string(p.Status.Phase) == want {
			total++
		}
	}
	if total == 0 || len(got) != total {
		t.Errorf("阶段 %q 有 %d 个 Pod，筛选后列表是 %d 个", want, total, len(got))
	}
	for _, p := range got {
		if string(p.Status.Phase) != want {
			t.Errorf("阶段为 %q 的 Pod 不该出现在筛选 %q 的结果里", p.Status.Phase, want)
		}
	}
	if !tt.HasText("CrashLoopBackOff") {
		t.Errorf("筛选 %q 后应还看得到 CrashLoopBackOff 的 Pod，实际: %q", want, tt.Texts())
	}
	for _, st := range podStatusOptions[1:] {
		if tt.HasText(st) {
			t.Errorf("筛选 %q 后页面上不该再出现状态 %q", want, st)
		}
	}

	// 选「Completed」：跑完的 Job 是一个能筛的状态，但不算需要关注。
	if err := tt.Click("筛选状态"); err != nil {
		t.Fatalf("再次点击状态下拉失败: %v", err)
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.status != "Completed" {
		t.Fatalf("应选中 Completed，实际 %q", a.status)
	}
	done := a.sortedPods()
	if len(done) != 1 || done[0].Status.Phase != corev1.PodSucceeded {
		t.Fatalf("Completed 应只列出跑完的 Pod，实际 %d 个", len(done))
	}
	if podProblem(*done[0]) {
		t.Errorf("跑完的 Pod %q 不该被判定为异常", done[0].Name)
	}
	for _, iss := range a.problems(&lightPal) {
		if iss.name == done[0].Name {
			t.Errorf("跑完的 Pod 不该出现在需要关注里: %+v", iss)
		}
	}

	// 选回「全部状态」。
	if err := tt.Click("筛选状态"); err != nil {
		t.Fatalf("第三次点击状态下拉失败: %v", err)
	}
	tt.Key(0, ui.KeyUp)
	tt.Key(0, ui.KeyUp)
	tt.Key(0, ui.KeyUp)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.status != "" || !tt.HasText("Running") {
		t.Errorf("选回全部状态后应显示所有 Pod：status %q，实际: %q", a.status, tt.Texts())
	}
}

// TestDetailTabsStable 验证切换详情页页签时顶部页签位置稳定，以及日志筛选栏的对齐。
func TestDetailTabsStable(t *testing.T) {
	// Pending 的 Pod：事件页签是「该 Pod 暂无事件」的空面板，最容易暴露错位。
	a := newApp()
	a.ensurePods()
	a.router = ui.NewRouter("/pod/web/web-frontend-5k1qx-77b2m")

	tt := ui.NewTester(a.view, 1180, 760)
	a.detailTab = 2
	a.invalidate()
	tt.Frame()
	search, searchOK := tt.Find("搜索日志")
	level, levelOK := tt.Find("日志级别")
	if !searchOK || !levelOK || search.H != level.H || search.W != searchWidth || search.Y != level.Y || level.X <= search.X {
		t.Errorf("日志搜索应靠左，和级别筛选同高，实际搜索 %+v、筛选 %+v", search, level)
	}
	before := map[string]ui.Rect{}
	for _, l := range []string{"概览", "YAML", "日志", "事件"} {
		r, ok := tt.Find(l)
		if !ok {
			t.Fatalf("找不到页签 %q", l)
		}
		before[l] = r
	}

	a.detailTab = 1
	a.invalidate()
	tt.Frame()
	a.detailTab = 3
	a.invalidate()
	tt.Frame()
	if !tt.HasText("该 Pod 暂无事件") {
		t.Fatalf("该 Pod 没有事件，应显示空面板，实际: %q", tt.Texts())
	}

	for l, r := range before {
		got, ok := tt.Find(l)
		if !ok || got != r {
			t.Errorf("切页签后 %q 从 %+v 跳到 %+v", l, r, got)
		}
	}
}

// TestDetailTabSwitchCardStable 验证切换页签时内容卡片不动：滑动动画只作用于卡片内的内容层。
func TestDetailTabSwitchCardStable(t *testing.T) {
	a := newApp()
	a.ensurePods()
	a.router = ui.NewRouter("/pod/default/api-gateway-7d9f8c5b6d-2xq9d")
	tt := ui.NewTester(a.view, 1180, 760)
	tt.SetDark(true)
	tt.Advance(time.Second) // 等主题过渡动画走完，颜色才稳定
	tt.Frame()
	// 实测卡片左缘：卡片若跟着内容滑动，动画中这里会露出窗口底色。
	want := color.RGBA{darkPal.card.R, darkPal.card.G, darkPal.card.B, darkPal.card.A}
	edge := -1
	for x := 205; x < 500; x++ {
		if tt.Image().RGBAAt(x, 400) == want {
			edge = x
			break
		}
	}
	if edge < 0 {
		t.Fatal("找不到内容卡片左缘")
	}
	a.detailTab = 2
	a.invalidate()
	tt.Frame() // 切换后的第一帧：滑动动画进行中
	if got := tt.Image().RGBAAt(edge, 400); got != want {
		t.Errorf("切换动画中卡片左缘应保持 %v，实际 %v（卡片跟着动了）", want, got)
	}
}

func restartsOf(pods []*corev1.Pod) []int32 {
	out := make([]int32, len(pods))
	for i, p := range pods {
		out[i] = podRestarts(*p)
	}
	return out
}

func createdOf(pods []*corev1.Pod) []time.Time {
	out := make([]time.Time, len(pods))
	for i, p := range pods {
		out[i] = p.CreationTimestamp.Time
	}
	return out
}

// TestWorkspaceSearch 验证标题栏快捷键能聚焦搜索并打开筛选后的工作负载列表。
func TestWorkspaceSearch(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, 1180, 760)
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("payments-db")
	if !a.palette.open || a.router.Path() != "/overview" || !tt.HasText("payments-db-0") {
		t.Fatal("输入时应在原页面上方显示匹配的 Pod")
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.router.Path() != "/pods" || a.search != "payments-db" {
		t.Fatalf("全局搜索应打开 Pod 列表并应用查询，实际路径 %q，查询 %q", a.router.Path(), a.search)
	}
	if !tt.HasText("payments-db-0") || tt.HasText("node-04") {
		t.Errorf("应只显示匹配的 Pod，实际文本 %q", tt.Texts())
	}
}

// TestOverviewFilters 验证概览筛选与卡片跳转沿用同一个命名空间。
func TestOverviewFilters(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, 1440, 900)
	if err := tt.Click("指标时间范围"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("最近 15 分钟"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("15 分钟前") {
		t.Fatal("时间范围改变后应更新图表横轴")
	}
	if err := tt.Click("概览命名空间"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("orders"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("2 个 Pod") {
		t.Errorf("概览应只统计 orders 的 Pod，实际文本 %q", tt.Texts())
	}
	if err := tt.Click("查看部署"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("orders-worker") || tt.HasText("api-gateway") {
		t.Errorf("部署页应只显示 orders 的部署，实际文本 %q", tt.Texts())
	}
}

// TestSmallOverviewScroll 验证最小窗口上下滚动时，底部仍可查看，侧栏和状态栏位置保持稳定。
func TestSmallOverviewScroll(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, 900, 600)
	sidebar, _ := tt.Find("工作区")
	status, _ := tt.Find("prod-eu-01 · 已连接")
	tt.Scroll(ui.Point{X: 500, Y: 480}, 0, 700)
	tt.Frame()
	panel, ok := tt.Find("最近事件")
	if !ok || panel.Y >= status.Y || panel.Y < 54 {
		t.Fatalf("滚动后应能查看最近事件，实际位置 %+v，状态栏 %+v", panel, status)
	}
	if after, _ := tt.Find("工作区"); after != sidebar {
		t.Errorf("概览滚动不应移动侧栏，实际 %+v → %+v", sidebar, after)
	}
}

// TestSmallDetailKeepsLogsVisible 验证最小窗口打开详情时仍能读到日志。
func TestSmallDetailKeepsLogsVisible(t *testing.T) {
	a := newApp()
	a.router = ui.NewRouter("/pod/default/api-gateway-7d9f8c5b6d-2xq9d")
	a.detailTab = 2
	tt := ui.NewTester(a.view, 900, 600)
	line, ok := tt.Find("dial tcp 10.42.3.18:9090: connect: connection refused")
	status, _ := tt.Find("prod-eu-01 · 已连接")
	if !ok || line.Y+line.H >= status.Y {
		t.Fatalf("日志行应完整显示在状态栏上方，实际日志 %+v，状态栏 %+v", line, status)
	}
}

func TestPushSample(t *testing.T) {
	a := &app{}
	for i := 1; i <= metricsWindow+10; i++ {
		a.pushSample(usageSample{CPU: float64(i)})
	}
	if len(a.samples) != metricsWindow {
		t.Fatalf("采样环应固定容量 %d，实际 %d", metricsWindow, len(a.samples))
	}
	if a.samples[0].CPU != 11 || a.samples[len(a.samples)-1].CPU != float64(metricsWindow+10) {
		t.Fatalf("满环后应丢弃最旧的点，实际首=%v 尾=%v", a.samples[0].CPU, a.samples[len(a.samples)-1].CPU)
	}
}

func TestUtilizationPartialSamples(t *testing.T) {
	// 采样未满一轮（n < span）时曲线按 span 锚定，渲染不能越界。
	a := newApp()
	a.samples = a.samples[:5]
	tt := ui.NewTester(a.view, 1180, 760)
	if !tt.HasText("资源利用率") {
		t.Fatalf("利用率卡片应正常渲染，实际: %q", tt.Texts())
	}
}

// TestLogLevelSegHeight 验证日志级别分段按钮撑满轨道，与旁边的搜索框同高。
func TestLogLevelSegHeight(t *testing.T) {
	a := newApp()
	a.ensurePods()
	a.router = ui.NewRouter("/pod/default/api-gateway-7d9f8c5b6d-2xq9d")
	a.detailTab = 2
	tt := ui.NewTester(a.view, 1180, 760)
	search, ok := tt.Find("搜索日志")
	if !ok {
		t.Fatalf("找不到日志搜索框")
	}
	segRect, ok := tt.Find("仅警告/错误")
	if !ok {
		t.Fatalf("找不到日志级别分段按钮")
	}
	// 轨道 34pt、上下各 2pt 内边距：分段应撑满 30pt，而不是只有文字高度。
	if want := search.H - 4; segRect.H != want {
		t.Fatalf("分段按钮高度应撑满轨道 %.0f，实际 %.0f", want, segRect.H)
	}
}

func TestOverviewEntrance(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, 1440, 900)
	initial := "0 / 0"
	if !tt.HasText(initial) {
		t.Fatal(tt.Texts())
	}
	tt.Advance(180 * time.Millisecond)
	tt.Frame()
	if tt.HasText(initial) {
		t.Fatal("指标未开始增长")
	}
	tt.Advance(time.Second)
	tt.Frame()
	ready := 0
	for _, node := range a.nodes {
		if nodeReady(node) {
			ready++
		}
	}
	final := fmt.Sprintf("%d / %d", ready, len(a.nodes))
	if !tt.HasText(final) {
		t.Fatal(tt.Texts())
	}
	a.setDark(true)
	a.invalidate()
	tt.Frame()
	if !tt.HasText(final) {
		t.Fatal("切换主题不应重播")
	}
	a.openPage("/pods")
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	a.openPage("/overview")
	tt.Frame()
	if !tt.HasText(initial) {
		t.Fatal("重新进入概览未重播", tt.Texts())
	}
}

// TestPodDetailCards 验证详情页的卡片布局：宽窗口下同一行的卡片并排、等高，
// 窗口变窄放不下时整张换到下一行。
func TestPodDetailCards(t *testing.T) {
	// 返回 tester 和两张卡片里各自第一个内容行的位置（「概况」里的 Pod IP、「资源」里的内存；
	// 卡片标题「资源」和侧栏分组名重名，Find 只取第一个）。
	render := func(width int) (*ui.Tester, ui.Rect, ui.Rect) {
		a := newApp()
		a.ensurePods()
		a.router = ui.NewRouter("/pod/default/api-gateway-7d9f8c5b6d-4xh2q")
		tt := ui.NewTester(a.view, float32(width), 900)
		tt.SetDark(false)
		tt.Advance(time.Second) // 等主题过渡动画走完，颜色才稳定
		tt.Frame()
		facts, ok := tt.Find("Pod IP")
		resources, found := tt.Find("内存")
		if !ok || !found {
			t.Fatalf("找不到「概况」「资源」卡片的内容，实际: %q", tt.Texts())
		}
		return tt, facts, resources
	}
	// 沿卡片左内边距往下扫，量出卡片底边（内容左侧 4pt 处既避开文字，也避开 11pt 左下圆角）。
	bottom := func(tt *ui.Tester, at ui.Rect) int {
		want := color.RGBA{lightPal.card.R, lightPal.card.G, lightPal.card.B, lightPal.card.A}
		for y := int(at.Y); y < 2000; y++ {
			if tt.Image().RGBAAt(int(at.X)-4, y) != want {
				return y
			}
		}
		t.Fatal("找不到卡片底边")
		return 0
	}

	tt, facts, resources := render(1440)
	if resources.X < facts.X+400 {
		t.Errorf("宽窗口下「概况」「资源」应并排：%+v，%+v", facts, resources)
	}
	if a, b := bottom(tt, facts), bottom(tt, resources); a != b {
		t.Errorf("并排的卡片应等高：「概况」底边 %d，「资源」底边 %d", a, b)
	}

	_, facts, resources = render(900)
	if resources.Y <= facts.Y || resources.X != facts.X {
		t.Errorf("窄窗口下「资源」应换到「概况」下方：%+v，%+v", facts, resources)
	}
}

// TestPodDetailText 验证详情页新加的几段文字：上次终止、探针、卷的来源与挂载、
// 环境变量引用、上限合计。
func TestPodDetailText(t *testing.T) {
	cs := corev1.ContainerStatus{LastTerminationState: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{
		Reason: "OOMKilled", ExitCode: 137, Message: "killed", FinishedAt: metav1.NewTime(time.Now()),
	}}}
	if line, tip := lastStateText(cs); line != "上次终止 · OOMKilled · 退出码 137 · 0秒前" || tip != "上次终止 · OOMKilled · 退出码 137 · 0秒前 · killed" {
		t.Errorf("上次终止文字为 %q / %q", line, tip)
	}
	if line, _ := lastStateText(corev1.ContainerStatus{}); line != "" {
		t.Errorf("没重启过不该有上次终止：%q", line)
	}

	ct := &corev1.Container{
		LivenessProbe: &corev1.Probe{
			ProbeHandler:     corev1.ProbeHandler{HTTPGet: &corev1.HTTPGetAction{Path: "/healthz", Port: intstr.FromInt32(8080)}},
			FailureThreshold: 6,
		},
		ReadinessProbe: &corev1.Probe{ProbeHandler: corev1.ProbeHandler{TCPSocket: &corev1.TCPSocketAction{Port: intstr.FromString("http")}}},
	}
	if line, tip := probeLine(ct); line != "探针 · 存活 GET /healthz:8080 · 就绪 TCP http" || tip != "存活 · 失败 6" {
		t.Errorf("探针文字为 %q / %q", line, tip)
	}
	if line, _ := probeLine(&corev1.Container{}); line != "" {
		t.Errorf("没有探针不该有探针行：%q", line)
	}

	pod := corev1.Pod{Spec: corev1.PodSpec{
		Containers: []corev1.Container{{
			Name:         "app",
			VolumeMounts: []corev1.VolumeMount{{Name: "cfg", MountPath: "/etc/app"}},
			Env: []corev1.EnvVar{
				{Name: "PLAIN", Value: "1"}, // 直接写值的变量不引用任何来源
				{Name: "PASSWORD", ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: "creds"}, Key: "password",
				}}},
			},
			Resources: corev1.ResourceRequirements{Limits: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("1")}},
		}},
		// init 容器的上限比业务容器的大：Pod 的上限取启动峰值。
		InitContainers: []corev1.Container{{Name: "init", Resources: corev1.ResourceRequirements{
			Limits: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("2")},
		}}},
		Volumes: []corev1.Volume{
			{Name: "cfg", VolumeSource: corev1.VolumeSource{
				ConfigMap: &corev1.ConfigMapVolumeSource{LocalObjectReference: corev1.LocalObjectReference{Name: "app-config"}},
			}},
			{Name: "token", VolumeSource: corev1.VolumeSource{Projected: &corev1.ProjectedVolumeSource{
				Sources: []corev1.VolumeProjection{{ServiceAccountToken: &corev1.ServiceAccountTokenProjection{}}},
			}}},
		},
	}}
	if got := volumeSource(pod.Spec.Volumes[0]); got != "ConfigMap app-config" {
		t.Errorf("卷来源为 %q", got)
	}
	if got := volumeMounts(pod, "cfg"); len(got) != 1 || got[0] != "app:/etc/app" {
		t.Errorf("挂载为 %q", got)
	}
	if !isServiceAccountToken(pod.Spec.Volumes[1]) || isServiceAccountToken(pod.Spec.Volumes[0]) {
		t.Error("只有服务账号令牌卷应被略过")
	}
	if got := envRefs(pod); len(got) != 1 || got[0] != "Secret creds" {
		t.Errorf("环境变量引用为 %q", got)
	}
	if got := podCPULimit(pod); got != 2000 {
		t.Errorf("Pod 的 CPU 上限应取启动峰值 2000m，实际 %d", got)
	}
}

func TestHumanAgeChinese(t *testing.T) {
	for d, want := range map[time.Duration]string{
		12 * time.Second:    "12秒前",
		time.Minute:         "1分钟前",
		45 * time.Minute:    "45分钟前",
		time.Hour:           "1小时前",
		24 * time.Hour:      "1天前",
		56 * 24 * time.Hour: "56天前",
	} {
		if got := humanAge(time.Now().Add(-d)); got != want {
			t.Errorf("%v 显示为 %q，预期 %q", d, got, want)
		}
	}
	if got := humanAge(time.Time{}); got != "—" {
		t.Errorf("空时间显示为 %q", got)
	}
}

func TestPodFullRowHover(t *testing.T) {
	const width = 1440
	a := newApp()
	a.openPage("/pods")
	tt := ui.NewTester(a.view, float32(width), 900)
	tt.SetScale(1)
	tt.SetDark(false)
	tt.Frame()
	name, _ := tt.Find("api-gateway-7d9f8c5b6d-2xq9d")
	action, _ := tt.Find("操作 Pod default/api-gateway-7d9f8c5b6d-2xq9d")
	left, right := int(name.X)-tableGap-tableMarkW-tablePadX+4, width-pageListInset-5
	y := int(name.Y + name.H/2)
	want := lightPal.hover
	for _, x := range []float32{name.X + 5, action.X + 5, float32(right)} {
		tt.MoveTo(ui.Point{X: x, Y: float32(y)})
		tt.Frame()
		img := tt.Image()
		for _, edge := range []int{left, right} {
			if got := img.RGBAAt(edge, y); got != (color.RGBA{want.R, want.G, want.B, want.A}) {
				t.Fatalf("指针在 %.1f 时，行边缘 %d 没有高亮：%v", x, edge, got)
			}
		}
	}
}

// TestUIRefinements 验证本次 UI 优化：侧边栏折叠、部署独立高亮、事件联动跳转、
// 容量格式去尾零、详情页左对齐与日志排序切换。
func TestUIRefinements(t *testing.T) {
	// 1. gibs 去掉多余尾零，保留最多两位小数。
	if got := gibs(5 << 30); got != "5" {
		t.Errorf("5GiB 应显示为 5，实际 %q", got)
	}
	if got := gibs(5<<30 + 512<<20); got != "5.5" {
		t.Errorf("5.5GiB 应显示为 5.5，实际 %q", got)
	}

	// 2. 部署页在侧边栏有独立归属，不再错亮 Pod。
	if got := pageOf("/deployments"); got != "deployments" {
		t.Errorf("pageOf(/deployments) = %q, want deployments", got)
	}

	// 3. 侧边栏折叠快捷键 ⌘\ 与展开恢复，且左上角集群徽标位置与尺寸保持完全一致。
	a := newApp()
	tt := ui.NewTester(a.view, 1180, 760)
	if !tt.HasText("工作区") {
		t.Fatal("默认侧边栏应展开显示分组标题")
	}
	expandedBadge, ok := tt.Find("集群徽标")
	if !ok {
		t.Fatal("展开态找不到集群徽标")
	}
	// 折叠/展开现在是宽度过渡动画，等动画走完再断言最终状态。
	tt.Key(ui.Cmd, ui.KeyBackslash)
	tt.Advance(400 * time.Millisecond)
	tt.Frame()
	if !a.sidebarCollapsed || tt.HasText("工作区") {
		t.Fatal("⌘\\ 后侧边栏应收起隐藏分组标题")
	}
	// 两态共用同一棵树，徽标在收起态同样可寻：直接比较徽标本体，位置尺寸必须完全一致。
	collapsedBadge, ok := tt.Find("集群徽标")
	if !ok {
		t.Fatal("收起态找不到集群徽标")
	}
	if expandedBadge != collapsedBadge {
		t.Errorf("侧边栏展开/收起时左上角徽标不应改变位置或尺寸：展开 %+v vs 收起 %+v", expandedBadge, collapsedBadge)
	}
	tt.Key(ui.Cmd, ui.KeyBackslash)
	tt.Advance(400 * time.Millisecond)
	tt.Frame()
	if a.sidebarCollapsed || !tt.HasText("工作区") {
		t.Fatal("再次 ⌘\\ 应重新展开侧边栏")
	}

	// 4. 概览最近事件点击直接跳转对应 Pod 详情。
	if err := tt.Click("Unhealthy api-gateway-7d9f8c5b6d-2xq9d"); err != nil {
		// 演示数据 Reason 为空时标题用 Message
		if err2 := tt.Click("Unhealthy: restarting (CrashLoopBackOff) api-gateway-7d9f8c5b6d-2xq9d"); err2 != nil {
			t.Fatalf("点击最近事件失败: %v / %v", err, err2)
		}
	}
	if a.router.Path() != "/pod/default/api-gateway-7d9f8c5b6d-2xq9d" {
		t.Fatalf("点击 Pod 事件应进入对应 Pod 详情，实际 %q", a.router.Path())
	}

	// 5. 详情页页头标题、卡片内容左边缘统一对齐 20pt 基准线（侧栏 205 + 20 = 225）。
	tt.Advance(time.Second)
	tt.Frame()
	title, ok1 := tt.Find("Pod · default")
	factsTitle, ok2 := tt.Find("概况")
	if !ok1 || !ok2 {
		t.Fatalf("找不到详情页头或概况卡片：%v %v", ok1, ok2)
	}
	if title.X != 205+pageListInset {
		t.Errorf("详情页头左边缘应为 %.1f，实际 %.1f", float32(205+pageListInset), title.X)
	}
	// 无描边卡片的标题从左缘向内偏移 20pt。
	if factsTitle.X != title.X+20 {
		t.Errorf("概况卡片标题应与页头按同一基准线对齐：title.X=%.1f, factsTitle.X=%.1f", title.X, factsTitle.X)
	}

	// 6. 日志正序/倒序切换与无时间戳自适应。
	a.detailTab = 2
	a.invalidate()
	tt.Frame()
	if err := tt.Click("最新在前"); err != nil {
		t.Fatalf("点击日志排序切换失败: %v", err)
	}
	if !a.logChronological || !tt.HasText("最早在前") {
		t.Fatal("点击后应切换为最早在前")
	}

	// 7. 详情日志/事件与资源浏览页不重复放页内刷新按钮，统一走右上角全局刷新。
	if tt.HasText("刷新日志") {
		t.Error("日志页不应重复显示刷新按钮")
	}
	a.detailTab = 3
	a.invalidate()
	tt.Frame()
	if tt.HasText("刷新事件") {
		t.Error("Pod 事件页不应重复显示刷新按钮")
	}
	a.openPage("/network")
	tt.Frame()
	if _, ok := tt.Find("刷新"); ok {
		t.Error("资源浏览页不应重复显示刷新按钮")
	}

	// 8. 需要关注页支持 Esc 返回（先移开指针避免悬停触发单元格提示吞掉首次 Esc）。
	tt.MoveTo(ui.Point{X: 0, Y: 0})
	a.openPage("/overview")
	tt.Frame()
	a.openPage("/attention")
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.router.Path() != "/overview" {
		t.Errorf("需要关注页 Esc 应返回概览，实际 %q", a.router.Path())
	}
}

// TestYAMLManagedFieldsAndFoldAll 验证 managedFields 默认收起、点击胶囊展开，
// 以及工具栏「全部收起 / 全部展开」。
func TestYAMLManagedFieldsAndFoldAll(t *testing.T) {
	a := newApp()
	a.ensurePods()
	pod := a.pods[0]
	y := "metadata:\n  name: coredns\n  managedFields:\n  - manager: kube-apiserver\n    operation: Update\n    fieldsV1:\n      f:spec: {}\nspec:\n  containers:\n  - name: coredns\n    image: registry.k8s.io/coredns:v1.11\n"
	a.yamlCache = podDetailCache{key: pod.Namespace + "/" + pod.Name, text: y}
	a.router = ui.NewRouter("/pod/" + pod.Namespace + "/" + pod.Name)
	a.detailTab = 1
	tt := ui.NewTester(a.view, 1180, 760)

	// managedFields 默认收起：只见行头和折叠胶囊，不见内部噪声字段。
	if tt.HasText("manager: kube-apiserver") {
		t.Fatalf("managedFields 默认应处于收起状态，实际: %q", tt.Texts())
	}
	if !tt.HasText("⋯ 4 行") {
		t.Fatalf("managedFields 收起后应显示折叠胶囊，实际: %q", tt.Texts())
	}
	// 点击折叠胶囊直接展开。
	if err := tt.Click("⋯ 4 行"); err != nil {
		t.Fatalf("点击折叠胶囊失败: %v", err)
	}
	tt.Advance(time.Second)
	tt.Frame()
	if !tt.HasText("manager: kube-apiserver") {
		t.Fatalf("点击折叠胶囊后应展开 managedFields，实际: %q", tt.Texts())
	}

	// 工具栏全部收起 → 再全部展开。
	if err := tt.Click("全部收起"); err != nil {
		t.Fatalf("点击全部收起失败: %v", err)
	}
	tt.Advance(time.Second)
	tt.Frame()
	if tt.HasText("name: coredns") || tt.HasText("containers:") || !tt.HasText("全部展开") {
		t.Fatalf("全部收起后应隐藏顶层块内部并切换为全部展开，实际: %q", tt.Texts())
	}
	if err := tt.Click("全部展开"); err != nil {
		t.Fatalf("点击全部展开失败: %v", err)
	}
	tt.Advance(time.Second)
	tt.Frame()
	if !tt.HasText("name: coredns") || !tt.HasText("containers:") || !tt.HasText("全部收起") {
		t.Fatalf("全部展开后应恢复内容，实际: %q", tt.Texts())
	}
}

func TestPodDetailCopyText(t *testing.T) {
	const name = "api-gateway-7d9f8c5b6d-4xh2q"
	a := newApp()
	a.ensurePods()
	a.router = ui.NewRouter("/pod/default/" + name)
	tt := ui.NewTester(a.view, 1180, 760)
	for _, value := range []string{name, "Burstable"} {
		r, ok := tt.Find(value)
		if !ok {
			t.Fatalf("未找到详情文字 %q", value)
		}
		y := r.Y + r.H/2
		tt.Press(ui.Point{X: r.X + 1, Y: y}, 0)
		tt.MoveTo(ui.Point{X: r.X + r.W - 1, Y: y})
		tt.Release(ui.Point{X: r.X + r.W - 1, Y: y})
		tt.Key(ui.Cmd, ui.KeyC)
		if got := tt.Clipboard(); got != value {
			t.Errorf("拖选 %q 后复制得到 %q", value, got)
		}
		tt.RightClickAt(ui.Point{X: r.X + 3, Y: y})
		tt.Frame()
		if len(tt.Menu()) != 0 || tt.HasText("Select All") || tt.HasText("全选") {
			t.Fatalf("右键点击 %q 不应弹出选区菜单", value)
		}
	}
}

func TestSearchDialog(t *testing.T) {
	a := newApp()
	a.search = "api"
	tt := ui.NewTester(a.view, 980, 660)
	if err := tt.Click("搜索资源"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Advance(time.Second)
	tt.Type("payments-db")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	path := a.router.Path()
	if a.palette.open || !strings.HasSuffix(path, "/payments-db-0") || a.search != "api" {
		t.Fatalf("应打开匹配的详情并保留列表筛选，实际 %s", path)
	}
	tt.Advance(time.Second)
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("no-such-pod")
	if !tt.HasText("未找到匹配的资源或页面") {
		t.Fatal("未显示空状态")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.palette.open || a.router.Path() != path || a.search != "api" {
		t.Fatal("关闭浮层应保留详情和列表筛选")
	}
	tt.Advance(time.Second)
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Advance(time.Second)
	tt.ClickAt(ui.Point{X: 30, Y: 300})
	if a.palette.open || a.router.Path() != path {
		t.Fatal("点击外部应仅关闭浮层")
	}
	tt.Advance(time.Second)
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("coredns")
	tt.Advance(time.Second)
	if err := tt.Click("coredns-7d9f8-abc12"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.palette.open || a.router.Path() != "/pod/kube-system/coredns-7d9f8-abc12" {
		t.Fatalf("点击结果应进入详情，实际 %s", a.router.Path())
	}
}

func TestFilterTyping(t *testing.T) {
	a := newApp()
	a.openPage("/pods")
	tt := ui.NewTester(a.view, 1180, 760)
	if err := tt.Focus("搜索 Pod"); err != nil {
		t.Fatal(err)
	}
	tt.Type("pay")
	tt.Type("ments")
	if a.search != "payments" || !tt.Focused("搜索 Pod") || !tt.HasText("payments-db-0") {
		t.Fatalf("连续输入后筛选和焦点应保留，搜索词为 %q", a.search)
	}
}
