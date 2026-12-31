// Package kit 提供 KKS 的通用 UI 设计系统、主题色板、图标资产与可复用组件。
// 本包仅依赖 mygo/ui 与 internal/i18n，不依赖任何 Kubernetes 业务类型。
package kit

import (
	"runtime"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Palette 定义 KKS 纸墨配色的完整语义色板。
type Palette struct {
	Dark                       bool
	Paper, Paper2, Card, Sheet ui.Color
	Ink, Ink2, Mute            ui.Color
	Hair, Hair2, Hover         ui.Color
	Signal, Good, Warn         ui.Color
	Accent, OnAccent           ui.Color
	Green, Blue, Track, Active ui.Color
	Key                        ui.Color // YAML 键名
	// Selected 是表格行的选中底色：比侧边栏 Active 更重一点，
	// 否则浅色下和纸面几乎分不出来，选中像没选上。
	Selected                                   ui.Color
	HealthRunning, HealthPending, HealthFailed ui.Color
	KPI                                        [4]ui.Color
}

const (
	LightPaper       = "#f0f6f8"
	DarkPaper        = "#121212"
	WindowBackground = "light-dark(" + LightPaper + ", " + DarkPaper + ")"
)

// WindowBackgroundColor 返回窗口初始化背景色（支持跟随系统深浅色）。
func WindowBackgroundColor() string {
	return WindowBackground
}

// LightPal 是浅色纸墨色板。
var LightPal = Palette{
	Paper: ui.Hex(LightPaper), Paper2: ui.Hex("#f5f9fa"), Card: ui.Hex("#ffffff"), Sheet: ui.Hex("#ffffff"),
	Ink: ui.Hex("#182b35"), Ink2: ui.Hex("#344e5b"), Mute: ui.Hex("#687e8b"),
	Hair: ui.Hex("#dce7eb"), Hair2: ui.Hex("#e9f1f3"), Hover: ui.Hex("#e9f1f3"),
	Signal: ui.Hex("#d33654"), Good: ui.Hex("#008e65"), Warn: ui.Hex("#a96709"),
	Accent: ui.Hex("#008e65"), OnAccent: ui.Hex("#ffffff"),
	Green: ui.Hex("#08b881"), Blue: ui.Hex("#079fe5"), Track: ui.Hex("#e9f1f3"), Active: ui.Hex("#ddf6ec"),
	Key:           ui.Hex("#0b6fc4"),
	Selected:      ui.Hex("#d3f2e4"),
	HealthRunning: ui.Hex("#06b881"), HealthPending: ui.Hex("#eda43d"), HealthFailed: ui.Hex("#f05a72"),
	KPI: [4]ui.Color{ui.Hex("#dff9ef"), ui.Hex("#e1f5fe"), ui.Hex("#f0e9ff"), ui.Hex("#ffeaee")},
}

// DarkPal 是统一深色配色：纯中性黑灰画布、卡片与描边层次，保留 KKS 原有的青柠主强调色与语义配色。
var DarkPal = Palette{
	Dark:  true,
	Paper: ui.Hex(DarkPaper), Paper2: ui.Hex("#222222"), Card: ui.Hex("#1a1a1a"), Sheet: ui.Hex("#242424"),
	Ink: ui.Hex("#ededed"), Ink2: ui.Hex("#b8b8b8"), Mute: ui.Hex("#8e8e8e"),
	Hair: ui.Hex("#303030"), Hair2: ui.RGBA(255, 255, 255, .085), Hover: ui.Hex("#242424"),
	Signal: ui.Hex("#ff8397"), Good: ui.Hex("#46dbaf"), Warn: ui.Hex("#f3be68"),
	Accent: ui.Hex("#2ed9a3"), OnAccent: ui.Hex("#111b23"),
	Green: ui.Hex("#2ed9a3"), Blue: ui.Hex("#43bdf7"), Track: ui.Hex("#2a2a2a"), Active: ui.Hex("#17332b"),
	Key:           ui.Hex("#43bdf7"),
	Selected:      ui.Hex("#193b31"),
	HealthRunning: ui.Hex("#2ed9a3"), HealthPending: ui.Hex("#f3be68"), HealthFailed: ui.Hex("#ff8397"),
	KPI: [4]ui.Color{ui.Hex("#172e28"), ui.Hex("#162b38"), ui.Hex("#28233a"), ui.Hex("#382129")},
}

// DarkGlassPal 与 DarkWinPal 统一沿用中性黑灰配色，确保跨平台观感一致。
var DarkGlassPal = DarkPal
var DarkWinPal = DarkPal

// InterfaceFont 与 CodeFont 由平台初始化文件覆盖（全平台嵌入中文字体，Windows 额外嵌入西文与等宽字体）。
var InterfaceFont string
var CodeFont = "monospace"

// ApplyTheme 把配色和字体写进控件主题，输入框、弹出菜单和提示也会跟随。
func ApplyTheme(c *ui.Context, p *Palette) {
	// 弹出菜单在窗口内按主题绘制（默认是系统菜单样式，与应用外观不搭）。
	c.SetMenuPresentation(ui.PopoverMenus)
	t := *c.Theme()
	if InterfaceFont != "" {
		t.Font = InterfaceFont
	}
	t.Dark = p.Dark
	t.Background, t.Text, t.TextMuted, t.Border = p.Paper, p.Ink, p.Mute, p.Hair
	t.Surface, t.SurfaceHover, t.SurfacePressed = p.Card, p.Paper2, p.Paper2
	t.Accent, t.AccentText = p.Accent, p.OnAccent
	t.AccentHover, t.AccentPressed = p.Accent.Mix(p.OnAccent, .1), p.Accent.Mix(p.OnAccent, .2)
	t.Focus, t.Selection = p.Accent.Alpha(.55), p.Accent.Alpha(.25)
	t.Inverse, t.InverseText = p.Sheet, p.Ink
	t.Success, t.Warning, t.Danger = p.Good, p.Warn, p.Signal
	c.SetTheme(&t)
}

// PageMotion 用于工作区页面之间的过渡。
var PageMotion = ui.Animation{Duration: 300 * time.Millisecond, Ease: ui.CubicBezier(.4, 0, .2, 1)}

// ThemeMotion 用于深浅色主题切换的平滑插值。
var ThemeMotion = ui.Animation{Duration: 220 * time.Millisecond, Ease: ui.EaseInOut, NonMotion: true}

// AnimatedPalette 用同一个进度更新所有主题颜色，切回时从当前颜色继续。
func AnimatedPalette(root ui.Element, dark bool, d *Palette) (*Palette, float32) {
	var target float32
	if dark {
		target = 1
	}
	progress := root.AnimateTo("主题", target, ThemeMotion)
	if progress <= 0 {
		return &LightPal, 0
	}
	if progress >= 1 {
		return d, 1
	}

	l := &LightPal
	mix := func(from, to ui.Color) ui.Color { return from.MixOklab(to, progress) }
	p := &Palette{
		Dark:  dark,
		Paper: mix(l.Paper, d.Paper), Paper2: mix(l.Paper2, d.Paper2), Card: mix(l.Card, d.Card), Sheet: mix(l.Sheet, d.Sheet),
		Ink: mix(l.Ink, d.Ink), Ink2: mix(l.Ink2, d.Ink2), Mute: mix(l.Mute, d.Mute),
		Hair: mix(l.Hair, d.Hair), Hair2: mix(l.Hair2, d.Hair2), Hover: mix(l.Hover, d.Hover),
		Signal: mix(l.Signal, d.Signal), Good: mix(l.Good, d.Good), Warn: mix(l.Warn, d.Warn),
		Accent: mix(l.Accent, d.Accent), OnAccent: mix(l.OnAccent, d.OnAccent),
		Green: mix(l.Green, d.Green), Blue: mix(l.Blue, d.Blue), Track: mix(l.Track, d.Track), Active: mix(l.Active, d.Active),
		Key:           mix(l.Key, d.Key),
		Selected:      mix(l.Selected, d.Selected),
		HealthRunning: mix(l.HealthRunning, d.HealthRunning), HealthPending: mix(l.HealthPending, d.HealthPending), HealthFailed: mix(l.HealthFailed, d.HealthFailed),
	}
	for i := range p.KPI {
		p.KPI[i] = mix(l.KPI[i], d.KPI[i])
	}
	return p, progress
}

// TabHighlight 分开驱动选中进度和主题颜色，让两种过渡可以同时进行。
func TabHighlight(button ui.Element, selected bool) float32 {
	var target float32
	if selected {
		target = 1
	}
	motion := PageMotion
	motion.NonMotion = true
	return button.AnimateTo("选中", target, motion)
}

// SlideTab 在选中键变化时为内容面板施加轻微横向滑入动效。
func SlideTab[T comparable](panel ui.Element, selected T) {
	previous := ui.Local(panel, "当前页签", func() T { return selected })
	if *previous != selected {
		*previous = selected
		panel.Jump("页签偏移", 12)
	}
	panel.Translate(panel.AnimateTo("页签偏移", 0, PageMotion), 0)
}

// WindowMaterial 返回当前操作系统默认的窗口半透明材质。
func WindowMaterial() mygo.Vibrancy {
	switch runtime.GOOS {
	case "darwin":
		return mygo.VibrancyGlass
	case "windows":
		return mygo.VibrancyMica
	default:
		return mygo.VibrancyNone
	}
}

// WindowVibrancyTint 返回系统窗口玻璃的极轻染色，保持纸墨视觉基调同时保留桌面通透光影。
func WindowVibrancyTint() string {
	if runtime.GOOS == "darwin" {
		return "light-dark(rgba(240, 246, 248, 0.22), rgba(14, 14, 16, 0.34))"
	}
	return ""
}

// WorkspaceMaterial 结合用户辅助功能偏好决定当前是否启用系统半透明材质。
func WorkspaceMaterial(c *ui.Context) mygo.Vibrancy {
	prefs := c.Preferences()
	if !c.Vibrancy() || prefs.ReduceTransparency || prefs.HighContrast {
		return mygo.VibrancyNone
	}
	return WindowMaterial()
}

// CardRadius 返回标准卡片圆角（macOS 玻璃态统一为 12pt，与工作区同心圆角体系对齐）。
func CardRadius(c *ui.Context) float32 {
	if WorkspaceMaterial(c) == mygo.VibrancyGlass {
		return 12
	}
	return 11
}

// SearchRadius 根据当前窗口材质计算搜索框圆角（macOS 玻璃态采用胶囊圆角）。
func SearchRadius(c *ui.Context, height float32) float32 {
	if WorkspaceMaterial(c) == mygo.VibrancyGlass {
		return height / 2
	}
	return 7
}

// WindowAppearance 把手动深浅色覆盖指针映射为 mygo 主题来源。
func WindowAppearance(dark *bool) mygo.ThemeSource {
	if dark == nil {
		return mygo.ThemeSystem
	}
	if *dark {
		return mygo.ThemeDark
	}
	return mygo.ThemeLight
}
