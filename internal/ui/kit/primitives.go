package kit

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"

	"kks/internal/i18n"
)

const (
	FilterHeight    = 34
	SearchWidth     = 240
	PageListInset   = 20
	DiagnosticInset = 20
)

// Dot 是状态点：颜色表达状态，无需额外边框徽章。
func Dot(c *ui.Context, col ui.Color) ui.Element {
	return ui.Box(c).Size(7, 7).Radius(4).Background(col).Shrink(0)
}

// Kicker 是区块上方的小字标签。
func Kicker(c *ui.Context, p *Palette, s string) ui.Element {
	return ui.Text(c, s).FontSize(10.5).FontWeight(600).LetterSpacing(1.5).TextColor(p.Mute)
}

// Btn 是小的描边按钮，深色下抬升到次级表面以便与卡片区分，悬停时描边加深。
func Btn(c *ui.Context, p *Palette, label string) ui.Element {
	bg := p.Card
	if p.Dark {
		bg = p.Paper2
	}
	b := ui.ButtonBase(c).Padding(6, 11).Radius(7).Background(bg).Border(1, p.Hair).TextColor(p.Ink)
	if b.Hovered() {
		if p.Dark {
			b.Background(p.Hover.Mix(p.Ink, .06)).BorderColor(p.Mute)
		} else {
			b.BorderColor(p.Ink)
		}
	}
	return b.Children(func() { ui.Text(c, label).FontSize(12).FontWeight(500).NoWrap() })
}

// PrimaryBtn 是主强调色操作按钮，尺寸与 Btn 一致，用于「应用」等主要提交动作。
func PrimaryBtn(c *ui.Context, p *Palette, label string) ui.Element {
	b := ui.ButtonBase(c).Padding(6, 11).Radius(7).TextColor(p.OnAccent)
	bg := p.Accent
	if b.Hovered() {
		bg = bg.Mix(p.Ink, .12)
	}
	return b.Background(bg).Border(1, bg).Children(func() {
		ui.Text(c, label).FontSize(12).FontWeight(600).NoWrap()
	})
}

// IconBtn 是纯图标按钮：32pt 的点击范围，悬停和按下有一层底色。
func IconBtn(c *ui.Context, p *Palette, label string, icon func(col ui.Color)) ui.Element {
	b := ui.ButtonBase(c).Size(32, 32).Shrink(0).Radius(8).Label(label).Tooltip(label)
	col := p.Mute
	switch {
	case b.Pressed():
		b.Background(p.Hair)
		col = p.Ink
	case b.Hovered():
		b.Background(p.Hair2)
		col = p.Ink
	}
	return b.Children(func() { icon(col) })
}

// Tag 用浅色底和小圆点标记状态，深色下为非中性状态加轻描边与中等字重提升辨识度。
func Tag(c *ui.Context, p *Palette, text string, col ui.Color) ui.Element {
	mix, weight := float32(.12), 400
	if p.Dark && col != p.Mute {
		mix, weight = .16, 500
	}
	row := ui.Row(c).Padding(4, 8).Gap(5).Radius(6).AlignItems(ui.Center).Shrink(0).
		Label(text).Background(p.Card.Mix(col, mix))
	if p.Dark && col != p.Mute {
		row.Border(1, col.Alpha(.24))
	}
	return row.Children(func() {
		ui.Box(c).Size(5, 5).Radius(3).Shrink(0).Background(col)
		ui.Text(c, text).FontSize(11).FontWeight(weight).TextColor(col).NoWrap()
	})
}

// ToggleChip 是紧凑的可切换状态胶囊按钮（用于日志选项等工具栏开关）。
func ToggleChip(c *ui.Context, p *Palette, label string, active, disabled bool, tip string, onClick func()) ui.Element {
	b := ui.ButtonBase(c).Padding(4, 9).Radius(6).Label(label).Disabled(disabled).Tooltip(tip).OnClick(onClick)
	col, weight := p.Ink2, 500
	if active {
		b.Background(p.Active).Border(1, p.Accent.Alpha(.45))
		col, weight = p.Accent, 600
	} else {
		bg := p.Card
		if b.Hovered() {
			bg = p.Hover
		}
		b.Background(bg).Border(1, p.Hair2)
	}
	return b.Children(func() {
		ui.Text(c, label).FontSize(11.5).FontWeight(weight).TextColor(col).NoWrap()
	})
}

// FilterControl 统一筛选栏控件高度、圆角、背景与描边。
func FilterControl(e ui.Element, p *Palette) ui.Element {
	return e.Height(FilterHeight).Radius(7).Background(p.Card).Border(1, p.Hair)
}

// SearchField 渲染标准筛选搜索输入框。
func SearchField(c *ui.Context, p *Palette, query *string, placeholder, label string) ui.Element {
	return FilterControl(ui.SearchField(c, query), p).Radius(SearchRadius(c, FilterHeight)).Placeholder(placeholder).Label(label).
		Width(SearchWidth).Shrink(0).Padding(0, 10).AlignItems(ui.Center)
}

// SlideTabs 是横向滑动页签：选中背景在页签间滑动，文字颜色随选中态混入强调色。
func SlideTabs(c *ui.Context, p *Palette, sel *int, grow bool, labels ...string) {
	SlideTabsOnSelect(c, p, *sel, grow, func(i int) { *sel = i }, labels...)
}

// SlideTabsOnSelect 渲染带回调的横向滑动页签，适合切换路由或触发异步加载的场景。
func SlideTabsOnSelect(c *ui.Context, p *Palette, active int, grow bool, onSelect func(int), labels ...string) {
	useGlass := UseGlass(c)
	tabRadius := float32(7)
	if useGlass {
		tabRadius = 14
	}
	row := ui.Row(c).Gap(3).Shrink(0)
	row.Children(func() {
		for i, l := range labels {
			on := active == i
			b := ui.ButtonBase(c.Key(l)).Row().Height(28).Padding(0, 12).Radius(tabRadius).Center().Label(l)
			if grow {
				b.Grow(1)
			}
			col, weight := p.Mute, 500
			switch {
			case on:
				weight = 600
				// 选中背景跨页签滑动时始终在其他页签文字下方。
				b.ZIndex(-1)
			case b.Hovered():
				b.Background(p.Hover)
			}
			col = col.Mix(p.Accent, TabHighlight(b, on))
			idx := i
			b.OnClick(func() {
				if onSelect != nil {
					onSelect(idx)
				}
			}).Children(func() {
				if on {
					type slideTabSelection struct{}
					pill := ui.Box(c).Absolute().ZIndex(-1).Top(0).Bottom(0).Left(0).Right(0).Radius(tabRadius).IgnoreInput(true).
						Transition(ui.ElementTransition{Match: slideTabSelection{}, Position: true, Animation: &PageMotion})
					if useGlass {
						if p.Card.A < 255 {
							// 位于透明系统材质（如菜单栏 Popover）上时使用柔和青柠高光胶囊，避免采样透明背景发灰。
							ChromeAccentPill(p, pill, tabRadius)
						} else {
							tint := p.Accent.Alpha(.20)
							if p.Dark {
								tint = p.Accent.Alpha(.24)
							}
							pill.Material(glass.Glass{Tint: tint})
						}
					} else {
						pill.Background(p.Active)
					}
				}
				ui.Text(c, l).FontSize(12).FontWeight(weight).TextColor(col).NoWrap()
			})
		}
	})
}

// Seg 是分段选择：一条轨道，选中的那一段浮起来。
func Seg(c *ui.Context, p *Palette, sel *int, labels ...string) ui.Element {
	sg := ui.SegmentedBase(c, sel, len(labels))
	sg.Track.Height(FilterHeight).Padding(2).Radius(7).Background(p.Paper2).Gap(0).
		AlignItems(ui.Stretch)
	sg.Track.Children(func() {
		for i, l := range labels {
			s := sg.Segment(i).Grow(1).Padding(4, 11).Radius(5).Center().Label(l)
			col, w := p.Ink2, 500
			if i == *sel {
				s.Background(p.Card).Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, .12))
				col, w = p.Ink, 600
			}
			s.Children(func() { ui.Text(c, l).FontSize(12).FontWeight(w).TextColor(col).NoWrap() })
		}
	})
	return sg.Track
}

// DropDown 是描边下拉选择器，选项文本默认经过 i18n 翻译。
func DropDown(c *ui.Context, p *Palette, sel *string, options []string, label string, leading ...ThemeIcon) ui.Element {
	return DisplayDropDown(c, p, sel, options, label, i18n.T, false, leading...)
}

// DisplayDropDown 渲染下拉选择器，选项值保持不变，仅对界面显示文字做转换。
func DisplayDropDown(c *ui.Context, p *Palette, sel *string, options []string, label string, display func(string) string, accented bool, leading ...ThemeIcon) ui.Element {
	s := ui.SelectBase(c, sel)
	FilterControl(s.Trigger, p).Row().Gap(8).AlignItems(ui.Center).Padding(0, 12).Label(label)
	triggerColor := p.Ink
	if accented {
		triggerColor = p.Accent
		s.Trigger.Background(p.Active).BorderColor(p.Accent.Alpha(.18))
		if s.Trigger.Hovered() || s.Open() {
			s.Trigger.Background(p.Active.Mix(p.Accent, .09)).BorderColor(p.Accent.Alpha(.42))
		}
	} else if s.Trigger.Hovered() {
		s.Trigger.Background(p.Paper2)
	}
	s.Trigger.Children(func() {
		if len(leading) > 0 {
			leading[0].Draw(c, p, 15)
		}
		ui.Text(c, display(*sel)).FontSize(12).TextColor(triggerColor).NoWrap()
		FigFilterChevron.Draw(c, p, 14)
	})
	s.Popup(func(panel ui.Element) {
		useGlass := UseGlass(c)
		if useGlass {
			panel.Margin(4, 0, 0, 0).Padding(5).Radius(14).MinWidth(124).
				Background(ui.Transparent).BorderWidth(0).
				Material(glass.Glass{Tint: GlassTint(p, .48, .58)}).
				NoShadow().Shadow(0, 10, 28, 0, ui.RGBA(0, 0, 0, .14))
		} else {
			panel.Margin(4, 0, 0, 0).Padding(4).Radius(11).Background(p.Sheet).Border(1, p.Hair).
				Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, .12)).MinWidth(120)
		}
		itemRadius := float32(6)
		if useGlass {
			itemRadius = 9
		}
		ui.Scroll(c).MaxHeight(320).Children(func() {
			for _, o := range options {
				item := s.Item(o).Padding(5, 10).Radius(itemRadius)
				col := p.Ink
				if accented {
					if o == *sel {
						item.Background(p.Active)
						col = p.Accent
					} else if item.Highlighted() {
						item.Background(p.Accent.Alpha(.10))
						col = p.Accent
					}
				} else if item.Highlighted() {
					if useGlass {
						item.Background(p.Active.Alpha(.88))
						col = p.Ink
					} else {
						item.Background(p.Ink)
						col = p.Paper
					}
				}
				item.Children(func() { ui.Text(c, display(o)).FontSize(12).TextColor(col).NoWrap() })
			}
		})
	})
	return s.Trigger
}

// PanelNote 在空态或错误态面板中居中显示一行提示文字（用 Grow(1) 避免压扁同列可收缩段）。
func PanelNote(c *ui.Context, p *Palette, s string, col ui.Color) {
	ui.Column(c).FillWidth().Grow(1).Children(func() {
		ui.Text(c, s).FontSize(12.5).TextColor(col).Padding(40, 0).TextAlign(ui.Center).FillWidth()
	})
}

// Clip 让文字只占一行，放不下用省略号。
func Clip(e ui.Element) ui.Element { return e.MaxLines(1).Ellipsis("…") }

// OrDash 空字符串显示为破折号。
func OrDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

// HumanAge 把时间格式化为「多久以前」。
func HumanAge(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	d := max(0, time.Since(t))
	switch {
	case d < time.Minute:
		return fmt.Sprintf(i18n.T("%d秒前"), int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf(i18n.T("%d分钟前"), int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf(i18n.T("%d小时前"), int(d.Hours()))
	default:
		return fmt.Sprintf(i18n.T("%d天前"), int(d.Hours()/24))
	}
}

// ExactTime 把时间格式化为本地完整时间戳。
func ExactTime(t time.Time) string {
	return t.Local().Format("2006-01-02 15:04:05 MST")
}

// SortedKeys 返回按字典序排列的 map 键切片，避免每帧重建顺序抖动。
func SortedKeys[V any](m map[string]V) []string {
	return slices.Sorted(maps.Keys(m))
}

// HighlightSpans 把 s 按关键词（不区分大小写）切分，命中部分用 hi 着色加粗。
func HighlightSpans(s, query string, base, hi ui.Color) []ui.Span {
	if query == "" {
		return []ui.Span{{Text: s, Color: base}}
	}
	lower, q := strings.ToLower(s), strings.ToLower(query)
	spans := []ui.Span{}
	for start := 0; start <= len(s); {
		i := strings.Index(lower[start:], q)
		if i < 0 {
			return append(spans, ui.Span{Text: s[start:], Color: base})
		}
		i += start
		if i > start {
			spans = append(spans, ui.Span{Text: s[start:i], Color: base})
		}
		spans = append(spans, ui.Span{Text: s[i : i+len(q)], Color: hi, Weight: 700})
		start = i + len(q)
	}
	return spans
}
