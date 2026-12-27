package kit

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"kks/internal/i18n"
)

// EventItem 描述单条可供事件面板渲染的事件行（与 k8s 类型解耦）。
type EventItem struct {
	Age     string
	Type    string
	Message string
}

// EventLine 渲染单行事件：多久以前、事件类型标签与正文。
func EventLine(c *ui.Context, p *Palette, ev EventItem) {
	col := p.Mute
	switch ev.Type {
	case "Warning":
		col = p.Warn
	case "Error":
		col = p.Signal
	}
	ui.Row(c).Gap(10).Padding(5, 4).BorderWidth(0, 0, 1, 0).BorderColor(p.Hair2).AlignItems(ui.Baseline).Children(func() {
		ui.Text(c, ev.Age).FontSize(11.5).FontFeatures("tnum").TextColor(p.Mute).Width(62).Shrink(0)
		ColCell(ui.Row(c), []Column{{W: 82}}, 0).Children(func() { Tag(c, p, ev.Type, col) })
		ui.Text(c, ev.Message).FontSize(12).TextColor(p.Ink2).Grow(1).Shrink(1).MinWidth(0)
	})
}

// EventPanel 渲染带顶部计数栏和虚拟滚动列表的通用事件面板（Pod/Deployment/Node 详情共用）。
func EventPanel(c *ui.Context, p *Palette, title, empty string, state *ui.ListState, items []EventItem) {
	ui.Row(c).Gap(8).Padding(10, DiagnosticInset, 10, DiagnosticInset).
		BorderWidth(0, 0, 1, 0).BorderColor(p.Hair2).
		AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, title).FontSize(12).FontWeight(600).TextColor(p.Mute).Grow(1)
		ui.Text(c, fmt.Sprintf(i18n.T("%d 条"), len(items))).FontSize(11).TextColor(p.Mute)
	})
	if len(items) == 0 {
		PanelNote(c, p, empty, p.Mute)
		return
	}
	ui.List(c, state, len(items), func(i int) { EventLine(c, p, items[i]) }).
		Grow(1).MinHeight(0).Padding(4, DiagnosticInset, 16, DiagnosticInset)
}

// SplitLogContainer 在汇总模式下拆出每行的容器名与日志正文。
func SplitLogContainer(ln string, aggregated bool) (container, body string) {
	if !aggregated {
		return "", ln
	}
	if c, rest, ok := strings.Cut(ln, "\t"); ok {
		return c, rest
	}
	return "", ln
}

// FormatLogsForCopy 将日志行整理为便于粘贴的纯文本；汇总模式下加 [容器名] 前缀。
func FormatLogsForCopy(lines []string, aggregated bool) string {
	if !aggregated {
		return strings.Join(lines, "\n")
	}
	out := make([]string, len(lines))
	for i, ln := range lines {
		container, body := SplitLogContainer(ln, true)
		if container != "" {
			out[i] = "[" + container + "] " + body
		} else {
			out[i] = body
		}
	}
	return strings.Join(out, "\n")
}

// ContainerBadgeColor 为汇总日志中的来源容器分配稳定区分色。
func ContainerBadgeColor(p *Palette, name string) ui.Color {
	palette := []ui.Color{p.Accent, p.Good, p.Warn, ui.Hex("#a78bfa")}
	if !p.Dark {
		palette[3] = ui.Hex("#7c3aed")
	}
	var h uint32 = 2166136261
	for i := 0; i < len(name); i++ {
		h ^= uint32(name[i])
		h *= 16777619
	}
	return palette[int(h)%len(palette)]
}

func isKnownLogLevel(s string) bool {
	switch strings.ToUpper(s) {
	case "TRACE", "DEBUG", "INFO", "WARN", "WARNING", "ERROR", "FATAL":
		return true
	}
	return false
}

// ParseLogLine 拆分单条日志为时间戳、级别与正文。
func ParseLogLine(ln string) (ts, level, msg string) {
	s := strings.TrimLeft(ln, " ")
	if !strings.HasPrefix(s, "[") {
		return "", "", ln
	}
	end := strings.IndexByte(s, ']')
	if end < 0 {
		return "", "", ln
	}
	ts = s[:end+1]
	rest := strings.TrimSpace(s[end+1:])
	if sp := strings.IndexByte(rest, ' '); sp > 0 && isKnownLogLevel(rest[:sp]) {
		level = rest[:sp]
		msg = strings.TrimSpace(rest[sp:])
	} else {
		msg = rest
	}
	return ts, level, msg
}

// IsWarnLine 判断一行日志是否为 WARN/ERROR/FATAL 级别。
func IsWarnLine(ln string) bool {
	if _, rest, ok := strings.Cut(ln, "\t"); ok {
		ln = rest
	}
	_, level, msg := ParseLogLine(ln)
	switch strings.ToUpper(level) {
	case "WARN", "WARNING", "ERROR", "FATAL":
		return true
	}
	lower := strings.ToLower(msg)
	for _, pat := range []string{"level=warn", "level=warning", "level=error", "level=fatal", `"level":"warn"`, `"level":"error"`, `"level":"fatal"`} {
		if strings.Contains(lower, pat) {
			return true
		}
	}
	return false
}

// FilterLogLines 按关键词、告警级别和正/倒序过滤日志文本。
func FilterLogLines(text, search string, level int, chronological bool) []string {
	q := strings.ToLower(search)
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if !chronological {
		slices.Reverse(lines)
	}
	out := lines[:0]
	for _, ln := range lines {
		if level == 1 && !IsWarnLine(ln) {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(ln), q) {
			continue
		}
		out = append(out, ln)
	}
	return out
}

// LogLineWrap 渲染单条日志：时间淡化、级别着色、可选容器来源列、搜索高亮与换行切换。
func LogLineWrap(c *ui.Context, p *Palette, ln, query string, showTS, aggregated, wrap bool) {
	container, body := SplitLogContainer(ln, aggregated)
	ts, level, msg := ParseLogLine(body)
	tagCol := p.Mute
	textCol := p.Ink2
	switch strings.ToUpper(level) {
	case "ERROR", "FATAL":
		tagCol, textCol = p.Signal, p.Signal
	case "WARN", "WARNING":
		tagCol, textCol = p.Warn, p.Warn
	}
	ui.Row(c).Gap(12).Padding(5, 4).BorderWidth(0, 0, 1, 0).BorderColor(p.Hair2).AlignItems(ui.Baseline).Children(func() {
		if aggregated {
			col := ContainerBadgeColor(p, container)
			Clip(ui.Text(c, container).Font(CodeFont).FontSize(11).FontWeight(600).TextColor(col)).
				Width(116).Shrink(0).Tooltip(container)
		}
		if showTS {
			ui.Text(c, ts).Font(CodeFont).FontSize(11.5).FontFeatures("tnum").TextColor(p.Mute).Width(112).Shrink(0)
		}
		if level != "" {
			ui.Text(c, level).Font(CodeFont).FontSize(11.5).FontWeight(700).TextColor(tagCol).Width(52).Shrink(0)
		}
		rt := ui.RichText(c, HighlightSpans(msg, query, textCol, p.Accent)...).
			Font(CodeFont).FontSize(11.5).LineHeight(1.5).TextColor(textCol).Grow(1).Shrink(1).MinWidth(0)
		if !wrap {
			rt.SingleLine()
		}
	})
}
