package deck

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestResourcePages(t *testing.T) {
	for route, page := range catalogPages {
		t.Run(page.title, func(t *testing.T) {
			a := newApp()
			tt := ui.NewTester(a.view, 1440, 900)
			if err := tt.Click(page.title); err != nil {
				t.Fatal(err)
			}
			tt.Advance(time.Second)
			tt.Frame()
			if a.router.Path() != route || a.browser == nil {
				t.Fatal(route)
			}
			for _, k := range page.kinds {
				a.loadBrowser(route, k, "", "")
				a.invalidate()
				tt.Frame()
				b := a.browser
				if b.err != nil || len(b.rows) == 0 {
					t.Fatal(k.Name, b.err)
				}
				r := b.rows[0]
				if !tt.HasText(r.name) {
					t.Fatal(tt.Texts())
				}
				if err := tt.Click("查看 " + r.obj.GetNamespace() + "/" + r.obj.GetName()); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if !tt.HasText("返回列表") || !tt.HasText("metadata") {
					t.Fatal(tt.Texts())
				}
				if route == "/custom" {
					if err := tt.Click("查看实例"); err != nil {
						t.Fatal(err)
					}
					tt.Frame()
					if !tt.HasText("daily-backup") {
						t.Fatal(tt.Texts())
					}
				} else {
					if err := tt.Click("返回列表"); err != nil {
						t.Fatal(err)
					}
					tt.Frame()
					b.query = "no-match"
					a.invalidate()
					tt.Frame()
					if !tt.HasText("没有符合条件的资源") {
						t.Fatal(tt.Texts())
					}
				}
			}
		})
	}
}

func TestResourceFilters(t *testing.T) {
	a := newApp()
	a.openPage("/network")
	tt := ui.NewTester(a.view, 900, 600)
	for _, label := range []string{"资源类型", "Ingress", "筛选命名空间", "orders"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	if a.browser.kind.Name != "Ingress" || a.browser.namespace != "orders" || len(a.browser.rows) > 0 {
		t.Fatal(tt.Texts())
	}
	a.refresh()
	if a.browser.namespace != "orders" {
		t.Fatal("刷新丢失筛选条件")
	}
}

func TestForwardPage(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, 900, 600)
	if err := tt.Click("端口转发"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	tt.Frame()
	if !tt.HasText("开始转发") {
		t.Fatal(tt.Texts())
	}
	for _, v := range []string{"", "-1", "0", "65536", "1abc"} {
		if parsePort(v) != 0 {
			t.Fatal(v)
		}
	}
	if parsePort("65535") != 65535 {
		t.Fatal("端口上限错误")
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.forwards.sessions = []*forwardSession{{local: 8080, cancel: cancel}}
	a.switchCluster("dev")
	if ctx.Err() == nil || len(a.forwards.sessions) != 0 {
		t.Fatal("切换集群未停止转发")
	}
}

func TestCatalogScreens(t *testing.T) {
	for _, route := range []string{"network", "storage", "config", "access", "helm", "custom", "forward"} {
		a := newApp()
		a.openPage("/" + route)
		tt := ui.NewTester(a.view, 900, 600)
		shot(t, tt, route == "forward" || route == "helm", "/tmp/kd-"+route+".png")
	}
}

func TestLongResourceTitle(t *testing.T) {
	a := newApp()
	a.openPage("/custom")
	tt := ui.NewTester(a.view, 900, 600)
	row := a.browser.rows[0]
	row.name = strings.Repeat("name.", 35) + "example"
	a.browser.selected = &row
	a.invalidate()
	tt.Frame()
	for _, label := range []string{"查看实例", "返回列表"} {
		r, ok := tt.Find(label)
		if !ok || r.X+r.W > 900 {
			t.Fatalf("按钮超出窗口：%s %+v", label, r)
		}
	}
}
