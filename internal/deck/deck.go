package deck

import (
	"context"
	"fmt"
	"log"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	myterminal "github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"

	corev1 "k8s.io/api/core/v1"

	"kks/internal/domain"
	"kks/internal/i18n"
	"kks/internal/k8s"
	"kks/internal/service"
	"kks/internal/ui/kit"
	"kks/internal/ui/pages"
)

// app 是窗口展示的状态。视图函数每帧根据它重建界面。
type app struct {
	panel                 menuPanel
	forwards              service.ForwardState
	browser               *resourceBrowser
	win                   *mygo.Window
	cacheFile             string
	startupError          string
	localConfigs          []service.LocalConfig
	detecting, connecting bool

	// client 是当前集群的访问抽象：由 kubeconfig 加载。
	client k8s.ClusterClient

	// mgr 管理集群/context 的列举与切换。
	mgr service.ClusterManager

	// router 管理页面历史（概览 / Pod 列表 / Pod 详情）。
	router *ui.Router

	// darkOverride 手动主题覆盖：nil 跟随系统，非 nil 为显式深/浅色。
	darkOverride *bool
	// sidebarCollapsed 为 true 时左侧边栏收起为图标栏（⌘\ 或标题栏按钮切换）。
	sidebarCollapsed bool
	// sidebarExtraOpen 控制侧边栏「配置与扩展」次级分组是否展开。
	sidebarExtraOpen bool

	// closeQuits 为 true 时点击窗口关闭按钮直接退出；默认只关闭窗口，应用留在后台（仅 macOS）。
	closeQuits bool
	// quitting 在应用退出流程中置位，避免关闭拦截把 Cmd+Q 也变成最小化。
	quitting bool

	service.Snapshot
	watchCancel   context.CancelFunc
	versions      service.Versions
	refreshing    bool
	refreshSeq    uint64
	refreshFailed bool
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

	samples        []service.UsageSample
	sampleInterval time.Duration
	// podUsage 是各 Pod 最近一次采样的实时用量（键「命名空间/名称」），供 Pod 列表
	// 的 CPU/内存列显示；nil 表示尚未采到，列里显示 —。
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

	// 软件更新（通过 GitHub Release 检查新版本）。
	update updateState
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
		update:         updateState{autoCheck: true},
	}
	// 页签之间切换用更柔和的淡入淡出；向下钻取（Pod 详情）也沿用同一曲线滑动。
	a.router.Animation = &kit.PageMotion
	return a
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
	a.forwards.StopAll()
	a.podAction = podActionState{}
	a.podSel = nil
	a.cancelPodYAMLEdit()
	a.cancelResourceYAMLEdit()
	a.applyModal = applyYAMLModalState{}
	a.scaleModal = scaleModalState{}
	a.genericConfirm = genericConfirmState{}
	a.createNSModal = createNSModalState{}
	a.depDetail = deploymentDetailState{}
	a.nodeDet = nodeDetailState{}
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
	a.resetLogs()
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
	a.Snapshot = service.Snapshot{}
	a.palette = searchPalette{}
	a.searchTarget = searchResult{}
	a.topology = mapState{}
	a.refreshing = false
	a.notice = ""
	a.yamlCache.clear()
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
	if a.PodsLoaded || a.client == nil {
		return
	}
	var data service.Snapshot
	failed := data.Load(a.client)
	a.connected(data, failed)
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
	for i := range a.Pods {
		if a.inOverviewNamespace(a.Pods[i].Namespace) && domain.PodProblem(a.Pods[i]) {
			n++
		}
	}
	for i := range a.Nodes {
		if !domain.NodeReady(a.Nodes[i]) {
			n++
		}
	}
	return n
}

// problems 列出集群里要处理的事：有问题的 Pod 在前，没就绪的节点在后。
func (a *app) problems(p *kit.Palette) []issue {
	var out []issue
	for i := range a.Pods {
		pod := &a.Pods[i]
		if a.inOverviewNamespace(pod.Namespace) && domain.PodProblem(*pod) {
			out = append(out, issue{
				name: pod.Name, note: pod.Namespace + " · " + domain.PodProblemNote(*pod),
				status: domain.PodStatusText(*pod), route: "/pod/" + pod.Namespace + "/" + pod.Name, col: pages.PodStatusColor(p, *pod),
				pod: pod,
			})
		}
	}
	for i := range a.Nodes {
		n := &a.Nodes[i]
		if !domain.NodeReady(*n) {
			out = append(out, issue{n.Name, i18n.T("节点未就绪，调度已暂停"), "NotReady", "/nodes", p.Signal, nil})
		}
	}
	return out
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

func (a *app) closeDetail() {
	if a.router.CanGoBack() {
		a.router.Back()
	} else {
		a.openPage("/" + pageOf(a.router.Path()))
	}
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
	material := kit.WorkspaceMaterial(c)
	darkTheme := &kit.DarkPal
	switch {
	case material == mygo.VibrancyMica || runtime.GOOS == "windows":
		darkTheme = &kit.DarkWinPal
	case material != mygo.VibrancyNone:
		darkTheme = &kit.DarkGlassPal
	}
	p, darkness := kit.AnimatedPalette(root, dark, darkTheme)
	kit.ApplyTheme(c, p)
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
	progress := root.AnimateTo("进入", 1, kit.PageMotion)
	root.Opacity(progress).Translate(0, 10*(1-progress))

	// 窗口级系统材质由标题栏、侧边栏与状态栏共享，主内容区在玻璃/云母模式下铺清晰纸面画布以保持高密度信息对比度。
	chrome := p
	var shellBG ui.Color
	if material != mygo.VibrancyNone {
		c.Root().Background(ui.Transparent)
		backdrop := p.Paper
		opacity := float32(.28) + .08*darkness
		switch material {
		case mygo.VibrancyGlass:
			// macOS Liquid Glass：浅色轻雾纸底 + 深色通透炭底，让原生 NSGlassEffectView 光影真实透出。
			backdrop = p.Paper.Mix(ui.RGB(12, 12, 14), darkness)
			opacity = .22 + .24*darkness
		case mygo.VibrancyMica:
			// Windows 深色 Mica 叠中性纯黑炭暗底，收敛壁纸偏色并保持侧栏深邃。
			backdrop = p.Paper.Mix(ui.RGB(10, 10, 10), darkness)
			opacity = .28 + .26*darkness
		}
		shellBG = backdrop.Alpha(opacity)
		content := *p
		if material == mygo.VibrancyMica || material == mygo.VibrancyGlass {
			content.Mute = p.Mute.Mix(p.Ink, .06*darkness)
			content.Hair2 = p.Hair2
		} else {
			content.Mute = p.Mute.Mix(p.Ink, .10)
			content.Hair2 = p.Ink.Alpha(.085)
		}
		p = &content
		tinted := *p
		if material == mygo.VibrancyGlass {
			tinted.Mute = p.Mute.Mix(p.Ink, .20)
			tinted.Card = p.Card.Alpha(.58).MixOklab(p.Sheet.Alpha(.52), darkness)
			tinted.Hair = p.Ink.Alpha(.13)
			tinted.Hair2 = p.Ink.Alpha(.09)
			tinted.Hover = p.Ink.Alpha(.07)
			tinted.Active = p.Active.Alpha(.82).MixOklab(p.Accent.Alpha(.20), darkness)
		} else {
			tinted.Mute = p.Mute.Mix(p.Ink, .16)
			tinted.Card = p.Card.Alpha(.68).MixOklab(p.Ink.Alpha(.06), darkness)
			tinted.Hair = p.Ink.Alpha(.12)
			tinted.Hair2 = p.Ink.Alpha(.085)
			tinted.Hover = p.Ink.Alpha(.06)
			tinted.Active = p.Active.Alpha(.84).MixOklab(p.Accent.Alpha(.16), darkness)
		}
		chrome = &tinted
	} else {
		shellBG = p.Paper
	}
	if !ready {
		root.Opacity(progress * (1 - exit)).Background(shellBG).Children(func() { a.welcome(c, chrome, progress) })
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
	if a.watchCancel == nil && a.win != nil && a.client != nil {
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
		a.closeDetail()
	}
	if !a.podAction.confirm && a.router.Path() == "/attention" && c.Shortcut(0, ui.KeyEscape) {
		a.closeDetail()
	}

	if c.Shortcut(ui.Cmd, ui.KeyBackslash) {
		a.sidebarCollapsed = !a.sidebarCollapsed
	}
	if c.Shortcut(ui.Cmd, ui.KeyK) {
		a.showSearch()
	}
	root.Background(shellBG)
	root.Children(func() {
		a.titleBar(c, chrome, dark)
		ui.Row(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
			a.sidebar(c, chrome)
			content := ui.Column(c).Grow(1).MinWidth(0).MinHeight(0)
			if material == mygo.VibrancyGlass || material == mygo.VibrancyMica {
				corner := float32(10)
				if material == mygo.VibrancyGlass {
					corner = 12
				}
				content.Background(p.Paper).Radius(corner, 0, 0, 0).BorderWidth(1, 0, 0, 1).BorderColor(chrome.Hair2).Clip()
			}
			content.Children(func() {
				a.workspacePage(c, p, root)
				kit.RefreshBar(c, p, a.refreshState())
			})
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
	a.updateModal(c, p)
	extraToastBottom := float32(0)
	if material == mygo.VibrancyGlass && len(a.podSel) > 0 && (a.router.Path() == "/pods" || a.router.Path() == "/attention") {
		extraToastBottom = 64
	}
	kit.NoticeViewport(c, p, extraToastBottom)
	a.searchDialog(c, p, chrome)
}

func (a *app) workspacePage(c *ui.Context, p *kit.Palette, root ui.Element) {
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
		case domain.CatalogPages[r.Path()].Title != "":
			route := r.Path()
			r.Title(i18n.T(domain.CatalogPages[route].Title))
			a.catalog(c, p, route)
		case r.Match("/settings"):
			r.Title(i18n.T("设置"))
			a.settings(c, p)
		default:
			r.Title(i18n.T("集群概览"))
			a.overview(c, p, root.AnimateTo("指标", 1, ui.Animation{Duration: 600 * time.Millisecond, Ease: ui.EaseOut}))
		}
	}).Grow(1).MinWidth(0)
	kit.SlideTab(panel, a.router.Path())
}

// clusterPill 是集群切换器：状态点加集群名，点开是 context 列表。
func (a *app) clusterPill(c *ui.Context, p *kit.Palette, open float32) {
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
		if m.Item(i18n.T("管理集群…")).Chosen() {
			a.openPage("/clusters")
		}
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
		b.Background(p.Hover)
	}
	b.Children(func() {
		ui.Image(c, kit.Mascot.SVG(p)).Size(38, 38).Shrink(0).Label(i18n.T("集群徽标"))
		if open > 0 {
			ui.Row(c).Gap(9).AlignItems(ui.Center).Grow(1).MinWidth(0).Opacity(open).Children(func() {
				ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
					nameText := kit.Clip(ui.Text(c, name).FontSize(14).FontWeight(600).TextColor(p.Ink))
					if !a.sidebarCollapsed {
						nameText.Tooltip(name)
					}
					ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
						kit.Dot(c, col)
						ui.Text(c, status).FontSize(10).TextColor(col).NoWrap()
					})
				})
				kit.FigChevron.Draw(c, p, 15)
			})
		}
	})
	b.PopoverMenuButton(menu, kit.PopoverMenuButtonOptions(c, p))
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
		a.desktop("/clusters", a.notice, service.LevelCritical)
	} else {
		a.notice = i18n.T("已切换到 ") + name
	}
}

// 刷新时继续展示上一批数据，切换集群后丢弃旧请求的结果。
func (a *app) refresh() { a.refreshResources(true) }

func (a *app) refreshState() kit.RefreshState {
	return kit.RefreshState{
		Active: a.refreshing,
		Seq:    a.refreshSeq,
		Failed: a.refreshFailed,
	}
}

// runAfter 在主线程上执行 fn：无窗口时（测试环境）在当前协程直接跑。
func (a *app) runAfter(fn func()) {
	if a.win == nil {
		fn()
		return
	}
	a.win.Update(fn)
}

// background 在后台执行请求，返回的回调只在主线程运行；无窗口测试同步执行。
func (a *app) background(work func() func()) {
	if a.win == nil {
		work()()
		return
	}
	win := a.win
	go func() { win.Update(work()) }()
}

// runClusterTask 将请求绑定到当前集群，切换后丢弃旧结果。
func (a *app) runClusterTask(timeout time.Duration, work func(context.Context, k8s.ClusterClient) func()) {
	client := a.client
	a.background(func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		apply := work(ctx, client)
		return func() {
			if a.client == client {
				apply()
			}
		}
	})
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
	a.refreshSeq++
	a.refreshFailed = false
	a.updateMenu()
	client, mgr, data := a.client, a.mgr, a.Snapshot
	a.background(func() func() {
		failed := data.Load(client)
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
			a.refreshFailed = len(failed) > 0
			a.updateMenu()
			a.mergeWatched(&data, before)
			a.updateHealth(data, failed, manual)
			if !manual && len(failed) > 0 && service.HealthFailures(failed) == "" {
				a.desktop("/clusters", i18n.T("刷新失败：")+service.FailureNames(failed), service.LevelWarning)
			}
			if err == nil {
				a.clusters = clusters
			}
			a.resetLogs()
			a.yamlCache.clear()
			if hasMetrics {
				a.recordMetrics(usage, metricsErr, manual)
				a.recordPodUsage(podUsage, podErr)
			}
			message, level := service.RefreshResult(failed, hasMetrics && a.metricsErr != "")
			if manual || level >= service.LevelWarning {
				a.notice = message
			}
			if manual {
				a.desktop("/overview", message, level)
				if a.notifications.allows(level) && a.notifications.permission != "" {
					a.notice += " · " + a.notifications.permission
				}
			}
		}
	})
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

// ============ 节点列表页 ============

func (a *app) nodeList(c *ui.Context, p *kit.Palette) {
	pages.RenderNodes(c, p, pages.NodesProps{
		Nodes:       a.Nodes,
		PodsPerNode: domain.PodsPerNode(a.Pods),
		ListState:   &a.nodeState,
		Highlight:   func(row ui.Element, name string) ui.Element { return a.searchRow(row, p, "/nodes", name, "") },
		OnOpenNode:  func(name string) { a.openPage("/node/" + name) },
	})
}

// ============ 命名空间页 ============

func (a *app) namespaceList(c *ui.Context, p *kit.Palette) {
	pages.RenderNamespaces(c, p, pages.NamespacesProps{
		Namespaces: a.Namespaces,
		PodsPerNS:  domain.PodsPerNamespace(a.Pods),
		ListState:  &a.nsState,
		Highlight:  func(row ui.Element, name string) ui.Element { return a.searchRow(row, p, "/namespaces", name, "") },
		OnCreate:   func() { a.createNSModal = createNSModalState{open: true} },
		OnViewPods: func(nsName string) {
			a.namespace = nsName
			a.router.Push("/pods")
		},
		OnDeleteNS: func(nsName string) {
			a.openGenericConfirm(
				fmt.Sprintf(i18n.T("删除命名空间 · %s"), nsName),
				fmt.Sprintf(i18n.T("将永久删除命名空间 %s 及其下的全部资源（Pod、Service、ConfigMap、Secret 等），操作不可撤销。"), nsName),
				i18n.T("确认删除"), true, nsName, "删除命名空间",
				func(ctx context.Context, client k8s.ClusterClient) (string, error) {
					if err := k8s.DeleteNamespace(ctx, client, nsName); err != nil {
						return "", err
					}
					return fmt.Sprintf(i18n.T("已提交删除命名空间 %s"), nsName), nil
				}, nil,
			)
		},
	})
}

const (
	defaultWinWidth  = 1440
	defaultWinHeight = 900
	minWinWidth      = 900
	minWinHeight     = 600
)

// initialWindowSize 根据主屏可用工作区计算首次启动窗口尺寸，避免高 DPI 屏幕下默认尺寸超出任务栏。
func initialWindowSize(work mygo.Rectangle) (width, height int) {
	width, height = defaultWinWidth, defaultWinHeight
	if work.Width > 0 {
		availW := max(work.Width-32, min(minWinWidth, work.Width))
		width = min(width, availW)
	}
	if work.Height > 0 {
		availH := max(work.Height-24, min(minWinHeight, work.Height))
		height = min(height, availH)
	}
	return width, height
}

// Run 启动 KKS：主窗口就绪后创建窗口，进入事件循环。
func Run() {
	a := newWindowApp()
	a.restoreConfig(os.UserCacheDir())
	a.detecting = a.mgr == nil
	mygo.App.WhenReady(func() {
		width, height := initialWindowSize(mygo.Screen.PrimaryDisplay().WorkArea)
		opts := mygo.WindowOptions{
			Title:     "KKS",
			Width:     width,
			Height:    height,
			MinWidth:  minWinWidth,
			MinHeight: minWinHeight,
			StateKey:  "main",
			// 原生窗口按钮与 54pt 的工具栏垂直对齐。
			TitleBarStyle:        mygo.TitleBarHidden,
			TrafficLightPosition: &mygo.Point{X: 18, Y: 18},
			TitleBarHeight:       54,
			BackgroundColor:      kit.WindowBackgroundColor(),
			Vibrancy:             kit.WindowMaterial(),
			VibrancyTint:         kit.WindowVibrancyTint(),
			Content:              ui.View(a.view),
		}
		a.win = mygo.NewWindow(opts)
		if runtime.GOOS == "darwin" && !a.panel.hidden {
			a.panel.hidden = !a.installMenuBar()
		}
		a.win.OnFocus(func() { a.checkNotificationPermission(false) })
		a.checkNotificationPermission(false)
		updateCtx, cancelUpdate := context.WithCancel(context.Background())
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
			cancelUpdate()
			a.removeMenuBar()
			a.stopResourceWatch()
			a.resetLogs()
			a.yamlCache.clear()
			a.notifications.reset()
			if a.metricsCancel != nil {
				a.metricsCancel()
			}
			a.closeBrowser()
			a.forwards.StopAll()
			a.shell.close()
			if a.localTerminal != nil {
				a.localTerminal.Close()
			}
		})
		if a.detecting {
			a.detectConfigs()
		}
		if a.update.autoCheck {
			win := a.win
			go func() {
				timer := time.NewTimer(3 * time.Second)
				defer timer.Stop()
				select {
				case <-updateCtx.Done():
					return
				case <-timer.C:
					win.Update(func() {
						if updateCtx.Err() == nil && a.update.autoCheck {
							a.checkForUpdates(false)
						}
					})
				}
			}()
		}
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
