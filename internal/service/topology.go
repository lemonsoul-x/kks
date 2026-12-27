package service

import (
	"slices"
	"strings"

	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/labels"

	"kks/internal/domain"
	"kks/internal/i18n"
	"kks/internal/k8s"
)

// GraphRef 是拓扑图中资源的唯一标识。
type GraphRef = k8s.ObjectRef

// GraphFilter 描述资源地图的搜索、命名空间、分组与健康筛选条件。
type GraphFilter struct {
	Query, Namespace string
	Group, Health    int
}

// GraphRow 表示拓扑图中的一个 5 列资源链路行（Ingress / Service / Workload / Pod / Storage&Config）。
type GraphRow struct {
	Cols    [5][]GraphRef
	Problem bool
}

// Add 向指定列去重追加一个资源节点。
func (r *GraphRow) Add(col int, id GraphRef) {
	if !slices.Contains(r.Cols[col], id) {
		r.Cols[col] = append(r.Cols[col], id)
	}
}

// Matches 判断该行是否包含匹配关键词的资源。
func (r *GraphRow) Matches(q string) bool {
	if q == "" {
		return true
	}
	for _, col := range r.Cols {
		for _, id := range col {
			if strings.Contains(strings.ToLower(id.Kind+" "+id.Namespace+" "+id.Name), q) {
				return true
			}
		}
	}
	return false
}

// Graph 持有集群资源间的双向邻接表与 Pod 引用索引。
type Graph struct {
	Links   map[[2]GraphRef]bool
	Pods    map[GraphRef]*core.Pod
	From    map[GraphRef][]GraphRef
	To      map[GraphRef][]GraphRef
	Objects []GraphRef
}

// Link 建立一条从 x 到 y 的有向关系边（自动去重并过滤空名）。
func (g *Graph) Link(x, y GraphRef) {
	if x.Name == "" || y.Name == "" || g.Links[[2]GraphRef{x, y}] {
		return
	}
	g.Links[[2]GraphRef{x, y}] = true
	g.From[x] = append(g.From[x], y)
	g.To[y] = append(g.To[y], x)
}

// RefLess 提供资源引用的稳定排序比较。
func RefLess(a, b GraphRef) int {
	if a.Kind != b.Kind {
		return strings.Compare(a.Kind, b.Kind)
	}
	if a.Namespace != b.Namespace {
		return strings.Compare(a.Namespace, b.Namespace)
	}
	return strings.Compare(a.Name, b.Name)
}

// BuildGraph 结合核心资源快照与补充拓扑数据构建完整资源关系图。
func BuildGraph(r Snapshot, t *k8s.Topology) *Graph {
	g := &Graph{
		Links:   map[[2]GraphRef]bool{},
		Pods:    map[GraphRef]*core.Pod{},
		From:    map[GraphRef][]GraphRef{},
		To:      map[GraphRef][]GraphRef{},
		Objects: slices.Clone(t.Objects),
	}
	if r.Deployments != nil {
		for i := range r.Deployments.Items {
			d := &r.Deployments.Items[i]
			g.Objects = append(g.Objects, GraphRef{Kind: "Deployment", Namespace: d.Namespace, Name: d.Name})
		}
	}
	for svc, ings := range t.Ingresses {
		for _, in := range ings {
			g.Link(in, svc)
		}
	}
	for i := range r.Pods {
		p := &r.Pods[i]
		id := GraphRef{Kind: "Pod", Namespace: p.Namespace, Name: p.Name}
		g.Pods[id] = p
		g.Link(t.Workload(p), id)
		for _, s := range t.Selectors[p.Namespace] {
			if s.Selector.Matches(labels.Set(p.Labels)) {
				g.Link(s.ObjectRef, id)
			}
		}
		use := func(kind, name string) { g.Link(id, GraphRef{Kind: kind, Namespace: p.Namespace, Name: name}) }
		g.Link(id, GraphRef{Kind: "Node", Name: p.Spec.NodeName})
		use("ServiceAccount", p.Spec.ServiceAccountName)
		for _, s := range p.Spec.ImagePullSecrets {
			use("Secret", s.Name)
		}
		for _, s := range domain.EnvRefs(*p) {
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

// Bands 按分组方式、命名空间、健康度与搜索关键词聚合出带状资源链路。
func (g *Graph) Bands(m *GraphFilter, allNamespaces string) map[string]map[string]*GraphRow {
	bands := map[string]map[string]*GraphRow{}
	used := map[GraphRef]bool{}
	row := func(id GraphRef, p *core.Pod) *GraphRow {
		band := id.Namespace
		switch m.Group {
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
			bands[band] = map[string]*GraphRow{}
		}
		key := id.Namespace + "/" + id.Kind + "/" + id.Name
		if bands[band][key] == nil {
			bands[band][key] = &GraphRow{}
		}
		return bands[band][key]
	}
	service := func(r *GraphRow, s GraphRef) {
		used[s] = true
		r.Add(1, s)
		for _, in := range g.To[s] {
			used[in] = true
			r.Add(0, in)
		}
	}
	include := func(id GraphRef) bool {
		return m.Namespace == "" || m.Namespace == allNamespaces || m.Namespace == id.Namespace
	}
	for id, p := range g.Pods {
		if !include(id) {
			continue
		}
		owner := id
		for _, x := range g.To[id] {
			if x.Kind != "Service" && x.Kind != "NetworkPolicy" {
				owner = x
				break
			}
		}
		r := row(owner, p)
		if owner != id {
			used[owner] = true
			r.Add(2, owner)
		}
		r.Cols[3] = append(r.Cols[3], id)
		r.Problem = r.Problem || domain.PodProblem(*p)
		for _, x := range g.To[id] {
			if x.Kind == "Service" {
				service(r, x)
			}
		}
		for _, x := range g.From[id] {
			if x.Kind != "Node" && x.Kind != "ServiceAccount" {
				used[x] = true
				r.Add(4, x)
			}
		}
	}
	for _, x := range g.Objects {
		if include(x) && !used[x] && x.Kind == "Service" {
			service(row(x, nil), x)
		}
	}
	for _, x := range g.Objects {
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
		row(x, nil).Add(col, x)
	}
	q := strings.ToLower(strings.TrimSpace(m.Query))
	for band, rows := range bands {
		for key, r := range rows {
			if (m.Health == 1 && !r.Problem) || !r.Matches(q) {
				delete(rows, key)
				continue
			}
			for _, col := range r.Cols {
				slices.SortFunc(col, RefLess)
				if len(col) > 0 && col[0].Kind == "Pod" {
					slices.SortStableFunc(col, func(a, b GraphRef) int {
						if q != "" {
							ma, mb := strings.Contains(a.Name, q), strings.Contains(b.Name, q)
							if ma != mb {
								if ma {
									return -1
								}
								return 1
							}
						}
						return domain.PodRank(g.Pods[a]) - domain.PodRank(g.Pods[b])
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

// Neighborhood 计算单个 Pod 在四层关系图中的邻域节点。
func (g *Graph) Neighborhood(id GraphRef) [4][]GraphRef {
	var levels [4][]GraphRef
	seen := map[GraphRef]bool{}
	add := func(i int, x GraphRef) {
		if !seen[x] {
			seen[x] = true
			levels[i] = append(levels[i], x)
		}
	}
	add(2, id)
	for _, x := range g.To[id] {
		add(1, x)
		for _, in := range g.To[x] {
			add(0, in)
		}
		if x.Kind != "NetworkPolicy" {
			for _, peer := range g.From[x] {
				add(2, peer)
			}
		}
	}
	for _, x := range g.From[id] {
		add(3, x)
	}
	for i, col := range levels {
		if i == 2 {
			col = col[1:]
		}
		slices.SortFunc(col, RefLess)
	}
	return levels
}
