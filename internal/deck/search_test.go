package deck

import (
	"fmt"
	"github.com/egoist/mygo/ui"
	corev1 "k8s.io/api/core/v1"
	"testing"
	"time"
)

func TestSearchGroups(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, 1100, 720)
	tt.SetVibrancy(true)
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("orders")
	tt.Advance(time.Second)
	s := &a.palette
	if s.rows[s.index].route != "/pod" {
		t.Fatal(s.rows)
	}
	for _, route := range []string{"/pod", "/pods/filter", "/deployments", "/namespaces"} {
		tt.Key(0, ui.KeyDown)
		if s.rows[s.index].route != route {
			t.Fatalf("应选中 %s，实际 %+v", route, s.rows)
		}
	}
	tt.Key(0, ui.KeyUp)
	tt.Key(0, ui.KeyEnter)
	tt.Advance(time.Second)
	tt.Frame()
	if a.router.Path() != "/deployments" || a.searchTarget.route != "" || !tt.HasText("orders-worker") {
		t.Fatal("未定位到部署")
	}
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("node-04")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.router.Path() != "/nodes" || a.searchTarget.route != "" {
		t.Fatal("未定位到节点")
	}
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("settings")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.router.Path() != "/settings" {
		t.Fatal("未打开设置")
	}
}

func TestSearchExpand(t *testing.T) {
	a := newApp()
	a.ensurePods(nil)
	a.showSearch()
	s := &a.palette
	s.query = "node"
	a.searchResults()
	if len(s.rows) < 5 || s.rows[4].expand != "节点" {
		t.Fatal(s.rows)
	}
	a.chooseSearch(s.rows[4])
	a.searchResults()
	if s.rows[s.index].title != "node-04" {
		t.Fatal(s.rows, s.index)
	}
	a.nodes = a.nodes[1:]
	a.observedAt = time.Now()
	a.searchResults()
	if s.rows[s.index].title != "node-04" {
		t.Fatal("更新后选中项丢失")
	}
}

func BenchmarkSearchPods(b *testing.B) {
	a := &app{}
	a.pods = make([]corev1.Pod, 10000)
	for i := range a.pods {
		a.pods[i].Name = fmt.Sprintf("api-gateway-xyz-%d", i)
		a.pods[i].Namespace = "default"
	}
	a.showSearch()
	a.palette.query = "gateway"
	a.searchResults()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		a.palette.dirty = true
		a.searchResults()
	}
}
