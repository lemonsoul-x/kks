package pages_test

import (
	"testing"

	"github.com/egoist/mygo/ui"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"kks/internal/service"
	"kks/internal/ui/kit"
	"kks/internal/ui/pages"
)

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
