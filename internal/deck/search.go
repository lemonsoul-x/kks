package deck

import (
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"kks/internal/i18n"
)

const globalSearchHeight = 42

// 标题栏入口与浮层共享几何动画，起点随窗口宽度和标题栏布局变化。
type searchTransitionKey struct{}

func searchTransition(duration time.Duration) style.Attr {
	return ui.Animate(&ui.Transition{Match: searchTransitionKey{}, Fly: true, Animation: ui.Animation{Duration: duration, Ease: ui.CubicBezier(.28, .52, .22, 1)}})
}

func searchRadius(height float32) float32 {
	if workspaceMaterial() == mygo.VibrancyGlass {
		return height / 2
	}
	return 7
}

type searchResult struct {
	title, detail, route string
	// 分组标题只展示数量，展开项用分组名标记。
	header, page bool
	expand       string
}
type searchPalette struct {
	open      bool
	query     string
	index     int
	list      listState
	rows      []searchResult
	expanded  map[string]bool
	expanding string
	observed  time.Time
	dirty     bool
}

func (a *app) showSearch() {
	a.palette = searchPalette{open: true, dirty: true}
	if v := a.mainView; v != nil {
		v.chrome.Update(func(s *chromeState) { s.Searching = true })
		bump(v.dialogs)
	}
}

func (s *searchPalette) reset() {
	s.dirty = true
	s.expanded = nil
	s.index = 1
	s.list.ScrollTo(0, style.Start)
}

// 只在输入、展开或集群快照更新时匹配。普通分组只保留前三项，精确匹配优先。
func (a *app) searchResults() {
	s := &a.palette
	if !s.dirty && s.observed == a.observedAt {
		return
	}
	oldIndex := s.index
	var previous searchResult
	reveal := -1
	if !s.dirty && s.index < len(s.rows) {
		previous = s.rows[s.index]
	}
	s.dirty = false
	s.observed = a.observedAt
	s.rows = s.rows[:0]
	q := strings.ToLower(strings.TrimSpace(s.query))
	group := func(label string, n int, item func(int) searchResult) {
		start := len(s.rows)
		count := 0
		const limit = 3
		expanded := s.expanded[label]
		if label == s.expanding {
			reveal = start + 1 + limit
		}
		for i := 0; i < n; i++ {
			r := item(i)
			name := strings.ToLower(r.title)
			if !strings.Contains(name, q) && !strings.Contains(r.detail, q) {
				continue
			}
			count++
			if count == 1 {
				s.rows = append(s.rows, searchResult{header: true, title: i18n.T(label)})
			}
			if expanded || count <= limit {
				s.rows = append(s.rows, r)
			}
			if name == q && s.rows[start+1].title != r.title {
				last := len(s.rows) - 1
				copy(s.rows[start+2:last+1], s.rows[start+1:last])
				s.rows[start+1] = r
			}
		}
		if count == 0 {
			return
		}
		s.rows[start].detail = strconv.Itoa(count)
		if count > limit && !expanded {
			s.rows = append(s.rows, searchResult{title: i18n.T("展开全部结果"), detail: "↓", expand: label})
		}
		if label == "Pod" {
			s.rows = append(s.rows, searchResult{title: i18n.T("查看 Pod 列表"), route: "/pods/filter"})
		}
	}
	if q != "" {
		group("Pod", len(a.pods), func(i int) searchResult {
			pod := &a.pods[i]
			return searchResult{title: pod.Name, detail: pod.Namespace, route: "/pod"}
		})
		if a.deployments != nil {
			group("部署", len(a.deployments.Items), func(i int) searchResult {
				d := &a.deployments.Items[i]
				return searchResult{title: d.Name, detail: d.Namespace, route: "/deployments"}
			})
		}
		group("节点", len(a.nodes), func(i int) searchResult { return searchResult{title: a.nodes[i].Name, route: "/nodes"} })
		group("命名空间", len(a.namespaces), func(i int) searchResult { return searchResult{title: a.namespaces[i].Name, route: "/namespaces"} })
	}
	start := len(s.rows)
	for _, g := range navGroups {
		for _, item := range g.items {
			title := i18n.T(item.label)
			if !strings.Contains(strings.ToLower(title), q) && !strings.Contains(strings.TrimPrefix(item.route, "/"), q) {
				continue
			}
			if len(s.rows) == start {
				s.rows = append(s.rows, searchResult{header: true, title: i18n.T("页面")})
			}
			s.rows = append(s.rows, searchResult{title: title, route: item.route, page: true})
		}
	}
	if len(s.rows) > start {
		s.rows[start].detail = strconv.Itoa(len(s.rows) - start - 1)
	}
	s.expanding = ""
	s.index = 1
	if reveal >= 0 && reveal < len(s.rows) && !s.rows[reveal].header {
		s.index = reveal
		s.list.ScrollIntoView(reveal)
	} else if previous != (searchResult{}) && len(s.rows) > 0 {
		for i, r := range s.rows {
			if r == previous {
				s.index = i
				break
			}
		}
		if oldIndex != s.index {
			s.list.ScrollIntoView(s.index)
		}
	}
}

func (s *searchPalette) move(step int) {
	for i := s.index + step; i >= 0 && i < len(s.rows); i += step {
		if !s.rows[i].header {
			s.index = i
			s.list.ScrollIntoView(i)
			return
		}
	}
}

func (a *app) chooseSearch(r searchResult) {
	s := &a.palette
	if r.expand != "" {
		if s.expanded == nil {
			s.expanded = make(map[string]bool)
		}
		s.expanded[r.expand] = true
		s.expanding = r.expand
		s.dirty = true
		return
	}
	s.open = false
	if r.page {
		a.openPage(r.route)
		return
	}
	route := r.route
	switch route {
	case "/pod":
		route += "/" + r.detail + "/" + r.title
	case "/pods/filter":
		route = "/pods"
		a.search, a.resourceSearch = strings.TrimSpace(s.query), strings.TrimSpace(s.query)
		a.namespace, a.status = "", ""
		a.podState.ScrollTo(0, style.Start)
	case "/nodes":
		for i := range a.nodes {
			if a.nodes[i].Name == r.title {
				a.nodeState.ScrollTo(i, style.Center)
				a.searchTarget = r
				break
			}
		}
	case "/namespaces":
		for i := range a.namespaces {
			if a.namespaces[i].Name == r.title {
				a.nsState.ScrollTo(i, style.Center)
				a.searchTarget = r
				break
			}
		}
	case "/deployments":
		if r.detail != "" && a.deployments != nil {
			if !a.inOverviewNamespace(r.detail) {
				a.overviewNamespace = allNamespaces
			}
			row := 0
			for i := range a.deployments.Items {
				d := &a.deployments.Items[i]
				if !a.inOverviewNamespace(d.Namespace) {
					continue
				}
				if d.Name == r.title && d.Namespace == r.detail {
					a.deploymentState.ScrollTo(row, style.Center)
					a.searchTarget = r
					break
				}
				row++
			}
		}
	}
	a.openPage(route)
}

func (a *app) searchRow(row ui.Element, p *pal, route, name, ns string) ui.Element {
	if a.searchTarget == (searchResult{route: route, title: name, detail: ns}) {
		a.searchTarget = searchResult{}
		flash := ui.NewAnimated(1, ui.Animation{Duration: 1800 * time.Millisecond, Ease: ui.EaseInOut})
		flash.Set(0)
		row.Style(style.Background(func() style.Color { return p.active.Alpha(flash.Get()) }))
	}
	return row
}

func (a *app) searchDialog(p, chrome *pal) {
	c := ui.Current()
	s := &a.palette
	if !s.open {
		s.rows = nil
		return
	}
	ui.DialogBase(bindValue(&s.open), func(back, panel ui.Element) {
		size := c.Size()
		dim := float32(.24)
		if workspaceMaterial() == mygo.VibrancyGlass {
			// 浮层需要采样窗口内的页面，系统原生玻璃只能采样窗口表面下方。
			panel.Material(glass.Glass{Tint: p.card.Alpha(.68)}).Style(style.Radius(21), style.BorderWidth(1), style.BorderColor(p.card.Alpha(.28)), style.Shadow(style.BoxShadow{X: 0, Y: 8, Blur: 36, Spread: 0, Color: style.RGBA(0, 0, 0, .15)}))
			dim = .07
		} else {
			panel.Style(style.Background(p.sheet), style.BorderWidth(1), style.BorderColor(p.hair2), style.Radius(17), style.Shadow(style.BoxShadow{X: 0, Y: 12, Blur: 32, Spread: 0, Color: style.RGBA(0, 0, 0, .22)}))
		}
		back.Style(style.Background(style.RGBA(0, 0, 0, dim)), style.Justify(style.Start), style.Dynamic(func() style.Attr { return style.Padding(size.Get().Height*.13, 16, 16, 16) })).
			Style(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 190 * time.Millisecond}, ExitDuration: 140 * time.Millisecond, Opacity: true}))
		panel.Style(style.Width(480), style.MaxWidth(style.Percent(100)), style.MaxHeight(style.Percent(100)), style.Padding(8), style.Gap(8)).
			Label(i18n.T("搜索资源")).Style(style.Overflow(style.Clip), searchTransition(380*time.Millisecond))
		query := ui.NewSignal(s.query)
		selection := ui.NewSignal(0)
		var field *ui.TextInputElement
		ui.Row().Style(style.Height(globalSearchHeight), style.NoShrink(true), style.Radius(searchRadius(globalSearchHeight)), style.Padding(0, 12), style.Gap(9), style.Align(style.Center), style.Background(p.ink.Alpha(.065))).Children(func() {
			figSearch.draw(p, 18)
			field = ui.TextInputBase(query)
			field.
				Placeholder(i18n.T("搜索资源、命名空间或页面")).
				OnChange(func() { s.query = query.Peek(); s.reset(); selection.Set(selection.Peek() + 1) }).Style(style.Grow(1), style.MinWidth(0), style.Height(38), style.FontSize(14), style.TextColor(p.ink)).
				Label(i18n.T("搜索资源、命名空间或页面"))
		})
		field.OnShortcut(0, ui.KeyDown, func() { s.move(1); selection.Set(selection.Peek() + 1) }).OnShortcut(0, ui.KeyUp, func() { s.move(-1); selection.Set(selection.Peek() + 1) }).AutoFocus()
		field.OnSubmit(func() {
			defer refreshView()
			if s.open && s.index < len(s.rows) {
				a.chooseSearch(s.rows[s.index])
			}
		})
		ui.Dynamic(func() {
			selection.Get()
			a.searchResults()
			const rowHeight = 36
			height := float32(min(11, len(s.rows)) * rowHeight)
			renderList(&s.list, len(s.rows), func(i int) {
				r := s.rows[i]
				if r.header {
					ui.Row().Style(style.Width(style.Fill), style.Height(rowHeight), style.Align(style.Center), style.Padding(0, 12), style.Gap(7)).Children(func() {
						ui.Text(r.title).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(p.mute))
						ui.Text(r.detail).Style(style.FontSize(11), style.TextColor(p.mute))
					})
					return
				}
				title, detail := r.title, r.detail
				row := ui.Row().Style(style.Width(style.Fill), style.Height(rowHeight), style.Align(style.Center), style.Gap(12), style.Padding(0, 12), style.Radius(9), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 110 * time.Millisecond, Ease: ui.EaseOut}, Colors: true})).KeepFocus().Role(ui.RoleOption).AccessSelected(i == s.index).Label(title).OnClick(func() { defer refreshView(); a.chooseSearch(r) })

				ink, sub := p.ink, p.mute
				if i == s.index {
					row.Style(style.Background(chrome.active))
					ink, sub = chrome.accent, chrome.accent
				} else {
					row.Style(style.Hover(style.Background(p.hover)))
				}
				row.Children(func() {
					ui.Text(title).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true), style.TextColor(ink), style.FontSize(13))
					ui.Text(detail).Style(style.MaxWidth(style.Percent(40)), style.SingleLine(true), style.TextColor(sub), style.FontSize(12))
				})
			}).Style(style.Height(height), style.MinHeight(0), style.Shrink(1), ui.Animate(&ui.Transition{Height: true, Animation: ui.Animation{Duration: 160 * time.Millisecond}}))
			if len(s.rows) == 0 {
				ui.Text(i18n.T("未找到匹配的资源或页面")).Style(style.TextColor(p.mute), style.Padding(10))
			}
		})
		ui.Box().Style(style.Height(1), style.Background(p.hair2))
		ui.Row().Style(style.Justify(style.End), style.Padding(1, 8, 3, 8)).Children(func() {
			ui.Text(i18n.T("↑ ↓ 选择     ↵ 打开     Esc 关闭")).Style(style.FontSize(11), style.TextColor(p.mute))
		})
	})
}
