package deck

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"

	"kks/internal/k8s"
)

func TestSelectedPodsPrunesStaleKeys(t *testing.T) {
	a := newApp()
	a.ensurePods()
	a.setPodSel(&a.pods[2], true)
	a.setPodSel(&a.pods[0], true)
	a.podSel["gone/obsolete"] = struct{}{}
	a.search = "no-match"
	got := a.selectedPods()
	if len(got) != 2 || got[0] != &a.pods[0] || got[1] != &a.pods[2] || len(a.podSel) != 2 {
		t.Fatal("筛选不应影响选区，失效键应移除，顺序应与快照一致")
	}
}

func TestUsageSortTiesAndMissingMetrics(t *testing.T) {
	a := &app{podUsage: map[string]k8s.PodUsage{}}
	for i, name := range []string{"b", "a", "missing", "new", "higher"} {
		pod := core.Pod{ObjectMeta: meta.ObjectMeta{Namespace: "ns", Name: name}}
		if name == "new" {
			pod.CreationTimestamp = meta.NewTime(time.Unix(100, 0))
		}
		a.pods = append(a.pods, pod)
		if name != "missing" {
			usage := k8s.PodUsage{Cores: 0.5, MemBytes: 1 << 53}
			if name == "higher" {
				usage.Cores++
				usage.MemBytes++
			}
			a.podUsage[podKey(&a.pods[i])] = usage
		}
	}
	for _, column := range []string{"cpu", "mem"} {
		for _, desc := range []bool{true, false} {
			a.podSort = ui.SortOrder{Column: column, Descending: desc}
			want := []string{"missing", "new", "a", "b", "higher"}
			if desc {
				want[0], want[4] = want[4], want[0]
			}
			for i, pod := range a.sortedPods() {
				if pod.Name != want[i] {
					t.Fatalf("%s 降序=%v，第 %d 项为 %s，应为 %s", column, desc, i, pod.Name, want[i])
				}
			}
		}
	}
}

func TestEventSortStablePermutation(t *testing.T) {
	for _, n := range []int{0, 1, 2, 7, 500} {
		events := make([]core.Event, n)
		for i := range events {
			events[i].Name = fmt.Sprint(i)
			events[i].LastTimestamp = meta.NewTime(time.Unix(int64(i*19%31), 0))
			if i%5 == 0 {
				events[i].Series = &core.EventSeries{LastObservedTime: meta.NewMicroTime(time.Unix(50, 0))}
			}
		}
		want := slices.Clone(events)
		slices.SortStableFunc(want, func(a, b core.Event) int { return eventTime(b).Compare(eventTime(a)) })
		sortEvents(events)
		for i := range events {
			if events[i].Name != want[i].Name {
				t.Fatalf("事件数 %d，第 %d 项顺序错误", n, i)
			}
		}
	}
}

func TestVirtualPodOptions(t *testing.T) {
	a := newApp()
	a.ensurePods()
	a.pods = make([]core.Pod, 10000)
	for i := range a.pods {
		a.pods[i].Namespace = "default"
		a.pods[i].Name = fmt.Sprintf("api-%05d", i)
		a.pods[i].Status.Phase = core.PodRunning
	}
	a.openPage("/forward")
	tt := ui.NewTester(a.view, 1440, 900)
	defer tt.Close()
	tt.Advance(time.Second)
	before := tt.Stats().Made
	if err := tt.Click("选择运行中的 Pod"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if made := tt.Stats().Made - before; made >= 200 {
		t.Fatalf("弹出菜单不应挂载全部选项，新增 %d 个节点", made)
	}
	for range 20 {
		tt.Key(0, ui.KeyDown)
	}
	tt.Key(0, ui.KeyEnter)
	if a.forwards.pod != "default/api-00019" {
		t.Fatalf("键盘跨屏选择结果错误：%s", a.forwards.pod)
	}
}

func TestYAMLHighlightRuneOffsets(t *testing.T) {
	text := "标题: '中文'  # 注释\r\n脚本: |\r\n  foo: 42\r\n数量: 128Mi\r\n"
	runes := []rune(text)
	var parts []string
	for _, r := range yamlTextRanges(text, &lightPal) {
		parts = append(parts, string(runes[r.Start:r.End]))
	}
	if got := strings.Join(parts, "/"); got != "标题/: /'中文'/  # 注释/脚本/: /|/  foo: 42/数量/: /128Mi" {
		t.Fatalf("多字节文本或块标量位置错误：%q", got)
	}
}

func TestPointSeriesRollAndGrow(t *testing.T) {
	var s pointSeries
	start := time.Unix(1700000000, 0)
	for i := 0; i <= 480; i++ {
		s.add(podPoint{at: start.Add(time.Duration(i) * 15 * time.Second).UnixNano(), cpu: int64(i)})
	}
	got := s.window(start)
	if len(got) != 241 || got[0].cpu != 240 || got[240].cpu != 480 {
		t.Fatal("滚动后应保留最近一小时")
	}
	end := start.Add(2 * time.Hour)
	s.add(podPoint{at: end.Add(time.Second).UnixNano(), cpu: 900})
	// 首个样本刚过一小时已过期，最后一个样本被覆盖。
	if s.size != 240 || s.last().cpu != 900 {
		t.Fatal("短间隔应替换最后一点")
	}
	s.add(podPoint{at: end.Add(9 * time.Second).UnixNano(), cpu: 901})
	s.add(podPoint{at: end.Add(17 * time.Second).UnixNano(), cpu: 902})
	s.add(podPoint{at: end.Add(25 * time.Second).UnixNano(), cpu: 903})
	got = s.window(start)
	if len(got) != 242 || got[0].cpu != 242 || got[len(got)-1].cpu != 903 {
		t.Fatalf("环形扩容后时序错误：%d", len(got))
	}
	for i := 1; i < len(got); i++ {
		if got[i].at <= got[i-1].at {
			t.Fatal("采样点顺序错误")
		}
	}
}

type delayedManager struct {
	*k8s.MockManager
	started, release chan struct{}
	err              error
}

func (m *delayedManager) Load() (k8s.ClusterClient, error) {
	close(m.started)
	<-m.release
	if m.err != nil {
		return nil, m.err
	}
	return m.MockManager.Load()
}

func TestAsyncClusterSwitchIsolation(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, 1180, 760)
	defer tt.Close()
	start := func(name string, err error) *delayedManager {
		t.Helper()
		m := &delayedManager{k8s.NewMockManager(), make(chan struct{}), make(chan struct{}), err}
		m.SetContext(name)
		a.loadCluster(m, "", name)
		a.invalidate()
		select {
		case <-m.started:
		case <-time.After(time.Second):
			t.Fatal("连接任务没有启动")
		}
		return m
	}
	wait := func() {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for a.connecting && time.Now().Before(deadline) {
			tt.Frame()
			time.Sleep(time.Millisecond)
		}
		if a.connecting {
			t.Fatal("等待加载超时")
		}
	}
	old := start("dev-local", nil)
	tt.Frame()
	if !tt.HasText("正在加载集群资源") {
		t.Fatal("连接期间应继续绘制")
	}
	latest := start("staging-us-02", nil)
	close(latest.release)
	wait()
	close(old.release)
	tt.Advance(time.Second)
	if a.mgr != latest || a.client.Config().Name != "staging-us-02" || !a.podsLoaded {
		t.Fatal("旧连接覆盖了新连接")
	}
	failed := start("dev-local", errors.New("offline"))
	close(failed.release)
	wait()
	if a.mgr != latest || a.client.Config().Name != "staging-us-02" {
		t.Fatal("失败时应保留当前集群")
	}
}

func TestHealthPodGraceAcrossEvents(t *testing.T) {
	a := newApp()
	a.ensurePods()
	now := time.Now()
	a.pods = []core.Pod{{ObjectMeta: meta.ObjectMeta{Name: "new", Namespace: "test", CreationTimestamp: meta.NewTime(now.Add(-40 * time.Second))}, Status: core.PodStatus{Phase: core.PodPending}}}
	a.notifications.podChecked = now.Add(-20 * time.Second)
	a.notifications.mode = notifyAll
	a.notice = ""
	a.applyChanges(k8s.ResourceChanges{Events: []core.Event{}})
	if a.notice != "" {
		t.Fatal("无关批次不应提前更新 Pod 健康基准")
	}
	a.applyChanges(k8s.ResourceChanges{Pods: slices.Clone(a.pods)})
	if !strings.Contains(a.notice, "Pod") {
		t.Fatal("宽限期结束后未告警")
	}
}
