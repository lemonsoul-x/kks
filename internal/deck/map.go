package deck

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	core "k8s.io/api/core/v1"
	"kks/internal/domain"
	"kks/internal/i18n"
	"kks/internal/k8s"
	"kks/internal/service"
	"kks/internal/ui/kit"
	"kks/internal/ui/pages"
)

type mapState struct {
	data             *k8s.Topology
	loaded, observed time.Time
	loading          bool
	graph            *service.Graph
	service.GraphFilter
	list         ui.ListState
	cachedFilter service.GraphFilter
	lines        []mapLine

	folded, expanded map[string]bool
	opening          map[string]float32
}

type mapLine struct {
	key, band string
	count     int
	row       *service.GraphRow
}

// 仅在地图可见时补充未被主窗口监听的资源，刷新时继续显示上一份快照。
func (a *app) mapGraph(c *ui.Context) *service.Graph {
	m := &a.topology
	if m.data == nil {
		m.data = &k8s.Topology{}
		m.folded = map[string]bool{}
		m.expanded = map[string]bool{}
	}
	const interval = 30 * time.Second
	if !m.loading && time.Since(m.loaded) >= interval && a.client != nil {
		m.loading = true
		prev := m.data
		a.runClusterTask(15*time.Second, func(ctx context.Context, client k8s.ClusterClient) func() {
			data := k8s.ReadTopology(ctx, client)
			return func() {
				if m.data == prev {
					m.data = data
					m.loaded = time.Now()
					m.loading = false
					m.graph = nil
				}
			}
		})
	}
	if !m.loading && a.client != nil {
		c.After(time.Until(m.loaded.Add(interval)))
	}
	if m.graph == nil || m.observed != a.ObservedAt {
		m.lines = nil
		m.graph = service.BuildGraph(a.Snapshot, m.data)
		m.observed = a.ObservedAt
	}
	return m.graph
}

func (a *app) mapNotice(c *ui.Context, p *kit.Palette) {
	m := &a.topology
	if len(m.data.Missing) > 0 {
		s := i18n.T("部分资源未加载 · ") + strings.Join(m.data.Missing, i18n.T("、"))
		ui.Text(c, s).FontSize(12).TextColor(p.Warn).SingleLine().Tooltip(s).Margin(4, 20)
	} else if m.loading {
		ui.Text(c, i18n.T("正在同步资源关系…")).FontSize(12).TextColor(p.Mute).Margin(4, 20)
	}
}

func mapKind(k string) (kit.ThemeIcon, string) {
	switch k {
	case "Pod":
		return kit.FigPod, "Pod"
	case "Node":
		return kit.FigNode, i18n.T("节点")
	case "Service":
		return kit.FigNetwork, i18n.T("服务")
	case "Ingress":
		return kit.FigNetwork, i18n.T("入口")
	case "NetworkPolicy":
		return kit.FigNetwork, i18n.T("网络策略")
	case "PersistentVolumeClaim":
		return kit.FigStorage, i18n.T("持久卷申领")
	case "Secret", "ConfigMap":
		return kit.FigConfiguration, k
	case "ServiceAccount":
		return kit.FigAccess, i18n.T("服务账号")
	case "Deployment":
		return kit.FigDeployment, i18n.T("部署")
	}
	return kit.FigDeployment, k
}

func (a *app) openMapRef(id service.GraphRef) {
	switch id.Kind {
	case "Pod":
		a.detailTab = 4
		a.openPage("/pod/" + id.Namespace + "/" + id.Name)
		return
	case "Node":
		a.openPage("/nodes")
		return
	case "Deployment":
		a.openPage("/deployments")
		return
	}
	for route, page := range domain.CatalogPages {
		for _, kind := range page.Kinds {
			if kind.Name == id.Kind {
				a.openPage(route)
				a.loadBrowser(route, kind, id.Namespace, id.Name)
				return
			}
		}
	}
	a.topology.Query = id.Name
	a.topology.Namespace = id.Namespace
	a.topology.Health = 0
	a.topology.Group = 0
	delete(a.topology.folded, "0/"+id.Namespace)
	a.topology.lines = nil
	a.openPage("/map")
}

const mapHeight = 56

type mapCard struct {
	id service.GraphRef
	// 横向使用画布宽度的比例，纵向使用固定点数。
	x, y, w float32
	more    int
}

type mapWire struct{ start, end int }

// 按曲线弧长截出渐亮的尾迹和光点，短连线按比例收短，首尾淡入淡出。
func mapPulse(pt *ui.Painter, path *ui.Path, phase, length float32, ink ui.Color) {
	phase -= float32(math.Floor(float64(phase)))
	opacity := min(1, 8*phase, 8*(1-phase))
	tail := min(.32, 32/length)
	path.Dash(0)
	pt.StrokePath(path.Trim(phase-tail, phase), 2, ink.Alpha(.32*opacity))
	pt.StrokePath(path.Trim(phase-tail*.5, phase), 2.5, ink.Alpha(.62*opacity))
	pt.StrokePath(path.Trim(phase-2/length, phase+2/length), 4, ink.Alpha(opacity))
}

func (a *app) drawMap(c *ui.Context, p *kit.Palette, g *service.Graph, cards []mapCard, wires []mapWire, h float32, focus service.GraphRef, key string) {
	vertical := focus.Name != ""
	hover := -1
	box := ui.Box(c).FillWidth().Height(h).Shrink(0)
	box.Draw(func(pt *ui.Painter, r ui.Rect) {
		moving := len(wires) > 0 && !pt.Preferences().ReduceMotion
		var phase float32
		if moving {
			// 仅重绘可见的连线，地图布局和资源快照不随动画重建。
			pt.AnimationFrameRate(30)
			const period = 2 * time.Second
			phase = float32(pt.Now().UnixNano()%int64(period)) / float32(period)
		}
		for _, wire := range wires {
			s, d := cards[wire.start], cards[wire.end]
			x, y := r.X+r.W*s.x, r.Y+s.y
			u, v := r.X+r.W*d.x, r.Y+d.y
			var path ui.Path
			if vertical {
				y += mapHeight / 2
				v -= mapHeight / 2
				mid := (y + v) / 2
				path.MoveTo(x, y).CubeTo(x, mid, u, mid, u, v)
			} else {
				x += r.W*s.w/2 - 12
				u -= r.W*d.w/2 - 12
				mid := (x + u) / 2
				path.MoveTo(x, y).CubeTo(mid, y, mid, v, u, v)
			}
			col := p.Card.Mix(p.Mute, .52)
			ink := p.Accent.Mix(p.Mute, .32)
			if vertical && (d.id == focus || s.id == focus) {
				col = p.Green
				ink = p.Accent.Mix(p.Ink, .24)
			}
			if s.id.Kind == "Pod" {
				path.Dash(0, 4, 3)
			}
			if hover == wire.start || hover == wire.end {
				col = p.Blue
				ink = p.Blue.Mix(p.Ink, .32)
			}
			pt.StrokePath(&path, 1.5, col)
			if moving {
				// 相邻层错开起点，同一资源分出的光点同步前进。
				offset := s.x
				if vertical {
					offset = s.y / h
				}
				length := max(4, float32(math.Hypot(float64(u-x), float64(v-y))))
				mapPulse(pt, &path, phase-offset, length, ink)
			}
		}
	})
	box.Children(func() {
		for i, item := range cards {
			id := item.id
			ui.Box(c).Absolute().LeftPercent(100*(item.x-item.w/2)).WidthPercent(100*item.w).Top(item.y-mapHeight/2).Height(mapHeight).Padding(0, 12).Children(func() {
				if item.more > 0 {
					kit.Btn(c, p, fmt.Sprintf(i18n.T("展开其余 %d 项"), item.more)).Height(mapHeight).Center().OnClick(func() { a.topology.expanded[key] = true })
					return
				}
				icon, title := mapKind(id.Kind)
				b := ui.ButtonBase(c).Row().Height(mapHeight).FillWidth().Padding(0, 10).AlignItems(ui.Center).Gap(7).Radius(10).Background(p.Card).Border(1, p.Hair).
					Label(id.Kind + " " + id.Name).Tooltip(id.Kind + " · " + id.Namespace + "\n" + id.Name)
				if id == focus {
					b.Background(p.Card.Mix(p.Green, .09)).Border(1.5, p.Green)
				} else {
					b.OnClick(func() { a.openMapRef(id) })
				}
				if b.Hovered() {
					hover = i
					b.BorderColor(p.Blue)
				}
				b.Children(func() {
					icon.Draw(c, p, 16)
					ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
						ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
							if pod := g.Pods[id]; pod != nil {
								kit.Dot(c, pages.PodStatusColor(p, *pod))
								title += " · " + domain.PodStatusText(*pod)
							} else if id.Kind == "Node" {
								for _, node := range a.Nodes {
									if node.Name == id.Name {
										if domain.NodeReady(node) {
											kit.Dot(c, p.Good)
											title += i18n.T(" · 就绪")
										} else {
											kit.Dot(c, p.Signal)
											title += i18n.T(" · 未就绪")
										}
										break
									}
								}
							}
							ui.Text(c, title).FontSize(11).TextColor(p.Mute).SingleLine().Shrink(1)
						})
						ui.Text(c, id.Name).FontSize(12.5).FontWeight(600).TextColor(p.Ink).SingleLine().TruncateMiddle().FillWidth()
					})
				})
			})
		}
	})
}

// 按稳定的资源键保留滚动位置，只有筛选、折叠或快照变化时重排。
func (m *mapState) mapLines(g *service.Graph) []mapLine {
	if m.lines != nil && m.GraphFilter == m.cachedFilter {
		return m.lines
	}
	if m.GraphFilter != m.cachedFilter {
		m.list.ScrollTo(0, ui.Start)
	}
	m.cachedFilter = m.GraphFilter
	bands := g.Bands(&m.GraphFilter, allNamespaces)
	lines := []mapLine{}
	for _, band := range kit.SortedKeys(bands) {
		rows := bands[band]
		fold := fmt.Sprint(m.Group, "/", band)
		lines = append(lines, mapLine{key: fold, band: band, count: len(rows)})
		if !m.folded[fold] || m.opening[fold] > 0 {
			for _, key := range kit.SortedKeys(rows) {
				lines = append(lines, mapLine{key: fold + "/" + key, band: fold, row: rows[key]})
			}
		}
	}
	m.lines = lines
	return lines
}

// 动画挂在地图面板上，分组标题滚出可见区后仍能完成收放。
func (m *mapState) animateGroups(panel ui.Element) {
	for key, progress := range m.opening {
		target := float32(1)
		if m.folded[key] {
			target = 0
		}
		if progress < 0 {
			panel.Jump(key, 1-target)
		}
		progress = panel.AnimateTo(key, target, kit.PageMotion)
		if progress == target {
			delete(m.opening, key)
			if target == 0 {
				m.lines = nil
			}
		} else {
			m.opening[key] = progress
		}
	}
}

func (m *mapState) toggleGroup(key string) {
	if m.opening == nil {
		m.opening = make(map[string]float32)
	}
	if _, moving := m.opening[key]; !moving {
		m.opening[key] = -1
	}
	m.folded[key] = !m.folded[key]
	if !m.folded[key] {
		m.lines = nil
	}
}

func (a *app) clusterMap(c *ui.Context, p *kit.Palette) {
	g := a.mapGraph(c)
	m := &a.topology
	if m.Namespace == "" {
		m.Namespace = allNamespaces
	}
	ui.Column(c).Fill().Children(func() {
		kit.PageHead(c, p, i18n.T("工作区"), i18n.T("资源地图"), fmt.Sprintf(i18n.T("%d 个 Pod"), len(g.Pods)), func() {
			kit.Seg(c, p, &m.Group, i18n.T("命名空间"), i18n.T("节点"), i18n.T("应用分组"))
		})
		ui.Row(c).Wrap().Padding(0, kit.PageListInset, 10, kit.PageListInset).Gap(10).AlignItems(ui.Center).Children(func() {
			kit.SearchField(c, p, &m.Query, i18n.T("搜索资源名称或类型"), i18n.T("搜索地图"))
			opts := []string{allNamespaces}
			for _, ns := range a.Namespaces {
				opts = append(opts, ns.Name)
			}
			kit.DropDown(c, p, &m.Namespace, opts, i18n.T("地图命名空间"), kit.FigNamespace)
			kit.Seg(c, p, &m.Health, i18n.T("全部"), i18n.T("需要关注"))
		})
		a.mapNotice(c, p)
		panel := ui.Column(c).Grow(1).MinHeight(0).Margin(0, kit.PageListInset, 12, kit.PageListInset).Radius(11).Clip().Background(p.Card)
		m.animateGroups(panel)
		lines := m.mapLines(g)
		panel.Children(func() {
			head := ui.Column(c).Height(40).Shrink(0).ClipX().Children(func() {
				ui.Row(c).Grow(1).MinWidth(880).AlignItems(ui.Center).Children(func() {
					for _, title := range []string{i18n.T("入口"), i18n.T("服务"), i18n.T("工作负载"), "Pod", i18n.T("配置与存储")} {
						ui.Text(c, title).WidthPercent(20).TextAlign(ui.Center).FontSize(12).FontWeight(600).TextColor(p.Ink2)
					}
				})
			})
			if len(lines) == 0 {
				ui.Text(c, i18n.T("没有符合条件的资源")).Padding(34, 0).TextAlign(ui.Center).FillWidth().TextColor(p.Mute)
				return
			}
			m.list.Key = func(i int) any { return lines[i].key }
			list := ui.List(c, &m.list, len(lines), func(i int) {
				line := lines[i]
				if line.row != nil {
					a.drawBandRow(c, p, g, line.row, line.key, line.band)
					return
				}
				fold, band := line.key, line.band
				b := ui.ButtonBase(c.Key(fold)).Row().FillWidth().Height(34).Padding(0, 14).Gap(8).AlignItems(ui.Center).Background(p.Paper2).OnClick(func() { m.toggleGroup(fold) })
				b.Children(func() {
					progress, moving := m.opening[fold]
					if !moving && !m.folded[fold] {
						progress = 1
					}
					ui.Text(c, "›").Width(14).TextAlign(ui.Center).TextColor(p.Mute).Rotate(90 * progress)
					[]kit.ThemeIcon{kit.FigNamespace, kit.FigNode, kit.FigDeployment}[m.Group].Draw(c, p, 15)
					ui.Text(c, band).FontSize(12.5).FontWeight(600).TextColor(p.Ink)
					ui.Text(c, fmt.Sprintf(i18n.T("%d 组"), line.count)).FontSize(11).TextColor(p.Mute)
				})
			}).Grow(1).MinHeight(0).RowWidth(880)
			head.ScrollWith(list)
		})
	})
}

func (a *app) drawBandRow(c *ui.Context, p *kit.Palette, g *service.Graph, row *service.GraphRow, key, fold string) {
	var cards []mapCard
	var wires []mapWire
	var prev []int
	open := a.topology.expanded[key]
	height := float32(0)
	for _, col := range row.Cols {
		n := len(col)
		if !open {
			n = min(n, 4)
		}
		height = max(height, float32(n*64+14))
	}
	for j, col := range row.Cols {
		if len(col) == 0 {
			continue
		}
		n := len(col)
		if !open {
			n = min(n, 4)
		}
		var next []int
		for i, id := range col[:n] {
			item := mapCard{id: id, x: (float32(j) + .5) / 5, y: height/2 + float32(2*i-n+1)*32, w: .2}
			if i == n-1 && len(col) > n {
				item.more = len(col) - i
			}
			for _, k := range prev {
				src := cards[k].id
				if (src.Kind == "Ingress" || src.Kind == "Pod" || j == 3) && !g.Links[[2]service.GraphRef{src, id}] {
					continue
				}
				wires = append(wires, mapWire{k, len(cards)})
			}
			next = append(next, len(cards))
			cards = append(cards, item)
		}
		prev = next
	}
	const buttonHeight = 30
	content := ui.Column(c)
	if progress, moving := a.topology.opening[fold]; moving {
		full := height + 1
		if open {
			full += buttonHeight
		}
		content.Height(full * progress).Clip().Opacity(progress).IgnoreInput(true)
	}
	content.Children(func() {
		a.drawMap(c, p, g, cards, wires, height, service.GraphRef{}, key)
		if open {
			kit.Btn(c, p, i18n.T("收起")).Height(buttonHeight).Shrink(0).AlignSelf(ui.Center).OnClick(func() { delete(a.topology.expanded, key) })
		}
		ui.Box(c).Height(1).Background(p.Hair2)
	})
}

func (a *app) podMap(c *ui.Context, p *kit.Palette, pod *core.Pod) {
	g := a.mapGraph(c)
	id := service.GraphRef{Kind: "Pod", Namespace: pod.Namespace, Name: pod.Name}
	key := "pod/" + id.Namespace + "/" + id.Name
	open := a.topology.expanded[key]
	width, _ := c.Size()
	if !a.sidebarCollapsed {
		width -= 205
	} else {
		width -= 62
	}
	slots := max(2, int((width-48)/224))
	var cards []mapCard
	var wires []mapWire
	pos := map[service.GraphRef]int{}
	y := float32(56)
	for rank, level := range g.Neighborhood(id) {
		if len(level) == 0 {
			continue
		}
		if rank == 2 {
			n := min(slots, len(level))
			if !open && len(level) > slots {
				n--
			}
			level[0], level[n/2] = level[n/2], level[0]
		}
		for i, x := range level {
			if !open && i >= slots {
				break
			}
			if i > 0 && i%slots == 0 {
				y += 68
			}
			n := min(slots, len(level)-i/slots*slots)
			item := mapCard{id: x, x: .5 + float32(2*(i%slots)-n+1)/(2*float32(slots)), y: y, w: 1 / float32(slots)}
			if !open && i == slots-1 && len(level) > slots {
				item.more = len(level) - i
			}
			for _, parent := range g.To[x] {
				if rank == 3 && parent != id {
					continue
				}
				if k, ok := pos[parent]; ok {
					wires = append(wires, mapWire{k, len(cards)})
				}
			}
			pos[x] = len(cards)
			cards = append(cards, item)
		}
		y += 106
	}
	a.mapNotice(c, p)
	ui.Row(c).AlignItems(ui.Center).Gap(10).Padding(12, 18, 0, 18).Children(func() {
		ui.Text(c, i18n.T("实线表示归属或选择关系，虚线表示调度或资源引用")).FontSize(12).TextColor(p.Mute).Grow(1)
		if open {
			kit.Btn(c, p, i18n.T("全部收起")).OnClick(func() { delete(a.topology.expanded, key) })
		}
	})
	ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
		a.drawMap(c, p, g, cards, wires, y-48, id, key)
	})
}
