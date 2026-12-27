package deck

import (
	"github.com/egoist/mygo/ui"
	"kks/internal/ui/kit"
	"runtime"
	"testing"
	"time"
)

func TestMenuBar(t *testing.T) {
	a := newApp()
	a.ensurePods(nil)
	tt := ui.NewTester(a.newMenuView(), 380, 440)
	if !tt.HasText(a.Pods[0].Name) {
		t.Fatal(tt.Texts())
	}
	for _, tab := range []string{"节点", "事件", "需关注", "Pod"} {
		if err := tt.Click(tab); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		switch tab {
		case "节点":
			if !tt.HasText(a.Nodes[0].Name) {
				t.Fatal(tt.Texts())
			}
		case "事件":
			if !tt.HasText(a.scopedEvents()[0].Reason) {
				t.Fatal(tt.Texts())
			}
		case "需关注":
			if !tt.HasText(a.problems(&kit.LightPal)[0].name) {
				t.Fatal(tt.Texts())
			}
		}
	}
	pod := a.Pods[0]
	if err := tt.Click(pod.Name); err != nil {
		t.Fatal(err)
	}
	if a.router.Path() != "/pod/"+pod.Namespace+"/"+pod.Name {
		t.Fatal(a.router.Path())
	}
	a.Pods = nil
	tt.Frame()
	if !tt.HasText("暂无 Pod") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("刷新全部数据"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(pod.Name) {
		t.Fatal(tt.Texts())
	}
}

func TestMenuDisconnected(t *testing.T) {
	a := newWindowApp()
	tt := ui.NewTester(a.newMenuView(), 380, 440)
	if !tt.HasText("前往主窗口") {
		t.Fatal(tt.Texts())
	}
}

func TestMenuScope(t *testing.T) {
	a := newApp()
	a.ensurePods(nil)
	a.overviewNamespace = "missing"
	for _, tab := range []int{0, 2} {
		a.panel.tab = tab
		if n, _ := a.menuRows(&kit.LightPal); n != 0 {
			t.Fatal("命名空间过滤无效", tab, n)
		}
	}
	a.panel.tab = 1
	if n, _ := a.menuRows(&kit.LightPal); n != len(a.Nodes) {
		t.Fatal("节点应在集群范围展示")
	}
}

func TestMenuRowHover(t *testing.T) {
	a := newApp()
	a.ensurePods(nil)
	tt := ui.NewTester(a.newMenuView(), 380, 440)
	_, row := a.menuRows(&kit.LightPal)
	item := row(0)
	for _, label := range []string{item.name, item.note} {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatal(label)
		}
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
	a.restoreConfig(dir, nil)
	a.openPage("/settings")
	tt := ui.NewTester(a.view, 900, 600)
	if runtime.GOOS != "darwin" {
		if tt.HasText("菜单栏图标") {
			t.Fatal("其他平台不应显示菜单栏选项")
		}
		return
	}
	for _, label := range []string{"隐藏", "显示"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		prior := a.panel.hidden
		a.clearCache()
		b := newWindowApp()
		b.restoreConfig(dir, nil)
		if prior != (label == "隐藏") || b.panel.hidden != prior {
			t.Fatal("菜单栏设置未生效或未保存", label)
		}
	}
}

func TestMenuBarMonochrome(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.newMenuView(), 380, 440)
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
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
	a := newApp()
	a.ensurePods(nil)
	pods := a.Pods[:2]
	for range 3 {
		a.Pods = pods
		tt := ui.NewTester(a.newMenuView(), 380, 440)
		for _, tab := range []string{"节点", "事件", "需关注", "Pod"} {
			if err := tt.Click(tab); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
		}
		a.Pods = nil
		tt.Frame()
		a.Pods = pods
		tt.Frame()
		if !tt.HasText(pods[1].Name) {
			t.Fatal(tt.Texts())
		}
	}
}
