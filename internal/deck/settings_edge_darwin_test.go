package deck

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestSettingsGlassEdge(t *testing.T) {
	a := newApp()
	a.openPage("/settings")
	tt := ui.NewTester(a.view, 1100, 1000)
	tt.SetVibrancy(true)
	for _, scale := range []float32{1, 2} {
		tt.SetScale(scale)
		for _, dark := range []bool{false, true} {
			tt.SetDark(dark)
			tt.Frame()
			tt.Advance(time.Second)
			tt.Frame()
			r, ok := tt.Find("通知等级")
			if !ok {
				t.Fatal("未找到通知等级")
			}
			// 标题左边距为 20pt，比较卡片最左一列与向内 5pt 的底色。
			img := tt.Image()
			x, y := int((r.X-20)*scale), int((r.Y+r.H/2)*scale)
			edge, inside := img.RGBAAt(x, y), img.RGBAAt(x+int(5*scale), y)
			// 玻璃层覆盖正文时，文字与卡片底色的对比度会明显降低。
			contrast := 0
			for row := int(r.Y * scale); row < int((r.Y+r.H)*scale); row++ {
				for col := int(r.X * scale); col < int((r.X+r.W)*scale); col++ {
					d := int(img.RGBAAt(col, row).G) - int(inside.G)
					contrast = max(contrast, d, -d)
				}
			}
			if contrast < 80 {
				t.Errorf("缩放 %v 深色 %v，通知等级文字与背景色差仅为 %d", scale, dark, contrast)
			}
			if d := int(edge.G) - int(inside.G); d < -3 || d > 3 {
				t.Errorf("缩放 %v 深色 %v，通知卡片边缘 %v 与内部 %v 色差过大", scale, dark, edge, inside)
			}
		}
	}
}
