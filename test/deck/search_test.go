package deck_test

import (
	"fmt"
	"github.com/egoist/mygo/ui"
	corev1 "k8s.io/api/core/v1"
	"testing"
	"time"

	"kks/internal/deck"
)

func TestSearchGroups(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.View, 1100, 720)
	tt.SetVibrancy(true)
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("orders")
	tt.Advance(time.Second)
	s := &a.Palette
	if s.Rows[s.Index].Route != "/pod" {
		t.Fatal(s.Rows)
	}
	for _, route := range []string{"/pod", "/pods/filter", "/deployments", "/namespaces"} {
		tt.Key(0, ui.KeyDown)
		if s.Rows[s.Index].Route != route {
			t.Fatalf("应选中 %s，实际 %+v", route, s.Rows)
		}
	}
	tt.Key(0, ui.KeyUp)
	tt.Key(0, ui.KeyEnter)
	settleView(tt)
	if a.Router.Path() != "/deployments" || a.SearchTarget.Route != "" || !tt.HasText("orders-worker") {
		t.Fatal("未定位到部署")
	}
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("node-04")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.Router.Path() != "/nodes" || a.SearchTarget.Route != "" {
		t.Fatal("未定位到节点")
	}
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("settings")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.Router.Path() != "/settings" {
		t.Fatal("未打开设置")
	}
}

func TestSearchExpand(t *testing.T) {
	a := newLoadedApp()
	a.ShowSearch()
	s := &a.Palette
	s.Query = "node"
	a.SearchResults()
	if len(s.Rows) < 5 || s.Rows[4].Expand != "节点" {
		t.Fatal(s.Rows)
	}
	a.ChooseSearch(s.Rows[4])
	a.SearchResults()
	if s.Rows[s.Index].Title != "node-04" {
		t.Fatal(s.Rows, s.Index)
	}
	a.Nodes = a.Nodes[1:]
	a.ObservedAt = time.Now()
	a.SearchResults()
	if s.Rows[s.Index].Title != "node-04" {
		t.Fatal("更新后选中项丢失")
	}
}

func BenchmarkSearchPods(b *testing.B) {
	a := &deck.App{}
	a.Pods = make([]corev1.Pod, 10000)
	for i := range a.Pods {
		a.Pods[i].Name = fmt.Sprintf("api-gateway-xyz-%d", i)
		a.Pods[i].Namespace = "default"
	}
	a.ShowSearch()
	a.Palette.Query = "gateway"
	a.SearchResults()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		a.Palette.Dirty = true
		a.SearchResults()
	}
}
