package domain

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"kks/internal/k8s"
)

// LogFetchOpts 描述单次或流式拉取容器日志的参数。
type LogFetchOpts struct {
	Tail       int64
	Since      int64
	Previous   bool
	Timestamps bool
	Follow     bool
}

// CacheTag 返回用于区分日志缓存键的稳定签名。
func (o LogFetchOpts) CacheTag() string {
	return fmt.Sprintf("t=%d;s=%d;p=%v;ts=%v;f=%v", o.Tail, o.Since, o.Previous, o.Timestamps, o.Follow)
}

// K8sOptions 转换为 k8s.PodLogsOptions。
func (o LogFetchOpts) K8sOptions(container string, follow bool) k8s.PodLogsOptions {
	tail := o.Tail
	if tail <= 0 {
		tail = 500
	}
	out := k8s.PodLogsOptions{
		Container:  container,
		TailLines:  &tail,
		Follow:     follow,
		Previous:   o.Previous,
		Timestamps: o.Timestamps,
	}
	if o.Since > 0 {
		since := o.Since
		out.SinceSeconds = &since
	}
	return out
}

// ParseMergedLogTimestamp 提取 RFC3339Nano 或 [HH:MM:SS.mmm] 时间戳用于多路日志排序。
func ParseMergedLogTimestamp(line string) (t time.Time, hasTime bool, display string) {
	if sp := strings.IndexByte(line, ' '); sp > 18 {
		if parsed, err := time.Parse(time.RFC3339Nano, line[:sp]); err == nil {
			rest := strings.TrimSpace(line[sp+1:])
			if strings.HasPrefix(rest, "[") {
				return parsed, true, rest
			}
			return parsed, true, "[" + parsed.Local().Format("15:04:05.000") + "] " + rest
		}
	}
	s := strings.TrimLeft(line, " ")
	if strings.HasPrefix(s, "[") {
		if end := strings.IndexByte(s, ']'); end >= 9 {
			inner := s[1:end]
			for _, layout := range []string{"15:04:05.000", "15:04:05"} {
				if parsed, err := time.Parse(layout, inner); err == nil {
					return parsed, true, line
				}
			}
		}
	}
	return time.Time{}, false, line
}

// LogResult 保存一路容器或 Pod 的日志及读取错误。
type LogResult struct {
	Source, Text string
	Err          error
}

// MergeLogs 按时间归并成功的日志，同一时间保留来源顺序，全部失败时返回首个错误。
func MergeLogs(results []LogResult) (string, error) {
	type line struct {
		source, text string
		at           time.Time
		timed        bool
	}
	var lines []line
	var firstErr error
	ok := false
	for _, r := range results {
		if r.Err != nil {
			if firstErr == nil {
				firstErr = r.Err
			}
			continue
		}
		ok = true
		for raw := range strings.SplitSeq(r.Text, "\n") {
			if raw == "" {
				continue
			}
			at, timed, text := ParseMergedLogTimestamp(raw)
			lines = append(lines, line{r.Source, text, at, timed})
		}
	}
	if !ok {
		return "", firstErr
	}
	sort.SliceStable(lines, func(i, j int) bool {
		if lines[i].timed != lines[j].timed {
			return lines[i].timed
		}
		return lines[i].at.Before(lines[j].at)
	})
	var b strings.Builder
	for i, l := range lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(l.source)
		b.WriteByte('\t')
		b.WriteString(l.text)
	}
	return b.String(), nil
}

// SplitErrorLines 按行拆分错误文本并过滤空行。
func SplitErrorLines(s string) []string {
	var out []string
	for _, ln := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		if t := strings.TrimSpace(ln); t != "" {
			out = append(out, t)
		}
	}
	if len(out) == 0 && strings.TrimSpace(s) != "" {
		return []string{strings.TrimSpace(s)}
	}
	return out
}

// FirstLine 提取多行文本中的第一条非空行。
func FirstLine(s string) string {
	for _, ln := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		if t := strings.TrimSpace(ln); t != "" {
			return t
		}
	}
	return strings.TrimSpace(s)
}
