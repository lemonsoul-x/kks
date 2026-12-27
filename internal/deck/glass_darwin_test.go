package deck

import (
	"kks/internal/ui/kit"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestGlassWorkspace(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, 1100, 720)
	tt.SetVibrancy(true)
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		for _, collapsed := range []bool{false, true} {
			a.sidebarCollapsed = collapsed
			tt.Frame()
			tt.Advance(time.Second)
			tt.Frame()
			img := tt.Image()
			for _, xy := range [][2]int{{4, 22}, {4, 160}, {4, 710}} {
				if alpha := img.RGBAAt(xy[0], xy[1]).A; alpha == 0 || alpha == 255 {
					t.Errorf("深色=%v 收起=%v 导航区域 %v 透明度异常 %d", dark, collapsed, xy, alpha)
				}
			}
			base := img.RGBAAt(4, 22)
			for _, xy := range [][2]int{{500, 60}, {210, 60}, {4, 160}, {4, 710}} {
				if got := img.RGBAAt(xy[0], xy[1]); got != base {
					t.Errorf("深色=%v 收起=%v 工作区 %v 底色 %v 与标题栏 %v 不一致", dark, collapsed, xy, got, base)
				}
			}
			// 在纯白背景上合成，检查最亮情况下玻璃仍暗于卡片。
			if dark {
				white := uint8(255 - base.A)
				if base.R+white >= kit.DarkGlassPal.Card.R || base.G+white >= kit.DarkGlassPal.Card.G || base.B+white >= kit.DarkGlassPal.Card.B {
					t.Errorf("亮色桌面下深色玻璃会盖过卡片层次：%v", base)
				}
			}
			if img.RGBAAt(270, 160).A != 255 {
				t.Error("指标卡片应保持实色")
			}
		}
	}
	for _, prefs := range []ui.Preferences{{ReduceTransparency: true}, {HighContrast: true}} {
		tt.SetPreferences(prefs)
		if tt.Image().RGBAAt(4, 160).A != 255 {
			t.Error("辅助功能开启时侧边栏应为实色")
		}
	}
	tt.SetPreferences(ui.Preferences{})
	tt.SetVibrancy(false)
	if tt.Image().RGBAAt(4, 160).A != 255 {
		t.Error("无系统材质时侧边栏应为实色")
	}
}
