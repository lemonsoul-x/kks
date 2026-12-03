package deck

import (
	"context"
	"fmt"
	"log"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"

	corev1 "k8s.io/api/core/v1"

	"kube-deck/internal/k8s"
)

// 外观照搬 bowel（github.com/21stware/bowel）：标题栏里放页签，没有侧边栏；
// 纸与墨的配色、一个强调色，区块靠发丝线分隔而不是卡片边框。

// pal 是 bowel 的编辑风配色：纸与墨、一个强调色；状态色只出现在小圆点和标签上。
type pal struct {
	dark                       bool
	paper, paper2, card, sheet ui.Color
	ink, ink2, mute            ui.Color
	hair, hair2, hover         ui.Color
	signal, good, warn         ui.Color
	accent, onAccent           ui.Color
}

var lightPal = pal{
	paper: ui.Hex("#f6f4ef"), paper2: ui.Hex("#efece5"), card: ui.Hex("#fbfaf7"), sheet: ui.Hex("#fdfcf9"),
	ink: ui.Hex("#151413"), ink2: ui.Hex("#3b3936"), mute: ui.Hex("#8b877e"),
	hair: ui.RGBA(21, 20, 19, .11), hair2: ui.RGBA(21, 20, 19, .06), hover: ui.RGBA(21, 20, 19, .035),
	signal: ui.Hex("#e2462b"), good: ui.Hex("#2c9a5a"), warn: ui.Hex("#cf8a12"),
	accent: ui.Hex("#7A9E00"), onAccent: ui.Hex("#171615"),
}

var darkPal = pal{
	dark:  true,
	paper: ui.Hex("#171615"), paper2: ui.Hex("#1c1b1a"), card: ui.Hex("#201f1d"), sheet: ui.Hex("#242321"),
	ink: ui.Hex("#f3f1ec"), ink2: ui.Hex("#cfccc5"), mute: ui.Hex("#8e8a82"),
	hair: ui.RGBA(244, 243, 238, .11), hair2: ui.RGBA(244, 243, 238, .06), hover: ui.RGBA(244, 243, 238, .04),
	signal: ui.Hex("#ff5a3c"), good: ui.Hex("#3fc07a"), warn: ui.Hex("#f0a630"),
	accent: ui.Hex("#DDFB4C"), onAccent: ui.Hex("#171615"),
}

// applyTheme 把配色写进控件主题：输入框、弹出菜单、Toast 都跟着走。
func applyTheme(c *ui.Context, p *pal) {
	t := *c.Theme()
	t.Dark = p.dark
	t.Background, t.Text, t.TextMuted, t.Border = p.paper, p.ink, p.mute, p.hair
	t.Surface, t.SurfaceHover, t.SurfacePressed = p.card, p.paper2, p.paper2
	t.Accent, t.AccentText = p.accent, p.onAccent
	t.AccentHover, t.AccentPressed = p.accent.Mix(p.onAccent, .1), p.accent.Mix(p.onAccent, .2)
	t.Focus, t.Selection = p.accent.Alpha(.55), p.accent.Alpha(.25)
	t.Inverse, t.InverseText = p.ink, p.paper
	t.Success, t.Warning, t.Danger = p.good, p.warn, p.signal
	c.SetTheme(&t)
}

// motion 是 bowel 的动效曲线。
var motion = ui.Animation{Duration: 520 * time.Millisecond, Ease: ui.CubicBezier(.32, .86, .22, 1)}

// mustIcon 解析内联 SVG，失败则 panic（图标属于程序常量）。
func mustIcon(s string) *ui.SVG {
	return ui.MustParseSVG([]byte(s))
}

// 深/浅色切换的图标。
var (
	iconSun  = mustIcon(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.93 4.93l1.41 1.41M17.66 17.66l1.41 1.41M2 12h2M20 12h2M4.93 19.07l1.41-1.41M17.66 6.34l1.41-1.41"/></svg>`)
	iconMoon = mustIcon(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z" fill="currentColor"/></svg>`)
)

// app 是窗口展示的状态。视图函数每帧根据它重建界面。
type app struct {
	win *mygo.Window

	// client 是当前集群的访问抽象：真实 kubeconfig 或 mock。
	client k8s.ClusterClient

	// mgr 管理集群/context 的列举与切换（mock 或真实 kubeconfig）。
	mgr clusterManager

	// router 管理页面历史（概览 / Pod 列表 / Pod 详情）。
	router *ui.Router

	// darkOverride 手动主题覆盖：nil 跟随系统，非 nil 为显式深/浅色。
	darkOverride *bool

	// pods 是当前已加载的 Pod 列表（加载一次后缓存，切换集群时清空）。
	pods []corev1.Pod
	// podsLoaded 标记是否已加载。
	podsLoaded bool

	// nodes 缓存节点列表。
	nodes []corev1.Node
	// events 缓存最近事件。
	events []corev1.Event
	// namespaces 是命名空间列表（含状态与元数据）。
	namespaces []corev1.Namespace

	// namespace 是 Pod 列表的命名空间筛选（空 = 全部），status 是状态筛选（空 = 全部），
	// search 是它的搜索关键词。
	namespace string
	status    string
	search    string

	// podState 是 Pod 列表的滚动状态，podSort 是它点的排序列（空 = 有问题的在前）。
	podState ui.ListState
	podSort  ui.SortOrder
	// nodeState、nsState 是节点与命名空间列表的滚动状态。
	nodeState, nsState ui.ListState

	// detailTab 是详情页当前 tab（0=日志 1=YAML 2=事件）。
	detailTab int
	// infoH 是详情页上半段（信息模块）的高度上限，0 表示默认取上限
	// （日志区默认就是允许的最小高度）；拖动分割条调整。
	infoH float32
	// logSearch 是日志过滤关键词；logLevel 0 是全部，1 是仅警告/错误。
	logSearch string
	logLevel  int
	// logState、eventState 是详情页日志与事件列表的滚动状态。
	logState, eventState ui.ListState

	// logs/yaml 缓存详情页日志与 YAML（key = ns/name），避免每帧重建都重复拉取。
	logCache  podDetailCache
	yamlCache podDetailCache

	// 概览页的模拟指标数据（CPU/内存曲线）。
	cpuSeries []float64
	memSeries []float64

	// clusters 是当前可切换的集群列表。
	clusters       []k8s.Cluster
	clustersLoaded bool

	// 连接错误；空表示已连接。
	loadErr string
}

// clusterManager 抽象「列举集群 + 按 context 加载」，mock 与真实实现都满足它。
type clusterManager interface {
	ListClusters() ([]k8s.Cluster, error)
	Load() (k8s.ClusterClient, error)
	Context() string
	SetContext(name string)
}

func newApp() *app {
	a := &app{
		router:    ui.NewRouter("/overview"),
		cpuSeries: genSeries(60, 0.4, 0.75),
		memSeries: genSeries(60, 0.55, 0.78),
		mgr:       k8s.NewMockManager(),
	}
	a.connectCurrent()
	return a
}

// genSeries 生成 n 个在 [lo, hi] 区间平滑波动的采样点（多组正弦叠加，
// 视觉上接近真实的资源曲线，而不是随机噪声）。
func genSeries(n int, lo, hi float64) []float64 {
	out := make([]float64, n)
	mid := (lo + hi) / 2
	amp := (hi - lo) / 2
	for i := range out {
		t := float64(i) / float64(n)
		v := mid + amp*(0.60*math.Sin(2*math.Pi*t*1.3+0.5)+
			0.25*math.Sin(2*math.Pi*t*3.7+1.2)+
			0.15*math.Sin(2*math.Pi*t*7.1+2.8)+
			0.05*math.Sin(2*math.Pi*t*23.0))
		if v < lo {
			v = lo
		}
		if v > hi {
			v = hi
		}
		out[i] = v
	}
	return out
}

// connectCurrent 使用管理器当前 context 连接集群，并清空缓存。
func (a *app) connectCurrent() {
	c, err := a.mgr.Load()
	if err != nil {
		a.loadErr = err.Error()
		a.client = nil
		return
	}
	a.client = c
	a.loadErr = ""
	a.pods = nil
	a.podsLoaded = false
	a.nodes = nil
	a.events = nil
	a.namespaces = nil
	a.namespace = ""
	a.status = ""
	a.logCache = podDetailCache{}
	a.yamlCache = podDetailCache{}
}

// ensureClusters 惰性加载集群列表。
func (a *app) ensureClusters() {
	if a.clustersLoaded {
		return
	}
	cl, err := a.mgr.ListClusters()
	if err != nil {
		log.Printf("列出集群失败: %v", err)
		a.clusters = nil
	} else {
		a.clusters = cl
	}
	a.clustersLoaded = true
}

// ensurePods 惰性加载 Pod/节点/事件/命名空间列表。
func (a *app) ensurePods(c *ui.Context) {
	if a.podsLoaded || a.client == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if pods, err := k8s.ListPods(ctx, a.client, ""); err != nil {
		log.Printf("列出 Pod 失败: %v", err)
		a.pods = nil
	} else {
		a.pods = pods.Items
	}

	if ns, err := k8s.ListNamespaces(ctx, a.client); err == nil {
		a.namespaces = ns.Items
	}

	if nd, err := k8s.ListNodes(ctx, a.client); err == nil {
		a.nodes = nd.Items
	}

	if ev, err := k8s.ListEvents(ctx, a.client, ""); err == nil {
		a.events = ev.Items
	}

	a.podsLoaded = true
}

// filteredPods 按命名空间、阶段（status.phase）与搜索关键词筛选 Pod；status 空表示不限，
// 「Completed」对应 Succeeded 阶段。
func (a *app) filteredPods(status string) []corev1.Pod {
	q := strings.ToLower(strings.TrimSpace(a.search))
	out := make([]corev1.Pod, 0, len(a.pods))
	for _, p := range a.pods {
		if a.namespace != "" && p.Namespace != a.namespace {
			continue
		}
		if status != "" {
			ph := status
			if ph == "Completed" {
				ph = string(corev1.PodSucceeded)
			}
			if string(p.Status.Phase) != ph {
				continue
			}
		}
		if q != "" && !strings.Contains(strings.ToLower(p.Name), q) &&
			!strings.Contains(strings.ToLower(p.Namespace), q) {
			continue
		}
		out = append(out, p)
	}
	return out
}

// sortedPods 是筛选后、按 podSort 排好的 Pod。
func (a *app) sortedPods() []corev1.Pod {
	pods, s := a.filteredPods(a.status), a.podSort
	sort.SliceStable(pods, func(i, j int) bool {
		x, y := pods[i], pods[j]
		if s.Descending {
			x, y = y, x
		}
		switch s.Column {
		case "ns":
			return x.Namespace < y.Namespace
		case "restarts":
			return podRestarts(x) < podRestarts(y)
		default:
			return x.Name < y.Name
		}
	})
	if s.Column == "" {
		// 没选排序列时，有问题的 Pod 稳定排到前面。
		sort.SliceStable(pods, func(i, j int) bool { return podProblem(pods[i]) && !podProblem(pods[j]) })
	}
	return pods
}

// podStatusOptions 是状态筛选的选项：Kubernetes 定义的 Pod 阶段（status.phase）。
// Succeeded（跑完的 Job）在 kubectl 里显示 Completed，选项跟着用户见得到的叫法走。
var podStatusOptions = []string{
	string(corev1.PodPending), string(corev1.PodRunning), "Completed",
	string(corev1.PodFailed), string(corev1.PodUnknown),
}

// podsPerNode 数每个节点上的 Pod。
func (a *app) podsPerNode() map[string]int {
	out := map[string]int{}
	for _, p := range a.pods {
		if p.Spec.NodeName != "" {
			out[p.Spec.NodeName]++
		}
	}
	return out
}

// podsPerNamespace 数每个命名空间里的 Pod。
func (a *app) podsPerNamespace() map[string]int {
	out := map[string]int{}
	for _, p := range a.pods {
		out[p.Namespace]++
	}
	return out
}

// podStatusText 返回 Pod 的真实状态文本：容器等待原因（CrashLoopBackOff、
// ImagePullBackOff、ContainerCreating 等）比 phase 更能说明问题。
// 跑完的 Job（Succeeded）按 kubectl 的叫法显示 Completed。
func podStatusText(p corev1.Pod) string {
	if p.Status.Phase == corev1.PodSucceeded {
		return "Completed"
	}
	for _, cs := range p.Status.ContainerStatuses {
		if cs.State.Waiting != nil && cs.State.Waiting.Reason != "" {
			return cs.State.Waiting.Reason
		}
		if cs.State.Terminated != nil && cs.State.Terminated.Reason != "" {
			return cs.State.Terminated.Reason
		}
	}
	return string(p.Status.Phase)
}

// podStatusColor 将 Pod 状态归到状态色：正常、完成、等着、出错。
func podStatusColor(p *pal, pod corev1.Pod) ui.Color {
	switch podStatusText(pod) {
	case string(corev1.PodRunning):
		return p.good
	case "Completed":
		// 跑完的 Job：不算异常，也别拿绿色喊人，灰色安静待着。
		return p.mute
	case string(corev1.PodPending), string(corev1.PodUnknown), "ContainerCreating", "PodInitializing":
		return p.warn
	default:
		// CrashLoopBackOff、ImagePullBackOff、Failed、Error 等异常状态。
		return p.signal
	}
}

// podBucket 把 Pod 归入健康 / 完成 / 待定 / 异常四类，供统计使用。
func podBucket(phase corev1.PodPhase) string {
	switch phase {
	case corev1.PodRunning:
		return "ok"
	case corev1.PodSucceeded:
		return "done"
	case corev1.PodPending, corev1.PodUnknown:
		return "warn"
	default:
		return "err"
	}
}

// podProblem 判断 Pod 是否需要关注：非 Running、频繁重启或容器未就绪；
// 跑完的 Job（Succeeded）是正常收尾，不算。
func podProblem(p corev1.Pod) bool {
	if p.Status.Phase == corev1.PodSucceeded {
		return false
	}
	if p.Status.Phase != corev1.PodRunning {
		return true
	}
	if podRestarts(p) >= 5 {
		return true
	}
	return len(p.Status.ContainerStatuses) > 0 && !podReady(p)
}

// podProblemNote 一句话说明 Pod 需要关注的原因。
func podProblemNote(p corev1.Pod) string {
	st := podStatusText(p)
	switch {
	case st == string(corev1.PodPending) || st == "ContainerCreating" || st == "PodInitializing":
		return "等待调度或初始化"
	case st == string(corev1.PodFailed):
		return "执行失败"
	case st == string(corev1.PodRunning):
		if podRestarts(p) >= 5 {
			return fmt.Sprintf("重启 %d 次", podRestarts(p))
		}
		return "容器未就绪"
	default:
		return fmt.Sprintf("重启 %d 次", podRestarts(p))
	}
}

// podReadyCount 返回就绪容器数 / 容器总数（如 1/1）。
func podReadyCount(p corev1.Pod) (ready, total int) {
	for _, cs := range p.Status.ContainerStatuses {
		total++
		if cs.Ready {
			ready++
		}
	}
	if total == 0 {
		total = len(p.Spec.Containers)
	}
	return
}

// podRestarts 返回 Pod 的累计重启次数。
func podRestarts(p corev1.Pod) int32 {
	var n int32
	for _, cs := range p.Status.ContainerStatuses {
		n += cs.RestartCount
	}
	return n
}

// podReady 判断 Pod 是否就绪（Running 且容器 Ready）。
func podReady(p corev1.Pod) bool {
	if p.Status.Phase != corev1.PodRunning {
		return false
	}
	if len(p.Status.ContainerStatuses) == 0 {
		return true
	}
	for _, cs := range p.Status.ContainerStatuses {
		if !cs.Ready {
			return false
		}
	}
	return true
}

// nodeReady 判断节点是否就绪。
func nodeReady(n corev1.Node) bool {
	for _, c := range n.Status.Conditions {
		if c.Type == corev1.NodeReady {
			return c.Status == corev1.ConditionTrue
		}
	}
	return false
}

// nodeRoles 从节点标签提取角色（node-role.kubernetes.io/<role>）。
func nodeRoles(n corev1.Node) string {
	var roles []string
	for k := range n.Labels {
		if r, ok := strings.CutPrefix(k, "node-role.kubernetes.io/"); ok && r != "" {
			roles = append(roles, r)
		}
	}
	return strings.Join(roles, ",")
}

// nodeIP 返回节点内网 IP。
func nodeIP(n corev1.Node) string {
	for _, a := range n.Status.Addresses {
		if a.Type == corev1.NodeInternalIP {
			return a.Address
		}
	}
	return ""
}

// nodeAllocatable 返回节点可分配的 CPU 与内存（原样显示集群上报的数量字符串）。
func nodeAllocatable(n corev1.Node) (string, string) {
	cpu, mem := "—", "—"
	if v := n.Status.Allocatable.Cpu(); v != nil && !v.IsZero() {
		cpu = v.String()
	}
	if v := n.Status.Allocatable.Memory(); v != nil && !v.IsZero() {
		mem = v.String()
	}
	return cpu, mem
}

// humanAge 把时间说成「多久以前」。
func humanAge(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds 前", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm 前", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh 前", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd 前", int(d.Hours()/24))
	}
}

// issue 是一处要关注的事：一个 Pod，或者一个没就绪的节点。
type issue struct {
	name, note, status, route string
	col                       ui.Color
}

// problems 列出集群里要处理的事：有问题的 Pod 在前，没就绪的节点在后。
func (a *app) problems(p *pal) []issue {
	var out []issue
	for _, pod := range a.pods {
		if podProblem(pod) {
			out = append(out, issue{
				name: pod.Name, note: pod.Namespace + " · " + podProblemNote(pod),
				status: podStatusText(pod), route: "/pod/" + pod.Name, col: podStatusColor(p, pod),
			})
		}
	}
	for _, n := range a.nodes {
		if !nodeReady(n) {
			out = append(out, issue{n.Name, "节点未就绪，调度已暂停", "NotReady", "/nodes", p.signal})
		}
	}
	return out
}

// ============ 通用小件（照搬 bowel 的 ui.go） ============

// dot 是状态点：颜色说状态，不用再写一个带边框的徽章。
func dot(c *ui.Context, col ui.Color) ui.Element {
	return ui.Box(c).Size(7, 7).Radius(4).Background(col).Shrink(0)
}

// kicker 是区块上方的小字标签。
func kicker(c *ui.Context, p *pal, s string) ui.Element {
	return ui.Text(c, s).FontSize(10.5).FontWeight(600).LetterSpacing(1.5).TextColor(p.mute)
}

// pageHead 是列表页的页头：kicker、大标题、贴着基线的说明，右边放这一页的控件。
func pageHead(c *ui.Context, p *pal, kick, title, sub string, right func()) {
	ui.Row(c).Gap(18).Padding(18, 26, 12, 26).AlignItems(ui.End).Children(func() {
		ui.Column(c).Gap(4).Grow(1).Children(func() {
			kicker(c, p, kick)
			ui.Row(c).Gap(12).AlignItems(ui.Baseline).Children(func() {
				ui.Text(c, title).FontSize(34).FontWeight(700).LetterSpacing(-.6).TextColor(p.ink).NoWrap()
				ui.Text(c, sub).FontSize(13).FontWeight(500).FontFeatures("tnum").TextColor(p.mute).NoWrap()
			})
		})
		if right != nil {
			ui.Row(c).Padding(0, 0, 4, 0).Children(right)
		}
	})
}

// btn 是小的描边按钮，悬停时描边加深。
func btn(c *ui.Context, p *pal, label string) ui.Element {
	b := ui.ButtonBase(c).Padding(5, 11).Radius(7).Border(1, p.hair)
	if b.Hovered() {
		b.BorderColor(p.ink)
	}
	return b.Children(func() { ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(p.ink).NoWrap() })
}

// iconBtn 是纯图标按钮：32pt 的点击范围，悬停和按下有一层底色。
// icon 画出图标，用它拿到的颜色。
func iconBtn(c *ui.Context, p *pal, label string, icon func(col ui.Color)) ui.Element {
	b := ui.ButtonBase(c).Size(32, 32).Shrink(0).Radius(8).Label(label).Tooltip(label)
	col := p.mute
	switch {
	case b.Pressed():
		b.Background(p.hair)
		col = p.ink
	case b.Hovered():
		b.Background(p.hair2)
		col = p.ink
	}
	return b.Children(func() { icon(col) })
}

// tag 是小标签：用状态色淡淡地染一层底。
func tag(c *ui.Context, p *pal, text string, col ui.Color) ui.Element {
	b := ui.Box(c).Padding(1, 6).Radius(4).Shrink(0).Background(col.Alpha(.12))
	b.Children(func() { ui.Text(c, text).FontSize(10.5).FontWeight(600).TextColor(col).NoWrap() })
	return b
}

// chevron 是「点开会展开」的记号：一个小小的 V，收起时朝下，展开时朝上。
func chevron(c *ui.Context, col ui.Color, up bool) ui.Element {
	return ui.Box(c).Size(9, 6).Shrink(0).Draw(func(pt *ui.Painter, r ui.Rect) {
		tip, ends := r.Y+r.H-1, r.Y+1
		if up {
			tip, ends = ends, tip
		}
		var path ui.Path
		path.MoveTo(r.X+1, ends).LineTo(r.X+r.W/2, tip).LineTo(r.X+r.W-1, ends).Cap(ui.RoundCap)
		pt.StrokePath(&path, 1.3, col)
	})
}

// seg 是分段选择：一条轨道，选中的那一段浮起来。
func seg(c *ui.Context, p *pal, sel *int, labels ...string) ui.Element {
	sg := ui.SegmentedBase(c, sel, len(labels))
	sg.Track.Padding(2).Radius(8).Background(p.hair2).Gap(0)
	sg.Track.Children(func() {
		for i, l := range labels {
			s := sg.Segment(i).Padding(3, 11).Radius(6)
			col, w := p.ink2, 500
			if i == *sel {
				s.Background(p.card).Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, .12))
				col, w = p.ink, 600
			}
			s.Children(func() { ui.Text(c, l).FontSize(12).FontWeight(w).TextColor(col).NoWrap() })
		}
	})
	return sg.Track
}

// dropDown 是小的下拉选择：描边的触发器，弹出面板里高亮项反色。
func dropDown(c *ui.Context, p *pal, sel *string, options []string, label string) ui.Element {
	s := ui.SelectBase(c, sel)
	s.Trigger.Row().Gap(6).AlignItems(ui.Center).Padding(3, 8).Radius(7).Border(1, p.hair).Background(p.card).Label(label)
	if s.Trigger.Hovered() {
		s.Trigger.BorderColor(p.ink)
	}
	s.Trigger.Children(func() {
		ui.Text(c, *sel).FontSize(12).TextColor(p.ink).NoWrap()
		chevron(c, p.mute, s.Open())
	})
	s.Popup(func(panel ui.Element) {
		panel.Margin(4, 0, 0, 0).Padding(4).Radius(9).Background(p.sheet).Border(1, p.hair).Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, .12)).MinWidth(120)
		ui.Scroll(c).MaxHeight(320).Children(func() {
			for _, o := range options {
				item := s.Item(o).Padding(5, 10).Radius(6)
				col := p.ink
				if item.Highlighted() {
					item.Background(p.ink)
					col = p.paper
				}
				item.Children(func() { ui.Text(c, o).FontSize(12).TextColor(col).NoWrap() })
			}
		})
	})
	return s.Trigger
}

// ============ 主视图 ============

// pages 是标题栏里的页签：一个页签是一个地方，⌘1–4 切换。
var pages = []struct{ id, label, route string }{
	{"overview", "概览", "/overview"},
	{"pods", "Pod", "/pods"},
	{"nodes", "节点", "/nodes"},
	{"namespaces", "命名空间", "/namespaces"},
}

var tabKeys = []ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4}

// pageOf 是路径所在的页签：/pod/<名字> 的详情页算在 Pod 页里。
func pageOf(path string) string {
	if strings.HasPrefix(path, "/pod/") {
		return "pods"
	}
	return strings.TrimPrefix(path, "/")
}

func (a *app) view(c *ui.Context) {
	// 默认跟随系统深浅色，右上角的按钮可以覆盖。
	dark := c.Theme().Dark
	if a.darkOverride != nil {
		dark = *a.darkOverride
	}
	p := &lightPal
	if dark {
		p = &darkPal
	}
	applyTheme(c, p)
	a.ensureClusters()
	a.ensurePods(c)

	// ⌘1–4 切换页签；详情页里 Esc 收起，回到来的那一页。
	for i, pg := range pages {
		if c.Shortcut(ui.Cmd, tabKeys[i]) {
			a.router.Push(pg.route)
		}
	}
	if strings.HasPrefix(a.router.Path(), "/pod/") && c.Shortcut(0, ui.KeyEscape) {
		a.router.Back()
	}

	ui.Column(c).Fill().Children(func() {
		a.titleBar(c, p, dark)
		a.router.View(c, func(r *ui.Route) {
			switch {
			case r.Match("/overview"):
				r.Title("集群概览")
				a.overview(c, p)
			case r.Match("/pods"):
				r.Title("Pod")
				a.podList(c, p)
			case r.Match("/nodes"):
				r.Title("节点")
				a.nodeList(c, p)
			case r.Match("/namespaces"):
				r.Title("命名空间")
				a.namespaceList(c, p)
			case r.Match("/pod/{name}"):
				r.Title("Pod 详情")
				a.podDetail(c, p, r)
			default:
				r.Title("集群概览")
				a.overview(c, p)
			}
		})
	})
}

// titleBar：左边是页签，中间是需要关注的事，右边是集群和外观；下面不画线。
// 它的 50 就是 main 里 TrafficLightPosition 给的高度，红绿灯落在正中，与页签对齐。
func (a *app) titleBar(c *ui.Context, p *pal, dark bool) {
	bar := c.TitleBar()
	ui.Row(c).Height(max(bar.Height, 50)).Padding(0, bar.Right+16, 0, bar.Left+14).Gap(16).AlignItems(ui.Center).DragWindow().Children(func() {
		track := ui.Row(c).Gap(2).Padding(3).Radius(10).Shrink(0).Background(p.hair2)
		track.Children(func() {
			for _, pg := range pages {
				on := pageOf(a.router.Path()) == pg.id
				b := ui.ButtonBase(c).Padding(4, 16).Radius(7)
				if on {
					b.Background(p.accent)
				}
				if b.Clicked() {
					a.router.Push(pg.route)
				}
				b.Children(func() {
					col := p.ink2
					if on {
						col = p.onAccent
					}
					ui.Text(c, pg.label).FontSize(13).FontWeight(600).TextColor(col)
				})
			}
		})
		a.notice(c, p)
		a.clusterPill(c, p)

		icon, tip := iconSun, "切换到浅色"
		if !dark {
			icon, tip = iconMoon, "切换到深色"
		}
		if iconBtn(c, p, tip, func(col ui.Color) { ui.Icon(c, icon).Size(16, 16).TextColor(col) }).Clicked() {
			target := !dark
			a.darkOverride = &target
		}
	})
}

// notice 是页签后面那句话：连不上，或者不在这几页时集群里有问题。
// 它占剩下的宽度，放不下就省略。
func (a *app) notice(c *ui.Context, p *pal) {
	row := ui.Row(c).Grow(1).Basis(0).Shrink(1)
	text, col, link := "", p.warn, ""
	switch {
	case a.loadErr != "":
		text, col, link = "连接失败", p.signal, "选择 kubeconfig…"
	case pageOf(a.router.Path()) != "overview":
		if n := len(a.problems(p)); n > 0 {
			text, link = fmt.Sprintf("%d 处需要关注", n), "查看 →"
		} else {
			return
		}
	default:
		return
	}
	row.Children(func() {
		ui.Row(c.Key("notice")).Gap(8).AlignItems(ui.Center).Shrink(1).
			Transition(ui.ElementTransition{Animation: &motion, Enter: &ui.Motion{Opacity: 0}, Exit: &ui.Motion{Opacity: 0}}).
			Children(func() {
				dot(c, col)
				t := ui.Text(c, text).FontSize(12.5).FontWeight(500).TextColor(p.ink).SingleLine().Shrink(1)
				if a.loadErr != "" {
					t.Tooltip(a.loadErr)
				}
				b := ui.ButtonBase(c).Shrink(0).Padding(5, 6).Margin(-5, -6)
				if b.Clicked() {
					if a.loadErr != "" {
						a.chooseKubeconfig()
					} else {
						a.router.Push("/overview")
					}
				}
				b.Children(func() { ui.Text(c, link).FontSize(12.5).FontWeight(600).Underline().TextColor(p.ink).NoWrap() })
			})
	})
}

// clusterPill 是集群切换器：状态点加集群名，点开是 context 列表。
func (a *app) clusterPill(c *ui.Context, p *pal) {
	name, col := "未连接", p.signal
	if a.client != nil {
		name, col = a.client.Config().Name, p.good
	}
	b := ui.ButtonBase(c).Row().Gap(6).AlignItems(ui.Center).Padding(4, 11).Radius(999).Background(p.hair2).Tooltip("切换集群")
	if b.Hovered() {
		b.Background(p.hair)
	}
	b.Children(func() {
		dot(c, col)
		ui.Text(c, name).FontSize(12).FontWeight(600).TextColor(p.ink2).NoWrap()
		chevron(c, p.mute, false)
	})
	b.PopoverMenuButton(func(m *ui.Menu) {
		for _, cl := range a.clusters {
			it := m.Item(cl.Name)
			if cl.Name == a.mgr.Context() {
				it.Checked(true)
			}
			if it.Chosen() {
				a.switchCluster(cl.Name)
				c.Toast("已切换到 " + cl.Name)
			}
		}
		m.Separator()
		if m.Item("选择 kubeconfig…").Chosen() {
			a.chooseKubeconfig()
		}
	})
}

// switchCluster 切换到指定 context 并重连。
func (a *app) switchCluster(name string) {
	if a.mgr.Context() == name {
		return
	}
	a.mgr.SetContext(name)
	a.connectCurrent()
}

// refresh 重新加载当前集群数据（不清空连接，仅刷新缓存）。
func (a *app) refresh() {
	a.podsLoaded = false
	a.pods = nil
	a.nodes = nil
	a.events = nil
	a.namespaces = nil
	a.logCache = podDetailCache{}
	a.yamlCache = podDetailCache{}
}

// chooseKubeconfig 打开原生文件对话框选择 kubeconfig，随后切到真实数据源。
func (a *app) chooseKubeconfig() {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Title:   "选择 kubeconfig",
			Message: "选择要加载的 Kubernetes 配置文件",
			Parent:  a.win,
		})
		if err != nil || len(paths) == 0 {
			return
		}
		path := paths[0]
		// 切换到真实 kubeconfig 管理器。
		mgr := k8s.NewManager(path)
		if _, err := mgr.ListClusters(); err != nil {
			mygo.Dialog.Error("加载失败", err.Error())
			return
		}
		a.mgr = mgr
		a.clustersLoaded = false
		a.clusters = nil
		a.connectCurrent()
	}()
}

// ============ 通用小件：板面与表格 ============

// cell 把 e 做成板面上的格子：不透明的纸色块，盖住底下的发丝线；放不下的内容裁掉。
func cell(e ui.Element, p *pal) ui.Element {
	return e.Column().Justify(ui.Start).AlignItems(ui.Stretch).Grow(1).Basis(0).MinWidth(0).MinHeight(0).
		Clip().Background(p.paper).Padding(20, 26, 16, 26)
}

// boardCell 是能点开的格子：悬停有一层很淡的底色，点一下去那一页。
func (a *app) boardCell(c *ui.Context, p *pal, label, route string) ui.Element {
	b := cell(ui.ButtonBase(c), p).Label(label)
	if b.Hovered() {
		b.Background(p.paper.Mix(p.ink, .035))
	}
	if b.Clicked() {
		a.router.Push(route)
	}
	return b
}

// bigNum 是格子里的那个大数字：强调色、等宽数字。
func bigNum(c *ui.Context, p *pal, s string) ui.Element {
	return ui.Text(c, s).FontSize(38).FontWeight(600).LetterSpacing(-1).FontFeatures("tnum").TextColor(p.accent)
}

// hairRow 是板面格子里的一行，下面一条发丝线。
func hairRow(c *ui.Context, p *pal) ui.Element {
	return ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(5, 0).BorderWidth(0, 0, 1, 0).BorderColor(p.hair2)
}

// statRow 是「状态点 + 名字 + 右边的数字」一行；mark 透明时没有状态点。
func statRow(c *ui.Context, p *pal, mark ui.Color, label, right string) {
	hairRow(c, p).Children(func() {
		if mark.A > 0 {
			dot(c, mark)
		}
		ui.Text(c, label).FontSize(12).TextColor(p.ink2).SingleLine().Grow(1)
		ui.Text(c, right).FontSize(12).FontFeatures("tnum").TextColor(p.ink).NoWrap()
	})
}

// cellFoot 是格子最下面的一行：左边一句小结，右边「点开查看全部」。
func cellFoot(c *ui.Context, p *pal, left string) {
	ui.Row(c).Margin(8, 0, 0, 0).Children(func() {
		ui.Text(c, left).FontSize(11).TextColor(p.mute).Grow(1)
		ui.Text(c, "点开查看全部").FontSize(11).TextColor(p.mute)
	})
}

// column 是表格的一列：title 是表头，sort 非空时点它排序。w 是固定宽度，
// 否则按 grow 分剩下的宽度，但不少于 min。end 的列是数字，靠右。
type column struct {
	title, sort  string
	w, grow, min float32
	end          bool
}

const tableGap, tablePadX = 10, 4

// rowWidth 是一行至少多宽：窗口更窄时表格横向滚动，而不是把列挤扁。
func rowWidth(cols []column) float32 {
	w := float32(2*tablePadX + tableGap*(len(cols)-1))
	for _, c := range cols {
		w += c.w + c.min
	}
	return w
}

// colCell 把 e 排成第 i 列：固定宽度，或者按比例分剩下的宽度。
func colCell(e ui.Element, cols []column, i int) ui.Element {
	if cols[i].w > 0 {
		return e.Width(cols[i].w).Shrink(0)
	}
	return e.Grow(cols[i].grow).Basis(0).MinWidth(cols[i].min)
}

// clip 让文字只占一行，放不下用省略号。
func clip(e ui.Element) ui.Element { return e.MaxLines(1).Ellipsis("…") }

// tableHead 是表头：小字标签；可排序的列点一下按它排（字从 A 到 Z，数字从大到小），再点反过来。
func tableHead(c *ui.Context, p *pal, cols []column, sort *ui.SortOrder) ui.Element {
	head := ui.Row(c).Gap(tableGap).Padding(9, tablePadX+26, 7, tablePadX+26).AlignItems(ui.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(p.hair2).ClipX()
	head.Children(func() {
		for i, cl := range cols {
			if cl.title == "" {
				colCell(ui.Row(c), cols, i)
				continue
			}
			label, col := cl.title, p.mute
			justify := ui.Start
			if cl.end {
				justify = ui.End
			}
			// 可排序的列是按钮；其余只是一格文字。两种只建一个，多了会多出一个空格子。
			var h ui.Element
			if cl.sort == "" {
				h = ui.Row(c).Justify(justify)
			} else {
				b := ui.ButtonBase(c).Row().Justify(justify)
				if sort.Column == cl.sort {
					col = p.ink
					label = cl.title + " ↓"
					if !sort.Descending {
						label = cl.title + " ↑"
					}
				}
				if b.Clicked() {
					if sort.Column == cl.sort {
						sort.Descending = !sort.Descending
					} else {
						*sort = ui.SortOrder{Column: cl.sort, Descending: cl.end}
					}
				}
				h = b
			}
			colCell(h, cols, i).Children(func() {
				ui.Text(c, label).FontSize(10.5).FontWeight(600).LetterSpacing(.8).TextColor(col).NoWrap()
			})
		}
	})
	return head
}

// table 画出 n 行（只搭看得见的那些），表头跟着表格横向滚动；没有行时显示 empty。
func table(c *ui.Context, p *pal, state *ui.ListState, cols []column, n int, row func(int), empty string) ui.Element {
	box := ui.Column(c).Grow(1).MinHeight(0)
	box.Children(func() {
		head := tableHead(c, p, cols, state.Sort)
		list := ui.List(c, state, n, func(i int) { ui.Column(c).Children(func() { row(i) }) }).
			Grow(1).MinHeight(0).Padding(0, 26, 16, 26).RowWidth(rowWidth(cols))
		list.Children(func() {
			if n == 0 {
				ui.Text(c, empty).FontSize(12.5).TextColor(p.mute).Padding(40, 0).TextAlign(ui.Center).FillWidth()
			}
		})
		head.ScrollWith(list)
	})
	return box
}

// rowShell 是表格里的一行：下面一条发丝线。
func rowShell(c *ui.Context, p *pal) ui.Element {
	return ui.Row(c).Justify(ui.Start).AlignItems(ui.Center).Gap(tableGap).Padding(8, tablePadX).
		BorderWidth(0, 0, 1, 0).BorderColor(p.hair2)
}

// tableRow 是点得开的行：悬停有一层底色，底色渐变过去。
func tableRow(c *ui.Context, p *pal) ui.Element {
	row := ui.ButtonBase(c).Row().Justify(ui.Start).AlignItems(ui.Center).Gap(tableGap).Padding(8, tablePadX).
		BorderWidth(0, 0, 1, 0).BorderColor(p.hair2).Transition(ui.ElementTransition{Colors: true, Duration: 160 * time.Millisecond})
	if row.Hovered() {
		row.Background(p.hover)
	}
	return row
}

// num 是表格里靠右的一个数字。
func num(c *ui.Context, cols []column, i int, s string, col ui.Color) {
	colCell(ui.Text(c, s).FontSize(12).FontFeatures("tnum").TextColor(col).NoWrap().TextAlign(ui.End), cols, i)
}

// ============ 概览页 ============

// overview 是一块板面：格子之间只有发丝线，每格一个大数字、几行明细。
func (a *app) overview(c *ui.Context, p *pal) {
	issues := a.problems(p)
	var running, pending, failed, completed int
	for _, pod := range a.pods {
		switch podBucket(pod.Status.Phase) {
		case "ok":
			running++
		case "done":
			completed++
		case "warn":
			pending++
		default:
			failed++
		}
	}

	// 容器底色是发丝线色，格子间 1px 的间隙透出来就是线。
	board := ui.Column(c).Fill().Background(p.hair).Gap(1)
	// 上面一行按内容定高，剩下的都给图表那一行。
	board.Children(func() {
		ui.Row(c).Shrink(0).Background(p.hair).Gap(1).AlignItems(ui.Stretch).Children(func() {
			a.healthCell(c, p, issues)

			podCell := a.boardCell(c, p, "查看全部 Pod", "/pods")
			podCell.Children(func() {
				kicker(c, p, "Pod")
				bigNum(c, p, fmt.Sprint(len(a.pods))).Margin(10, 0, 0, 0)
				ui.Column(c).Margin(10, 0, 0, 0).Children(func() {
					statRow(c, p, p.good, "Running", fmt.Sprint(running))
					statRow(c, p, p.warn, "Pending", fmt.Sprint(pending))
					statRow(c, p, p.signal, "Failed", fmt.Sprint(failed))
					statRow(c, p, p.mute, "Completed", fmt.Sprint(completed))
				})
				ui.Box(c).Grow(1)
				cellFoot(c, p, fmt.Sprintf("%d 个命名空间", len(a.namespaces)))
			})

			a.nodeCell(c, p)
		})
		ui.Row(c).Grow(1).MinHeight(0).Background(p.hair).Gap(1).AlignItems(ui.Stretch).Children(func() {
			a.utilCell(c, p)

			podsPerNS := a.podsPerNamespace()
			nsCell := a.boardCell(c, p, "查看全部命名空间", "/namespaces")
			nsCell.Children(func() {
				kicker(c, p, "命名空间")
				bigNum(c, p, fmt.Sprint(len(a.namespaces))).Margin(8, 0, 0, 0)
				ui.Column(c).Margin(8, 0, 0, 0).Children(func() {
					for _, ns := range a.namespaces[:min(len(a.namespaces), 5)] {
						statRow(c, p, ui.Color{}, ns.Name, fmt.Sprint(podsPerNS[ns.Name]))
					}
				})
				ui.Box(c).Grow(1)
				cellFoot(c, p, "")
			})

			a.eventsCell(c, p)
		})
	})
}

// healthCell 是概览的主角：一句话说清集群好不好，下面逐条列出要处理的事，点一条直达。
func (a *app) healthCell(c *ui.Context, p *pal, issues []issue) {
	badPods, badNodes := 0, 0
	for _, it := range issues {
		if it.route == "/nodes" {
			badNodes++
		} else {
			badPods++
		}
	}
	state, name, sub := p.good, "未连接", ""
	if a.client != nil {
		name = a.client.Config().Name
	}
	switch {
	case len(issues) > 0:
		state, sub = p.signal, fmt.Sprintf("%d 个 Pod 有问题 · %d 个节点未就绪", badPods, badNodes)
	case a.client != nil:
		sub = fmt.Sprintf("%d 个 Pod · %d 个节点 · %d 个命名空间", len(a.pods), len(a.nodes), len(a.namespaces))
	}

	// 这一格比别的格子宽一点：放得下一整句标题。
	cell(ui.Column(c), p).Grow(1.3).Padding(24, 26, 18, 26).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			dot(c, state)
			kicker(c, p, "集群 · "+name)
		})
		// 标题只有两种，都占一行：数字用状态色，其余用墨色。
		var head ui.Element
		if len(issues) > 0 {
			head = ui.RichText(c,
				ui.Span{Text: fmt.Sprint(len(issues)), Size: 40, Weight: 700, Color: p.signal, LetterSpacing: -.8},
				ui.Span{Text: " 处需要关注", Size: 40, Weight: 700, Color: p.ink, LetterSpacing: -.8},
			)
		} else {
			head = ui.Text(c, "一切正常").FontSize(40).FontWeight(700).LetterSpacing(-.8).TextColor(p.ink)
		}
		head.Margin(14, 0, 0, 0)
		ui.Text(c, sub).FontSize(13.5).TextColor(p.ink2).Margin(8, 0, 0, 0).MaxLines(2)
		if a.loadErr != "" {
			ui.Text(c, a.loadErr).FontSize(12.5).TextColor(p.signal).Margin(8, 0, 0, 0).MaxLines(3)
		}
		ui.Column(c).Margin(14, 0, 0, 0).ClipY().Children(func() {
			if len(issues) == 0 {
				ui.Text(c, "没有需要处理的问题").FontSize(12.5).TextColor(p.mute)
				return
			}
			for _, it := range issues[:min(len(issues), 4)] {
				a.issueRow(c, p, it)
			}
			if len(issues) > 4 {
				ui.Text(c, fmt.Sprintf("还有 %d 处，去对应的页面看", len(issues)-4)).
					FontSize(11.5).TextColor(p.mute).Margin(8, 0, 0, 4)
			}
		})
	})
}

// issueRow 是一条要处理的事，两行：名字和它的状态，下面一行原因；点一下去它那一页。
func (a *app) issueRow(c *ui.Context, p *pal, it issue) {
	row := tableRow(c, p).AlignItems(ui.Start).Label(it.name + " " + it.status)
	if row.Clicked() {
		a.router.Push(it.route)
	}
	row.Children(func() {
		// 状态点和第一行的文字对齐。
		ui.Row(c).Justify(ui.Center).AlignItems(ui.Center).Size(17, 17).Shrink(0).Children(func() { dot(c, it.col) })
		ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
			ui.Row(c).Gap(10).AlignItems(ui.Baseline).Children(func() {
				ui.Text(c, it.name).FontSize(12.5).FontWeight(600).TextColor(p.ink).
					MaxLines(1).Ellipsis("…").Tooltip(it.name).Grow(1).Shrink(1).MinWidth(0)
				ui.Text(c, it.status).FontSize(11.5).TextColor(p.ink2).NoWrap()
			})
			ui.Text(c, it.note).FontSize(11.5).TextColor(p.mute).MaxLines(1).Ellipsis("…")
		})
	})
}

// nodeCell 是「节点」格：就绪数和一个大分数，下面每个节点一行。
func (a *app) nodeCell(c *ui.Context, p *pal) {
	ready := 0
	for _, n := range a.nodes {
		if nodeReady(n) {
			ready++
		}
	}
	podsPerNode := a.podsPerNode()
	b := a.boardCell(c, p, "查看全部节点", "/nodes")
	b.Children(func() {
		kicker(c, p, "节点")
		ui.Row(c).Gap(8).AlignItems(ui.Baseline).Margin(10, 0, 0, 0).Children(func() {
			bigNum(c, p, fmt.Sprintf("%d/%d", ready, len(a.nodes)))
			ui.Text(c, "就绪").FontSize(13).FontWeight(500).TextColor(p.mute)
		})
		ui.Column(c).Margin(10, 0, 0, 0).ClipY().Children(func() {
			for _, n := range a.nodes[:min(len(a.nodes), 5)] {
				state, nameCol := nodeMark(n, p)
				hairRow(c, p).Children(func() {
					dot(c, state)
					ui.Text(c, n.Name).FontSize(12).FontWeight(600).TextColor(nameCol).NoWrap()
					ui.Text(c, nodeRoles(n)).FontSize(11.5).TextColor(p.mute).MaxLines(1).Ellipsis("…").Grow(1).Shrink(1).MinWidth(0)
					ui.Text(c, fmt.Sprint(podsPerNode[n.Name])).FontSize(12).FontFeatures("tnum").TextColor(p.ink2).NoWrap()
				})
			}
		})
		ui.Box(c).Grow(1)
		cellFoot(c, p, "")
	})
}

// utilCell 是「资源利用率」：两条线，网格线是发丝线。曲线是模拟数据。
func (a *app) utilCell(c *ui.Context, p *pal) {
	// y 轴取两条曲线的实际范围，避免 0–100% 把曲线压扁成一团。
	lo, hi := a.cpuSeries[0], a.cpuSeries[0]
	for _, s := range [][]float64{a.cpuSeries, a.memSeries} {
		for _, v := range s {
			lo, hi = min(lo, v), max(hi, v)
		}
	}
	pad := (hi - lo) * 0.12
	y := chart.NewLinear(max(0, lo-pad), min(1, hi+pad)).Nice(4)
	y.Format = func(v float64) string { return fmt.Sprintf("%.0f%%", 100*v) }
	yt := y.Ticks(4)

	x := chart.NewLinear(0, float64(len(a.cpuSeries)))
	cpuXs, cpuYs := make([]float32, len(a.cpuSeries)), make([]float32, len(a.cpuSeries))
	memXs, memYs := make([]float32, len(a.memSeries)), make([]float32, len(a.memSeries))
	for i := range a.cpuSeries {
		cpuXs[i], cpuYs[i] = x.At(float64(i)), y.At(a.cpuSeries[i])
	}
	for i := range a.memSeries {
		memXs[i], memYs[i] = x.At(float64(i)), y.At(a.memSeries[i])
	}

	cell(ui.Column(c), p).Padding(20, 18, 8, 26).Children(func() {
		ui.Row(c).Gap(14).AlignItems(ui.Center).Padding(0, 8, 0, 0).Children(func() {
			kicker(c, p, "资源利用率")
			ui.Box(c).Grow(1)
			legendLine(c, p, p.accent, "CPU")
			legendLine(c, p, p.ink2, "内存")
		})
		chart.Plot(c, chart.Axes{Left: yt}, func(area ui.Element) {
			area.Draw(func(pt *ui.Painter, r ui.Rect) {
				for _, tick := range yt {
					pt.Line(r.X, chart.Y(r, tick.At), r.X+r.W, chart.Y(r, tick.At), 1, p.hair2)
				}
				// 先画内存，再画 CPU：叠在一起时 CPU 那条更醒目。
				pt.StrokePath(chart.Line(r, memXs, memYs, chart.CurveMonotone), 1.5, p.ink2)
				pt.FillPath(chart.Area(r, cpuXs, nil, cpuYs, chart.CurveMonotone), p.accent.Alpha(.18))
				pt.StrokePath(chart.Line(r, cpuXs, cpuYs, chart.CurveMonotone), 2, p.accent)
			})
		}).Grow(1).Margin(10, 0, 6, 0).GapX(8).GapY(6)
	})
}

// legendLine 是图例的一项：一小段线和它的名字。
func legendLine(c *ui.Context, p *pal, col ui.Color, label string) {
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Size(10, 3).Radius(2).Background(col)
		ui.Text(c, label).FontSize(11.5).TextColor(p.mute)
	})
}

// eventsCell 是「最近事件」：时间淡掉，有问题的正文用状态色，是谁的跟在后面。
func (a *app) eventsCell(c *ui.Context, p *pal) {
	cell(ui.Column(c), p).Children(func() {
		kicker(c, p, "最近事件")
		ui.Column(c).Gap(7).Margin(14, 0, 0, 0).Children(func() {
			if len(a.events) == 0 {
				ui.Text(c, "暂无事件").FontSize(12).TextColor(p.mute)
				return
			}
			for _, ev := range a.events[:min(len(a.events), 8)] {
				col := p.ink2
				if ev.Type == "Error" {
					col = p.signal
				} else if ev.Type == "Warning" {
					col = p.warn
				}
				ui.Row(c).Gap(10).Children(func() {
					ui.Text(c, humanAge(ev.LastTimestamp.Time)).FontSize(11.5).FontFeatures("tnum").TextColor(p.mute).Width(52).Shrink(0)
					ui.RichText(c,
						ui.Span{Text: ev.Message, Size: 11.5, Color: col},
						ui.Span{Text: "  " + ev.InvolvedObject.Name, Size: 11.5, Color: p.mute},
					).MaxLines(1).Ellipsis("…").Grow(1).Shrink(1).MinWidth(0)
				})
			}
		})
	})
}

// ============ Pod 列表页 ============

// podCols 是 Pod 表：状态点、名称、命名空间、节点、状态，数字都在右边。
var podCols = []column{
	{w: 12},
	{title: "名称", sort: "name", grow: 1.6, min: 150},
	{title: "命名空间", sort: "ns", w: 120},
	{title: "节点", w: 110},
	{title: "状态", grow: 1, min: 110},
	{title: "就绪", w: 52, end: true},
	{title: "重启", sort: "restarts", w: 64, end: true},
	{title: "创建", w: 76, end: true},
}

// allNamespaces、allStatuses 是命名空间与状态筛选里「不筛」的那一项；
// app.namespace、app.status 用空串表示它们。
const allNamespaces, allStatuses = "全部命名空间", "全部状态"

func (a *app) podList(c *ui.Context, p *pal) {
	pods := a.sortedPods()
	problems := 0
	for _, pod := range pods {
		if podProblem(pod) {
			problems++
		}
	}
	sub := fmt.Sprintf("%d 个", len(pods))
	if problems > 0 {
		sub += fmt.Sprintf(" · %d 个需要关注", problems)
	}

	ui.Column(c).Fill().Children(func() {
		pageHead(c, p, "工作负载", "Pod", sub, func() {
			if btn(c, p, "刷新").Clicked() {
				a.refresh()
				c.Toast("已刷新")
			}
		})
		// 查询栏：搜索、命名空间和状态筛选只管这一页的表格。
		ui.Row(c).Gap(10).Padding(6, 26, 10, 26).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(p.hair).Children(func() {
			ui.SearchField(c, &a.search).Placeholder("搜索名称、命名空间").Label("搜索 Pod").Grow(1)
			opts := []string{allNamespaces}
			for _, ns := range a.namespaces {
				opts = append(opts, ns.Name)
			}
			sel := a.namespace
			if sel == "" {
				sel = allNamespaces
			}
			if dropDown(c, p, &sel, opts, "命名空间").Changed() {
				a.namespace = ""
				if sel != allNamespaces {
					a.namespace = sel
				}
			}
			sel = a.status
			if sel == "" {
				sel = allStatuses
			}
			if dropDown(c, p, &sel, append([]string{allStatuses}, podStatusOptions...), "状态").Changed() {
				a.status = ""
				if sel != allStatuses {
					a.status = sel
				}
			}
		})
		a.podState.Key = func(i int) any { return pods[i].Name }
		a.podState.Sort = &a.podSort
		table(c, p, &a.podState, podCols, len(pods), func(i int) { a.podRow(c, p, pods[i]) }, "没有符合条件的 Pod")
	})
}

// podRow 是 Pod 表的一行：点开是这个 Pod 的详情。
func (a *app) podRow(c *ui.Context, p *pal, pod corev1.Pod) {
	row := tableRow(c, p).Label(pod.Name + " " + pod.Namespace)
	if row.Clicked() {
		a.router.Push("/pod/" + pod.Name)
	}
	ready, total := podReadyCount(pod)
	restarts := podRestarts(pod)
	readyCol := p.signal
	switch {
	case ready == total:
		readyCol = p.ink2
	case ready > 0:
		readyCol = p.warn
	}
	if pod.Status.Phase == corev1.PodSucceeded {
		readyCol = p.mute // 跑完的 Job：0/1 是正常收尾，不按异常标红
	}
	restartCol := p.ink2
	switch {
	case restarts >= 5:
		restartCol = p.signal
	case restarts > 0:
		restartCol = p.warn
	}
	row.Children(func() {
		colCell(ui.Row(c).Justify(ui.Center), podCols, 0).Children(func() { dot(c, podStatusColor(p, pod)) })
		colCell(clip(ui.Text(c, pod.Name).FontSize(12).FontWeight(600).TextColor(p.ink)).Tooltip(pod.Name), podCols, 1)
		colCell(clip(ui.Text(c, pod.Namespace).FontSize(11.5).TextColor(p.mute)), podCols, 2)
		colCell(clip(ui.Text(c, pod.Spec.NodeName).FontSize(11.5).FontFeatures("tnum").TextColor(p.mute)), podCols, 3)
		colCell(clip(ui.Text(c, podStatusText(pod)).FontSize(11.5).TextColor(p.ink2)), podCols, 4)
		num(c, podCols, 5, fmt.Sprintf("%d/%d", ready, total), readyCol)
		num(c, podCols, 6, fmt.Sprint(restarts), restartCol)
		num(c, podCols, 7, humanAge(pod.CreationTimestamp.Time), p.mute)
	})
}

// ============ 节点列表页 ============

var nodeCols = []column{
	{w: 12},
	{title: "名称", grow: 1.5, min: 140},
	{title: "角色", w: 130},
	{title: "版本", w: 90},
	{title: "IP", w: 100},
	{title: "Pod", w: 48, end: true},
	{title: "可分配", w: 130, end: true},
}

// nodeMark 是节点的状态点和名字的颜色：没就绪的节点发红，名字淡一点。
func nodeMark(n corev1.Node, p *pal) (state, name ui.Color) {
	if nodeReady(n) {
		return p.good, p.ink
	}
	return p.signal, p.ink2
}

func (a *app) nodeList(c *ui.Context, p *pal) {
	ready := 0
	for _, n := range a.nodes {
		if nodeReady(n) {
			ready++
		}
	}
	podsPerNode := a.podsPerNode()
	a.nodeState.Key = func(i int) any { return a.nodes[i].Name }
	ui.Column(c).Fill().Children(func() {
		pageHead(c, p, "集群", "节点", fmt.Sprintf("%d 个 · %d 个就绪", len(a.nodes), ready), nil)
		table(c, p, &a.nodeState, nodeCols, len(a.nodes), func(i int) {
			n := a.nodes[i]
			state, nameCol := nodeMark(n, p)
			cpu, mem := nodeAllocatable(n)
			rowShell(c, p).Children(func() {
				colCell(ui.Row(c).Justify(ui.Center), nodeCols, 0).Children(func() { dot(c, state) })
				colCell(ui.Row(c).Gap(8).AlignItems(ui.Center), nodeCols, 1).Children(func() {
					ui.Text(c, n.Name).FontSize(12).FontWeight(600).TextColor(nameCol).SingleLine()
					if !nodeReady(n) {
						tag(c, p, "NotReady", p.signal)
					}
				})
				colCell(clip(ui.Text(c, orDash(nodeRoles(n))).FontSize(11.5).TextColor(p.mute)), nodeCols, 2)
				colCell(ui.Text(c, orDash(n.Status.NodeInfo.KubeletVersion)).FontSize(11.5).FontFeatures("tnum").TextColor(p.ink2).NoWrap(), nodeCols, 3)
				colCell(ui.Text(c, orDash(nodeIP(n))).FontSize(11.5).FontFeatures("tnum").TextColor(p.ink2).NoWrap(), nodeCols, 4)
				num(c, nodeCols, 5, fmt.Sprint(podsPerNode[n.Name]), p.ink2)
				num(c, nodeCols, 6, cpu+" 核 · "+mem, p.ink2)
			})
		}, "暂无节点")
	})
}

// orDash 空字符串显示为破折号。
func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

// ============ 命名空间页 ============

var nsCols = []column{
	{title: "名称", grow: 1, min: 150},
	{title: "状态", w: 110},
	{title: "Pod", w: 56, end: true},
	{title: "创建", w: 76, end: true},
	{w: 90},
}

func (a *app) namespaceList(c *ui.Context, p *pal) {
	podsPerNS := a.podsPerNamespace()
	a.nsState.Key = func(i int) any { return a.namespaces[i].Name }
	ui.Column(c).Fill().Children(func() {
		pageHead(c, p, "集群", "命名空间", fmt.Sprintf("%d 个", len(a.namespaces)), nil)
		table(c, p, &a.nsState, nsCols, len(a.namespaces), func(i int) {
			ns := a.namespaces[i]
			phase, col := string(ns.Status.Phase), p.good
			if phase == "Terminating" {
				col = p.warn
			} else if phase != "Active" {
				phase, col = "未知", p.mute
			}
			rowShell(c, p).Children(func() {
				colCell(ui.Text(c, ns.Name).FontSize(12).FontWeight(600).TextColor(p.ink).SingleLine(), nsCols, 0)
				colCell(ui.Row(c), nsCols, 1).Children(func() { tag(c, p, phase, col) })
				num(c, nsCols, 2, fmt.Sprint(podsPerNS[ns.Name]), p.ink2)
				num(c, nsCols, 3, humanAge(ns.CreationTimestamp.Time), p.mute)
				colCell(ui.Row(c).Justify(ui.End), nsCols, 4).Children(func() {
					if btn(c, p, "查看 Pod").Clicked() {
						a.namespace = ns.Name
						a.router.Push("/pods")
					}
				})
			})
		}, "暂无命名空间")
	})
}

// ============ Pod 详情页 ============

func (a *app) podDetail(c *ui.Context, p *pal, r *ui.Route) {
	name := r.Param("name")
	var pod *corev1.Pod
	for i := range a.pods {
		if a.pods[i].Name == name {
			pod = &a.pods[i]
			break
		}
	}
	ui.Column(c).Fill().Children(func() {
		if pod == nil {
			ui.Text(c, "未找到 Pod："+name).FontSize(17).FontWeight(700).TextColor(p.ink2).Padding(40, 26)
			return
		}
		// 头：kicker、名字、状态标签；最右是收起按钮。
		ui.Row(c).Gap(14).Padding(14, 26, 12, 26).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Gap(4).Grow(1).MinWidth(0).Children(func() {
				kicker(c, p, "Pod · "+pod.Namespace)
				ui.Row(c).Gap(10).AlignItems(ui.Baseline).Children(func() {
					ui.Text(c, pod.Name).FontSize(22).FontWeight(700).TextColor(p.ink).SingleLine().Shrink(1).Tooltip(pod.Name)
					tag(c, p, podStatusText(*pod), podStatusColor(p, *pod))
				})
			})
			if iconBtn(c, p, "收起", func(col ui.Color) { ui.Text(c, "×").FontSize(18).TextColor(col) }).Tooltip("收起 · Esc").Clicked() {
				a.router.Back()
			}
		})

		// 关键信息按排查优先级分模块：概况→容器→状况→归属→调度。
		// 模块多，这一段自己滚动，下面的日志/事件面板保持可用。
		infoH := a.infoH
		if infoH <= 0 {
			infoH = infoMaxH
		}
		ui.Scroll(c).MaxHeight(infoH).BorderWidth(0, 0, 1, 0).BorderColor(p.hair).Children(func() {
			podFacts(c, p, pod)
			containers(c, p, *pod)
			podConditions(c, p, pod)
			podOwnership(c, p, pod)
			podScheduling(c, p, pod)
		})
		a.infoGrip(c, p, &infoH)
		a.detailTabs(c, p)
		switch a.detailTab {
		case 1:
			a.yamlPanel(c, p, pod.Namespace, pod.Name)
		case 2:
			a.podEventsPanel(c, p, pod.Namespace, pod.Name)
		default:
			a.logPanel(c, p, pod.Namespace, pod.Name)
		}
	})
}

// 信息区高度夹在 [infoMinH, infoMaxH]；默认取上限，即日志区默认最小。
const (
	infoMinH = 120
	infoMaxH = 640
)

// infoGrip 是信息区和日志区之间的分割条：按住上下拖，调整上面信息区的高度上限。
// 松手前的每一帧 Dragged 报告本帧位移，累进 h 再写回 a.infoH。
func (a *app) infoGrip(c *ui.Context, p *pal, h *float32) {
	// 把手常显（mute 色），悬停/拖动时加深；10pt 全宽都是热区，中间短横只是视觉锚点。
	grip := ui.Box(c).FillWidth().Height(10).Cursor(ui.CursorResizeNS).
		Justify(ui.Center).AlignItems(ui.Center).Label("分割条").Tooltip("上下拖动调整信息区高度")
	col := p.mute
	if grip.Hovered() || grip.Dragging() {
		col = p.ink2
	}
	grip.Children(func() { ui.Box(c).Width(48).Height(4).Radius(2).Background(col) })
	if _, dy, ok := grip.Dragged(); ok {
		*h += dy
		if *h < infoMinH {
			*h = infoMinH
		}
		if *h > infoMaxH {
			*h = infoMaxH
		}
		a.infoH = *h
	}
}

// section 是详情页的一个模块：左边固定宽的模块名，右边内容；模块之间发丝线分隔。
func section(c *ui.Context, p *pal, title string, body func()) {
	ui.Row(c).Gap(18).Padding(12, 26).BorderWidth(0, 0, 1, 0).BorderColor(p.hair2).AlignItems(ui.Start).Children(func() {
		ui.Text(c, title).FontSize(18).FontWeight(700).TextColor(p.ink).Width(150).Shrink(0)
		ui.Column(c).Grow(1).MinWidth(0).Children(body)
	})
}

// subhead 是模块内的小节标题（「Init 容器」「标签」这种）。
func subhead(c *ui.Context, p *pal, s string) {
	ui.Text(c, s).FontSize(11).TextColor(p.mute).Padding(6, 0, 2, 0)
}

// podFacts 是概况：第一眼要看的运行事实，分两行键值。
func podFacts(c *ui.Context, p *pal, pod *corev1.Pod) {
	ready, total := podReadyCount(*pod)
	started := ""
	if !pod.Status.StartTime.IsZero() {
		started = humanAge(pod.Status.StartTime.Time)
	}
	// 就绪用彩色：全绿、缺角橙；跑完的 Job 灰——正常收尾不算异常。
	readyCol := p.good
	if ready < total {
		readyCol = p.warn
	}
	if pod.Status.Phase == corev1.PodSucceeded {
		readyCol = p.mute
	}
	section(c, p, "概况", func() {
		ui.Column(c).Gap(12).Children(func() {
			ui.Row(c).Gap(28).Children(func() {
				fact(c, p, "节点", pod.Spec.NodeName, p.ink)
				fact(c, p, "就绪", fmt.Sprintf("%d/%d", ready, total), readyCol)
				fact(c, p, "重启次数", fmt.Sprint(podRestarts(*pod)), p.ink)
				fact(c, p, "创建时间", humanAge(pod.CreationTimestamp.Time), p.ink)
			})
			ui.Row(c).Gap(28).Children(func() {
				fact(c, p, "Pod IP", pod.Status.PodIP, p.ink)
				fact(c, p, "主机 IP", pod.Status.HostIP, p.ink)
				fact(c, p, "服务质量", string(pod.Status.QOSClass), p.ink)
				fact(c, p, "启动时间", started, p.ink)
			})
		})
	})
}

// fact 是「上面一行小字标签、下面一个值」；值太长就省略，悬停看全文。
func fact(c *ui.Context, p *pal, k, v string, col ui.Color) ui.Element {
	if v == "" {
		v = "—"
	}
	return ui.Column(c).Gap(3).MinWidth(0).Children(func() {
		ui.Text(c, k).FontSize(11).TextColor(p.mute)
		ui.Text(c, v).FontSize(12.5).FontWeight(500).FontFeatures("tnum").TextColor(col).MaxLines(1).Ellipsis("…").Tooltip(v)
	})
}

// containers 列出容器：init 容器在前（若有），每个容器带端口和资源占用。
func containers(c *ui.Context, p *pal, pod corev1.Pod) {
	if len(pod.Status.ContainerStatuses)+len(pod.Status.InitContainerStatuses) == 0 {
		return
	}
	section(c, p, "容器", func() {
		if len(pod.Status.InitContainerStatuses) > 0 {
			subhead(c, p, "Init 容器")
			for _, cs := range pod.Status.InitContainerStatuses {
				containerRow(c, p, pod, cs)
			}
		}
		if len(pod.Status.InitContainerStatuses) > 0 && len(pod.Status.ContainerStatuses) > 0 {
			subhead(c, p, "容器")
		}
		for _, cs := range pod.Status.ContainerStatuses {
			containerRow(c, p, pod, cs)
		}
	})
}

func containerRow(c *ui.Context, p *pal, pod corev1.Pod, cs corev1.ContainerStatus) {
	st := containerStateText(cs)
	col := p.good
	if st != "Running" {
		col = p.signal
	} else if !cs.Ready {
		col = p.warn
	}
	image := cs.Image
	if image == "" {
		if ct := specContainerOf(pod, cs.Name); ct != nil {
			image = ct.Image
		}
	}
	ready, readyCol := "未就绪", p.warn
	if cs.Ready {
		ready, readyCol = "就绪", p.good
	}
	if pod.Status.Phase == corev1.PodSucceeded {
		// 跑完的 Job：容器终止是正常收尾，标签和就绪都不按异常着色。
		col, readyCol = p.mute, p.mute
	}
	ui.Row(c).Gap(16).AlignItems(ui.Center).Padding(8, 0).Children(func() {
		ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
			ui.Text(c, cs.Name).FontSize(12.5).FontWeight(600).TextColor(p.ink).SingleLine()
			ui.Text(c, image).FontSize(11.5).TextColor(p.mute).MaxLines(1).Ellipsis("…").Tooltip(image)
			if note := containerNote(cs); note != "" {
				ui.Text(c, note).FontSize(11.5).TextColor(p.mute).MaxLines(1).Ellipsis("…").Tooltip(note)
			}
			if res := containerResLine(pod, cs); res != "" {
				ui.Text(c, res).FontSize(11.5).TextColor(p.mute).MaxLines(1).Ellipsis("…").Tooltip(res)
			}
		})
		// 状态标签占固定的宽度，几个容器的重启和就绪才对得齐。
		ui.Column(c).Width(170).Shrink(0).Clip().Children(func() { tag(c, p, st, col) })
		ui.Text(c, "重启 "+strconv.Itoa(int(cs.RestartCount))).FontSize(12).FontFeatures("tnum").TextColor(p.ink2).Width(64).NoWrap().TextAlign(ui.End)
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			dot(c, readyCol)
			ui.Text(c, ready).FontSize(12).TextColor(p.ink2).NoWrap()
		})
	})
}

// containerNote 是容器状态自带的说明：等待原因的 message、终止退出码。
func containerNote(cs corev1.ContainerStatus) string {
	switch {
	case cs.State.Waiting != nil && cs.State.Waiting.Message != "":
		return cs.State.Waiting.Message
	case cs.State.Terminated != nil:
		note := fmt.Sprintf("退出码 %d", cs.State.Terminated.ExitCode)
		if cs.State.Terminated.Message != "" {
			note += " · " + cs.State.Terminated.Message
		}
		return note
	default:
		return ""
	}
}

// containerResLine 拼出容器的端口和资源，比如
// 「端口 8080/TCP · CPU 请求 100m / 上限 500m · 内存 请求 128Mi / 上限 512Mi」。
func containerResLine(pod corev1.Pod, cs corev1.ContainerStatus) string {
	ct := specContainerOf(pod, cs.Name)
	if ct == nil {
		return ""
	}
	var parts []string
	ports := make([]string, 0, len(ct.Ports))
	for _, pt := range ct.Ports {
		ports = append(ports, fmt.Sprintf("%d/%s", pt.ContainerPort, pt.Protocol))
	}
	if len(ports) > 0 {
		parts = append(parts, "端口 "+strings.Join(ports, " "))
	}
	if s := resLine(ct.Resources, corev1.ResourceCPU); s != "" {
		parts = append(parts, "CPU "+s)
	}
	if s := resLine(ct.Resources, corev1.ResourceMemory); s != "" {
		parts = append(parts, "内存 "+s)
	}
	return strings.Join(parts, " · ")
}

// resLine 返回某资源的「请求 x / 上限 y」，缺哪个就只显示哪个。
func resLine(rr corev1.ResourceRequirements, name corev1.ResourceName) string {
	q, hasQ := rr.Requests[name]
	l, hasL := rr.Limits[name]
	switch {
	case hasQ && hasL:
		return "请求 " + q.String() + " / 上限 " + l.String()
	case hasQ:
		return "请求 " + q.String()
	case hasL:
		return "上限 " + l.String()
	default:
		return ""
	}
}

// specContainerOf 找到容器名对应的 spec（业务容器和 init 容器都在内）。
func specContainerOf(pod corev1.Pod, name string) *corev1.Container {
	for i := range pod.Spec.Containers {
		if pod.Spec.Containers[i].Name == name {
			return &pod.Spec.Containers[i]
		}
	}
	for i := range pod.Spec.InitContainers {
		if pod.Spec.InitContainers[i].Name == name {
			return &pod.Spec.InitContainers[i]
		}
	}
	return nil
}

// condRank 让状况按排查价值排：Ready 最重要。
var condRank = map[corev1.PodConditionType]int{
	corev1.PodReady: 0, corev1.ContainersReady: 1, corev1.PodInitialized: 2, corev1.PodScheduled: 3,
}

// podConditions 是状况列表：True/False 比阶段更能说明卡在哪一步。
func podConditions(c *ui.Context, p *pal, pod *corev1.Pod) {
	if len(pod.Status.Conditions) == 0 {
		return
	}
	conds := append([]corev1.PodCondition(nil), pod.Status.Conditions...)
	sort.SliceStable(conds, func(i, j int) bool { return condRank[conds[i].Type] < condRank[conds[j].Type] })
	section(c, p, "状况", func() {
		for _, cond := range conds {
			condRow(c, p, *pod, cond)
		}
	})
}

func condRow(c *ui.Context, p *pal, pod corev1.Pod, cond corev1.PodCondition) {
	var col ui.Color
	switch cond.Status {
	case corev1.ConditionTrue:
		col = p.good
	case corev1.ConditionUnknown:
		col = p.warn
	default: // False
		col = p.signal
		if pod.Status.Phase == corev1.PodSucceeded {
			col = p.mute // 跑完的 Job：Ready=False 是正常收尾，不算异常。
		}
	}
	age := ""
	if !cond.LastTransitionTime.IsZero() {
		age = humanAge(cond.LastTransitionTime.Time)
	}
	ui.Column(c).Gap(2).Padding(3, 0).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			dot(c, col)
			ui.Text(c, string(cond.Type)).FontSize(12.5).FontWeight(600).TextColor(p.ink).Width(150).Shrink(0)
			ui.Text(c, string(cond.Status)).FontSize(12).FontFeatures("tnum").TextColor(p.mute).Width(70).Shrink(0)
			ui.Text(c, age).FontSize(12).FontFeatures("tnum").TextColor(p.ink2).Width(90).Shrink(0)
			if cond.Reason != "" {
				tag(c, p, cond.Reason, col)
			}
		})
		if cond.Message != "" {
			ui.Text(c, cond.Message).FontSize(11.5).TextColor(p.mute).MaxLines(1).Ellipsis("…").Tooltip(cond.Message).Padding(0, 0, 0, 20)
		}
	})
}

// podOwnership 是归属：谁创建的它（控制器）、标签和注解。
func podOwnership(c *ui.Context, p *pal, pod *corev1.Pod) {
	if len(pod.OwnerReferences) == 0 && len(pod.Labels) == 0 && len(pod.Annotations) == 0 {
		return
	}
	section(c, p, "归属", func() {
		if len(pod.OwnerReferences) > 0 {
			ref := pod.OwnerReferences[0]
			kvLine(c, p, "控制器", ref.Kind+" / "+ref.Name)
		}
		if len(pod.Labels) > 0 {
			subhead(c, p, "标签")
			for _, k := range sortedKeys(pod.Labels) {
				kvLine(c, p, k, pod.Labels[k])
			}
		}
		if len(pod.Annotations) > 0 {
			subhead(c, p, "注解")
			for _, k := range sortedKeys(pod.Annotations) {
				kvLine(c, p, k, pod.Annotations[k])
			}
		}
	})
}

// sortedKeys 让 map 的展示顺序稳定：界面每帧重建，乱序会闪。
func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// kvLine 是一行「键：值」，值太长省略、悬停看全文。
func kvLine(c *ui.Context, p *pal, k, v string) {
	ui.Row(c).Gap(12).Padding(2, 0).AlignItems(ui.Baseline).Children(func() {
		ui.Text(c, k).FontSize(12).TextColor(p.mute).Width(230).Shrink(0).MaxLines(1).Ellipsis("…").Tooltip(k)
		ui.Text(c, orDash(v)).FontSize(12).FontFeatures("tnum").TextColor(p.ink).Grow(1).MinWidth(0).MaxLines(1).Ellipsis("…").Tooltip(v)
	})
}

// podScheduling 是调度与运行时参数：平时不看，排查调度问题才需要。
func podScheduling(c *ui.Context, p *pal, pod *corev1.Pod) {
	s := pod.Spec
	prio := ""
	if s.PriorityClassName != "" {
		prio = s.PriorityClassName
	} else if s.Priority != nil {
		prio = strconv.Itoa(int(*s.Priority))
	}
	grace := ""
	if s.TerminationGracePeriodSeconds != nil {
		grace = strconv.FormatInt(*s.TerminationGracePeriodSeconds, 10) + " 秒"
	}
	section(c, p, "调度", func() {
		ui.Column(c).Gap(12).Children(func() {
			ui.Row(c).Gap(28).Children(func() {
				fact(c, p, "服务账号", s.ServiceAccountName, p.ink)
				fact(c, p, "重启策略", string(s.RestartPolicy), p.ink)
				fact(c, p, "调度器", s.SchedulerName, p.ink)
				fact(c, p, "优先级", prio, p.ink)
				fact(c, p, "DNS 策略", string(s.DNSPolicy), p.ink)
				fact(c, p, "终止宽限期", grace, p.ink)
			})
			if s.HostNetwork {
				kvLine(c, p, "主机网络", "true")
			}
			for _, k := range sortedKeys(s.NodeSelector) {
				kvLine(c, p, "节点选择器 "+k, s.NodeSelector[k])
			}
			for _, t := range s.Tolerations {
				kvLine(c, p, "容忍", tolerationText(t))
			}
		})
	})
}

// tolerationText 把容忍规则拼成一行，比如 node.kubernetes.io/not-ready=*:NoExecute（持续 300 秒）。
func tolerationText(t corev1.Toleration) string {
	s := t.Key
	if t.Operator == corev1.TolerationOpExists {
		s += "=*"
	} else if t.Value != "" {
		s += "=" + t.Value
	}
	if t.Effect != "" {
		s += ":" + string(t.Effect)
	}
	if t.TolerationSeconds != nil {
		s += fmt.Sprintf("（持续 %d 秒）", *t.TolerationSeconds)
	}
	return s
}

// containerStateText 返回容器的状态文本（含等待/终止原因，如 CrashLoopBackOff）。
func containerStateText(cs corev1.ContainerStatus) string {
	switch {
	case cs.State.Running != nil:
		return "Running"
	case cs.State.Waiting != nil && cs.State.Waiting.Reason != "":
		return cs.State.Waiting.Reason
	case cs.State.Waiting != nil:
		return "Waiting"
	case cs.State.Terminated != nil && cs.State.Terminated.Reason != "":
		return "Terminated · " + cs.State.Terminated.Reason
	case cs.State.Terminated != nil:
		return "Terminated"
	default:
		return "—"
	}
}

// detailTabs 是详情页的文字页签：选中的那一条下面一根线。看日志时，右边是它的筛选。
func (a *app) detailTabs(c *ui.Context, p *pal) {
	ui.Row(c).Gap(18).Padding(0, 26).AlignItems(ui.End).BorderWidth(0, 0, 1, 0).BorderColor(p.hair).Children(func() {
		for i, l := range []string{"日志", "YAML", "事件"} {
			on := a.detailTab == i
			b := ui.ButtonBase(c).Padding(7, 0, 3, 0).Margin(-7, 0, 0, 0).BorderWidth(0, 0, 1.5, 0).BorderColor(ui.Color{})
			col, w := p.mute, 500
			switch {
			case on:
				b.BorderColor(p.ink)
				col, w = p.ink, 600
			case b.Hovered():
				col = p.ink2
			}
			if b.Clicked() {
				a.detailTab = i
			}
			b.Children(func() { ui.Text(c, l).FontSize(13).FontWeight(w).TextColor(col) })
		}
		ui.Box(c).Grow(1)
		// 日志页签的筛选：别的页签上它们不可见但保留位置——页签行高度不变，
		// 切页签时下面的内容不上下跳。
		search := ui.SearchField(c, &a.logSearch).Placeholder("搜索日志").Label("搜索日志").Width(220).Margin(8, 0, 5, 0)
		levels := seg(c, p, &a.logLevel, "全部", "仅警告/错误").Margin(8, 0, 5, 0)
		if a.detailTab != 0 {
			search.Invisible()
			levels.Invisible()
		}
	})
}

// panelNote 是面板里只有一句话可说的时候：居中的一行字。
// Grow(1) 而不是 Fill()：Fill 的基准高度是整个父容器，会把上面的滚动区压扁，
// 切页签时整页上跳；Grow 按内容算，多余的空白照吃。
func panelNote(c *ui.Context, p *pal, s string, col ui.Color) {
	ui.Column(c).FillWidth().Grow(1).Children(func() {
		ui.Text(c, s).FontSize(12.5).TextColor(col).Padding(40, 0).TextAlign(ui.Center).FillWidth()
	})
}

// filteredLogs 是要显示的日志行，最新的在前。
func (a *app) filteredLogs(text string) []string {
	q := strings.ToLower(a.logSearch)
	var out []string
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		ln := lines[i]
		if a.logLevel == 1 && !isWarnLine(ln) {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(ln), q) {
			continue
		}
		out = append(out, ln)
	}
	return out
}

func (a *app) logPanel(c *ui.Context, p *pal, ns, podName string) {
	logText, logErr := a.podLogs(ns, podName)
	switch {
	case logErr != nil:
		panelNote(c, p, "读取日志失败："+logErr.Error(), p.signal)
		return
	case logText == "":
		panelNote(c, p, "（无日志输出）", p.mute)
		return
	}
	lines := a.filteredLogs(logText)
	ui.List(c, &a.logState, len(lines), func(i int) { logLine(c, p, lines[i]) }).
		Grow(1).MinHeight(0).Padding(0, 26, 16, 26).Selectable().Children(func() {
		if len(lines) == 0 {
			ui.Text(c, "没有符合条件的日志").FontSize(12.5).TextColor(p.mute).Padding(40, 0).TextAlign(ui.Center).FillWidth()
		}
	})
}

// isWarnLine 判断一行日志是否为 WARN/ERROR/FATAL 级别。
func isWarnLine(ln string) bool {
	_, level, _ := parseLogLine(ln)
	switch level {
	case "WARN", "WARNING", "ERROR", "FATAL":
		return true
	}
	return false
}

// logLine 是一行日志：时间淡掉，级别着色，正文可以选中复制。
func logLine(c *ui.Context, p *pal, ln string) {
	ts, level, msg := parseLogLine(ln)
	tagCol := p.mute
	textCol := p.ink2
	switch strings.ToUpper(level) {
	case "ERROR", "FATAL":
		tagCol, textCol = p.signal, p.signal
	case "WARN", "WARNING":
		tagCol, textCol = p.warn, p.warn
	}
	ui.Row(c).Gap(12).Padding(5, 4).BorderWidth(0, 0, 1, 0).BorderColor(p.hair2).Children(func() {
		ui.Text(c, ts).Font("monospace").FontSize(11.5).FontFeatures("tnum").TextColor(p.mute).Width(112).Shrink(0)
		if level != "" {
			ui.Text(c, level).Font("monospace").FontSize(11.5).FontWeight(700).TextColor(tagCol).Width(52).Shrink(0)
		}
		ui.Text(c, msg).Font("monospace").FontSize(11.5).LineHeight(1.5).TextColor(textCol).Grow(1).Shrink(1).MinWidth(0)
	})
}

// parseLogLine 拆分一条日志为时间戳、级别与正文。
func parseLogLine(ln string) (ts, level, msg string) {
	s := strings.TrimLeft(ln, " ")
	if !strings.HasPrefix(s, "[") {
		return "", "", ln
	}
	end := strings.IndexByte(s, ']')
	if end < 0 {
		return "", "", ln
	}
	ts = s[:end+1]
	rest := strings.TrimSpace(s[end+1:])
	if sp := strings.IndexByte(rest, ' '); sp > 0 {
		level = rest[:sp]
		msg = strings.TrimSpace(rest[sp:])
	} else {
		msg = rest
	}
	return ts, level, msg
}

// podDetailCache 缓存详情页某类内容（日志/YAML），key 为 ns/name。
type podDetailCache struct {
	key  string
	text string
	err  error
}

// cachedDetail 按 key 缓存拉取结果：命中直接返回，未命中调用 fetch 并缓存。
func (a *app) cachedDetail(cache *podDetailCache, ns, name string, fetch func() (string, error)) (string, error) {
	key := ns + "/" + name
	if cache.key != key {
		cache.text, cache.err = fetch()
		cache.key = key
	}
	return cache.text, cache.err
}

// podLogs 拉取并缓存 Pod 日志文本（最近 500 行）。
func (a *app) podLogs(ns, name string) (string, error) {
	return a.cachedDetail(&a.logCache, ns, name, func() (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		// 只取最近 500 行，避免真实集群海量日志一次性读爆内存。
		tail := int64(500)
		rc, err := a.client.PodLogs(ctx, ns, name, k8s.PodLogsOptions{TailLines: &tail})
		if err != nil {
			return "", err
		}
		defer rc.Close()
		buf := new(strings.Builder)
		b := make([]byte, 4096)
		for {
			n, e := rc.Read(b)
			buf.Write(b[:n])
			if e != nil {
				break
			}
		}
		return buf.String(), nil
	})
}

// podYAMLText 拉取并缓存 Pod 的 YAML 清单。
func (a *app) podYAMLText(ns, name string) (string, error) {
	return a.cachedDetail(&a.yamlCache, ns, name, func() (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return a.client.PodYAML(ctx, ns, name)
	})
}

// yamlSpans 把一行 YAML 拆成带颜色的 span：键名着墨并加粗，字符串、数字、布尔
// 各用一个状态色，注释淡掉；其余是正文的颜色。
func yamlSpans(line string, p *pal) []ui.Span {
	key := ui.Span{Color: p.ink, Weight: 600}
	spans := make([]ui.Span, 0, 4)
	start := 0
	for start < len(line) && (line[start] == ' ' || line[start] == '\t') {
		start++
	}
	if start > 0 {
		spans = append(spans, ui.Span{Text: line[:start]})
	}
	code := line[start:]

	ci := yamlCommentAt(code)
	body := code
	if ci >= 0 {
		body = code[:ci]
	}

	// 列表项 `- `：空格跟着横线走，不染色。
	if strings.HasPrefix(body, "-") && (len(body) == 1 || body[1] == ' ') {
		dash := "-"
		if len(body) > 1 {
			dash = "- "
		}
		spans = append(spans, ui.Span{Text: dash, Color: key.Color, Weight: key.Weight})
		body = body[len(dash):]
	}

	// 键值：第一个引号外的冒号之前为键；冒号和它后面的空格留着，不染色。
	if colon := yamlColon(body); colon >= 0 {
		if k := body[:colon]; k != "" {
			spans = append(spans, ui.Span{Text: k, Color: key.Color, Weight: key.Weight})
		}
		rest := body[colon+1:]
		lead := rest[:len(rest)-len(strings.TrimLeft(rest, " "))]
		spans = append(spans, ui.Span{Text: ":" + lead})
		if val := rest[len(lead):]; val != "" {
			spans = append(spans, yamlValueSpan(val, p))
		}
	} else if strings.TrimSpace(body) != "" {
		spans = append(spans, yamlValueSpan(body, p))
	}

	if ci >= 0 {
		spans = append(spans, ui.Span{Text: code[ci:], Color: p.mute})
	}
	return spans
}

// yamlCommentAt 返回引号外 # 的位置（注释起点），没有返回 -1。
func yamlCommentAt(s string) int {
	var inSingle, inDouble bool
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\'':
			if !inDouble {
				inSingle = !inSingle
			}
		case '"':
			if !inSingle {
				inDouble = !inDouble
			}
		case '#':
			if !inSingle && !inDouble {
				return i
			}
		}
	}
	return -1
}

// yamlColon 返回引号外第一个冒号的位置，没有返回 -1。
func yamlColon(s string) int {
	var inSingle, inDouble bool
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\'':
			if !inDouble {
				inSingle = !inSingle
			}
		case '"':
			if !inSingle {
				inDouble = !inDouble
			}
		case ':':
			if !inSingle && !inDouble {
				return i
			}
		}
	}
	return -1
}

// yamlValueSpan 给一个标量值着色：引号里的和裸的字符串是绿的，数字橙、布尔红，其余不着。
func yamlValueSpan(v string, p *pal) ui.Span {
	switch {
	case (strings.HasPrefix(v, `"`) && strings.HasSuffix(v, `"`)) ||
		(strings.HasPrefix(v, "'") && strings.HasSuffix(v, "'")):
		return ui.Span{Text: v, Color: p.good}
	case v == "true" || v == "false" || v == "null" || v == "~":
		return ui.Span{Text: v, Color: p.signal}
	case isYAMLNumber(v):
		return ui.Span{Text: v, Color: p.warn}
	default:
		return ui.Span{Text: v}
	}
}

// isYAMLNumber 判断字符串是否为十进制数字（整数或浮点）。
func isYAMLNumber(s string) bool {
	_, err := strconv.ParseFloat(s, 64)
	return err == nil
}

// yamlPanel 是 Pod 的 YAML：等宽字体，可以选中复制。
func (a *app) yamlPanel(c *ui.Context, p *pal, ns, podName string) {
	y, yErr := a.podYAMLText(ns, podName)
	if yErr != nil {
		panelNote(c, p, "读取 YAML 失败："+yErr.Error(), p.signal)
		return
	}
	ui.ScrollBoth(c).Grow(1).MinHeight(0).MinWidth(0).Padding(5, 26, 16, 26).Selectable().Children(func() {
		for _, ln := range strings.Split(strings.TrimRight(y, "\n"), "\n") {
			ui.RichText(c, yamlSpans(ln, p)...).Font("monospace").FontSize(11.5).LineHeight(1.5).TextColor(p.ink2).SingleLine()
		}
	})
}

// podEventsPanel 是这个 Pod 的事件：类型是小标签，正文可以换行读完整。
func (a *app) podEventsPanel(c *ui.Context, p *pal, ns, podName string) {
	var evs []corev1.Event
	for _, ev := range a.events {
		if ev.InvolvedObject.Namespace == ns && ev.InvolvedObject.Name == podName {
			evs = append(evs, ev)
		}
	}
	if len(evs) == 0 {
		panelNote(c, p, "该 Pod 暂无事件", p.mute)
		return
	}
	ui.List(c, &a.eventState, len(evs), func(i int) { eventLine(c, p, evs[i]) }).
		Grow(1).MinHeight(0).Padding(0, 26, 16, 26)
}

// eventLine 是一行事件：多久以前、什么类型、说了什么。
func eventLine(c *ui.Context, p *pal, ev corev1.Event) {
	col := p.mute
	switch ev.Type {
	case "Warning":
		col = p.warn
	case "Error":
		col = p.signal
	}
	ui.Row(c).Gap(10).Padding(5, 4).BorderWidth(0, 0, 1, 0).BorderColor(p.hair2).AlignItems(ui.Baseline).Children(func() {
		ui.Text(c, humanAge(ev.LastTimestamp.Time)).FontSize(11.5).FontFeatures("tnum").TextColor(p.mute).Width(52).Shrink(0)
		colCell(tag(c, p, ev.Type, col), []column{{w: 64}}, 0)
		ui.Text(c, ev.Message).FontSize(12).TextColor(p.ink2).Grow(1).Shrink(1).MinWidth(0)
	})
}

// Run 启动 KubeDeck：主窗口就绪后创建窗口，进入事件循环。
func Run() {
	a := newApp()
	mygo.App.WhenReady(func() {
		a.win = mygo.NewWindow(mygo.WindowOptions{
			Title:     "KubeDeck",
			Width:     1180,
			Height:    760,
			MinWidth:  900,
			MinHeight: 600,
			StateKey:  "main",
			// 标题栏里放页签：红绿灯缩到左上角，给 50 的高度。
			TitleBarStyle:        mygo.TitleBarHidden,
			TrafficLightPosition: &mygo.Point{X: 18, Y: 18},
			TitleBarHeight:       50,
			BackgroundColor:      "light-dark(#f6f4ef, #171615)",
			Content:              ui.View(a.view),
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
