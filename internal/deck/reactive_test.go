package deck

import (
	"context"
	"errors"
	"fmt"
	"io"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"weak"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	core "k8s.io/api/core/v1"

	"kks/internal/k8s"
)

func BenchmarkPodWatch(b *testing.B) {
	a := newApp()
	a.ensurePods()
	a.openPage("/pods")
	tt := ui.NewTester(a.view, 1440, 900)
	defer tt.Close()
	tt.Advance(time.Second)
	key := a.sortedPods()[0].Name
	before := tt.Stats()
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		pods := append([]core.Pod(nil), a.pods...)
		for j := range pods {
			if pods[j].Name == key {
				pods[j].ResourceVersion = strconv.Itoa(i + 100)
				pods[j].Status.Phase = []core.PodPhase{core.PodFailed, core.PodPending}[i%2]
			}
		}
		a.applyChanges(k8s.ResourceChanges{Pods: pods})

		tt.Frame()
	}
	b.StopTimer()
	b.ReportMetric(float64(tt.Stats().Made-before.Made)/float64(b.N), "nodes/op")
}

// 两批分别更新不同行。第一行仍在屏幕上，但不应阻止第一批数组被回收。
func TestWatchReleasesPreviousPodBatch(t *testing.T) {
	a := newApp()
	a.openPage("/pods")
	tt := ui.NewTester(a.view, 1440, 900)
	defer tt.Close()
	update := func(index int, node string) weak.Pointer[core.Pod] {
		t.Helper()
		pods := slices.Clone(a.pods)
		pods[index].ResourceVersion = node
		pods[index].Spec.NodeName = node
		a.applyChanges(k8s.ResourceChanges{Pods: pods})
		tt.Frame()
		return weak.Make(&pods[0])
	}
	previous := update(0, "node-first")
	update(1, "node-second")
	runtime.GC()
	runtime.GC()
	if !tt.HasText("node-first") || !tt.HasText("node-second") {
		t.Fatal("两次更新后的行都应可见")
	}
	if previous.Value() != nil {
		t.Fatal("未变化的行仍在引用上一批 Pod 数组")
	}
	runtime.KeepAlive(tt)
}

func TestWatchRetainsPodList(t *testing.T) {
	a := newApp()
	a.openPage("/pods")
	tt := ui.NewTester(a.view, 1440, 900)
	defer tt.Close()
	if err := tt.Focus("搜索 Pod"); err != nil {
		t.Fatal(err)
	}
	tt.Type("payments")
	before := a.podState.list
	pods := slices.Clone(a.pods)
	for i := range pods {
		if pods[i].Name == "payments-db-0" {
			pods[i].ResourceVersion = "42"
			pods[i].Spec.NodeName = "new-node"
		}
	}
	a.applyChanges(k8s.ResourceChanges{Pods: pods})
	tt.Frame()
	if !tt.HasText("new-node") || !tt.Focused("搜索 Pod") || before != a.podState.list {
		t.Fatal("快照更新必须替换对应行并保留搜索焦点和列表")
	}
	unchanged := tt.Stats().Made
	a.applyChanges(k8s.ResourceChanges{Pods: slices.Clone(pods)})
	tt.Frame()
	if made := tt.Stats().Made - unchanged; made != 0 {
		t.Fatalf("相同快照额外创建 %d 个节点", made)
	}
	a.recordPodUsage(map[string]k8s.PodUsage{"orders/payments-db-0": {Cores: 1.234}}, nil)
	a.metricsChanged()
	tt.Frame()
	if !tt.HasText(cpuText(1.234)) || before != a.podState.list {
		t.Fatalf("采样未更新原列表 %v", tt.Texts())
	}
	a.applyChanges(k8s.ResourceChanges{Pods: []core.Pod{}})
	tt.Frame()
	if tt.HasText("new-node") || !tt.HasText("没有符合条件的 Pod") {
		t.Fatal("删除后仍有旧行")
	}
	a.applyChanges(k8s.ResourceChanges{Pods: pods})
	tt.Frame()
	if !tt.HasText("new-node") || before != a.podState.list {
		t.Fatal("重新插入后列表异常")
	}
}

func TestLogRowsIncremental(t *testing.T) {
	for _, ascending := range []bool{true, false} {
		text := ui.NewSignal("same\nsame\nunique")
		order := ui.NewSignal(ascending)
		state := &listState{}
		tt := ui.NewTester(func() {
			lines := ui.NewMemoFunc(func() []string { return filterLogLines(text.Get(), "", 0, ascending) }, slices.Equal[[]string])
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
				logRows(&lightPal, state, lines, ui.NewSignal(""), order, false)
			})
		}, 700, 280)
		list := state.list
		count := tt.Stats().Made
		text.Set(text.Peek() + "\nsame")
		tt.Frame()
		if list != state.list || !tt.HasText("unique") || strings.Count(strings.Join(tt.Texts(), " "), "same") != 3 {
			t.Fatalf("重复日志丢失 %v", tt.Texts())
		}
		if made := tt.Stats().Made - count; made >= count {
			t.Fatalf("只追加一行不应重新创建整个列表 %d/%d", made, count)
		}
		var logs strings.Builder
		for i := range 100 {
			fmt.Fprintf(&logs, "line-%03d\n", i)
		}
		text.Set(logs.String())
		tt.Frame()
		tt.Scroll(ui.Point{X: 220, Y: 130}, 0, 540)
		tt.Frame()
		first, _ := state.Visible()
		if first == 0 {
			t.Fatal("未滚动到日志中段")
		}
		index := first + 2
		if !ascending {
			index = 99 - index
		}
		label := fmt.Sprintf("line-%03d", index)
		before, ok := tt.Find(label)
		if !ok {
			t.Fatal(label)
		}
		text.Set(logs.String() + "newest")
		tt.Frame()
		after, ok := tt.Find(label)
		if !ok || after.Y != before.Y {
			t.Fatalf("追加后阅读位置变化，正序 %v，%v → %v", ascending, before, after)
		}
		tt.Close()
	}
}

func TestAsyncLogLifecycle(t *testing.T) {
	type request struct {
		ctx  context.Context
		opts k8s.PodLogsOptions
	}
	requests := make(chan request, 4)
	replies := make(chan logResult, 4)
	visible := ui.NewSignal(true)
	var state *ui.Signal[logSnapshot]
	tt := ui.NewTester(func() {
		ui.Show(visible, func() {
			state = streamLogs(logSnapshot{}, func(ctx context.Context, _ string, opts k8s.PodLogsOptions) (io.ReadCloser, error) {
				requests <- request{ctx, opts}
				select {
				case res := <-replies:
					if res.err != nil {
						return nil, res.err
					}
					return io.NopCloser(strings.NewReader(res.text)), nil
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}, []string{"web"}, false, func(logResult) {})
			ui.Text(func() string { return state.Get().text })
			ui.Text(func() string { return state.Get().message })
		})
	}, 500, 300)
	defer tt.Close()
	next := func() request {
		t.Helper()
		select {
		case r := <-requests:
			return r
		case <-time.After(5 * time.Second):
			t.Fatal("没有收到订阅请求")
			return request{}
		}
	}
	wait := func(label string) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for !tt.HasText(label) && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
			tt.Frame()
		}
		if !tt.HasText(label) {
			t.Fatal(label, tt.Texts())
		}
	}
	first := next()
	if !first.opts.Follow || !first.opts.Timestamps || first.opts.TailLines == nil || *first.opts.TailLines != 500 {
		t.Fatal(first.opts)
	}
	const line = "2026-01-01T01:02:03.123Z first\n"
	replies <- logResult{text: line + line}
	wait("first")
	if next().opts.SinceTime == nil {
		t.Fatal("重连应传递时间游标")
	}
	replies <- logResult{err: errors.New("offline")}
	wait("offline")
	if !tt.HasText("first") {
		t.Fatal("断线时未保留原有日志")
	}
	next()
	replies <- logResult{text: line + line + line + "2026-01-01T01:02:04Z recovered\n"}
	wait("recovered")
	if strings.Count(state.Peek().text, "first") != 3 || state.Peek().message != "" {
		t.Fatal(state.Peek())
	}
	pending := next()
	visible.Set(false)
	tt.Frame()
	select {
	case <-pending.ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("切页未取消订阅")
	}
	if len(requests) != 0 {
		t.Fatal("卸载后继续重连")
	}
}

func TestMetricReorderKeepsRows(t *testing.T) {
	a := newApp()
	a.ensurePods()
	a.openPage("/pods")
	a.podSort = ui.SortOrder{Column: "cpu", Descending: true}
	first, second := &a.pods[0], &a.pods[1]
	usage := map[string]k8s.PodUsage{podKey(first): {Cores: 1}, podKey(second): {Cores: 2}}
	a.recordPodUsage(usage, nil)
	tt := ui.NewTester(a.view, 1440, 900)
	defer tt.Close()
	list := a.podState.list
	above := func(x, y string) bool {
		left, ok := tt.Find(x)
		right, found := tt.Find(y)
		return ok && found && left.Y < right.Y
	}
	if !above(second.Name, first.Name) {
		t.Fatal("初始 CPU 排序不正确")
	}
	usage[podKey(first)] = k8s.PodUsage{Cores: 3}
	a.recordPodUsage(usage, nil)
	a.metricsChanged()
	tt.Advance(time.Second)
	if !above(first.Name, second.Name) || a.podState.list != list {
		t.Fatal("CPU 排序未跟随采样，或整个表被替换")
	}
	before := tt.Stats().Made
	a.metricsChanged()
	tt.Frame()
	if tt.Stats().Made != before {
		t.Fatal("重复采样不应新增行或用量单元格")
	}
}

func TestLogPageIgnoresUnrelatedWatch(t *testing.T) {
	a := newApp()
	a.ensurePods()
	pod := a.pods[0]
	a.openPage("/pod/" + podKey(&pod))
	a.detailTab = 2
	tt := ui.NewTester(a.view, 1180, 760)
	defer tt.Close()
	if err := tt.Focus("搜索日志"); err != nil {
		t.Fatal(err)
	}
	tt.Type("WARN")
	list := a.logState.list
	if list == nil || !tt.HasText("WARN") {
		t.Fatal("没有显示过滤后的日志")
	}
	pods := slices.Clone(a.pods)
	pods[1].ResourceVersion = "new"
	a.applyChanges(k8s.ResourceChanges{Pods: pods})
	a.applyChanges(k8s.ResourceChanges{Events: []core.Event{}})
	tt.Frame()
	if list != a.logState.list || !tt.Focused("搜索日志") || !tt.HasText("WARN") {
		t.Fatal("无关资源变化打断了日志阅读")
	}
	pods = slices.Clone(pods)
	pods[0].UID = "replacement"
	a.applyChanges(k8s.ResourceChanges{Pods: pods})
	tt.Frame()
	if list == a.logState.list {
		t.Fatal("同名新 Pod 不应沿用旧日志列表")
	}
}

func TestScrollAndWindowIsolation(t *testing.T) {
	for _, tc := range []struct{ path, label string }{{"/overview", "最近事件"}, {"/pod/default/api-gateway-7d9f8c5b6d-2xq9d", "Pod IP"}} {
		t.Run(tc.label, func(t *testing.T) {
			a := newApp()
			a.openPage(tc.path)
			tt := ui.NewTester(a.view, 900, 600)
			defer tt.Close()
			tt.Advance(time.Second)
			y := func() float32 {
				t.Helper()
				r, ok := tt.Find(tc.label)
				if !ok {
					t.Fatal(tc.label)
				}
				return r.Y
			}
			start := y()
			tt.Scroll(ui.Point{X: 500, Y: 460}, 0, 250)
			tt.Frame()
			scrolled := y()
			if start-scrolled < 200 {
				t.Fatal("未滚动到测试位置")
			}
			a.applyChanges(k8s.ResourceChanges{Events: []core.Event{}})
			tt.Frame()
			if y() != scrolled {
				t.Errorf("事件更新引起滚动变化 %v → %v", scrolled, y())
			}
			a.invalidate()
			tt.Frame()
			if y() != scrolled {
				t.Errorf("页面重建引起滚动变化 %v → %v", scrolled, y())
			}
		})
	}
}
func TestResizeAndAnimationNodes(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, 1180, 760)
	defer tt.Close()
	before := tt.Stats().Made
	tt.Advance(180 * time.Millisecond)
	if n := tt.Stats().Made - before; n != 0 {
		t.Errorf("指标入场不应创建节点，新增 %d", n)
	}
	tt.Advance(time.Second)
	before = tt.Stats().Made
	tt.Resize(1181, 760)
	tt.Frame()
	if n := tt.Stats().Made - before; n != 0 {
		t.Errorf("窗口宽度改变 1pt 时新增了 %d 个节点", n)
	}
	tt.Key(ui.Cmd, ui.KeyBackslash)
	tt.Frame()
	before = tt.Stats().Made
	for range 12 {
		tt.Frame()
	}
	if n := tt.Stats().Made - before; n != 0 {
		t.Errorf("收起动画中间帧新增了 %d 个节点", n)
	}
}
