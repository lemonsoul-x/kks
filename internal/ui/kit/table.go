package kit

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"kks/internal/i18n"
)

// Column 定义表格列：固定宽度用 W，其余列按 Grow 分配剩余空间，并保留最小宽度 Min（可选 Max 上限）。
type Column struct {
	Title, Sort       string
	W, Grow, Min, Max float32
	Descending        bool
}

const (
	TableGap   = 16
	TablePadX  = 21
	TableHeadH = 38
	TableRowH  = 46
	TableMarkW = 18
)

// RowWidth 返回表格最小行宽，窄窗口可横向滚动。
func RowWidth(cols []Column) float32 {
	w := float32(2*TablePadX + TableGap*(len(cols)-1))
	for _, c := range cols {
		w += c.W + c.Min
	}
	return w
}

// ColCell 按第 i 列定义约束单元格元素宽度。
func ColCell(e ui.Element, cols []Column, i int) ui.Element {
	if cols[i].W > 0 {
		return e.Width(cols[i].W).Shrink(0)
	}
	e = e.Grow(cols[i].Grow).Basis(0).MinWidth(cols[i].Min)
	if cols[i].Max > 0 {
		e = e.MaxWidth(cols[i].Max)
	}
	return e
}

// TableCell 渲染单行省略文本单元格并附加完整内容提示。
func TableCell(c *ui.Context, cols []Column, i int, value string, col ui.Color) ui.Element {
	return ColCell(Clip(ui.Text(c, value).FontSize(13).TextColor(col).FontFeatures("tnum")), cols, i).Tooltip(value)
}

// TableBadge 渲染带状态圆点胶囊的表格单元格。
func TableBadge(c *ui.Context, p *Palette, cols []Column, i int, value string, col ui.Color) {
	ColCell(ui.Row(c).AlignItems(ui.Center).ClipX(), cols, i).Children(func() {
		Tag(c, p, value, col).Tooltip(value)
	})
}

// TableDivider 绘制横贯整行的发丝分隔线，随表头与行同步滚动。
func TableDivider(c *ui.Context, p *Palette) {
	ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Height(1).Background(p.Hair2)
}

// TableHead 渲染固定表头，支持可排序列的升降序切换与悬停提示。
func TableHead(c *ui.Context, p *Palette, cols []Column, sort *ui.SortOrder) ui.Element {
	headBG := p.Card.Mix(p.Hair, .85)
	if p.Dark {
		headBG = p.Paper2
	}
	return ui.Column(c).Height(TableHeadH).Shrink(0).Background(headBG).ClipX().Children(func() {
		ui.Row(c).Grow(1).MinWidth(RowWidth(cols)).Gap(TableGap).Padding(0, TablePadX).AlignItems(ui.Center).Children(func() {
			for i, cl := range cols {
				if cl.Title == "" {
					ColCell(ui.Box(c), cols, i)
					continue
				}

				cl.Title = i18n.T(cl.Title)
				label, col := cl.Title, p.Ink2
				sortable := cl.Sort != "" && sort != nil
				activeSort := sortable && sort.Column == cl.Sort
				var cell ui.Element
				if !sortable {
					cell = ui.Row(c)
				} else {
					if activeSort {
						col = p.Ink
						label += " ↑"
						if sort.Descending {
							label = cl.Title + " ↓"
						}
					}
					btnCell := ui.ButtonBase(c).Row().Gap(3).AlignItems(ui.Center).Label(label).Tooltip(fmt.Sprintf(i18n.T("按%s排序"), cl.Title)).OnClick(func() {
						if sort.Column == cl.Sort {
							sort.Descending = !sort.Descending
						} else {
							*sort = ui.SortOrder{Column: cl.Sort, Descending: cl.Descending}
						}
					})
					if btnCell.Hovered() {
						col = p.Ink
					}
					cell = btnCell
				}
				ColCell(cell.Justify(ui.Start), cols, i).Children(func() {
					ui.Text(c, label).FontSize(12).FontWeight(600).TextColor(col).NoWrap()
					if sortable && !activeSort {
						cueCol := p.Mute.Alpha(.4)
						if cell.Hovered() {
							cueCol = p.Mute
						}
						ui.Text(c, "↕").FontSize(10).TextColor(cueCol).NoWrap()
					}
				})
			}
			TableDivider(c, p)
		})
	})
}

// Table 渲染统一表头、行距、圆角卡片与水平同步滚动的数据表格。
func Table(c *ui.Context, p *Palette, state *ui.ListState, cols []Column, n int, row func(int), empty string) {
	tbl := ui.Column(c).Grow(1).MinHeight(0).MaxHeight(TableHeadH+TableRowH*float32(max(1, n))).
		Margin(0, PageListInset, 12, PageListInset).Background(p.Card).Radius(CardRadius(c)).Clip()
	if p.Dark {
		// 用 1pt 外扩描边环勾勒深色表格轮廓，不占用内部行高与对齐基准。
		tbl.Shadow(0, 0, 0, 1, p.Hair2)
	}
	tbl.Children(func() {
		head := TableHead(c, p, cols, state.Sort)
		list := ui.List(c, state, n, func(i int) {
			ui.Column(c).Children(func() {
				row(i)
				if i < n-1 {
					TableDivider(c, p)
				}
			})
		}).Grow(1).MinHeight(0).RowWidth(RowWidth(cols))
		list.Children(func() {
			if n == 0 {
				ui.Row(c).Height(TableRowH).Padding(0, TablePadX).AlignItems(ui.Center).Children(func() {
					ui.Text(c, empty).FontSize(13).TextColor(p.Mute)
				})
			}
		})
		head.ScrollWith(list)
	})
}

// StyleTableRow 为行容器应用标准高度、间距与水平内边距。
func StyleTableRow(e ui.Element) ui.Element {
	return e.Row().Height(TableRowH).Justify(ui.Start).AlignItems(ui.Center).Gap(TableGap).Padding(0, TablePadX)
}

// RowShell 构造不可点击的表格行容器。
func RowShell(c *ui.Context) ui.Element {
	return StyleTableRow(ui.Row(c))
}

// TableRow 构造带悬停底色的可点击表格行容器。
func TableRow(c *ui.Context, p *Palette) ui.Element {
	row := StyleTableRow(ui.ButtonBase(c))
	if row.Hovered() {
		row.Background(p.Hover)
	}
	return row
}
