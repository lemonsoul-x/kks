package deck

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	corev1 "k8s.io/api/core/v1"

	"kks/internal/domain"
	"kks/internal/i18n"
	"kks/internal/service"
	"kks/internal/ui/kit"
)

const maxStreamLogLines = 8000

func (a *App) currentLogOpts(aggregated bool) domain.LogFetchOpts {
	tail := a.LogTail
	if tail <= 0 {
		tail = 500
	}
	return domain.LogFetchOpts{
		Tail:       tail,
		Since:      a.LogSince,
		Previous:   a.LogPrevious,
		Timestamps: a.logShowTimestamps || aggregated,
		Follow:     a.logFollow && !a.LogPrevious,
	}
}

type logStreamState struct {
	key        string
	cancel     context.CancelFunc
	connecting bool
}

func (a *App) resetLogs() {
	a.stopLogStream()
	a.LogCache.Clear()
}

func (a *App) stopLogStream() {
	if a.logStream.cancel != nil {
		a.logStream.cancel()
		a.logStream.cancel = nil
	}
	a.logStream.key = ""
	a.logStream.connecting = false
}

// ensureLogStream 在真集群单容器开启 Follow 时维持一条实时流式日志连接。
func (a *App) ensureLogStream(ns, name, container string, opts domain.LogFetchOpts) (string, error, bool) {
	key := ns + "/" + name + "#" + container + "|" + opts.CacheTag()
	if a.logStream.key != key {
		a.resetLogs()
		ctx, cancel := context.WithCancel(context.Background())
		a.logStream = logStreamState{key: key, cancel: cancel, connecting: true}
		a.LogCache.Key = key
		client, win := a.Client, a.win
		go func() {
			rc, err := client.PodLogs(ctx, ns, name, opts.K8sOptions(container, true))
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				win.Update(func() {
					if ctx.Err() != nil || a.logStream.key != key || a.Client != client {
						return
					}
					a.logStream.connecting = false
					a.LogCache = PodDetailCache{Key: key, Err: err}
					a.recordAudit(ns+"/"+name, "读取日志", err)
				})
				return
			}
			defer rc.Close()
			go func() {
				<-ctx.Done()
				rc.Close()
			}()
			scanner := bufio.NewScanner(rc)
			scanner.Buffer(make([]byte, 64*1024), 1024*1024)
			var lines []string
			dirty := false
			flush := func(finalErr error) {
				text := ""
				if len(lines) > 0 {
					text = strings.Join(lines, "\n") + "\n"
				}
				win.Update(func() {
					if ctx.Err() != nil || a.logStream.key != key || a.Client != client {
						return
					}
					a.logStream.connecting = false
					a.LogCache = PodDetailCache{Key: key, Text: text, Err: finalErr}
				})
				dirty = false
			}
			lastFlush := time.Now()
			for scanner.Scan() {
				ln := scanner.Text()
				if opts.Timestamps && ln != "" {
					_, _, ln = domain.ParseMergedLogTimestamp(ln)
				}
				lines = append(lines, ln)
				if len(lines) > maxStreamLogLines {
					lines = lines[len(lines)-maxStreamLogLines:]
				}
				dirty = true
				if time.Since(lastFlush) >= 120*time.Millisecond {
					flush(nil)
					lastFlush = time.Now()
				}
			}
			if ctx.Err() != nil {
				return
			}
			if err := scanner.Err(); err != nil && err != io.EOF {
				flush(err)
				return
			}
			if dirty || len(lines) == 0 {
				flush(nil)
			}
		}()
	}
	if a.LogCache.Key == key {
		return a.LogCache.Text, a.LogCache.Err, a.logStream.connecting
	}
	return "", nil, a.logStream.connecting
}

func (a *App) exportLogs(defaultName, content string) {
	if a.win == nil {
		return
	}
	win := a.win
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      win,
			Title:       i18n.T("导出日志"),
			DefaultPath: defaultName,
			Filters:     []mygo.FileFilter{{Name: "Log", Extensions: []string{"log", "txt"}}},
		})
		if err != nil || path == "" {
			return
		}
		writeErr := os.WriteFile(path, []byte(content), 0644)
		win.Update(func() {
			if writeErr != nil {
				a.Notice = i18n.T("导出日志失败：") + writeErr.Error()
				return
			}
			a.Notice = i18n.T("日志已导出")
		})
	}()
}

// filteredLogs 是要显示的日志行，默认最新的在前，可切换为正序（便于阅读堆栈）。
func (a *App) filteredLogs(text string) []string {
	return kit.FilterLogLines(text, a.LogSearch, a.LogLevel, a.LogChronological)
}

const AllLogContainers = "全部容器"

func (a *App) logPanel(c *ui.Context, p *kit.Palette, pod *corev1.Pod) {
	ns, podName := pod.Namespace, pod.Name
	containers := make([]string, 0, len(pod.Spec.InitContainers)+len(pod.Spec.Containers)+len(pod.Spec.EphemeralContainers))
	add := func(name string) {
		if !slices.Contains(containers, name) {
			containers = append(containers, name)
		}
	}
	for _, group := range [][]corev1.Container{pod.Spec.InitContainers, pod.Spec.Containers} {
		for _, ct := range group {
			add(ct.Name)
		}
	}
	for _, ct := range pod.Spec.EphemeralContainers {
		add(ct.Name)
	}
	options := containers
	if len(containers) > 1 {
		options = append([]string{AllLogContainers}, containers...)
	}
	if len(options) > 0 && !slices.Contains(options, a.LogContainer) {
		a.LogContainer = options[0]
		a.resetLogs()
	}
	if a.LogTail <= 0 {
		a.LogTail = 500
	}
	aggregated := a.LogContainer == AllLogContainers && len(containers) > 1
	opts := a.currentLogOpts(aggregated)
	var logText string
	var logErr error
	var logLoading bool
	switch {
	case aggregated:
		a.stopLogStream()
		logText, logErr, logLoading = a.podAllLogsOpts(ns, podName, containers, opts)
	case a.win != nil && opts.Follow && !opts.Previous:
		logText, logErr, logLoading = a.ensureLogStream(ns, podName, a.LogContainer, opts)
	default:
		a.stopLogStream()
		logText, logErr, logLoading = a.podLogsOpts(ns, podName, a.LogContainer, opts)
	}
	var lines []string
	if logErr == nil && logText != "" {
		lines = a.filteredLogs(logText)
	}
	ui.Row(c).Gap(10).Padding(10, kit.DiagnosticInset, 8, kit.DiagnosticInset).
		AlignItems(ui.Center).Shrink(0).Children(func() {
		if len(options) > 1 {
			selected := a.LogContainer
			if kit.DropDown(c, p, &selected, options, i18n.T("日志容器")).Changed() {
				a.LogContainer = selected
				a.resetLogs()
			}
		}
		kit.SearchField(c, p, &a.LogSearch, i18n.T("搜索日志"), i18n.T("搜索日志"))
		kit.Seg(c, p, &a.LogLevel, i18n.T("全部"), i18n.T("仅警告/错误")).Label(i18n.T("日志级别"))
		ui.Box(c).Grow(1).MinWidth(0)
		orderLabel := i18n.T("最新在前")
		if a.LogChronological {
			orderLabel = i18n.T("最早在前")
		}
		if kit.Btn(c, p, orderLabel).Tooltip(i18n.T("切换日志排序")).Clicked() {
			a.LogChronological = !a.LogChronological
		}
		if kit.Btn(c, p, i18n.T("复制")).Disabled(len(lines) == 0).Tooltip(i18n.T("复制当前显示的日志")).Clicked() {
			c.WriteClipboard(kit.FormatLogsForCopy(lines, aggregated))
			a.Notice = fmt.Sprintf(i18n.T("已复制 %d 行日志"), len(lines))
		}
		kit.Btn(c, p, i18n.T("导出")).Disabled(len(lines) == 0).Tooltip(i18n.T("导出当前显示的日志到文件")).OnClick(func() {
			a.exportLogs(fmt.Sprintf("%s-%s.log", ns, podName), kit.FormatLogsForCopy(lines, aggregated))
		})
	})
	ui.Row(c).Wrap().Gap(8).Padding(0, kit.DiagnosticInset, 9, kit.DiagnosticInset).
		BorderWidth(0, 0, 1, 0).BorderColor(p.Hair2).
		AlignItems(ui.Center).Shrink(0).Children(func() {
		kit.ToggleChip(c, p, i18n.T("上次容器"), a.LogPrevious, false, i18n.T("查看容器上一次终止前的日志（--previous）"), func() {
			a.LogPrevious = !a.LogPrevious
			a.resetLogs()
		})
		followLabel := i18n.T("实时跟踪")
		if !a.logFollow || a.LogPrevious {
			followLabel = i18n.T("已暂停")
		}
		kit.ToggleChip(c, p, followLabel, a.logFollow && !a.LogPrevious, a.LogPrevious, i18n.T("开启或暂停实时流式跟踪日志（Follow）"), func() {
			a.logFollow = !a.logFollow
			a.resetLogs()
		})
		selectLogOption := func(label, selected string, value *int64, options []string, values []int64) {
			if kit.DropDown(c, p, &selected, options, label).Changed() {
				if i := slices.Index(options, selected); i >= 0 {
					*value = values[i]
					a.resetLogs()
				}
			}
		}
		selectLogOption(i18n.T("日志行数"), fmt.Sprintf(i18n.T("%d 行"), a.LogTail), &a.LogTail,
			[]string{i18n.T("200 行"), i18n.T("500 行"), i18n.T("1000 行"), i18n.T("5000 行")}, []int64{200, 500, 1000, 5000})
		sinceOpts := []string{i18n.T("全部时间"), i18n.T("最近 15 分钟"), i18n.T("最近 1 小时"), i18n.T("最近 6 小时")}
		sinceVals := []int64{0, 900, 3600, 21600}
		sinceLabel := sinceOpts[max(0, slices.Index(sinceVals, a.LogSince))]
		selectLogOption(i18n.T("日志时间范围"), sinceLabel, &a.LogSince, sinceOpts, sinceVals)
		kit.ToggleChip(c, p, i18n.T("时间戳"), a.logShowTimestamps || aggregated, aggregated, i18n.T("显示服务端 RFC3339 时间戳"), func() {
			a.logShowTimestamps = !a.logShowTimestamps
			a.resetLogs()
		})
		kit.ToggleChip(c, p, i18n.T("自动换行"), a.LogWrap, false, i18n.T("切换长日志自动换行"), func() {
			a.LogWrap = !a.LogWrap
		})
		ui.Box(c).Grow(1)
		kit.Btn(c, p, i18n.T("刷新")).Tooltip(i18n.T("重新拉取日志")).OnClick(a.resetLogs)
	})

	switch {
	case logErr != nil:
		kit.PanelNote(c, p, i18n.T("读取日志失败：")+logErr.Error(), p.Signal)
		return
	case logLoading && logText == "":
		kit.PanelNote(c, p, i18n.T("正在读取日志…"), p.Mute)
		return
	case logText == "":
		kit.PanelNote(c, p, i18n.T("（无日志输出）"), p.Mute)
		return
	}
	logList(c, p, &a.logState, lines, a.LogSearch, aggregated, a.LogWrap)
}

func logList(c *ui.Context, p *kit.Palette, state *ui.ListState, lines []string, search string, aggregated, wrap bool) {
	hasTS := false
	for _, ln := range lines {
		_, body := kit.SplitLogContainer(ln, aggregated)
		if ts, _, _ := kit.ParseLogLine(body); ts != "" {
			hasTS = true
			break
		}
	}
	query := strings.TrimSpace(search)
	ui.List(c, state, len(lines), func(i int) { kit.LogLineWrap(c, p, lines[i], query, hasTS, aggregated, wrap) }).
		Grow(1).MinHeight(0).Padding(4, kit.DiagnosticInset, 16, kit.DiagnosticInset).Selectable().Children(func() {
		if len(lines) == 0 {
			ui.Text(c, i18n.T("没有符合条件的日志")).FontSize(12.5).TextColor(p.Mute).Padding(40, 0).TextAlign(ui.Center).FillWidth()
		}
	})
}

func (a *App) podLogsOpts(ns, name, container string, opts domain.LogFetchOpts) (string, error, bool) {
	client := a.Client
	return a.cachedDetail(&a.LogCache, ns, name+"#"+container+"|"+opts.CacheTag(), func(ctx context.Context) (string, error) {
		raw, err := service.ReadContainerLogs(ctx, client, ns, name, container, opts)
		if err != nil {
			return "", err
		}
		if opts.Timestamps {
			lines := strings.Split(strings.TrimRight(raw, "\n"), "\n")
			for i, ln := range lines {
				if ln == "" {
					continue
				}
				_, _, disp := domain.ParseMergedLogTimestamp(ln)
				lines[i] = disp
			}
			return strings.Join(lines, "\n") + "\n", nil
		}
		return raw, nil
	})
}

func (a *App) podAllLogsOpts(ns, name string, containers []string, opts domain.LogFetchOpts) (string, error, bool) {
	client := a.Client
	return a.cachedDetail(&a.LogCache, ns, name+"#"+AllLogContainers+"|"+opts.CacheTag(), func(ctx context.Context) (string, error) {
		return service.FetchAllContainerLogs(ctx, client, ns, name, containers, opts)
	})
}
