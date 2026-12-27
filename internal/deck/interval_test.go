package deck

import (
	"kks/internal/ui/kit"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"kks/internal/service"
)

func TestIntervalSetting(t *testing.T) {
	dir := t.TempDir()
	a := newApp()
	a.restoreConfig(dir, nil)
	a.openPage("/settings")
	tt := ui.NewTester(a.view, 900, 600)
	stopped := false
	a.metricsCancel = func() { stopped = true }
	if err := tt.Click("15 秒"); err != nil {
		t.Fatal(err)
	}
	if !stopped || a.metricsCancel != nil || a.sampleInterval != 15*time.Second {
		t.Fatal("应立即停止原定时器并更新采样间隔")
	}
	b := newWindowApp()
	b.restoreConfig(dir, nil)
	if b.sampleInterval != 15*time.Second {
		t.Fatal("重启后应保留采样设置")
	}
}

func TestSidebarMotion(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, 1100, 720)
	tt.SetScale(1)
	tt.Frame()
	position := func() int {
		img := tt.Image()
		for y := 55; y < 680; y++ {
			pix := img.RGBAAt(160, y)
			if pix.R == kit.LightPal.Active.R && pix.G == kit.LightPal.Active.G && pix.B == kit.LightPal.Active.B {
				return y
			}
		}
		return -1
	}
	from := position()
	if err := tt.Click("Pod"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(110 * time.Millisecond)
	tt.Frame()
	mid := position()
	tt.Advance(time.Second)
	tt.Frame()
	to := position()
	if from < 0 || mid <= from || to <= mid {
		t.Fatalf("选中背景未移动：%d → %d → %d", from, mid, to)
	}
	a.openPage("/overview")
	tt.Frame()
	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	up := position()
	if up <= from || up >= to {
		t.Fatalf("向上切换时位置错误：%d", up)
	}
	a.openPage("/nodes")
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	nodes, _ := tt.Find("节点")
	if y := position(); y < int(nodes.Y)-1 || y > int(nodes.Y)+1 {
		t.Fatalf("连续切换后未停在节点：%d，预期 %v", y, nodes)
	}

}

func TestMixedSampleIntervals(t *testing.T) {
	a := newApp()
	a.client = &testMetricsClient{ClusterClient: a.client}
	a.metricPeriod = "最近 15 分钟"
	now := time.Now()
	a.samples = nil
	for _, age := range []time.Duration{16 * time.Minute, 10 * time.Minute, 5 * time.Minute, 30 * time.Second, 15 * time.Second, 0} {
		a.pushSample(service.UsageSample{At: now.Add(-age), CPU: .2, Mem: .3})
	}
	tt := ui.NewTester(a.view, 1100, 720)
	if !tt.HasText("已采集 5 个点") {
		t.Fatal(tt.Texts())
	}
	tt.Image()
}

func TestCollapsedSidebarTip(t *testing.T) {
	a := newApp()
	a.sidebarCollapsed = true
	tt := ui.NewTester(a.view, 1100, 720)
	tt.Frame()
	const label = "资源地图"
	r, ok := tt.Find(label)
	if !ok {
		t.Fatal("未找到导航按钮")
	}
	count := func() int {
		n := 0
		for _, s := range tt.Texts() {
			if s == label {
				n++
			}
		}
		return n
	}
	before := count()
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	if count() != before+1 {
		t.Fatalf("悬停后应立即显示提示，原有 %d，现有 %d", before, count())
	}
	tt.Move(400, 40)
	tt.Frame()
	if count() != before {
		t.Fatal("移出后提示应消失")
	}
}
