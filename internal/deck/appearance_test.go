package deck

import (
	"math"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
)

func TestWindowAppearanceSource(t *testing.T) {
	for _, tt := range []struct {
		override *bool
		want     mygo.ThemeSource
	}{
		{new(false), mygo.ThemeLight}, {new(true), mygo.ThemeDark}, {nil, mygo.ThemeSystem},
	} {
		if got := windowAppearance(tt.override); got != tt.want {
			t.Errorf("窗口主题为 %s，期望 %s", got, tt.want)
		}
	}
}

func relativeLuminance(c style.Color) float64 {
	lin := func(v uint8) float64 {
		s := float64(v) / 255
		if s <= 0.03928 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(c.R) + 0.7152*lin(c.G) + 0.0722*lin(c.B)
}

func contrastRatio(a, b style.Color) float64 {
	la, lb := relativeLuminance(a), relativeLuminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// TestWindowsDarkPaletteHierarchy 验证 Windows 深色配色保持中性深炭色阶、
// 卡片相对画布有明确明度抬升、描边可见且辅助文字满足 WCAG AA 对比度。
func TestWindowsDarkPaletteHierarchy(t *testing.T) {
	p := darkWinPal
	if p.paper.R != p.paper.G || p.paper.B > p.paper.R+4 {
		t.Errorf("Windows 深色画布应为中性深炭灰，实际 %v", p.paper)
	}
	if int(p.card.R)-int(p.paper.R) < 8 || int(p.card.G)-int(p.paper.G) < 8 || int(p.card.B)-int(p.paper.B) < 8 {
		t.Errorf("卡片应明显亮于画布：paper=%v card=%v", p.paper, p.card)
	}
	if int(p.paper2.R)-int(p.card.R) < 6 || int(p.paper2.G)-int(p.card.G) < 6 {
		t.Errorf("二级控件表面应高于卡片：card=%v paper2=%v", p.card, p.paper2)
	}
	if p.hair2.A < 20 {
		t.Errorf("深色卡片描边透明度过低：%v", p.hair2)
	}
	if ratio := contrastRatio(p.mute, p.card); ratio < 4.5 {
		t.Errorf("辅助文字与卡片对比度不足（%.2f < 4.5）：mute=%v card=%v", ratio, p.mute, p.card)
	}
	if ratio := contrastRatio(p.ink, p.card); ratio < 12 {
		t.Errorf("主文字与卡片对比度不足（%.2f < 12）：ink=%v card=%v", ratio, p.ink, p.card)
	}
}
