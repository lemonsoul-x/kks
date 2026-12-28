package deck_test

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"kks/internal/domain"
	"kks/internal/service"

	"kks/internal/deck"
)

func TestResourcePages(t *testing.T) {
	for route, page := range domain.CatalogPages {
		t.Run(page.Title, func(t *testing.T) {
			a := newApp()
			tt := ui.NewTester(a.View, 1440, 900)
			switch {
			case route == "/workloads":
				mustClick(t, tt, "工作负载")
				settleView(tt)
				mustClick(t, tt, "StatefulSet")
			case deck.IsExtraResourceRoute(route):
				mustClick(t, tt, "配置与扩展")
				settleView(tt)
				mustClick(t, tt, page.Title)
			default:
				mustClick(t, tt, page.Title)
			}
			settleView(tt)
			if a.Router.Path() != route || a.Browser == nil {
				t.Fatal(route, a.Router.Path())
			}
			for _, k := range page.Kinds {
				a.LoadBrowser(route, k, "", "")
				tt.Frame()
				b := a.Browser
				if b.Err != nil || len(b.Rows) == 0 {
					t.Fatal(k.Name, b.Err)
				}
				r := b.Rows[0]
				requireText(t, tt, r.Name)
				mustClick(t, tt, "查看 "+r.Obj.GetNamespace()+"/"+r.Obj.GetName())
				tt.Frame()
				requireText(t, tt, "返回列表", "metadata")
				if route == "/custom" {
					mustClick(t, tt, "查看实例")
					tt.Frame()
					requireText(t, tt, "daily-backup")
				} else {
					mustClick(t, tt, "返回列表")
					tt.Frame()
					b.Query = "no-match"
					tt.Frame()
					requireText(t, tt, "没有符合条件的资源")
				}
			}
		})
	}
}
func TestResourceFilters(t *testing.T) {
	a := newApp()
	a.OpenPage("/network")
	tt := ui.NewTester(a.View, 900, 600)
	for _, label := range []string{"资源类型", "Ingress", "筛选命名空间", "orders"} {
		mustClick(t, tt, label)
		tt.Frame()
	}
	if a.Browser.Kind.Name != "Ingress" || a.Browser.Namespace != "orders" || len(a.Browser.Rows) > 0 {
		t.Fatal(tt.Texts())
	}
	a.Refresh()
	if a.Browser.Namespace != "orders" {
		t.Fatal("刷新丢失筛选条件")
	}
}

func TestForwardPage(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.View, 900, 600)
	mustClick(t, tt, "端口转发")
	settleView(tt)
	requireText(t, tt, "开始转发")
	for _, v := range []string{"", "-1", "0", "65536", "1abc"} {
		if service.ParsePort(v) != 0 {
			t.Fatal(v)
		}
	}
	if service.ParsePort("65535") != 65535 {
		t.Fatal("端口上限错误")
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.Forwards.Sessions = []*service.ForwardSession{{Local: 8080, Cancel: cancel}}
	a.SwitchCluster("dev")
	if ctx.Err() == nil || len(a.Forwards.Sessions) != 0 {
		t.Fatal("切换集群未停止转发")
	}
}
func TestCatalogScreens(t *testing.T) {
	for _, route := range []string{"network", "storage", "config", "access", "helm", "custom", "forward"} {
		a := newApp()
		a.OpenPage("/" + route)
		tt := ui.NewTester(a.View, 900, 600)
		shot(t, tt, route == "forward" || route == "helm", "/tmp/kd-"+route+".png")
	}
}

func TestLongResourceTitle(t *testing.T) {
	a := newApp()
	a.OpenPage("/custom")
	tt := ui.NewTester(a.View, 900, 600)
	row := a.Browser.Rows[0]
	row.Name = strings.Repeat("name.", 35) + "example"
	a.Browser.Selected = &row
	tt.Frame()
	for _, label := range []string{"查看实例", "返回列表"} {
		r, ok := tt.Find(label)
		if !ok || r.X+r.W > 900 {
			t.Fatalf("按钮超出窗口：%s %+v", label, r)
		}
	}
}
