package deck

import (
	"context"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"

	"kks/internal/k8s"
)

func TestWatchDeltaMergeAndGraph(t *testing.T) {
	a := newApp()
	a.ensurePods()
	a.notifications.mode = notifyOff
	a.applyChanges(k8s.ResourceChanges{Pods: []core.Pod{}})
	top := &k8s.Topology{Selectors: map[string][]k8s.SelectorRef{"ns": {{ObjectRef: mapRef{Kind: "Service", Name: "svc", Namespace: "ns"}, Selector: labels.SelectorFromSet(labels.Set{"app": "a"})}}}}
	a.topology.data = top
	g := buildGraph(a.resources, top)
	a.topology.graph = g
	apply := func(edits k8s.Changes[core.Pod]) {
		a.applyChanges(k8s.ResourceChanges{Delta: k8s.ResourceDelta{Pods: edits}})
	}
	p := &core.Pod{ObjectMeta: meta.ObjectMeta{Name: "a", Namespace: "ns", UID: "1", Labels: map[string]string{"app": "a"}}}
	q := p.DeepCopy()
	q.Name = "b"
	q.UID = "2"
	apply(k8s.Changes[core.Pod]{"ns/b": q, "ns/a": p})
	id := mapRef{Kind: "Pod", Name: "a", Namespace: "ns"}
	svc := top.Selectors["ns"][0].ObjectRef
	if len(a.pods) != 2 || a.pods[0].Name != "a" || len(g.from[svc]) != 2 {
		t.Fatal("新增未排序或未建立关系")
	}
	prior := &g.from[svc][0]
	p = p.DeepCopy()
	p.Status.Phase = core.PodRunning
	p.ResourceVersion = "2"
	apply(k8s.Changes[core.Pod]{"ns/a": p})
	if a.topology.graph != g || &g.from[svc][0] != prior || g.pods[id].Status.Phase != core.PodRunning {
		t.Fatal("状态变更不应重建关系")
	}
	a.setPodSel(p, true)
	p = p.DeepCopy()
	p.UID = "3"
	p.Labels = nil
	p.ResourceVersion = "3"
	apply(k8s.Changes[core.Pod]{"ns/a": p})
	if a.podSelected(p) || len(g.from[svc]) != 1 || g.links[[2]mapRef{svc, id}] {
		t.Fatal("替换 Pod 后关系或选区未清理")
	}
	apply(k8s.Changes[core.Pod]{"ns/a": nil, "ns/b": nil})
	if a.pods == nil || len(a.pods) > 0 || len(g.pods) > 0 || len(g.from[svc]) > 0 {
		t.Fatal("删除未清理")
	}
}

func TestWatchDeltaRetainsList(t *testing.T) {
	a := newApp()
	a.openPage("/pods")
	tt := ui.NewTester(a.view, 1440, 900)
	defer tt.Close()
	list := a.podState.list
	p := a.pods[0].DeepCopy()
	for i := range 4 {
		p = p.DeepCopy()
		p.ResourceVersion = fmt.Sprint(i + 10)
		p.Spec.NodeName = fmt.Sprint("change-", i)
		a.applyChanges(k8s.ResourceChanges{Delta: k8s.ResourceDelta{Pods: k8s.Changes[core.Pod]{podKey(p): p}}})
		tt.Frame()
		if a.podState.list != list || !tt.HasText(p.Spec.NodeName) {
			t.Fatal("增量未生效", i)
		}
	}
}

func TestLogStreamLimitsAndOrder(t *testing.T) {
	b := logBuffer{lines: make([][]streamLine, 2)}
	for i := range 520 {
		b.add(streamLine{time.Unix(int64(i), 0), fmt.Sprint(i), 0})
	}
	b.add(streamLine{time.Unix(10, 0), "older", 1})
	if len(b.lines[0]) != 500 || b.lines[0][0].text != "20" || !strings.HasPrefix(b.text([]string{"a", "b"}, true), "b\t") {
		t.Fatal("保留行数或容器排序错误")
	}
	for range 100 {
		b.add(streamLine{time.Now(), strings.Repeat("a", maxLogLine), 0})
	}
	if b.bytes > maxLogBytes {
		t.Fatal(b.bytes)
	}
}

func TestTopologyDeltaMatchesRebuild(t *testing.T) {
	a := newApp()
	a.ensurePods()
	a.notifications.mode = notifyOff
	top := k8s.ReadTopology(t.Context(), a.client)
	m := &a.topology
	m.data = top
	m.graph = buildGraph(a.resources, top)
	m.mapLines(m.graph)
	check := func() {
		t.Helper()
		fresh := buildGraph(a.resources, top)
		if !reflect.DeepEqual(m.graph.links, fresh.links) {
			t.Fatal("增量连线与全量结果不符")
		}
		expected := m.flatten(fresh.bands(&m.mapFilter))
		if !reflect.DeepEqual(m.mapLines(m.graph), expected) {
			t.Fatal("增量分组与全量结果不符")
		}
	}
	for _, ns := range []string{"aaa", "default", "orders", "zzz"} {
		p := &core.Pod{ObjectMeta: meta.ObjectMeta{Namespace: ns, Name: "new", ResourceVersion: "1"}}
		key := podKey(p)
		patch := func(value *core.Pod) {
			a.applyChanges(k8s.ResourceChanges{Delta: k8s.ResourceDelta{Pods: k8s.Changes[core.Pod]{key: value}}})
			check()
		}
		patch(p)
		p = p.DeepCopy()
		p.Labels = map[string]string{"app": "api-gateway"}
		p.Spec.NodeName = "worker"
		p.ResourceVersion = "2"
		patch(p)
		p = p.DeepCopy()
		p.Status.Phase = core.PodFailed
		p.ResourceVersion = "3"
		patch(p)
		patch(nil)
	}
}

func TestMergeEventChanges(t *testing.T) {
	ev := func(name string, at int64) *core.Event {
		return &core.Event{ObjectMeta: meta.ObjectMeta{Name: name, Namespace: "ns"}, LastTimestamp: meta.NewTime(time.Unix(at, 0))}
	}
	rows := []core.Event{*ev("a", 30), *ev("b", 10), *ev("c", 1)}
	edits := k8s.Changes[core.Event]{"ns/a": ev("a", 3), "ns/b": nil, "ns/d": ev("d", 20)}
	got := mergeRows[core.Event, *core.Event](rows, edits, eventOrder)
	if !slices.EqualFunc(got, []core.Event{*ev("d", 20), *ev("a", 3), *ev("c", 1)}, func(x, y core.Event) bool { return x.Name == y.Name && eventTime(x) == eventTime(y) }) || rows[0].LastTimestamp.Unix() != 30 {
		t.Fatal("合并丢失顺序或修改了旧快照")
	}
}

func TestWatchDeltaFullBoundary(t *testing.T) {
	a := newApp()
	a.ensurePods()
	old := a.pods[0].DeepCopy()
	a.applyChanges(k8s.ResourceChanges{Pods: []core.Pod{*old}})
	next := old.DeepCopy()
	next.ResourceVersion = "8"
	a.applyChanges(k8s.ResourceChanges{Delta: k8s.ResourceDelta{Pods: k8s.Changes[core.Pod]{podKey(old): next}}})
	before := a.versions
	a.yamlEdit = podYAMLEditState{key: podKey(old), active: true, draft: "changed"}
	final := next.DeepCopy()
	final.ResourceVersion = "9"
	a.applyChanges(k8s.ResourceChanges{Delta: k8s.ResourceDelta{Pods: k8s.Changes[core.Pod]{podKey(old): final}}})
	stale := resources{pods: []core.Pod{*old}}
	a.mergeWatched(&stale, before)
	if stale.pods[0].ResourceVersion != "9" || !a.yamlEdit.conflict || a.yamlEdit.draft != "changed" {
		t.Fatal("较旧的全量查询覆盖了变更或丢失冲突提示")
	}
}

func TestFollowCancelDuringRead(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	reader, writer := io.Pipe()
	defer writer.Close()
	updates := make(chan streamUpdate, 4)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		followContainer(ctx, 0, "web", func(context.Context, string, k8s.PodLogsOptions) (io.ReadCloser, error) { return reader, nil }, make(chan struct{}, 1), false, updates)
	}()
	if _, err := io.WriteString(writer, "2026-01-02T03:04:05Z hello\n"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-updates:
	case <-time.After(time.Second):
		t.Fatal("流没有打开")
	}
	select {
	case u := <-updates:
		if u.line.text != "hello" {
			t.Fatal(u)
		}
	case <-time.After(time.Second):
		t.Fatal("未收到日志")
	}
	cancel()
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("取消后阻塞读取没有结束")
	}
}

func TestDeltaGraceCheckedPerPod(t *testing.T) {
	a := newApp()
	a.ensurePods()
	now := time.Now()
	a.notifications.mode = notifyAll
	a.notifications.podChecked = now.Add(-20 * time.Second)
	a.pods = []core.Pod{
		{ObjectMeta: meta.ObjectMeta{Namespace: "ns", Name: "starting", CreationTimestamp: meta.NewTime(now.Add(-40 * time.Second))}, Status: core.PodStatus{Phase: core.PodPending}},
		{ObjectMeta: meta.ObjectMeta{Namespace: "ns", Name: "other"}, Status: core.PodStatus{Phase: core.PodSucceeded}},
	}
	a.notice = ""
	update := func(i int) {
		p := a.pods[i].DeepCopy()
		a.applyChanges(k8s.ResourceChanges{Delta: k8s.ResourceDelta{Pods: k8s.Changes[core.Pod]{podKey(p): p}}})
	}
	update(1)
	if a.notice != "" {
		t.Fatal("不应对无关 Pod 发出告警")
	}
	update(0)
	if !strings.Contains(a.notice, "Pod") {
		t.Fatal("无关增量吞掉了宽限期结束后的告警")
	}
	a.notice = ""
	update(0)
	a.applyChanges(k8s.ResourceChanges{Pods: slices.Clone(a.pods)})
	if a.notice != "" {
		t.Fatal("同一个异常不应重复提示")
	}
}

func TestStreamReplayAtCursorLimit(t *testing.T) {
	var c logCursor
	var input strings.Builder
	for i := range logTail {
		fmt.Fprintf(&input, "2026-01-01T01:02:03Z text-%d\n", i)
	}
	const repeat = "2026-01-01T01:02:03Z text-499\n"
	count := 0
	read := func(text string) {
		err := c.read(t.Context(), strings.NewReader(text), func(time.Time, string) bool { count++; return true })
		if err != io.EOF {
			t.Fatal(err)
		}
	}
	read(input.String() + repeat)
	_, tail, _ := strings.Cut(input.String(), "\n")
	read(tail + repeat)
	if count != logTail+1 {
		t.Fatalf("重连重复行计数错误 %d", count)
	}
}

// 高吞吐下 500 行正文限制和指纹游标上限独立生效。
func TestStreamBurstAndLongLine(t *testing.T) {
	var c logCursor
	var input strings.Builder
	const ts = "2026-01-01T01:02:03Z "
	input.WriteString(ts + strings.Repeat("界", maxLogLine) + "\n")
	for i := range 10000 {
		fmt.Fprintf(&input, "%sline-%d\n", ts, i)
	}
	b := logBuffer{lines: make([][]streamLine, 1)}
	count := 0
	err := c.read(t.Context(), strings.NewReader(input.String()), func(at time.Time, line string) bool {
		if count == 0 && (!strings.HasSuffix(line, "…") || len(line) > maxLogLine) {
			t.Fatal("长行没有截断")
		}
		b.add(streamLine{at: at, text: line})
		count++
		return true
	})
	if err != io.EOF || count != 10001 || len(c.recent) != logTail || len(b.lines[0]) != logTail || b.lines[0][0].text != "line-9500" || b.lines[0][499].text != "line-9999" {
		t.Fatalf("日志窗口不正确，读取 %d 行，保留 %d 行，错误 %v", count, len(b.lines[0]), err)
	}
}
