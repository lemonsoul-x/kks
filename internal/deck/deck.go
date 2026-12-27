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
	paper, paper2, card, sheet ui.Color
	ink, ink2, mute            ui.Color
	hair, hair2, hover         ui.Color
	signal, good, warn         ui.Color
	accent, onAccent           ui.Color
	green, blue, track, active ui.Color
	key                        ui.Color // YAML 键名
	// selected 是表格行的选中底色：比侧边栏 active 更重一点，
	// 否则浅色下和纸面几乎分不出来，选中像没选上。
	selected                                   ui.Color
	healthRunning, healthPending, healthFailed ui.Color
	kpi                                        [4]ui.Color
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
	paper: ui.Hex(lightPaper), paper2: ui.Hex("#f5f9fa"), card: ui.Hex("#ffffff"), sheet: ui.Hex("#ffffff"),
	ink: ui.Hex("#182b35"), ink2: ui.Hex("#344e5b"), mute: ui.Hex("#687e8b"),
	hair: ui.Hex("#dce7eb"), hair2: ui.Hex("#e9f1f3"), hover: ui.Hex("#e9f1f3"),
	signal: ui.Hex("#d33654"), good: ui.Hex("#008e65"), warn: ui.Hex("#a96709"),
	accent: ui.Hex("#008e65"), onAccent: ui.Hex("#ffffff"),
	green: ui.Hex("#08b881"), blue: ui.Hex("#079fe5"), track: ui.Hex("#e9f1f3"), active: ui.Hex("#ddf6ec"),
	key:           ui.Hex("#0b6fc4"),
	selected:      ui.Hex("#d3f2e4"),
	healthRunning: ui.Hex("#06b881"), healthPending: ui.Hex("#eda43d"), healthFailed: ui.Hex("#f05a72"),
	kpi: [4]ui.Color{ui.Hex("#dff9ef"), ui.Hex("#e1f5fe"), ui.Hex("#f0e9ff"), ui.Hex("#ffeaee")},
}

// 统一深色配色：纯中性黑灰画布、卡片与描边层次，保留 KKS 原有的青柠主强调色与语义配色。
var darkPal = pal{
	dark:  true,
	paper: ui.Hex(darkPaper), paper2: ui.Hex("#222222"), card: ui.Hex("#1a1a1a"), sheet: ui.Hex("#242424"),
	ink: ui.Hex("#ededed"), ink2: ui.Hex("#b8b8b8"), mute: ui.Hex("#8e8e8e"),
	hair: ui.Hex("#303030"), hair2: ui.RGBA(255, 255, 255, .085), hover: ui.Hex("#242424"),
	signal: ui.Hex("#ff8397"), good: ui.Hex("#46dbaf"), warn: ui.Hex("#f3be68"),
	accent: ui.Hex("#2ed9a3"), onAccent: ui.Hex("#111b23"),
	green: ui.Hex("#2ed9a3"), blue: ui.Hex("#43bdf7"), track: ui.Hex("#2a2a2a"), active: ui.Hex("#17332b"),
	key:           ui.Hex("#43bdf7"),
	selected:      ui.Hex("#193b31"),
	healthRunning: ui.Hex("#2ed9a3"), healthPending: ui.Hex("#f3be68"), healthFailed: ui.Hex("#ff8397"),
	kpi: [4]ui.Color{ui.Hex("#172e28"), ui.Hex("#162b38"), ui.Hex("#28233a"), ui.Hex("#382129")},
}

// macOS 深色玻璃与 Windows 深色云母统一沿用同一套中性黑灰配色，确保跨平台观感一致。
var darkGlassPal = darkPal

var darkWinPal = darkPal

var interfaceFont string
var codeFont = "monospace"

// applyTheme 把配色和字体写进控件主题，输入框、弹出菜单和提示也会跟随。
func applyTheme(c *ui.Context, p *pal) {
	// 弹出菜单在窗口内按主题绘制（默认是系统菜单样式，与应用外观不搭）。
	c.SetMenuPresentation(ui.PopoverMenus)
	t := *c.Theme()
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
	c.SetTheme(&t)
}

// pageMotion 用于工作区页面之间的过渡。
var pageMotion = ui.Animation{Duration: 300 * time.Millisecond, Ease: ui.CubicBezier(.4, 0, .2, 1)}

var themeMotion = ui.Animation{Duration: 220 * time.Millisecond, Ease: ui.EaseInOut, NonMotion: true}

// animatedPalette 用同一个进度更新所有主题颜色，切回时从当前颜色继续。
func animatedPalette(root ui.Element, dark bool, d *pal) (*pal, float32) {
	var target float32
	if dark {
		target = 1
	}
	progress := root.AnimateTo("主题", target, themeMotion)
	if progress <= 0 {
		return &lightPal, 0
	}
	if progress >= 1 {
		return d, 1
	}

	l := &lightPal
	mix := func(from, to ui.Color) ui.Color { return from.MixOklab(to, progress) }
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
func tabHighlight(button ui.Element, selected bool) float32 {
	var target float32
	if selected {
		target = 1
	}
	motion := pageMotion
	motion.NonMotion = true
	return button.AnimateTo("选中", target, motion)
}

func slideTab[T comparable](panel ui.Element, selected T) {
	previous := ui.Local(panel, "当前页签", func() T { return selected })
	if *previous != selected {
		*previous = selected
		panel.Jump("页签偏移", 12)
	}
	panel.Translate(panel.AnimateTo("页签偏移", 0, pageMotion), 0)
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

// app 是窗口展示的状态。视图函数每帧根据它重建界面。
type app struct {
	panel                 menuPanel
	forwards              forwarding
	browser               *resourceBrowser
	win                   *mygo.Window
	cacheFile             string
	startupError          string
	localConfigs          []localConfig
	detecting, connecting bool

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
	podState ui.ListState
	podSort  ui.SortOrder
	// podSel 是列表里勾选的 Pod（键「命名空间/名称」），右键或点行首复选框选中。
	podSel map[string]struct{}
	// menuPod 是右键菜单当前挂着的行（键同上）。menuSeen 本帧是否构建过菜单：
	// 视图开头把它挪进 menuShown，行渲染读 menuShown 判断「菜单开着」并保持高亮，
	// 菜单关闭后的下一帧 menuShown 归位。
	menuPod  string
	menuSeen bool
	// menuShown 是上一帧是否开着右键菜单（视图开头从 menuSeen 挪过来）。
	menuShown bool
	// 各页持有自己的列表滚动状态。
	nodeState, nsState, clusterState                   ui.ListState
	clusterEventState, deploymentState, attentionState ui.ListState

	// detailTab 是详情页当前页签（0=概览 1=YAML 2=日志 3=事件 4=关系图 5=指标 6=终端 7=审计）。
	detailTab int
	podInsights
	topology  mapState
	podAction podActionState
	// logSearch 是日志过滤关键词；logLevel 0 是全部，1 是仅警告/错误；logChronological 控制正序/倒序。
	logSearch         string
	logLevel          int
	logChronological  bool
	logPrevious       bool
	logFollow         bool
	logTail           int64
	logSince          int64
	logShowTimestamps bool
	logWrap           bool
	logStream         logStreamState
	// logContainer 是详情页当前查看的容器日志。
	logContainer string
	// yamlSearch 是 YAML 面板的过滤关键词；yamlFindOpen 为 true 时右上角显示查找框。
	yamlSearch    string
	yamlFindOpen  bool
	yamlFindFocus ui.Handle
	// yamlFold 记住 YAML 树里各节点是否展开，键是它在文档里的路径（spec/containers/0）。
	yamlFold map[string]*bool
	// yamlEdit 保存 Pod 详情页 YAML 编辑、规范检查与二次确认状态。
	yamlEdit podYAMLEditState
	// logState、eventState 是详情页日志与事件列表的滚动状态。
	logState, eventState ui.ListState

	// logs/yaml 缓存详情页日志与 YAML（key = ns/name），避免每帧重建都重复拉取。
	logCache  podDetailCache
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

	// P0 新增：通用资源编辑、全局 Apply 弹窗、扩缩容/危险操作确认、命名空间创建、Deployment/Node 详情状态。
	resEdit        resourceYAMLEditState
	applyModal     applyYAMLModalState
	scaleModal     scaleModalState
	genericConfirm genericConfirmState
	createNSModal  createNSModalState
	depDetail      deploymentDetailState
	nodeDet        nodeDetailState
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
		logFollow:      true,
		logTail:        500,
		logWrap:        true,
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
	a.stopLogStream()
	a.closeBrowser()
	// 停掉旧的采样循环并清空历史，再按新集群重建。
	if a.metricsCancel != nil {
		a.metricsCancel()
		a.metricsCancel = nil
	}
	a.samples = nil
	a.podUsage = nil
	a.shell.close()
	a.podInsights = podInsights{}
	a.metricsErr = ""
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
			u, err := ms.NodeMetrics(sctx)
			scancel()
			sctx, scancel = context.WithTimeout(ctx, 10*time.Second)
			pods, podErr := ms.PodMetrics(sctx)
			scancel()
			a.win.Update(func() {
				if ctx.Err() != nil {
					return // 已切走集群，丢弃过期结果。
				}
				a.recordMetrics(u, err, false)
				a.recordPodUsage(pods, podErr)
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
func (a *app) ensurePods(c *ui.Context) {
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

func (a *resources) load(client k8s.ClusterClient) (failed []string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	failed = a.loadHealth(ctx, client)
	if ns, err := k8s.ListNamespaces(ctx, client); err == nil {
		for i := range ns.Items {
			ns.Items[i].ManagedFields = nil
		}
		a.namespaces = ns.Items
	} else {
		failed = append(failed, "命名空间")
	}

	if deployments, err := k8s.ListDeploymentDetails(ctx, client, ""); err == nil {
		for i := range deployments.Items {
			deployments.Items[i].ManagedFields = nil
		}
		a.deployments = deployments
	} else {
		failed = append(failed, "部署")
	}
	a.podsLoaded = true
	return failed
}

func (a *resources) loadHealth(ctx context.Context, client k8s.ClusterClient) (failed []string) {
	if pods, err := k8s.ListPods(ctx, client, ""); err != nil {
		log.Printf(i18n.T("列出 Pod 失败: %v"), err)
		failed = append(failed, "Pod")
	} else {
		// 列表不展示字段管理历史，Pod YAML 由详情页另行获取完整对象。
		for i := range pods.Items {
			pods.Items[i].ManagedFields = nil
		}
		a.pods = pods.Items
	}

	if nd, err := k8s.ListNodes(ctx, client); err == nil {
		for i := range nd.Items {
			nd.Items[i].ManagedFields = nil
			nd.Items[i].Status.Images = nil
		}
		a.nodes = nd.Items
	} else {
		failed = append(failed, "节点")
	}

	if ev, err := k8s.ListEvents(ctx, client, ""); err == nil {
		for i := range ev.Items {
			ev.Items[i].ManagedFields = nil
		}
		// 同一批事件只排序一次，概览、事件页和菜单栏复用。
		sortEvents(ev.Items)
		a.events = ev.Items
	} else {
		failed = append(failed, "事件")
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
	pods, s := a.filteredPods(a.status), a.podSort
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
		case "cpu":
			order = cmp.Compare(a.podUsageOf(x).Cores, a.podUsageOf(y).Cores)
		case "mem":
			order = cmp.Compare(a.podUsageOf(x).MemBytes, a.podUsageOf(y).MemBytes)
		case "age":
			order = x.CreationTimestamp.Time.Compare(y.CreationTimestamp.Time)
		}
		if order != 0 {
			if s.Descending {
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
	})
	return pods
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

func podStatusColor(p *pal, pod corev1.Pod) ui.Color {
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
		if !p.CreationTimestamp.IsZero() && now.Sub(p.CreationTimestamp.Time) < 30*time.Second && podRestarts(p) == 0 {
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
	col                       ui.Color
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
func dot(c *ui.Context, col ui.Color) ui.Element {
	return ui.Box(c).Size(7, 7).Radius(4).Background(col).Shrink(0)
}

// kicker 是区块上方的小字标签。
func kicker(c *ui.Context, p *pal, s string) ui.Element {
	return ui.Text(c, s).FontSize(10.5).FontWeight(600).LetterSpacing(1.5).TextColor(p.mute)
}

// pageHead 是列表页的页头：kicker、大标题、贴着基线的说明，右边放这一页的控件。
func pageHead(c *ui.Context, p *pal, kick, title, sub string, right func()) {
	ui.Row(c).Gap(18).Padding(14, 20, 15, 20).AlignItems(ui.End).Children(func() {
		ui.Column(c).Gap(4).Grow(1).Children(func() {
			kicker(c, p, kick)
			ui.Row(c).Gap(12).AlignItems(ui.Baseline).Children(func() {
				ui.Text(c, title).FontSize(28).FontWeight(700).TextColor(p.ink).NoWrap()
				ui.Text(c, sub).FontSize(13).FontWeight(500).FontFeatures("tnum").TextColor(p.mute).NoWrap()
			})
		})
		if right != nil {
			ui.Row(c).Padding(0, 0, 4, 0).Children(right)
		}
	})
}

// btn 是小的描边按钮，深色下抬升到次级表面以便与卡片区分，悬停时描边加深。
func btn(c *ui.Context, p *pal, label string) ui.Element {
	bg := p.card
	if p.dark {
		bg = p.paper2
	}
	b := ui.ButtonBase(c).Padding(6, 11).Radius(7).Background(bg).Border(1, p.hair).TextColor(p.ink)
	if b.Hovered() {
		if p.dark {
			b.Background(p.hover.Mix(p.ink, .06)).BorderColor(p.mute)
		} else {
			b.BorderColor(p.ink)
		}
	}
	return b.Children(func() { ui.Text(c, label).FontSize(12).FontWeight(500).NoWrap() })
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

// tag 用浅色底和小圆点标记状态，深色下为非中性状态加轻描边与中等字重提升辨识度。
func tag(c *ui.Context, p *pal, text string, col ui.Color) ui.Element {
	mix, weight := float32(.12), 400
	if p.dark && col != p.mute {
		mix, weight = .16, 500
	}
	row := ui.Row(c).Padding(4, 8).Gap(5).Radius(6).AlignItems(ui.Center).Shrink(0).
		Label(text).Background(p.card.Mix(col, mix))
	if p.dark && col != p.mute {
		row.Border(1, col.Alpha(.24))
	}
	return row.Children(func() {
		ui.Box(c).Size(5, 5).Radius(3).Shrink(0).Background(col)
		ui.Text(c, text).FontSize(11).FontWeight(weight).TextColor(col).NoWrap()
	})
}

const (
	filterHeight = 34
	searchWidth  = 240
)

func filterControl(e ui.Element, p *pal) ui.Element {
	return e.Height(filterHeight).Radius(7).Background(p.card).Border(1, p.hair)
}

func searchField(c *ui.Context, p *pal, query *string, placeholder, label string) ui.Element {
	return filterControl(ui.SearchField(c, query), p).Radius(searchRadius(c, filterHeight)).Placeholder(placeholder).Label(label).
		Width(searchWidth).Shrink(0).Padding(0, 10).AlignItems(ui.Center)
}

// seg 是分段选择：一条轨道，选中的那一段浮起来。
// seg 是分段选择：一条轨道，选中的那一段浮起来。
// 轨道必须 AlignItems(Stretch)：SegmentedBase 是 Row，子项默认不拉伸，
// 否则分段只有文字高度，悬浮在轨道中间（与旁边 34pt 的搜索框不齐）。
// slideTabs 是横向滑动页签，配色与动效照搬主窗口侧边栏：选中背景在页签间
// 滑动，文字颜色随选中态混入强调色。grow 为 true 时页签平分整行（菜单栏面板），
// 否则按内容宽度排在左侧（Pod 详情页）。
func slideTabs(c *ui.Context, p *pal, sel *int, grow bool, labels ...string) {
	row := ui.Row(c).Gap(3).Shrink(0)
	row.Children(func() {
		for i, l := range labels {
			on := *sel == i
			b := ui.ButtonBase(c.Key(l)).Row().Height(28).Padding(0, 12).Radius(7).Center().Label(l)
			if grow {
				b.Grow(1)
			}
			col, weight := p.mute, 500
			switch {
			case on:
				weight = 600
				// 选中背景跨页签滑动时始终在其他页签文字下方。
				b.ZIndex(-1)
			case b.Hovered():
				b.Background(p.hover)
			}
			col = col.Mix(p.accent, tabHighlight(b, on))
			b.OnClick(func() { *sel = i }).Children(func() {
				if on {
					type slideTabSelection struct{}
					ui.Box(c).Absolute().ZIndex(-1).Top(0).Bottom(0).Left(0).Right(0).Radius(7).Background(p.active).IgnoreInput(true).
						Transition(ui.ElementTransition{Match: slideTabSelection{}, Position: true, Animation: &pageMotion})
				}
				ui.Text(c, l).FontSize(12).FontWeight(weight).TextColor(col).NoWrap()
			})
		}
	})
}

func seg(c *ui.Context, p *pal, sel *int, labels ...string) ui.Element {
	sg := ui.SegmentedBase(c, sel, len(labels))
	sg.Track.Height(filterHeight).Padding(2).Radius(7).Background(p.paper2).Gap(0).
		AlignItems(ui.Stretch)
	sg.Track.Children(func() {
		for i, l := range labels {
			// 上下 4pt：选中态的白药丸 30pt 高时，文字不贴边；
			// 左右 11pt 维持原间距。
			s := sg.Segment(i).Grow(1).Padding(4, 11).Radius(5).Center().Label(l)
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
func dropDown(c *ui.Context, p *pal, sel *string, options []string, label string, leading ...themeIcon) ui.Element {
	return displayDropDown(c, p, sel, options, label, i18n.T, false, leading...)
}

// 选项值保持不变，只对界面显示的文字做转换。
func displayDropDown(c *ui.Context, p *pal, sel *string, options []string, label string, display func(string) string, accented bool, leading ...themeIcon) ui.Element {
	s := ui.SelectBase(c, sel)
	filterControl(s.Trigger, p).Row().Gap(8).AlignItems(ui.Center).Padding(0, 12).Label(label)
	triggerColor := p.ink
	if accented {
		triggerColor = p.accent
		s.Trigger.Background(p.active).BorderColor(p.accent.Alpha(.18))
		if s.Trigger.Hovered() || s.Open() {
			s.Trigger.Background(p.active.Mix(p.accent, .09)).BorderColor(p.accent.Alpha(.42))
		}
	} else if s.Trigger.Hovered() {
		s.Trigger.Background(p.paper2)
	}
	s.Trigger.Children(func() {
		if len(leading) > 0 {
			leading[0].draw(c, p, 15)
		}
		ui.Text(c, display(*sel)).FontSize(12).TextColor(triggerColor).NoWrap()
		figFilterChevron.draw(c, p, 14)
	})
	s.Popup(func(panel ui.Element) {
		panel.Margin(4, 0, 0, 0).Padding(4).Radius(11).Background(p.sheet).Border(1, p.hair).Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, .12)).MinWidth(120)
		ui.Scroll(c).MaxHeight(320).Children(func() {
			for _, o := range options {
				item := s.Item(o).Padding(5, 10).Radius(6)
				col := p.ink
				if accented {
					if o == *sel {
						item.Background(p.active)
						col = p.accent
					} else if item.Highlighted() {
						item.Background(p.accent.Alpha(.09))
						col = p.accent
					}
				} else if item.Highlighted() {
					item.Background(p.ink)
					col = p.paper
				}
				item.Children(func() { ui.Text(c, display(o)).FontSize(12).TextColor(col).NoWrap() })
			}
		})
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

// pageOf 是路径所在的页签：详情页归属到对应的主列表页签。
func pageOf(path string) string {
	switch {
	case strings.HasPrefix(path, "/pod/"):
		return "pods"
	case strings.HasPrefix(path, "/deployment/"):
		return "deployments"
	case strings.HasPrefix(path, "/node/"):
		return "nodes"
	case path == "/attention":
		return "overview"
	}
	return strings.TrimPrefix(path, "/")
}

func (a *app) view(c *ui.Context) {
	if a.shell.term != nil && a.router.Path() != "/pod/"+a.shell.key {
		a.shell.close()
	}
	// 默认跟随系统深浅色，右上角的按钮可以覆盖。
	dark := c.Theme().Dark
	if a.darkOverride != nil {
		dark = *a.darkOverride
	}
	root := ui.Column(c).Fill()
	material := workspaceMaterial(c)
	darkTheme := &darkPal
	switch {
	case material == mygo.VibrancyMica || runtime.GOOS == "windows":
		darkTheme = &darkWinPal
	case material != mygo.VibrancyNone:
		darkTheme = &darkGlassPal
	}
	p, darkness := animatedPalette(root, dark, darkTheme)
	applyTheme(c, p)
	ready := a.mgr != nil && !a.connecting
	previous := ui.Local(root, "启动页面", func() bool {
		if !ready {
			root.Jump("进入", 0)
		}
		return ready
	})
	exit := float32(0)
	if !*previous {
		target := float32(0)
		if ready {
			target = 1
		}
		exit = root.AnimateTo("聚合", target, ui.Animation{Duration: 240 * time.Millisecond, Ease: ui.EaseInOut})
		if exit < 1 {
			ready = false
		}
	}
	if *previous != ready {
		if !ready {
			root.Jump("聚合", 0)
		}
		*previous = ready
		root.Jump("进入", 0)
	}
	progress := root.AnimateTo("进入", 1, pageMotion)
	root.Opacity(progress).Translate(0, 10*(1-progress))
	if !ready {
		root.Opacity(progress * (1 - exit)).Background(p.paper).Children(func() { a.welcome(c, p, progress) })
		return
	}
	if a.browser != nil && a.router.Path() != a.browser.route {
		a.closeBrowser()
	}
	if a.logStream.cancel != nil && (!strings.HasPrefix(a.router.Path(), "/pod/") || a.detailTab != 2) {
		a.stopLogStream()
	}
	// 右键菜单挂着的行要持续高亮：本帧是否开着菜单，由上一帧的菜单构建记录决定。
	a.menuShown, a.menuSeen = a.menuSeen, false
	overview := a.router.Path() == "/overview"
	wasOverview := ui.Local(root, "概览入场", func() bool { return false })
	if overview && !*wasOverview {
		root.Jump("指标", 0)
	}
	*wasOverview = overview
	a.ensureClusters()
	a.ensurePods(c)
	if a.watchCancel == nil && a.win != nil && a.client != nil && !a.demoMetrics() {
		a.startResourceWatch()
	}
	if ms, ok := a.client.(k8s.MetricsSource); ok && a.metricsCancel == nil && a.win != nil {
		a.startMetricsSampler(ms)
	}
	if a.notice != "" {
		c.Toast(a.notice)
		a.notice = ""
	}

	// ⌘1–4 切换页签；详情页里 Esc 收起，回到来的那一页。
	for _, page := range pageShortcuts {
		if c.Shortcut(ui.Cmd, page.key) {
			a.openPage(page.route)
		}
	}
	if !a.podAction.confirm && !a.yamlEdit.confirm && strings.HasPrefix(a.router.Path(), "/pod/") && c.Shortcut(0, ui.KeyEscape) {
		switch {
		case a.yamlEdit.active && a.detailTab == 1:
			// YAML 编辑态下按 Esc 不误退详情页，避免丢失未应用的修改。
		case a.yamlFindOpen && a.detailTab == 1:
			// 查找框打开时 Esc 先关查找框，再按一次才收起详情。
			a.yamlFindOpen = false
		default:
			a.router.Back()
		}
	}
	if !a.resEdit.active && !a.scaleModal.open && !a.genericConfirm.open && (strings.HasPrefix(a.router.Path(), "/deployment/") || strings.HasPrefix(a.router.Path(), "/node/")) && c.Shortcut(0, ui.KeyEscape) {
		if a.router.CanGoBack() {
			a.router.Back()
		} else if strings.HasPrefix(a.router.Path(), "/node/") {
			a.openPage("/nodes")
		} else {
			a.openPage("/deployments")
		}
	}
	if !a.podAction.confirm && a.router.Path() == "/attention" && c.Shortcut(0, ui.KeyEscape) {
		if a.router.CanGoBack() {
			a.router.Back()
		} else {
			a.openPage("/overview")
		}
	}

	if c.Shortcut(ui.Cmd, ui.KeyBackslash) {
		a.sidebarCollapsed = !a.sidebarCollapsed
	}
	if c.Shortcut(ui.Cmd, ui.KeyK) {
		a.showSearch()
	}
	// 整个工作区共用一层系统材质，只有卡片、表格和编辑器单独铺底；
	// Windows Mica 收敛在标题栏、侧边栏与状态栏，主内容区铺实色画布以保持 ClearType 与卡片层次。
	chrome := p
	if material != mygo.VibrancyNone {
		c.Root().Background(ui.Transparent)
		backdrop := p.paper
		opacity := float32(.28) + .08*darkness
		switch material {
		case mygo.VibrancyGlass:
			// 深色玻璃使用纯黑炭叠底，避免亮色桌面冲淡卡片层次。
			backdrop = p.paper.Mix(ui.RGB(10, 10, 10), darkness)
			opacity = .99 - .03*darkness
		case mygo.VibrancyMica:
			// Windows 深色 Mica 叠中性纯黑炭暗底，收敛壁纸偏色并保持侧栏深邃。
			backdrop = p.paper.Mix(ui.RGB(10, 10, 10), darkness)
			opacity = .28 + .26*darkness
		}
		root.Background(backdrop.Alpha(opacity))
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
		root.Background(p.paper)
	}
	root.Children(func() {
		a.titleBar(c, chrome, dark)
		ui.Row(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
			a.sidebar(c, chrome)
			if material == mygo.VibrancyMica {
				ui.Column(c).Grow(1).MinWidth(0).MinHeight(0).Background(p.paper).
					Radius(10, 0, 0, 0).BorderWidth(1, 0, 0, 1).BorderColor(chrome.hair2).Clip().
					Children(func() { a.workspacePage(c, p, root) })
			} else {
				a.workspacePage(c, p, root)
			}
		})
		a.statusBar(c, chrome)
	})
	a.confirmPodAction(c)
	a.confirmPodYAMLApply(c, p)
	a.confirmResourceYAMLApply(c, p)
	a.applyYAMLModal(c, p)
	a.scaleDialog(c, p)
	a.confirmGenericAction(c)
	a.createNSDialog(c, p)
	a.noticeViewport(c, p)
	a.searchDialog(c, p, chrome)
}

func (a *app) workspacePage(c *ui.Context, p *pal, root ui.Element) {
	panel := a.router.View(c, func(r *ui.Route) {
		switch {
		case r.Match("/pods"):
			r.Title("Pod")
			a.podList(c, p)
		case r.Match("/map"):
			r.Title(i18n.T("资源地图"))
			a.clusterMap(c, p)
		case r.Match("/nodes"):
			r.Title(i18n.T("节点"))
			a.nodeList(c, p)
		case r.Match("/namespaces"):
			r.Title(i18n.T("命名空间"))
			a.namespaceList(c, p)
		case r.Match("/pod/{namespace}/{name}"):
			r.Title(i18n.T("Pod 详情"))
			a.podDetail(c, p, r)
		case r.Match("/deployment/{namespace}/{name}"):
			r.Title(i18n.T("部署详情"))
			a.deploymentDetail(c, p, r)
		case r.Match("/node/{name}"):
			r.Title(i18n.T("节点详情"))
			a.nodeDetail(c, p, r)
		case r.Match("/clusters"):
			r.Title(i18n.T("集群"))
			a.clusterList(c, p)
		case r.Match("/events"):
			r.Title(i18n.T("事件"))
			a.clusterEvents(c, p)
		case r.Match("/deployments"):
			r.Title(i18n.T("部署"))
			a.deploymentList(c, p)
		case r.Match("/attention"):
			r.Title(i18n.T("需要关注"))
			a.attentionList(c, p)
		case r.Match("/forward"):
			r.Title(i18n.T("端口转发"))
			a.forwardPage(c, p)
		case r.Match("/terminal"):
			r.Title(i18n.T("终端"))
			a.terminalPage(c, p)
		case catalogPages[r.Path()].title != "":
			route := r.Path()
			r.Title(i18n.T(catalogPages[route].title))
			a.catalog(c, p, route)
		case r.Match("/settings"):
			r.Title(i18n.T("设置"))
			a.settings(c, p)
		default:
			r.Title(i18n.T("集群概览"))
			a.overview(c, p, root.AnimateTo("指标", 1, ui.Animation{Duration: 600 * time.Millisecond, Ease: ui.EaseOut}))
		}
	}).Grow(1).MinWidth(0)
	slideTab(panel, a.router.Path())
}

// noticeViewport 统一应用内悬浮提示（Toast）的外观：与卡片、弹出菜单一致的 11pt 圆角、
// 细描边与柔和阴影，并避开底部 32pt 状态栏。
func (a *app) noticeViewport(c *ui.Context, p *pal) {
	ui.ToastViewportBase(c, func(viewport ui.Element, toasts []ui.Toast) {
		viewport.Padding(0, 20, 44, 20).AlignItems(ui.Center).Gap(8)
		for _, ts := range toasts {
			tp := ui.ToastBase(c, ts)
			box := tp.Root.Row().AlignItems(ui.Center).Gap(10).Padding(9, 15).MaxWidth(520).
				Radius(11).Background(p.sheet).Border(1, p.hair).TextColor(p.ink).
				Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, .12))
			if box.Hovered() {
				box.BorderColor(p.mute.Alpha(.5))
			}
			first := ui.Local(box, "首帧", func() bool { return true })
			if *first {
				box.Jump("显隐", 0)
				*first = false
			}
			opacity := box.AnimateTo("显隐", 1, ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.EaseOut})
			const fadeOut = 200 * time.Millisecond
			if left := tp.Left(); left > 0 && left < fadeOut {
				opacity *= float32(left) / float32(fadeOut)
				c.AnimationFrame()
			}
			box.Opacity(opacity)
			box.Children(func() {
				ui.Text(c, ts.Title).FontSize(12.5).FontWeight(500).TextColor(p.ink).MaxLines(2).Ellipsis("…")
				if ts.Action != "" {
					act := tp.ActionButton().Padding(3, 8).Radius(7).TextColor(p.accent)
					if act.Hovered() {
						act.Background(p.active)
					}
					act.Children(func() {
						ui.Text(c, ts.Action).FontSize(12).FontWeight(600).TextColor(p.accent).NoWrap()
					})
				}
			})
		}
	})
}

// clusterPill 是集群切换器：状态点加集群名，点开是 context 列表。
func (a *app) clusterPill(c *ui.Context, p *pal, open float32) {
	name, status, col := a.connection(p)
	menu := func(m *ui.Menu) {
		for _, cl := range a.clusters {
			it := m.Item(cl.Name)
			if cl.Name == a.mgr.Context() {
				it.Checked(true)
			}
			if it.Chosen() {
				a.switchCluster(cl.Name)
			}
		}
		m.Separator()
		if m.Item(i18n.T("选择 kubeconfig…")).Chosen() {
			a.chooseKubeconfig()
		}
	}
	// 两态共用展开态外形：38×38 徽标位置天然不变；收起时文字列随 open 淡出并被滚动区裁掉。
	tip := i18n.T("切换集群")
	if a.sidebarCollapsed {
		tip = name + " · " + status + i18n.T("（切换集群）")
	}
	b := ui.ButtonBase(c).Row().Gap(9).AlignItems(ui.Center).Height(46).Padding(4).Margin(-4).Radius(8).
		Label(i18n.T("切换集群")).Description(tip)
	if a.sidebarCollapsed {
		sidebarTip(c, p, b, tip)
	} else {
		b.Tooltip(tip)
	}
	if b.Hovered() {
		b.Background(p.hover)
	}
	b.Children(func() {
		ui.Image(c, mascot).Size(38, 38).Shrink(0).Label(i18n.T("集群徽标"))
		if open > 0 {
			ui.Row(c).Gap(9).AlignItems(ui.Center).Grow(1).MinWidth(0).Opacity(open).Children(func() {
				ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
					nameText := clip(ui.Text(c, name).FontSize(14).FontWeight(600).TextColor(p.ink))
					if !a.sidebarCollapsed {
						nameText.Tooltip(name)
					}
					ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
						dot(c, col)
						ui.Text(c, status).FontSize(10).TextColor(col).NoWrap()
					})
				})
				figChevron.draw(c, p, 15)
			})
		}
	})
	b.PopoverMenuButton(menu)
}

// switchCluster 切换到指定 context 并重连。
func (a *app) switchCluster(name string) {
	if a.mgr.Context() == name {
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
		fn()
		return
	}
	a.win.Update(fn)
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
		var usage k8s.ClusterUsage
		var metricsErr error
		var podUsage map[string]k8s.PodUsage
		var podErr error
		if hasMetrics {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			usage, metricsErr = ms.NodeMetrics(ctx)
			cancel()
			ctx, cancel = context.WithTimeout(context.Background(), 10*time.Second)
			podUsage, podErr = ms.PodMetrics(ctx)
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
			a.yamlEdit = podYAMLEditState{}
			if hasMetrics {
				a.recordMetrics(usage, metricsErr, manual)
				a.recordPodUsage(podUsage, podErr)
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
	go func() { a.win.Update(fetch()) }()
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
		win.Update(func() { a.connectConfig(paths[0]) })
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
		return e.Width(cols[i].w).Shrink(0)
	}
	return e.Grow(cols[i].grow).Basis(0).MinWidth(cols[i].min)
}

// clip 让文字只占一行，放不下用省略号。
func clip(e ui.Element) ui.Element { return e.MaxLines(1).Ellipsis("…") }

func tableCell(c *ui.Context, cols []column, i int, value string, col ui.Color) ui.Element {
	return colCell(clip(ui.Text(c, value).FontSize(13).TextColor(col).FontFeatures("tnum")), cols, i).Tooltip(value)
}

func tableBadge(c *ui.Context, p *pal, cols []column, i int, value string, col ui.Color) {
	colCell(ui.Row(c).AlignItems(ui.Center).ClipX(), cols, i).Children(func() {
		tag(c, p, value, col).Tooltip(value)
	})
}

// tableDivider 横贯整行，随表头和行一起滚动。
func tableDivider(c *ui.Context, p *pal) {
	ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Height(1).Background(p.hair2)
}

func tableHead(c *ui.Context, p *pal, cols []column, sort *ui.SortOrder) ui.Element {
	headBG := p.card.Mix(p.hair, .85)
	if p.dark {
		headBG = p.paper2
	}
	return ui.Column(c).Height(tableHeadH).Shrink(0).Background(headBG).ClipX().Children(func() {
		ui.Row(c).Grow(1).MinWidth(rowWidth(cols)).Gap(tableGap).Padding(0, tablePadX).AlignItems(ui.Center).Children(func() {
			for i, cl := range cols {
				if cl.title == "" {
					colCell(ui.Box(c), cols, i)
					continue
				}

				cl.title = i18n.T(cl.title)
				label, col := cl.title, p.ink2
				sortable := cl.sort != "" && sort != nil
				activeSort := sortable && sort.Column == cl.sort
				var cell ui.Element
				if !sortable {
					cell = ui.Row(c)
				} else {
					if activeSort {
						col = p.ink
						label += " ↑"
						if sort.Descending {
							label = cl.title + " ↓"
						}
					}
					btnCell := ui.ButtonBase(c).Row().Gap(3).AlignItems(ui.Center).Label(label).Tooltip(fmt.Sprintf(i18n.T("按%s排序"), cl.title)).OnClick(func() {
						if sort.Column == cl.sort {
							sort.Descending = !sort.Descending
						} else {
							*sort = ui.SortOrder{Column: cl.sort, Descending: cl.descending}
						}
					})
					if btnCell.Hovered() {
						col = p.ink
					}
					cell = btnCell
				}
				colCell(cell.Justify(ui.Start), cols, i).Children(func() {
					ui.Text(c, label).FontSize(12).FontWeight(600).TextColor(col).NoWrap()
					if sortable && !activeSort {
						cueCol := p.mute.Alpha(.4)
						if cell.Hovered() {
							cueCol = p.mute
						}
						ui.Text(c, "↕").FontSize(10).TextColor(cueCol).NoWrap()
					}
				})
			}
			tableDivider(c, p)
		})
	})
}

// table 统一表头、行距和外边距。只有记录超出窗口时才滚动。
func table(c *ui.Context, p *pal, state *ui.ListState, cols []column, n int, row func(int), empty string) {
	tbl := ui.Column(c).Grow(1).MinHeight(0).MaxHeight(tableHeadH+tableRowH*float32(max(1, n))).
		Margin(0, pageListInset, 12, pageListInset).Background(p.card).Radius(11).Clip()
	if p.dark {
		// 用 1pt 外扩描边环勾勒深色表格轮廓，不占用内部行高与对齐基准。
		tbl.Shadow(0, 0, 0, 1, p.hair2)
	}
	tbl.Children(func() {
		head := tableHead(c, p, cols, state.Sort)
		list := ui.List(c, state, n, func(i int) {
			ui.Column(c).Children(func() {
				row(i)
				if i < n-1 {
					tableDivider(c, p)
				}
			})
		}).Grow(1).MinHeight(0).RowWidth(rowWidth(cols))
		list.Children(func() {
			if n == 0 {
				ui.Row(c).Height(tableRowH).Padding(0, tablePadX).AlignItems(ui.Center).Children(func() {
					ui.Text(c, empty).FontSize(13).TextColor(p.mute)
				})
			}
		})
		head.ScrollWith(list)
	})
}

func styleTableRow(e ui.Element) ui.Element {
	return e.Row().Height(tableRowH).Justify(ui.Start).AlignItems(ui.Center).Gap(tableGap).Padding(0, tablePadX)
}

func rowShell(c *ui.Context) ui.Element {
	return styleTableRow(ui.Row(c))
}

func tableRow(c *ui.Context, p *pal) ui.Element {
	row := styleTableRow(ui.ButtonBase(c))
	if row.Hovered() {
		row.Background(p.hover)
	}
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

func (a *app) podList(c *ui.Context, p *pal) {
	pods := a.sortedPods()
	problems := 0
	for _, pod := range pods {
		if podProblem(*pod) {
			problems++
		}
	}
	sub := fmt.Sprintf(i18n.T("%d 个"), len(pods))
	if problems > 0 {
		sub += fmt.Sprintf(i18n.T(" · %d 个需要关注"), problems)
	}

	ui.Column(c).Fill().Children(func() {
		pageHead(c, p, i18n.T("资源"), "Pod", sub, nil)
		// 查询栏：搜索、命名空间和状态筛选只管这一页的表格；选中 Pod 后换成批量操作条。
		ui.Row(c).Gap(tableGap).Padding(6, pageListInset, 12, pageListInset).AlignItems(ui.End).Children(func() {
			if sel := a.selectedPods(); len(sel) > 0 {
				a.podBatchBar(c, p, sel)
				return
			}
			searchField(c, p, &a.search, i18n.T("搜索名称、命名空间"), i18n.T("搜索 Pod"))
			opts := []string{allNamespaces}
			for _, ns := range a.namespaces {
				opts = append(opts, ns.Name)
			}
			sel := a.namespace
			if sel == "" {
				sel = allNamespaces
			}
			if dropDown(c, p, &sel, opts, i18n.T("筛选命名空间")).Changed() {
				a.namespace = ""
				if sel != allNamespaces {
					a.namespace = sel
				}
			}
			sel = a.status
			if sel == "" {
				sel = allStatuses
			}
			if dropDown(c, p, &sel, append([]string{allStatuses}, podStatusOptions...), i18n.T("筛选状态")).Changed() {
				a.status = ""
				if sel != allStatuses {
					a.status = sel
				}
			}
			if a.search != "" || a.namespace != "" || a.status != "" {
				btn(c, p, i18n.T("清除筛选")).OnClick(func() {
					a.search, a.resourceSearch, a.namespace, a.status = "", "", "", ""
				})
			}
		})
		a.podState.Key = func(i int) any { return [2]string{pods[i].Namespace, pods[i].Name} }
		// 重排序后列表跟着原来的滚动位置走，而不是跟着原来顶部那个 Pod 滚到新位置。
		a.podState.KeepOffset = true
		a.podState.Sort = &a.podSort
		table(c, p, &a.podState, podCols, len(pods), func(i int) { a.podRow(c, p, pods[i]) }, i18n.T("没有符合条件的 Pod"))
	})
}

// podRow 是 Pod 表的一行：点开是这个 Pod 的详情。
func (a *app) podRow(c *ui.Context, p *pal, pod *corev1.Pod) {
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
	cpu, mem, usageCol := "—", "—", p.mute
	if u, ok := a.podUsage[pod.Namespace+"/"+pod.Name]; ok {
		cpu, mem, usageCol = cpuText(u.Cores), memText(u.MemBytes), p.ink2
	}
	shell := rowShell(c)
	// 状态文字立即更新，行底色短暂淡出，不改变高度和位置。
	status := k8s.PodStatusText(pod)
	previous := ui.Local(shell, "上次状态", func() string { return "" })
	if *previous != status {
		if *previous != "" || (!pod.CreationTimestamp.IsZero() && time.Since(pod.CreationTimestamp.Time) < 3*time.Second) {
			shell.Jump("状态提醒", 1)
		}
		*previous = status
	}
	flash := shell.AnimateTo("状态提醒", 0, ui.Animation{Duration: 1200 * time.Millisecond, Ease: ui.EaseOut})
	// 右键菜单挂着的行保持高亮（菜单打开会拿走 hover），选中行铺选中色。
	switch {
	case a.podSelected(pod):
		shell.Background(p.selected)
	case a.menuShown && a.menuPod == podKey(pod):
		shell.Background(p.hover)
	case shell.Hovered():
		shell.Background(p.hover)
	case flash > 0:
		shell.Background(p.card.Mix(color, .105*flash))
	}
	shell.Children(func() {
		// 标记列放在可点击的行外：平时是状态点，悬停行或进入多选后换成复选框，兼顾整洁与可发现性。
		colCell(ui.Row(c), podCols, 0).AlignItems(ui.Center).Children(func() {
			if len(a.podSel) > 0 || shell.Hovered() {
				a.podCheck(c, p, pod)
			} else {
				dot(c, color)
			}
		})
		// 中间区域只占标记列和操作列之间的剩余宽度，避免长文本撑宽整行。
		row := styleTableRow(ui.ButtonBase(c)).Grow(1).Basis(0).MinWidth(0).Padding(0).Label(pod.Name + " " + pod.Namespace)
		row.OnClick(func() { a.router.Push("/pod/" + pod.Namespace + "/" + pod.Name) }).PopoverMenu(func(m *ui.Menu) {
			a.podSelectItems(m, pod, func() {
				for _, q := range a.sortedPods() {
					a.setPodSel(q, true)
				}
			})
			a.podActionItems(m, pod)
		}, podMenuOptions(p)).Children(func() {
			tableCell(c, podCols, 1, pod.Name, p.ink).FontWeight(600)
			tableCell(c, podCols, 2, pod.Namespace, p.ink2)
			tableCell(c, podCols, 3, orDash(pod.Spec.NodeName), p.ink2)
			colCell(ui.Row(c).AlignItems(ui.Center).ClipX(), podCols, 4).Children(func() { tag(c, p, status, color).Tooltip(a.podStatusHint(pod)) })
			tableCell(c, podCols, 5, fmt.Sprintf("%d/%d", ready, total), readyCol)
			tableCell(c, podCols, 6, fmt.Sprint(restarts), restartCol)
			tableCell(c, podCols, 7, cpu, usageCol)
			tableCell(c, podCols, 8, mem, usageCol)
			tableCell(c, podCols, 9, humanAge(pod.CreationTimestamp.Time), p.mute)
		})
		colCell(ui.Row(c), podCols, 10).AlignItems(ui.Center).Gap(6).Children(func() { a.podActionMenu(c, p, pod) })
	})
}

// podCheck 是行首的复选框：纸墨风小方框，选中时青柠底加对勾。
// 自己画而不用 ui.Checkbox：选区存在 map 里拿不出稳定的 *bool。
func (a *app) podCheck(c *ui.Context, p *pal, pod *corev1.Pod) {
	on := a.podSelected(pod)
	b := ui.ButtonBase(c).Size(18, 36).Shrink(0).Center().Radius(6).
		Label(i18n.T("选中 Pod ") + pod.Namespace + "/" + pod.Name).Tooltip(i18n.T("选中"))
	if b.Hovered() {
		b.Background(p.hair2)
	}
	if b.Clicked() {
		a.setPodSel(pod, !on)
	}
	b.Children(func() {
		box := ui.Row(c).Size(14, 14).Radius(4).Shrink(0).Center()
		if on {
			box.Background(p.accent).Children(func() {
				ui.Text(c, "✓").FontSize(10).FontWeight(700).TextColor(p.onAccent)
			})
		} else {
			box.Background(p.card).Border(1, p.mute)
		}
	})
}

// podBatchBar 选中 Pod 后替换筛选栏的批量操作条，高度一致所以切页不跳动。
func (a *app) podBatchBar(c *ui.Context, p *pal, pods []*corev1.Pod) {
	ui.Text(c, fmt.Sprintf(i18n.T("已选 %d 个 Pod"), len(pods))).FontSize(13).FontWeight(600).TextColor(p.ink)
	ui.Box(c).Grow(1)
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
		b := btn(c, p, fmt.Sprintf(i18n.T("%s选中"), i18n.T(action))).Disabled(reason != "" || a.refreshing || a.podAction.busy)
		if reason != "" {
			b.Tooltip(reason)
		}
		if action == k8s.DeletePod {
			b.TextColor(p.signal)
		}
		b.OnClick(func() { a.preparePodBatch(action, applicable) })
	}
	if btn(c, p, i18n.T("取消选择")).Clicked() {
		a.podSel = nil
	}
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
		pageHead(c, p, i18n.T("集群"), i18n.T("节点"), fmt.Sprintf(i18n.T("%d 个 · %d 个就绪"), len(a.nodes), ready), nil)
		table(c, p, &a.nodeState, nodeCols, len(a.nodes), func(i int) {
			n := a.nodes[i]
			state, nameCol := nodeMark(n, p)
			cpu, mem := nodeAllocatable(n)
			row := tableRow(c, p).Label(i18n.T("查看 ") + n.Name).OnClick(func() {
				a.openPage("/node/" + n.Name)
			})
			a.searchRow(row, p, "/nodes", n.Name, "").Children(func() {
				colCell(ui.Row(c), nodeCols, 0).Children(func() { dot(c, state) })
				tableCell(c, nodeCols, 1, n.Name, nameCol).FontWeight(600)
				status := "NotReady"
				if nodeReady(n) {
					status = "Ready"
				}
				if n.Spec.Unschedulable {
					status += " · " + i18n.T("禁调")
					state = p.warn
				}
				tableBadge(c, p, nodeCols, 2, status, state)
				tableCell(c, nodeCols, 3, orDash(nodeRoles(n)), p.ink2)
				tableCell(c, nodeCols, 4, orDash(n.Status.NodeInfo.KubeletVersion), p.ink2)
				tableCell(c, nodeCols, 5, orDash(nodeIP(n)), p.ink2)
				tableCell(c, nodeCols, 6, fmt.Sprint(podsPerNode[n.Name]), p.ink2)
				tableCell(c, nodeCols, 7, cpu+i18n.T(" 核 · ")+mem, p.ink2)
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
	{title: "操作", w: 168},
}

func (a *app) namespaceList(c *ui.Context, p *pal) {
	podsPerNS := a.podsPerNamespace()
	a.nsState.Key = func(i int) any { return a.namespaces[i].Name }
	ui.Column(c).Fill().Children(func() {
		pageHead(c, p, i18n.T("集群"), i18n.T("命名空间"), fmt.Sprintf(i18n.T("%d 个"), len(a.namespaces)), func() {
			btn(c, p, i18n.T("新建命名空间")).OnClick(func() {
				a.createNSModal = createNSModalState{open: true}
			})
		})
		table(c, p, &a.nsState, nsCols, len(a.namespaces), func(i int) {
			ns := a.namespaces[i]
			phase, col := string(ns.Status.Phase), p.good
			if phase == "Terminating" {
				col = p.warn
			} else if phase != "Active" {
				phase, col = i18n.T("未知"), p.mute
			}
			a.searchRow(rowShell(c), p, "/namespaces", ns.Name, "").Children(func() {
				figNamespace.draw(c, p, tableMarkW)
				tableCell(c, nsCols, 1, ns.Name, p.ink).FontWeight(600)
				tableBadge(c, p, nsCols, 2, phase, col)
				tableCell(c, nsCols, 3, fmt.Sprint(podsPerNS[ns.Name]), p.ink2)
				tableCell(c, nsCols, 4, humanAge(ns.CreationTimestamp.Time), p.mute)
				colCell(ui.Row(c).Gap(6), nsCols, 5).Children(func() {
					if btn(c, p, i18n.T("查看 Pod")).Clicked() {
						a.namespace = ns.Name
						a.router.Push("/pods")
					}
					sysNS := ns.Name == "default" || ns.Name == "kube-system" || ns.Name == "kube-public" || ns.Name == "kube-node-lease"
					delBtn := btn(c, p, i18n.T("删除")).TextColor(p.signal).Disabled(a.demoMetrics() || sysNS || phase == "Terminating")
					if sysNS {
						delBtn.Tooltip(i18n.T("系统命名空间不允许直接删除"))
					} else if a.demoMetrics() {
						delBtn.Tooltip(i18n.T("演示模式不执行集群操作"))
					}
					delBtn.OnClick(func() {
						nsName := ns.Name
						a.openGenericConfirm(
							fmt.Sprintf(i18n.T("删除命名空间 · %s"), nsName),
							fmt.Sprintf(i18n.T("将永久删除命名空间 %s 及其下的全部资源（Pod、Service、ConfigMap、Secret 等），操作不可撤销。"), nsName),
							i18n.T("确认删除"), true, nsName, "删除命名空间",
							func(ctx context.Context) (string, error) {
								if err := k8s.DeleteNamespace(ctx, a.client, nsName); err != nil {
									return "", err
								}
								return fmt.Sprintf(i18n.T("已提交删除命名空间 %s"), nsName), nil
							}, nil,
						)
					})
				})
			})
		}, i18n.T("暂无命名空间"))
	})
}

// ============ Pod 详情页 ============

func (a *app) podDetail(c *ui.Context, p *pal, r *ui.Route) {
	name := r.Param("name")
	var pod *corev1.Pod
	for i := range a.pods {
		if a.pods[i].Namespace == r.Param("namespace") && a.pods[i].Name == name {
			pod = &a.pods[i]
			break
		}
	}
	// 用空菜单覆盖框架自带的选区菜单，日志和 YAML 保留独立选区。
	ui.Column(c).Fill().Selectable().ContextMenu(func(*ui.Menu) {}).Children(func() {
		if pod == nil || a.shell.uid != pod.UID {
			a.shell.close()
		}
		if pod == nil {
			ui.Text(c, i18n.T("未找到 Pod：")+name).FontSize(17).FontWeight(700).TextColor(p.ink2).Padding(40, 26)
			return
		}
		// 头：kicker、名字、状态标签；最右是操作与收起按钮。左右边距统一 20pt，与页签和下方卡片对齐。
		ui.Row(c).Gap(14).Padding(14, pageListInset, 12, pageListInset).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Gap(4).Grow(1).MinWidth(0).Children(func() {
				kicker(c, p, "Pod · "+pod.Namespace)
				ui.Row(c).Gap(10).AlignItems(ui.Baseline).Children(func() {
					ui.Text(c, pod.Name).FontSize(22).FontWeight(700).TextColor(p.ink).SingleLine().Shrink(1).Tooltip(pod.Name)
					tag(c, p, podStatusText(*pod), podStatusColor(p, *pod)).Tooltip(a.podStatusHint(pod))
				})
			})
			a.podActions(c, p, pod)
			if iconBtn(c, p, i18n.T("收起"), func(col ui.Color) { ui.Text(c, "×").FontSize(18).TextColor(col) }).Tooltip(i18n.T("收起 · Esc")).Clicked() {
				a.router.Back()
			}
		})

		// 顶部页签和下方内容面板。
		// 概览卡片之间露出工作区底色，其余页签使用实色面板。
		// 切换动画只作用于卡片内的内容层，卡片本身不动，否则整页看着会抖。
		panelBG := p.card
		if a.detailTab == 0 || a.detailTab == 5 {
			panelBG = ui.Transparent
		}
		ui.Column(c).Grow(1).MinHeight(0).Gap(10).Margin(0, pageListInset, 12, pageListInset).Children(func() {
			slideTabs(c, p, &a.detailTab, false, i18n.T("概览"), "YAML", i18n.T("日志"), i18n.T("事件"), i18n.T("关系图"), i18n.T("指标"), i18n.T("终端"), i18n.T("审计"))
			surface := ui.Column(c).Grow(1).MinHeight(0).Radius(11).Background(panelBG).Clip()
			if panelBG != ui.Transparent {
				surface.Border(1, p.hair2)
			}
			surface.Children(func() {
				panel := ui.Column(c).Grow(1).MinHeight(0).Children(func() {
					switch a.detailTab {
					case 1:
						a.yamlPanel(c, p, pod.Namespace, pod.Name)
					case 2:
						a.logPanel(c, p, pod.Namespace, pod.Name)
					case 3:
						a.podEventsPanel(c, p, pod.Namespace, pod.Name)
					case 4:
						a.podMap(c, p, pod)
					case 5:
						a.podMetricsPanel(c, p, pod)
					case 6:
						a.podTerminal(c, p, pod)
					case 7:
						a.podAuditPanel(c, p, pod)
					default:
						a.podOverviewPanel(c, p, pod)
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
func (a *app) podOverviewPanel(c *ui.Context, p *pal, pod *corev1.Pod) {
	ui.Scroll(c).Grow(1).MinHeight(0).Padding(2, 0, cardGap, 0).Gap(cardGap).Children(func() {
		cardRow(c, func() {
			a.podFacts(c, p, pod)
			a.podResources(c, p, pod)
		})
		a.containerCards(c, p, pod)
		cardRow(c, func() {
			podConditions(c, p, pod)
			a.podOwnership(c, p, pod)
		})
		cardRow(c, func() {
			a.podConfig(c, p, pod)
			podScheduling(c, p, pod)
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
func cardRow(c *ui.Context, cards func()) {
	ui.Row(c).Wrap().FillWidth().AlignItems(ui.Stretch).Gap(cardGap).Children(cards)
}

// card 是详情页的一张卡片：外观同概览页卡片，左上角是标题，下面是内容。
// 返回卡片本身，个别卡片可以再改基准宽度。要放在 cardRow 里。
func card(c *ui.Context, p *pal, title string, body func()) ui.Element {
	e := dashboardCard(ui.Column(c), p).Basis(cardBasis).Grow(1).Gap(12)
	e.Children(func() {
		dashboardHeading(c, p, title, nil)
		body()
	})
	return e
}

// subhead 是模块内的小节标题（「Init 容器」「标签」这种）。
func subhead(c *ui.Context, p *pal, s string) {
	ui.Text(c, s).FontSize(11.5).FontWeight(500).TextColor(p.mute).Padding(6, 0, 2, 0)
}

// podFacts 是概况：第一眼要看的运行事实，按固定 4 列排布保证上下对齐。
func (a *app) podFacts(c *ui.Context, p *pal, pod *corev1.Pod) {
	ready, total := podReadyCount(*pod)
	readyCol := podStatusColor(p, *pod)
	card(c, p, i18n.T("概况"), func() {
		ui.Column(c).Gap(cardGap).Children(func() {
			factRow(c, func() {
				if pod.Spec.NodeName != "" {
					factLink(c, p, i18n.T("节点"), pod.Spec.NodeName, a.nodeColor(p, pod.Spec.NodeName), i18n.T("查看节点 ")+pod.Spec.NodeName, func() {
						a.openPage("/nodes")
					})
				} else {
					fact(c, p, i18n.T("节点"), "", p.ink)
				}
				fact(c, p, i18n.T("就绪"), fmt.Sprintf("%d/%d", ready, total), readyCol)
				fact(c, p, i18n.T("重启次数"), fmt.Sprint(podRestarts(*pod)), p.ink)
				factTime(c, p, i18n.T("创建时间"), &pod.CreationTimestamp)
			})
			factRow(c, func() {
				fact(c, p, "Pod IP", pod.Status.PodIP, p.ink)
				fact(c, p, i18n.T("节点 IP"), pod.Status.HostIP, p.ink)
				fact(c, p, i18n.T("服务质量等级（QoS）"), string(pod.Status.QOSClass), p.ink)
				factTime(c, p, i18n.T("启动时间"), pod.Status.StartTime)
			})
			factRow(c, func() {
				fact(c, p, i18n.T("Pod 阶段"), string(pod.Status.Phase), p.ink)
				if pod.Spec.ServiceAccountName == "" {
					fact(c, p, i18n.T("服务账号"), "", p.ink)
				} else {
					factLink(c, p, i18n.T("服务账号"), pod.Spec.ServiceAccountName, p.ink, i18n.T("查看服务账号"), func() {
						a.openMapRef(mapRef{Kind: "ServiceAccount", Namespace: pod.Namespace, Name: pod.Spec.ServiceAccountName})
					})
				}
				fact(c, p, i18n.T("重启策略"), string(pod.Spec.RestartPolicy), p.ink)
				if pod.Status.Reason != "" {
					fact(c, p, i18n.T("原因"), pod.Status.Reason, p.warn)
				} else {
					fact(c, p, i18n.T("命名空间"), pod.Namespace, p.ink)
				}
			})
		})
	})
}

// nodeColor 给节点名着色：Pod 落在没就绪的节点上时标红，一眼看得出卡在哪。
func (a *app) nodeColor(p *pal, name string) ui.Color {
	for i := range a.nodes {
		if a.nodes[i].Name == name && !nodeReady(a.nodes[i]) {
			return p.signal
		}
	}
	return p.ink
}

// factRow 是一行等分排布的键值列，确保同卡片及多容器间上下各列严格对齐。
func factRow(c *ui.Context, facts func()) {
	ui.Row(c).FillWidth().Gap(cardGap).AlignItems(ui.Start).Children(facts)
}

// fact 是「上面一行小字标签、下面一个值」的一格，放在 factRow 里；标签与值均单行省略，悬停看全文。
func fact(c *ui.Context, p *pal, k, v string, col ui.Color) ui.Element {
	if v == "" {
		v = "—"
	}
	return ui.Column(c).Gap(3).Basis(0).Grow(1).MinWidth(0).Children(func() {
		ui.Text(c, k).FontSize(11.5).TextColor(p.mute).SingleLine().Tooltip(k)
		ui.Text(c, v).FontSize(12.5).FontWeight(500).FontFeatures("tnum").TextColor(col).SingleLine().Tooltip(v)
	})
}

// factLink 是可点击跳转的键值格（如概况里的节点名）。
func factLink(c *ui.Context, p *pal, k, v string, col ui.Color, tip string, onClick func()) ui.Element {
	return ui.Column(c).Gap(3).Basis(0).Grow(1).MinWidth(0).AlignItems(ui.Start).Children(func() {
		ui.Text(c, k).FontSize(11.5).TextColor(p.mute).SingleLine().Tooltip(k)
		b := ui.ButtonBase(c).Row().Gap(3).MaxWidthPercent(100).AlignItems(ui.Center).Radius(4).Padding(1, 4).Margin(-1, -4).
			Label(v).Tooltip(tip).OnClick(onClick)
		textCol := col
		if b.Hovered() {
			b.Background(p.hover)
			if textCol == p.ink {
				textCol = p.accent
			}
		}
		b.Children(func() {
			// SingleLine 让文字的最低宽度是省略号而不是最长单词：MinWidth 不约束
			// 这种内容定宽的行，用 MaxLines 的话长节点名会把整行顶出去盖住后面的格子。
			ui.Text(c, v).FontSize(12.5).FontWeight(500).FontFeatures("tnum").TextColor(textCol).SingleLine()
			ui.Text(c, "↗").FontSize(10).TextColor(p.mute).NoWrap()
		})
	})
}

// factTime 是时间类的键值：值写「多久以前」，悬停看完整时间——对着日志和事件查的时候要用。
func factTime(c *ui.Context, p *pal, k string, t *metav1.Time) {
	if t == nil {
		fact(c, p, k, "", p.ink)
		return
	}
	fact(c, p, k, humanAge(t.Time), p.ink).Tooltip(exactTime(t))
}

// exactTime 把时间写成当地的完整时间。
func exactTime(t *metav1.Time) string {
	return t.Local().Format("2006-01-02 15:04:05 MST")
}

// podResources 是资源：实时用量对着请求和上限看，快顶到上限的占比标色。
// 用量读自 metrics-server（a.podUsage），没采到就只列请求和上限。
func (a *app) podResources(c *ui.Context, p *pal, pod *corev1.Pod) {
	u, has := a.podUsage[podKey(pod)]
	cpuUsed, memUsed := int64(u.Cores*1000+.5), u.MemBytes>>20<<20 // 内存用量取整到 Mi，不然会写成一长串字节

	card(c, p, i18n.T("资源"), func() {
		ui.Column(c).Gap(14).Children(func() {
			usageRow(c, p, "CPU", has, cpuUsed, podCPURequest(*pod), podCPULimit(*pod), cpuQuantity, p.green)
			usageRow(c, p, i18n.T("内存"), has, memUsed, podMemRequest(*pod), podMemLimit(*pod), memQuantity, p.blue)
			if !has {
				note := ui.Text(c, i18n.T("暂无用量数据")).FontSize(11).TextColor(p.mute)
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
func usageRow(c *ui.Context, p *pal, name string, hasUsed bool, used, req, limit int64, text func(int64) string, col ui.Color) {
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
	ui.Column(c).Gap(6).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			ui.Text(c, name).FontSize(12.5).FontWeight(600).TextColor(p.ink).Grow(1)
			ui.Text(c, pct).FontSize(12).FontFeatures("tnum").TextColor(pctCol)
		})
		if ratio >= 0 {
			ui.Box(c).Height(7).Radius(4).Background(p.track).Children(func() {
				ui.Box(c).WidthPercent(min(100, ratio*100)).Height(7).Radius(4).Background(col)
			})
		}
		clip(ui.Text(c, detail).FontSize(11.5).TextColor(p.mute)).Tooltip(detail)
	})
}

// cpuQuantity / memQuantity 把毫核、字节写成 Kubernetes 的数量（500m、512Mi）。
func cpuQuantity(milli int64) string {
	return resource.NewMilliQuantity(milli, resource.DecimalSI).String()
}
func memQuantity(b int64) string { return resource.NewQuantity(b, resource.BinarySI).String() }

func containerRow(c *ui.Context, p *pal, pod corev1.Pod, cs corev1.ContainerStatus) {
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
	ui.Row(c).Gap(16).AlignItems(ui.Center).Padding(8, 0).Children(func() {
		ui.Column(c).Gap(4).Grow(1).MinWidth(0).Children(func() {
			ui.Text(c, cs.Name).FontSize(13).FontWeight(600).TextColor(p.ink).SingleLine()
			ui.Text(c, image).FontSize(11.5).TextColor(p.mute).SingleLine().TruncateMiddle().Tooltip(image)
			if note := containerNote(cs); note != "" {
				line := ui.Text(c, note).FontSize(11.5).TextColor(col).SingleLine().Tooltip(note)
				if col == p.signal {
					line.AlignSelf(ui.Start).MaxWidthPercent(100).Padding(4, 8).Radius(6).
						FontWeight(500).Background(p.card.Mix(col, .10))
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
				clip(ui.Text(c, last).FontSize(11.5).FontWeight(lastWeight).TextColor(lastCol)).Tooltip(tip)
			}
			if ct != nil {
				if probes, tip := probeLine(ct); probes != "" {
					clip(ui.Text(c, probes).FontSize(11.5).TextColor(p.mute)).Tooltip(tip)
				}
			}
		})
		// 超长状态在标签内裁剪，悬停可查看完整原因；
		// 状态标签右对齐并配合定宽的重启与就绪列，使多容器行上下对齐。
		ui.Column(c).MaxWidth(200).Shrink(0).Clip().AlignItems(ui.End).Children(func() { tag(c, p, st, col).Tooltip(st) })
		ui.Text(c, i18n.T("重启 ")+strconv.Itoa(int(cs.RestartCount))).FontSize(12).FontFeatures("tnum").TextColor(p.ink2).Width(64).Shrink(0).NoWrap().TextAlign(ui.End)
		ui.Row(c).Width(56).Shrink(0).Gap(6).AlignItems(ui.Center).Children(func() {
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
func podConditions(c *ui.Context, p *pal, pod *corev1.Pod) {
	conds := append([]corev1.PodCondition(nil), pod.Status.Conditions...)
	sort.SliceStable(conds, func(i, j int) bool { return condRank[conds[i].Type] < condRank[conds[j].Type] })
	card(c, p, i18n.T("Pod 状态条件"), func() {
		if len(conds) == 0 {
			ui.Text(c, i18n.T("尚未上报 Pod 状态条件")).FontSize(12).TextColor(p.mute)
		}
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
			clip(ui.Text(c, string(cond.Type)).FontSize(12.5).FontWeight(600).TextColor(p.ink)).Width(168).Shrink(0).Tooltip(string(cond.Type))
			ui.Text(c, string(cond.Status)).FontSize(12).FontFeatures("tnum").TextColor(p.mute).Width(48).Shrink(0)
			// 状况是什么时候翻的：悬停看完整时间。
			ui.Text(c, age).FontSize(12).FontFeatures("tnum").TextColor(p.ink2).Width(64).Shrink(0).Tooltip(exactTime(&cond.LastTransitionTime))
			if cond.Reason != "" {
				ui.Row(c).Grow(1).MinWidth(0).ClipX().Children(func() {
					tag(c, p, cond.Reason, col).Tooltip(cond.Reason)
				})
			}
		})
		if cond.Message != "" {
			ui.Text(c, cond.Message).FontSize(11.5).TextColor(p.mute).MaxLines(1).Ellipsis("…").Tooltip(cond.Message).Padding(0, 0, 0, 20)
		}
	})
}

// podOwnership 是归属：谁创建的它（控制器）、标签和注解。
func (a *app) podOwnership(c *ui.Context, p *pal, pod *corev1.Pod) {
	if len(pod.OwnerReferences) == 0 && len(pod.Labels) == 0 && len(pod.Annotations) == 0 && pod.UID == "" && pod.ResourceVersion == "" {
		return
	}
	card(c, p, i18n.T("所属控制器与元数据"), func() {
		for _, ref := range pod.OwnerReferences {
			label := ref.Kind + " / " + ref.Name
			if ref.Kind == "ReplicaSet" || ref.Kind == "Deployment" {
				kvLink(c, p, i18n.T("控制器"), label, i18n.T("查看部署"), func() { a.openPage("/deployments") })
			} else {
				kvLine(c, p, i18n.T("控制器"), label)
			}
		}
		if pod.UID != "" {
			kvLine(c, p, "UID", string(pod.UID))
		}
		if pod.ResourceVersion != "" {
			kvLine(c, p, i18n.T("资源版本"), pod.ResourceVersion)
		}
		if manager := pod.Labels["app.kubernetes.io/managed-by"]; manager != "" {
			kvLine(c, p, i18n.T("管理工具"), manager)
		}
		if len(pod.Labels) > 0 {
			subhead(c, p, i18n.T("标签"))
			ui.Row(c).Wrap().Gap(6).Children(func() {
				for _, k := range sortedKeys(pod.Labels) {
					v := pod.Labels[k]
					pair := k + "=" + v
					// Shrink(1)：ButtonBase 默认 Shrink(0)，超长芯片不能收缩会整块顶出卡片；
					// 配合 SingleLine 的键值，放不下就按内容比例省略。
					chip := ui.ButtonBase(c).Row().Shrink(1).Gap(4).Padding(3, 8).Radius(6).Background(p.paper2).Border(1, p.hair).
						AlignItems(ui.Center).Tooltip(i18n.T("点击复制 ") + pair).OnClick(func() {
						c.WriteClipboard(pair)
						a.notice = i18n.T("已复制 ") + pair
					})
					if chip.Hovered() {
						chip.BorderColor(p.mute)
					}
					chip.Children(func() {
						// SingleLine 而不是 NoWrap：超长的键或值要能省略，
						// NoWrap 的最低宽度是整行，放不下会把整块芯片顶出卡片。
						ui.Text(c, k).FontSize(11.5).TextColor(p.mute).SingleLine()
						ui.Text(c, "=").FontSize(11).TextColor(p.mute.Alpha(.6)).NoWrap()
						ui.Text(c, v).FontSize(11.5).FontWeight(500).TextColor(p.ink).SingleLine()
					})
				}
			})
		}
		if len(pod.Annotations) > 0 {
			subhead(c, p, i18n.T("注解"))
			for _, k := range sortedKeys(pod.Annotations) {
				value := pod.Annotations[k]
				if k == "kubectl.kubernetes.io/last-applied-configuration" {
					value = i18n.T("完整配置见 YAML")
				}
				kvLine(c, p, k, value)
			}
		}
	})
}

// kvLink 是可点击跳转的一行键值。
func kvLink(c *ui.Context, p *pal, k, v, tip string, onClick func()) {
	ui.Row(c).Gap(12).Padding(2, 0).AlignItems(ui.Center).Children(func() {
		ui.Text(c, k).FontSize(12).TextColor(p.mute).WidthPercent(42).MaxWidth(230).Shrink(0).MaxLines(1).Ellipsis("…").Tooltip(k)
		b := ui.ButtonBase(c).Row().Gap(4).AlignItems(ui.Center).Radius(4).Padding(1, 5).Margin(-1, -5).Grow(1).MinWidth(0).Justify(ui.Start).
			Tooltip(tip).OnClick(onClick)
		col := p.ink
		if b.Hovered() {
			b.Background(p.hover)
			col = p.accent
		}
		b.Children(func() {
			// 同 factLink：SingleLine 才能把长名字缩进按钮里，MaxLines 的最低宽度是
			// 最长单词，放不下会把箭头顶到卡片外。
			ui.Text(c, orDash(v)).FontSize(12).FontFeatures("tnum").TextColor(col).SingleLine()
			ui.Text(c, "↗").FontSize(10).TextColor(p.mute).NoWrap()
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
func kvLine(c *ui.Context, p *pal, k, v string) {
	kvLineWithTip(c, p, k, v, k)
}

func kvLineWithTip(c *ui.Context, p *pal, k, v, tip string) {
	ui.Row(c).Gap(12).Padding(2, 0).AlignItems(ui.Baseline).Children(func() {
		ui.Text(c, k).FontSize(12).TextColor(p.mute).WidthPercent(42).MaxWidth(230).Shrink(0).MaxLines(1).Ellipsis("…").Tooltip(tip)
		ui.Text(c, orDash(v)).FontSize(12).FontFeatures("tnum").TextColor(p.ink).Grow(1).MinWidth(0).MaxLines(1).Ellipsis("…").Tooltip(v)
	})
}

// podConfig 是卷与配置：挂了哪些卷、挂在哪个容器的什么路径，环境变量引用了哪些
// ConfigMap 和 Secret。只列来源名，不展示环境变量的值——那里面常有密钥。
func (a *app) podConfig(c *ui.Context, p *pal, pod *corev1.Pod) {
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
	card(c, p, i18n.T("卷与配置"), func() {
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
				kvLink(c, p, src, mounts, i18n.T("前往配置页查看 ")+query, func() {
					a.openPage("/config")
					a.loadBrowser("/config", catalogPages["/config"].kinds[kindIdx], pod.Namespace, query)
				})
			} else {
				kvLine(c, p, src, mounts)
			}
		}
		if len(envs) > 0 {
			kvLine(c, p, i18n.T("环境变量引用"), strings.Join(envs, " · "))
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
		grace = strconv.FormatInt(*s.TerminationGracePeriodSeconds, 10) + i18n.T(" 秒")
	}
	card(c, p, i18n.T("调度"), func() {
		ui.Column(c).Gap(12).Children(func() {
			factRow(c, func() {
				fact(c, p, i18n.T("调度器"), s.SchedulerName, p.ink)
				fact(c, p, i18n.T("优先级"), prio, p.ink)
				fact(c, p, i18n.T("DNS 策略"), string(s.DNSPolicy), p.ink)
				fact(c, p, i18n.T("终止宽限期"), grace, p.ink)
			})
			if s.RuntimeClassName != nil {
				kvLine(c, p, i18n.T("运行时类"), *s.RuntimeClassName)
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
				kvLine(c, p, i18n.T("与宿主机共享的命名空间"), strings.Join(hosts, " / "))
			}
			for _, k := range sortedKeys(s.NodeSelector) {
				kvLine(c, p, i18n.T("节点标签要求 ")+k, s.NodeSelector[k])
			}
			for _, t := range s.Tolerations {
				kvLineWithTip(c, p, i18n.T("节点污点容忍规则"), tolerationText(t), tolerationHint(t))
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
func panelNote(c *ui.Context, p *pal, s string, col ui.Color) {
	ui.Column(c).FillWidth().Grow(1).Children(func() {
		ui.Text(c, s).FontSize(12.5).TextColor(col).Padding(40, 0).TextAlign(ui.Center).FillWidth()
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

func (a *app) logPanel(c *ui.Context, p *pal, ns, podName string) {
	var pod corev1.Pod
	for i := range a.pods {
		if a.pods[i].Namespace == ns && a.pods[i].Name == podName {
			pod = a.pods[i]
			break
		}
	}
	containers := make([]string, 0, len(pod.Spec.InitContainers)+len(pod.Spec.Containers)+len(pod.Spec.EphemeralContainers))
	for _, container := range pod.Spec.InitContainers {
		if !slices.Contains(containers, container.Name) {
			containers = append(containers, container.Name)
		}
	}
	for _, container := range pod.Spec.Containers {
		if !slices.Contains(containers, container.Name) {
			containers = append(containers, container.Name)
		}
	}
	for _, ct := range pod.Spec.EphemeralContainers {
		if !slices.Contains(containers, ct.Name) {
			containers = append(containers, ct.Name)
		}
	}
	options := containers
	if len(containers) > 1 {
		options = append([]string{allLogContainers}, containers...)
	}
	if len(options) > 0 && !slices.Contains(options, a.logContainer) {
		a.logContainer = options[0]
		a.logCache = podDetailCache{}
		a.stopLogStream()
	}
	if a.logTail <= 0 {
		a.logTail = 500
	}
	aggregated := a.logContainer == allLogContainers && len(containers) > 1
	opts := a.currentLogOpts(aggregated)
	var logText string
	var logErr error
	var logLoading bool
	switch {
	case aggregated:
		a.stopLogStream()
		logText, logErr = a.podAllLogsOpts(ns, podName, containers, opts)
	case a.win != nil && !a.demoMetrics() && opts.follow && !opts.previous:
		logText, logErr, logLoading = a.ensureLogStream(ns, podName, a.logContainer, opts)
	default:
		a.stopLogStream()
		logText, logErr = a.podLogsOpts(ns, podName, a.logContainer, opts)
	}
	var lines []string
	if logErr == nil && logText != "" {
		lines = a.filteredLogs(logText)
	}
	toggleChip := func(label string, active, disabled bool, tip string, onClick func()) {
		b := ui.ButtonBase(c).Padding(4, 9).Radius(6).Label(label).Disabled(disabled).Tooltip(tip).OnClick(onClick)
		col, weight := p.ink2, 500
		if active {
			b.Background(p.active).Border(1, p.accent.Alpha(.45))
			col, weight = p.accent, 600
		} else {
			bg := p.card
			if b.Hovered() {
				bg = p.hover
			}
			b.Background(bg).Border(1, p.hair2)
		}
		b.Children(func() {
			ui.Text(c, label).FontSize(11.5).FontWeight(weight).TextColor(col).NoWrap()
		})
	}
	ui.Row(c).Gap(10).Padding(10, diagnosticInset, 8, diagnosticInset).
		AlignItems(ui.Center).Shrink(0).Children(func() {
		if len(options) > 1 {
			selected := a.logContainer
			if dropDown(c, p, &selected, options, i18n.T("日志容器")).Changed() {
				a.logContainer = selected
				a.logCache = podDetailCache{}
				a.stopLogStream()
			}
		}
		searchField(c, p, &a.logSearch, i18n.T("搜索日志"), i18n.T("搜索日志"))
		seg(c, p, &a.logLevel, i18n.T("全部"), i18n.T("仅警告/错误")).Label(i18n.T("日志级别"))
		ui.Box(c).Grow(1).MinWidth(0)
		orderLabel := i18n.T("最新在前")
		if a.logChronological {
			orderLabel = i18n.T("最早在前")
		}
		if btn(c, p, orderLabel).Tooltip(i18n.T("切换日志排序")).Clicked() {
			a.logChronological = !a.logChronological
		}
		if btn(c, p, i18n.T("复制")).Disabled(len(lines) == 0).Tooltip(i18n.T("复制当前显示的日志")).Clicked() {
			c.WriteClipboard(formatLogsForCopy(lines, aggregated))
			a.notice = fmt.Sprintf(i18n.T("已复制 %d 行日志"), len(lines))
		}
		btn(c, p, i18n.T("导出")).Disabled(len(lines) == 0).Tooltip(i18n.T("导出当前显示的日志到文件")).OnClick(func() {
			a.exportLogs(fmt.Sprintf("%s-%s.log", ns, podName), formatLogsForCopy(lines, aggregated))
		})
	})
	ui.Row(c).Wrap().Gap(8).Padding(0, diagnosticInset, 9, diagnosticInset).
		BorderWidth(0, 0, 1, 0).BorderColor(p.hair2).
		AlignItems(ui.Center).Shrink(0).Children(func() {
		toggleChip(i18n.T("上次容器"), a.logPrevious, false, i18n.T("查看容器上一次终止前的日志（--previous）"), func() {
			a.logPrevious = !a.logPrevious
			a.logCache = podDetailCache{}
			a.stopLogStream()
		})
		followLabel := i18n.T("实时跟踪")
		if !a.logFollow || a.logPrevious {
			followLabel = i18n.T("已暂停")
		}
		toggleChip(followLabel, a.logFollow && !a.logPrevious, a.logPrevious, i18n.T("开启或暂停实时流式跟踪日志（Follow）"), func() {
			a.logFollow = !a.logFollow
			a.logCache = podDetailCache{}
			a.stopLogStream()
		})
		tailLabel := fmt.Sprintf(i18n.T("%d 行"), a.logTail)
		tailOpts := []string{i18n.T("200 行"), i18n.T("500 行"), i18n.T("1000 行"), i18n.T("5000 行")}
		tailVals := []int64{200, 500, 1000, 5000}
		if dropDown(c, p, &tailLabel, tailOpts, i18n.T("日志行数")).Changed() {
			for i, opt := range tailOpts {
				if opt == tailLabel {
					a.logTail = tailVals[i]
					a.logCache = podDetailCache{}
					a.stopLogStream()
					break
				}
			}
		}
		sinceOpts := []string{i18n.T("全部时间"), i18n.T("最近 15 分钟"), i18n.T("最近 1 小时"), i18n.T("最近 6 小时")}
		sinceVals := []int64{0, 900, 3600, 21600}
		sinceLabel := sinceOpts[0]
		for i, v := range sinceVals {
			if v == a.logSince {
				sinceLabel = sinceOpts[i]
				break
			}
		}
		if dropDown(c, p, &sinceLabel, sinceOpts, i18n.T("日志时间范围")).Changed() {
			for i, opt := range sinceOpts {
				if opt == sinceLabel {
					a.logSince = sinceVals[i]
					a.logCache = podDetailCache{}
					a.stopLogStream()
					break
				}
			}
		}
		toggleChip(i18n.T("时间戳"), a.logShowTimestamps || aggregated, aggregated, i18n.T("显示服务端 RFC3339 时间戳"), func() {
			a.logShowTimestamps = !a.logShowTimestamps
			a.logCache = podDetailCache{}
			a.stopLogStream()
		})
		toggleChip(i18n.T("自动换行"), a.logWrap, false, i18n.T("切换长日志自动换行"), func() {
			a.logWrap = !a.logWrap
		})
		ui.Box(c).Grow(1)
		btn(c, p, i18n.T("刷新")).Tooltip(i18n.T("重新拉取日志")).OnClick(func() {
			a.logCache = podDetailCache{}
			a.stopLogStream()
		})
	})

	switch {
	case logErr != nil:
		panelNote(c, p, i18n.T("读取日志失败：")+logErr.Error(), p.signal)
		return
	case logLoading && logText == "":
		panelNote(c, p, i18n.T("正在读取日志…"), p.mute)
		return
	case logText == "":
		panelNote(c, p, i18n.T("（无日志输出）"), p.mute)
		return
	}
	hasTS := false
	for _, ln := range lines {
		_, body := splitLogContainer(ln, aggregated)
		if ts, _, _ := parseLogLine(body); ts != "" {
			hasTS = true
			break
		}
	}
	query := strings.TrimSpace(a.logSearch)
	ui.List(c, &a.logState, len(lines), func(i int) { logLineWrap(c, p, lines[i], query, hasTS, aggregated, a.logWrap) }).
		Grow(1).MinHeight(0).Padding(4, diagnosticInset, 16, diagnosticInset).Selectable().Children(func() {
		if len(lines) == 0 {
			ui.Text(c, i18n.T("没有符合条件的日志")).FontSize(12.5).TextColor(p.mute).Padding(40, 0).TextAlign(ui.Center).FillWidth()
		}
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
func containerBadgeColor(p *pal, name string) ui.Color {
	palette := []ui.Color{p.accent, p.good, p.warn, ui.Hex("#a78bfa")}
	if !p.dark {
		palette[3] = ui.Hex("#7c3aed")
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

func logLine(c *ui.Context, p *pal, ln, query string, showTS, aggregated bool) {
	logLineWrap(c, p, ln, query, showTS, aggregated, true)
}

// logLineWrap 是一行日志：时间淡掉，级别着色，汇总模式下左侧带容器来源列，正文支持搜索高亮与换行切换。
func logLineWrap(c *ui.Context, p *pal, ln, query string, showTS, aggregated, wrap bool) {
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
	ui.Row(c).Gap(12).Padding(5, 4).BorderWidth(0, 0, 1, 0).BorderColor(p.hair2).AlignItems(ui.Baseline).Children(func() {
		if aggregated {
			col := containerBadgeColor(p, container)
			clip(ui.Text(c, container).Font(codeFont).FontSize(11).FontWeight(600).TextColor(col)).
				Width(116).Shrink(0).Tooltip(container)
		}
		if showTS {
			ui.Text(c, ts).Font(codeFont).FontSize(11.5).FontFeatures("tnum").TextColor(p.mute).Width(112).Shrink(0)
		}
		if level != "" {
			ui.Text(c, level).Font(codeFont).FontSize(11.5).FontWeight(700).TextColor(tagCol).Width(52).Shrink(0)
		}
		rt := ui.RichText(c, highlightSpans(msg, query, textCol, p.accent)...).
			Font(codeFont).FontSize(11.5).LineHeight(1.5).TextColor(textCol).Grow(1).Shrink(1).MinWidth(0)
		if !wrap {
			rt.SingleLine()
		}
	})
}

// highlightSpans 把 s 按关键词（不区分大小写）切开，命中部分用 hi 着色加粗。
func highlightSpans(s, query string, base, hi ui.Color) []ui.Span {
	if query == "" {
		return []ui.Span{{Text: s, Color: base}}
	}
	lower, q := strings.ToLower(s), strings.ToLower(query)
	spans := []ui.Span{}
	for start := 0; start <= len(s); {
		i := strings.Index(lower[start:], q)
		if i < 0 {
			return append(spans, ui.Span{Text: s[start:], Color: base})
		}
		i += start
		if i > start {
			spans = append(spans, ui.Span{Text: s[start:i], Color: base})
		}
		spans = append(spans, ui.Span{Text: s[i : i+len(q)], Color: hi, Weight: 700})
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

// readContainerLogs 拉取单个容器的日志。
func (a *app) readContainerLogs(ctx context.Context, ns, name, container string, timestamps bool) (string, error) {
	return a.readContainerLogsOpts(ctx, ns, name, container, logFetchOpts{tail: 500, timestamps: timestamps})
}

func (a *app) readContainerLogsOpts(ctx context.Context, ns, name, container string, opts logFetchOpts) (string, error) {
	rc, err := a.client.PodLogs(ctx, ns, name, opts.k8sOptions(container, false))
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

// podLogs 拉取并缓存 Pod 日志文本（最近 500 行）。
func (a *app) podLogs(ns, name string, selected ...string) (string, error) {
	container := ""
	if len(selected) > 0 {
		container = selected[0]
	}
	return a.podLogsOpts(ns, name, container, logFetchOpts{tail: 500})
}

func (a *app) podLogsOpts(ns, name, container string, opts logFetchOpts) (string, error) {
	return a.cachedDetail(&a.logCache, ns, name+"#"+container+"|"+opts.cacheTag(), func() (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		raw, err := a.readContainerLogsOpts(ctx, ns, name, container, opts)
		if err != nil {
			return "", err
		}
		if opts.timestamps {
			lines := strings.Split(strings.TrimRight(raw, "\n"), "\n")
			for i, ln := range lines {
				if ln == "" {
					continue
				}
				_, _, disp := parseMergedLogTimestamp(ln)
				lines[i] = disp
			}
			return strings.Join(lines, "\n") + "\n", nil
		}
		return raw, nil
	})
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
func (a *app) podAllLogs(ns, name string, containers []string) (string, error) {
	return a.podAllLogsOpts(ns, name, containers, logFetchOpts{tail: 500, timestamps: true})
}

func (a *app) podAllLogsOpts(ns, name string, containers []string, opts logFetchOpts) (string, error) {
	opts.timestamps = true
	return a.cachedDetail(&a.logCache, ns, name+"#"+allLogContainers+"|"+opts.cacheTag(), func() (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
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
				text, err := a.readContainerLogsOpts(ctx, ns, name, container, opts)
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

// yamlSpans 把一行 YAML 拆成带颜色的 span：键名蓝色，带内容块的键加粗；冒号和
// 列表横线淡化；引号字符串绿，数字和 k8s 用量（100m、128Mi）橙，布尔和空值红，
// 注释淡掉；其余是正文的颜色。
func yamlSpans(line string, p *pal) []ui.Span {
	spans := make([]ui.Span, 0, 4)
	lead := len(line) - len(strings.TrimLeft(line, " \t"))
	if lead > 0 {
		spans = append(spans, ui.Span{Text: line[:lead]})
	}
	body, tail := line[lead:], ""
	if ci := yamlCommentAt(body); ci >= 0 {
		body, tail = body[:ci], body[ci:]
	}
	// 行尾空格并入尾部的注释，值里不留空格。
	if n := len(body) - len(strings.TrimRight(body, " \t")); n > 0 {
		tail, body = body[len(body)-n:]+tail, body[:len(body)-n]
	}
	// 列表项「- 」：空格跟着横线走。
	if d := yamlDash(body); d > 0 {
		spans = append(spans, ui.Span{Text: body[:d], Color: p.mute})
		body = body[d:]
	}
	// 键值：第一个引号外的「键:」之前为键；冒号和它后面的空格淡化，不染色到值。
	if colon := yamlColon(body); colon >= 0 {
		rest, val := body[colon+1:], strings.TrimLeft(body[colon+1:], " ")
		weight := 500
		if val == "" || isYAMLBlock(val) {
			weight = 600 // 值空着：内容块跟在下面
		}
		spans = append(spans, ui.Span{Text: body[:colon], Color: p.key, Weight: weight},
			ui.Span{Text: ":" + rest[:len(rest)-len(val)], Color: p.mute})
		body = val
	}
	if body != "" {
		spans = append(spans, yamlValueSpan(body, p))
	}
	if tail != "" {
		spans = append(spans, ui.Span{Text: tail, Color: p.mute})
	}
	return spans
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

// yamlValueSpan 给一个标量值着色：引号字符串绿，数字和 k8s 用量橙，布尔和空值红，
// 块标量记号（| >）淡化，其余不着。
func yamlValueSpan(v string, p *pal) ui.Span {
	s := ui.Span{Text: v}
	switch {
	case yamlQuoted(v):
		s.Color = p.good
	case strings.EqualFold(v, "true"), strings.EqualFold(v, "false"), strings.EqualFold(v, "null"), v == "~":
		s.Color = p.signal
	case isYAMLNumber(v):
		s.Color = p.warn
	case isYAMLBlock(v):
		s.Color = p.mute
	}
	return s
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
func (a *app) yamlView(c *ui.Context, p *pal, y, query string) {
	ls := yamlTree(y)
	query = strings.ToLower(strings.TrimSpace(query))
	numW := float32(0)
	if query == "" {
		numW = yamlLineNumWidth(len(ls))
	}
	ui.ScrollBoth(c).Grow(1).MinHeight(0).MinWidth(0).Padding(8, diagnosticInset, 16, diagnosticInset).Selectable().Children(func() {
		// 折叠箭头是一组：Tab 进出一次，上下键在箭头之间移动；MinWidthPercent(100) 让行悬停高亮横贯整页。
		ui.Column(c).MinWidthPercent(100).FocusGroup(ui.Vertical).Children(func() { a.yamlNodes(c, p, ls, "", 0, len(ls), query, numW) })
	})
}

// yamlNodes 渲染 lo 到 hi 之间的行；path 是它们所在节点的路径。
func (a *app) yamlNodes(c *ui.Context, p *pal, ls []yamlLine, path string, lo, hi int, query string, numW float32) {
	seq := 0 // 没有键名的行（列表项等）在路径里用序号
	for i := lo; i < hi; i = ls[i].block {
		name := ls[i].key
		if name == "" {
			name = strconv.Itoa(seq)
			seq++
		}
		a.yamlRow(c, p, ls, i, path+"/"+name, query, numW)
	}
}

// yamlRow 渲染一行：左侧是行号与折叠槽（展开态悬停显示、收起态常驻），右侧是正文；
// 整行悬停有极淡高亮，把左侧折叠槽与深缩进键连成一条视觉线。
func (a *app) yamlRow(c *ui.Context, p *pal, ls []yamlLine, i int, path string, query string, numW float32) {
	ln, end := ls[i], ls[i].block
	// 只有搜索之外的、内容够多的块才给箭头：搜索结果不成结构，一两行的块折叠了也省不了什么。
	branch := query == "" && end-i-1 >= yamlFoldMin
	var progress float32
	open := a.yamlOpen(path)
	c.Key(i)
	row := ui.Row(c).AlignItems(ui.Stretch).Radius(4)
	rowHover := row.Hovered()
	if rowHover {
		row.Background(p.hover.Alpha(.6))
	}
	row.Children(func() {
		if numW > 0 {
			numCol := p.mute.Alpha(.45)
			if rowHover || (branch && !*open) {
				numCol = p.mute
			}
			ui.Text(c, strconv.Itoa(i+1)).Font(codeFont).FontSize(10.5).LineHeight(1.65).FontFeatures("tnum").
				TextColor(numCol).Width(numW).Padding(0, 6, 0, 2).TextAlign(ui.End).Shrink(0).Unselectable()
		}
		gutter := ui.Row(c).Width(yamlGutter).Shrink(0).AlignItems(ui.Stretch).Justify(ui.Center)
		if numW > 0 {
			gutter.Margin(0, 10, 0, 0).Padding(0, 3, 0, 0).BorderWidth(0, 1, 0, 0).BorderColor(p.hair2)
		}
		gutter.Children(func() {
			if !branch {
				return
			}
			c.Key(path)
			tr := ui.CollapsibleBase(c, open).Trigger.Grow(1).Radius(4).Center().Label(strings.TrimSpace(ln.text))
			if *open {
				if tr.Shortcut(0, ui.KeyLeft) {
					*open = false
				}
			} else if tr.Shortcut(0, ui.KeyRight) {
				*open = true
			}
			var target float32
			if *open {
				target = 1
			}
			progress = tr.AnimateTo("折叠", target, ui.Animation{Duration: yamlFoldDuration, Ease: ui.EaseInOut})
			show := progress < 1 || !*open || rowHover || tr.Hovered() || tr.Focused()
			col := p.mute.Alpha(0)
			switch {
			case !*open:
				col = p.accent
			case tr.Focused():
				col = p.accent
			case tr.Hovered():
				col = p.ink
			case rowHover:
				col = p.mute.Alpha(.85)
			default:
				col = p.accent.Alpha(1 - progress)
			}
			if tr.Hovered() {
				tr.Background(p.hair2)
			}
			if show {
				tr.Children(func() {
					// 收起时指向右，随展开进度转向下；小巧纤细圆角，减少多节点视觉噪音。
					ui.Box(c).Size(10, 10).Rotate(90 * progress).Draw(func(pt *ui.Painter, r ui.Rect) {
						chev := new(ui.Path).
							MoveTo(r.X+3.4, r.Y+2.3).
							LineTo(r.X+6.8, r.Y+5.0).
							LineTo(r.X+3.4, r.Y+7.7).
							Cap(ui.RoundCap).Join(ui.RoundJoin)
						pt.StrokePath(chev, 1.3, col)
					})
				})
			}
		})
		spans := yamlSpans(ln.text, p)
		if ln.verbatim {
			spans = []ui.Span{{Text: ln.text, Color: p.good}}
		}
		if query != "" {
			spans = yamlHits(spans, query, p)
		}
		ui.RichText(c, spans...).Font(codeFont).FontSize(11.5).LineHeight(1.5).TextColor(p.ink2).SingleLine()
		if branch && (!*open || progress < 1) {
			// 胶囊不加上下外边距并限高至行高以内，避免不同平台字体下显隐时撑高标题行。
			pill := ui.Row(c).Height(17).Margin(0, 0, 0, 8).Padding(0, 6).Radius(4).Background(p.paper2).Border(1, p.hair).
				AlignItems(ui.Center).Opacity(1 - progress).Unselectable().Tooltip(i18n.T("点击展开"))
			pillCol := p.mute
			if pill.Hovered() {
				pill.Background(p.active).BorderColor(p.accent.Alpha(.45))
				pillCol = p.accent
			}
			if pill.Clicked() {
				*open = true
			}
			pill.Children(func() {
				ui.RichText(c, ui.Span{Text: fmt.Sprintf(i18n.T("⋯ %d 行"), end-i-1)}).
					FontSize(10.5).LineHeight(1.4).TextColor(pillCol).SingleLine().Unselectable()
			})
		}
	})
	switch {
	case end > i+1 && !branch:
		// 没有箭头（搜索结果，或内容太少）：内容块直接跟在这一行下面。
		a.yamlNodes(c, p, ls, path, i+1, end, query, numW)
	case branch:
		if *open || progress > 0 {
			// 内层始终按正文自然高度排版，只改变外层裁剪高度，避免文字跟着滑动。
			c.Key("yaml-panel-" + strconv.Itoa(i))
			clip := ui.Column(c).Shrink(0)
			clip.Children(func() {
				body := ui.Column(c).Shrink(0)
				body.Children(func() { a.yamlNodes(c, p, ls, path, i+1, end, query, numW) })
				if progress < 1 {
					clip.ClipY().Height(body.Bounds().H * progress)
					body.Opacity(progress)
				}
			})
		}
	}
}

// yamlHits 给搜索命中的片段加底色，文字的颜色和字重不变。
func yamlHits(spans []ui.Span, query string, p *pal) []ui.Span {
	out := make([]ui.Span, 0, 2*len(spans))
	for _, s := range spans {
		for _, part := range highlightSpans(s.Text, query, s.Color, s.Color) {
			// highlightSpans 把命中段的字重记为 700，这里换成底色。
			if part.Weight == 700 {
				part.Background, part.Radius = p.accent.Alpha(.28), 3
			}
			part.Weight = s.Weight
			out = append(out, part)
		}
	}
	return out
}

// yamlPanel 是 Pod 的 YAML：等宽字体，可以选中复制，也支持编辑、规范检查与 kubectl apply。
// ⌘F 在工具栏原位展开查找框（不遮挡按钮），显示命中行数；Esc 关闭。
func (a *app) yamlPanel(c *ui.Context, p *pal, ns, podName string) {
	if a.yamlEdit.active && a.yamlEdit.key != ns+"/"+podName {
		a.yamlEdit = podYAMLEditState{}
	}
	if a.yamlEdit.active {
		a.yamlEditPanel(c, p, ns, podName)
		return
	}
	if c.Shortcut(ui.Cmd, ui.KeyF) {
		a.yamlFindOpen = true
		a.yamlFindFocus.SelectAll()
	}
	y, yErr := a.podYAMLText(ns, podName)
	if yErr != nil {
		panelNote(c, p, i18n.T("读取 YAML 失败：")+yErr.Error(), p.signal)
		return
	}
	query := ""
	if a.yamlFindOpen {
		query = a.yamlSearch
	}
	filtered := filterYAML(y, query)
	hits := countYAMLHits(y, query)
	ls := yamlTree(y)
	topPaths, allPaths := yamlBranchPaths(ls)
	allCollapsed := len(topPaths) > 0
	for _, path := range topPaths {
		if *a.yamlOpen(path) {
			allCollapsed = false
			break
		}
	}
	ui.Row(c).Gap(8).Padding(10, diagnosticInset, 10, diagnosticInset).
		BorderWidth(0, 0, 1, 0).BorderColor(p.hair2).
		AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, "Pod YAML").FontSize(12).FontWeight(600).TextColor(p.mute).Grow(1).NoWrap()
		if a.yamlFindOpen {
			searchField(c, p, &a.yamlSearch, i18n.T("搜索 YAML"), i18n.T("搜索 YAML")).Bind(&a.yamlFindFocus)
			if strings.TrimSpace(query) != "" {
				ui.Text(c, fmt.Sprintf(i18n.T("命中 %d 行"), hits)).FontSize(11).FontFeatures("tnum").TextColor(p.mute).NoWrap()
			}
			if iconBtn(c, p, i18n.T("关闭查找"), func(col ui.Color) { ui.Text(c, "×").FontSize(16).TextColor(col) }).Tooltip(i18n.T("关闭查找 · Esc")).Clicked() {
				a.yamlFindOpen = false
			}
		} else {
			if len(topPaths) > 0 {
				foldLabel := i18n.T("全部收起")
				if allCollapsed {
					foldLabel = i18n.T("全部展开")
				}
				if btn(c, p, foldLabel).Clicked() {
					if allCollapsed {
						for _, path := range allPaths {
							*a.yamlOpen(path) = true
						}
					} else {
						for _, path := range topPaths {
							*a.yamlOpen(path) = false
						}
					}
				}
			}
			if btn(c, p, i18n.T("查找")).Tooltip(i18n.T("查找 · ⌘F")).Clicked() {
				a.yamlFindOpen = true
				a.yamlFindFocus.SelectAll()
			}
		}
		if btn(c, p, i18n.T("复制 YAML")).Clicked() {
			c.WriteClipboard(y)
			a.notice = i18n.T("YAML 已复制")
		}
		btn(c, p, i18n.T("编辑")).Disabled(a.podAction.busy || a.yamlEdit.busy).Tooltip(i18n.T("编辑 Pod YAML 并通过 kubectl apply 应用")).OnClick(func() {
			a.beginPodYAMLEdit(c, ns, podName, y)
		})
	})
	if filtered == "" {
		panelNote(c, p, i18n.T("没有匹配「")+strings.TrimSpace(query)+i18n.T("」的行"), p.mute)
	} else {
		a.yamlView(c, p, filtered, query)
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
func (a *app) podEventsPanel(c *ui.Context, p *pal, ns, podName string) {
	var evs []*corev1.Event
	for i := range a.events {
		ev := &a.events[i]
		if ev.InvolvedObject.Namespace == ns && ev.InvolvedObject.Name == podName {
			evs = append(evs, ev)
		}
	}
	ui.Row(c).Gap(8).Padding(10, diagnosticInset, 10, diagnosticInset).
		BorderWidth(0, 0, 1, 0).BorderColor(p.hair2).
		AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, i18n.T("Pod 事件")).FontSize(12).FontWeight(600).TextColor(p.mute).Grow(1)
		ui.Text(c, fmt.Sprintf(i18n.T("%d 条"), len(evs))).FontSize(11).TextColor(p.mute)
	})
	if len(evs) == 0 {
		panelNote(c, p, i18n.T("该 Pod 暂无事件"), p.mute)
		return
	}
	ui.List(c, &a.eventState, len(evs), func(i int) { eventLine(c, p, *evs[i]) }).
		Grow(1).MinHeight(0).Padding(4, diagnosticInset, 16, diagnosticInset)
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
		ui.Text(c, humanAge(ev.LastTimestamp.Time)).FontSize(11.5).FontFeatures("tnum").TextColor(p.mute).Width(62).Shrink(0)
		colCell(ui.Row(c), []column{{w: 82}}, 0).Children(func() { tag(c, p, ev.Type, col) })
		ui.Text(c, ev.Message).FontSize(12).TextColor(p.ink2).Grow(1).Shrink(1).MinWidth(0)
	})
}

// Run 启动 KKS：主窗口就绪后创建窗口，进入事件循环。
func Run() {
	a := newWindowApp()
	a.restoreConfig(os.UserCacheDir())
	a.detecting = a.mgr == nil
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
				a.stopLogStream()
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
			a.removeMenuBar()
			a.stopResourceWatch()
			a.stopLogStream()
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
