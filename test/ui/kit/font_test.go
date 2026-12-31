package kit_test

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"kks/internal/ui/kit"
)

func TestChineseFont(t *testing.T) {
	const wantFamily = "LXGW 975 Yuan SC"
	if !strings.Contains(kit.InterfaceFont, wantFamily) || !strings.Contains(kit.CodeFont, wantFamily) {
		t.Fatalf("界面与代码字体应包含嵌入的 %s：interface=%q code=%q", wantFamily, kit.InterfaceFont, kit.CodeFont)
	}

	const sample = "集群概览容器状态"
	renderHan := func(font string, weight int) (int, []byte) {
		t.Helper()
		ht := ui.NewTester(func(c *ui.Context) {
			root := ui.Column(c).Fill().Background(ui.Hex("#ffffff")).AlignItems(ui.Start)
			kit.ApplyTheme(c, &kit.LightPal)
			root.Children(func() {
				label := ui.Text(c, sample).FontSize(24).FontWeight(weight).TextColor(ui.Hex("#000000"))
				if font != "" {
					label.Font(font)
				}
			})
		}, 400, 80)
		ht.Frame()
		r, ok := ht.Find(sample)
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
		return dark, img.Pix
	}

	w400, pixTheme := renderHan("", 400)
	w500, _ := renderHan("", 500)
	w700, _ := renderHan("", 700)
	if w400 == 0 || w500 <= w400 || w700 <= w500 {
		t.Fatalf("中文字重未生效：400=%d 500=%d 700=%d", w400, w500, w700)
	}

	_, pixDirect := renderHan(wantFamily, 400)
	diff := 0
	for i := range pixTheme {
		if pixTheme[i] != pixDirect[i] {
			diff++
		}
	}
	// 纯中文文本在 theme（system-ui + LXGW 975 Yuan SC）下应回落到 LXGW 975 Yuan SC，而非系统默认中文字体。
	_, pixSystem := renderHan("system-ui", 400)
	diffSystem := 0
	for i := range pixTheme {
		if pixTheme[i] != pixSystem[i] {
			diffSystem++
		}
	}
	if diffSystem == 0 {
		t.Fatalf("主题中文渲染结果与纯 system-ui 完全一致，LXGW 975 Yuan SC 未生效（与直指字体的像素差=%d）", diff)
	}
}
