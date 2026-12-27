package kit

import (
	"time"

	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"

	"kks/internal/i18n"
)

// StyleModalDialog 统一模态弹窗的遮罩与居中面板样式（macOS 玻璃态下采用轻遮罩与 Liquid Glass 浮层）。
func StyleModalDialog(c *ui.Context, p *Palette, back, panel ui.Element, width float32) {
	dim := float32(.35)
	radius := float32(13)
	if UseGlass(c) {
		dim = .18
		radius = 20
	}
	back.Background(ui.RGBA(0, 0, 0, dim)).AlignItems(ui.Center).Justify(ui.Center).Padding(20)
	panel.Width(width).MaxWidthPercent(100).MaxHeightPercent(90).
		Padding(18, 20).Gap(12)
	GlassPanel(c, p, panel, radius, .58, .66)
}

// DiffKind 表示文本对比预览中的行变更类型。
type DiffKind int

const (
	DiffContext DiffKind = iota
	DiffAdded
	DiffRemoved
	DiffSkip
)

// DiffLine 描述文本差异预览中的一行（与业务领域解耦）。
type DiffLine struct {
	Kind DiffKind
	Text string
}

// DiffPreviewBox 渲染可滚动的行级 Diff 对比预览。
func DiffPreviewBox(c *ui.Context, p *Palette, lines []DiffLine) {
	if len(lines) == 0 {
		ui.Text(c, i18n.T("与当前集群配置一致（无行变更）")).FontSize(12).TextColor(p.Mute).Padding(12, 0)
		return
	}
	ui.Scroll(c).MaxHeight(260).Radius(9).Background(p.Card).Border(1, p.Hair2).Padding(6, 0).Children(func() {
		for _, ln := range lines {
			prefix, bg, col := "  ", ui.Transparent, p.Ink2
			switch ln.Kind {
			case DiffAdded:
				prefix = "+ "
				bg = p.Good.Alpha(.12)
				col = p.Good
			case DiffRemoved:
				prefix = "- "
				bg = p.Signal.Alpha(.12)
				col = p.Signal
			case DiffSkip:
				prefix = "  "
				col = p.Mute
			}
			ui.Row(c).FillWidth().Background(bg).Padding(2, 10).Children(func() {
				ui.Text(c, prefix+ln.Text).Font(CodeFont).FontSize(11).LineHeight(1.45).TextColor(col)
			})
		}
	})
}

// NoticeViewport 统一应用内悬浮提示（Toast）的外观并避开底部状态栏及可选底部悬浮条。
func NoticeViewport(c *ui.Context, p *Palette, extraBottom ...float32) {
	useGlass := UseGlass(c)
	bottom := float32(44)
	if len(extraBottom) > 0 {
		bottom += extraBottom[0]
	}
	ui.ToastViewportBase(c, func(viewport ui.Element, toasts []ui.Toast) {
		viewport.Padding(0, 20, bottom, 20).AlignItems(ui.Center).Gap(8)
		for _, ts := range toasts {
			tp := ui.ToastBase(c, ts)
			box := tp.Root.Row().AlignItems(ui.Center).Gap(10).MaxWidth(520).TextColor(p.Ink)
			if useGlass {
				box.Padding(9, 18).Radius(20).
					Material(glass.Glass{Tint: GlassTint(p, .44, .54)}).
					Shadow(0, 8, 26, 0, ui.RGBA(0, 0, 0, .14))
			} else {
				box.Padding(9, 15).Radius(11).Background(p.Sheet).Border(1, p.Hair).
					Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, .12))
				if box.Hovered() {
					box.BorderColor(p.Mute.Alpha(.5))
				}
			}
			first := ui.Local(box, "首帧", func() bool { return true })
			if *first {
				box.Jump("显隐", 0)
				*first = false
			}
			opacity := box.AnimateTo("显隐", 1, ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.EaseOut})
			const fadeOut = 200 * time.Millisecond
			if left := tp.Left(); left > 0 && left < fadeOut {
				opacity *= float32(left) / float32(fadeOut)
				c.AnimationFrame()
			}
			box.Opacity(opacity)
			box.Children(func() {
				ui.Text(c, ts.Title).FontSize(12.5).FontWeight(500).TextColor(p.Ink).MaxLines(2).Ellipsis("…")
				if ts.Action != "" {
					actRadius := float32(7)
					if useGlass {
						actRadius = 12
					}
					act := tp.ActionButton().Padding(3, 9).Radius(actRadius).TextColor(p.Accent)
					if act.Hovered() {
						act.Background(p.Active)
					}
					act.Children(func() {
						ui.Text(c, ts.Action).FontSize(12).FontWeight(600).TextColor(p.Accent).NoWrap()
					})
				}
			})
		}
	})
}

// PopoverMenuOptions 统一右键菜单样式（玻璃态下启用 Liquid Glass 面板，不做展开动画）。
func PopoverMenuOptions(c *ui.Context, p *Palette) ui.PopoverMenuOptions {
	return ui.PopoverMenuOptions{
		Panel: MenuPanelStyle(c, p, false),
		Item:  MenuItemStyle(c, p),
	}
}

// PopoverMenuButtonOptions 统一按钮弹出菜单样式（玻璃态面板 + 从挂点缩放淡入动效）。
func PopoverMenuButtonOptions(c *ui.Context, p *Palette) ui.PopoverMenuButtonOptions {
	return ui.PopoverMenuButtonOptions{
		Panel: MenuPanelStyle(c, p, true),
		Item:  MenuItemStyle(c, p),
	}
}

// MenuItemStyle 把菜单项高亮统一为侧边栏选中色配墨色文字，玻璃态采用更柔和的同心圆角。
func MenuItemStyle(c *ui.Context, p *Palette) func(item ui.Element) {
	useGlass := UseGlass(c)
	return func(item ui.Element) {
		if useGlass {
			item.Radius(8)
		}
		if item.Highlighted() {
			bg := p.Active
			if useGlass {
				bg = p.Active.Alpha(.88)
			}
			item.Background(bg).TextColor(p.Ink)
		}
	}
}

// MenuPanelStyle 统一弹出菜单面板的玻璃质感与可选展开动效。
func MenuPanelStyle(c *ui.Context, p *Palette, animate bool) func(panel ui.Element) {
	useGlass := UseGlass(c)
	return func(panel ui.Element) {
		if useGlass {
			panel.Background(ui.Transparent).BorderWidth(0).Padding(5).Radius(13).
				Material(glass.Glass{Tint: GlassTint(p, .48, .58)}).
				NoShadow().Shadow(0, 10, 28, 0, ui.RGBA(0, 0, 0, .14))
		} else {
			panel.Radius(11)
		}
		if animate {
			first := ui.Local(panel, "首帧", func() bool { return true })
			if *first {
				panel.Jump("展开", 0)
				*first = false
			}
			progress := panel.AnimateTo("展开", 1, ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.EaseOut})
			if progress < 1 {
				s := .94 + .06*progress
				panel.AttachedOrigin().Opacity(progress).Scale(s, s)
			}
		}
	}
}
