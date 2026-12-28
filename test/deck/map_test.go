package deck_test

import (
	"bytes"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"kks/internal/k8s"
	"kks/internal/service"
	"kks/internal/ui/kit"

	"kks/internal/deck"
)

func TestMapRelations(t *testing.T) {
	a := newLoadedApp()
	data := k8s.ReadTopology(t.Context(), a.Client)
	if len(data.Missing) > 0 {
		t.Fatal(data.Missing)
	}
	g := service.BuildGraph(a.Snapshot, data)
	id := service.GraphRef{Kind: "Pod", Namespace: "default", Name: "api-gateway-7d9f8c5b6d-2xq9d"}
	levels := g.Neighborhood(id)
	if len(levels[0]) != 1 || len(levels[1]) != 2 || len(levels[2]) != 3 || levels[2][0] != id || !slices.Contains(levels[3], service.GraphRef{Kind: "Secret", Namespace: "default", Name: "api-gateway-creds"}) {
		t.Fatal(levels)
	}
	if got := g.Bands(&service.GraphFilter{Query: "api-gateway", Health: 1}, deck.AllNamespaces); len(got) != 1 || len(got["default"]) != 1 {
		t.Fatal(got)
	}
}

func TestMapView(t *testing.T) {
	a := newLoadedApp()
	a.Router = ui.NewRouter("/map")
	tt := ui.NewTester(a.View, 1440, 900)
	settleView(tt)
	name := "api-gateway-7d9f8c5b6d-2xq9d"
	mustClick(t, tt, name)
	settleView(tt)
	if a.DetailTab != 4 || a.Router.Path() != "/pod/default/"+name {
		t.Fatal(a.Router.Path())
	}
	if _, ok := tt.Find("api-gateway-creds"); !ok {
		t.Fatal("缺少关联密钥")
	}
}

func TestMapSelectorScope(t *testing.T) {
	a := newLoadedApp()
	ctx := t.Context()
	_, err := a.Client.Kubernetes().CoreV1().Services("default").Create(ctx, &core.Service{ObjectMeta: meta.ObjectMeta{Name: "manual", Namespace: "default"}}, meta.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	data := k8s.ReadTopology(ctx, a.Client)
	var pods []core.Pod
	for _, ns := range []string{"default", "orders"} {
		pods = append(pods, core.Pod{ObjectMeta: meta.ObjectMeta{Name: "same", Namespace: ns, Labels: map[string]string{"app": "api-gateway"}}})
	}
	g := service.BuildGraph(service.Snapshot{Pods: pods}, data)
	id := service.GraphRef{Kind: "Pod", Name: "same", Namespace: "default"}
	if len(g.To[id]) != 1 || g.To[id][0].Name != "api-gateway" {
		t.Fatal(g.To[id])
	}
	id.Namespace = "orders"
	if len(g.To[id]) != 0 {
		t.Fatal(g.To[id])
	}
}

func TestMapWatchAndFold(t *testing.T) {
	a := newLoadedApp()
	a.Router = ui.NewRouter("/map")
	tt := ui.NewTester(a.View, 1280, 1400)
	settleView(tt)
	name := "api-gateway-7d9f8c5b6d-2xq9d"
	toggle := func() {
		t.Helper()
		mustClick(t, tt, "default")
		tt.Frame()
	}
	nextY := func(d time.Duration) float32 {
		t.Helper()
		tt.Advance(d)
		tt.Frame()
		r := mustFind(t, tt, "kube-system")
		return r.Y
	}
	start := nextY(0)
	toggle()
	mid := nextY(kit.PageMotion.Duration / 3)
	end := nextY(kit.PageMotion.Duration)
	if !(start > mid && mid > end) {
		t.Fatalf("收起时下方分组未平滑上移：%v → %v → %v", start, mid, end)
	}
	if _, ok := tt.Find(name); ok {
		t.Fatal("命名空间未折叠")
	}
	toggle()
	mid = nextY(kit.PageMotion.Duration / 3)
	if y := nextY(kit.PageMotion.Duration); !(end < mid && mid < y && y == start) {
		t.Fatalf("展开时分组位置异常：%v → %v → %v，预期回到 %v", end, mid, y, start)
	}
	if _, ok := tt.Find(name); !ok {
		t.Fatal("命名空间未展开")
	}
	toggle()
	mid = nextY(kit.PageMotion.Duration / 3)
	toggle()
	if y := nextY(0); y != mid {
		t.Fatalf("中途反向时位置跳变：%v → %v", mid, y)
	}
	if y := nextY(kit.PageMotion.Duration); y != start {
		t.Fatalf("中途反向后未恢复展开位置：%v", y)
	}
	a.ApplyChanges(k8s.ResourceChanges{Pods: []core.Pod{}})
	tt.Frame()
	if _, ok := tt.Find(name); ok {
		t.Fatal("已删除的 Pod 仍在地图中")
	}
}

func TestMapFoldReducedMotion(t *testing.T) {
	a := newLoadedApp()
	a.Router = ui.NewRouter("/map")
	tt := ui.NewTesterWith(a.View, 1100, 750, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	for _, folded := range []bool{true, false} {
		mustClick(t, tt, "default")
		tt.Frame()
		if tt.HasText("api-gateway-7d9f8c5b6d-2xq9d") == folded || len(a.Topology.Opening) != 0 {
			t.Fatalf("减少动态效果时应立即完成切换，收起=%v", folded)
		}
	}
}

func TestMapFlow(t *testing.T) {
	for _, vertical := range []bool{false, true} {
		for _, reduce := range []bool{false, true} {
			a := newApp()
			cards := []deck.MapCard{
				{ID: service.GraphRef{Kind: "Service", Name: "api"}, X: .25, Y: 100, W: .32},
				{ID: service.GraphRef{Kind: "Pod", Name: "api-1"}, X: .75, Y: 100, W: .32},
			}
			var focus service.GraphRef
			if vertical {
				cards[0].X, cards[1].X = .5, .5
				cards[0].Y, cards[1].Y = 40, 160
				cards[0].ID.Kind = "Pod"
				cards[1].ID.Kind = "ConfigMap"
				focus = cards[0].ID
			}
			tt := ui.NewTesterWith(func(c *ui.Context) {
				a.DrawMap(c, &kit.LightPal, &service.Graph{}, cards, []deck.MapWire{{Start: 0, End: 1}}, 200, focus, "test")
			}, 500, 200, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: reduce}})
			first := slices.Clone(tt.Image().Pix)
			tt.Advance(500 * time.Millisecond)
			if bytes.Equal(first, tt.Image().Pix) != reduce {
				t.Fatalf("连线动画状态异常，纵向=%v，减少动态效果=%v", vertical, reduce)
			}
		}
	}
}

func TestMapResourceBorder(t *testing.T) {
	a := newApp()
	cards := []deck.MapCard{{ID: service.GraphRef{Kind: "Service", Name: "dns"}, X: .5, Y: 50, W: .5}}
	for _, p := range []*kit.Palette{&kit.LightPal, &kit.DarkPal, &kit.DarkGlassPal} {
		for _, focus := range []service.GraphRef{{}, {Kind: "Pod", Name: "dns-pod"}} {
			tt := ui.NewTester(func(c *ui.Context) {
				a.DrawMap(c, p, &service.Graph{}, cards, nil, 100, focus, "test")
			}, 400, 100)
			tt.SetScale(2)
			tt.Frame()
			r := mustFind(t, tt, "Service dns")
			got := tt.Image().RGBAAt(int((r.X+r.W/2)*2), int(r.Y*2))
			if got.R != p.Hair.R || got.G != p.Hair.G || got.B != p.Hair.B {
				t.Fatalf("深色=%v，焦点=%v，服务节点边框颜色异常 %v", p.Dark, focus, got)
			}
		}
	}
}
