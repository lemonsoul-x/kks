package deck

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	myterminal "github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	"kks/internal/i18n"
	"kks/internal/k8s"
)

type pal struct {
	dark                       bool
	paper, paper2, card, sheet style.Color
	ink, ink2, mute            style.Color
	hair, hair2, hover         style.Color
	signal, good, warn         style.Color
	accent, onAccent           style.Color
	green, blue, track, active style.Color
	key                        style.Color // YAML 键名
	// selected 是表格行的选中底色：比侧边栏 active 更重一点，
	// 否则浅色下和纸面几乎分不出来，选中像没选上。
	selected                                   style.Color
	healthRunning, healthPending, healthFailed style.Color
	kpi                                        [4]style.Color
}

const (
	lightPaper       = "#f0f6f8"
	darkPaper        = "#121212"
	windowBackground = "light-dark(" + lightPaper + ", " + darkPaper + ")"
)

func windowBackgroundColor() string {
	return windowBackground
}

var lightPal = pal{
	paper: style.Hex(lightPaper), paper2: style.Hex("#f5f9fa"), card: style.Hex("#ffffff"), sheet: style.Hex("#ffffff"),
	ink: style.Hex("#182b35"), ink2: style.Hex("#344e5b"), mute: style.Hex("#687e8b"),
	hair: style.Hex("#dce7eb"), hair2: style.Hex("#e9f1f3"), hover: style.Hex("#e9f1f3"),
	signal: style.Hex("#d33654"), good: style.Hex("#008e65"), warn: style.Hex("#a96709"),
	accent: style.Hex("#008e65"), onAccent: style.Hex("#ffffff"),
	green: style.Hex("#08b881"), blue: style.Hex("#079fe5"), track: style.Hex("#e9f1f3"), active: style.Hex("#ddf6ec"),
	key:           style.Hex("#0b6fc4"),
	selected:      style.Hex("#d3f2e4"),
	healthRunning: style.Hex("#06b881"), healthPending: style.Hex("#eda43d"), healthFailed: style.Hex("#f05a72"),
	kpi: [4]style.Color{style.Hex("#dff9ef"), style.Hex("#e1f5fe"), style.Hex("#f0e9ff"), style.Hex("#ffeaee")},
}

// 统一深色配色：纯中性黑灰画布、卡片与描边层次，保留 KKS 原有的青柠主强调色与语义配色。
var darkPal = pal{
	dark:  true,
	paper: style.Hex(darkPaper), paper2: style.Hex("#222222"), card: style.Hex("#1a1a1a"), sheet: style.Hex("#242424"),
	ink: style.Hex("#ededed"), ink2: style.Hex("#b8b8b8"), mute: style.Hex("#8e8e8e"),
	hair: style.Hex("#303030"), hair2: style.RGBA(255, 255, 255, .085), hover: style.Hex("#242424"),
	signal: style.Hex("#ff8397"), good: style.Hex("#46dbaf"), warn: style.Hex("#f3be68"),
	accent: style.Hex("#2ed9a3"), onAccent: style.Hex("#111b23"),
	green: style.Hex("#2ed9a3"), blue: style.Hex("#43bdf7"), track: style.Hex("#2a2a2a"), active: style.Hex("#17332b"),
	key:           style.Hex("#43bdf7"),
	selected:      style.Hex("#193b31"),
	healthRunning: style.Hex("#2ed9a3"), healthPending: style.Hex("#f3be68"), healthFailed: style.Hex("#ff8397"),
	kpi: [4]style.Color{style.Hex("#172e28"), style.Hex("#162b38"), style.Hex("#28233a"), style.Hex("#382129")},
}

// macOS 深色玻璃与 Windows 深色云母统一沿用同一套中性黑灰配色，确保跨平台观感一致。
var darkGlassPal = darkPal

var darkWinPal = darkPal

var interfaceFont string
var codeFont = "monospace"

// applyTheme 把配色和字体写进控件主题，输入框、弹出菜单和提示也会跟随。
func applyTheme(p *pal) { ui.Current().SetTheme(deckTheme(p)) }
func deckTheme(p *pal) *ui.Theme {
	t := *ui.LightTheme()
	if p.dark {
		t = *ui.DarkTheme()
	}
	if interfaceFont != "" {
		t.Font = interfaceFont
	}
	t.Dark = p.dark
	t.Background, t.Text, t.TextMuted, t.Border = p.paper, p.ink, p.mute, p.hair
	t.Surface, t.SurfaceHover, t.SurfacePressed = p.card, p.paper2, p.paper2
	t.Accent, t.AccentText = p.accent, p.onAccent
	t.AccentHover, t.AccentPressed = p.accent.Mix(p.onAccent, .1), p.accent.Mix(p.onAccent, .2)
	t.Focus, t.Selection = p.accent.Alpha(.55), p.accent.Alpha(.25)
	t.Inverse, t.InverseText = p.sheet, p.ink
	t.Success, t.Warning, t.Danger = p.good, p.warn, p.signal
	return &t
}

// pageMotion 用于工作区页面之间的过渡。
var pageMotion = ui.Animation{Duration: 300 * time.Millisecond, Ease: ui.CubicBezier(.4, 0, .2, 1)}

var themeMotion = ui.Animation{Duration: 220 * time.Millisecond, Ease: ui.EaseInOut, NonMotion: true}

// animatedPalette 用同一个进度更新所有主题颜色，切回时从当前颜色继续。
func animatedPalette(dark bool, d *pal) (*pal, float32) {
	progress := windows[ui.Current()].theme.Get()
	if progress <= 0 {
		return &lightPal, 0
	}
	if progress >= 1 {
		return d, 1
	}

	l := &lightPal
	mix := func(from, to style.Color) style.Color { return from.MixOklab(to, progress) }
	p := &pal{
		dark:  dark,
		paper: mix(l.paper, d.paper), paper2: mix(l.paper2, d.paper2), card: mix(l.card, d.card), sheet: mix(l.sheet, d.sheet),
		ink: mix(l.ink, d.ink), ink2: mix(l.ink2, d.ink2), mute: mix(l.mute, d.mute),
		hair: mix(l.hair, d.hair), hair2: mix(l.hair2, d.hair2), hover: mix(l.hover, d.hover),
		signal: mix(l.signal, d.signal), good: mix(l.good, d.good), warn: mix(l.warn, d.warn),
		accent: mix(l.accent, d.accent), onAccent: mix(l.onAccent, d.onAccent),
		green: mix(l.green, d.green), blue: mix(l.blue, d.blue), track: mix(l.track, d.track), active: mix(l.active, d.active),
		key:           mix(l.key, d.key),
		selected:      mix(l.selected, d.selected),
		healthRunning: mix(l.healthRunning, d.healthRunning), healthPending: mix(l.healthPending, d.healthPending), healthFailed: mix(l.healthFailed, d.healthFailed),
	}
	for i := range p.kpi {
		p.kpi[i] = mix(l.kpi[i], d.kpi[i])
	}
	return p, progress
}

// tabHighlight 分开驱动选中进度和主题颜色，让两种过渡可以同时进行。
func tabHighlight(key string, selected bool, p *pal) func() style.Color {
	target := float32(0)
	if selected {
		target = 1
	}
	previous := viewLocal("选中"+key, func() float32 { return target })
	motion := pageMotion
	motion.NonMotion = true
	motion.Delay = 16 * time.Millisecond
	value := ui.NewAnimated(*previous, motion)
	*previous = target
	value.Set(target)
	return func() style.Color { return p.mute.Mix(p.accent, value.Get()) }
}

func slideTab[T comparable](panel ui.Element, selected T) {
	key := fmt.Sprintf("页签偏移%T", selected)
	previous := viewLocal(key, func() T { return selected })
	if *previous == selected {
		return
	}
	*previous = selected
	offset := ui.NewAnimated(12, pageMotion)
	offset.Set(0)
	panel.Style(style.X(offset.Get))
}

// mustIcon 解析内联 SVG，失败则 panic（图标属于程序常量）。
func mustIcon(s string) *ui.SVG {
	return ui.MustParseSVG([]byte(s))
}

// 浅色切换时使用设计稿右上角的月亮，深色切换时显示太阳。
var iconSun = mustIcon(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.93 4.93l1.41 1.41M17.66 17.66l1.41 1.41M2 12h2M20 12h2M4.93 19.07l1.41-1.41M17.66 6.34l1.41-1.41"/></svg>`)

type resources struct {
	// pods 是当前已加载的 Pod 列表（随集群变化同步，切换集群时清空）。
	pods []corev1.Pod
	// podsLoaded 标记是否已加载。
	podsLoaded bool
	podHistory map[types.UID][]string
	observedAt time.Time

	// nodes 缓存节点列表。
	nodes []corev1.Node
	// events 缓存最近事件。
	events []corev1.Event
	// namespaces 是命名空间列表（含状态与元数据）。
	namespaces  []corev1.Namespace
	deployments *appsv1.DeploymentList
}

// app 保存窗口展示的业务数据，窗口线程通过信号通知视图更新。
type app struct {
	watchPods             podIndex
	mainView              *windowView
	panel                 menuPanel
	forwards              forwarding
	browser               *resourceBrowser
	win                   *mygo.Window
	cacheFile             string
	startupError          string
	localConfigs          []localConfig
	detecting, connecting bool
	cancelConnect         context.CancelFunc

	// client 是当前集群的访问抽象：真实 kubeconfig 或 mock。
	client k8s.ClusterClient

	// mgr 管理集群/context 的列举与切换（mock 或真实 kubeconfig）。
	mgr clusterManager

	// router 管理页面历史（概览 / Pod 列表 / Pod 详情）。
	router *ui.Router

	// darkOverride 手动主题覆盖：nil 跟随系统，非 nil 为显式深/浅色。
	darkOverride *bool
	// sidebarCollapsed 为 true 时左侧边栏收起为图标栏（⌘\ 或标题栏按钮切换）。
	sidebarCollapsed bool

	// closeQuits 为 true 时点击窗口关闭按钮直接退出；默认只关闭窗口，应用留在后台（仅 macOS）。
	closeQuits bool
	// quitting 在应用退出流程中置位，避免关闭拦截把 Cmd+Q 也变成最小化。
	quitting bool

	resources
	watchCancel   context.CancelFunc
	versions      resourceVersions
	refreshing    bool
	notice        string
	notifications notificationState

	// namespace 是 Pod 列表的命名空间筛选（空 = 全部），status 是状态筛选（空 = 全部），
	// search 是它的搜索关键词。
	namespace         string
	status            string
	search            string
	resourceSearch    string
	palette           searchPalette
	searchTarget      searchResult
	overviewNamespace string
	metricPeriod      string

	// podState 是 Pod 列表的滚动状态，podSort 是它点的排序列（空 = 最新创建的在前）。
	podState listState
	podSort  ui.SortOrder
	// podSel 是列表里勾选的 Pod（键「命名空间/名称」），右键或点行首复选框选中。
	podSel map[string]struct{}
	// 右键菜单挂着的行在菜单关闭前保持高亮。
	menuPod string
	// 各页持有自己的列表滚动状态。
	nodeState, nsState, clusterState                   listState
	clusterEventState, deploymentState, attentionState listState

	// detailTab 是详情页当前页签（0=概览 1=YAML 2=日志 3=事件 4=关系图 5=指标 6=终端 7=审计）。
	detailTab int
	podInsights
	topology  mapState
	podAction podActionState
	// logSearch 是日志过滤关键词；logLevel 0 是全部，1 是仅警告/错误；logChronological 控制正序/倒序。
	logSearch        string
	logLevel         int
	logChronological bool
	// logContainer 是详情页当前查看的容器日志。
	logContainer string
	// yamlSearch 是 YAML 面板的过滤关键词；yamlFindOpen 为 true 时右上角显示查找框。
	yamlSearch    string
	yamlFindOpen  bool
	yamlFindFocus bool
	// yamlFold 记住 YAML 树里各节点是否展开，键是它在文档里的路径（spec/containers/0）。
	yamlFold map[string]*bool
	// yamlEdit 保存 Pod 详情页 YAML 编辑、规范检查与二次确认状态。
	yamlEdit podYAMLEditState
	// logState、eventState 是详情页日志与事件列表的滚动状态。
	logState, eventState listState

	// logs/yaml 缓存详情页日志与 YAML（key = ns/name），避免重建视图时重复拉取。
	logCache podDetailCache

	yamlCache podDetailCache

	samples        []usageSample
	sampleInterval time.Duration
	// podUsage 是各 Pod 最近一次采样的实时用量（键「命名空间/名称」），供 Pod 列表
	// 的 CPU/内存列显示；nil 表示尚未采到，列里显示 —。演示模式由 ensurePods 填充。
	podUsage map[string]k8s.PodUsage
	// metricsErr 记录最近一次采样的错误（如集群未部署 metrics-server），空表示正常。
	metricsErr string
	// metricsCancel 停止当前采样循环，切换集群时调用。
	metricsCancel context.CancelFunc

	// clusters 是当前可切换的集群列表。
	clusters       []k8s.Cluster
	clustersLoaded bool

	// 连接错误；空表示已连接。
	loadErr string

	// localTerminal 是应用内的本地终端，会在退出应用时关闭。
	localTerminal *myterminal.Terminal
	terminalErr   string
}

// clusterManager 抽象「列举集群 + 按 context 加载」，mock 与真实实现都满足它。
type clusterManager interface {
	ListClusters() ([]k8s.Cluster, error)
	Load() (k8s.ClusterClient, error)
	Context() string
	SetContext(name string)
}

func newApp() *app {
	a := newWindowApp()
	a.demo()
	return a
}

func newWindowApp() *app {
	a := &app{
		router:         ui.NewRouter("/overview"),
		metricPeriod:   "最近 1 小时",
		sampleInterval: time.Minute,
		yamlFold:       map[string]*bool{},
	}
	// 页签之间切换用更柔和的淡入淡出；向下钻取（Pod 详情）也沿用同一曲线滑动。
	a.router.Animation = &pageMotion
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
		trend := -.76 + 1.48*t
		v := mid + amp*(trend+.14*math.Sin(2*math.Pi*t*3.8-.6)+
			.09*math.Sin(2*math.Pi*t*8.2-1.1))
		out[i] = v
	}
	return out
}

// connectCurrent 使用管理器当前 context 连接集群，并清空缓存。
func (a *app) connectCurrent() {
	c, err := a.mgr.Load()
	a.setClient(c, err)
}

func (a *app) setClient(c k8s.ClusterClient, err error) {
	a.stopConnecting()
	a.notifications.reset()
	a.notifications.failed = ""
	a.notifications.initialized = false
	a.stopForwards()
	a.podAction = podActionState{}
	a.yamlEdit = podYAMLEditState{}
	a.namespace = ""
	a.overviewNamespace = allNamespaces
	a.status = ""
	a.logContainer = ""
	if err != nil {
		a.loadErr = err.Error()
		a.client = nil
		a.resetData()
		return
	}
	a.client = c
	a.loadErr = ""
	a.resetData()
	a.restoreSamples()
}

func (a *app) resetData() {
	defer a.updateMenu()
	a.stopResourceWatch()
	a.closeBrowser()
	// 停掉旧的采样循环并清空历史，再按新集群重建。
	if a.metricsCancel != nil {
		a.metricsCancel()
		a.metricsCancel = nil
	}
	a.samples = nil
	a.podUsage = nil
	if a.mainView != nil {
		clear(a.mainView.podStatus)
		clear(a.mainView.scrolls)
		a.mainView.detailKey = ""
	}
	a.shell.close()
	a.podInsights = podInsights{}
	a.metricsErr = ""
	a.watchPods = podIndex{}
	a.resources = resources{}
	a.palette = searchPalette{}
	a.searchTarget = searchResult{}
	a.topology = mapState{}
	a.refreshing = false
	a.notice = ""
	a.logCache, a.yamlCache = podDetailCache{}, podDetailCache{}
	a.yamlEdit = podYAMLEditState{}
	if _, demo := a.client.(*k8s.Mock); demo {
		// 演示模式直接填满整条曲线，避免「采集中」空态。
		now := time.Now()
		const points = 61
		cpu, mem := genSeries(points, 0.25, 0.84), genSeries(points, 0.15, 0.65)
		for i := range cpu {
			a.samples = append(a.samples, usageSample{At: now.Add(time.Duration(i-points+1) * time.Minute), CPU: cpu[i], Mem: mem[i]})
		}
	}
}

// demoPodUsage 给演示模式生成各 Pod 的稳定用量：以「命名空间/名称」做种子，刷新后
// 不跳变；真实集群的用量读自 metrics-server（MetricsSource）。
// 用量按上限的比例来编（CPU 15%~80%、内存 20%~70%），和请求、上限对得上——
// 内存用量超过上限的容器早就被杀了，演示数据不该出现这种数；没设上限的按 1 核 / 1Gi 算。
func demoPodUsage(pods []corev1.Pod) map[string]k8s.PodUsage {
	out := make(map[string]k8s.PodUsage, len(pods))
	for _, pod := range pods {
		if pod.Status.Phase != corev1.PodRunning {
			continue
		}
		seed := 0
		for _, r := range pod.Namespace + "/" + pod.Name {
			seed = seed*131 + int(r)
		}
		seed &= 0x7fffffff
		cpuLimit, memLimit := podCPULimit(pod), podMemLimit(pod)
		if cpuLimit == 0 {
			cpuLimit = 1000
		}
		if memLimit == 0 {
			memLimit = 1 << 30
		}
		u := k8s.PodUsage{
			Cores:    float64(cpuLimit) / 1000 * float64(15+seed%66) / 100,
			MemBytes: memLimit * int64(20+(seed>>6)%51) / 100,
		}
		if len(pod.Spec.Containers) == 1 {
			u.Containers = map[string]k8s.ContainerUsage{pod.Spec.Containers[0].Name: {Cores: u.Cores, MemBytes: u.MemBytes}}
		}
		out[podKey(&pod)] = u
	}
	return out
}

// usageSample 是一个时间点的集群利用率（0..1）。
type usageSample struct {
	At       time.Time
	CPU, Mem float64
}

// 按最短采样间隔保留一小时的历史数据。
const minSampleInterval = 15 * time.Second
const metricsWindow = int(time.Hour/minSampleInterval) + 1

var sampleIntervals = []time.Duration{minSampleInterval, 30 * time.Second, time.Minute, 2 * time.Minute, 5 * time.Minute}

// recordPodUsage 更新 Pod 列表的实时用量；采样失败时保留上一次的值，等下次采样覆盖。
func (a *app) recordPodUsage(usage map[string]k8s.PodUsage, err error) {
	a.podMetricErr = err
	if err != nil {
		return
	}
	a.podUsage = usage
	a.capturePodMetrics(time.Now())
}

// pushSample 追加一个采样点，满了就挤掉最旧的，内存恒定。
func (a *app) pushSample(s usageSample) {
	if len(a.samples) >= metricsWindow {
		copy(a.samples, a.samples[1:])
		a.samples[len(a.samples)-1] = s
		return
	}
	a.samples = append(a.samples, s)
}

// startMetricsSampler 立即采样一次，之后按设置的间隔采样。采样在后台 goroutine 做，
// 写入与重绘经 win.Update 回到主线程（mygo 的后台线程改状态模式），
// 因此 a.samples 不会与渲染并发访问。
func (a *app) startMetricsSampler(ms k8s.MetricsSource) {
	ctx, cancel := context.WithCancel(context.Background())
	a.metricsCancel = cancel
	interval := a.sampleInterval
	go func() {
		tick := time.NewTicker(interval)
		defer tick.Stop()
		for {
			sctx, scancel := context.WithTimeout(ctx, 10*time.Second)
			sample := k8s.SampleMetrics(sctx, ms)
			scancel()
			a.win.Update(func() {
				if ctx.Err() != nil {
					return // 已切走集群，丢弃过期结果。
				}
				a.recordMetrics(sample.Cluster, sample.NodeErr, false)
				a.recordPodUsage(sample.Pods, sample.PodErr)
				a.metricsChanged()
			})
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
}

func (a *app) recordMetrics(u k8s.ClusterUsage, err error, manual bool) {
	wasFailed := a.metricsErr != ""
	defer func() {
		if failed := a.metricsErr != ""; failed != wasFailed && !manual {
			if failed {
				a.desktop("/overview", i18n.T("资源利用率采样失败"), levelWarning)
			} else {
				a.desktop("/overview", i18n.T("资源利用率采样已恢复"), levelInfo)
			}
		}
	}()
	if err != nil {
		a.metricsErr = err.Error()
		return
	}
	allocC, allocM := a.clusterAllocatable()
	if allocC <= 0 || allocM <= 0 {
		a.metricsErr = i18n.T("无法获取节点可分配容量")
		return
	}
	a.metricsErr = ""
	sample := usageSample{At: time.Now(), CPU: min(u.Cores/(float64(allocC)/1000), 1), Mem: min(float64(u.MemBytes)/float64(allocM), 1)}
	// 同一采样周期内手动刷新只更新最后一个点。
	if n := len(a.samples); n > 0 && a.samples[n-1].At.Truncate(a.sampleInterval).Equal(sample.At.Truncate(a.sampleInterval)) {
		a.samples[n-1] = sample
	} else {
		a.pushSample(sample)
	}
	a.saveSamples()
}

// ensureClusters 惰性加载集群列表。
func (a *app) ensureClusters() {
	if a.clustersLoaded {
		return
	}
	cl, err := a.mgr.ListClusters()
	if err != nil {
		log.Printf(i18n.T("列出集群失败: %v"), err)
		a.clusters = nil
	} else {
		a.clusters = cl
	}
	a.clustersLoaded = true
}

// ensurePods 惰性加载 Pod/节点/事件/命名空间列表。
func (a *app) ensurePods() {
	if a.podsLoaded || a.client == nil {
		return
	}
	var data resources
	failed := data.load(a.client)
	a.connected(data, failed)
	if a.demoMetrics() {
		// 演示模式没有 metrics-server，给列表配上稳定的假用量。
		a.recordPodUsage(demoPodUsage(data.pods), nil)
	}
}

func (a *resources) load(client k8s.ClusterClient) []string {
	return a.loadContext(context.Background(), client)
}
func (a *resources) loadContext(parent context.Context, client k8s.ClusterClient) []string {
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	failed := a.loadLists(ctx, client, true)
	a.podsLoaded = true
	return failed
}

// 五种资源最多各发起一个分页任务，共用本轮超时。每个任务只写自己的字段，失败时保留旧数据。
func (a *resources) loadLists(ctx context.Context, client k8s.ClusterClient, full bool) []string {
	var wg sync.WaitGroup
	var failures [5]string
	wg.Go(func() {
		pods, err := k8s.ListPods(ctx, client, "")
		if err != nil {
			log.Printf(i18n.T("列出 Pod 失败: %v"), err)
			failures[0] = "Pod"
			return
		}
		for i := range pods.Items {
			pods.Items[i].ManagedFields = nil
		}
		a.pods = pods.Items
	})
	wg.Go(func() {
		nd, err := k8s.ListNodes(ctx, client)
		if err != nil {
			failures[1] = "节点"
			return
		}
		for i := range nd.Items {
			nd.Items[i].ManagedFields = nil
			nd.Items[i].Status.Images = nil
		}
		a.nodes = nd.Items
	})
	wg.Go(func() {
		ev, err := k8s.ListEvents(ctx, client, "")
		if err != nil {
			failures[2] = "事件"
			return
		}
		for i := range ev.Items {
			ev.Items[i].ManagedFields = nil
		}
		sortEvents(ev.Items)
		a.events = ev.Items
	})
	if full {
		wg.Go(func() {
			ns, err := k8s.ListNamespaces(ctx, client)
			if err != nil {
				failures[3] = "命名空间"
				return
			}
			for i := range ns.Items {
				ns.Items[i].ManagedFields = nil
			}
			a.namespaces = ns.Items
		})
		wg.Go(func() {
			deployments, err := k8s.ListDeploymentDetails(ctx, client, "")
			if err != nil {
				failures[4] = "部署"
				return
			}
			for i := range deployments.Items {
				deployments.Items[i].ManagedFields = nil
			}
			a.deployments = deployments
		})
	}
	wg.Wait()
	var failed []string
	for _, name := range failures {
		if name != "" {
			failed = append(failed, name)
		}
	}
	return failed
}

// filteredPods 按命名空间、阶段（status.phase）与搜索关键词筛选 Pod；status 空表示不限，
// 「Completed」对应 Succeeded 阶段。
func (a *app) filteredPods(status string) []*corev1.Pod {
	return a.matchPods(a.search, a.namespace, status)
}

func (a *app) matchPods(query, namespace, status string) []*corev1.Pod {
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]*corev1.Pod, 0, len(a.pods))
	for i := range a.pods {
		p := &a.pods[i]
		if namespace != "" && p.Namespace != namespace {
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
func (a *app) sortedPods() []*corev1.Pod {
	return a.sortedPodMatches(a.search)
}

func (a *app) sortedPodMatches(query string) []*corev1.Pod {
	pods, s := a.matchPods(query, a.namespace, a.status), a.podSort
	switch s.Column {
	case "cpu":
		sortPodUsage(pods, s.Descending, func(p *corev1.Pod) float64 { return a.podUsageOf(p).Cores })
		return pods
	case "mem":
		sortPodUsage(pods, s.Descending, func(p *corev1.Pod) int64 { return a.podUsageOf(p).MemBytes })
		return pods
	}
	// 默认按创建时间倒序，同秒创建时固定按命名空间和名称排序。就绪变化不移动行。
	slices.SortFunc(pods, func(x, y *corev1.Pod) int {
		var order int
		switch s.Column {
		case "status":
			order = cmp.Compare(podRank(x), podRank(y))
		case "ns":
			order = strings.Compare(x.Namespace, y.Namespace)
		case "name":
			order = strings.Compare(x.Name, y.Name)
		case "restarts":
			order = cmp.Compare(podRestarts(*x), podRestarts(*y))
		case "age":
			order = x.CreationTimestamp.Time.Compare(y.CreationTimestamp.Time)
		}
		return podOrder(x, y, order, s.Descending)
	})
	return pods
}

// 每个 Pod 只查一次指标。内存用量保留 int64 精度。
func sortPodUsage[T cmp.Ordered](pods []*corev1.Pod, descending bool, value func(*corev1.Pod) T) {
	type item struct {
		pod   *corev1.Pod
		usage T
	}
	items := make([]item, len(pods))
	for i, pod := range pods {
		items[i] = item{pod, value(pod)}
	}
	slices.SortFunc(items, func(x, y item) int { return podOrder(x.pod, y.pod, cmp.Compare(x.usage, y.usage), descending) })
	for i, item := range items {
		pods[i] = item.pod
	}
}

func podOrder(x, y *corev1.Pod, order int, descending bool) int {
	if order != 0 {
		if descending {
			return -order
		}
		return order
	}
	if n := y.CreationTimestamp.Time.Compare(x.CreationTimestamp.Time); n != 0 {
		return n
	}
	if n := strings.Compare(x.Namespace, y.Namespace); n != 0 {
		return n
	}
	return strings.Compare(x.Name, y.Name)
}

// podStatusOptions 是状态筛选的选项：Kubernetes 定义的 Pod 阶段（status.phase）。
// Succeeded（跑完的 Job）在 kubectl 里显示 Completed，选项跟着用户见得到的叫法走。
var podStatusOptions = []string{
	string(corev1.PodPending), string(corev1.PodRunning), "Completed",
	string(corev1.PodFailed), string(corev1.PodUnknown),
}

// podUsageOf 返回单个 Pod 的实时用量；未采到时为零值，排序时排在有数据的后面。
func (a *app) podUsageOf(p *corev1.Pod) k8s.PodUsage {
	return a.podUsage[p.Namespace+"/"+p.Name]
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

func podStatusText(p corev1.Pod) string { return k8s.PodStatusText(&p) }

func (a *app) podStatusHint(p *corev1.Pod) string {
	st := k8s.PodStatusText(p)
	if steps := a.podHistory[p.UID]; len(steps) > 1 && steps[len(steps)-1] == st {
		return i18n.T("最近状态：") + strings.Join(steps, " → ")
	}
	return st
}

// 状态排序优先展示故障，再展示未就绪、启动中、健康和已完成。
func podRank(p *corev1.Pod) int {
	switch k8s.PodStatusText(p) {
	case "Completed":
		return 4
	case "Running":
		if podRestarts(*p) >= 5 {
			return 1
		}
		return 3
	case "Pending", "ContainerCreating", "PodInitializing":
		return 2
	case "Unknown", "Not ready", "Unschedulable", "SchedulingGated", "Terminating":
		return 1
	default:
		return 0
	}
}

func podStatusColor(p *pal, pod corev1.Pod) style.Color {
	switch podRank(&pod) {
	case 4:
		return p.mute
	case 3:
		return p.good
	case 2:
		return p.key
	case 1:
		return p.warn
	default:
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
	return podProblemAt(p, time.Now())
}

const podStartupGrace = 30 * time.Second

// 给正常启动留出短暂时间，镜像拉取失败、调度失败等明确故障立即提示。
func podProblemAt(p corev1.Pod, now time.Time) bool {
	if p.DeletionTimestamp != nil || p.Status.Phase == corev1.PodSucceeded {
		return false
	}
	st := podStatusText(p)
	if st == "Running" {
		return podRestarts(p) >= 5
	}
	switch st {
	case "Pending", "Not ready", "ContainerCreating", "PodInitializing":
		if !p.CreationTimestamp.IsZero() && now.Sub(p.CreationTimestamp.Time) < podStartupGrace && podRestarts(p) == 0 {
			return false
		}
	}
	return true
}

// podProblemNote 一句话说明 Pod 需要关注的原因。
func podProblemNote(p corev1.Pod) string {
	st := podStatusText(p)
	switch {
	case st == string(corev1.PodPending) || st == "ContainerCreating" || st == "PodInitializing":
		return i18n.T("等待调度或初始化")
	case st == "Not ready":
		return i18n.T("Pod 尚未通过就绪检查")
	case st == "Unschedulable":
		return i18n.T("暂无可调度节点")
	case st == string(corev1.PodFailed):
		return i18n.T("执行失败")
	case st == string(corev1.PodRunning):
		if podRestarts(p) >= 5 {
			return fmt.Sprintf(i18n.T("重启 %d 次"), podRestarts(p))
		}
		return i18n.T("容器未就绪")
	default:
		return fmt.Sprintf(i18n.T("重启 %d 次"), podRestarts(p))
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
	total = max(total, len(p.Spec.Containers))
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
	// 标签遍历顺序不固定，避免多角色节点在重绘时反复换序。
	slices.Sort(roles)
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
	d := max(0, time.Since(t))
	switch {
	case d < time.Minute:
		return fmt.Sprintf(i18n.T("%d秒前"), int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf(i18n.T("%d分钟前"), int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf(i18n.T("%d小时前"), int(d.Hours()))
	default:
		return fmt.Sprintf(i18n.T("%d天前"), int(d.Hours()/24))
	}
}

// issue 是一处要关注的事：一个 Pod，或者一个没就绪的节点。
type issue struct {
	name, note, status, route string
	col                       style.Color
	// pod 非空时这条问题指向一个 Pod，可进选区参与批量操作；节点问题没有写操作。
	pod *corev1.Pod
}

// problemCount 返回当前概览作用域下需要关注的问题总数（异常 Pod + 未就绪节点）。
func (a *app) problemCount() int {
	n := 0
	for i := range a.pods {
		if a.inOverviewNamespace(a.pods[i].Namespace) && podProblem(a.pods[i]) {
			n++
		}
	}
	for i := range a.nodes {
		if !nodeReady(a.nodes[i]) {
			n++
		}
	}
	return n
}

// problems 列出集群里要处理的事：有问题的 Pod 在前，没就绪的节点在后。
func (a *app) problems(p *pal) []issue {
	var out []issue
	for i := range a.pods {
		pod := &a.pods[i]
		if a.inOverviewNamespace(pod.Namespace) && podProblem(*pod) {
			out = append(out, issue{
				name: pod.Name, note: pod.Namespace + " · " + podProblemNote(*pod),
				status: podStatusText(*pod), route: "/pod/" + pod.Namespace + "/" + pod.Name, col: podStatusColor(p, *pod),
				pod: pod,
			})
		}
	}
	for i := range a.nodes {
		n := &a.nodes[i]
		if !nodeReady(*n) {
			out = append(out, issue{n.Name, i18n.T("节点未就绪，调度已暂停"), "NotReady", "/nodes", p.signal, nil})
		}
	}
	return out
}

// ============ 通用小件 ============

// dot 是状态点：颜色说状态，不用再写一个带边框的徽章。
func dot(col style.Color) ui.Element {
	return ui.Box().Style(style.Width(7), style.Height(7), style.Radius(4), style.Background(col), style.NoShrink(true))
}

// kicker 是区块上方的小字标签。
func kicker(p *pal, s string) ui.Element {
	return ui.Text(s).Style(style.FontSize(10.5), style.FontWeight(600), style.LetterSpacing(1.5), style.TextColor(p.mute))
}

// pageHead 是列表页的页头：kicker、大标题、贴着基线的说明，右边放这一页的控件。
func pageHead(p *pal, kick, title, sub string, right func()) {
	ui.Row().Style(style.Gap(18), style.Padding(14, 20, 15, 20), style.Align(style.End)).Children(func() {
		ui.Column().Style(style.Gap(4), style.Grow(1)).Children(func() {
			kicker(p, kick)
			ui.Row().Style(style.Gap(12), style.Align(style.Baseline)).Children(func() {
				ui.Text(title).Style(style.FontSize(28), style.FontWeight(700), style.TextColor(p.ink), style.NoWrap(true))
				ui.Text(sub).Style(style.FontSize(13), style.FontWeight(500), style.FontFeatures("tnum"), style.TextColor(p.mute), style.NoWrap(true))
			})
		})
		if right != nil {
			ui.Row().Style(style.Padding(0, 0, 4, 0)).Children(right)
		}
	})
}

// btn 是小的描边按钮，深色下抬升到次级表面以便与卡片区分，悬停时描边加深。
func btn(p *pal, label string) ui.Element {
	bg := p.card
	if p.dark {
		bg = p.paper2
	}
	b := ui.ButtonBase().Style(style.Padding(6, 11), style.Radius(7), style.Background(bg), style.BorderWidth(1), style.BorderColor(p.hair), style.TextColor(p.ink))
	if p.dark {
		b.Style(style.Hover(style.Background(p.hover.Mix(p.ink, .06)), style.BorderColor(p.mute)))
	} else {
		b.Style(style.Hover(style.BorderColor(p.ink)))
	}
	return b.Children(func() { ui.Text(label).Style(style.FontSize(12), style.FontWeight(500), style.NoWrap(true)) })
}

// iconBtn 是纯图标按钮：32pt 的点击范围，悬停和按下有一层底色。
// icon 画出图标，用它拿到的颜色。
func iconBtn[V ui.StringValue](p *pal, label V, icon func(col style.Color)) ui.Element {
	b := ui.ButtonBase().Style(style.Width(32), style.Height(32), style.NoShrink(true), style.Radius(8)).Label(label).Tooltip(label)
	h := hoverSignal(b)
	return b.Style(style.Hover(style.Background(p.hair2)), style.Pressed(style.Background(p.hair))).Children(func() {
		ui.Dynamic(func() {
			if h.Get() {
				icon(p.ink)
			} else {
				icon(p.mute)
			}
		})
	})
}

// tag 用浅色底和小圆点标记状态，深色下为非中性状态加轻描边与中等字重提升辨识度。
func tag(p *pal, text string, col style.Color) ui.Element {
	mix, weight := float32(.12), 400
	if p.dark && col != p.mute {
		mix, weight = .16, 500
	}
	row := ui.Row().Style(style.Padding(4, 8), style.Gap(5), style.Radius(6), style.Align(style.Center), style.NoShrink(true), style.Background(p.card.Mix(col, mix))).Label(text)
	if p.dark && col != p.mute {
		row.Style(style.BorderWidth(1), style.BorderColor(col.Alpha(.24)))
	}
	return row.Children(func() {
		ui.Box().Style(style.Width(5), style.Height(5), style.Radius(3), style.NoShrink(true), style.Background(col))
		ui.Text(text).Style(style.FontSize(11), style.FontWeight(style.Weight(weight)), style.TextColor(col), style.NoWrap(true))
	})
}

const (
	filterHeight = 34
	searchWidth  = 240
)

func filterControl(e ui.Element, p *pal) ui.Element {
	return e.Style(style.Height(filterHeight), style.Radius(7), style.Background(p.card), style.BorderWidth(1), style.BorderColor(p.hair))
}

func searchField(p *pal, query *string, placeholder, label string) *ui.TextInputElement {
	return signalSearchField(p, bindValue(query), placeholder, label)
}

func signalSearchField(p *pal, query *ui.Signal[string], placeholder, label string) *ui.TextInputElement {
	field := ui.SearchField(query).Placeholder(placeholder)
	// 保留内置放大镜和清除按钮所需的左右内边距。
	filterControl(field.Element, p).Style(style.Radius(searchRadius(filterHeight)), style.Width(searchWidth), style.NoShrink(true), style.Align(style.Center)).Label(label)
	return field
}

// slideTabs 是横向滑动页签，配色与动效照搬主窗口侧边栏：选中背景在页签间
// 滑动，文字颜色随选中态混入强调色。grow 为 true 时页签平分整行（菜单栏面板），
// 否则按内容宽度排在左侧（Pod 详情页）。
func slideTabs(p *pal, sel *int, grow bool, labels ...string) {
	row := ui.Row().Style(style.Gap(3), style.NoShrink(true))
	row.Children(func() {
		for i, l := range labels {
			on := *sel == i
			b := ui.ButtonBase().Key(l).Style(style.Direction(style.Horizontal), style.Height(28), style.Padding(0, 12), style.Radius(7), style.Align(style.Center), style.Justify(style.Center)).Label(l)
			if grow {
				b.Style(style.Grow(1))
			}
			weight := 500
			switch {
			case on:
				weight = 600
				// 选中背景跨页签滑动时始终在其他页签文字下方。
				b.Style(style.ZIndex(-1))
			default:
				b.Style(style.Hover(style.Background(p.hover)))
			}
			col := tabHighlight(l, on, p)
			b.OnClick(func() { defer refreshView(); *sel = i }).Children(func() {
				if on {
					type slideTabSelection struct{}
					ui.Box().Style(style.Position(style.Absolute), style.ZIndex(-1), style.Top(0), style.Bottom(0), style.Left(0), style.Right(0), style.Radius(7), style.Background(p.active), ui.Animate(&ui.Transition{Animation: pageMotion, Match: slideTabSelection{}, Position: true})).IgnoreInput(true)
				}
				ui.Text(l).Style(style.FontSize(12), style.FontWeight(style.Weight(weight)), style.TextColor(col), style.NoWrap(true))
			})
		}
	})
}

// 分段选择的轨道拉伸子项，使按钮和相邻搜索框等高。
func seg(p *pal, sel *int, labels ...string) ui.Element {
	return signalSegments(p, bindValue(sel), labels...)
}

func signalSegments(p *pal, sel *ui.Signal[int], labels ...string) ui.Element {
	sg := ui.SegmentedBase(sel)
	sg.Group.Style(style.Height(filterHeight), style.Padding(2), style.Radius(7), style.Background(p.paper2), style.Gap(0), style.Align(style.Stretch))
	sg.Group.Children(func() {
		for i, l := range labels {
			// 上下 4pt：选中态的白药丸 30pt 高时，文字不贴边；
			// 左右 11pt 维持原间距。
			s := sg.Segment().Style(style.Grow(1), style.Padding(4, 11), style.Radius(5), style.Align(style.Center), style.Justify(style.Center)).Label(l)
			active := func() bool { return sel.Get() == i }
			s.Style(style.When(active, style.Background(p.card), style.Shadow(style.BoxShadow{Y: 1, Blur: 2, Color: style.RGBA(0, 0, 0, .12)})))
			s.Children(func() {
				ui.Text(l).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(p.ink2), style.NoWrap(true), style.When(active, style.TextColor(p.ink), style.FontWeight(600)))
			})

		}
	})
	return sg.Group
}

// dropDown 是小的下拉选择：描边的触发器，弹出面板里高亮项反色。
func dropDown(p *pal, sel *string, options []string, label string, leading ...themeIcon) ui.Element {
	return displayDropDown(p, sel, options, label, i18n.T, false, leading...)
}

// 选项值保持不变，只对界面显示的文字做转换。
func displayDropDown(p *pal, sel *string, options []string, label string, display func(string) string, accented bool, leading ...themeIcon) ui.Element {
	selected := ui.NewSignal(*sel)
	s := ui.SelectBase(selected)
	s.Trigger.OnChange(func() { *sel = selected.Peek(); refreshView() })
	filterControl(s.Trigger, p).Style(style.Direction(style.Horizontal), style.Gap(8), style.Align(style.Center), style.Padding(0, 12)).Label(label)
	triggerColor := p.ink
	if accented {
		triggerColor = p.accent
		s.Trigger.Style(style.Background(p.active), style.BorderColor(p.accent.Alpha(.18)))
		s.Trigger.Style(style.Hover(style.Background(p.active.Mix(p.accent, .09)), style.BorderColor(p.accent.Alpha(.42))))
	} else {
		s.Trigger.Style(style.Hover(style.Background(p.paper2)))
	}
	s.Trigger.Children(func() {
		if len(leading) > 0 {
			leading[0].draw(p, 15)
		}
		ui.Text(display(*sel)).Style(style.FontSize(12), style.TextColor(triggerColor), style.NoWrap(true))
		figFilterChevron.draw(p, 14)
	})
	s.Popup(func(panel ui.Element) {
		panel.Style(style.Margin(4, 0, 0, 0), style.Padding(4), style.Radius(11), style.Background(p.sheet), style.BorderWidth(1), style.BorderColor(p.hair), style.Shadow(style.BoxShadow{X: 0, Y: 6, Blur: 20, Spread: 0, Color: style.RGBA(0, 0, 0, .12)}), style.MinWidth(120))
		panel.Style(style.MaxHeight(320))
		s.Items(options, func(o string, item ui.Element) {
			item.Style(style.Padding(5, 10), style.Radius(6))
			col := p.ink
			if accented {
				if o == *sel {
					item.Style(style.Background(p.active))
					col = p.accent
				} else {
					item.Style(style.Hover(style.Background(p.accent.Alpha(.09))))
				}
			} else {
				item.Style(style.Hover(style.Background(p.ink), style.TextColor(p.paper)))
			}
			item.Style(style.TextColor(col))
			item.Children(func() {
				ui.Text(display(o)).Style(style.FontSize(12), style.NoWrap(true))
			})
		}).ItemLabel(display)
	})
	return s.Trigger
}

// ============ 主视图 ============

// pageShortcuts 保留已有的 ⌘1–4 页面快捷键。
var pageShortcuts = [...]struct {
	key   ui.Key
	route string
}{
	{ui.Key1, "/overview"},
	{ui.Key2, "/pods"},
	{ui.Key3, "/nodes"},
	{ui.Key4, "/namespaces"},
}

// pageOf 是路径所在的页签：/pod/<名字> 的详情页算在 Pod 页里。
func pageOf(path string) string {
	switch {
	case strings.HasPrefix(path, "/pod/"):
		return "pods"
	case path == "/attention":
		return "overview"
	}
	return strings.TrimPrefix(path, "/")
}

func (a *app) view() {
	mountView(a, func() { a.render(a.router.Path()) })
	ui.Watch(func() bool { return a.router.Path() == "/overview" }, func(visible, _ bool) {
		if visible {
			a.mainView.overview.Set(1)
		} else {
			a.mainView.overview.Jump(0)
		}
	})
}

func (a *app) invalidate() {
	if a.mainView != nil {
		a.mainView.refresh()
	}
}

func (a *app) render(path string) {
	c := ui.Current()
	if a.shell.term != nil && path != "/pod/"+a.shell.key {
		a.shell.close()
	}
	// 默认跟随系统深浅色，右上角的按钮可以覆盖。
	dark := c.Theme().Dark
	if a.darkOverride != nil {
		dark = *a.darkOverride
	}
	root := ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill))
	material := workspaceMaterial()
	darkTheme := &darkPal
	switch {
	case material == mygo.VibrancyMica || runtime.GOOS == "windows":
		darkTheme = &darkWinPal
	case material != mygo.VibrancyNone:
		darkTheme = &darkGlassPal
	}
	p, darkness := animatedPalette(dark, darkTheme)

	v := a.mainView
	exit := v.exit.Get()
	progress := v.enter.Get()
	root.Style(ui.LiveOpacity(progress), style.Translate(0, 10*(1-progress)))
	if a.mgr == nil || a.connecting || exit > 0 && exit < 1 {
		root.Style(ui.LiveOpacity(progress*(1-exit)), style.Background(p.paper)).Children(func() { ui.Dynamic(func() { v.page.Get(); a.welcome(p, progress) }) })
		return
	}
	if a.browser != nil && a.router.Path() != a.browser.route {
		a.closeBrowser()
	}

	a.ensureClusters()
	a.ensurePods()
	if a.watchCancel == nil && a.win != nil && a.client != nil && !a.demoMetrics() {
		a.startResourceWatch()
	}
	if ms, ok := a.client.(k8s.MetricsSource); ok && a.metricsCancel == nil && a.win != nil {
		a.startMetricsSampler(ms)
	}

	// ⌘1–4 切换页签；详情页里 Esc 收起，回到来的那一页。
	for _, page := range pageShortcuts {
		ui.Shortcut(ui.Cmd, page.key, func() {
			defer refreshView()
			a.openPage(page.route)
		})
	}
	if strings.HasPrefix(path, "/pod/") {
		ui.Shortcut(0, ui.KeyEscape, func() {
			defer refreshView()
			switch {
			case a.podAction.confirm || a.yamlEdit.confirm:
				return
			case a.yamlEdit.active && a.detailTab == 1:
				// YAML 编辑态下按 Esc 不误退详情页，避免丢失未应用的修改。
			case a.yamlFindOpen && a.detailTab == 1:
				// 查找框打开时 Esc 先关查找框，再按一次才收起详情。
				a.yamlFindOpen = false
			default:
				a.router.Back()
			}
		})
	}
	if path == "/attention" {
		ui.Shortcut(0, ui.KeyEscape, func() {
			defer refreshView()
			if a.router.CanGoBack() {
				a.router.Back()
			} else {
				a.openPage("/overview")
			}
		})
	}
	ui.Shortcut(ui.Cmd, ui.KeyBackslash, a.toggleSidebar)
	ui.Shortcut(ui.Cmd, ui.KeyK, a.showSearch)
	// 整个工作区共用一层系统材质，只有卡片、表格和编辑器单独铺底；
	// Windows Mica 收敛在标题栏、侧边栏与状态栏，主内容区铺实色画布以保持 ClearType 与卡片层次。
	chrome := p
	if material != mygo.VibrancyNone {
		c.Root().Style(style.Background(style.Transparent))
		backdrop := p.paper
		opacity := float32(.28) + .08*darkness
		switch material {
		case mygo.VibrancyGlass:
			// 深色玻璃使用纯黑炭叠底，避免亮色桌面冲淡卡片层次。
			backdrop = p.paper.Mix(style.RGB(10, 10, 10), darkness)
			opacity = .99 - .03*darkness
		case mygo.VibrancyMica:
			// Windows 深色 Mica 叠中性纯黑炭暗底，收敛壁纸偏色并保持侧栏深邃。
			backdrop = p.paper.Mix(style.RGB(10, 10, 10), darkness)
			opacity = .28 + .26*darkness
		}
		root.Style(style.Background(backdrop.Alpha(opacity)))
		content := *p
		if material == mygo.VibrancyMica {
			content.mute = p.mute.Mix(p.ink, .06*darkness)
			content.hair2 = p.hair2
		} else {
			content.mute = p.mute.Mix(p.ink, .10)
			content.hair2 = p.ink.Alpha(.085)
		}
		p = &content
		tinted := *p
		tinted.mute = p.mute.Mix(p.ink, .16)
		tinted.card = p.card.Alpha(.68).MixOklab(p.ink.Alpha(.06), darkness)
		tinted.hair = p.ink.Alpha(.12)
		tinted.hair2 = p.ink.Alpha(.085)
		tinted.hover = p.ink.Alpha(.06)
		tinted.active = p.active.Alpha(.84).MixOklab(p.accent.Alpha(.16), darkness)
		chrome = &tinted
	} else {
		root.Style(style.Background(p.paper))
	}
	root.Children(func() {
		v := a.mainView
		header := v.chrome.Select(func(s *chromeState) chromeState {
			return chromeState{Problems: s.Problems, Search: s.Search, Searching: s.Searching, Refreshing: s.Refreshing}
		})
		ui.Dynamic(func() { a.titleBar(chrome, dark, header.Get().Problems) })
		ui.Row().Style(style.Grow(1), style.MinHeight(0), style.Align(style.Stretch)).Children(func() {
			side := v.chrome.Select(func(s *chromeState) chromeState {
				return chromeState{Sessions: s.Sessions, Error: s.Error}
			})
			ui.Dynamic(func() { side.Get(); a.sidebar(chrome) })
			if material == mygo.VibrancyMica {
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Background(p.paper), style.BorderColor(chrome.hair2), style.Overflow(style.Clip), style.BorderWidth(1, 0, 0, 1), style.Radius(10, 0, 0, 0)).
					Children(func() { a.workspacePage(p, path) })
			} else {
				a.workspacePage(p, path)
			}
		})
		status := v.chrome.Select(func(s *chromeState) chromeState { return chromeState{Sessions: s.Sessions, Error: s.Error} })
		ui.Dynamic(func() { status.Get(); a.statusBar(chrome) })
	})
	a.noticeViewport(p)
	ui.Watch(a.mainView.dialogs.Get, func(_, _ int) {
		if a.notice != "" {
			c.Toast(a.notice)
			a.notice = ""
		}
	})
	ui.Dynamic(func() {
		a.mainView.dialogs.Get()
		a.confirmPodAction()
		a.confirmPodYAMLApply()
		a.searchDialog(p, chrome)
	})
}

func (a *app) workspacePage(p *pal, path string) {
	panel := a.router.View(func(r *ui.Route) {
		ui.Dynamic(func() {
			a.mainView.page.Get()
			switch {
			case r.Match("/pods"):
				r.Title("Pod")
				a.podList(p)
			case r.Match("/map"):
				r.Title(i18n.T("资源地图"))
				a.clusterMap(p)
			case r.Match("/nodes"):
				r.Title(i18n.T("节点"))
				a.nodeList(p)
			case r.Match("/namespaces"):
				r.Title(i18n.T("命名空间"))
				a.namespaceList(p)
			case r.Match("/pod/{namespace}/{name}"):
				r.Title(i18n.T("Pod 详情"))
				a.podDetail(p, r)
			case r.Match("/clusters"):
				r.Title(i18n.T("集群"))
				a.clusterList(p)
			case r.Match("/events"):
				r.Title(i18n.T("事件"))
				a.clusterEvents(p)
			case r.Match("/deployments"):
				r.Title(i18n.T("部署"))
				a.deploymentList(p)
			case r.Match("/attention"):
				r.Title(i18n.T("需要关注"))
				a.attentionList(p)
			case r.Match("/forward"):
				r.Title(i18n.T("端口转发"))
				a.forwardPage(p)
			case r.Match("/terminal"):
				r.Title(i18n.T("终端"))
				a.terminalPage(p)
			case catalogPages[r.Path()].title != "":
				route := r.Path()
				r.Title(i18n.T(catalogPages[route].title))
				a.catalog(p, route)
			case r.Match("/settings"):
				r.Title(i18n.T("设置"))
				a.settings(p)
			default:
				r.Title(i18n.T("集群概览"))
				a.overview(p)
			}
		})
	}).Style(style.Grow(1), style.MinWidth(0))
	slideTab(panel, path)
}

// noticeViewport 统一应用内悬浮提示（Toast）的外观：与卡片、弹出菜单一致的 11pt 圆角、
// 细描边与柔和阴影，并避开底部 32pt 状态栏。
func (a *app) noticeViewport(p *pal) {
	ui.ToastViewportBase(func(v ui.Element) {
		v.Style(style.Position(style.Absolute), style.Bottom(44), style.AlignSelf(style.Center), style.Align(style.Center), style.Gap(8))
	}, func(tp ui.ToastParts) {
		tp.Root.Style(style.Direction(style.Horizontal), style.Align(style.Center), style.Gap(10), style.Padding(9, 15), style.MaxWidth(520), style.Radius(11), style.Background(p.sheet), style.BorderWidth(1), style.BorderColor(p.hair), style.TextColor(p.ink), style.Shadow(style.BoxShadow{Y: 6, Blur: 20, Color: style.RGBA(0, 0, 0, .12)}), style.Hover(style.BorderColor(p.mute.Alpha(.5)))).Children(func() {
			ui.Text(tp.Title).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(p.ink), style.MaxLines(2), style.Ellipsis("…"))
			if tp.Action != "" {
				tp.ActionButton().Style(style.Padding(3, 8), style.Radius(7), style.TextColor(p.accent), style.Hover(style.Background(p.active))).Children(func() { ui.Text(tp.Action).Style(style.FontSize(12), style.FontWeight(600)) })
			}
		})
	})
}

// clusterPill 是集群切换器：状态点加集群名，点开是 context 列表。
func (a *app) clusterPill(p *pal, open *ui.Animated) {
	name, status, col := a.connection(p)
	menu := func(m *ui.Menu) {
		for _, cl := range a.clusters {
			it := m.Item(cl.Name)
			if cl.Name == a.mgr.Context() {
				it.Checked(true)
			}
			it.OnClick(func() {
				defer refreshView()
				a.switchCluster(cl.Name)
			})
		}
		m.Separator()
		m.Item(i18n.T("选择 kubeconfig…")).OnClick(func() {
			defer refreshView()
			a.chooseKubeconfig()
		})
	}
	// 两态共用展开态外形：38×38 徽标位置天然不变；收起时文字列随 open 淡出并被滚动区裁掉。
	tip := i18n.T("切换集群")
	if a.sidebarCollapsed {
		tip = name + " · " + status + i18n.T("（切换集群）")
	}
	b := ui.ButtonBase().Style(style.Direction(style.Horizontal), style.Gap(9), style.Align(style.Center), style.Height(46), style.Padding(4), style.Margin(-4), style.Radius(8)).
		Label(i18n.T("切换集群")).Description(tip)
	if a.sidebarCollapsed {
		sidebarTip(p, b, func() string { return tip })
	} else {
		b.Tooltip(tip)
	}
	b.Style(style.Hover(style.Background(p.hover)))
	b.Children(func() {
		ui.Image(mascot).Style(style.Width(38), style.Height(38), style.NoShrink(true)).Label(i18n.T("集群徽标"))
		ui.Show(func() bool { return open.Get() > 0 }, func() {
			ui.Row().Style(style.Gap(9), style.Align(style.Center), style.Grow(1), style.MinWidth(0), style.Opacity(open.Get)).Children(func() {
				ui.Column().Style(style.Gap(2), style.Grow(1), style.MinWidth(0)).Children(func() {
					nameText := clip(ui.Text(name).Style(style.FontSize(14), style.FontWeight(600), style.TextColor(p.ink)))
					if !a.sidebarCollapsed {
						nameText.Tooltip(name)
					}
					ui.Row().Style(style.Gap(5), style.Align(style.Center)).Children(func() {
						dot(col)
						ui.Text(status).Style(style.FontSize(10), style.TextColor(col), style.NoWrap(true))
					})
				})
				figChevron.draw(p, 15)
			})
		})
	})
	b.PopoverMenuButton(menu)
}

// switchCluster 切换到指定 context 并重连。
func (a *app) switchCluster(name string) {
	if a.mgr.Context() == name {
		return
	}
	if mgr, ok := a.mgr.(*k8s.Manager); ok {
		next := k8s.NewManager(mgr.Path())
		next.SetContext(name)
		a.loadCluster(next, "", name)
		return
	}
	a.mgr.SetContext(name)
	a.connectCurrent()
	if a.loadErr != "" {
		a.notice = i18n.T("切换集群失败")
		a.desktop("/clusters", a.notice, levelCritical)
	} else {
		a.notice = i18n.T("已切换到 ") + name
	}
}

func refreshResult(failed []string, metricsFailed bool) (string, alertLevel) {
	if metricsFailed {
		if len(failed) == 0 {
			return i18n.T("集群资源已刷新，暂时无法获取利用率"), levelWarning
		}
		failed = append(failed, "资源利用率")
	}
	if len(failed) > 0 {
		level := levelWarning
		if healthFailures(failed) != "" {
			level = levelCritical
		}
		return i18n.T("刷新失败：") + failureNames(failed), level
	}
	return i18n.T("已刷新集群数据"), levelInfo
}

// 刷新时继续展示上一批数据，切换集群后丢弃旧请求的结果。
func (a *app) refresh() { a.refreshResources(true) }

// runAfter 在主线程上执行 fn：无窗口时（测试环境）在当前协程直接跑。
func (a *app) runAfter(fn func()) {
	if a.win == nil {
		if a.mainView != nil {
			a.mainView.ctx.Post(change(fn))
		} else {
			fn()
		}
		return
	}
	a.win.Update(change(fn))
}

func (a *app) refreshResources(manual bool) {
	if a.refreshing || a.client == nil {
		return
	}
	if b := a.browser; b != nil && b.route == a.router.Path() {
		a.loadBrowser(b.route, b.kind, b.namespace, b.query)
	}
	a.topology.loaded = time.Time{}
	a.notifications.revision++
	before := a.versions
	a.refreshing = true
	a.updateMenu()
	client, mgr, data := a.client, a.mgr, a.resources
	fetch := func() func() {
		failed := data.load(client)
		clusters, err := mgr.ListClusters()
		if err != nil {
			failed = append(failed, "集群列表")
		}
		ms, hasMetrics := client.(k8s.MetricsSource)
		var sample k8s.MetricsSample
		if hasMetrics {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			sample = k8s.SampleMetrics(ctx, ms)
			cancel()
		}
		return func() {
			if a.client != client {
				return
			}
			a.refreshing = false
			a.mergeWatched(&data, before)
			a.updateHealth(data, failed, manual)
			if !manual && len(failed) > 0 && healthFailures(failed) == "" {
				a.desktop("/clusters", i18n.T("刷新失败：")+failureNames(failed), levelWarning)
			}
			if err == nil {
				a.clusters = clusters
			}
			a.logCache, a.yamlCache = podDetailCache{}, podDetailCache{}
			if hasMetrics {
				a.recordMetrics(sample.Cluster, sample.NodeErr, manual)
				a.recordPodUsage(sample.Pods, sample.PodErr)
			}
			message, level := refreshResult(failed, hasMetrics && a.metricsErr != "")
			if manual || level >= levelWarning {
				a.notice = message
			}
			if manual {
				a.desktop("/overview", message, level)
				if a.notifications.allows(level) && a.notifications.permission != "" {
					a.notice += " · " + a.notifications.permission
				}
			}
		}
	}
	if a.win == nil {
		apply := fetch()
		apply()
		return
	}
	go func() { a.win.Update(change(fetch())) }()
}

// chooseKubeconfig 打开原生文件对话框选择 kubeconfig，随后切到真实数据源。
func (a *app) chooseKubeconfig() {
	win := a.win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Title:   i18n.T("选择 kubeconfig"),
			Message: i18n.T("选择要加载的 Kubernetes 配置文件"),
			Parent:  win,
		})
		if err != nil {
			mygo.Dialog.Error(i18n.T("无法打开文件选择器"), err.Error())
			return
		}
		if len(paths) == 0 {
			return
		}
		win.Update(func() { defer refreshView(); a.connectConfig(paths[0]) })
	}()
}

// ============ 通用小件：板面与表格 ============

// column 的固定宽度用 w，其余列按 grow 分配剩余空间，并保留最小宽度 min。
type column struct {
	title, sort  string
	w, grow, min float32
	descending   bool
}

const (
	pageListInset = 20
	tableGap      = 16
	tablePadX     = 21
	tableHeadH    = 38
	tableRowH     = 46
	tableMarkW    = 18
)

// rowWidth 是表格的最小宽度。窄窗口可以横向滚动。
func rowWidth(cols []column) float32 {
	w := float32(2*tablePadX + tableGap*(len(cols)-1))
	for _, c := range cols {
		w += c.w + c.min
	}
	return w
}

func colCell(e ui.Element, cols []column, i int) ui.Element {
	if cols[i].w > 0 {
		return e.Style(style.Width(cols[i].w), style.Shrink(0))
	}
	return e.Style(style.Grow(cols[i].grow), style.Basis(0), style.MinWidth(cols[i].min))
}

// clip 让文字只占一行，放不下用省略号。
func clip(e ui.Element) ui.Element {
	return e.Style(style.MaxLines(1), style.Ellipsis("…"))
}

func tableCell(cols []column, i int, value string, col style.Color) ui.Element {
	return colCell(clip(ui.Text(value).Style(style.FontSize(13), style.TextColor(col), style.FontFeatures("tnum"))), cols, i).Tooltip(value)
}

func tableBadge(p *pal, cols []column, i int, value string, col style.Color) {
	colCell(ui.Row().Style(style.Align(style.Center), style.Overflow(style.ClipX)), cols, i).Children(func() {
		tag(p, value, col).Tooltip(value)
	})
}

// tableDivider 横贯整行，随表头和行一起滚动。
func tableDivider(p *pal) {
	ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Bottom(0), style.Height(1), style.Background(p.hair2))
}

func tableHead(p *pal, cols []column, sort *ui.SortOrder) ui.Element {
	headBG := p.card.Mix(p.hair, .85)
	if p.dark {
		headBG = p.paper2
	}
	return ui.Column().Style(style.Height(tableHeadH), style.NoShrink(true), style.Background(headBG), style.Overflow(style.ClipX)).Children(func() {
		ui.Row().Style(style.Grow(1), style.MinWidth(rowWidth(cols)), style.Gap(tableGap), style.Padding(0, tablePadX), style.Align(style.Center)).Children(func() {
			for i, cl := range cols {
				if cl.title == "" {
					colCell(ui.Box(), cols, i)
					continue
				}

				cl.title = i18n.T(cl.title)
				label, col := cl.title, p.ink2
				sortable := cl.sort != "" && sort != nil
				activeSort := sortable && sort.Column == cl.sort
				var cell ui.Element
				if !sortable {
					cell = ui.Row()
				} else {
					if activeSort {
						col = p.ink
						label += " ↑"
						if sort.Descending {
							label = cl.title + " ↓"
						}
					}
					btnCell := ui.ButtonBase().Style(style.Direction(style.Horizontal), style.Gap(3), style.Align(style.Center)).Label(label).Tooltip(fmt.Sprintf(i18n.T("按%s排序"), cl.title)).OnClick(func() {
						defer refreshView()
						if sort.Column == cl.sort {
							sort.Descending = !sort.Descending
						} else {
							*sort = ui.SortOrder{Column: cl.sort, Descending: cl.descending}
						}
					})
					btnCell.Style(style.Hover(style.TextColor(p.ink)))
					cell = btnCell
				}
				colCell(cell.Style(style.Justify(style.Start)), cols, i).Children(func() {
					ui.Text(label).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(col), style.NoWrap(true))
					if sortable && !activeSort {
						cueCol := p.mute.Alpha(.4)
						cell.Style(style.Hover(style.TextColor(p.mute)))
						ui.Text("↕").Style(style.FontSize(10), style.TextColor(cueCol), style.NoWrap(true))
					}
				})
			}
			tableDivider(p)
		})
	})
}

// table 统一表头、行距和外边距。只有记录超出窗口时才滚动。
func table(p *pal, state *listState, cols []column, n int, row func(int), empty string) {
	tbl := tableFrame(p, func() int { return n })
	tbl.Children(func() {
		head := tableHead(p, cols, state.Sort)
		list := renderList(state, n, func(i int) {
			ui.Column().Children(func() {
				row(i)
				if i < n-1 {
					tableDivider(p)
				}
			})
		}).Style(style.Grow(1), style.MinHeight(0)).RowWidth(rowWidth(cols))
		list.Children(func() {
			if n == 0 {
				ui.Row().Style(style.Height(tableRowH), style.Padding(0, tablePadX), style.Align(style.Center)).Children(func() {
					ui.Text(empty).Style(style.FontSize(13), style.TextColor(p.mute))
				})
			}
		})
		list.ScrollWith(head)
	})
}

func styleTableRow(e ui.Element) ui.Element {
	return e.Style(style.Direction(style.Horizontal), style.Height(tableRowH), style.Justify(style.Start), style.Align(style.Center), style.Gap(tableGap), style.Padding(0, tablePadX))
}

func rowShell() ui.Element {
	return styleTableRow(ui.Row())
}

func tableRow(p *pal) ui.Element {
	row := styleTableRow(ui.ButtonBase())
	row.Style(style.Hover(style.Background(p.hover)))
	return row
}

// ============ Pod 列表页 ============

// podCols 的最小宽度收着定：1440 默认窗口下整行（含两列用量）刚好不触发横向滚动，
// 名称列靠省略号兜底，完整名字在提示与详情页。
var podCols = []column{
	{w: tableMarkW},
	{title: "名称", sort: "name", grow: 3, min: 200},
	{title: "命名空间", sort: "ns", grow: 1.5, min: 100},
	{title: "节点", grow: 1.5, min: 90},
	{title: "状态", sort: "status", grow: 2, min: 132},
	{title: "就绪", w: 50},
	{title: "重启", sort: "restarts", w: 56, descending: true},
	// CPU/内存是 metrics-server 的实时用量（kubectl top 口径），没采到时显示 —。
	{title: "CPU", sort: "cpu", w: 52, descending: true},
	{title: "内存", sort: "mem", w: 58, descending: true},
	{title: "创建", sort: "age", w: 72, descending: true},
	{title: "操作", w: 48},
}

// allNamespaces、allStatuses 是命名空间与状态筛选里「不筛」的那一项；
// app.namespace、app.status 用空串表示它们。
const allNamespaces, allStatuses = "全部命名空间", "全部状态"

func tableFrame(p *pal, count func() int) ui.Element {
	tbl := ui.Column().Style(style.Grow(1), style.MinHeight(0), style.MaxHeight(func() float32 { return tableHeadH + tableRowH*float32(max(1, count())) }), style.Margin(0, pageListInset, 12, pageListInset), style.Background(p.card), style.Radius(11), style.Overflow(style.Clip))
	if p.dark {
		// 用 1pt 外扩描边环勾勒深色表格轮廓，不占用内部行高与对齐基准。
		tbl.Style(style.Shadow(style.BoxShadow{X: 0, Y: 0, Blur: 0, Spread: 1, Color: p.hair2}))
	}
	return tbl
}

func (a *app) podList(p *pal) {
	v := a.mainView
	search := ui.NewSignal(a.search)
	rows := ui.NewMemoFunc(func() podRows {
		query := search.Get()
		v.data.Get()
		if a.podSort.Column == "cpu" || a.podSort.Column == "mem" {
			v.metrics.Get()
		}
		return a.collectPodRows(query)
	}, nil)
	keys := ui.NewMemoFunc(func() []string { return rows.Get().keys }, slices.Equal[[]string])
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		ui.DynamicOn(func() string { return rows.Get().summary }, func(sub string) { pageHead(p, i18n.T("资源"), "Pod", sub, nil) })
		ui.Dynamic(func() {
			v.filters.Get()
			v.batch = len(a.podSel) > 0
			if v.batch {
				v.data.Get()
			}
			// 查询栏：搜索、命名空间和状态筛选只管这一页的表格；选中 Pod 后换成批量操作条。
			ui.Row().Style(style.Gap(tableGap), style.Padding(6, pageListInset, 12, pageListInset), style.Align(style.End)).Children(func() {
				if sel := a.selectedPods(); len(sel) > 0 {
					a.podBatchBar(p, sel)
					return
				}
				signalSearchField(p, search, i18n.T("搜索名称、命名空间"), i18n.T("搜索 Pod")).OnChange(func() { a.search = search.Peek() })
				opts := []string{allNamespaces}
				for _, ns := range a.namespaces {
					opts = append(opts, ns.Name)
				}
				sel := a.namespace
				if sel == "" {
					sel = allNamespaces
				}
				dropDown(p, &sel, opts, i18n.T("筛选命名空间")).OnChange(func() {
					defer refreshView()
					a.namespace = ""
					if sel != allNamespaces {
						a.namespace = sel
					}
				})
				phase := a.status
				if phase == "" {
					phase = allStatuses
				}
				dropDown(p, &phase, append([]string{allStatuses}, podStatusOptions...), i18n.T("筛选状态")).OnChange(func() {
					defer refreshView()
					a.status = ""
					if phase != allStatuses {
						a.status = phase
					}
				})
				ui.Show(func() bool { return search.Get() != "" || a.namespace != "" || a.status != "" }, func() {
					btn(p, i18n.T("清除筛选")).OnClick(func() {
						defer refreshView()
						a.search, a.resourceSearch, a.namespace, a.status = "", "", "", ""
					})
				})
			})
		})
		tableFrame(p, func() int { return len(keys.Get()) }).Children(func() {
			head := tableHead(p, podCols, &a.podSort)
			list := ui.List(keys, func(key string) string { return key }, func(key string, r ui.ListRow) {
				ui.Column().Children(func() {
					change := ui.NewSignal(0)
					v.visiblePods[key] = change
					ui.OnCleanup(func() {
						if v.visiblePods[key] == change {
							delete(v.visiblePods, key)
						}
					})
					ui.DynamicOnFunc(func() podSnapshot { change.Get(); return a.snapshotPod(rows.Get().byKey[key]) }, func(s podSnapshot) {
						if s.pod != nil {
							a.podRow(p, s)
						}
					}, samePod)
					ui.Show(func() bool { return r.Index() < len(keys.Get())-1 }, func() { tableDivider(p) })
				})
			}).KeepOffset(true).RowHeight(tableRowH).RowWidth(rowWidth(podCols)).ScrollWith(head).Style(style.Grow(1), style.MinHeight(0))
			trackList(&a.podState, list, len(keys.Peek()))
			list.Children(func() {
				ui.Show(func() bool { return len(keys.Get()) == 0 }, func() {
					ui.Row().Style(style.Height(tableRowH), style.Padding(0, tablePadX), style.Align(style.Center)).Children(func() {
						ui.Text(i18n.T("没有符合条件的 Pod")).Style(style.FontSize(13), style.TextColor(p.mute))
					})
				})
			})
		})
	})
}

// podRow 是 Pod 表的一行：点开是这个 Pod 的详情。
func (a *app) podRow(p *pal, snapshot podSnapshot) {
	pod := snapshot.pod
	ready, total := podReadyCount(*pod)
	restarts := podRestarts(*pod)
	color := podStatusColor(p, *pod)
	readyCol := color
	if ready == total && color == p.good {
		readyCol = p.ink2
	}
	restartCol := p.ink2
	switch {
	case restarts >= 5:
		restartCol = p.signal
	case restarts > 0:
		restartCol = p.warn
	}
	shell := rowShell()
	// 状态文字立即更新，行底色短暂淡出，不改变高度和位置。
	status := k8s.PodStatusText(pod)
	previous := a.mainView.podStatus[podKey(pod)]
	a.mainView.podStatus[podKey(pod)] = status
	if a.podSelected(pod) {
		shell.Style(style.Background(p.selected))
	} else {
		if previous != status && (previous != "" || !pod.CreationTimestamp.IsZero() && time.Since(pod.CreationTimestamp.Time) < 3*time.Second) {
			flash := ui.NewAnimated(1, ui.Animation{Duration: 1200 * time.Millisecond, Ease: ui.EaseOut})
			flash.Set(0)
			shell.Style(style.Background(func() style.Color { return p.card.Mix(color, .105*flash.Get()) }))
		}
		a.trackPodMenu(shell, p, podKey(pod))
	}
	over := hoverSignal(shell)
	shell.Style(style.Hover(style.Background(p.hover))).Children(func() {
		// 标记列放在可点击的行外：平时是状态点，悬停行或进入多选后换成复选框，兼顾整洁与可发现性。
		colCell(ui.Row(), podCols, 0).Style(style.Align(style.Center)).Children(func() {
			ui.Show(func() bool { return (len(a.podSel) > 0 || over.Get()) }, func() {
				a.podCheck(p, pod)
			}, func() {
				dot(color)
			})
		})
		// 中间区域只占标记列和操作列之间的剩余宽度，避免长文本撑宽整行。
		row := styleTableRow(ui.ButtonBase()).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Padding(0)).Label(pod.Name + " " + pod.Namespace)
		row.OnClick(func() { defer refreshView(); a.router.Push("/pod/" + pod.Namespace + "/" + pod.Name) }).PopoverMenu(func(m *ui.Menu) {
			m.ItemStyle(menuItemStyle(p))
			a.podSelectItems(m, pod, func() {
				for _, q := range a.sortedPods() {
					a.setPodSel(q, true)
				}
			})
			a.podActionItems(m, pod)
		}).Children(func() {
			tableCell(podCols, 1, pod.Name, p.ink).Style(style.FontWeight(600))
			tableCell(podCols, 2, pod.Namespace, p.ink2)
			tableCell(podCols, 3, orDash(pod.Spec.NodeName), p.ink2)
			colCell(ui.Row().Style(style.Align(style.Center), style.Overflow(style.ClipX)), podCols, 4).Children(func() { tag(p, status, color).Tooltip(snapshot.hint) })
			tableCell(podCols, 5, fmt.Sprintf("%d/%d", ready, total), readyCol)
			tableCell(podCols, 6, fmt.Sprint(restarts), restartCol)
			ui.DynamicOn(func() usageCells {
				a.mainView.metrics.Get()
				u, ok := a.podUsage[podKey(pod)]
				return usageCells{u.Cores, u.MemBytes, ok}
			}, func(u usageCells) {
				cpu, mem, col := "—", "—", p.mute
				if u.ok {
					cpu, mem, col = cpuText(u.cores), memText(u.memory), p.ink2
				}
				tableCell(podCols, 7, cpu, col)
				tableCell(podCols, 8, mem, col)
			})
			tableCell(podCols, 9, humanAge(pod.CreationTimestamp.Time), p.mute)
		})
		colCell(ui.Row(), podCols, 10).Style(style.Align(style.Center), style.Gap(6)).Children(func() { a.podActionMenu(p, pod) })
	})
}

// podCheck 是行首的复选框：纸墨风小方框，选中时青柠底加对勾。
// 自己画而不用 ui.Checkbox：选区存在 map 里拿不出稳定的 *bool。
func (a *app) podCheck(p *pal, pod *corev1.Pod) {
	on := a.podSelected(pod)
	b := ui.ButtonBase().Style(style.Width(18), style.Height(36), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center), style.Radius(6)).
		Label(i18n.T("选中 Pod ") + pod.Namespace + "/" + pod.Name).Tooltip(i18n.T("选中"))
	b.Style(style.Hover(style.Background(p.hair2)))
	b.OnClick(func() {
		defer refreshView()
		a.setPodSel(pod, !on)
	})
	b.Children(func() {
		box := ui.Row().Style(style.Width(14), style.Height(14), style.Radius(4), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center))
		if on {
			box.Style(style.Background(p.accent)).Children(func() {
				ui.Text("✓").Style(style.FontSize(10), style.FontWeight(700), style.TextColor(p.onAccent))
			})
		} else {
			box.Style(style.Background(p.card), style.BorderWidth(1), style.BorderColor(p.mute))
		}
	})
}

// podBatchBar 选中 Pod 后替换筛选栏的批量操作条，高度一致所以切页不跳动。
func (a *app) podBatchBar(p *pal, pods []*corev1.Pod) {
	ui.Textf(i18n.T("已选 %d 个 Pod"), len(pods)).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(p.ink))
	ui.Box().Style(style.Grow(1))
	for _, action := range []string{k8s.RestartPod, k8s.StopPod, k8s.DeletePod} {
		var applicable []*corev1.Pod
		reason := ""
		if a.demoMetrics() {
			reason = i18n.T("演示模式不执行集群操作")
		} else {
			for _, pod := range pods {
				if k8s.PodActionReason(pod, action) == "" {
					applicable = append(applicable, pod)
				}
			}
			if len(applicable) == 0 {
				reason = i18n.T("选中的 Pod 都不支持此操作")
			}
		}
		b := btn(p, fmt.Sprintf(i18n.T("%s选中"), i18n.T(action))).Disabled(reason != "" || a.refreshing || a.podAction.busy)
		if reason != "" {
			b.Tooltip(reason)
		}
		if action == k8s.DeletePod {
			b.Style(style.TextColor(p.signal))
		}
		b.OnClick(func() { defer refreshView(); a.preparePodBatch(action, applicable) })
	}
	btn(p, i18n.T("取消选择")).OnClick(func() {
		defer refreshView()
		a.podSel = nil
	})
}

// ============ 节点列表页 ============

var nodeCols = []column{
	{w: tableMarkW},
	{title: "名称", grow: 2, min: 140},
	{title: "状态", w: 86},
	{title: "角色", grow: 1.4, min: 110},
	{title: "版本", grow: 1, min: 80},
	{title: "IP", grow: 1.3, min: 100},
	{title: "Pod", w: 54},
	{title: "可分配", w: 140},
}

// nodeMark 是节点的状态点和名字的颜色：没就绪的节点发红，名字淡一点。
func nodeMark(n corev1.Node, p *pal) (state, name style.Color) {
	if nodeReady(n) {
		return p.good, p.ink
	}
	return p.signal, p.ink2
}

func (a *app) nodeList(p *pal) {
	ready := 0
	for _, n := range a.nodes {
		if nodeReady(n) {
			ready++
		}
	}
	podsPerNode := a.podsPerNode()
	a.nodeState.Key = func(i int) any { return a.nodes[i].Name }
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		pageHead(p, i18n.T("集群"), i18n.T("节点"), fmt.Sprintf(i18n.T("%d 个 · %d 个就绪"), len(a.nodes), ready), nil)
		table(p, &a.nodeState, nodeCols, len(a.nodes), func(i int) {
			n := a.nodes[i]
			state, nameCol := nodeMark(n, p)
			cpu, mem := nodeAllocatable(n)
			a.searchRow(rowShell(), p, "/nodes", n.Name, "").Children(func() {
				colCell(ui.Row(), nodeCols, 0).Children(func() { dot(state) })
				tableCell(nodeCols, 1, n.Name, nameCol).Style(style.FontWeight(600))
				status := "NotReady"
				if nodeReady(n) {
					status = "Ready"
				}
				tableBadge(p, nodeCols, 2, status, state)
				tableCell(nodeCols, 3, orDash(nodeRoles(n)), p.ink2)
				tableCell(nodeCols, 4, orDash(n.Status.NodeInfo.KubeletVersion), p.ink2)
				tableCell(nodeCols, 5, orDash(nodeIP(n)), p.ink2)
				tableCell(nodeCols, 6, fmt.Sprint(podsPerNode[n.Name]), p.ink2)
				tableCell(nodeCols, 7, cpu+i18n.T(" 核 · ")+mem, p.ink2)
			})
		}, i18n.T("暂无节点"))
	})
}

// cpuText 把 CPU 用量格式化成 kubectl top 风格的紧凑字符串（"128m"、"2"）。
func cpuText(cores float64) string {
	if cores < 1 {
		return fmt.Sprintf("%dm", int64(cores*1000+.5))
	}
	return fmt.Sprintf("%d", int64(cores+.5))
}

// memText 把内存用量格式化成紧凑的二进制单位字符串（"312Mi"、"2Gi"），不保留小数。
func memText(b int64) string {
	switch {
	case b >= 1<<30:
		return fmt.Sprintf("%dGi", int64(float64(b)/(1<<30)+.5))
	case b >= 1<<20:
		return fmt.Sprintf("%dMi", int64(float64(b)/(1<<20)+.5))
	default:
		return fmt.Sprintf("%dKi", int64(float64(b)/1024+.5))
	}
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
	{w: tableMarkW},
	{title: "名称", grow: 2.5, min: 150},
	{title: "状态", grow: 1.5, min: 110},
	{title: "Pod", grow: 1, min: 56},
	{title: "创建", grow: 1, min: 76},
	{title: "操作", w: 100},
}

func (a *app) namespaceList(p *pal) {
	podsPerNS := a.podsPerNamespace()
	a.nsState.Key = func(i int) any { return a.namespaces[i].Name }
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		pageHead(p, i18n.T("集群"), i18n.T("命名空间"), fmt.Sprintf(i18n.T("%d 个"), len(a.namespaces)), nil)
		table(p, &a.nsState, nsCols, len(a.namespaces), func(i int) {
			ns := a.namespaces[i]
			phase, col := string(ns.Status.Phase), p.good
			if phase == "Terminating" {
				col = p.warn
			} else if phase != "Active" {
				phase, col = i18n.T("未知"), p.mute
			}
			a.searchRow(rowShell(), p, "/namespaces", ns.Name, "").Children(func() {
				figNamespace.draw(p, tableMarkW)
				tableCell(nsCols, 1, ns.Name, p.ink).Style(style.FontWeight(600))
				tableBadge(p, nsCols, 2, phase, col)
				tableCell(nsCols, 3, fmt.Sprint(podsPerNS[ns.Name]), p.ink2)
				tableCell(nsCols, 4, humanAge(ns.CreationTimestamp.Time), p.mute)
				colCell(ui.Row(), nsCols, 5).Children(func() {
					btn(p, i18n.T("查看 Pod")).OnClick(func() {
						defer refreshView()
						a.namespace = ns.Name
						a.router.Push("/pods")
					})
				})
			})
		}, i18n.T("暂无命名空间"))
	})
}

// ============ Pod 详情页 ============

func (a *app) podDetail(p *pal, r *ui.Route) {
	name := r.Param("name")
	key := r.Param("namespace") + "/" + name
	pod := detachedPod(a.resources.podByKey(key))
	if pod != nil {
		a.selectDetail(key + "/" + string(pod.UID))
	}
	// 用空菜单覆盖框架自带的选区菜单，日志和 YAML 保留独立选区。
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Selectable().ContextMenu(func(*ui.Menu) {}).Children(func() {
		if pod == nil || a.shell.uid != pod.UID {
			a.shell.close()
		}
		if pod == nil {
			ui.Text(i18n.T("未找到 Pod：")+name).Style(style.FontSize(17), style.FontWeight(700), style.TextColor(p.ink2), style.Padding(40, 26))
			return
		}
		ui.DynamicOnFunc(func() podSnapshot {
			a.mainView.data.Get()
			return a.snapshotPod(a.resources.podByKey(key))
		}, func(snapshot podSnapshot) {
			pod := snapshot.pod
			if pod == nil {
				return
			}
			// 头：kicker、名字、状态标签；最右是操作与收起按钮。左右边距统一 20pt，与页签和下方卡片对齐。
			ui.Row().Style(style.Gap(14), style.Padding(14, pageListInset, 12, pageListInset), style.Align(style.Center)).Children(func() {
				ui.Column().Style(style.Gap(4), style.Grow(1), style.MinWidth(0)).Children(func() {
					kicker(p, "Pod · "+pod.Namespace)
					ui.Row().Style(style.Gap(10), style.Align(style.Baseline)).Children(func() {
						ui.Text(pod.Name).Style(style.FontSize(22), style.FontWeight(700), style.TextColor(p.ink), style.SingleLine(true), style.Shrink(1)).Tooltip(pod.Name)
						tag(p, podStatusText(*pod), podStatusColor(p, *pod)).Tooltip(snapshot.hint)
					})
				})
				a.podActions(p, pod)
				iconBtn(p, i18n.T("收起"), func(col style.Color) { ui.Text("×").Style(style.FontSize(18), style.TextColor(col)) }).Tooltip(i18n.T("收起 · Esc")).OnClick(func() {
					defer refreshView()
					a.router.Back()
				})
			})

		}, samePod)
		// 顶部页签和下方内容面板。
		// 概览卡片之间露出工作区底色，其余页签使用实色面板。
		// 切换动画只作用于卡片内的内容层，卡片本身不动，否则整页看着会抖。
		panelBG := p.card
		if a.detailTab == 0 || a.detailTab == 5 {
			panelBG = style.Transparent
		}
		ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Gap(10), style.Margin(0, pageListInset, 12, pageListInset)).Children(func() {
			slideTabs(p, &a.detailTab, false, i18n.T("概览"), "YAML", i18n.T("日志"), i18n.T("事件"), i18n.T("关系图"), i18n.T("指标"), i18n.T("终端"), i18n.T("审计"))
			surface := ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Radius(11), style.Background(panelBG), style.Overflow(style.Clip))
			if panelBG != style.Transparent {
				surface.Style(style.BorderWidth(1), style.BorderColor(p.hair2))
			}
			surface.Children(func() {
				panel := ui.Column().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
					switch a.detailTab {
					case 1:
						a.yamlPanel(p, pod.Namespace, pod.Name)
					case 2:
						a.logPanel(p, pod.Namespace, pod.Name)
					case 3:
						a.podEventsPanel(p, pod.Namespace, pod.Name)
					case 4:
						a.podMap(p, pod)
					case 5:
						a.podMetricsPanel(p, pod)
					case 6:
						a.podTerminal(p, pod)
					case 7:
						a.podAuditPanel(p, pod)
					default:
						a.podOverviewPanel(p, pod)
					}
				})
				slideTab(panel, a.detailTab)
			})
		})
	})
}

// podOverviewPanel 是详情页「概览」：一张张卡片摊在纸面上，按排查优先级排
// （概况·资源 → 容器 → 状况·归属 → 卷与配置·调度），放不下自己滚动。
// 窗口够宽时同一行的两张卡片并排，变窄放不下就整张换行（见 cardRow）。
func (a *app) podOverviewPanel(p *pal, pod *corev1.Pod) {
	a.pageScroll("pod/overview").Style(style.Grow(1), style.MinHeight(0), style.Padding(2, 0, cardGap, 0), style.Gap(cardGap)).Children(func() {
		cardRow(func() {
			a.podFacts(p, pod)
			a.withMetrics(func() { a.podResources(p, pod) })
		})
		a.withMetrics(func() { a.containerCards(p, pod) })
		cardRow(func() {
			podConditions(p, pod)
			a.podOwnership(p, pod)
		})
		cardRow(func() {
			a.podConfig(p, pod)
			podScheduling(p, pod)
		})
	})
}

const (
	// cardBasis 是详情页卡片的统一基准宽度：所有双列卡片共用同一基准，
	// 放得下时严格 50/50 并排，纵向中缝贯通整页；变窄放不下时统一整张换行。
	cardBasis = 380
	// cardGap 是卡片之间、卡片与面板边缘之间的留白。
	cardGap = 14
)

// cardRow 是一行卡片：占满一行，放得下就并排，放不下的整张换到下一行；同一行的卡片等高。
// 要显式 FillWidth：不写的话行只按内容那么宽，单独一张卡片时不会撑开。
func cardRow(cards func()) {
	ui.Row().Style(style.Wrap(true), style.Width(style.Fill), style.Align(style.Stretch), style.Gap(cardGap)).Children(cards)
}

// card 是详情页的一张卡片：外观同概览页卡片，左上角是标题，下面是内容。
// 返回卡片本身，个别卡片可以再改基准宽度。要放在 cardRow 里。
func card(p *pal, title string, body func()) ui.Element {
	e := dashboardCard(ui.Column(), p).Style(style.Basis(cardBasis), style.Grow(1), style.Gap(12))
	e.Children(func() {
		dashboardHeading(p, title, nil)
		body()
	})
	return e
}

// subhead 是模块内的小节标题（「Init 容器」「标签」这种）。
func subhead(p *pal, s string) {
	ui.Text(s).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(p.mute), style.Padding(6, 0, 2, 0))
}

// podFacts 是概况：第一眼要看的运行事实，按固定 4 列排布保证上下对齐。
func (a *app) podFacts(p *pal, pod *corev1.Pod) {
	ready, total := podReadyCount(*pod)
	readyCol := podStatusColor(p, *pod)
	card(p, i18n.T("概况"), func() {
		ui.Column().Style(style.Gap(cardGap)).Children(func() {
			factRow(func() {
				if pod.Spec.NodeName != "" {
					factLink(p, i18n.T("节点"), pod.Spec.NodeName, a.nodeColor(p, pod.Spec.NodeName), i18n.T("查看节点 ")+pod.Spec.NodeName, func() {
						a.openPage("/nodes")
					})
				} else {
					fact(p, i18n.T("节点"), "", p.ink)
				}
				fact(p, i18n.T("就绪"), fmt.Sprintf("%d/%d", ready, total), readyCol)
				fact(p, i18n.T("重启次数"), fmt.Sprint(podRestarts(*pod)), p.ink)
				factTime(p, i18n.T("创建时间"), &pod.CreationTimestamp)
			})
			factRow(func() {
				fact(p, "Pod IP", pod.Status.PodIP, p.ink)
				fact(p, i18n.T("节点 IP"), pod.Status.HostIP, p.ink)
				fact(p, i18n.T("服务质量等级（QoS）"), string(pod.Status.QOSClass), p.ink)
				factTime(p, i18n.T("启动时间"), pod.Status.StartTime)
			})
			factRow(func() {
				fact(p, i18n.T("Pod 阶段"), string(pod.Status.Phase), p.ink)
				if pod.Spec.ServiceAccountName == "" {
					fact(p, i18n.T("服务账号"), "", p.ink)
				} else {
					factLink(p, i18n.T("服务账号"), pod.Spec.ServiceAccountName, p.ink, i18n.T("查看服务账号"), func() {
						a.openMapRef(mapRef{Kind: "ServiceAccount", Namespace: pod.Namespace, Name: pod.Spec.ServiceAccountName})
					})
				}
				fact(p, i18n.T("重启策略"), string(pod.Spec.RestartPolicy), p.ink)
				if pod.Status.Reason != "" {
					fact(p, i18n.T("原因"), pod.Status.Reason, p.warn)
				} else {
					fact(p, i18n.T("命名空间"), pod.Namespace, p.ink)
				}
			})
		})
	})
}

// nodeColor 给节点名着色：Pod 落在没就绪的节点上时标红，一眼看得出卡在哪。
func (a *app) nodeColor(p *pal, name string) style.Color {
	for i := range a.nodes {
		if a.nodes[i].Name == name && !nodeReady(a.nodes[i]) {
			return p.signal
		}
	}
	return p.ink
}

// factRow 是一行等分排布的键值列，确保同卡片及多容器间上下各列严格对齐。
func factRow(facts func()) {
	ui.Row().Style(style.Width(style.Fill), style.Gap(cardGap), style.Align(style.Start)).Children(facts)
}

// fact 是「上面一行小字标签、下面一个值」的一格，放在 factRow 里；标签与值均单行省略，悬停看全文。
func fact(p *pal, k, v string, col style.Color) ui.Element {
	if v == "" {
		v = "—"
	}
	return ui.Column().Style(style.Gap(3), style.Basis(0), style.Grow(1), style.MinWidth(0)).Children(func() {
		ui.Text(k).Style(style.FontSize(11.5), style.TextColor(p.mute), style.SingleLine(true)).Tooltip(k)
		ui.Text(v).Style(style.FontSize(12.5), style.FontWeight(500), style.FontFeatures("tnum"), style.TextColor(col), style.SingleLine(true)).Tooltip(v)
	})
}

// factLink 是可点击跳转的键值格（如概况里的节点名）。
func factLink(p *pal, k, v string, col style.Color, tip string, onClick func()) ui.Element {
	return ui.Column().Style(style.Gap(3), style.Basis(0), style.Grow(1), style.MinWidth(0), style.Align(style.Start)).Children(func() {
		ui.Text(k).Style(style.FontSize(11.5), style.TextColor(p.mute), style.SingleLine(true)).Tooltip(k)
		b := ui.ButtonBase().Style(style.Direction(style.Horizontal), style.Gap(3), style.MaxWidth(style.Percent(100)), style.Align(style.Center), style.Radius(4), style.Padding(1, 4), style.Margin(-1, -4)).
			Label(v).Tooltip(tip).OnClick(change(onClick))
		textCol := col
		b.Style(style.Hover(style.Background(p.hover), style.TextColor(p.accent)))
		b.Children(func() {
			// SingleLine 让文字的最低宽度是省略号而不是最长单词：MinWidth 不约束
			// 这种内容定宽的行，用 MaxLines 的话长节点名会把整行顶出去盖住后面的格子。
			ui.Text(v).Style(style.FontSize(12.5), style.FontWeight(500), style.FontFeatures("tnum"), style.TextColor(textCol), style.SingleLine(true))
			ui.Text("↗").Style(style.FontSize(10), style.TextColor(p.mute), style.NoWrap(true))
		})
	})
}

// factTime 是时间类的键值：值写「多久以前」，悬停看完整时间——对着日志和事件查的时候要用。
func factTime(p *pal, k string, t *metav1.Time) {
	if t == nil {
		fact(p, k, "", p.ink)
		return
	}
	fact(p, k, humanAge(t.Time), p.ink).Tooltip(exactTime(t))
}

// exactTime 把时间写成当地的完整时间。
func exactTime(t *metav1.Time) string {
	return t.Local().Format("2006-01-02 15:04:05 MST")
}

// podResources 是资源：实时用量对着请求和上限看，快顶到上限的占比标色。
// 用量读自 metrics-server（a.podUsage），没采到就只列请求和上限。
func (a *app) podResources(p *pal, pod *corev1.Pod) {
	u, has := a.podUsage[podKey(pod)]
	cpuUsed, memUsed := int64(u.Cores*1000+.5), u.MemBytes>>20<<20 // 内存用量取整到 Mi，不然会写成一长串字节

	card(p, i18n.T("资源"), func() {
		ui.Column().Style(style.Gap(14)).Children(func() {
			usageRow(p, "CPU", has, cpuUsed, podCPURequest(*pod), podCPULimit(*pod), cpuQuantity, p.green)
			usageRow(p, i18n.T("内存"), has, memUsed, podMemRequest(*pod), podMemLimit(*pod), memQuantity, p.blue)
			if !has {
				note := ui.Text(i18n.T("暂无用量数据")).Style(style.FontSize(11), style.TextColor(p.mute))
				if a.metricsErr != "" {
					note.Tooltip(a.metricsErr)
				}
			}
		})
	})
}

// usageRow 是「资源」里的一行：名字在左、用量占比在右，下面一根占比条和明细。
// 用量、请求、上限同单位（毫核或字节），text 把数量写成 Kubernetes 的写法；
// 占比按上限算，没设上限按请求算；hasUsed 为假表示没采到用量。
func usageRow(p *pal, name string, hasUsed bool, used, req, limit int64, text func(int64) string, col style.Color) {
	var parts []string
	// 占比按上限算，没设上限按请求算。
	ratio, denom, base := float32(-1), i18n.T("上限"), limit
	if base <= 0 {
		denom, base = i18n.T("请求"), req
	}
	if hasUsed {
		parts = append(parts, i18n.T("用量 ")+text(used))
		if base > 0 {
			ratio = float32(used) / float32(base)
		}
	}
	if req > 0 {
		parts = append(parts, i18n.T("请求 ")+text(req))
	}
	if limit > 0 {
		parts = append(parts, i18n.T("上限 ")+text(limit))
	}
	pct, pctCol := "", p.mute
	if ratio >= 0 {
		pct = fmt.Sprintf(i18n.T("占%s %d%%"), denom, int(ratio*100+.5))
		switch {
		case ratio >= 1:
			pctCol = p.signal
		case ratio >= .85:
			pctCol = p.warn
		}
	}
	detail := strings.Join(parts, " · ")
	ui.Column().Style(style.Gap(6)).Children(func() {
		ui.Row().Style(style.Align(style.Center)).Children(func() {
			ui.Text(name).Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(p.ink), style.Grow(1))
			ui.Text(pct).Style(style.FontSize(12), style.FontFeatures("tnum"), style.TextColor(pctCol))
		})
		if ratio >= 0 {
			ui.Box().Style(style.Height(7), style.Radius(4), style.Background(p.track)).Children(func() {
				ui.Box().Style(style.Width(style.Percent(min(100, ratio*100))), style.Height(7), style.Radius(4), style.Background(col))
			})
		}
		clip(ui.Text(detail).Style(style.FontSize(11.5), style.TextColor(p.mute))).Tooltip(detail)
	})
}

// cpuQuantity / memQuantity 把毫核、字节写成 Kubernetes 的数量（500m、512Mi）。
func cpuQuantity(milli int64) string {
	return resource.NewMilliQuantity(milli, resource.DecimalSI).String()
}

func memQuantity(b int64) string { return resource.NewQuantity(b, resource.BinarySI).String() }

func containerRow(p *pal, pod corev1.Pod, cs corev1.ContainerStatus) {
	st := containerStateText(cs)
	col := p.good
	if st == "—" {
		st = i18n.T("等待上报")
		col = p.mute
	} else if st != "Running" {
		col = p.signal
	} else if !cs.Ready {
		col = p.warn
	}
	ct := specContainerOf(pod, cs.Name)
	image := cs.Image
	if image == "" && ct != nil {
		image = ct.Image
	}
	ready, readyCol := i18n.T("未就绪"), p.warn
	if cs.Ready {
		ready, readyCol = i18n.T("就绪"), p.good
	}
	// Init 容器正常结束后，Pod 仍可处于 Running，按容器自身的退出结果判断。
	if t := cs.State.Terminated; t != nil && t.ExitCode == 0 && t.Signal == 0 && (t.Reason == "" || t.Reason == "Completed") {
		col, ready, readyCol = p.mute, i18n.T("已完成"), p.mute
	} else if pod.Status.Phase == corev1.PodSucceeded && cs.State.Terminated == nil {
		col, readyCol = p.mute, p.mute
	}
	ui.Row().Style(style.Gap(16), style.Align(style.Center), style.Padding(8, 0)).Children(func() {
		ui.Column().Style(style.Gap(4), style.Grow(1), style.MinWidth(0)).Children(func() {
			ui.Text(cs.Name).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(p.ink), style.SingleLine(true))
			ui.Text(image).Style(style.FontSize(11.5), style.TextColor(p.mute), style.SingleLine(true)).TruncateMiddle().Tooltip(image)
			if note := containerNote(cs); note != "" {
				line := ui.Text(note).Style(style.FontSize(11.5), style.TextColor(col), style.SingleLine(true)).Tooltip(note)
				if col == p.signal {
					line.Style(style.AlignSelf(style.Start), style.MaxWidth(style.Percent(100)), style.Padding(4, 8), style.Radius(6), style.FontWeight(500), style.Background(p.card.Mix(col, .10)))
				}
			}
			if last, tip := lastStateText(cs); last != "" {
				lastCol := p.mute
				lastWeight := 400
				if t := cs.LastTerminationState.Terminated; t != nil && t.ExitCode != 0 {
					lastCol, lastWeight = p.warn, 500
					if t.Reason == "OOMKilled" || t.Reason == "Error" {
						lastCol = p.signal
					}
				}
				clip(ui.Text(last).Style(style.FontSize(11.5), style.FontWeight(style.Weight(lastWeight)), style.TextColor(lastCol))).Tooltip(tip)
			}
			if ct != nil {
				if probes, tip := probeLine(ct); probes != "" {
					clip(ui.Text(probes).Style(style.FontSize(11.5), style.TextColor(p.mute))).Tooltip(tip)
				}
			}
		})
		// 超长状态在标签内裁剪，悬停可查看完整原因；
		// 状态标签右对齐并配合定宽的重启与就绪列，使多容器行上下对齐。
		ui.Column().Style(style.MaxWidth(200), style.NoShrink(true), style.Overflow(style.Clip), style.Align(style.End)).Children(func() { tag(p, st, col).Tooltip(st) })
		ui.Text(i18n.T("重启 ")+strconv.Itoa(int(cs.RestartCount))).Style(style.FontSize(12), style.FontFeatures("tnum"), style.TextColor(p.ink2), style.Width(64), style.NoShrink(true), style.NoWrap(true), style.TextAlign(style.End))
		ui.Row().Style(style.Width(56), style.NoShrink(true), style.Gap(6), style.Align(style.Center)).Children(func() {
			dot(readyCol)
			ui.Text(ready).Style(style.FontSize(12), style.TextColor(p.ink2), style.NoWrap(true))
		})
	})
}

// containerNote 是容器状态自带的说明：等待原因的 message、终止退出码。
func containerNote(cs corev1.ContainerStatus) string {
	switch {
	case cs.State.Waiting != nil && cs.State.Waiting.Message != "":
		return cs.State.Waiting.Message
	case cs.State.Terminated != nil:
		note := fmt.Sprintf(i18n.T("退出码 %d"), cs.State.Terminated.ExitCode)
		if cs.State.Terminated.Message != "" {
			note += " · " + cs.State.Terminated.Message
		}
		return note
	default:
		return ""
	}
}

// lastStateText 是容器上一次终止的说明，比如「上次终止 · Error · 退出码 1 · 3分钟前」；
// 反复重启时退出码和原因看的就是它。第二个返回值是悬停提示，末尾带上报的 message。
// 没重启过、也没有上次终止记录时返回空串。
func lastStateText(cs corev1.ContainerStatus) (string, string) {
	t := cs.LastTerminationState.Terminated
	if t == nil {
		return "", ""
	}
	line := fmt.Sprintf(i18n.T("上次终止 · %s · 退出码 %d"), orDash(t.Reason), t.ExitCode)
	if !t.FinishedAt.IsZero() {
		line += " · " + humanAge(t.FinishedAt.Time)
	}
	if t.Message != "" {
		return line, line + " · " + t.Message
	}
	return line, line
}

// probeLine 把容器的探针拼成一行，比如「探针 · 存活 GET /healthz:8080 · 就绪 TCP 8080」；
// 间隔、超时、阈值里不是默认值的放在悬停提示里。没有探针时返回空串。
func probeLine(ct *corev1.Container) (line, tip string) {
	var probes, tips []string
	for _, pr := range []struct {
		name string
		p    *corev1.Probe
	}{{i18n.T("存活"), ct.LivenessProbe}, {i18n.T("就绪"), ct.ReadinessProbe}, {i18n.T("启动"), ct.StartupProbe}} {
		if pr.p == nil {
			continue
		}
		probes = append(probes, pr.name+" "+probeTarget(pr.p))
		// 默认值：延迟 0、间隔 10、超时 1、失败 3 次；没写的字段就是 0，按默认值算，只列出改过的。
		detail := ""
		for _, v := range []struct {
			what   string
			n, def int32
		}{{i18n.T("延迟"), pr.p.InitialDelaySeconds, 0}, {i18n.T("间隔"), pr.p.PeriodSeconds, 10}, {i18n.T("超时"), pr.p.TimeoutSeconds, 1}, {i18n.T("失败"), pr.p.FailureThreshold, 3}} {
			if n := max(v.n, v.def); n != v.def {
				detail += fmt.Sprintf(" · %s %d", v.what, n)
			}
		}
		if detail != "" {
			tips = append(tips, pr.name+detail)
		}
	}
	if len(probes) == 0 {
		return "", ""
	}
	return i18n.T("探针 · ") + strings.Join(probes, " · "), strings.Join(tips, "；")
}

// probeTarget 说探针怎么探：HTTP 的路径和端口、TCP 或 gRPC 的端口，或者一条命令。
func probeTarget(p *corev1.Probe) string {
	switch {
	case p.HTTPGet != nil:
		return "GET " + p.HTTPGet.Path + ":" + p.HTTPGet.Port.String()
	case p.TCPSocket != nil:
		return "TCP " + p.TCPSocket.Port.String()
	case p.GRPC != nil:
		return "gRPC " + strconv.Itoa(int(p.GRPC.Port))
	case p.Exec != nil:
		return "exec " + strings.Join(p.Exec.Command, " ")
	default:
		return "—"
	}
}

// resLine 返回某资源的「请求 x / 上限 y」，缺哪个就只显示哪个。
func resLine(rr corev1.ResourceRequirements, name corev1.ResourceName) string {
	q, hasQ := rr.Requests[name]
	l, hasL := rr.Limits[name]
	switch {
	case hasQ && hasL:
		return i18n.T("请求 ") + q.String() + i18n.T(" / 上限 ") + l.String()
	case hasQ:
		return i18n.T("请求 ") + q.String()
	case hasL:
		return i18n.T("上限 ") + l.String()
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
func podConditions(p *pal, pod *corev1.Pod) {
	conds := append([]corev1.PodCondition(nil), pod.Status.Conditions...)
	sort.SliceStable(conds, func(i, j int) bool { return condRank[conds[i].Type] < condRank[conds[j].Type] })
	card(p, i18n.T("Pod 状态条件"), func() {
		if len(conds) == 0 {
			ui.Text(i18n.T("尚未上报 Pod 状态条件")).Style(style.FontSize(12), style.TextColor(p.mute))
		}
		for _, cond := range conds {
			condRow(p, *pod, cond)
		}
	})
}

func condRow(p *pal, pod corev1.Pod, cond corev1.PodCondition) {
	var col style.Color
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
	ui.Column().Style(style.Gap(2), style.Padding(3, 0)).Children(func() {
		ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
			dot(col)
			clip(ui.Text(string(cond.Type)).Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(p.ink))).Style(style.Width(168), style.NoShrink(true)).Tooltip(string(cond.Type))
			ui.Text(string(cond.Status)).Style(style.FontSize(12), style.FontFeatures("tnum"), style.TextColor(p.mute), style.Width(48), style.NoShrink(true))
			// 状况是什么时候翻的：悬停看完整时间。
			ui.Text(age).Style(style.FontSize(12), style.FontFeatures("tnum"), style.TextColor(p.ink2), style.Width(64), style.NoShrink(true)).Tooltip(exactTime(&cond.LastTransitionTime))
			if cond.Reason != "" {
				ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Overflow(style.ClipX)).Children(func() {
					tag(p, cond.Reason, col).Tooltip(cond.Reason)
				})
			}
		})
		if cond.Message != "" {
			ui.Text(cond.Message).Style(style.FontSize(11.5), style.TextColor(p.mute), style.MaxLines(1), style.Ellipsis("…"), style.Padding(0, 0, 0, 20)).Tooltip(cond.Message)
		}
	})
}

// podOwnership 是归属：谁创建的它（控制器）、标签和注解。
func (a *app) podOwnership(p *pal, pod *corev1.Pod) {
	c := ui.Current()
	if len(pod.OwnerReferences) == 0 && len(pod.Labels) == 0 && len(pod.Annotations) == 0 && pod.UID == "" && pod.ResourceVersion == "" {
		return
	}
	card(p, i18n.T("所属控制器与元数据"), func() {
		for _, ref := range pod.OwnerReferences {
			label := ref.Kind + " / " + ref.Name
			if ref.Kind == "ReplicaSet" || ref.Kind == "Deployment" {
				kvLink(p, i18n.T("控制器"), label, i18n.T("查看部署"), func() { a.openPage("/deployments") })
			} else {
				kvLine(p, i18n.T("控制器"), label)
			}
		}
		if pod.UID != "" {
			kvLine(p, "UID", string(pod.UID))
		}
		if pod.ResourceVersion != "" {
			kvLine(p, i18n.T("资源版本"), pod.ResourceVersion)
		}
		if manager := pod.Labels["app.kubernetes.io/managed-by"]; manager != "" {
			kvLine(p, i18n.T("管理工具"), manager)
		}
		if len(pod.Labels) > 0 {
			subhead(p, i18n.T("标签"))
			ui.Row().Style(style.Wrap(true), style.Gap(6)).Children(func() {
				for _, k := range sortedKeys(pod.Labels) {
					v := pod.Labels[k]
					pair := k + "=" + v
					// Shrink(1)：ButtonBase 默认 Shrink(0)，超长芯片不能收缩会整块顶出卡片；
					// 配合 SingleLine 的键值，放不下就按内容比例省略。
					chip := ui.ButtonBase().Style(style.Direction(style.Horizontal), style.Shrink(1), style.Gap(4), style.Padding(3, 8), style.Radius(6), style.Background(p.paper2), style.BorderWidth(1), style.BorderColor(p.hair), style.Align(style.Center)).Tooltip(i18n.T("点击复制 ") + pair).OnClick(func() {
						defer refreshView()
						c.WriteClipboard(pair)
						a.notice = i18n.T("已复制 ") + pair
					})
					chip.Style(style.Hover(style.BorderColor(p.mute)))
					chip.Children(func() {
						// SingleLine 而不是 NoWrap：超长的键或值要能省略，
						// NoWrap 的最低宽度是整行，放不下会把整块芯片顶出卡片。
						ui.Text(k).Style(style.FontSize(11.5), style.TextColor(p.mute), style.SingleLine(true))
						ui.Text("=").Style(style.FontSize(11), style.TextColor(p.mute.Alpha(.6)), style.NoWrap(true))
						ui.Text(v).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(p.ink), style.SingleLine(true))
					})
				}
			})
		}
		if len(pod.Annotations) > 0 {
			subhead(p, i18n.T("注解"))
			for _, k := range sortedKeys(pod.Annotations) {
				value := pod.Annotations[k]
				if k == "kubectl.kubernetes.io/last-applied-configuration" {
					value = i18n.T("完整配置见 YAML")
				}
				kvLine(p, k, value)
			}
		}
	})
}

// kvLink 是可点击跳转的一行键值。
func kvLink(p *pal, k, v, tip string, onClick func()) {
	ui.Row().Style(style.Gap(12), style.Padding(2, 0), style.Align(style.Center)).Children(func() {
		ui.Text(k).Style(style.FontSize(12), style.TextColor(p.mute), style.Width(style.Percent(42)), style.MaxWidth(230), style.NoShrink(true), style.MaxLines(1), style.Ellipsis("…")).Tooltip(k)
		b := ui.ButtonBase().Style(style.Direction(style.Horizontal), style.Gap(4), style.Align(style.Center), style.Radius(4), style.Padding(1, 5), style.Margin(-1, -5), style.Grow(1), style.MinWidth(0), style.Justify(style.Start)).
			Tooltip(tip).OnClick(change(onClick))
		col := p.ink
		b.Style(style.Hover(style.Background(p.hover), style.TextColor(p.accent)))
		b.Children(func() {
			// 同 factLink：SingleLine 才能把长名字缩进按钮里，MaxLines 的最低宽度是
			// 最长单词，放不下会把箭头顶到卡片外。
			ui.Text(orDash(v)).Style(style.FontSize(12), style.FontFeatures("tnum"), style.TextColor(col), style.SingleLine(true))
			ui.Text("↗").Style(style.FontSize(10), style.TextColor(p.mute), style.NoWrap(true))
		})
	})
}

// sortedKeys 让 map 的展示顺序稳定：界面每帧重建，乱序会闪。
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// kvLine 是一行「键：值」，值太长省略、悬停看全文。
// 键列占卡片内容宽的四成多、最宽 230：卡片并排变窄时键值都还放得下。
func kvLine(p *pal, k, v string) {
	kvLineWithTip(p, k, v, k)
}

func kvLineWithTip(p *pal, k, v, tip string) {
	ui.Row().Style(style.Gap(12), style.Padding(2, 0), style.Align(style.Baseline)).Children(func() {
		ui.Text(k).Style(style.FontSize(12), style.TextColor(p.mute), style.Width(style.Percent(42)), style.MaxWidth(230), style.NoShrink(true), style.MaxLines(1), style.Ellipsis("…")).Tooltip(tip)
		ui.Text(orDash(v)).Style(style.FontSize(12), style.FontFeatures("tnum"), style.TextColor(p.ink), style.Grow(1), style.MinWidth(0), style.MaxLines(1), style.Ellipsis("…")).Tooltip(v)
	})
}

// podConfig 是卷与配置：挂了哪些卷、挂在哪个容器的什么路径，环境变量引用了哪些
// ConfigMap 和 Secret。只列来源名，不展示环境变量的值——那里面常有密钥。
func (a *app) podConfig(p *pal, pod *corev1.Pod) {
	var vols []corev1.Volume
	for _, v := range pod.Spec.Volumes {
		if !isServiceAccountToken(v) {
			vols = append(vols, v)
		}
	}
	envs := envRefs(*pod)
	if len(vols) == 0 && len(envs) == 0 {
		return
	}
	card(p, i18n.T("卷与配置"), func() {
		for _, v := range vols {
			src := volumeSource(v)
			mounts := strings.Join(volumeMounts(*pod, v.Name), "  ")
			if v.ConfigMap != nil || v.Secret != nil {
				kindIdx, query := 0, ""
				if v.ConfigMap != nil {
					query = v.ConfigMap.Name
				} else {
					kindIdx, query = 1, v.Secret.SecretName
				}
				kvLink(p, src, mounts, i18n.T("前往配置页查看 ")+query, func() {
					a.openPage("/config")
					a.loadBrowser("/config", catalogPages["/config"].kinds[kindIdx], pod.Namespace, query)
				})
			} else {
				kvLine(p, src, mounts)
			}
		}
		if len(envs) > 0 {
			kvLine(p, i18n.T("环境变量引用"), strings.Join(envs, " · "))
		}
	})
}

// volumeSource 说出一个卷是什么、来源叫什么，比如「ConfigMap app-config」
// 「持久卷申领 data-db-0」；没有外部来源的（临时目录这类）就用卷名。
func volumeSource(v corev1.Volume) string {
	k, n := i18n.T("卷"), v.Name
	switch {
	case v.ConfigMap != nil:
		k, n = "ConfigMap", v.ConfigMap.Name
	case v.Secret != nil:
		k, n = "Secret", v.Secret.SecretName
	case v.PersistentVolumeClaim != nil:
		k, n = i18n.T("持久卷申领（PVC）"), v.PersistentVolumeClaim.ClaimName
	case v.HostPath != nil:
		k, n = i18n.T("主机路径"), v.HostPath.Path
	case v.EmptyDir != nil:
		k = i18n.T("临时目录")
	case v.Projected != nil:
		k = i18n.T("投影卷")
	case v.NFS != nil:
		k, n = "NFS", v.NFS.Server+":"+v.NFS.Path
	case v.CSI != nil:
		k, n = "CSI", v.CSI.Driver
	case v.Ephemeral != nil:
		k = i18n.T("临时卷")
	}
	return k + " " + n
}

// volumeMounts 列出一个卷挂在哪些容器的什么路径，写成「容器:路径」。
func volumeMounts(pod corev1.Pod, name string) []string {
	var out []string
	for _, cs := range podContainers(pod) {
		for _, m := range cs.VolumeMounts {
			if m.Name == name {
				out = append(out, cs.Name+":"+m.MountPath)
			}
		}
	}
	return out
}

// isServiceAccountToken 认出 kubelet 给每个 Pod 自动挂的服务账号令牌卷，展示时略过。
func isServiceAccountToken(v corev1.Volume) bool {
	if v.Projected == nil || len(v.Projected.Sources) == 0 {
		return false
	}
	for _, s := range v.Projected.Sources {
		if s.ServiceAccountToken == nil {
			return false
		}
	}
	return true
}

// envRefs 列出环境变量引用的 ConfigMap 和 Secret（去重、排序）。
func envRefs(pod corev1.Pod) []string {
	seen := map[string]struct{}{}
	for _, cs := range podContainers(pod) {
		for _, e := range cs.Env {
			if e.ValueFrom == nil { // 直接写值的变量不引用任何来源
				continue
			}
			if r := e.ValueFrom.ConfigMapKeyRef; r != nil {
				seen["ConfigMap "+r.Name] = struct{}{}
			}
			if r := e.ValueFrom.SecretKeyRef; r != nil {
				seen["Secret "+r.Name] = struct{}{}
			}
		}
		for _, e := range cs.EnvFrom {
			if r := e.ConfigMapRef; r != nil {
				seen["ConfigMap "+r.Name] = struct{}{}
			}
			if r := e.SecretRef; r != nil {
				seen["Secret "+r.Name] = struct{}{}
			}
		}
	}
	return sortedKeys(seen)
}

// podContainers 是业务容器和 init 容器。
func podContainers(pod corev1.Pod) []corev1.Container {
	return append(append([]corev1.Container{}, pod.Spec.Containers...), pod.Spec.InitContainers...)
}

// podScheduling 是调度与运行时参数：平时不看，排查调度问题才需要。
func podScheduling(p *pal, pod *corev1.Pod) {
	s := pod.Spec
	prio := ""
	if s.PriorityClassName != "" {
		prio = s.PriorityClassName
	} else if s.Priority != nil {
		prio = strconv.Itoa(int(*s.Priority))
	}
	grace := ""
	if s.TerminationGracePeriodSeconds != nil {
		grace = strconv.FormatInt(*s.TerminationGracePeriodSeconds, 10) + i18n.T(" 秒")
	}
	card(p, i18n.T("调度"), func() {
		ui.Column().Style(style.Gap(12)).Children(func() {
			factRow(func() {
				fact(p, i18n.T("调度器"), s.SchedulerName, p.ink)
				fact(p, i18n.T("优先级"), prio, p.ink)
				fact(p, i18n.T("DNS 策略"), string(s.DNSPolicy), p.ink)
				fact(p, i18n.T("终止宽限期"), grace, p.ink)
			})
			if s.RuntimeClassName != nil {
				kvLine(p, i18n.T("运行时类"), *s.RuntimeClassName)
			}
			var hosts []string
			if s.HostNetwork {
				hosts = append(hosts, i18n.T("网络"))
			}
			if s.HostPID {
				hosts = append(hosts, "PID")
			}
			if s.HostIPC {
				hosts = append(hosts, "IPC")
			}
			if len(hosts) > 0 {
				kvLine(p, i18n.T("与宿主机共享的命名空间"), strings.Join(hosts, " / "))
			}
			for _, k := range sortedKeys(s.NodeSelector) {
				kvLine(p, i18n.T("节点标签要求 ")+k, s.NodeSelector[k])
			}
			for _, t := range s.Tolerations {
				kvLineWithTip(p, i18n.T("节点污点容忍规则"), tolerationText(t), tolerationHint(t))
			}
		})
	})
}

// 悬停时说明这条规则对调度或驱逐的影响，值列保留可复制的原始污点信息。
func tolerationHint(t corev1.Toleration) string {
	switch t.Effect {
	case corev1.TaintEffectNoSchedule:
		return i18n.T("匹配该污点时，调度器不会因这条污点拒绝调度此 Pod。")
	case corev1.TaintEffectPreferNoSchedule:
		return i18n.T("匹配该污点时，调度器不会因这条污点降低该节点的优先级。")
	case corev1.TaintEffectNoExecute:
		if t.TolerationSeconds == nil {
			return i18n.T("节点出现匹配的污点后，Pod 不会因这条污点被驱逐。")
		}
		if *t.TolerationSeconds > 0 {
			return fmt.Sprintf(i18n.T("节点出现匹配的污点后，若污点持续存在，Pod 将在 %d 秒后被驱逐。"), *t.TolerationSeconds)
		}
		return i18n.T("节点出现匹配的污点后，Pod 将立即被驱逐。")
	default:
		return i18n.T("此规则匹配所有污点效果，包括调度限制和驱逐。")
	}
}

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
	if t.Effect == corev1.TaintEffectNoExecute && t.TolerationSeconds != nil {
		s += fmt.Sprintf(i18n.T("（容忍 %d 秒）"), max(0, *t.TolerationSeconds))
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

const diagnosticInset = 20

// panelNote 是面板里只有一句话可说的时候：居中的一行字。
// Grow(1) 而不是 Fill()：Fill 的基准高度是整个父容器，会把上面的滚动区压扁，
// 切页签时整页上跳；Grow 按内容算，多余的空白照吃。
func panelNote(p *pal, s string, col style.Color) {
	ui.Column().Style(style.Width(style.Fill), style.Grow(1)).Children(func() {
		ui.Text(s).Style(style.FontSize(12.5), style.TextColor(col), style.Padding(40, 0), style.TextAlign(style.Center), style.Width(style.Fill))
	})
}

// filteredLogs 是要显示的日志行，默认最新的在前，可切换为正序（便于阅读堆栈）。
func (a *app) filteredLogs(text string) []string {
	return filterLogLines(text, a.logSearch, a.logLevel, a.logChronological)
}

func filterLogLines(text, search string, level int, chronological bool) []string {
	q := strings.ToLower(search)
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if !chronological {
		slices.Reverse(lines)
	}
	out := lines[:0]
	for _, ln := range lines {
		if level == 1 && !isWarnLine(ln) {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(ln), q) {
			continue
		}
		out = append(out, ln)
	}
	return out
}

const allLogContainers = "全部容器"

func (a *app) logPanel(p *pal, ns, podName string) {
	c := ui.Current()
	containers := logContainers(a.resources.podByKey(ns + "/" + podName))
	options := containers
	if len(containers) > 1 {
		options = append([]string{allLogContainers}, containers...)
	}
	if len(options) > 0 && !slices.Contains(options, a.logContainer) {
		a.logContainer = options[0]
		a.logCache = podDetailCache{}
	}
	aggregated := a.logContainer == allLogContainers && len(containers) > 1
	source := a.logSource(ns, podName, containers, aggregated)
	query := ui.NewSignal(a.logSearch)
	level := ui.NewSignal(a.logLevel)
	chronological := ui.NewSignal(a.logChronological)
	lines := ui.NewMemoFunc(func() []string {
		text := source.Get().text
		if text == "" {
			return nil
		}
		return filterLogLines(text, query.Get(), level.Get(), chronological.Get())
	}, slices.Equal[[]string])
	ui.Row().Style(style.Gap(10), style.Padding(10, diagnosticInset, 10, diagnosticInset), style.BorderColor(p.hair2), style.Align(style.Center), style.NoShrink(true), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		if len(options) > 1 {
			selected := a.logContainer
			dropDown(p, &selected, options, i18n.T("日志容器")).OnChange(func() {
				defer refreshView()
				a.logContainer = selected
				a.logCache = podDetailCache{}
			})
		}
		signalSearchField(p, query, i18n.T("搜索日志"), i18n.T("搜索日志")).OnChange(func() { a.logSearch = query.Peek() })
		signalSegments(p, level, i18n.T("全部"), i18n.T("仅警告/错误")).Label(i18n.T("日志级别")).OnChange(func() { a.logLevel = level.Peek() })
		ui.Box().Style(style.Grow(1), style.MinWidth(0))
		ui.Dynamic(func() {
			orderLabel := i18n.T("最新在前")
			if chronological.Get() {
				orderLabel = i18n.T("最早在前")
			}
			btn(p, orderLabel).Tooltip(i18n.T("切换日志排序")).OnClick(func() {
				a.logChronological = !chronological.Peek()
				chronological.Set(a.logChronological)
			})
		})
		btn(p, i18n.T("复制")).Disabled(func() bool { return len(lines.Get()) == 0 }).Tooltip(i18n.T("复制当前显示的日志")).OnClick(func() {
			current := lines.Peek()
			c.WriteClipboard(formatLogsForCopy(current, aggregated))
			c.Toast(fmt.Sprintf(i18n.T("已复制 %d 行日志"), len(current)))
		})
	})
	ui.DynamicOn(func() string { return source.Get().message }, func(msg string) {
		if msg != "" {
			panelNote(p, msg, p.signal)
		}
	})
	ui.Show(func() bool { return source.Get().text != "" }, func() {
		logRows(p, &a.logState, lines, query, chronological, aggregated)
	}, func() {
		ui.Show(func() bool { return source.Get().message == "" }, func() { panelNote(p, i18n.T("（无日志输出）"), p.mute) })
	})
}

// splitLogContainer 在「全部容器」汇总模式下拆出每行的容器名与原始日志正文。
func splitLogContainer(ln string, aggregated bool) (container, body string) {
	if !aggregated {
		return "", ln
	}
	if c, rest, ok := strings.Cut(ln, "\t"); ok {
		return c, rest
	}
	return "", ln
}

// formatLogsForCopy 把日志行整理为便于粘贴的纯文本；汇总模式下加 [容器名] 前缀。
func formatLogsForCopy(lines []string, aggregated bool) string {
	if !aggregated {
		return strings.Join(lines, "\n")
	}
	out := make([]string, len(lines))
	for i, ln := range lines {
		container, body := splitLogContainer(ln, true)
		if container != "" {
			out[i] = "[" + container + "] " + body
		} else {
			out[i] = body
		}
	}
	return strings.Join(out, "\n")
}

// containerBadgeColor 为汇总日志里的容器名分配稳定且克制的区分色。
func containerBadgeColor(p *pal, name string) style.Color {
	palette := []style.Color{p.accent, p.good, p.warn, style.Hex("#a78bfa")}
	if !p.dark {
		palette[3] = style.Hex("#7c3aed")
	}
	var h uint32 = 2166136261
	for i := 0; i < len(name); i++ {
		h ^= uint32(name[i])
		h *= 16777619
	}
	return palette[int(h)%len(palette)]
}

// isWarnLine 判断一行日志是否为 WARN/ERROR/FATAL 级别（兼容前缀容器名与常见 logfmt）。
func isWarnLine(ln string) bool {
	if _, rest, ok := strings.Cut(ln, "\t"); ok {
		ln = rest
	}
	_, level, msg := parseLogLine(ln)
	switch strings.ToUpper(level) {
	case "WARN", "WARNING", "ERROR", "FATAL":
		return true
	}
	lower := strings.ToLower(msg)
	for _, pat := range []string{"level=warn", "level=warning", "level=error", "level=fatal", `"level":"warn"`, `"level":"error"`, `"level":"fatal"`} {
		if strings.Contains(lower, pat) {
			return true
		}
	}
	return false
}

// logLine 是一行日志：时间淡掉，级别着色，汇总模式下左侧带容器来源列，正文支持搜索高亮。
func logLine(p *pal, ln, query string, showTS, aggregated bool) {
	container, body := splitLogContainer(ln, aggregated)
	ts, level, msg := parseLogLine(body)
	tagCol := p.mute
	textCol := p.ink2
	switch strings.ToUpper(level) {
	case "ERROR", "FATAL":
		tagCol, textCol = p.signal, p.signal
	case "WARN", "WARNING":
		tagCol, textCol = p.warn, p.warn
	}
	ui.Row().Style(style.Gap(12), style.Padding(5, 4), style.BorderColor(p.hair2), style.Align(style.Baseline), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		if aggregated {
			col := containerBadgeColor(p, container)
			clip(ui.Text(container).Style(style.Font(codeFont), style.FontSize(11), style.FontWeight(600), style.TextColor(col))).
				Style(style.Width(116), style.NoShrink(true)).Tooltip(container)
		}
		if showTS {
			ui.Text(ts).Style(style.Font(codeFont), style.FontSize(11.5), style.FontFeatures("tnum"), style.TextColor(p.mute), style.Width(112), style.NoShrink(true))
		}
		if level != "" {
			ui.Text(level).Style(style.Font(codeFont), style.FontSize(11.5), style.FontWeight(700), style.TextColor(tagCol), style.Width(52), style.NoShrink(true))
		}
		ui.Spans(highlightSpans(msg, query, textCol, p.accent)).
			Style(style.Font(codeFont), style.FontSize(11.5), style.LineHeight(1.5), style.TextColor(textCol), style.Grow(1), style.Shrink(1), style.MinWidth(0))
	})
}

// highlightSpans 把 s 按关键词（不区分大小写）切开，命中部分用 hi 着色加粗。
func highlightSpans(s, query string, base, hi style.Color) []ui.Span {
	if query == "" {
		return []ui.Span{{Text: s, Style: style.TextColor(base)}}
	}
	lower, q := strings.ToLower(s), strings.ToLower(query)
	spans := []ui.Span{}
	for start := 0; start <= len(s); {
		i := strings.Index(lower[start:], q)
		if i < 0 {
			return append(spans, ui.Span{Text: s[start:], Style: style.TextColor(base)})
		}
		i += start
		if i > start {
			spans = append(spans, ui.Span{Text: s[start:i], Style: style.TextColor(base)})
		}
		spans = append(spans, ui.Span{Text: s[i : i+len(q)], Style: style.Of(style.TextColor(hi), style.FontWeight(700))})
		start = i + len(q)
	}
	return spans
}

// isKnownLogLevel 识别标准日志级别词，避免把 logfmt 里的 time="..." 误切进级别列。
func isKnownLogLevel(s string) bool {
	switch strings.ToUpper(s) {
	case "TRACE", "DEBUG", "INFO", "WARN", "WARNING", "ERROR", "FATAL":
		return true
	}
	return false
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
	if sp := strings.IndexByte(rest, ' '); sp > 0 && isKnownLogLevel(rest[:sp]) {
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
		action := "读取日志"
		if cache == &a.yamlCache {
			action = "查看 YAML"
		}
		target, _, _ := strings.Cut(key, "#")
		a.recordAudit(target, action, cache.err)
		if cache.err != nil {
			msg := i18n.T("读取 Pod 日志失败")
			if cache == &a.yamlCache {
				msg = i18n.T("读取 Pod YAML 失败")
			}
			a.desktop("/pods", msg, levelWarning)
		}
		cache.key = key
	}
	return cache.text, cache.err
}

// readContainerLogs 拉取单个容器的最近 500 行日志。
func readContainerLogs(ctx context.Context, client k8s.ClusterClient, ns, name, container string, timestamps bool) (string, error) {
	tail := int64(500)
	rc, err := client.PodLogs(ctx, ns, name, k8s.PodLogsOptions{
		Container:  container,
		TailLines:  &tail,
		Timestamps: timestamps,
	})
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
			if e != io.EOF {
				return "", e
			}
			break
		}
	}
	return buf.String(), nil
}

// parseMergedLogTimestamp 提取 k8s RFC3339Nano 时间戳（或演示数据的 [HH:MM:SS.mmm]），
// 返回排序用时间与展示文本。
func parseMergedLogTimestamp(line string) (t time.Time, hasTime bool, display string) {
	if sp := strings.IndexByte(line, ' '); sp > 18 {
		if parsed, err := time.Parse(time.RFC3339Nano, line[:sp]); err == nil {
			rest := strings.TrimSpace(line[sp+1:])
			if strings.HasPrefix(rest, "[") {
				return parsed, true, rest
			}
			return parsed, true, "[" + parsed.Local().Format("15:04:05.000") + "] " + rest
		}
	}
	if ts, _, _ := parseLogLine(line); len(ts) >= 10 && ts[0] == '[' && ts[len(ts)-1] == ']' {
		inner := ts[1 : len(ts)-1]
		for _, layout := range []string{"15:04:05.000", "15:04:05"} {
			if parsed, err := time.Parse(layout, inner); err == nil {
				return parsed, true, line
			}
		}
	}
	return time.Time{}, false, line
}

// podAllLogs 并发拉取 Pod 所有容器的日志，按时间戳合并排序并在每行附加来源容器名。
// 若部分容器尚未启动导致读取失败，只要仍有其他容器成功就展示已拉到的日志。
func podAllLogs(ctx context.Context, client k8s.ClusterClient, ns, name string, containers []string) (string, error) {
	type fetchResult struct {
		container string
		text      string
		err       error
	}
	results := make([]fetchResult, len(containers))
	var wg sync.WaitGroup
	for i, ct := range containers {
		wg.Add(1)
		go func(idx int, container string) {
			defer wg.Done()
			text, err := readContainerLogs(ctx, client, ns, name, container, true)
			results[idx] = fetchResult{container: container, text: text, err: err}
		}(i, ct)
	}
	wg.Wait()

	type mergedLine struct {
		container string
		text      string
		at        time.Time
		hasTime   bool
		order     int
	}
	var merged []mergedLine
	var firstErr error
	succeeded := 0
	seq := 0
	for _, res := range results {
		if res.err != nil {
			if firstErr == nil {
				firstErr = res.err
			}
			continue
		}
		succeeded++
		for _, raw := range strings.Split(strings.TrimRight(res.text, "\n"), "\n") {
			if raw == "" {
				continue
			}
			at, hasTime, display := parseMergedLogTimestamp(raw)
			merged = append(merged, mergedLine{
				container: res.container,
				text:      display,
				at:        at,
				hasTime:   hasTime,
				order:     seq,
			})
			seq++
		}
	}
	if succeeded == 0 && firstErr != nil {
		return "", firstErr
	}
	sort.SliceStable(merged, func(i, j int) bool {
		if merged[i].hasTime != merged[j].hasTime {
			return merged[i].hasTime
		}
		if merged[i].hasTime && !merged[i].at.Equal(merged[j].at) {
			return merged[i].at.Before(merged[j].at)
		}
		return merged[i].order < merged[j].order
	})
	var sb strings.Builder
	for i, item := range merged {
		if i > 0 {
			sb.WriteByte('\n')
		}
		sb.WriteString(item.container)
		sb.WriteByte('\t')
		sb.WriteString(item.text)
	}
	return sb.String(), nil
}

// yamlSpans 把一行 YAML 拆成带颜色的 span：键名蓝色，带内容块的键加粗；冒号和
// 列表横线淡化；引号字符串绿，数字和 k8s 用量（100m、128Mi）橙，布尔和空值红，
// 注释淡掉；其余是正文的颜色。
func yamlSpans(line string, p *pal) []ui.Span {
	spans := make([]ui.Span, 0, 4)
	yamlTokens(line, p, func(text string, col style.Color, weight style.Weight) {
		span := ui.Span{Text: text}
		if col.A != 0 {
			span.Style = style.TextColor(col)
		}
		if weight != 0 {
			span.Style = style.Of(span.Style, style.FontWeight(weight))
		}
		spans = append(spans, span)
	})
	return spans
}

// 只读视图和编辑器共享分词，编辑器直接使用颜色和字重，省去样式构建与反向解析。
func yamlTokens(line string, p *pal, emit func(string, style.Color, style.Weight)) {
	lead := len(line) - len(strings.TrimLeft(line, " \t"))
	if lead > 0 {
		emit(line[:lead], style.Color{}, 0)
	}
	body, tail := line[lead:], ""
	if ci := yamlCommentAt(body); ci >= 0 {
		body, tail = body[:ci], body[ci:]
	}
	// 行尾空格并入尾部的注释，值里不留空格。
	if n := len(body) - len(strings.TrimRight(body, " \t")); n > 0 {
		tail, body = line[lead+len(body)-n:], body[:len(body)-n]
	}
	// 列表项「- 」：空格跟着横线走。
	if d := yamlDash(body); d > 0 {
		emit(body[:d], p.mute, 0)
		body = body[d:]
	}
	// 键值：第一个引号外的「键:」之前为键；冒号和它后面的空格淡化，不染色到值。
	if colon := yamlColon(body); colon >= 0 {
		val := strings.TrimLeft(body[colon+1:], " ")
		weight := 500
		if val == "" || isYAMLBlock(val) {
			weight = 600 // 值空着：内容块跟在下面
		}
		emit(body[:colon], p.key, style.Weight(weight))
		emit(body[colon:len(body)-len(val)], p.mute, 0)
		body = val
	}
	if body != "" {
		emit(body, yamlValueColor(body, p), 0)
	}
	if tail != "" {
		emit(tail, p.mute, 0)
	}
}

// yamlCommentAt 返回注释起点：引号外、行首或空白后面的 #；没有返回 -1。
func yamlCommentAt(s string) int {
	var inSingle, inDouble bool
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\'':
			inSingle = !inSingle && !inDouble
		case '"':
			inDouble = !inDouble && !inSingle
		case '#':
			if !inSingle && !inDouble && (i == 0 || s[i-1] == ' ' || s[i-1] == '\t') {
				return i
			}
		}
	}
	return -1
}

// yamlColon 返回键值分隔符「:」的位置：引号外、后面是空格或行尾；没有返回 -1。
func yamlColon(s string) int {
	var inSingle, inDouble bool
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\'':
			inSingle = !inSingle && !inDouble
		case '"':
			inDouble = !inDouble && !inSingle
		case ':':
			if !inSingle && !inDouble && (i+1 == len(s) || s[i+1] == ' ') {
				return i
			}
		}
	}
	return -1
}

// yamlDash 返回列表标记的长度：「-」连同后面的空格；不是列表项返回 0。
func yamlDash(s string) int {
	if !strings.HasPrefix(s, "-") || len(s) > 1 && s[1] != ' ' && s[1] != '\t' {
		return 0
	}
	return len(s) - len(strings.TrimLeft(s[1:], " \t"))
}

// yamlValueColor 给一个标量值着色：引号字符串绿，数字和 k8s 用量橙，布尔和空值红，
// 块标量记号（| >）淡化，其余不着。
func yamlValueColor(v string, p *pal) style.Color {
	switch {
	case yamlQuoted(v):
		return p.good
	case strings.EqualFold(v, "true"), strings.EqualFold(v, "false"), strings.EqualFold(v, "null"), v == "~":
		return p.signal
	case isYAMLNumber(v):
		return p.warn
	case isYAMLBlock(v):
		return p.mute
	}
	return style.Color{}
}

func yamlQuoted(v string) bool {
	return len(v) > 1 && (strings.HasPrefix(v, `"`) && strings.HasSuffix(v, `"`) ||
		strings.HasPrefix(v, "'") && strings.HasSuffix(v, "'"))
}

// isYAMLBlock 判断值是否是块标量记号：| 或 >，后面可以带缩进、换行的修饰符。
func isYAMLBlock(v string) bool {
	return strings.HasPrefix(v, "|") || strings.HasPrefix(v, ">")
}

// isYAMLNumber 判断标量是否是数字：十进制整数或浮点，或者 k8s 用量写法（100m、128Mi、1.5Gi）。
func isYAMLNumber(s string) bool {
	if s == "" {
		return false
	}
	if c := s[0]; c != '.' && c != '+' && c != '-' && (c < '0' || c > '9') {
		return false
	}
	if _, err := strconv.ParseFloat(s, 64); err == nil {
		return true
	}
	// 用量：数字后面带一个单位。
	digits := 0
	for digits < len(s) && (s[digits] >= '0' && s[digits] <= '9' || s[digits] == '.') {
		digits++
	}
	return strings.Contains(" m k M G T P E Ki Mi Gi Ti Pi Ei", " "+s[digits:])
}

// yamlLine 是 YAML 的一行，加上它在缩进结构里的位置。
type yamlLine struct {
	text   string
	indent int    // 行首空格数
	block  int    // 内容块到这一行为止（不含）；没有内容时就是下一行
	list   bool   // 列表项：以「- 」开头
	key    string // 键名；列表项和没有键的行留空
	scalar bool   // 值是块标量（| >）：内容块是纯文本
	plain  bool   // 空行或注释：不参与结构
	// verbatim 为 true 时整行都是块标量的正文，不再按 YAML 着色和分块。
	verbatim bool
}

// yamlTree 按缩进把 YAML 文本排成嵌套的内容块：每一行记下它的内容到哪一行为止。
func yamlTree(y string) []yamlLine {
	raw := strings.Split(strings.TrimRight(y, "\n"), "\n")
	ls := make([]yamlLine, len(raw))
	var open []int // 内容块还没结束的行，最里面的在最后
	for i, ln := range raw {
		l := yamlLine{text: ln, block: i + 1, indent: len(ln) - len(strings.TrimLeft(ln, " \t"))}
		if body := strings.TrimSpace(ln); body != "" && body != "---" && body != "..." && body[0] != '#' {
			val := body
			if d := yamlDash(body); d > 0 {
				l.list, val = true, body[d:]
			}
			if ci := yamlCommentAt(val); ci >= 0 {
				val = strings.TrimSpace(val[:ci])
			}
			if colon := yamlColon(val); colon >= 0 && !l.list {
				l.key, val = val[:colon], strings.TrimLeft(val[colon+1:], " ")
			}
			l.scalar = isYAMLBlock(val)
		} else {
			l.plain = true
		}
		// 空行和注释不打断内容块，只是跟着所在的那一块走。
		if !l.plain {
			for len(open) > 0 && !yamlHolds(&ls[open[len(open)-1]], &l) {
				ls[open[len(open)-1]].block = i
				open = open[:len(open)-1]
			}
		}
		if n := len(open); n > 0 {
			// 块标量里的行都是正文。
			l.verbatim = ls[open[n-1]].scalar || ls[open[n-1]].verbatim
		}
		if !l.plain {
			open = append(open, i)
		}
		ls[i] = l
	}
	for _, j := range open {
		ls[j].block = len(ls)
	}
	return ls
}

// yamlHolds 判断 child 是否落在 parent 的内容块里：缩进更深的行，或者和键齐行的
// 序列项（kubectl 的输出里「- 」不额外缩进）。
func yamlHolds(parent, child *yamlLine) bool {
	return child.indent > parent.indent || !parent.list && child.indent == parent.indent && child.list
}

const (
	yamlFoldDuration = 550 * time.Millisecond
	yamlGutter       = 18 // 折叠箭头那一列的宽度；叶子行留空，保证正文左对齐
	yamlFoldMin      = 2  // 内容至少这么多行才给折叠箭头
)

// yamlLineNumWidth 按总行数计算行号列宽，避免多位数被裁切。
func yamlLineNumWidth(total int) float32 {
	digits := max(2, len(strconv.Itoa(total)))
	return float32(digits*7 + 10)
}

// yamlView 渲染 YAML：等宽字体，可以选中复制。左侧是不可选中的行号与折叠槽：
// 已展开的折叠箭头平时隐藏，悬停当前行或键盘聚焦时显现；已收起节点常驻显示，
// 并带可点击的「⋯ N 行」胶囊。query 非空时是搜索结果，全部平铺、不显示行号和折叠。
func (a *app) yamlView(p *pal, y, query string) {
	ls := yamlTree(y)
	query = strings.ToLower(strings.TrimSpace(query))
	numW := float32(0)
	if query == "" {
		numW = yamlLineNumWidth(len(ls))
	}
	scrollKey := "pod/yaml"
	if a.browser != nil {
		scrollKey = "catalog/yaml"
	}
	if query != "" {
		scrollKey += "/search"
	}
	a.pageScroll(scrollKey).Style(style.Overflow(style.ScrollBoth), style.Grow(1), style.MinHeight(0), style.MinWidth(0), style.Padding(8, diagnosticInset, 16, diagnosticInset)).Selectable().Children(func() {
		// 折叠箭头是一组：Tab 进出一次，上下键在箭头之间移动；MinWidthPercent(100) 让行悬停高亮横贯整页。
		ui.Column().Style(style.MinWidth(style.Percent(100))).FocusGroup(ui.Vertical).Children(func() { a.yamlNodes(p, ls, "", 0, len(ls), query, numW) })
	})
}

// yamlNodes 渲染 lo 到 hi 之间的行；path 是它们所在节点的路径。
func (a *app) yamlNodes(p *pal, ls []yamlLine, path string, lo, hi int, query string, numW float32) {
	seq := 0 // 没有键名的行（列表项等）在路径里用序号
	for i := lo; i < hi; i = ls[i].block {
		name := ls[i].key
		if name == "" {
			name = strconv.Itoa(seq)
			seq++
		}
		a.yamlRow(p, ls, i, path+"/"+name, query, numW)
	}
}

// yamlRow 渲染一行：左侧是行号与折叠槽（展开态悬停显示、收起态常驻），右侧是正文；
// 整行悬停有极淡高亮，把左侧折叠槽与深缩进键连成一条视觉线。
func (a *app) yamlRow(p *pal, ls []yamlLine, i int, path string, query string, numW float32) {
	ln, end := ls[i], ls[i].block
	// 只有搜索之外的、内容够多的块才给箭头：搜索结果不成结构，一两行的块折叠了也省不了什么。
	branch := query == "" && end-i-1 >= yamlFoldMin
	var expanded *ui.Signal[bool]
	var motion *ui.Animated
	if branch {
		open := a.yamlOpen(path)
		expanded = ui.NewSignal(*open)
		ui.Watch(expanded.Get, func(on, _ bool) {
			if *open != on {
				*open = on
				bump(a.mainView.folds)
			}
		})
		motion = ui.AnimateTo(func() float32 { return fraction(expanded.Get()) }, ui.Animation{Duration: yamlFoldDuration, Ease: ui.EaseInOut})
	}

	row := ui.Row().Style(style.Align(style.Stretch), style.Radius(4))
	rowHover := hoverSignal(row)
	row.Style(style.Hover(style.Background(p.hover.Alpha(.6))))
	row.Children(func() {
		if numW > 0 {
			numCol := func() style.Color {
				if rowHover.Get() || branch && !expanded.Get() {
					return p.mute
				}
				return p.mute.Alpha(.45)
			}
			ui.Text(strconv.Itoa(i+1)).Style(style.Font(codeFont), style.FontSize(10.5), style.LineHeight(1.65), style.FontFeatures("tnum"), style.TextColor(numCol), style.Width(numW), style.Padding(0, 6, 0, 2), style.TextAlign(style.End), style.NoShrink(true)).Unselectable()
		}
		gutter := ui.Row().Style(style.Width(yamlGutter), style.NoShrink(true), style.Align(style.Stretch), style.Justify(style.Center))
		if numW > 0 {
			gutter.Style(style.Margin(0, 10, 0, 0), style.Padding(0, 3, 0, 0), style.BorderWidth(0, 1, 0, 0), style.BorderColor(p.hair2))
		}
		gutter.Children(func() {
			if !branch {
				return
			}

			tr := ui.CollapsibleBase(expanded).Trigger.Style(style.Grow(1), style.Radius(4), style.Align(style.Center), style.Justify(style.Center)).Label(strings.TrimSpace(ln.text))
			tr.OnShortcut(0, ui.KeyLeft, func() { expanded.Set(false) }).OnShortcut(0, ui.KeyRight, func() { expanded.Set(true) })
			tr.Style(style.Hover(style.Background(p.hair2))).Children(func() {
				ui.Dynamic(func() {
					progress := motion.Get()
					show := progress < 1 || !expanded.Get() || rowHover.Get() || tr.Focused()
					col := p.mute.Alpha(0)
					switch {
					case !expanded.Get():
						col = p.accent
					case tr.Focused():
						col = p.ink
					case rowHover.Get():
						col = p.mute.Alpha(.85)
					default:
						col = p.accent.Alpha(1 - progress)
					}
					if show {
						// 收起时指向右，随展开进度转向下；小巧纤细圆角，减少多节点视觉噪音。
						ui.Box().Style(style.Width(10), style.Height(10), style.Rotate(90*progress)).Draw(func(pt *ui.Painter, r ui.Rect) {
							chev := new(ui.Path).
								MoveTo(r.X+3.4, r.Y+2.3).
								LineTo(r.X+6.8, r.Y+5.0).
								LineTo(r.X+3.4, r.Y+7.7).
								Cap(ui.RoundCap).Join(ui.RoundJoin)
							pt.StrokePath(chev, 1.3, col)
						})
					}
				})
			})
		})
		spans := yamlSpans(ln.text, p)
		if ln.verbatim {
			spans = []ui.Span{{Text: ln.text, Style: style.TextColor(p.good)}}
		}
		if query != "" {
			spans = yamlHits(spans, query, p)
		}
		ui.Spans(spans).Style(style.Font(codeFont), style.FontSize(11.5), style.LineHeight(1.5), style.TextColor(p.ink2), style.SingleLine(true))
		if !branch {
			return
		}
		ui.Show(func() bool { return !expanded.Get() || motion.Get() < 1 }, func() {
			// 胶囊不加上下外边距并限高至行高以内，避免不同平台字体下显隐时撑高标题行。
			pill := ui.Row().Style(style.Height(17), style.Margin(0, 0, 0, 8), style.Padding(0, 6), style.Radius(4), style.Background(p.paper2), style.BorderWidth(1), style.BorderColor(p.hair), style.Align(style.Center), style.Opacity(func() float32 { return 1 - motion.Get() })).Unselectable().Tooltip(i18n.T("点击展开"))
			pillCol := p.mute
			pill.Style(style.Hover(style.Background(p.active), style.BorderColor(p.accent.Alpha(.45))))
			pill.OnClick(func() { expanded.Set(true) })
			pill.Children(func() {
				ui.RichText(func() { ui.Textf(i18n.T("⋯ %d 行"), end-i-1) }).
					Style(style.FontSize(10.5), style.LineHeight(1.4), style.TextColor(pillCol), style.SingleLine(true)).Unselectable()
			})
		})
	})
	switch {
	case end > i+1 && !branch:
		// 没有箭头（搜索结果，或内容太少）：内容块直接跟在这一行下面。
		a.yamlNodes(p, ls, path, i+1, end, query, numW)
	case branch:
		ui.Show(func() bool { return expanded.Get() || motion.Get() > 0 }, func() {
			clip := ui.Column().Style(style.NoShrink(true), style.Overflow(style.ClipY))
			clip.Children(func() {
				body := ui.Column().Style(style.NoShrink(true), ui.LiveOpacity(motion))
				body.Children(func() { a.yamlNodes(p, ls, path, i+1, end, query, numW) })
				size := body.Size()
				clip.Style(style.Dynamic(func() style.Attr {
					progress := motion.Get()
					if progress >= 1 {
						return style.Attr{}
					}
					return style.Height(size.Get().Height * progress)
				}))
			})
		})
	}
}

// yamlHits 给搜索命中的片段加底色，文字的颜色和字重不变。
func yamlHits(spans []ui.Span, query string, p *pal) []ui.Span {
	out := make([]ui.Span, 0, 2*len(spans))
	for _, s := range spans {
		for _, part := range highlightSpans(s.Text, query, style.Resolve(s.Style).TextColor(), style.Resolve(s.Style).TextColor()) {
			// highlightSpans 把命中段的字重记为 700，这里换成底色。
			if style.Resolve(part.Style).FontWeight() == 700 {
				part.Style = style.Of(s.Style, style.Background(p.accent.Alpha(.28)), style.Radius(3))
			} else {
				part.Style = s.Style
			}

			out = append(out, part)
		}
	}
	return out
}

// yamlPanel 是 Pod 的 YAML：等宽字体，可以选中复制，也支持编辑、规范检查与 kubectl apply。
// ⌘F 在工具栏原位展开查找框（不遮挡按钮），显示命中行数；Esc 关闭。
func (a *app) yamlPanel(p *pal, ns, podName string) {
	if a.yamlEdit.active && a.yamlEdit.key != ns+"/"+podName {
		a.yamlEdit = podYAMLEditState{}
	}
	if a.yamlEdit.active {
		a.yamlEditPanel(p, ns, podName)
		return
	}
	ui.Shortcut(ui.Cmd, ui.KeyF, func() {
		defer refreshView()
		a.yamlFindOpen = true
		a.yamlFindFocus = true
	})
	a.loadPodYAML(p, ns, podName)
}

func (a *app) yamlDocument(p *pal, ns, podName string, doc podDetailCache) {
	c := ui.Current()
	if doc.err != nil {
		panelNote(p, i18n.T("读取 YAML 失败：")+doc.err.Error(), p.signal)
		btn(p, i18n.T("重试")).OnClick(func() { a.yamlCache = podDetailCache{}; refreshView() })
		return
	}
	y := doc.text
	query := ""
	if a.yamlFindOpen {
		query = a.yamlSearch
	}
	filtered := filterYAML(y, query)
	hits := countYAMLHits(y, query)
	ls := yamlTree(y)
	topPaths, allPaths := yamlBranchPaths(ls)
	ui.Row().Style(style.Gap(8), style.Padding(10, diagnosticInset, 10, diagnosticInset), style.BorderColor(p.hair2), style.Align(style.Center), style.NoShrink(true), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		ui.Text("Pod YAML").Style(style.FontSize(12), style.FontWeight(600), style.TextColor(p.mute), style.Grow(1), style.NoWrap(true))
		if a.yamlFindOpen {
			find := searchField(p, &a.yamlSearch, i18n.T("搜索 YAML"), i18n.T("搜索 YAML"))
			if a.yamlFindFocus {
				find.SetTextSelection(0, len([]rune(a.yamlSearch))).AutoFocus()
				a.yamlFindFocus = false
			}
			if strings.TrimSpace(query) != "" {
				ui.Textf(i18n.T("命中 %d 行"), hits).Style(style.FontSize(11), style.FontFeatures("tnum"), style.TextColor(p.mute), style.NoWrap(true))
			}
			iconBtn(p, i18n.T("关闭查找"), func(col style.Color) { ui.Text("×").Style(style.FontSize(16), style.TextColor(col)) }).Tooltip(i18n.T("关闭查找 · Esc")).OnClick(func() {
				defer refreshView()
				a.yamlFindOpen = false
			})
		} else {
			if len(topPaths) > 0 {
				ui.Dynamic(func() {
					a.mainView.folds.Get()
					allCollapsed := len(topPaths) > 0
					for _, path := range topPaths {
						if *a.yamlOpen(path) {
							allCollapsed = false
							break
						}
					}
					foldLabel := i18n.T("全部收起")
					if allCollapsed {
						foldLabel = i18n.T("全部展开")
					}
					btn(p, foldLabel).OnClick(func() {
						defer refreshView()
						if allCollapsed {
							for _, path := range allPaths {
								*a.yamlOpen(path) = true
							}
						} else {
							for _, path := range topPaths {
								*a.yamlOpen(path) = false
							}
						}
					})
				})
			}
			btn(p, i18n.T("查找")).Tooltip(i18n.T("查找 · ⌘F")).OnClick(func() {
				defer refreshView()
				a.yamlFindOpen = true
				a.yamlFindFocus = true
			})
		}
		btn(p, i18n.T("复制 YAML")).OnClick(func() {
			defer refreshView()
			c.WriteClipboard(y)
			a.notice = i18n.T("YAML 已复制")
		})
		btn(p, i18n.T("编辑")).Disabled(a.podAction.busy || a.yamlEdit.busy).Tooltip(i18n.T("编辑 Pod YAML 并通过 kubectl apply 应用")).OnClick(func() {
			defer refreshView()
			a.beginPodYAMLEdit(ns, podName, y)
		})
	})
	if filtered == "" {
		panelNote(p, i18n.T("没有匹配「")+strings.TrimSpace(query)+i18n.T("」的行"), p.mute)
	} else {
		a.yamlView(p, filtered, query)
	}
}

// countYAMLHits 统计 YAML 中包含关键词的行数（大小写不敏感）。
func countYAMLHits(y, query string) int {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return 0
	}
	n := 0
	for _, ln := range strings.Split(strings.TrimRight(y, "\n"), "\n") {
		if strings.Contains(strings.ToLower(ln), query) {
			n++
		}
	}
	return n
}

// filterYAML 按关键词过滤 YAML：命中行连同上下各两行保留，块之间用 ⋮ 分隔。
func filterYAML(y, query string) string {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return y
	}
	lines := strings.Split(strings.TrimRight(y, "\n"), "\n")
	const contextLines = 2
	keep := make([]bool, len(lines))
	for i, ln := range lines {
		if strings.Contains(strings.ToLower(ln), query) {
			for j := max(0, i-contextLines); j <= min(len(lines)-1, i+contextLines); j++ {
				keep[j] = true
			}
		}
	}
	var out []string
	for i, ln := range lines {
		switch {
		case keep[i]:
			out = append(out, ln)
		case i > 0 && keep[i-1]:
			out = append(out, "⋮")
		}
	}
	return strings.Join(out, "\n")
}

// yamlBranchPaths 收集 YAML 里的可折叠节点路径：top 为顶层块，all 为全部块。
func yamlBranchPaths(ls []yamlLine) (top, all []string) {
	var walk func(path string, lo, hi, depth int)
	walk = func(path string, lo, hi, depth int) {
		seq := 0
		for i := lo; i < hi; i = ls[i].block {
			name := ls[i].key
			if name == "" {
				name = strconv.Itoa(seq)
				seq++
			}
			p := path + "/" + name
			end := ls[i].block
			if end-i-1 >= yamlFoldMin {
				if depth == 0 {
					top = append(top, p)
				}
				all = append(all, p)
			}
			if end > i+1 {
				walk(p, i+1, end, depth+1)
			}
		}
	}
	walk("", 0, len(ls), 0)
	return top, all
}

// yamlOpen 返回路径上节点的展开状态。路径跨 Pod 通用：managedFields 默认收起，
// 用户手动展开或收起任意节点后，换个 Pod 也会沿用。
func (a *app) yamlOpen(path string) *bool {
	if open, ok := a.yamlFold[path]; ok {
		return open
	}
	open := new(bool)
	*open = path != "/metadata/managedFields"
	a.yamlFold[path] = open
	return open
}

// podEventsPanel 是这个 Pod 的事件：类型是小标签，正文可以换行读完整。
func (a *app) podEventsPanel(p *pal, ns, podName string) {
	var evs []*corev1.Event
	for i := range a.events {
		ev := &a.events[i]
		if ev.InvolvedObject.Namespace == ns && ev.InvolvedObject.Name == podName {
			evs = append(evs, ev)
		}
	}
	ui.Row().Style(style.Gap(8), style.Padding(10, diagnosticInset, 10, diagnosticInset), style.BorderColor(p.hair2), style.Align(style.Center), style.NoShrink(true), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		ui.Text(i18n.T("Pod 事件")).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(p.mute), style.Grow(1))
		ui.Textf(i18n.T("%d 条"), len(evs)).Style(style.FontSize(11), style.TextColor(p.mute))
	})
	if len(evs) == 0 {
		panelNote(p, i18n.T("该 Pod 暂无事件"), p.mute)
		return
	}
	renderList(&a.eventState, len(evs), func(i int) { eventLine(p, *evs[i]) }).
		Style(style.Grow(1), style.MinHeight(0), style.Padding(4, diagnosticInset, 16, diagnosticInset))
}

// eventLine 是一行事件：多久以前、什么类型、说了什么。
func eventLine(p *pal, ev corev1.Event) {
	col := p.mute
	switch ev.Type {
	case "Warning":
		col = p.warn
	case "Error":
		col = p.signal
	}
	ui.Row().Style(style.Gap(10), style.Padding(5, 4), style.BorderColor(p.hair2), style.Align(style.Baseline), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		ui.Text(humanAge(ev.LastTimestamp.Time)).Style(style.FontSize(11.5), style.FontFeatures("tnum"), style.TextColor(p.mute), style.Width(62), style.NoShrink(true))
		colCell(ui.Row(), []column{{w: 82}}, 0).Children(func() { tag(p, ev.Type, col) })
		ui.Text(ev.Message).Style(style.FontSize(12), style.TextColor(p.ink2), style.Grow(1), style.Shrink(1), style.MinWidth(0))
	})
}

// Run 启动 KKS：主窗口就绪后创建窗口，进入事件循环。
func Run() {
	a := newWindowApp()
	a.restoreConfig(os.UserCacheDir())
	a.detecting = a.mgr == nil
	a.connecting = a.mgr != nil
	mygo.App.WhenReady(func() {
		opts := mygo.WindowOptions{
			Title:     "KKS",
			Width:     1440,
			Height:    900,
			MinWidth:  900,
			MinHeight: 600,
			StateKey:  "main",
			// 原生窗口按钮与 54pt 的工具栏垂直对齐。
			TitleBarStyle:        mygo.TitleBarHidden,
			TrafficLightPosition: &mygo.Point{X: 18, Y: 18},
			TitleBarHeight:       54,
			BackgroundColor:      windowBackgroundColor(),
			Vibrancy:             windowMaterial(),
			Content:              ui.View(a.view),
		}
		a.win = mygo.NewWindow(opts)
		if a.connecting {
			a.loadCluster(a.mgr, "", "")
		}
		if runtime.GOOS == "darwin" && !a.panel.hidden {
			a.panel.hidden = !a.installMenuBar()
		}
		a.win.OnFocus(func() { a.checkNotificationPermission(false) })
		a.checkNotificationPermission(false)
		mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { a.quitting = true })
		mygo.App.OnQuitCanceled(func() { a.quitting = false })
		if runtime.GOOS == "darwin" {
			// 默认点关闭按钮只关闭窗口，应用留在后台；点 Dock 图标重新打开。
			a.win.OnClose(func(e *mygo.CloseEvent) {
				if a.closeQuits || a.quitting {
					return
				}
				e.PreventDefault()
				a.shell.close()
				a.win.Hide()
			})
			mygo.App.OnActivate(func(visible bool) {
				if !visible {
					a.win.Show()
				}
			})
		}
		a.win.OnClosed(func() {
			a.stopConnecting()
			a.removeMenuBar()
			a.stopResourceWatch()
			a.notifications.reset()
			if a.metricsCancel != nil {
				a.metricsCancel()
			}
			a.closeBrowser()
			a.stopForwards()
			a.shell.close()
			if a.localTerminal != nil {
				a.localTerminal.Close()
			}
		})
		if a.detecting {
			a.detectConfigs()
		}
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
