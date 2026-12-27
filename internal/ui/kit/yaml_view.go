package kit

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"kks/internal/i18n"
)

const (
	YAMLFoldDuration = 550 * time.Millisecond
	yamlGutter       = 18 // 折叠箭头列宽；叶子行留空，保证正文左对齐
	yamlFoldMin      = 2  // 内容至少这么多行才展示折叠箭头
)

// YAMLLine 表示 YAML 文档的一行及其在缩进树中的位置。
type YAMLLine struct {
	Text     string
	Indent   int    // 行首空格数
	Block    int    // 内容块结束行号（不含）；无子块时为下一行
	List     bool   // 列表项：以「- 」开头
	Key      string // 键名；列表项和无键行留空
	Scalar   bool   // 块标量（| >）：内容块为纯文本
	Plain    bool   // 空行或注释：不参与结构
	Verbatim bool   // 块标量正文行，不再按 YAML 着色和分块
}

// YAMLTree 按缩进把 YAML 文本解析成嵌套内容块。
func YAMLTree(y string) []YAMLLine {
	raw := strings.Split(strings.TrimRight(y, "\n"), "\n")
	ls := make([]YAMLLine, len(raw))
	var open []int
	for i, ln := range raw {
		l := YAMLLine{Text: ln, Block: i + 1, Indent: len(ln) - len(strings.TrimLeft(ln, " \t"))}
		if body := strings.TrimSpace(ln); body != "" && body != "---" && body != "..." && body[0] != '#' {
			val := body
			if d := yamlDash(body); d > 0 {
				l.List, val = true, body[d:]
			}
			if ci := yamlSeparator(val, '#'); ci >= 0 {
				val = strings.TrimSpace(val[:ci])
			}
			if colon := yamlSeparator(val, ':'); colon >= 0 && !l.List {
				l.Key, val = val[:colon], strings.TrimLeft(val[colon+1:], " ")
			}
			l.Scalar = isYAMLBlock(val)
		} else {
			l.Plain = true
		}
		if !l.Plain {
			for len(open) > 0 && !yamlHolds(&ls[open[len(open)-1]], &l) {
				ls[open[len(open)-1]].Block = i
				open = open[:len(open)-1]
			}
		}
		if n := len(open); n > 0 {
			l.Verbatim = ls[open[n-1]].Scalar || ls[open[n-1]].Verbatim
		}
		if !l.Plain {
			open = append(open, i)
		}
		ls[i] = l
	}
	for _, j := range open {
		ls[j].Block = len(ls)
	}
	return ls
}

func yamlHolds(parent, child *YAMLLine) bool {
	return child.Indent > parent.Indent || !parent.List && child.Indent == parent.Indent && child.List
}

// YAMLBranchPaths 收集 YAML 中的可折叠节点路径：top 为顶层块，all 为全部块。
func YAMLBranchPaths(ls []YAMLLine) (top, all []string) {
	var walk func(path string, lo, hi, depth int)
	walk = func(path string, lo, hi, depth int) {
		seq := 0
		for i := lo; i < hi; i = ls[i].Block {
			name := ls[i].Key
			if name == "" {
				name = strconv.Itoa(seq)
				seq++
			}
			p := path + "/" + name
			end := ls[i].Block
			if end-i-1 >= yamlFoldMin {
				if depth == 0 {
					top = append(top, p)
				}
				all = append(all, p)
			}
			if end > i+1 {
				walk(p, i+1, end, depth+1)
			}
		}
	}
	walk("", 0, len(ls), 0)
	return top, all
}

// YAMLSpans 把一行 YAML 切分为带语法颜色的 Span 切片。
func YAMLSpans(line string, p *Palette) []ui.Span {
	spans := make([]ui.Span, 0, 4)
	lead := len(line) - len(strings.TrimLeft(line, " \t"))
	if lead > 0 {
		spans = append(spans, ui.Span{Text: line[:lead]})
	}
	body, tail := line[lead:], ""
	if ci := yamlSeparator(body, '#'); ci >= 0 {
		body, tail = body[:ci], body[ci:]
	}
	if n := len(body) - len(strings.TrimRight(body, " \t")); n > 0 {
		tail, body = body[len(body)-n:]+tail, body[:len(body)-n]
	}
	if d := yamlDash(body); d > 0 {
		spans = append(spans, ui.Span{Text: body[:d], Color: p.Mute})
		body = body[d:]
	}
	if colon := yamlSeparator(body, ':'); colon >= 0 {
		rest, val := body[colon+1:], strings.TrimLeft(body[colon+1:], " ")
		weight := 500
		if val == "" || isYAMLBlock(val) {
			weight = 600
		}
		spans = append(spans, ui.Span{Text: body[:colon], Color: p.Key, Weight: weight},
			ui.Span{Text: ":" + rest[:len(rest)-len(val)], Color: p.Mute})
		body = val
	}
	if body != "" {
		spans = append(spans, yamlValueSpan(body, p))
	}
	if tail != "" {
		spans = append(spans, ui.Span{Text: tail, Color: p.Mute})
	}
	return spans
}

// 引号内的冒号和井号属于内容。
func yamlSeparator(s string, sep byte) int {
	var quote byte
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if quote != 0 {
			if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' {
			quote = ch
			continue
		}
		if ch != sep {
			continue
		}
		if sep == '#' && (i == 0 || s[i-1] == ' ' || s[i-1] == '\t') {
			return i
		}
		if sep == ':' && (i+1 == len(s) || s[i+1] == ' ') {
			return i
		}
	}
	return -1
}

func yamlDash(s string) int {
	if !strings.HasPrefix(s, "-") || len(s) > 1 && s[1] != ' ' && s[1] != '\t' {
		return 0
	}
	return len(s) - len(strings.TrimLeft(s[1:], " \t"))
}

func yamlValueSpan(v string, p *Palette) ui.Span {
	s := ui.Span{Text: v}
	switch {
	case yamlQuoted(v):
		s.Color = p.Good
	case strings.EqualFold(v, "true"), strings.EqualFold(v, "false"), strings.EqualFold(v, "null"), v == "~":
		s.Color = p.Signal
	case isYAMLNumber(v):
		s.Color = p.Warn
	case isYAMLBlock(v):
		s.Color = p.Mute
	}
	return s
}

func yamlQuoted(v string) bool {
	return len(v) > 1 && (strings.HasPrefix(v, `"`) && strings.HasSuffix(v, `"`) ||
		strings.HasPrefix(v, "'") && strings.HasSuffix(v, "'"))
}

func isYAMLBlock(v string) bool {
	return strings.HasPrefix(v, "|") || strings.HasPrefix(v, ">")
}

func isYAMLNumber(s string) bool {
	if s == "" {
		return false
	}
	if c := s[0]; c != '.' && c != '+' && c != '-' && (c < '0' || c > '9') {
		return false
	}
	if _, err := strconv.ParseFloat(s, 64); err == nil {
		return true
	}
	digits := 0
	for digits < len(s) && (s[digits] >= '0' && s[digits] <= '9' || s[digits] == '.') {
		digits++
	}
	return strings.Contains(" m k M G T P E Ki Mi Gi Ti Pi Ei", " "+s[digits:])
}

// YAMLTextRanges 把 YAML 文本转为 TextArea 使用的 rune 区间着色表。
func YAMLTextRanges(text string, p *Palette) []ui.TextRange {
	if text == "" {
		return []ui.TextRange{}
	}
	tree := YAMLTree(text)
	rawLines := strings.Split(text, "\n")
	ranges := make([]ui.TextRange, 0, len(rawLines)*2)
	pos := 0
	for i, rawLine := range rawLines {
		line := strings.TrimSuffix(rawLine, "\r")
		var spans []ui.Span
		if i < len(tree) && tree[i].Verbatim {
			spans = []ui.Span{{Text: line, Color: p.Good}}
		} else {
			spans = YAMLSpans(line, p)
		}
		cursor := pos
		for _, s := range spans {
			n := utf8.RuneCountInString(s.Text)
			if n > 0 && (s.Color.A > 0 || s.Weight != 0) {
				ranges = append(ranges, ui.TextRange{
					Start:  cursor,
					End:    cursor + n,
					Color:  s.Color,
					Weight: s.Weight,
				})
			}
			cursor += n
		}
		pos += utf8.RuneCountInString(rawLine) + 1
	}
	return ranges
}

// YAMLHighlighter 缓存 TextArea 的 YAML 语法高亮结果，避免逐帧重算。
type YAMLHighlighter struct {
	draft  string
	dark   bool
	ranges []ui.TextRange
}

// RangesFor 返回 draft 在当前主题下的高亮区间，未变化时直接命中缓存。
func (h *YAMLHighlighter) RangesFor(draft string, p *Palette) []ui.TextRange {
	if h.draft == draft && h.dark == p.Dark && h.ranges != nil {
		return h.ranges
	}
	h.draft = draft
	h.dark = p.Dark
	h.ranges = YAMLTextRanges(draft, p)
	return h.ranges
}

// FilterYAML 按关键词过滤 YAML：命中行连同上下各两行保留，块之间用 ⋮ 分隔。
func FilterYAML(y, query string) (string, int) {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return y, 0
	}
	lines := strings.Split(strings.TrimRight(y, "\n"), "\n")
	hits := 0
	const contextLines = 2
	keep := make([]bool, len(lines))
	for i, ln := range lines {
		if strings.Contains(strings.ToLower(ln), query) {
			hits++
			for j := max(0, i-contextLines); j <= min(len(lines)-1, i+contextLines); j++ {
				keep[j] = true
			}
		}
	}
	var out []string
	for i, ln := range lines {
		switch {
		case keep[i]:
			out = append(out, ln)
		case i > 0 && keep[i-1]:
			out = append(out, "⋮")
		}
	}
	return strings.Join(out, "\n"), hits
}

// YAMLOpen 返回路径对应的展开状态指针；/metadata/managedFields 默认收起。
func YAMLOpen(fold map[string]*bool, path string) *bool {
	if open, ok := fold[path]; ok {
		return open
	}
	open := new(bool)
	*open = path != "/metadata/managedFields"
	fold[path] = open
	return open
}

func yamlLineNumWidth(total int) float32 {
	digits := max(2, len(strconv.Itoa(total)))
	return float32(digits*7 + 10)
}

// YAMLView 渲染可折叠、带行号、可搜索高亮和可选中复制的 YAML 树视图。
func YAMLView(c *ui.Context, p *Palette, y, query string, fold map[string]*bool) {
	ls := YAMLTree(y)
	query = strings.ToLower(strings.TrimSpace(query))
	numW := float32(0)
	if query == "" {
		numW = yamlLineNumWidth(len(ls))
	}
	ui.ScrollBoth(c).Grow(1).MinHeight(0).MinWidth(0).Padding(8, DiagnosticInset, 16, DiagnosticInset).Selectable().Children(func() {
		ui.Column(c).MinWidthPercent(100).FocusGroup(ui.Vertical).Children(func() {
			yamlNodes(c, p, ls, "", 0, len(ls), query, numW, fold)
		})
	})
}

func yamlNodes(c *ui.Context, p *Palette, ls []YAMLLine, path string, lo, hi int, query string, numW float32, fold map[string]*bool) {
	seq := 0
	for i := lo; i < hi; i = ls[i].Block {
		name := ls[i].Key
		if name == "" {
			name = strconv.Itoa(seq)
			seq++
		}
		yamlRow(c, p, ls, i, path+"/"+name, query, numW, fold)
	}
}

func yamlRow(c *ui.Context, p *Palette, ls []YAMLLine, i int, path string, query string, numW float32, fold map[string]*bool) {
	ln, end := ls[i], ls[i].Block
	branch := query == "" && end-i-1 >= yamlFoldMin
	var progress float32
	open := YAMLOpen(fold, path)
	c.Key(i)
	row := ui.Row(c).AlignItems(ui.Stretch).Radius(4)
	rowHover := row.Hovered()
	if rowHover {
		row.Background(p.Hover.Alpha(.6))
	}
	row.Children(func() {
		if numW > 0 {
			numCol := p.Mute.Alpha(.45)
			if rowHover || (branch && !*open) {
				numCol = p.Mute
			}
			ui.Text(c, strconv.Itoa(i+1)).Font(CodeFont).FontSize(10.5).LineHeight(1.65).FontFeatures("tnum").
				TextColor(numCol).Width(numW).Padding(0, 6, 0, 2).TextAlign(ui.End).Shrink(0).Unselectable()
		}
		gutter := ui.Row(c).Width(yamlGutter).Shrink(0).AlignItems(ui.Stretch).Justify(ui.Center)
		if numW > 0 {
			gutter.Margin(0, 10, 0, 0).Padding(0, 3, 0, 0).BorderWidth(0, 1, 0, 0).BorderColor(p.Hair2)
		}
		gutter.Children(func() {
			if !branch {
				return
			}
			c.Key(path)
			tr := ui.CollapsibleBase(c, open).Trigger.Grow(1).Radius(4).Center().Label(strings.TrimSpace(ln.Text))
			if *open {
				if tr.Shortcut(0, ui.KeyLeft) {
					*open = false
				}
			} else if tr.Shortcut(0, ui.KeyRight) {
				*open = true
			}
			var target float32
			if *open {
				target = 1
			}
			progress = tr.AnimateTo("折叠", target, ui.Animation{Duration: YAMLFoldDuration, Ease: ui.EaseInOut})
			show := progress < 1 || !*open || rowHover || tr.Hovered() || tr.Focused()
			col := p.Mute.Alpha(0)
			switch {
			case !*open:
				col = p.Accent
			case tr.Focused():
				col = p.Accent
			case tr.Hovered():
				col = p.Ink
			case rowHover:
				col = p.Mute.Alpha(.85)
			default:
				col = p.Accent.Alpha(1 - progress)
			}
			if tr.Hovered() {
				tr.Background(p.Hair2)
			}
			if show {
				tr.Children(func() {
					ui.Box(c).Size(10, 10).Rotate(90 * progress).Draw(func(pt *ui.Painter, r ui.Rect) {
						chev := new(ui.Path).
							MoveTo(r.X+3.4, r.Y+2.3).
							LineTo(r.X+6.8, r.Y+5.0).
							LineTo(r.X+3.4, r.Y+7.7).
							Cap(ui.RoundCap).Join(ui.RoundJoin)
						pt.StrokePath(chev, 1.3, col)
					})
				})
			}
		})
		spans := YAMLSpans(ln.Text, p)
		if ln.Verbatim {
			spans = []ui.Span{{Text: ln.Text, Color: p.Good}}
		}
		if query != "" {
			spans = YAMLHits(spans, query, p)
		}
		ui.RichText(c, spans...).Font(CodeFont).FontSize(11.5).LineHeight(1.5).TextColor(p.Ink2).SingleLine()
		if branch && (!*open || progress < 1) {
			pill := ui.Row(c).Height(17).Margin(0, 0, 0, 8).Padding(0, 6).Radius(4).Background(p.Paper2).Border(1, p.Hair).
				AlignItems(ui.Center).Opacity(1 - progress).Unselectable().Tooltip(i18n.T("点击展开"))
			pillCol := p.Mute
			if pill.Hovered() {
				pill.Background(p.Active).BorderColor(p.Accent.Alpha(.45))
				pillCol = p.Accent
			}
			if pill.Clicked() {
				*open = true
			}
			pill.Children(func() {
				ui.RichText(c, ui.Span{Text: fmt.Sprintf(i18n.T("⋯ %d 行"), end-i-1)}).
					FontSize(10.5).LineHeight(1.4).TextColor(pillCol).SingleLine().Unselectable()
			})
		}
	})
	switch {
	case end > i+1 && !branch:
		yamlNodes(c, p, ls, path, i+1, end, query, numW, fold)
	case branch:
		if *open || progress > 0 {
			c.Key("yaml-panel-" + strconv.Itoa(i))
			clip := ui.Column(c).Shrink(0)
			clip.Children(func() {
				body := ui.Column(c).Shrink(0)
				body.Children(func() { yamlNodes(c, p, ls, path, i+1, end, query, numW, fold) })
				if progress < 1 {
					clip.ClipY().Height(body.Bounds().H * progress)
					body.Opacity(progress)
				}
			})
		}
	}
}

// YAMLHits 给搜索命中的片段加底色，保留文字原有的颜色和字重。
func YAMLHits(spans []ui.Span, query string, p *Palette) []ui.Span {
	out := make([]ui.Span, 0, 2*len(spans))
	for _, s := range spans {
		for _, part := range HighlightSpans(s.Text, query, s.Color, s.Color) {
			if part.Weight == 700 {
				part.Background, part.Radius = p.Accent.Alpha(.28), 3
			}
			part.Weight = s.Weight
			out = append(out, part)
		}
	}
	return out
}
