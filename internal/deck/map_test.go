package deck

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
)

func TestMapRelations(t *testing.T) {
	a := newApp()
	a.ensurePods(nil)
	data := k8s.ReadTopology(t.Context(), a.client)
	if len(data.Missing) > 0 {
		t.Fatal(data.Missing)
	}
	g := service.BuildGraph(a.Snapshot, data)
	id := service.GraphRef{Kind: "Pod", Namespace: "default", Name: "api-gateway-7d9f8c5b6d-2xq9d"}
	levels := g.Neighborhood(id)
	if len(levels[0]) != 1 || len(levels[1]) != 2 || len(levels[2]) != 3 || levels[2][0] != id || !slices.Contains(levels[3], service.GraphRef{Kind: "Secret", Namespace: "default", Name: "api-gateway-creds"}) {
		t.Fatal(levels)
	}
	if got := g.Bands(&service.GraphFilter{Query: "api-gateway", Health: 1}, allNamespaces); len(got) != 1 || len(got["default"]) != 1 {
		t.Fatal(got)
	}
}

func TestMapView(t *testing.T) {
	a := newApp()
	a.ensurePods(nil)
	a.router = ui.NewRouter("/map")
	tt := ui.NewTester(a.view, 1440, 900)
	tt.Advance(time.Second)
	tt.Frame()
	name := "api-gateway-7d9f8c5b6d-2xq9d"
	if err := tt.Click(name); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	tt.Frame()
	if a.detailTab != 4 || a.router.Path() != "/pod/default/"+name {
		t.Fatal(a.router.Path())
	}
	if _, ok := tt.Find("api-gateway-creds"); !ok {
		t.Fatal("缺少关联密钥")
	}
}

func TestMapSelectorScope(t *testing.T) {
	a := newApp()
	a.ensurePods(nil)
	ctx := t.Context()
	_, err := a.client.Kubernetes().CoreV1().Services("default").Create(ctx, &core.Service{ObjectMeta: meta.ObjectMeta{Name: "manual", Namespace: "default"}}, meta.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	data := k8s.ReadTopology(ctx, a.client)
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
	a := newApp()
	a.ensurePods(nil)
	a.router = ui.NewRouter("/map")
	tt := ui.NewTester(a.view, 1280, 1400)
	tt.Advance(time.Second)
	tt.Frame()
	name := "api-gateway-7d9f8c5b6d-2xq9d"
	toggle := func() {
		t.Helper()
		if err := tt.Click("default"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	nextY := func(d time.Duration) float32 {
		t.Helper()
		tt.Advance(d)
		tt.Frame()
		r, ok := tt.Find("kube-system")
		if !ok {
			t.Fatal("找不到下一分组")
		}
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
	a.applyChanges(k8s.ResourceChanges{Pods: []core.Pod{}})
	tt.Frame()
	if _, ok := tt.Find(name); ok {
		t.Fatal("已删除的 Pod 仍在地图中")
	}
}

func TestMapFoldReducedMotion(t *testing.T) {
	a := newApp()
	a.ensurePods(nil)
	a.router = ui.NewRouter("/map")
	tt := ui.NewTesterWith(a.view, 1100, 750, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	for _, folded := range []bool{true, false} {
		if err := tt.Click("default"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if tt.HasText("api-gateway-7d9f8c5b6d-2xq9d") == folded || len(a.topology.opening) != 0 {
			t.Fatalf("减少动态效果时应立即完成切换，收起=%v", folded)
		}
	}
}

func TestMapFlow(t *testing.T) {
	for _, vertical := range []bool{false, true} {
		for _, reduce := range []bool{false, true} {
			a := newApp()
			cards := []mapCard{
				{id: service.GraphRef{Kind: "Service", Name: "api"}, x: .25, y: 100, w: .32},
				{id: service.GraphRef{Kind: "Pod", Name: "api-1"}, x: .75, y: 100, w: .32},
			}
			var focus service.GraphRef
			if vertical {
				cards[0].x, cards[1].x = .5, .5
				cards[0].y, cards[1].y = 40, 160
				cards[0].id.Kind = "Pod"
				cards[1].id.Kind = "ConfigMap"
				focus = cards[0].id
			}
			tt := ui.NewTesterWith(func(c *ui.Context) {
				a.drawMap(c, &kit.LightPal, &service.Graph{}, cards, []mapWire{{0, 1}}, 200, focus, "test")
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
	cards := []mapCard{{id: service.GraphRef{Kind: "Service", Name: "dns"}, x: .5, y: 50, w: .5}}
	for _, p := range []*kit.Palette{&kit.LightPal, &kit.DarkPal, &kit.DarkGlassPal} {
		for _, focus := range []service.GraphRef{{}, {Kind: "Pod", Name: "dns-pod"}} {
			tt := ui.NewTester(func(c *ui.Context) {
				a.drawMap(c, p, &service.Graph{}, cards, nil, 100, focus, "test")
			}, 400, 100)
			tt.SetScale(2)
			tt.Frame()
			r, ok := tt.Find("Service dns")
			if !ok {
				t.Fatal("缺少服务节点")
			}
			got := tt.Image().RGBAAt(int((r.X+r.W/2)*2), int(r.Y*2))
			if got.R != p.Hair.R || got.G != p.Hair.G || got.B != p.Hair.B {
				t.Fatalf("深色=%v，焦点=%v，服务节点边框颜色异常 %v", p.Dark, focus, got)
			}
		}
	}
}
