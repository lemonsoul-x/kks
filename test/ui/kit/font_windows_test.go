package kit_test

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"kks/internal/ui/kit"
)

func TestWindowsFonts(t *testing.T) {
	if !strings.Contains(kit.InterfaceFont, "LXGW 975 Yuan SC") || !strings.Contains(kit.CodeFont, "LXGW 975 Yuan SC") {
		t.Fatalf("Windows 界面与代码字体应包含嵌入的 LXGW 975 Yuan SC：interface=%q code=%q", kit.InterfaceFont, kit.CodeFont)
	}
	const sample = "KKS 0123456789 iiiWWW"
	var family string
	tt := ui.NewTester(func(c *ui.Context) {
		root := ui.Column(c).Fill().AlignItems(ui.Start)
		kit.ApplyTheme(c, &kit.LightPal)
		root.Children(func() {
			label := ui.Text(c, sample).FontSize(24)
			if family != "" {
				label.Font(family)
			}
		})
	}, 800, 200)
	width := func(font string) float32 {
		family = font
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
	if mono := width(kit.CodeFont); mono != width("JetBrains Mono") || mono == width("monospace") || mono == system {
		t.Fatalf("代码字体未生效，文字宽度 %.2f", mono)
	}

	const han = "集群概览容器状态"
	inkCoverage := func(weight int) int {
		t.Helper()
		ht := ui.NewTester(func(c *ui.Context) {
			root := ui.Column(c).Fill().Background(ui.Hex("#ffffff")).AlignItems(ui.Start)
			kit.ApplyTheme(c, &kit.LightPal)
			root.Children(func() {
				ui.Text(c, han).FontSize(24).FontWeight(weight).TextColor(ui.Hex("#000000"))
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
