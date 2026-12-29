package kit

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"kks/internal/i18n"
)

const (
	// CardBasis 是详情页卡片的统一基准宽度：放得下时严格 50/50 并排，变窄统一整张换行。
	CardBasis = 380
	// CardGap 是卡片之间、卡片与面板边缘之间的留白。
	CardGap = 14
)

// PageHead 是列表页的页头：kicker、大标题、贴着基线的说明，右边放这一页的控件。
func PageHead(c *ui.Context, p *Palette, kick, title, sub string, right func()) {
	ui.Row(c).Gap(18).Padding(14, PageListInset, 15, PageListInset).AlignItems(ui.End).Children(func() {
		ui.Column(c).Gap(4).Grow(1).Children(func() {
			Kicker(c, p, kick)
			ui.Row(c).Gap(12).AlignItems(ui.Baseline).Children(func() {
				ui.Text(c, title).FontSize(28).FontWeight(700).TextColor(p.Ink).NoWrap()
				ui.Text(c, sub).FontSize(13).FontWeight(500).FontFeatures("tnum").TextColor(p.Mute).NoWrap()
			})
		})
		if right != nil {
			ui.Row(c).Padding(0, 0, 4, 0).Children(right)
		}
	})
}

// DashboardCard 为概览与详情卡片应用统一的圆角（玻璃态 12pt / 其余 11pt）、1pt 轻描边与 19pt 内边距。
func DashboardCard(c *ui.Context, e ui.Element, p *Palette) ui.Element {
	// 1pt 轻描边配 19pt 水平内边距，保持卡片内容左边缘严格落在 20pt 基准线上。
	return e.Column().MinWidth(0).Basis(0).Grow(1).Radius(CardRadius(c)).Background(p.Card).
		Border(1, p.Hair2).Padding(17, 19, 15, 19)
}

// DashboardHeading 渲染卡片顶部标题行（右侧可放可选补充控件）。
func DashboardHeading(c *ui.Context, p *Palette, title string, right func()) {
	ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Text(c, title).FontSize(16).FontWeight(600).TextColor(p.Ink).SingleLine().Grow(1)
		if right != nil {
			right()
		}
	})
}

// CardRow 是一行可换行的等高卡片容器。
func CardRow(c *ui.Context, cards func()) {
	ui.Row(c).Wrap().FillWidth().AlignItems(ui.Stretch).Gap(CardGap).Children(cards)
}

// Card 是详情页的一张标准卡片，需放在 CardRow 中。
func Card(c *ui.Context, p *Palette, title string, body func()) ui.Element {
	e := DashboardCard(c, ui.Column(c), p).Basis(CardBasis).Grow(1).Gap(12)
	e.Children(func() {
		DashboardHeading(c, p, title, nil)
		body()
	})
	return e
}

// Subhead 是卡片内部的小节标题（如「初始化容器」「标签」）。
func Subhead(c *ui.Context, p *Palette, s string) {
	ui.Text(c, s).FontSize(11.5).FontWeight(500).TextColor(p.Mute).Padding(6, 0, 2, 0)
}

// FactRow 是一行等分排布的键值列，确保同卡片及多容器间上下各列严格对齐。
func FactRow(c *ui.Context, facts func()) {
	ui.Row(c).FillWidth().Gap(CardGap).AlignItems(ui.Start).Children(facts)
}

// Fact 是「上行小字标签、下行数值」的一格，放在 FactRow 里。
func Fact(c *ui.Context, p *Palette, k, v string, col ui.Color) ui.Element {
	if v == "" {
		v = "—"
	}
	return ui.Column(c).Gap(3).Basis(0).Grow(1).MinWidth(0).Children(func() {
		ui.Text(c, k).FontSize(11.5).TextColor(p.Mute).SingleLine().Tooltip(k)
		ui.Text(c, v).FontSize(12.5).FontWeight(500).FontFeatures("tnum").TextColor(col).SingleLine().Tooltip(v)
	})
}

// FactLink 是可点击跳转的键值格。
func FactLink(c *ui.Context, p *Palette, k, v string, col ui.Color, tip string, onClick func()) ui.Element {
	return ui.Column(c).Gap(3).Basis(0).Grow(1).MinWidth(0).AlignItems(ui.Start).Children(func() {
		ui.Text(c, k).FontSize(11.5).TextColor(p.Mute).SingleLine().Tooltip(k)
		b := ui.ButtonBase(c).Row().Gap(3).MaxWidthPercent(100).AlignItems(ui.Center).Radius(4).Padding(1, 4).Margin(-1, -4).
			Label(v).Tooltip(tip).OnClick(onClick)
		textCol := col
		if b.Hovered() {
			b.Background(p.Hover)
			if textCol == p.Ink {
				textCol = p.Accent
			}
		}
		b.Children(func() {
			ui.Text(c, v).FontSize(12.5).FontWeight(500).FontFeatures("tnum").TextColor(textCol).SingleLine()
			ui.Text(c, "↗").FontSize(10).TextColor(p.Mute).NoWrap()
		})
	})
}

// KVLine 是一行「键：值」，值太长省略、悬停看全文。
func KVLine(c *ui.Context, p *Palette, k, v string) {
	KVLineWithTip(c, p, k, v, k)
}

// KVLineWithTip 渲染一行键值，并为键列指定自定义悬停说明。
func KVLineWithTip(c *ui.Context, p *Palette, k, v, tip string) {
	ui.Row(c).Gap(12).Padding(2, 0).AlignItems(ui.Baseline).Children(func() {
		ui.Text(c, k).FontSize(12).TextColor(p.Mute).WidthPercent(42).MaxWidth(230).Shrink(0).MaxLines(1).Ellipsis("…").Tooltip(tip)
		ui.Text(c, OrDash(v)).FontSize(12).FontFeatures("tnum").TextColor(p.Ink).Grow(1).MinWidth(0).MaxLines(1).Ellipsis("…").Tooltip(v)
	})
}

// KVLink 是可点击跳转的一行键值。
func KVLink(c *ui.Context, p *Palette, k, v, tip string, onClick func()) {
	ui.Row(c).Gap(12).Padding(2, 0).AlignItems(ui.Center).Children(func() {
		ui.Text(c, k).FontSize(12).TextColor(p.Mute).WidthPercent(42).MaxWidth(230).Shrink(0).MaxLines(1).Ellipsis("…").Tooltip(k)
		b := ui.ButtonBase(c).Row().Gap(4).AlignItems(ui.Center).Radius(4).Padding(1, 5).Margin(-1, -5).Grow(1).MinWidth(0).Justify(ui.Start).
			Tooltip(tip).OnClick(onClick)
		col := p.Ink
		if b.Hovered() {
			b.Background(p.Hover)
			col = p.Accent
		}
		b.Children(func() {
			ui.Text(c, OrDash(v)).FontSize(12).FontFeatures("tnum").TextColor(col).SingleLine()
			ui.Text(c, "↗").FontSize(10).TextColor(p.Mute).NoWrap()
		})
	})
}

// StatusRow 渲染一行带状态圆点的统计条目（用于工作负载健康等卡片）。
func StatusRow(c *ui.Context, p *Palette, label string, col ui.Color, value string) {
	ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
		Dot(c, col)
		ui.Text(c, label).FontSize(12).TextColor(p.Ink2).Grow(1)
		ui.Text(c, value).FontSize(13).FontWeight(600).TextColor(p.Ink)
	})
}

// CapacityRing 绘制带入场进度的圆形容量占比环，支持光标移入时的轻弹、加粗与柔光动效。
func CapacityRing(c *ui.Context, p *Palette, title, value string, percent int, col ui.Color, progress float32) {
	colBox := ui.Column(c.Key(title)).Grow(1).Basis(0).MinWidth(0).Gap(5).AlignItems(ui.Center)
	hovered := colBox.Hovered()
	var target float32
	if hovered {
		target = 1
	}
	glow := colBox.AnimateTo("环悬停色", target, ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut, NonMotion: true})
	ringMotion := ui.Animation{Spring: ui.SpringOptions{Duration: 280 * time.Millisecond, Bounce: 0.28}}
	var lift float32
	var ringPose, numPose ui.Pose
	if !c.Preferences().ReduceMotion {
		lift = colBox.AnimateTo("环悬停", target, ringMotion)
		if hovered {
			ringPose = ui.Pose{Y: -2, Scale: 1.05}
			numPose = ui.Pose{Scale: 1.06}
		}
	}
	colBox.Children(func() {
		ui.Box(c).WidthPercent(100).MaxWidth(142).Height(142).Center().
			TransformOrigin(.5, .5).AnimatePose(ringPose, ringMotion).
			Draw(func(pt *ui.Painter, r ui.Rect) {
				// 路径从圆环顶部起笔，顺时针显示占比。
				cx, cy, radius := r.X+r.W/2, r.Y+r.H/2, (min(r.W, r.H)-24)/2
				path := new(ui.Path).MoveTo(cx, cy-radius)
				k := radius * .5522847498
				path.CubeTo(cx+k, cy-radius, cx+radius, cy-k, cx+radius, cy).
					CubeTo(cx+radius, cy+k, cx+k, cy+radius, cx, cy+radius).
					CubeTo(cx-k, cy+radius, cx-radius, cy+k, cx-radius, cy).
					CubeTo(cx-radius, cy-k, cx-k, cy-radius, cx, cy-radius).Cap(ui.RoundCap)
				stroke := max(float32(10), 12+2.5*lift)
				track := p.Track.Mix(col, .10*glow)
				pt.StrokePath(path, stroke, track)
				trim := float32(percent) * progress / 100
				if trim > 0 {
					arc := path.Trim(0, trim)
					if glow > .005 {
						haloAlpha := float32(.20)
						if p.Dark {
							haloAlpha = .28
						}
						pt.StrokePath(arc, stroke+8, col.Alpha(haloAlpha*glow))
					}
					pt.StrokePath(arc, stroke, col)
				} else {
					pt.StrokePath(path.Trim(0, 0), stroke, col)
				}
			}).Children(func() {
			ui.Text(c, fmt.Sprintf("%d%%", int(float32(percent)*progress+.5))).FontSize(28).FontWeight(700).TextColor(col).
				TransformOrigin(.5, .5).AnimatePose(numPose, ringMotion)
		})
		ui.Text(c, title).FontSize(14).FontWeight(600).TextColor(p.Ink)
		ui.Text(c, value).FontSize(11).TextColor(p.Mute).NoWrap()
	})
}

// UsageRow 是资源卡的一行：名称在左、用量占比在右，下方是进度条与明细。
func UsageRow(c *ui.Context, p *Palette, name string, hasUsed bool, used, req, limit int64, text func(int64) string, col ui.Color) {
	var parts []string
	// 占比按上限算，没设上限按请求算。
	ratio, denom, base := float32(-1), i18n.T("上限"), limit
	if base <= 0 {
		denom, base = i18n.T("请求"), req
	}
	if hasUsed {
		parts = append(parts, i18n.T("用量 ")+text(used))
		if base > 0 {
			ratio = float32(used) / float32(base)
		}
	}
	if req > 0 {
		parts = append(parts, i18n.T("请求 ")+text(req))
	}
	if limit > 0 {
		parts = append(parts, i18n.T("上限 ")+text(limit))
	}
	pct, pctCol := "", p.Mute
	if ratio >= 0 {
		pct = fmt.Sprintf(i18n.T("占%s %d%%"), denom, int(ratio*100+.5))
		switch {
		case ratio >= 1:
			pctCol = p.Signal
		case ratio >= .85:
			pctCol = p.Warn
		}
	}
	detail := strings.Join(parts, " · ")
	ui.Column(c).Gap(6).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			ui.Text(c, name).FontSize(12.5).FontWeight(600).TextColor(p.Ink).Grow(1)
			ui.Text(c, pct).FontSize(12).FontFeatures("tnum").TextColor(pctCol)
		})
		if ratio >= 0 {
			ui.Box(c).Height(7).Radius(4).Background(p.Track).Children(func() {
				ui.Box(c).WidthPercent(min(100, ratio*100)).Height(7).Radius(4).Background(col)
			})
		}
		Clip(ui.Text(c, detail).FontSize(11.5).TextColor(p.Mute)).Tooltip(detail)
	})
}
