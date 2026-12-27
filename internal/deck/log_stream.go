package deck

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"hash/maphash"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"

	"kks/internal/k8s"
)

const (
	logTail       = 500
	maxLogLine    = 64 << 10
	maxLogBytes   = 4 << 20
	maxLogStreams = 6
)

type openLog func(context.Context, string, k8s.PodLogsOptions) (io.ReadCloser, error)
type streamLine struct {
	at     time.Time
	text   string
	source int
}

type streamUpdate struct {
	line   streamLine
	err    error
	status bool
}

// 游标只跳过重连后服务端重放的内容，同一纳秒的同文日志按出现次数保留。
type logCursor struct {
	at     time.Time
	seed   maphash.Seed
	recent []uint64
	head   int
}

// 只记录末尾时间戳下最近 500 条日志的指纹，不让游标持有已淘汰的大行。
func (c *logCursor) remember(at time.Time, key uint64) {
	if at.After(c.at) {
		c.at = at
		c.recent = c.recent[:0]
		c.head = 0
	}
	if !at.Equal(c.at) {
		return
	}
	if len(c.recent) < logTail {
		c.recent = append(c.recent, key)
		return
	}
	c.recent[c.head] = key
	c.head = (c.head + 1) % logTail
}

func (c *logCursor) read(ctx context.Context, r io.Reader, send func(time.Time, string) bool) error {
	reader := bufio.NewReaderSize(r, maxLogLine)
	watermark := c.at
	if c.seed == (maphash.Seed{}) {
		c.seed = maphash.MakeSeed()
	}
	skip := make(map[uint64]int, len(c.recent))
	for _, key := range c.recent {
		skip[key]++
	}
	for ctx.Err() == nil {
		raw, err := reader.ReadSlice('\n')
		text := strings.TrimSuffix(strings.TrimSuffix(string(raw), "\n"), "\r")
		if errors.Is(err, bufio.ErrBufferFull) {
			text = strings.ToValidUTF8(text, "�") + "…"
			for errors.Is(err, bufio.ErrBufferFull) {
				_, err = reader.ReadSlice('\n')
			}
		}
		if len(raw) > 0 {
			prefix, body, ok := strings.Cut(text, " ")
			at, parseErr := time.Parse(time.RFC3339Nano, prefix)
			if !ok || parseErr != nil {
				body = text
				at = time.Time{}
			} else {
				if at.Before(watermark) {
					continue
				}
				key := maphash.String(c.seed, body)
				if at.Equal(watermark) && skip[key] > 0 {
					skip[key]--
					continue
				}
				c.remember(at, key)
			}
			if !send(at, body) {
				return ctx.Err()
			}
		}
		if err != nil {
			return err
		}
	}
	return ctx.Err()
}

// 超过并发上限时轮换连接，防止长连接独占所有名额。
func followContainer(ctx context.Context, source int, name string, open openLog, slots chan struct{}, rotate bool, out chan<- streamUpdate) {
	send := func(u streamUpdate) bool {
		u.line.source = source
		select {
		case out <- u:
			return true
		case <-ctx.Done():
			return false
		}
	}
	var cursor logCursor
	delay := time.Second
	for ctx.Err() == nil {
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			return
		}
		var request context.Context
		var cancel context.CancelFunc
		if rotate {
			request, cancel = context.WithTimeout(ctx, 15*time.Second)
		} else {
			request, cancel = context.WithCancel(ctx)
		}
		tail := int64(logTail)
		opts := k8s.PodLogsOptions{Follow: true, Timestamps: true, TailLines: &tail}
		if !cursor.at.IsZero() {
			since := meta.NewTime(cursor.at.Truncate(time.Second))
			opts.SinceTime = &since
		}
		// 只限制建立连接用时，已建立的 Follow 流可以长时间空闲。
		timeout := time.AfterFunc(15*time.Second, cancel)
		rc, err := open(request, name, opts)
		timeout.Stop()
		received := false
		if err == nil {
			send(streamUpdate{status: true})
			stop := context.AfterFunc(request, func() { rc.Close() })
			err = cursor.read(request, rc, func(at time.Time, text string) bool {
				received = true
				return send(streamUpdate{line: streamLine{at: at, text: text}})
			})
			if stop() {
				rc.Close()
			}
		}
		rotating := rotate && request.Err() == context.DeadlineExceeded
		cancel()
		<-slots
		if ctx.Err() != nil {
			return
		}
		if rotating && rc != nil {
			continue
		}
		if err != nil && !errors.Is(err, io.EOF) {
			if name != "" {
				err = fmt.Errorf("%s: %w", name, err)
			}
			send(streamUpdate{status: true, err: err})
		}
		if received {
			delay = time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		delay = min(30*time.Second, delay*2)
	}
}

// 每个容器独立限流保留最近的行，所有容器合计不超过 4 MiB。
type logBuffer struct {
	lines [][]streamLine
	bytes int
}

func (b *logBuffer) drop(i int) {
	lines := b.lines[i]
	b.bytes -= len(lines[0].text) + 1
	lines[0] = streamLine{}
	b.lines[i] = lines[1:]
}

func (b *logBuffer) add(line streamLine) {
	i := line.source
	if len(b.lines[i]) >= logTail {
		b.drop(i)
	}
	b.lines[i] = append(b.lines[i], line)
	b.bytes += len(line.text) + 1
	for b.bytes > maxLogBytes {
		oldest := -1
		for j, lines := range b.lines {
			if len(lines) > 0 && (oldest < 0 || lines[0].at.Before(b.lines[oldest][0].at)) {
				oldest = j
			}
		}
		b.drop(oldest)
	}
}

func (b *logBuffer) text(names []string, all bool) string {
	var rows []streamLine
	if !all && len(b.lines) > 0 {
		rows = b.lines[0]
	}
	if all {
		for _, lines := range b.lines {
			rows = append(rows, lines...)
		}
		slices.SortStableFunc(rows, func(a, b streamLine) int { return a.at.Compare(b.at) })
	}
	var text strings.Builder
	text.Grow(b.bytes)
	for i, row := range rows {
		if i > 0 {
			text.WriteByte('\n')
		}
		if all {
			text.WriteString(names[row.source])
			text.WriteByte('\t')
			if !row.at.IsZero() && !strings.HasPrefix(row.text, "[") {
				text.WriteString(row.at.Local().Format("[15:04:05.000] "))
			}
		}
		text.WriteString(row.text)
	}
	return text.String()
}

func streamLogs(initial logSnapshot, open openLog, names []string, all bool, accept func(logResult)) *ui.Signal[logSnapshot] {
	c := ui.Current()
	state := ui.NewSignal(initial)
	ctx, cancel := context.WithCancel(context.Background())
	ui.OnCleanup(cancel)
	go func() {
		updates := make(chan streamUpdate, 64)
		slots := make(chan struct{}, maxLogStreams)
		for i, name := range names {
			go followContainer(ctx, i, name, open, slots, len(names) > maxLogStreams, updates)
		}
		buffer := logBuffer{lines: make([][]streamLine, len(names))}
		failures := make([]error, len(names))
		var timer <-chan time.Time
		for {
			select {
			case <-ctx.Done():
				return
			case u := <-updates:
				if u.status {
					failures[u.line.source] = u.err
				} else {
					buffer.add(u.line)
				}
				if timer == nil {
					timer = time.After(100 * time.Millisecond)
				}
			case <-timer:
				timer = nil
				result := logResult{text: buffer.text(names, all), err: errors.Join(failures...)}
				// 只允许一份待绘制快照，主线程忙时通过有界通道向读取端施加背压。
				done := make(chan struct{})
				c.Post(func() {
					defer close(done)
					if ctx.Err() != nil {
						return
					}
					next := nextLogSnapshot(state.Peek(), result)
					result.text = next.text
					accept(result)
					state.Set(next)
				})
				select {
				case <-done:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return state
}
