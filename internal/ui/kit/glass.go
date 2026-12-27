package kit

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"
)

// UseGlass 报告当前窗口是否启用 macOS Liquid Glass 材质（自动遵循系统无障碍偏好）。
func UseGlass(c *ui.Context) bool {
	return WorkspaceMaterial(c) == mygo.VibrancyGlass
}

// GlassTint 按深浅色返回克制的玻璃染色：浅色提亮纸白，深色收敛暗灰。
func GlassTint(p *Palette, lightAlpha, darkAlpha float32) ui.Color {
	if p.Dark {
		return p.Sheet.Alpha(darkAlpha)
	}
	return p.Card.Alpha(lightAlpha)
}

// GlassControl 返回支持悬停镜边微亮与按压微膨胀的交互式玻璃材质（用于覆盖实色画布的浮层控件）。
func GlassControl(tint ui.Color) glass.Glass {
	return glass.Glass{Tint: tint, Interactive: true}
}

// ChromeGlassSurface 为直接位于透明窗口系统玻璃（标题栏、侧边栏、欢迎页）上的控件提供明亮的半透光学表面，
// 避免窗内 shader 对透明帧缓冲采样导致浅色模式发灰。
func ChromeGlassSurface(p *Palette, e ui.Element, radius float32) ui.Element {
	if p.Dark {
		return e.Radius(radius).
			Background(ui.RGBA(255, 255, 255, .085)).
			Border(1, ui.RGBA(255, 255, 255, .14)).
			Shadow(0, 1, 4, 0, ui.RGBA(0, 0, 0, .24))
	}
	return e.Radius(radius).
		Background(ui.RGBA(255, 255, 255, .68)).
		Border(1, ui.RGBA(255, 255, 255, .86)).
		Shadow(0, 1, 4, 0, ui.RGBA(0, 0, 0, .06))
}

// ChromeAccentPill 为透明系统玻璃上的选中态胶囊提供柔和青柠高光表面。
func ChromeAccentPill(p *Palette, e ui.Element, radius float32) ui.Element {
	if p.Dark {
		return e.Radius(radius).
			Background(p.Accent.Alpha(.18)).
			Border(1, p.Accent.Alpha(.28))
	}
	return e.Radius(radius).
		Background(p.Active.Mix(ui.RGB(255, 255, 255), .32).Alpha(.90)).
		Border(1, p.Accent.Alpha(.22)).
		Shadow(0, 1, 3, 0, ui.RGBA(0, 142, 101, .08))
}

// GlassPanel 为悬浮面板应用 Liquid Glass 材质（无额外硬边框，保留光学镜边）；
// 非玻璃态自动回退为标准实色纸面与轻描边。
func GlassPanel(c *ui.Context, p *Palette, e ui.Element, radius, lightAlpha, darkAlpha float32) ui.Element {
	if UseGlass(c) {
		return e.Background(ui.Transparent).BorderWidth(0).Radius(radius).
			Material(glass.Glass{Tint: GlassTint(p, lightAlpha, darkAlpha)}).
			NoShadow().Shadow(0, 10, 32, 0, ui.RGBA(0, 0, 0, .14))
	}
	return e.Background(p.Sheet).Border(1, p.Hair2).Radius(radius).
		NoShadow().Shadow(0, 12, 30, 0, ui.RGBA(0, 0, 0, .20))
}

// ScrollEdgeTop 在玻璃态下为滚动区顶部叠加柔和渐隐边缘，避免滚动内容被硬切。
// 调用方需将本元素放在与 ui.Scroll 同级且位于其后的定位容器内。
func ScrollEdgeTop(c *ui.Context, p *Palette, height float32) {
	if !UseGlass(c) || height <= 0 {
		return
	}
	ui.Box(c).Absolute().Top(0).Left(0).Right(0).Height(height).PassThrough().
		Material(glass.ScrollEdge{Background: p.Paper})
}

// ScrollEdgeBottom 在玻璃态下为滚动区底部叠加柔和渐隐边缘。
func ScrollEdgeBottom(c *ui.Context, p *Palette, height float32) {
	if !UseGlass(c) || height <= 0 {
		return
	}
	ui.Box(c).Absolute().Bottom(0).Left(0).Right(0).Height(height).PassThrough().
		Material(glass.ScrollEdge{Bottom: true, Background: p.Paper})
}
