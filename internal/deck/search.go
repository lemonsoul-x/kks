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
	Title, detail, Route string
	// 分组标题只展示数量，展开项用分组名标记。
	header, page bool
	Expand       string
}

type searchPalette struct {
	Open      bool
	Query     string
	Index     int
	list      ui.ListState
	Rows      []searchResult
	expanded  map[string]bool
	expanding string
	observed  time.Time
	Dirty     bool
}

func (a *App) ShowSearch() {
	a.Palette = searchPalette{Open: true, Dirty: true}
}

func (s *searchPalette) reset() {
	s.Dirty = true
	s.expanded = nil
	s.Index = 1
	s.list.ScrollTo(0, ui.Start)
}

// 只在输入、展开或集群快照更新时匹配。普通分组只保留前三项，精确匹配优先。
func (a *App) SearchResults() {
	s := &a.Palette
	if !s.Dirty && s.observed == a.ObservedAt {
		return
	}
	oldIndex := s.Index
	var previous searchResult
	reveal := -1
	if !s.Dirty && s.Index < len(s.Rows) {
		previous = s.Rows[s.Index]
	}
	s.Dirty = false
	s.observed = a.ObservedAt
	s.Rows = s.Rows[:0]
	q := strings.ToLower(strings.TrimSpace(s.Query))
	group := func(label string, n int, item func(int) searchResult) {
		start := len(s.Rows)
		count := 0
		const limit = 3
		expanded := s.expanded[label]
		if label == s.expanding {
			reveal = start + 1 + limit
		}
		for i := 0; i < n; i++ {
			r := item(i)
			name := strings.ToLower(r.Title)
			if !strings.Contains(name, q) && !strings.Contains(r.detail, q) {
				continue
			}
			count++
			if count == 1 {
				s.Rows = append(s.Rows, searchResult{header: true, Title: i18n.T(label)})
			}
			if expanded || count <= limit {
				s.Rows = append(s.Rows, r)
			}
			if name == q && s.Rows[start+1].Title != r.Title {
				last := len(s.Rows) - 1
				copy(s.Rows[start+2:last+1], s.Rows[start+1:last])
				s.Rows[start+1] = r
			}
		}
		if count == 0 {
			return
		}
		s.Rows[start].detail = strconv.Itoa(count)
		if count > limit && !expanded {
			s.Rows = append(s.Rows, searchResult{Title: i18n.T("展开全部结果"), detail: "↓", Expand: label})
		}
		if label == "Pod" {
			s.Rows = append(s.Rows, searchResult{Title: i18n.T("查看 Pod 列表"), Route: "/pods/filter"})
		}
	}
	if q != "" {
		group("Pod", len(a.Pods), func(i int) searchResult {
			pod := &a.Pods[i]
			return searchResult{Title: pod.Name, detail: pod.Namespace, Route: "/pod"}
		})
		if a.Deployments != nil {
			group("部署", len(a.Deployments.Items), func(i int) searchResult {
				d := &a.Deployments.Items[i]
				return searchResult{Title: d.Name, detail: d.Namespace, Route: "/deployments"}
			})
		}
		group("节点", len(a.Nodes), func(i int) searchResult { return searchResult{Title: a.Nodes[i].Name, Route: "/nodes"} })
		group("命名空间", len(a.Namespaces), func(i int) searchResult { return searchResult{Title: a.Namespaces[i].Name, Route: "/namespaces"} })
	}
	start := len(s.Rows)
	for _, item := range searchablePages {
		title := i18n.T(item.label)
		if !strings.Contains(strings.ToLower(title), q) && !strings.Contains(strings.TrimPrefix(item.route, "/"), q) {
			continue
		}
		if len(s.Rows) == start {
			s.Rows = append(s.Rows, searchResult{header: true, Title: i18n.T("页面")})
		}
		s.Rows = append(s.Rows, searchResult{Title: title, Route: item.route, page: true})
	}
	if len(s.Rows) > start {
		s.Rows[start].detail = strconv.Itoa(len(s.Rows) - start - 1)
	}
	s.expanding = ""
	s.Index = 1
	if reveal >= 0 && reveal < len(s.Rows) && !s.Rows[reveal].header {
		s.Index = reveal
		s.list.ScrollIntoView(reveal)
	} else if previous != (searchResult{}) && len(s.Rows) > 0 {
		for i, r := range s.Rows {
			if r == previous {
				s.Index = i
				break
			}
		}
		if oldIndex != s.Index {
			s.list.ScrollIntoView(s.Index)
		}
	}
}

func (s *searchPalette) move(step int) {
	for i := s.Index + step; i >= 0 && i < len(s.Rows); i += step {
		if !s.Rows[i].header {
			s.Index = i
			s.list.ScrollIntoView(i)
			return
		}
	}
}

func (a *App) ChooseSearch(r searchResult) {
	s := &a.Palette
	if r.Expand != "" {
		if s.expanded == nil {
			s.expanded = make(map[string]bool)
		}
		s.expanded[r.Expand] = true
		s.expanding = r.Expand
		s.Dirty = true
		return
	}
	s.Open = false
	if r.page {
		a.OpenPage(r.Route)
		return
	}
	route := r.Route
	switch route {
	case "/pod":
		route += "/" + r.detail + "/" + r.Title
	case "/pods/filter":
		route = "/pods"
		a.Search, a.resourceSearch = strings.TrimSpace(s.Query), strings.TrimSpace(s.Query)
		a.Namespace, a.Status = "", ""
		a.PodState.ScrollTo(0, ui.Start)
	case "/nodes":
		for i := range a.Nodes {
			if a.Nodes[i].Name == r.Title {
				a.nodeState.ScrollTo(i, ui.Center)
				a.SearchTarget = r
				break
			}
		}
	case "/namespaces":
		for i := range a.Namespaces {
			if a.Namespaces[i].Name == r.Title {
				a.nsState.ScrollTo(i, ui.Center)
				a.SearchTarget = r
				break
			}
		}
	case "/deployments":
		if r.detail != "" && a.Deployments != nil {
			if !a.inOverviewNamespace(r.detail) {
				a.OverviewNamespace = AllNamespaces
			}
			row := 0
			for i := range a.Deployments.Items {
				d := &a.Deployments.Items[i]
				if !a.inOverviewNamespace(d.Namespace) {
					continue
				}
				if d.Name == r.Title && d.Namespace == r.detail {
					a.deploymentState.ScrollTo(row, ui.Center)
					a.SearchTarget = r
					break
				}
				row++
			}
		}
	}
	a.OpenPage(route)
}

func (a *App) searchRow(row ui.Element, p *kit.Palette, route, name, ns string) ui.Element {
	if a.SearchTarget == (searchResult{Route: route, Title: name, detail: ns}) {
		row.Jump("搜索定位", 1)
		a.SearchTarget = searchResult{}
	}
	if v := row.AnimateTo("搜索定位", 0, ui.Animation{Duration: 1800 * time.Millisecond, Ease: ui.EaseInOut}); v > 0 {
		row.Background(p.Active.Alpha(v))
	}
	return row
}

func (a *App) searchDialog(c *ui.Context, p, chrome *kit.Palette) {
	s := &a.Palette
	if !s.Open {
		s.Rows = nil
		return
	}
	ui.DialogBase(c, &s.Open, func(back, panel ui.Element) {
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
			field = ui.TextInputBase(c, &s.Query).Grow(1).MinWidth(0).Height(38).FontSize(14).TextColor(p.Ink).
				Label(i18n.T("搜索资源、命名空间或页面")).Placeholder(i18n.T("搜索资源、命名空间或页面")).
				OnChange(s.reset)
		})
		a.SearchResults()
		if field.Shortcut(0, ui.KeyDown) {
			s.move(1)
		} else if field.Shortcut(0, ui.KeyUp) {
			s.move(-1)
		}
		if field.Submitted() && s.Open && s.Index < len(s.Rows) {
			a.ChooseSearch(s.Rows[s.Index])
		}
		const rowHeight = 36
		height := panel.AnimateTo("结果高度", float32(min(11, len(s.Rows))*rowHeight), ui.Animation{Duration: 160 * time.Millisecond, Ease: ui.EaseOut})
		ui.List(c, &s.list, len(s.Rows), func(i int) {
			r := s.Rows[i]
			if r.header {
				ui.Row(c).FillWidth().Height(rowHeight).AlignItems(ui.Center).Padding(0, 12).Gap(7).Children(func() {
					ui.Text(c, r.Title).FontSize(12).FontWeight(600).TextColor(p.Mute)
					ui.Text(c, r.detail).FontSize(11).TextColor(p.Mute)
				})
				return
			}
			rowRadius := float32(9)
			if useGlass {
				rowRadius = 12
			}
			title, detail := r.Title, r.detail
			row := ui.Row(c).FillWidth().Height(rowHeight).AlignItems(ui.Center).Gap(12).Padding(0, 12).Radius(rowRadius).
				KeepFocus().Role(ui.RoleOption).AccessSelected(i == s.Index).Label(title).OnClick(func() { a.ChooseSearch(r) }).
				Transition(ui.ElementTransition{Colors: true, Duration: 110 * time.Millisecond})
			ink, sub := p.Ink, p.Mute
			if i == s.Index {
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
		if len(s.Rows) == 0 {
			ui.Text(c, i18n.T("未找到匹配的资源或页面")).TextColor(p.Mute).Padding(10)
		}
		ui.Box(c).Height(1).Background(p.Hair2)
		ui.Row(c).Justify(ui.End).Padding(2, 10, 4, 10).Children(func() {
			ui.Text(c, i18n.T("↑ ↓ 选择     ↵ 打开     Esc 关闭")).FontSize(11).TextColor(p.Mute)
		})
	})
}
