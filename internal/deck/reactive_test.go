package deck

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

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
	requests := make(chan context.Context, 5)
	replies := make(chan logResult, 5)
	var accepted int
	visible := ui.NewSignal(true)
	tt := ui.NewTester(func() {
		ui.Show(visible, func() {
			source := observeLogs(logSnapshot{}, time.Second, func(ctx context.Context) (string, error) {
				requests <- ctx
				select {
				case r := <-replies:
					return r.text, r.err
				case <-ctx.Done():
					return "", ctx.Err()
				}
			}, func(logResult) { accepted++ })
			ui.Text(func() string { return source.Get().text })
			ui.Text(func() string { return source.Get().message })
		})
	}, 500, 300)
	defer tt.Close()
	next := func() context.Context {
		t.Helper()
		select {
		case ctx := <-requests:
			return ctx
		case <-time.After(2 * time.Second):
			t.Fatal("未收到刷新请求")
			return nil
		}
	}
	for i, r := range []logResult{{text: "first"}, {err: errors.New("offline")}, {text: "recovered"}} {
		next()
		replies <- r
		deadline := time.Now().Add(2 * time.Second)
		for accepted <= i && time.Now().Before(deadline) {
			tt.Frame()
			time.Sleep(time.Millisecond)
		}
		if accepted != i+1 {
			t.Fatal("日志刷新未完成")
		}
		if i == 1 && (!tt.HasText("first") || !tt.HasText("offline")) {
			t.Fatal("失败应保留原有日志和错误提示")
		}
		if i == 2 && (!tt.HasText("recovered") || tt.HasText("offline")) {
			t.Fatal("恢复后应清除错误")
		}
		tt.Advance(time.Second)
	}
	pending := next()
	visible.Set(false)
	tt.Frame()
	select {
	case <-pending.Done():
	case <-time.After(time.Second):
		t.Fatal("离开页签后未取消进行中的请求")
	}
	tt.Advance(2 * time.Second)
	if len(requests) != 0 || accepted != 3 {
		t.Fatal("卸载后收到过期数据或继续轮询")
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
