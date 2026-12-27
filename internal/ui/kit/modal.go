package kit

import (
	"time"

	"github.com/egoist/mygo/ui"

	"kks/internal/i18n"
)

// StyleModalDialog 统一模态弹窗的遮罩与居中面板样式。
func StyleModalDialog(p *Palette, back, panel ui.Element, width float32) {
	back.Background(ui.RGBA(0, 0, 0, .35)).AlignItems(ui.Center).Justify(ui.Center).Padding(20)
	panel.Width(width).MaxWidthPercent(100).MaxHeightPercent(90).
		Padding(18, 20).Gap(12).Radius(13).
		Background(p.Sheet).Border(1, p.Hair2).
		Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, .24))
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

// NoticeViewport 统一应用内悬浮提示（Toast）的外观并避开底部状态栏。
func NoticeViewport(c *ui.Context, p *Palette) {
	ui.ToastViewportBase(c, func(viewport ui.Element, toasts []ui.Toast) {
		viewport.Padding(0, 20, 44, 20).AlignItems(ui.Center).Gap(8)
		for _, ts := range toasts {
			tp := ui.ToastBase(c, ts)
			box := tp.Root.Row().AlignItems(ui.Center).Gap(10).Padding(9, 15).MaxWidth(520).
				Radius(11).Background(p.Sheet).Border(1, p.Hair).TextColor(p.Ink).
				Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, .12))
			if box.Hovered() {
				box.BorderColor(p.Mute.Alpha(.5))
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
					act := tp.ActionButton().Padding(3, 8).Radius(7).TextColor(p.Accent)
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

// PopoverMenuOptions 统一右键菜单样式（仅定制高亮色，不做展开动画）。
func PopoverMenuOptions(p *Palette) ui.PopoverMenuOptions {
	return ui.PopoverMenuOptions{Item: MenuItemStyle(p)}
}

// MenuItemStyle 把菜单项高亮统一为侧边栏选中色配墨色文字。
func MenuItemStyle(p *Palette) func(item ui.Element) {
	return func(item ui.Element) {
		if item.Highlighted() {
			item.Background(p.Active).TextColor(p.Ink)
		}
	}
}

// MenuPanelMotion 为「⋯」等弹出菜单面板应用从挂点缩放淡入的展开动效。
func MenuPanelMotion(panel ui.Element) {
	first := ui.Local(panel, "首帧", func() bool { return true })
	if *first {
		panel.Jump("展开", 0)
		*first = false
	}
	progress := panel.AnimateTo("展开", 1, ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.EaseOut})
	panel.Radius(11)
	if progress < 1 {
		s := .94 + .06*progress
		panel.AttachedOrigin().Opacity(progress).Scale(s, s)
	}
}
