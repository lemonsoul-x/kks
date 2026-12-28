package kit_test

import (
	"image"
	"image/color"
	"testing"

	"github.com/egoist/mygo/ui"

	"kks/internal/ui/kit"
)

// 标题栏的图标必须图形居中：同一排的按钮互相对齐看的是字形，
// 不是 32pt 的按钮外框。此测试防止再引入偏心的图标。
func TestTitleBarIconCentering(t *testing.T) {
	icons := map[string]*ui.SVG{
		"侧栏图标":     kit.IconSidebar,
		"搜索图标(浅色)": kit.FigSearch.SVG(&kit.Palette{}),
		"搜索图标(深色)": kit.FigSearch.SVG(&kit.Palette{Dark: true}),
		"加号图标":     kit.IconPlus,
		"刷新图标":     kit.IconRefresh,
		"通知图标(浅色)": kit.FigBell.SVG(&kit.Palette{}),
		"通知图标(深色)": kit.FigBell.SVG(&kit.Palette{Dark: true}),
		"月亮图标(浅色)": kit.FigMoon.SVG(&kit.Palette{}),
		"月亮图标(深色)": kit.FigMoon.SVG(&kit.Palette{Dark: true}),
		"太阳图标":     kit.IconSun,
	}
	const size = 100
	for name, svg := range icons {
		r := inkBounds(t, svg, size)
		if r.Empty() {
			t.Errorf("%s 渲染出来没有墨迹", name)
			continue
		}
		cx, cy := float32(r.Min.X+r.Max.X)/2, float32(r.Min.Y+r.Max.Y)/2
		if dx, dy := abs32(cx-size/2), abs32(cy-size/2); dx > 1 || dy > 1 {
			t.Errorf("%s 图形偏心：中心 (%.1f, %.1f)，偏离 (%.1f, %.1f)px", name, cx, cy, cx-size/2, cy-size/2)
		}
	}
}

func inkBounds(t *testing.T, svg *ui.SVG, size int) image.Rectangle {
	t.Helper()
	img := svg.Image(size, size, color.NRGBA{0, 0, 0, 255})
	b := img.Bounds()
	minPt, maxPt := image.Point{1 << 30, 1 << 30}, image.Point{-1, -1}
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if _, _, _, a := img.At(x, y).RGBA(); a > 0 {
				if x < minPt.X {
					minPt.X = x
				}
				if y < minPt.Y {
					minPt.Y = y
				}
				if x > maxPt.X {
					maxPt.X = x
				}
				if y > maxPt.Y {
					maxPt.Y = y
				}
			}
		}
	}
	return image.Rectangle{minPt, maxPt.Add(image.Point{1, 1})}
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}
