package deck

import (
	"image"
	"image/color"
	"testing"

	"github.com/egoist/mygo/ui"
)

// 标题栏的图标必须图形居中：同一排的按钮互相对齐看的是字形，
// 不是 32pt 的按钮外框。Figma 导出的图标图形会偏出 viewBox 中心
// （月亮曾左移并下沉 0.7pt，铃铛上浮 0.4pt），看起来就像按钮没对齐。
// 图标文件里用 transform 把图形挪回中心，此测试防止再引入偏心的图标。
func TestTitleBarIconCentering(t *testing.T) {
	icons := map[string]*ui.SVG{
		"侧栏图标":     iconSidebar,
		"搜索图标(浅色)": figSearch.svg(&pal{}),
		"搜索图标(深色)": figSearch.svg(&pal{dark: true}),
		"刷新图标":     iconRefresh,
		"通知图标(浅色)": figBell.svg(&pal{}),
		"通知图标(深色)": figBell.svg(&pal{dark: true}),
		"月亮图标(浅色)": figMoon.svg(&pal{}),
		"月亮图标(深色)": figMoon.svg(&pal{dark: true}),
		"太阳图标":     iconSun,
	}
	const size = 100
	for name, svg := range icons {
		r := inkBounds(t, svg, size)
		if r.Empty() {
			t.Errorf("%s 渲染出来没有墨迹", name)
			continue
		}
		cx, cy := float32(r.Min.X+r.Max.X)/2, float32(r.Min.Y+r.Max.Y)/2
		// 100px 渲染下允许 1px（20pt 图标上约 0.2pt）的栅格化误差。
		if dx, dy := abs32(cx-size/2), abs32(cy-size/2); dx > 1 || dy > 1 {
			t.Errorf("%s 图形偏心：中心 (%.1f, %.1f)，偏离 (%.1f, %.1f)px", name, cx, cy, cx-size/2, cy-size/2)
		}
	}
}

// inkBounds 把图标渲染成 size×size 位图，返回非透明像素的外接框。
func inkBounds(t *testing.T, svg *ui.SVG, size int) image.Rectangle {
	t.Helper()
	img := svg.Image(size, size, color.NRGBA{0, 0, 0, 255})
	b := img.Bounds()
	min, max := image.Point{1 << 30, 1 << 30}, image.Point{-1, -1}
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if _, _, _, a := img.At(x, y).RGBA(); a > 0 {
				if x < min.X {
					min.X = x
				}
				if y < min.Y {
					min.Y = y
				}
				if x > max.X {
					max.X = x
				}
				if y > max.Y {
					max.Y = y
				}
			}
		}
	}
	return image.Rectangle{min, max.Add(image.Point{1, 1})}
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}
