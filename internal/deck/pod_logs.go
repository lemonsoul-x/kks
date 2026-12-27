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

func (a *app) currentLogOpts(aggregated bool) domain.LogFetchOpts {
	tail := a.logTail
	if tail <= 0 {
		tail = 500
	}
	return domain.LogFetchOpts{
		Tail:       tail,
		Since:      a.logSince,
		Previous:   a.logPrevious,
		Timestamps: a.logShowTimestamps || aggregated,
		Follow:     a.logFollow && !a.logPrevious,
	}
}

type logStreamState struct {
	key        string
	cancel     context.CancelFunc
	connecting bool
}

func (a *app) resetLogs() {
	a.stopLogStream()
	a.logCache.clear()
}

func (a *app) stopLogStream() {
	if a.logStream.cancel != nil {
		a.logStream.cancel()
		a.logStream.cancel = nil
	}
	a.logStream.key = ""
	a.logStream.connecting = false
}

// ensureLogStream 在真集群单容器开启 Follow 时维持一条实时流式日志连接。
func (a *app) ensureLogStream(ns, name, container string, opts domain.LogFetchOpts) (string, error, bool) {
	key := ns + "/" + name + "#" + container + "|" + opts.CacheTag()
	if a.logStream.key != key {
		a.resetLogs()
		ctx, cancel := context.WithCancel(context.Background())
		a.logStream = logStreamState{key: key, cancel: cancel, connecting: true}
		a.logCache.key = key
		client, win := a.client, a.win
		go func() {
			rc, err := client.PodLogs(ctx, ns, name, opts.K8sOptions(container, true))
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				win.Update(func() {
					if ctx.Err() != nil || a.logStream.key != key || a.client != client {
						return
					}
					a.logStream.connecting = false
					a.logCache = podDetailCache{key: key, err: err}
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
					if ctx.Err() != nil || a.logStream.key != key || a.client != client {
						return
					}
					a.logStream.connecting = false
					a.logCache = podDetailCache{key: key, text: text, err: finalErr}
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
	if a.logCache.key == key {
		return a.logCache.text, a.logCache.err, a.logStream.connecting
	}
	return "", nil, a.logStream.connecting
}

func (a *app) exportLogs(defaultName, content string) {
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
				a.notice = i18n.T("导出日志失败：") + writeErr.Error()
				return
			}
			a.notice = i18n.T("日志已导出")
		})
	}()
}

// filteredLogs 是要显示的日志行，默认最新的在前，可切换为正序（便于阅读堆栈）。
func (a *app) filteredLogs(text string) []string {
	return kit.FilterLogLines(text, a.logSearch, a.logLevel, a.logChronological)
}

const allLogContainers = "全部容器"

func (a *app) logPanel(c *ui.Context, p *kit.Palette, ns, podName string) {
	var pod corev1.Pod
	for i := range a.Pods {
		if a.Pods[i].Namespace == ns && a.Pods[i].Name == podName {
			pod = a.Pods[i]
			break
		}
	}
	containers := make([]string, 0, len(pod.Spec.InitContainers)+len(pod.Spec.Containers)+len(pod.Spec.EphemeralContainers))
	for _, container := range pod.Spec.InitContainers {
		if !slices.Contains(containers, container.Name) {
			containers = append(containers, container.Name)
		}
	}
	for _, container := range pod.Spec.Containers {
		if !slices.Contains(containers, container.Name) {
			containers = append(containers, container.Name)
		}
	}
	for _, ct := range pod.Spec.EphemeralContainers {
		if !slices.Contains(containers, ct.Name) {
			containers = append(containers, ct.Name)
		}
	}
	options := containers
	if len(containers) > 1 {
		options = append([]string{allLogContainers}, containers...)
	}
	if len(options) > 0 && !slices.Contains(options, a.logContainer) {
		a.logContainer = options[0]
		a.resetLogs()
	}
	if a.logTail <= 0 {
		a.logTail = 500
	}
	aggregated := a.logContainer == allLogContainers && len(containers) > 1
	opts := a.currentLogOpts(aggregated)
	var logText string
	var logErr error
	var logLoading bool
	switch {
	case aggregated:
		a.stopLogStream()
		logText, logErr, logLoading = a.podAllLogsOpts(ns, podName, containers, opts)
	case a.win != nil && !a.demoMetrics() && opts.Follow && !opts.Previous:
		logText, logErr, logLoading = a.ensureLogStream(ns, podName, a.logContainer, opts)
	default:
		a.stopLogStream()
		logText, logErr, logLoading = a.podLogsOpts(ns, podName, a.logContainer, opts)
	}
	var lines []string
	if logErr == nil && logText != "" {
		lines = a.filteredLogs(logText)
	}
	toggleChip := func(label string, active, disabled bool, tip string, onClick func()) {
		kit.ToggleChip(c, p, label, active, disabled, tip, onClick)
	}
	ui.Row(c).Gap(10).Padding(10, kit.DiagnosticInset, 8, kit.DiagnosticInset).
		AlignItems(ui.Center).Shrink(0).Children(func() {
		if len(options) > 1 {
			selected := a.logContainer
			if kit.DropDown(c, p, &selected, options, i18n.T("日志容器")).Changed() {
				a.logContainer = selected
				a.resetLogs()
			}
		}
		kit.SearchField(c, p, &a.logSearch, i18n.T("搜索日志"), i18n.T("搜索日志"))
		kit.Seg(c, p, &a.logLevel, i18n.T("全部"), i18n.T("仅警告/错误")).Label(i18n.T("日志级别"))
		ui.Box(c).Grow(1).MinWidth(0)
		orderLabel := i18n.T("最新在前")
		if a.logChronological {
			orderLabel = i18n.T("最早在前")
		}
		if kit.Btn(c, p, orderLabel).Tooltip(i18n.T("切换日志排序")).Clicked() {
			a.logChronological = !a.logChronological
		}
		if kit.Btn(c, p, i18n.T("复制")).Disabled(len(lines) == 0).Tooltip(i18n.T("复制当前显示的日志")).Clicked() {
			c.WriteClipboard(kit.FormatLogsForCopy(lines, aggregated))
			a.notice = fmt.Sprintf(i18n.T("已复制 %d 行日志"), len(lines))
		}
		kit.Btn(c, p, i18n.T("导出")).Disabled(len(lines) == 0).Tooltip(i18n.T("导出当前显示的日志到文件")).OnClick(func() {
			a.exportLogs(fmt.Sprintf("%s-%s.log", ns, podName), kit.FormatLogsForCopy(lines, aggregated))
		})
	})
	ui.Row(c).Wrap().Gap(8).Padding(0, kit.DiagnosticInset, 9, kit.DiagnosticInset).
		BorderWidth(0, 0, 1, 0).BorderColor(p.Hair2).
		AlignItems(ui.Center).Shrink(0).Children(func() {
		toggleChip(i18n.T("上次容器"), a.logPrevious, false, i18n.T("查看容器上一次终止前的日志（--previous）"), func() {
			a.logPrevious = !a.logPrevious
			a.resetLogs()
		})
		followLabel := i18n.T("实时跟踪")
		if !a.logFollow || a.logPrevious {
			followLabel = i18n.T("已暂停")
		}
		toggleChip(followLabel, a.logFollow && !a.logPrevious, a.logPrevious, i18n.T("开启或暂停实时流式跟踪日志（Follow）"), func() {
			a.logFollow = !a.logFollow
			a.resetLogs()
		})
		tailLabel := fmt.Sprintf(i18n.T("%d 行"), a.logTail)
		tailOpts := []string{i18n.T("200 行"), i18n.T("500 行"), i18n.T("1000 行"), i18n.T("5000 行")}
		tailVals := []int64{200, 500, 1000, 5000}
		if kit.DropDown(c, p, &tailLabel, tailOpts, i18n.T("日志行数")).Changed() {
			for i, opt := range tailOpts {
				if opt == tailLabel {
					a.logTail = tailVals[i]
					a.resetLogs()
					break
				}
			}
		}
		sinceOpts := []string{i18n.T("全部时间"), i18n.T("最近 15 分钟"), i18n.T("最近 1 小时"), i18n.T("最近 6 小时")}
		sinceVals := []int64{0, 900, 3600, 21600}
		sinceLabel := sinceOpts[0]
		for i, v := range sinceVals {
			if v == a.logSince {
				sinceLabel = sinceOpts[i]
				break
			}
		}
		if kit.DropDown(c, p, &sinceLabel, sinceOpts, i18n.T("日志时间范围")).Changed() {
			for i, opt := range sinceOpts {
				if opt == sinceLabel {
					a.logSince = sinceVals[i]
					a.resetLogs()
					break
				}
			}
		}
		toggleChip(i18n.T("时间戳"), a.logShowTimestamps || aggregated, aggregated, i18n.T("显示服务端 RFC3339 时间戳"), func() {
			a.logShowTimestamps = !a.logShowTimestamps
			a.resetLogs()
		})
		toggleChip(i18n.T("自动换行"), a.logWrap, false, i18n.T("切换长日志自动换行"), func() {
			a.logWrap = !a.logWrap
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
	hasTS := false
	for _, ln := range lines {
		_, body := kit.SplitLogContainer(ln, aggregated)
		if ts, _, _ := kit.ParseLogLine(body); ts != "" {
			hasTS = true
			break
		}
	}
	query := strings.TrimSpace(a.logSearch)
	ui.List(c, &a.logState, len(lines), func(i int) { kit.LogLineWrap(c, p, lines[i], query, hasTS, aggregated, a.logWrap) }).
		Grow(1).MinHeight(0).Padding(4, kit.DiagnosticInset, 16, kit.DiagnosticInset).Selectable().Children(func() {
		if len(lines) == 0 {
			ui.Text(c, i18n.T("没有符合条件的日志")).FontSize(12.5).TextColor(p.Mute).Padding(40, 0).TextAlign(ui.Center).FillWidth()
		}
	})
}

func (a *app) podLogsOpts(ns, name, container string, opts domain.LogFetchOpts) (string, error, bool) {
	client := a.client
	return a.cachedDetail(&a.logCache, ns, name+"#"+container+"|"+opts.CacheTag(), func(ctx context.Context) (string, error) {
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

func (a *app) podAllLogsOpts(ns, name string, containers []string, opts domain.LogFetchOpts) (string, error, bool) {
	client := a.client
	return a.cachedDetail(&a.logCache, ns, name+"#"+allLogContainers+"|"+opts.CacheTag(), func(ctx context.Context) (string, error) {
		return service.FetchAllContainerLogs(ctx, client, ns, name, containers, opts)
	})
}
