package deck

import (
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"kks/internal/i18n"
	"kks/internal/k8s"
)

// 每个窗口独占状态。资源快照、筛选器、采样、弹窗分别通知订阅自己的组件。
type windowView struct {
	visiblePods        map[string]*ui.Signal[int]
	scrolls            map[string]*ui.ScrollState
	detailKey          string
	events, yamlStatus *ui.Signal[int]

	ctx                          *ui.Context
	podStatus                    map[string]string
	batch                        bool
	overview                     *ui.Animated
	page, data, metrics, traffic *ui.Signal[int]
	chrome                       *ui.Store[chromeState]
	shell                        *ui.Signal[shellState]
	app                          *app
	dialogs                      *ui.Signal[int]
	filters                      *ui.Signal[int]

	theme, side, enter, exit, configs *ui.Animated
	folds                             *ui.Signal[int]
	locals                            map[any]any
}

var windows = map[*ui.Context]*windowView{}

func mountView(a *app, render func()) {
	c := ui.Current()
	c.SetMenuPresentation(ui.PopoverMenus)
	c.SetThemes(deckTheme(&lightPal), deckTheme(&darkPal))
	var shell shellState
	var chrome chromeState
	if a != nil {
		if a.mgr != nil && !a.connecting {
			a.ensureClusters()
			a.ensurePods()
		}
		shell, chrome = a.shellState(), a.chromeState()
	}
	v := &windowView{
		visiblePods: map[string]*ui.Signal[int]{},
		scrolls:     map[string]*ui.ScrollState{},
		events:      ui.NewSignal(0),
		yamlStatus:  ui.NewSignal(0),
		ctx:         c, app: a,
		page:      ui.NewSignal(0),
		data:      ui.NewSignal(0),
		metrics:   ui.NewSignal(0),
		traffic:   ui.NewSignal(0),
		filters:   ui.NewSignal(0),
		folds:     ui.NewSignal(0),
		dialogs:   ui.NewSignal(0),
		chrome:    ui.NewStore(chrome),
		shell:     ui.NewSignal(shell),
		podStatus: make(map[string]string),
		locals:    make(map[any]any),
	}
	if a != nil {
		a.mainView = v
	}
	windows[c] = v
	ui.OnCleanup(func() {
		delete(windows, c)
		if v.app != nil && v.app.mainView == v {
			v.app.mainView = nil
		}
	})
	v.overview = ui.NewAnimated(0, ui.Animation{Duration: 600 * time.Millisecond, Ease: ui.EaseOut})

	v.theme = ui.AnimateTo(func() float32 {
		state := v.shell.Get()
		if state.override {
			return fraction(state.dark)
		}
		return fraction(c.Theme().Dark)
	}, themeMotion)
	collapsed := v.chrome.Field(func(s *chromeState) *bool { return &s.Collapsed })
	v.side = ui.AnimateTo(func() float32 { return fraction(!collapsed.Get()) }, pageMotion)
	ready := shell.ready
	v.enter = ui.NewAnimated(fraction(ready), pageMotion)
	v.enter.Set(1)
	v.exit = ui.NewAnimated(0, ui.Animation{Duration: 240 * time.Millisecond, Ease: ui.EaseInOut})
	v.configs = ui.AnimateTo(func() float32 { return fraction(v.shell.Get().configs) }, pageMotion)
	ui.Watch(func() bool { return v.shell.Get().ready }, func(next, _ bool) {
		if next && !ready {
			v.exit.Set(1)
		}
		if !next {
			v.exit.Jump(0)
		}
		ready = next
	})
	ui.Watch(func() bool { return v.exit.Get() == 1 }, func(finished, _ bool) {
		if finished {
			v.enter.Jump(0)
			v.enter.Set(1)
		}
	})
	ui.Dynamic(func() {
		v.shell.Get()
		c.TitleBar().Get()
		c.Preferences()
		c.Theme()
		c.Vibrancy().Get()
		render()
	})
}

// 只有切换集群、语言、主题和启动状态才需要重建窗口布局。
type shellState struct {
	client                         k8s.ClusterClient
	ready, dark, override, configs bool
	language                       string
}

type chromeState struct {
	Problems, Sessions               int
	Collapsed, Searching, Refreshing bool
	Search, Error                    string
}

func (a *app) shellState() shellState {
	return shellState{
		client: a.client, ready: a.mgr != nil && !a.connecting,
		dark: a.darkOverride != nil && *a.darkOverride, override: a.darkOverride != nil,
		configs: len(a.localConfigs) > 0, language: i18n.Current(),
	}
}

func (a *app) chromeState() chromeState {
	return chromeState{
		Problems: a.problemCount(), Sessions: len(a.forwards.sessions),
		Collapsed: a.sidebarCollapsed, Searching: a.palette.open, Refreshing: a.refreshing,
		Search: a.resourceSearch, Error: a.loadErr,
	}
}

func bump(s *ui.Signal[int]) { s.Set(s.Peek() + 1) }
func (v *windowView) refresh() {
	if v.app == nil {
		bump(v.page)
		return
	}
	a := v.app
	v.shell.Set(a.shellState())
	v.chrome.Set(a.chromeState())
	bump(v.page)
	bump(v.dialogs)
}

// 滚动位置由窗口持有，详情页只保留当前 Pod 的各个页签。
func (a *app) pageScroll(name string) ui.Element {
	v := a.mainView
	el := ui.ScrollView()
	if v == nil {
		return el
	}
	if v.scrolls[name] == nil {
		v.scrolls[name] = ui.NewScrollState()
	}
	return el.TrackScroll(v.scrolls[name])
}

func (a *app) selectDetail(key string) {
	v := a.mainView
	if v.detailKey == key {
		return
	}
	v.detailKey = key
	for name := range v.scrolls {
		if strings.HasPrefix(name, "pod/") {
			delete(v.scrolls, name)
		}
	}
	a.logState, a.eventState = listState{}, listState{}
}

// 仅通知正在使用这类资源的区域。详情页按资源身份和版本过滤无关事件。
func (a *app) resourcesChanged(before resources, changed k8s.ResourceChanges) {
	v := a.mainView
	if v == nil {
		return
	}
	pods, nodes, events := changed.Pods != nil, changed.Nodes != nil, changed.Events != nil
	localRows := a.router.Path() == "/pods" && changed.Delta.Pods != nil && a.canPatchRows(before, changed.Delta.Pods)
	if nodes || pods && !localRows {
		v.chrome.Set(a.chromeState())
	}
	if a.notice != "" || a.palette.open || a.yamlEdit.conflict {
		bump(v.dialogs)
	}
	path := a.router.Path()
	var redraw bool
	switch path {
	case "/overview":
		if changed.Namespaces != nil {
			bump(v.filters)
		}
		if pods || nodes || changed.Deployments != nil {
			bump(v.data)
		}
		if events {
			bump(v.events)
		}
	case "/pods":
		if changed.Namespaces != nil || v.batch != (len(a.podSel) > 0) {
			bump(v.filters)
		}
		if localRows {
			for key := range changed.Delta.Pods {
				if row := v.visiblePods[key]; row != nil {
					bump(row)
				}
			}
		} else if pods {
			bump(v.data)
		}
	case "/nodes":
		redraw = nodes || pods
	case "/namespaces":
		redraw = changed.Namespaces != nil || pods
	case "/events":
		redraw = events
	case "/map":
		redraw = nodes || pods && a.topology.podDisplayChanged || changed.Namespaces != nil || changed.Deployments != nil
	case "/deployments":
		redraw = changed.Deployments != nil || changed.Namespaces != nil || pods
	case "/attention":
		redraw = nodes || pods || events
	case "/forward":
		redraw = pods
	default:
		if !strings.HasPrefix(path, "/pod/") {
			return
		}
		key := strings.TrimPrefix(path, "/pod/")
		if changed.Delta.Pods != nil {
			if _, affected := changed.Delta.Pods[key]; !affected && a.detailTab != 4 {
				pods = false
			}
		}
		old, next := before.podByKey(key), a.resources.podByKey(key)
		if !pods {
			old = next
		}
		if old == nil || next == nil || old.UID != next.UID {
			redraw = pods
			break
		}
		if pods {
			bump(v.data)
		}
		changedPod := pods && !samePod(podSnapshot{pod: old}, podSnapshot{pod: next})
		switch a.detailTab {
		case 1:
			if a.yamlEdit.active && a.yamlEdit.key == key {
				if changedPod {
					bump(v.yamlStatus)
				}
			} else {
				redraw = changedPod
			}
		case 2:
			redraw = changedPod && !sameContainers(old, next)
		case 3:
			redraw = events || changedPod
		case 4:
			redraw = pods || nodes || changed.Deployments != nil
		case 7:
			redraw = false
		default:
			redraw = changedPod
		}
	}
	if redraw {
		bump(v.page)
	}
}

func (a *app) metricsChanged() {
	if v := a.mainView; v != nil {
		if a.notice != "" {
			bump(v.dialogs)
		}
		bump(v.metrics)
	}
}

func (a *app) withMetrics(draw func()) {
	ui.Dynamic(func() { a.mainView.metrics.Get(); draw() })
}

func refreshView() {
	if v := windows[ui.Current()]; v != nil {
		v.refresh()
	}
}

func change(fn func()) func() { return func() { fn(); refreshView() } }

func bindValue[T comparable](value *T) *ui.Signal[T] {
	sig := ui.NewSignal(*value)
	ui.Watch(sig.Get, func(next, prev T) {
		if *value != next {
			*value = next
			refreshView()
		}
	})
	return sig
}

func viewLocal[T any](key any, init func() T) *T {
	v := windows[ui.Current()]
	if v != nil {
		if p, ok := v.locals[key].(*T); ok {
			return p
		}
	}
	x := init()
	if v != nil {
		v.locals[key] = &x
	}
	return &x
}

func fraction(on bool) float32 {
	if on {
		return 1
	}
	return 0
}

// 保留尚未挂载时发出的定位请求，虚拟行由 1.0 的列表管理。
type listState struct {
	Key        func(int) any
	Sort       *ui.SortOrder
	KeepOffset bool
	scroll     *ui.ScrollState
	list       interface{ Visible() (int, int) }
	pending    bool
	index      int
	align      style.Alignment
}

func (s *listState) ScrollTo(i int, align style.Alignment) {
	s.index, s.align, s.pending = i, align, true
}

func (s *listState) ScrollIntoView(i int) {
	if s.list != nil {
		first, last := s.Visible()
		if i >= first && i < last {
			return
		}
	}
	s.ScrollTo(i, style.Center)
}

func (s *listState) Visible() (int, int) {
	if s.list != nil {
		return s.list.Visible()
	}
	return 0, 0
}

func renderList(s *listState, n int, row func(int)) *ui.ListElement[int, any] {
	items := make([]int, n)
	for i := range items {
		items[i] = i
	}
	key := s.Key
	if key == nil {
		key = func(i int) any { return i }
	}
	l := ui.List(items, key, func(i int, r ui.ListRow) { row(i) }).KeepOffset(s.KeepOffset)
	trackList(s, l, n)
	return l
}

func trackList[T any, K comparable](s *listState, l *ui.ListElement[T, K], n int) {
	if s.scroll == nil {
		s.scroll = ui.NewScrollState()
	}
	l.TrackScroll(s.scroll)
	s.list = l
	if s.pending && n > 0 {
		l.ScrollTo(min(s.index, n-1), s.align)
		s.pending = false
	}
	ui.OnCleanup(func() {
		if s.list == l {
			s.list = nil
		}
	})

}

func hoverSignal(el ui.Element) *ui.Signal[bool] {
	h := ui.NewSignal(false)
	el.OnHover(h.Set)
	return h
}
