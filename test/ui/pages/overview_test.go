package pages_test

import (
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"kks/internal/service"
	"kks/internal/ui/kit"
	"kks/internal/ui/pages"
)

func regionHash(img *image.RGBA, x0, y0, w, h int) uint64 {
	var hash uint64 = 14695981039346656037
	b := img.Bounds()
	for y := max(b.Min.Y, y0); y < min(b.Max.Y, y0+h); y++ {
		for x := max(b.Min.X, x0); x < min(b.Max.X, x0+w); x++ {
			c := img.RGBAAt(x, y)
			hash ^= uint64(c.R)<<24 | uint64(c.G)<<16 | uint64(c.B)<<8 | uint64(c.A)
			hash *= 1099511628211
		}
	}
	return hash
}

// TestOverviewStandaloneRender 验证概览页可以完全脱离 internal/deck 独立渲染和交互。
func TestOverviewStandaloneRender(t *testing.T) {
	period := "最近 1 小时"
	ns := "全部命名空间"
	opened := ""
	snap := service.Snapshot{
		Nodes: []corev1.Node{{
			ObjectMeta: metav1.ObjectMeta{Name: "node-1"},
			Status:     corev1.NodeStatus{Conditions: []corev1.NodeCondition{{Type: corev1.NodeReady, Status: corev1.ConditionTrue}}},
		}},
		Pods: []corev1.Pod{{
			ObjectMeta: metav1.ObjectMeta{Name: "api-1", Namespace: "default"},
			Status:     corev1.PodStatus{Phase: corev1.PodRunning},
		}},
	}
	tt := ui.NewTester(func(c *ui.Context) {
		kit.ApplyTheme(c, &kit.LightPal)
		pages.RenderOverview(c, &kit.LightPal, pages.OverviewProps{
			Snapshot:          snap,
			AllNamespaces:     "全部命名空间",
			OverviewNamespace: &ns,
			MetricPeriod:      &period,
			Progress:          1,
			OnOpenPage:        func(route string) { opened = route },
		})
	}, 1280, 800)
	tt.Frame()
	if !tt.HasText("概览") || !tt.HasText("node-1") {
		t.Fatalf("概览页未正常渲染核心信息，实际文本：%v", tt.Texts())
	}
	if err := tt.Click("查看节点"); err != nil {
		t.Fatalf("点击节点 KPI 卡片失败：%v", err)
	}
	tt.Frame()
	if opened != "/nodes" {
		t.Fatalf("点击节点卡片应路由到 /nodes，实际 %q", opened)
	}
}

// TestOverviewIconHoverMotion 验证概览页 KPI 与最近事件图标在光标移入时产生动效，且不推移布局。
func TestOverviewIconHoverMotion(t *testing.T) {
	period := "最近 1 小时"
	ns := "全部命名空间"
	now := metav1.Now()
	snap := service.Snapshot{
		Nodes: []corev1.Node{{
			ObjectMeta: metav1.ObjectMeta{Name: "node-1"},
			Status:     corev1.NodeStatus{Conditions: []corev1.NodeCondition{{Type: corev1.NodeReady, Status: corev1.ConditionTrue}}},
		}},
		Pods: []corev1.Pod{{
			ObjectMeta: metav1.ObjectMeta{Name: "api-1", Namespace: "default"},
			Status:     corev1.PodStatus{Phase: corev1.PodRunning},
		}},
		Events: []corev1.Event{{
			ObjectMeta:     metav1.ObjectMeta{Name: "ev-1", Namespace: "default", UID: "uid-ev-1"},
			Type:           corev1.EventTypeWarning,
			Reason:         "BackOff",
			Message:        "Back-off restarting failed container",
			InvolvedObject: corev1.ObjectReference{Kind: "Pod", Name: "api-1", Namespace: "default"},
			LastTimestamp:  now,
		}},
	}
	tt := ui.NewTester(func(c *ui.Context) {
		kit.ApplyTheme(c, &kit.LightPal)
		pages.RenderOverview(c, &kit.LightPal, pages.OverviewProps{
			Snapshot:          snap,
			AllNamespaces:     "全部命名空间",
			OverviewNamespace: &ns,
			MetricPeriod:      &period,
			Progress:          1,
		})
	}, 1280, 800)
	tt.SetScale(1)
	settle := func() {
		tt.Frame()
		tt.Advance(2 * time.Second)
		tt.Frame()
	}
	settle()

	nodeCard, ok := tt.Find("查看节点")
	if !ok {
		t.Fatal("未找到节点 KPI 卡片")
	}
	podCard, ok := tt.Find("查看Pod")
	if !ok {
		t.Fatal("未找到 Pod KPI 卡片")
	}
	// 节点图标底盒位于卡片内边距 (19, 17) 附近，取含阴影范围的 52x52 区域比对渲染变化。
	iconX, iconY := int(nodeCard.X)+14, int(nodeCard.Y)+12
	restHash := regionHash(tt.Image(), iconX, iconY, 52, 52)

	// 光标移入节点卡片：应触发图标悬停动效，且不改变相邻卡片布局位置。
	tt.Move(nodeCard.X+35, nodeCard.Y+35)
	tt.Frame()
	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	midHash := regionHash(tt.Image(), iconX, iconY, 52, 52)
	settle()
	hoverHash := regionHash(tt.Image(), iconX, iconY, 52, 52)
	if midHash == restHash || hoverHash == restHash {
		t.Fatal("光标移入 KPI 卡片后图标区域未产生悬停动效变化")
	}
	if r, _ := tt.Find("查看Pod"); r != podCard {
		t.Fatalf("悬停节点卡片不应推移相邻卡片：before=%+v after=%+v", podCard, r)
	}

	// 光标移出后应恢复静止渲染。
	tt.Move(5, 5)
	settle()
	if afterHash := regionHash(tt.Image(), iconX, iconY, 52, 52); afterHash != restHash {
		t.Fatal("光标移出 KPI 卡片后图标区域未恢复初始状态")
	}

	// 最近事件行图标悬停验证。
	evRow, ok := tt.Find("BackOff api-1")
	if !ok {
		t.Fatal("未找到最近事件条目")
	}
	evX, evY := int(evRow.X)+2, int(evRow.Y)
	evRest := regionHash(tt.Image(), evX, evY, 44, 44)
	tt.Move(evRow.X+22, evRow.Y+evRow.H/2)
	settle()
	if evHover := regionHash(tt.Image(), evX, evY, 44, 44); evHover == evRest {
		t.Fatal("光标移入最近事件行后图标区域未产生悬停动效变化")
	}
	tt.Move(5, 5)
	settle()
	if evAfter := regionHash(tt.Image(), evX, evY, 44, 44); evAfter != evRest {
		t.Fatal("光标移出最近事件行后图标区域未恢复初始状态")
	}

	// 减弱动态效果下应跳过位移动效，悬停画面与完整动效存在明显区别且可正常恢复。
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settle()
	tt.Move(nodeCard.X+35, nodeCard.Y+35)
	settle()
	reducedHoverHash := regionHash(tt.Image(), iconX, iconY, 52, 52)
	if reducedHoverHash == hoverHash {
		t.Fatal("减弱动态效果开启时不应继续应用位移/旋转缩放动效")
	}
	tt.Move(5, 5)
	settle()
}

// TestOverviewChartHoverMotion 验证概览页折线图、环形图、健康状态条与节点资源条的悬停动效与复原。
func TestOverviewChartHoverMotion(t *testing.T) {
	period := "最近 1 小时"
	ns := "全部命名空间"
	base := time.Date(2026, 12, 29, 10, 0, 0, 0, time.Local)
	samples := []service.UsageSample{
		{At: base.Add(-40 * time.Minute), CPU: 0.22, Mem: 0.41},
		{At: base.Add(-20 * time.Minute), CPU: 0.48, Mem: 0.57},
		{At: base, CPU: 0.64, Mem: 0.72},
	}
	snap := service.Snapshot{
		Nodes: []corev1.Node{{
			ObjectMeta: metav1.ObjectMeta{Name: "node-1"},
			Status: corev1.NodeStatus{
				Allocatable: corev1.ResourceList{
					corev1.ResourceCPU:    resource.MustParse("4"),
					corev1.ResourceMemory: resource.MustParse("16Gi"),
				},
				Conditions: []corev1.NodeCondition{{Type: corev1.NodeReady, Status: corev1.ConditionTrue}},
			},
		}},
		Pods: []corev1.Pod{
			{
				ObjectMeta: metav1.ObjectMeta{Name: "api-1", Namespace: "default"},
				Spec: corev1.PodSpec{
					NodeName: "node-1",
					Containers: []corev1.Container{{
						Name: "app",
						Resources: corev1.ResourceRequirements{
							Requests: corev1.ResourceList{
								corev1.ResourceCPU:    resource.MustParse("1"),
								corev1.ResourceMemory: resource.MustParse("4Gi"),
							},
						},
					}},
				},
				Status: corev1.PodStatus{Phase: corev1.PodRunning},
			},
			{
				ObjectMeta: metav1.ObjectMeta{Name: "job-1", Namespace: "default"},
				Status:     corev1.PodStatus{Phase: corev1.PodPending},
			},
		},
	}
	tt := ui.NewTester(func(c *ui.Context) {
		kit.ApplyTheme(c, &kit.LightPal)
		pages.RenderOverview(c, &kit.LightPal, pages.OverviewProps{
			Snapshot:          snap,
			AllNamespaces:     "全部命名空间",
			OverviewNamespace: &ns,
			MetricPeriod:      &period,
			Samples:           samples,
			Progress:          1,
		})
	}, 1280, 800)
	tt.SetScale(1)
	settle := func() {
		tt.Frame()
		tt.Advance(2 * time.Second)
		tt.Frame()
	}
	settle()

	// 1. 折线图悬停：移入后出现十字标线与悬停数据浮层，移出后平滑消失。
	plotRect, ok := tt.Find("CPU 和内存趋势")
	if !ok {
		t.Fatal("未找到资源利用率折线图")
	}
	plotRest := regionHash(tt.Image(), int(plotRect.X), int(plotRect.Y), int(plotRect.W), int(plotRect.H))
	tt.Move(plotRect.X+plotRect.W*0.66, plotRect.Y+plotRect.H*0.5)
	settle()
	if !tt.HasText("48.0%") || !tt.HasText("57.0%") {
		t.Fatalf("悬停折线图中段应显示对应采样点数值，实际文本：%v", tt.Texts())
	}
	if regionHash(tt.Image(), int(plotRect.X), int(plotRect.Y), int(plotRect.W), int(plotRect.H)) == plotRest {
		t.Fatal("悬停折线图后画面未产生动效与高亮变化")
	}
	// 移至右侧采样点应切换数据并自动左翻浮层。
	tt.Move(plotRect.X+plotRect.W*0.98, plotRect.Y+plotRect.H*0.5)
	settle()
	if !tt.HasText("64.0%") || !tt.HasText("72.0%") {
		t.Fatalf("移动光标至末尾采样点后应更新悬停数值，实际文本：%v", tt.Texts())
	}
	// 移出折线图应隐藏浮层并恢复静止画面。
	tt.Move(5, 5)
	settle()
	if tt.HasText("64.0%") {
		t.Fatal("移出折线图后悬停浮层未消失")
	}
	if regionHash(tt.Image(), int(plotRect.X), int(plotRect.Y), int(plotRect.W), int(plotRect.H)) != plotRest {
		t.Fatal("移出折线图后未恢复静止渲染")
	}

	// 2. 集群容量环形图悬停：移入 CPU 环触发缩放与柔光，不推移内存环，移出后复原。
	cpuRingTitle, ok := tt.Find("CPU 请求")
	if !ok {
		t.Fatal("未找到 CPU 请求环形图")
	}
	memRingTitle, ok := tt.Find("内存请求")
	if !ok {
		t.Fatal("未找到内存请求环形图")
	}
	ringX, ringY := int(cpuRingTitle.X+cpuRingTitle.W/2)-75, int(cpuRingTitle.Y)-150
	ringRest := regionHash(tt.Image(), ringX, ringY, 150, 150)
	tt.Move(cpuRingTitle.X+cpuRingTitle.W/2, cpuRingTitle.Y-70)
	settle()
	ringHover := regionHash(tt.Image(), ringX, ringY, 150, 150)
	if ringHover == ringRest {
		t.Fatal("移入 CPU 环形图后未产生悬停动效变化")
	}
	if r, _ := tt.Find("内存请求"); r != memRingTitle {
		t.Fatalf("悬停 CPU 环形图不应推移相邻内存环：before=%+v after=%+v", memRingTitle, r)
	}
	tt.Move(5, 5)
	settle()
	if regionHash(tt.Image(), ringX, ringY, 150, 150) != ringRest {
		t.Fatal("移出 CPU 环形图后未恢复初始渲染")
	}

	// 3. 工作负载健康状态行悬停联动状态条，节点资源行悬停高亮进度条。
	runningRow, ok := tt.Find("Running")
	if !ok {
		t.Fatal("未找到 Running 状态行")
	}
	healthRest := regionHash(tt.Image(), int(runningRow.X)-20, int(runningRow.Y)-28, 300, 48)
	tt.Move(runningRow.X+20, runningRow.Y+runningRow.H/2)
	settle()
	if regionHash(tt.Image(), int(runningRow.X)-20, int(runningRow.Y)-28, 300, 48) == healthRest {
		t.Fatal("悬停工作负载健康状态行未触发联动高亮动效")
	}
	tt.Move(5, 5)
	settle()
	if regionHash(tt.Image(), int(runningRow.X)-20, int(runningRow.Y)-28, 300, 48) != healthRest {
		t.Fatal("移出工作负载健康状态行后未恢复初始状态")
	}

	nodeRow, ok := tt.Find("node-1")
	if !ok {
		t.Fatal("未找到节点资源行")
	}
	nodeRest := regionHash(tt.Image(), int(nodeRow.X)-10, int(nodeRow.Y)-6, 360, 26)
	tt.Move(nodeRow.X+20, nodeRow.Y+nodeRow.H/2)
	settle()
	if regionHash(tt.Image(), int(nodeRow.X)-10, int(nodeRow.Y)-6, 360, 26) == nodeRest {
		t.Fatal("悬停节点资源行未触发进度条高亮动效")
	}
	tt.Move(5, 5)
	settle()
	if regionHash(tt.Image(), int(nodeRow.X)-10, int(nodeRow.Y)-6, 360, 26) != nodeRest {
		t.Fatal("移出节点资源行后未恢复初始状态")
	}

	// 4. ReduceMotion 下环形图跳过位移动效，与完整动效存在明显区别。
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settle()
	tt.Move(cpuRingTitle.X+cpuRingTitle.W/2, cpuRingTitle.Y-70)
	settle()
	if regionHash(tt.Image(), ringX, ringY, 150, 150) == ringHover {
		t.Fatal("减弱动态效果开启时环形图不应继续应用缩放抬升动效")
	}
}
