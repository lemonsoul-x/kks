package deck

import (
	"kks/internal/ui/kit"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestMicaWorkspace(t *testing.T) {
	if kit.WindowMaterial() != mygo.VibrancyMica {
		t.Fatal("Windows 应使用云母材质")
	}
	a := newApp()
	tt := ui.NewTester(a.view, 900, 600)
	tt.SetTitleBar(ui.TitleBar{Height: 54, Right: 138})
	tt.SetVibrancy(true)
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		tt.Advance(time.Second)
		tt.Frame()
		img := tt.Image()
		base := img.RGBAAt(4, 22)
		if base.A == 0 || base.A == 255 || base != img.RGBAAt(4, 150) {
			t.Errorf("深色=%v 标题栏与侧边栏未共用云母底色：title=%v sidebar=%v", dark, base, img.RGBAAt(4, 150))
		}
		// 主工作区使用实色画布以保持 ClearType 清晰度与卡片层次。
		content := img.RGBAAt(500, 60)
		card := img.RGBAAt(315, 155)
		if content.A != 255 || card.A != 255 {
			t.Errorf("深色=%v 主工作区与卡片应保持实色：content=%v card=%v", dark, content, card)
		}
		if dark {
			if content.R != content.G || content.B > content.R+4 {
				t.Errorf("深色主工作区应保持中性深炭底色，实际为 %v", content)
			}
			if int(card.R)-int(content.R) < 6 || int(card.G)-int(content.G) < 6 || int(card.B)-int(content.B) < 6 {
				t.Errorf("深色卡片应明显亮于主工作区底色：content=%v card=%v", content, card)
			}
		}
	}
	for _, prefs := range []ui.Preferences{{ReduceTransparency: true}, {HighContrast: true}, {}} {
		tt.SetVibrancy(prefs.ReduceTransparency || prefs.HighContrast)
		tt.SetPreferences(prefs)
		bg := tt.Image().RGBAAt(4, 22)
		if bg.A != 255 || bg.R != bg.G || bg.B > bg.R+4 {
			t.Errorf("回退时应保持中性深灰实色，实际为 %v", bg)
		}
	}
}
