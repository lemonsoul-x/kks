package deck

import (
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"

	"kks/internal/i18n"
	"kks/internal/ui/kit"
)

const globalSearchHeight = 42

// 标题栏入口与浮层共享几何动画，起点随窗口宽度和标题栏布局变化。
type searchTransitionKey struct{}

func searchTransition(duration time.Duration) ui.ElementTransition {
	return ui.ElementTransition{Match: searchTransitionKey{}, Fly: true, Duration: duration, Ease: ui.CubicBezier(.28, .52, .22, 1)}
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
	list      ui.ListState
	rows      []searchResult
	expanded  map[string]bool
	expanding string
	observed  time.Time
	dirty     bool
}

func (a *app) showSearch() {
	a.palette = searchPalette{open: true, dirty: true}
}

func (s *searchPalette) reset() {
	s.dirty = true
	s.expanded = nil
	s.index = 1
	s.list.ScrollTo(0, ui.Start)
}

// 只在输入、展开或集群快照更新时匹配。普通分组只保留前三项，精确匹配优先。
func (a *app) searchResults() {
	s := &a.palette
	if !s.dirty && s.observed == a.ObservedAt {
		return
	}
	oldIndex := s.index
	var previous searchResult
	reveal := -1
	if !s.dirty && s.index < len(s.rows) {
		previous = s.rows[s.index]
	}
	s.dirty = false
	s.observed = a.ObservedAt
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
		group("Pod", len(a.Pods), func(i int) searchResult {
			pod := &a.Pods[i]
			return searchResult{title: pod.Name, detail: pod.Namespace, route: "/pod"}
		})
		if a.Deployments != nil {
			group("部署", len(a.Deployments.Items), func(i int) searchResult {
				d := &a.Deployments.Items[i]
				return searchResult{title: d.Name, detail: d.Namespace, route: "/deployments"}
			})
		}
		group("节点", len(a.Nodes), func(i int) searchResult { return searchResult{title: a.Nodes[i].Name, route: "/nodes"} })
		group("命名空间", len(a.Namespaces), func(i int) searchResult { return searchResult{title: a.Namespaces[i].Name, route: "/namespaces"} })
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
		a.podState.ScrollTo(0, ui.Start)
	case "/nodes":
		for i := range a.Nodes {
			if a.Nodes[i].Name == r.title {
				a.nodeState.ScrollTo(i, ui.Center)
				a.searchTarget = r
				break
			}
		}
	case "/namespaces":
		for i := range a.Namespaces {
			if a.Namespaces[i].Name == r.title {
				a.nsState.ScrollTo(i, ui.Center)
				a.searchTarget = r
				break
			}
		}
	case "/deployments":
		if r.detail != "" && a.Deployments != nil {
			if !a.inOverviewNamespace(r.detail) {
				a.overviewNamespace = allNamespaces
			}
			row := 0
			for i := range a.Deployments.Items {
				d := &a.Deployments.Items[i]
				if !a.inOverviewNamespace(d.Namespace) {
					continue
				}
				if d.Name == r.title && d.Namespace == r.detail {
					a.deploymentState.ScrollTo(row, ui.Center)
					a.searchTarget = r
					break
				}
				row++
			}
		}
	}
	a.openPage(route)
}

func (a *app) searchRow(row ui.Element, p *kit.Palette, route, name, ns string) ui.Element {
	if a.searchTarget == (searchResult{route: route, title: name, detail: ns}) {
		row.Jump("搜索定位", 1)
		a.searchTarget = searchResult{}
	}
	if v := row.AnimateTo("搜索定位", 0, ui.Animation{Duration: 1800 * time.Millisecond, Ease: ui.EaseInOut}); v > 0 {
		row.Background(p.Active.Alpha(v))
	}
	return row
}

func (a *app) searchDialog(c *ui.Context, p, chrome *kit.Palette) {
	s := &a.palette
	if !s.open {
		s.rows = nil
		return
	}
	ui.DialogBase(c, &s.open, func(back, panel ui.Element) {
		_, h := c.Size()
		useGlass := kit.UseGlass(c)
		dim := float32(.24)
		if useGlass {
			// 浮层需要采样窗口内的页面，保留 Liquid Glass 原生光学镜边而不叠硬边框。
			panel.Material(glass.Glass{Tint: kit.GlassTint(p, .34, .44)}).Radius(22).
				Shadow(0, 10, 34, 0, ui.RGBA(0, 0, 0, .14))
			dim = .08
		} else {
			panel.Background(p.Sheet).Border(1, p.Hair2).Radius(17).Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, .22))
		}
		back.Background(ui.RGBA(0, 0, 0, dim)).Justify(ui.Start).Padding(h*.13, 16, 16, 16).
			Transition(ui.ElementTransition{Duration: 190 * time.Millisecond, ExitDuration: 140 * time.Millisecond, Enter: &ui.Motion{}, Exit: &ui.Motion{}})
		panel.Width(480).MaxWidthPercent(100).MaxHeightPercent(100).Padding(8).Gap(8).
			Label(i18n.T("搜索资源")).
			Clip().Transition(searchTransition(380 * time.Millisecond))
		var field ui.Element
		inputBG := p.Ink.Alpha(.065)
		if useGlass {
			inputBG = p.Ink.Alpha(.075)
		}
		ui.Row(c).Height(globalSearchHeight).Shrink(0).Radius(kit.SearchRadius(c, globalSearchHeight)).Padding(0, 12).Gap(9).AlignItems(ui.Center).Background(inputBG).Children(func() {
			kit.FigSearch.Draw(c, p, 18)
			field = ui.TextInputBase(c, &s.query).Grow(1).MinWidth(0).Height(38).FontSize(14).TextColor(p.Ink).
				Label(i18n.T("搜索资源、命名空间或页面")).Placeholder(i18n.T("搜索资源、命名空间或页面")).
				OnChange(s.reset)
		})
		a.searchResults()
		if field.Shortcut(0, ui.KeyDown) {
			s.move(1)
		} else if field.Shortcut(0, ui.KeyUp) {
			s.move(-1)
		}
		if field.Submitted() && s.open && s.index < len(s.rows) {
			a.chooseSearch(s.rows[s.index])
		}
		const rowHeight = 36
		height := panel.AnimateTo("结果高度", float32(min(11, len(s.rows))*rowHeight), ui.Animation{Duration: 160 * time.Millisecond, Ease: ui.EaseOut})
		ui.List(c, &s.list, len(s.rows), func(i int) {
			r := s.rows[i]
			if r.header {
				ui.Row(c).FillWidth().Height(rowHeight).AlignItems(ui.Center).Padding(0, 12).Gap(7).Children(func() {
					ui.Text(c, r.title).FontSize(12).FontWeight(600).TextColor(p.Mute)
					ui.Text(c, r.detail).FontSize(11).TextColor(p.Mute)
				})
				return
			}
			rowRadius := float32(9)
			if useGlass {
				rowRadius = 12
			}
			title, detail := r.title, r.detail
			row := ui.Row(c).FillWidth().Height(rowHeight).AlignItems(ui.Center).Gap(12).Padding(0, 12).Radius(rowRadius).
				KeepFocus().Role(ui.RoleOption).AccessSelected(i == s.index).Label(title).OnClick(func() { a.chooseSearch(r) }).
				Transition(ui.ElementTransition{Colors: true, Duration: 110 * time.Millisecond})
			ink, sub := p.Ink, p.Mute
			if i == s.index {
				row.Background(chrome.Active)
				ink, sub = chrome.Accent, chrome.Accent
			} else if row.Hovered() {
				row.Background(p.Hover)
			}
			row.Children(func() {
				ui.Text(c, title).Grow(1).MinWidth(0).SingleLine().TextColor(ink).FontSize(13)
				ui.Text(c, detail).MaxWidthPercent(40).SingleLine().TextColor(sub).FontSize(12)
			})
		}).Height(height).MinHeight(0).Shrink(1)
		if len(s.rows) == 0 {
			ui.Text(c, i18n.T("未找到匹配的资源或页面")).TextColor(p.Mute).Padding(10)
		}
		ui.Box(c).Height(1).Background(p.Hair2)
		ui.Row(c).Justify(ui.End).Padding(2, 10, 4, 10).Children(func() {
			ui.Text(c, i18n.T("↑ ↓ 选择     ↵ 打开     Esc 关闭")).FontSize(11).TextColor(p.Mute)
		})
	})
}
