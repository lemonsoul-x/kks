package kit_test

import (
	"math"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"kks/internal/ui/kit"
)

func TestWindowAppearanceSource(t *testing.T) {
	for _, tt := range []struct {
		override *bool
		want     mygo.ThemeSource
	}{
		{new(false), mygo.ThemeLight}, {new(true), mygo.ThemeDark}, {nil, mygo.ThemeSystem},
	} {
		if got := kit.WindowAppearance(tt.override); got != tt.want {
			t.Errorf("窗口主题为 %s，期望 %s", got, tt.want)
		}
	}
}

func relativeLuminance(c ui.Color) float64 {
	lin := func(v uint8) float64 {
		s := float64(v) / 255
		if s <= 0.03928 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(c.R) + 0.7152*lin(c.G) + 0.0722*lin(c.B)
}

func contrastRatio(a, b ui.Color) float64 {
	la, lb := relativeLuminance(a), relativeLuminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func TestWindowsDarkPaletteHierarchy(t *testing.T) {
	p := kit.DarkWinPal
	if p.Paper.R != p.Paper.G || p.Paper.B > p.Paper.R+4 {
		t.Errorf("Windows 深色画布应为中性深炭灰，实际 %v", p.Paper)
	}
	if int(p.Card.R)-int(p.Paper.R) < 8 || int(p.Card.G)-int(p.Paper.G) < 8 || int(p.Card.B)-int(p.Paper.B) < 8 {
		t.Errorf("卡片应明显亮于画布：paper=%v card=%v", p.Paper, p.Card)
	}
	if int(p.Paper2.R)-int(p.Card.R) < 6 || int(p.Paper2.G)-int(p.Card.G) < 6 {
		t.Errorf("二级控件表面应高于卡片：card=%v paper2=%v", p.Card, p.Paper2)
	}
	if p.Hair2.A < 20 {
		t.Errorf("深色卡片描边透明度过低：%v", p.Hair2)
	}
	if ratio := contrastRatio(p.Mute, p.Card); ratio < 4.5 {
		t.Errorf("辅助文字与卡片对比度不足（%.2f < 4.5）：mute=%v card=%v", ratio, p.Mute, p.Card)
	}
	if ratio := contrastRatio(p.Ink, p.Card); ratio < 12 {
		t.Errorf("主文字与卡片对比度不足（%.2f < 12）：ink=%v card=%v", ratio, p.Ink, p.Card)
	}
}
