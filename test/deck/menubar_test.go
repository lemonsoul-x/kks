package deck_test

import (
	"github.com/egoist/mygo/ui"
	"kks/internal/ui/kit"
	"runtime"
	"testing"
	"time"

	"kks/internal/deck"
)

func TestMenuBar(t *testing.T) {
	a := newLoadedApp()
	tt := ui.NewTester(a.NewMenuView(), 380, 440)
	requireText(t, tt, a.Pods[0].Name)
	for _, tab := range []string{"节点", "事件", "需关注", "Pod"} {
		mustClick(t, tt, tab)
		tt.Frame()
		switch tab {
		case "节点":
			requireText(t, tt, a.Nodes[0].Name)
		case "事件":
			requireText(t, tt, a.ScopedEvents()[0].Reason)
		case "需关注":
			requireText(t, tt, a.Problems(&kit.LightPal)[0].Name)
		}
	}
	pod := a.Pods[0]
	mustClick(t, tt, pod.Name)
	if a.Router.Path() != "/pod/"+pod.Namespace+"/"+pod.Name {
		t.Fatal(a.Router.Path())
	}
	a.Pods = nil
	tt.Frame()
	requireText(t, tt, "暂无 Pod")
	mustClick(t, tt, "刷新全部数据")
	tt.Frame()
	requireText(t, tt, pod.Name)
}

func TestMenuDisconnected(t *testing.T) {
	a := deck.NewWindowApp()
	tt := ui.NewTester(a.NewMenuView(), 380, 440)
	requireText(t, tt, "前往主窗口")
}

func TestMenuScope(t *testing.T) {
	a := newLoadedApp()
	a.OverviewNamespace = "missing"
	for _, tab := range []int{0, 2} {
		a.Panel.Tab = tab
		if n, _ := a.MenuRows(&kit.LightPal); n != 0 {
			t.Fatal("命名空间过滤无效", tab, n)
		}
	}
	a.Panel.Tab = 1
	if n, _ := a.MenuRows(&kit.LightPal); n != len(a.Nodes) {
		t.Fatal("节点应在集群范围展示")
	}
}

func TestMenuRowHover(t *testing.T) {
	a := newLoadedApp()
	tt := ui.NewTester(a.NewMenuView(), 380, 440)
	_, row := a.MenuRows(&kit.LightPal)
	item := row(0)
	for _, label := range []string{item.Name, item.Note} {
		r := mustFind(t, tt, label)
		count := func() int {
			n := 0
			for _, text := range tt.Texts() {
				if text == label {
					n++
				}
			}
			return n
		}
		before := count()
		tt.Move(r.X+30, r.Y+8)
		tt.Frame()
		tt.Advance(2 * time.Second)
		tt.Frame()
		if count() != before {
			t.Fatal("列表悬停出现额外文字", label)
		}
	}
}

func TestMenuBarSetting(t *testing.T) {
	dir := t.TempDir()
	a := newApp()
	a.RestoreConfig(dir, nil)
	a.OpenPage("/settings")
	tt := ui.NewTester(a.View, 900, 600)
	if runtime.GOOS != "darwin" {
		if tt.HasText("菜单栏图标") {
			t.Fatal("其他平台不应显示菜单栏选项")
		}
		return
	}
	for _, label := range []string{"隐藏", "显示"} {
		mustClick(t, tt, label)
		prior := a.Panel.Hidden
		a.ClearCache()
		b := deck.NewWindowApp()
		b.RestoreConfig(dir, nil)
		if prior != (label == "隐藏") || b.Panel.Hidden != prior {
			t.Fatal("菜单栏设置未生效或未保存", label)
		}
	}
}

func TestMenuBarMonochrome(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.NewMenuView(), 380, 440)
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		tt.Frame()
		settleView(tt)
		img := tt.Image()
		for y := 14; y < 50; y++ {
			for x := 14; x < 50; x++ {
				r, g, b, _ := img.At(x, y).RGBA()
				if max(r, g, b)-min(r, g, b) > 40*257 {
					t.Fatal("菜单栏面板仍在使用彩色图标")
				}
			}
		}
	}
}

func TestMenuReopenWithTwoPods(t *testing.T) {
	a := newLoadedApp()
	pods := a.Pods[:2]
	for range 3 {
		a.Pods = pods
		tt := ui.NewTester(a.NewMenuView(), 380, 440)
		for _, tab := range []string{"节点", "事件", "需关注", "Pod"} {
			mustClick(t, tt, tab)
			tt.Frame()
		}
		a.Pods = nil
		tt.Frame()
		a.Pods = pods
		tt.Frame()
		requireText(t, tt, pods[1].Name)
	}
}
