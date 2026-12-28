package deck_test

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"kks/internal/i18n"
	"kks/internal/ui/kit"

	"kks/internal/deck"
)

// TestPodListColumnLayout 验证 Pod 列表在各窗口宽度下的列对齐、状态列定宽无遮挡、
// 命名空间与节点列宽收敛以及中英文表头不溢出。
func TestPodListColumnLayout(t *testing.T) {
	// 1. 常见 Pod 状态胶囊在深浅色模式下都必须完整放进状态列且留有余量，不出现遮挡/裁切。
	statusColW := deck.PodCols[4].W
	if statusColW <= 0 || deck.PodCols[4].Grow != 0 {
		t.Fatalf("状态列应为固定宽度（不随宽屏拉宽），实际 W=%.1f Grow=%.1f", deck.PodCols[4].W, deck.PodCols[4].Grow)
	}
	commonStatuses := []string{
		"Running",
		"Pending",
		"Completed",
		"Failed",
		"Not ready",
		"OOMKilled",
		"Terminating",
		"Unschedulable",
		"ErrImagePull",
		"PodInitializing",
		"ImagePullBackOff",
		"ContainerCreating",
		"CrashLoopBackOff",
	}
	for _, dark := range []bool{false, true} {
		p := &kit.LightPal
		if dark {
			p = &kit.DarkPal
		}
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Fill().Gap(2).Children(func() {
				for _, st := range commonStatuses {
					ui.Row(c).Children(func() {
						kit.Tag(c, p, st, p.Signal)
					})
				}
			})
		}, 400, 700)
		tt.SetDark(dark)
		tt.Frame()
		for _, st := range commonStatuses {
			r, ok := tt.Find(st)
			if !ok {
				t.Fatalf("未找到状态标签 %q", st)
			}
			if r.W > statusColW-4 {
				t.Errorf("dark=%v 状态标签 %q 宽 %.1f，超出状态列安全宽度（列宽 %.1f）", dark, st, r.W, statusColW)
			}
		}
	}

	// 2. 独立表格在窄/默认/宽屏下，所有表头与数据列严格左对齐、相邻列间距均为 TableGap，
	// 且命名空间/节点在宽屏下受 Max 约束不拉空，状态列保持定宽。
	for _, width := range []int{900, 1180, 1280, 1440, 1720, 1920} {
		a := newLoadedApp()
		pods := a.SortedPods()
		var state ui.ListState
		state.Sort = &a.PodSort
		tt := ui.NewTester(func(c *ui.Context) {
			p := &kit.LightPal
			ui.Column(c).Fill().Children(func() {
				kit.Table(c, p, &state, deck.PodCols, len(pods), func(i int) {
					a.PodRow(c, p, pods[i])
				}, "empty")
			})
		}, width, 500)
		tt.Frame()

		pairs := []struct {
			col        int
			head, cell string
		}{
			{1, "名称", "api-gateway-7d9f8c5b6d-4xh2q"},
			{2, "命名空间", "kube-system"},
			{3, "节点", "node-02"},
			{4, "状态", "CrashLoopBackOff"},
			{5, "就绪", "0/1"},
			{6, "重启", "14"},
			{7, "CPU", "175m"},
			{8, "内存", "287Mi"},
			{9, "创建", "15分钟前"},
			{10, "操作", "操作 Pod default/api-gateway-7d9f8c5b6d-4xh2q"},
		}
		var prevRight float32
		for idx, pr := range pairs {
			hr, hok := tt.Find(pr.head)
			cr, cok := tt.Find(pr.cell)
			if !hok || !cok {
				t.Fatalf("width=%d 未找到列 %s（head=%v cell=%v）", width, pr.head, hok, cok)
			}
			if hr.X != cr.X {
				t.Errorf("width=%d 列 %s 表头与单元格未左对齐：head.X=%.1f cell.X=%.1f", width, pr.head, hr.X, cr.X)
			}
			// 检查可视列之间的精确列间距为 TableGap（仅在上一列完整位于视口内时校验）。
			if idx > 0 && prevRight > 0 && prevRight < float32(width-kit.PageListInset) {
				if gap := hr.X - prevRight; gap < kit.TableGap-0.5 || gap > kit.TableGap+0.5 {
					t.Errorf("width=%d 列 %s 与前一列间距异常：实际 %.1f，期望 %d", width, pr.head, gap, kit.TableGap)
				}
			}
			// 列容器宽度（状态列用表头容器宽度，操作列固定宽）
			colW := cr.W
			if pr.col == 4 {
				colW = hr.W
				if colW != statusColW {
					t.Errorf("width=%d 状态列宽应恒为 %.1f，实际 %.1f", width, statusColW, colW)
				}
				// 确保状态胶囊完整显示不被列边界裁切
				if cr.W >= colW {
					t.Errorf("width=%d CrashLoopBackOff 胶囊宽 %.1f 不应触及状态列边界 %.1f", width, cr.W, colW)
				}
			}
			if pr.col == 2 && deck.PodCols[2].Max > 0 && colW > deck.PodCols[2].Max+0.5 {
				t.Errorf("width=%d 命名空间列宽 %.1f 超出上限 %.1f", width, colW, deck.PodCols[2].Max)
			}
			if pr.col == 3 && deck.PodCols[3].Max > 0 && colW > deck.PodCols[3].Max+0.5 {
				t.Errorf("width=%d 节点列宽 %.1f 超出上限 %.1f", width, colW, deck.PodCols[3].Max)
			}
			if pr.col == 10 {
				colW = deck.PodCols[10].W
			}
			prevRight = hr.X + colW
		}
	}

	// 3. 默认 1440 窗口（含侧边栏）下无需横向滚动，最右「操作」列完整可见。
	a := newLoadedApp()
	a.Router = ui.NewRouter("/pods")
	tt1440 := ui.NewTester(a.View, 1440, 900)
	tt1440.Frame()
	act, ok := tt1440.Find("操作 Pod default/api-gateway-7d9f8c5b6d-4xh2q")
	if !ok || act.W < 30 || act.X+act.W > 1440-kit.PageListInset {
		t.Errorf("1440 默认窗口下操作列应完整可见，实际 %+v", act)
	}

	// 4. 中英文表头文字（含排序指示符）均不超过各自列宽/最小宽度。
	defer i18n.Set(i18n.Default)
	for _, lang := range []string{"zh-CN", "en"} {
		i18n.Set(lang)
		tt := ui.NewTester(func(c *ui.Context) {
			p := &kit.LightPal
			ui.Column(c).Fill().Gap(2).Children(func() {
				for _, cl := range deck.PodCols {
					if cl.Title == "" {
						continue
					}
					title := i18n.T(cl.Title)
					ui.Row(c).Gap(3).AlignItems(ui.Center).Children(func() {
						ui.Text(c, title).FontSize(12).FontWeight(600).TextColor(p.Ink2).NoWrap()
						if cl.Sort != "" {
							ui.Text(c, "↕").FontSize(10).TextColor(p.Mute).NoWrap()
						}
					})
				}
			})
		}, 400, 600)
		tt.Frame()
		for _, cl := range deck.PodCols {
			if cl.Title == "" {
				continue
			}
			title := i18n.T(cl.Title)
			r, ok := tt.Find(title)
			if !ok {
				t.Fatalf("lang=%s 未找到表头 %q", lang, title)
			}
			need := r.W
			if cl.Sort != "" {
				need += 12 // Gap(3) + 排序箭头
			}
			avail := cl.W
			if avail == 0 {
				avail = cl.Min
			}
			if need > avail {
				t.Errorf("lang=%s 表头 %q 需宽 %.1f 超出列宽 %.1f", lang, title, need, avail)
			}
		}
	}
}
