package deck

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"kks/internal/i18n"
	"kks/internal/k8s"
)

const maxStreamLogLines = 8000

type logFetchOpts struct {
	tail       int64
	since      int64
	previous   bool
	timestamps bool
	follow     bool
}

func (a *app) currentLogOpts(aggregated bool) logFetchOpts {
	tail := a.logTail
	if tail <= 0 {
		tail = 500
	}
	return logFetchOpts{
		tail:       tail,
		since:      a.logSince,
		previous:   a.logPrevious,
		timestamps: a.logShowTimestamps || aggregated,
		follow:     a.logFollow && !a.logPrevious,
	}
}

func (o logFetchOpts) cacheTag() string {
	return fmt.Sprintf("t=%d;s=%d;p=%v;ts=%v;f=%v", o.tail, o.since, o.previous, o.timestamps, o.follow)
}

func (o logFetchOpts) k8sOptions(container string, follow bool) k8s.PodLogsOptions {
	tail := o.tail
	if tail <= 0 {
		tail = 500
	}
	out := k8s.PodLogsOptions{
		Container:  container,
		TailLines:  &tail,
		Follow:     follow,
		Previous:   o.previous,
		Timestamps: o.timestamps,
	}
	if o.since > 0 {
		since := o.since
		out.SinceSeconds = &since
	}
	return out
}

type logStreamState struct {
	key        string
	cancel     context.CancelFunc
	connecting bool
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
func (a *app) ensureLogStream(ns, name, container string, opts logFetchOpts) (string, error, bool) {
	key := ns + "/" + name + "#" + container + "|" + opts.cacheTag()
	if a.logStream.key != key {
		a.stopLogStream()
		ctx, cancel := context.WithCancel(context.Background())
		a.logStream = logStreamState{key: key, cancel: cancel, connecting: true}
		a.logCache = podDetailCache{key: key}
		client, win := a.client, a.win
		go func() {
			rc, err := client.PodLogs(ctx, ns, name, opts.k8sOptions(container, true))
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				win.Update(func() {
					if a.logStream.key != key || a.client != client {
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
					if a.logStream.key != key || a.client != client {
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
				if opts.timestamps && ln != "" {
					_, _, ln = parseMergedLogTimestamp(ln)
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
