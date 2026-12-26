package deck

import (
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestWindowsFonts(t *testing.T) {
	if !strings.Contains(interfaceFont, "Noto Sans SC") || !strings.Contains(codeFont, "Noto Sans SC") {
		t.Fatalf("Windows 界面与代码字体应包含嵌入的 Noto Sans SC：interface=%q code=%q", interfaceFont, codeFont)
	}
	const sample = "KKS 0123456789 iiiWWW"
	family := ui.NewSignal("")
	tt := ui.NewTester(func() {
		root := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Start))
		applyTheme(&lightPal)
		root.Children(func() {
			label := ui.Text(sample).Style(s.FontSize(24))
			label.Style(s.Dynamic(func() s.Attr {
				if family.Get() == "" {
					return s.Attr{}
				}
				return s.Font(family.Get())
			}))
		})
	}, 800, 200)
	width := func(font string) float32 {
		family.Set(font)
		tt.Frame()
		r, ok := tt.Find(sample)
		if !ok {
			t.Fatal("未找到字体样本")
		}
		return r.W
	}
	actual := width("")
	inter, system := width("Inter Variable"), width("system-ui")
	if inter == system || actual != inter {
		t.Fatalf("界面文字宽度 %.2f，Inter %.2f，系统默认 %.2f", actual, inter, system)
	}
	if mono := width(codeFont); mono != width("JetBrains Mono") || mono == width("monospace") || mono == system {
		t.Fatalf("代码字体未生效，文字宽度 %.2f", mono)
	}

	// 验证中文文本正常渲染且 600 字重比 400 字重具有更高的像素覆盖率（未卡在单字重）。
	const han = "集群概览容器状态"
	inkCoverage := func(weight int) int {
		t.Helper()
		ht := ui.NewTester(func() {
			root := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Hex("#ffffff")), s.Align(s.Start))
			applyTheme(&lightPal)
			root.Children(func() {
				ui.Text(han).Style(s.FontSize(24), s.FontWeight(s.Weight(weight)), s.TextColor(s.Hex("#000000")))
			})
		}, 400, 80)
		ht.Frame()
		r, ok := ht.Find(han)
		if !ok || r.W <= 0 || r.H <= 0 {
			t.Fatalf("中文样本未正常排版：found=%v rect=%+v", ok, r)
		}
		img := ht.Image()
		dark := 0
		for y := int(r.Y); y < int(r.Y+r.H); y++ {
			for x := int(r.X); x < int(r.X+r.W); x++ {
				px := img.RGBAAt(x, y)
				dark += 255 - int(px.G)
			}
		}
		return dark
	}
	regular, semibold := inkCoverage(400), inkCoverage(600)
	if regular == 0 || semibold <= regular {
		t.Fatalf("Windows 中文字重未生效：400 覆盖=%d，600 覆盖=%d", regular, semibold)
	}
}
