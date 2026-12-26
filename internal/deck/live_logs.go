package deck

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"kks/internal/i18n"
)

type logSnapshot struct{ text, message string }

type logResult struct {
	text string
	err  error
}

// 只在日志页挂载期间刷新。请求持有当时的客户端和容器列表，离开页面时由框架取消。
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
	interval := max(minSampleInterval, a.sampleInterval)
	var next time.Time
	if a.logCache.key == key {
		initial = nextLogSnapshot(logSnapshot{text: a.logCache.text}, logResult{a.logCache.text, a.logCache.err})
		next = a.logNext
	}
	// 改变主题或窗口尺寸可能重新挂载日志页，复用上次读取的截止时间。
	return observeLogs(initial, interval, func(ctx context.Context) (string, error) {
		if delay := min(interval, time.Until(next)); delay > 0 {
			select {
			case <-time.After(delay):
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}
		return fetch(ctx)
	}, func(res logResult) {
		a.logNext = time.Now().Add(interval)
		previous := a.logCache
		if previous.key != key || (previous.err == nil) != (res.err == nil) {
			a.recordAudit(ns+"/"+name, "读取日志", res.err)
			if res.err != nil {
				a.desktop("/pods", i18n.T("读取 Pod 日志失败"), levelWarning)
			}
		}
		if res.err != nil && previous.key == key {
			res.text = previous.text
		}
		a.logCache = podDetailCache{key: key, text: res.text, err: res.err}
	})
}

func nextLogSnapshot(old logSnapshot, res logResult) logSnapshot {
	if res.err != nil {
		return logSnapshot{old.text, i18n.T("读取日志失败：") + res.err.Error()}
	}
	return logSnapshot{text: res.text}
}

func observeLogs(initial logSnapshot, interval time.Duration, fetch func(context.Context) (string, error), accept func(logResult)) *ui.Signal[logSnapshot] {
	c := ui.Current()
	state := ui.NewSignal(initial)
	request := ui.NewAsync[bool](nil, func(ctx context.Context, _ bool) (*logResult, error) {
		text, err := fetch(ctx)
		return &logResult{text, err}, nil
	})
	ui.Watch(request.Get, func(result, _ *logResult) {
		if result == nil {
			return
		}
		accept(*result)
		state.Set(nextLogSnapshot(state.Peek(), *result))
		ui.OnCleanup(c.After(interval, func() { ui.RefreshCoalesced(request) }))
	})
	return state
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
	list.Selectable().Children(func() {
		ui.Show(func() bool { return len(lines.Get()) == 0 }, func() {
			ui.Text(i18n.T("没有符合条件的日志")).Style(style.FontSize(12.5), style.TextColor(p.mute), style.Padding(40, 0), style.TextAlign(style.Center), style.Width(style.Fill))
		})
	})
}
