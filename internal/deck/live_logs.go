package deck

import (
	"context"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"kks/internal/i18n"
	"kks/internal/k8s"
)

type logSnapshot struct{ text, message string }

type logResult struct {
	text string
	err  error
}

// 每次挂载只持有当前客户端和所选容器；演示数据直接读取内存快照。
func (a *app) logSource(ns, name string, containers []string, all bool) *ui.Signal[logSnapshot] {
	client, container := a.client, a.logContainer
	key := ns + "/" + name + "#" + container
	fetch := func(parent context.Context) (string, error) {
		ctx, cancel := context.WithTimeout(parent, 15*time.Second)
		defer cancel()
		if all {
			return podAllLogs(ctx, client, ns, name, containers)
		}
		return readContainerLogs(ctx, client, ns, name, container, false)
	}
	if a.win == nil || a.demoMetrics() {
		text, err := a.cachedDetail(&a.logCache, ns, name+"#"+container, func() (string, error) { return fetch(context.Background()) })
		return ui.NewSignal(nextLogSnapshot(logSnapshot{}, logResult{text, err}))
	}
	initial := logSnapshot{message: i18n.T("正在读取日志…")}
	if a.logCache.key == key {
		initial = nextLogSnapshot(logSnapshot{text: a.logCache.text}, logResult{a.logCache.text, a.logCache.err})
	}
	if !all {
		containers = []string{container}
	}
	return streamLogs(initial, func(ctx context.Context, ct string, opts k8s.PodLogsOptions) (io.ReadCloser, error) {
		opts.Container = ct
		return client.PodLogs(ctx, ns, name, opts)
	}, containers, all, func(res logResult) {
		previous := a.logCache
		if previous.key != key || (previous.err == nil) != (res.err == nil) {
			a.recordAudit(ns+"/"+name, "读取日志", res.err)
			if res.err != nil {
				a.desktop("/pods", i18n.T("读取 Pod 日志失败"), levelWarning)
			}
		}
		a.logCache = podDetailCache{key: key, text: res.text, err: res.err}
	})
}

func nextLogSnapshot(old logSnapshot, res logResult) logSnapshot {
	if res.err != nil {
		if res.text != "" {
			old.text = res.text
		}
		return logSnapshot{old.text, i18n.T("读取日志失败：") + res.err.Error()}
	}
	return logSnapshot{text: res.text}
}

// 同一行可能重复出现。按原始时间顺序编号，倒序插入新行时已有行的键保持不变。
type logRow struct {
	line       string
	occurrence int
}

func logKeys(lines []string, chronological bool) []logRow {
	counts := make(map[string]int, len(lines))
	out := make([]logRow, len(lines))
	for pos := range lines {
		i := pos
		if !chronological {
			i = len(lines) - 1 - pos
		}
		text := lines[i]
		out[i] = logRow{text, counts[text]}
		counts[text]++
	}
	return out
}

func logRows(p *pal, state *listState, lines *ui.Memo[[]string], query *ui.Signal[string], order *ui.Signal[bool], all bool) {
	rows := ui.NewMemoFunc(func() []logRow { return logKeys(lines.Get(), order.Get()) }, slices.Equal[[]logRow])
	timestamps := ui.NewMemo(func() bool {
		for _, ln := range lines.Get() {
			_, body := splitLogContainer(ln, all)
			if ts, _, _ := parseLogLine(body); ts != "" {
				return true
			}
		}
		return false
	})
	list := ui.List(rows, func(row logRow) logRow { return row }, func(row logRow, _ ui.ListRow) {
		ui.Dynamic(func() { logLine(p, row.line, strings.TrimSpace(query.Get()), timestamps.Get(), all) })
	}).Style(style.Grow(1), style.MinHeight(0), style.Padding(4, diagnosticInset, 16, diagnosticInset))
	trackList(state, list, len(rows.Peek()))
	list.KeepOffset(func() bool { return !order.Get() && state.scroll.Y() <= 0 })
	list.Selectable().Children(func() {
		ui.Show(func() bool { return len(lines.Get()) == 0 }, func() {
			ui.Text(i18n.T("没有符合条件的日志")).Style(style.FontSize(12.5), style.TextColor(p.mute), style.Padding(40, 0), style.TextAlign(style.Center), style.Width(style.Fill))
		})
	})
}
