package deck

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/labels"
	"kube-deck/internal/i18n"
	"kube-deck/internal/k8s"
)

type mapRef = k8s.ObjectRef

type mapState struct {
	data             *k8s.Topology
	loaded, observed time.Time
	loading          bool
	graph            *resourceGraph
	mapFilter
	list         ui.ListState
	cachedFilter mapFilter
	lines        []mapLine

	folded, expanded map[string]bool
	opening          map[string]float32
}

type mapFilter struct {
	query, namespace string
	group, health    int
}

type mapLine struct {
	key, band string
	count     int
	row       *mapRow
}

type resourceGraph struct {
	links map[[2]mapRef]bool
	pods  map[mapRef]*core.Pod
	// 两个方向都索引，详情页只遍历当前 Pod 的邻居。
	from, to map[mapRef][]mapRef
	objects  []mapRef
}

func (g *resourceGraph) link(x, y mapRef) {
	if x.Name == "" || y.Name == "" || g.links[[2]mapRef{x, y}] {
		return
	}
	g.links[[2]mapRef{x, y}] = true
	g.from[x] = append(g.from[x], y)
	g.to[y] = append(g.to[y], x)
}

func buildGraph(r resources, t *k8s.Topology) *resourceGraph {
	g := &resourceGraph{links: map[[2]mapRef]bool{}, pods: map[mapRef]*core.Pod{}, from: map[mapRef][]mapRef{}, to: map[mapRef][]mapRef{}, objects: slices.Clone(t.Objects)}
	if r.deployments != nil {
		for i := range r.deployments.Items {
			d := &r.deployments.Items[i]
			g.objects = append(g.objects, mapRef{Kind: "Deployment", Namespace: d.Namespace, Name: d.Name})
		}
	}
	for svc, ings := range t.Ingresses {
		for _, in := range ings {
			g.link(in, svc)
		}
	}
	for i := range r.pods {
		p := &r.pods[i]
		id := mapRef{Kind: "Pod", Namespace: p.Namespace, Name: p.Name}
		g.pods[id] = p
		g.link(t.Workload(p), id)
		for _, s := range t.Selectors[p.Namespace] {
			if s.Selector.Matches(labels.Set(p.Labels)) {
				g.link(s.ObjectRef, id)
			}
		}
		use := func(kind, name string) { g.link(id, mapRef{Kind: kind, Namespace: p.Namespace, Name: name}) }
		g.link(id, mapRef{Kind: "Node", Name: p.Spec.NodeName})
		use("ServiceAccount", p.Spec.ServiceAccountName)
		for _, s := range p.Spec.ImagePullSecrets {
			use("Secret", s.Name)
		}
		for _, s := range envRefs(*p) {
			kind, name, _ := strings.Cut(s, " ")
			use(kind, name)
		}
		for _, v := range p.Spec.Volumes {
			switch {
			case v.ConfigMap != nil:
				use("ConfigMap", v.ConfigMap.Name)
			case v.Secret != nil:
				use("Secret", v.Secret.SecretName)
			case v.PersistentVolumeClaim != nil:
				use("PersistentVolumeClaim", v.PersistentVolumeClaim.ClaimName)
			case v.Projected != nil:
				for _, src := range v.Projected.Sources {
					if src.ConfigMap != nil {
						use("ConfigMap", src.ConfigMap.Name)
					}
					if src.Secret != nil {
						use("Secret", src.Secret.Name)
					}
				}
			}
		}
	}
	return g
}

// 仅在地图可见时补充未被主窗口监听的资源，刷新时继续显示上一份快照。
func (a *app) mapGraph(c *ui.Context) *resourceGraph {
	m := &a.topology
	if m.data == nil {
		m.data = &k8s.Topology{}
		m.folded = map[string]bool{}
		m.expanded = map[string]bool{}
	}
	const interval = 30 * time.Second
	if !m.loading && time.Since(m.loaded) >= interval && a.client != nil {
		m.loading = true
		client, prev := a.client, m.data
		fetch := func() {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			data := k8s.ReadTopology(ctx, client)
			a.runAfter(func() {
				if a.client == client && m.data == prev {
					m.data = data
					m.loaded = time.Now()
					m.loading = false
					m.graph = nil
				}
			})
		}
		if a.win == nil {
			fetch()
		} else {
			go fetch()
		}
	}
	if !m.loading && a.client != nil {
		c.After(time.Until(m.loaded.Add(interval)))
	}
	if m.graph == nil || m.observed != a.observedAt {
		m.lines = nil
		m.graph = buildGraph(a.resources, m.data)
		m.observed = a.observedAt
	}
	return m.graph
}

func refLess(a, b mapRef) int {
	if a.Kind != b.Kind {
		return strings.Compare(a.Kind, b.Kind)
	}
	if a.Namespace != b.Namespace {
		return strings.Compare(a.Namespace, b.Namespace)
	}
	return strings.Compare(a.Name, b.Name)
}

type mapRow struct {
	cols    [5][]mapRef
	problem bool
}

func (r *mapRow) add(col int, id mapRef) {
	if !slices.Contains(r.cols[col], id) {
		r.cols[col] = append(r.cols[col], id)
	}
}

func (r *mapRow) matches(q string) bool {
	if q == "" {
		return true
	}
	for _, col := range r.cols {
		for _, id := range col {
			if strings.Contains(strings.ToLower(id.Kind+" "+id.Namespace+" "+id.Name), q) {
				return true
			}
		}
	}
	return false
}

func (g *resourceGraph) bands(m *mapFilter) map[string]map[string]*mapRow {
	bands := map[string]map[string]*mapRow{}
	used := map[mapRef]bool{}
	row := func(id mapRef, p *core.Pod) *mapRow {
		band := id.Namespace
		switch m.group {
		case 1:
			band = i18n.T("未调度或无关联 Pod")
			if p != nil && p.Spec.NodeName != "" {
				band = p.Spec.NodeName
			}
		case 2:
			band = i18n.T("无应用标签")
			if p != nil {
				for _, key := range []string{"app.kubernetes.io/name", "app", "k8s-app"} {
					if p.Labels[key] != "" {
						band = p.Labels[key]
						break
					}
				}
			}
		}
		if bands[band] == nil {
			bands[band] = map[string]*mapRow{}
		}
		key := id.Namespace + "/" + id.Kind + "/" + id.Name
		if bands[band][key] == nil {
			bands[band][key] = &mapRow{}
		}
		return bands[band][key]
	}
	service := func(r *mapRow, s mapRef) {
		used[s] = true
		r.add(1, s)
		for _, in := range g.to[s] {
			used[in] = true
			r.add(0, in)
		}
	}
	include := func(id mapRef) bool {
		return m.namespace == "" || m.namespace == allNamespaces || m.namespace == id.Namespace
	}
	for id, p := range g.pods {
		if !include(id) {
			continue
		}
		owner := id
		for _, x := range g.to[id] {
			if x.Kind != "Service" && x.Kind != "NetworkPolicy" {
				owner = x
				break
			}
		}
		r := row(owner, p)
		if owner != id {
			used[owner] = true
			r.add(2, owner)
		}
		r.cols[3] = append(r.cols[3], id)
		r.problem = r.problem || podProblem(*p)
		for _, x := range g.to[id] {
			if x.Kind == "Service" {
				service(r, x)
			}
		}
		for _, x := range g.from[id] {
			if x.Kind != "Node" && x.Kind != "ServiceAccount" {
				used[x] = true
				r.add(4, x)
			}
		}
	}
	// 无后端的服务、零副本工作负载、未挂载的卷也要可见。
	for _, x := range g.objects {
		if include(x) && !used[x] && x.Kind == "Service" {
			service(row(x, nil), x)
		}
	}
	for _, x := range g.objects {
		if !include(x) || used[x] {
			continue
		}
		col := 2
		switch x.Kind {
		case "PersistentVolumeClaim":
			col = 4
		case "Ingress":
			col = 0
		}
		row(x, nil).add(col, x)
	}
	q := strings.ToLower(strings.TrimSpace(m.query))
	for band, rows := range bands {
		for key, r := range rows {
			if (m.health == 1 && !r.problem) || !r.matches(q) {
				delete(rows, key)
				continue
			}
			for _, col := range r.cols {
				slices.SortFunc(col, refLess)
				if len(col) > 0 && col[0].Kind == "Pod" {
					// 异常副本在折叠时也应优先可见。
					slices.SortStableFunc(col, func(a, b mapRef) int {
						if q != "" {
							ma, mb := strings.Contains(a.Name, q), strings.Contains(b.Name, q)
							if ma != mb {
								if ma {
									return -1
								}
								return 1
							}
						}
						return podRank(g.pods[a]) - podRank(g.pods[b])
					})
				}
			}
		}
		if len(rows) == 0 {
			delete(bands, band)
		}
	}
	return bands
}

// 详情只沿归属或服务选择关系找同组 Pod，不因共用节点或密钥而扩大范围。
func (g *resourceGraph) neighborhood(id mapRef) [4][]mapRef {
	var levels [4][]mapRef
	seen := map[mapRef]bool{}
	add := func(i int, x mapRef) {
		if !seen[x] {
			seen[x] = true
			levels[i] = append(levels[i], x)
		}
	}
	add(2, id)
	for _, x := range g.to[id] {
		add(1, x)
		for _, in := range g.to[x] {
			add(0, in)
		}
		if x.Kind != "NetworkPolicy" {
			for _, peer := range g.from[x] {
				add(2, peer)
			}
		}
	}
	for _, x := range g.from[id] {
		add(3, x)
	}
	for i, col := range levels {
		if i == 2 {
			col = col[1:]
		}
		slices.SortFunc(col, refLess)
	}
	return levels
}

func (a *app) mapNotice(c *ui.Context, p *pal) {
	m := &a.topology
	if len(m.data.Missing) > 0 {
		s := i18n.T("部分资源未加载 · ") + strings.Join(m.data.Missing, i18n.T("、"))
		ui.Text(c, s).FontSize(12).TextColor(p.warn).SingleLine().Tooltip(s).Margin(4, 20)
	} else if m.loading {
		ui.Text(c, i18n.T("正在同步资源关系…")).FontSize(12).TextColor(p.mute).Margin(4, 20)
	}
}

var mapIcon = mustIcon(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="6" cy="12" r="3"/><circle cx="18" cy="5" r="3"/><circle cx="18" cy="19" r="3"/><path d="M9 12h3V5h3M12 12v7h3"/></svg>`)
var figMap = themeIcon{mapIcon, mapIcon}

func mapKind(k string) (themeIcon, string) {
	switch k {
	case "Pod":
		return figPod, "Pod"
	case "Node":
		return figNode, i18n.T("节点")
	case "Service":
		return figNetwork, i18n.T("服务")
	case "Ingress":
		return figNetwork, i18n.T("入口")
	case "NetworkPolicy":
		return figNetwork, i18n.T("网络策略")
	case "PersistentVolumeClaim":
		return figStorage, i18n.T("持久卷申领")
	case "Secret", "ConfigMap":
		return figConfiguration, k
	case "ServiceAccount":
		return figAccess, i18n.T("服务账号")
	case "Deployment":
		return figDeployment, i18n.T("部署")
	}
	return figDeployment, k
}

func (a *app) openMapRef(id mapRef) {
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
	for route, page := range catalogPages {
		for _, kind := range page.kinds {
			if kind.Name == id.Kind {
				a.openPage(route)
				a.loadBrowser(route, kind, id.Namespace, id.Name)
				return
			}
		}
	}
	a.topology.query = id.Name
	a.topology.namespace = id.Namespace
	a.topology.health = 0
	a.topology.group = 0
	delete(a.topology.folded, "0/"+id.Namespace)
	a.topology.lines = nil
	a.openPage("/map")
}

const mapHeight = 56

type mapCard struct {
	id mapRef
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

func (a *app) drawMap(c *ui.Context, p *pal, g *resourceGraph, cards []mapCard, wires []mapWire, h float32, focus mapRef, key string) {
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
			col := p.card.Mix(p.mute, .52)
			ink := p.accent.Mix(p.mute, .32)
			if vertical && (d.id == focus || s.id == focus) {
				col = p.green
				ink = p.accent.Mix(p.ink, .24)
			}
			if s.id.Kind == "Pod" {
				path.Dash(0, 4, 3)
			}
			if hover == wire.start || hover == wire.end {
				col = p.blue
				ink = p.blue.Mix(p.ink, .32)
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
					btn(c, p, fmt.Sprintf(i18n.T("展开其余 %d 项"), item.more)).Height(mapHeight).Center().OnClick(func() { a.topology.expanded[key] = true })
					return
				}
				icon, title := mapKind(id.Kind)
				b := ui.ButtonBase(c).Row().Height(mapHeight).FillWidth().Padding(0, 10).AlignItems(ui.Center).Gap(7).Radius(10).Background(p.card).Border(1, p.hair).
					Label(id.Kind + " " + id.Name).Tooltip(id.Kind + " · " + id.Namespace + "\n" + id.Name)
				if id == focus {
					b.Background(p.card.Mix(p.green, .09)).Border(1.5, p.green)
				} else {
					b.OnClick(func() { a.openMapRef(id) })
				}
				if b.Hovered() {
					hover = i
					b.BorderColor(p.blue)
				}
				b.Children(func() {
					icon.draw(c, p, 16)
					ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
						ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
							if pod := g.pods[id]; pod != nil {
								dot(c, podStatusColor(p, *pod))
								title += " · " + podStatusText(*pod)
							} else if id.Kind == "Node" {
								for _, node := range a.nodes {
									if node.Name == id.Name {
										if nodeReady(node) {
											dot(c, p.good)
											title += i18n.T(" · 就绪")
										} else {
											dot(c, p.signal)
											title += i18n.T(" · 未就绪")
										}
										break
									}
								}
							}
							ui.Text(c, title).FontSize(11).TextColor(p.mute).SingleLine().Shrink(1)
						})
						ui.Text(c, id.Name).FontSize(12.5).FontWeight(600).TextColor(p.ink).SingleLine().TruncateMiddle().FillWidth()
					})
				})
			})
		}
	})
}

// 按稳定的资源键保留滚动位置，只有筛选、折叠或快照变化时重排。
func (m *mapState) mapLines(g *resourceGraph) []mapLine {
	if m.lines != nil && m.mapFilter == m.cachedFilter {
		return m.lines
	}
	if m.mapFilter != m.cachedFilter {
		m.list.ScrollTo(0, ui.Start)
	}
	m.cachedFilter = m.mapFilter
	bands := g.bands(&m.mapFilter)
	lines := []mapLine{}
	for _, band := range sortedKeys(bands) {
		rows := bands[band]
		fold := fmt.Sprint(m.group, "/", band)
		lines = append(lines, mapLine{key: fold, band: band, count: len(rows)})
		if !m.folded[fold] || m.opening[fold] > 0 {
			for _, key := range sortedKeys(rows) {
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
		progress = panel.AnimateTo(key, target, pageMotion)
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

func (a *app) clusterMap(c *ui.Context, p *pal) {
	g := a.mapGraph(c)
	m := &a.topology
	if m.namespace == "" {
		m.namespace = allNamespaces
	}
	ui.Column(c).Fill().Children(func() {
		pageHead(c, p, i18n.T("工作区"), i18n.T("资源地图"), fmt.Sprintf(i18n.T("%d 个 Pod"), len(g.pods)), func() {
			seg(c, p, &m.group, i18n.T("命名空间"), i18n.T("节点"), i18n.T("应用分组"))
		})
		ui.Row(c).Wrap().Padding(0, pageListInset, 10, pageListInset).Gap(10).AlignItems(ui.Center).Children(func() {
			searchField(c, p, &m.query, i18n.T("搜索资源名称或类型"), i18n.T("搜索地图"))
			opts := []string{allNamespaces}
			for _, ns := range a.namespaces {
				opts = append(opts, ns.Name)
			}
			dropDown(c, p, &m.namespace, opts, i18n.T("地图命名空间"), figNamespace)
			seg(c, p, &m.health, i18n.T("全部"), i18n.T("需要关注"))
		})
		a.mapNotice(c, p)
		panel := ui.Column(c).Grow(1).MinHeight(0).Margin(0, pageListInset, 12, pageListInset).Radius(11).Clip().Background(p.card)
		m.animateGroups(panel)
		lines := m.mapLines(g)
		panel.Children(func() {
			head := ui.Column(c).Height(40).Shrink(0).ClipX().Children(func() {
				ui.Row(c).Grow(1).MinWidth(880).AlignItems(ui.Center).Children(func() {
					for _, title := range []string{i18n.T("入口"), i18n.T("服务"), i18n.T("工作负载"), "Pod", i18n.T("配置与存储")} {
						ui.Text(c, title).WidthPercent(20).TextAlign(ui.Center).FontSize(12).FontWeight(600).TextColor(p.ink2)
					}
				})
			})
			if len(lines) == 0 {
				ui.Text(c, i18n.T("没有符合条件的资源")).Padding(34, 0).TextAlign(ui.Center).FillWidth().TextColor(p.mute)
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
				b := ui.ButtonBase(c.Key(fold)).Row().FillWidth().Height(34).Padding(0, 14).Gap(8).AlignItems(ui.Center).Background(p.paper2).OnClick(func() { m.toggleGroup(fold) })
				b.Children(func() {
					progress, moving := m.opening[fold]
					if !moving && !m.folded[fold] {
						progress = 1
					}
					ui.Text(c, "›").Width(14).TextAlign(ui.Center).TextColor(p.mute).Rotate(90 * progress)
					[]themeIcon{figNamespace, figNode, figDeployment}[m.group].draw(c, p, 15)
					ui.Text(c, band).FontSize(12.5).FontWeight(600).TextColor(p.ink)
					ui.Text(c, fmt.Sprintf(i18n.T("%d 组"), line.count)).FontSize(11).TextColor(p.mute)
				})
			}).Grow(1).MinHeight(0).RowWidth(880)
			head.ScrollWith(list)
		})
	})
}

func (a *app) drawBandRow(c *ui.Context, p *pal, g *resourceGraph, row *mapRow, key, fold string) {
	var cards []mapCard
	var wires []mapWire
	var prev []int
	open := a.topology.expanded[key]
	height := float32(0)
	for _, col := range row.cols {
		n := len(col)
		if !open {
			n = min(n, 4)
		}
		height = max(height, float32(n*64+14))
	}
	for j, col := range row.cols {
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
				if (src.Kind == "Ingress" || src.Kind == "Pod" || j == 3) && !g.links[[2]mapRef{src, id}] {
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
		a.drawMap(c, p, g, cards, wires, height, mapRef{}, key)
		if open {
			btn(c, p, i18n.T("收起")).Height(buttonHeight).Shrink(0).AlignSelf(ui.Center).OnClick(func() { delete(a.topology.expanded, key) })
		}
		ui.Box(c).Height(1).Background(p.hair2)
	})
}

func (a *app) podMap(c *ui.Context, p *pal, pod *core.Pod) {
	g := a.mapGraph(c)
	id := mapRef{Kind: "Pod", Namespace: pod.Namespace, Name: pod.Name}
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
	pos := map[mapRef]int{}
	y := float32(56)
	for rank, level := range g.neighborhood(id) {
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
			for _, parent := range g.to[x] {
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
		ui.Text(c, i18n.T("实线表示归属或选择关系，虚线表示调度或资源引用")).FontSize(12).TextColor(p.mute).Grow(1)
		if open {
			btn(c, p, i18n.T("全部收起")).OnClick(func() { delete(a.topology.expanded, key) })
		}
	})
	ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
		a.drawMap(c, p, g, cards, wires, y-48, id, key)
	})
}
