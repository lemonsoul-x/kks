package deck

import (
	"cmp"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"

	corev1 "k8s.io/api/core/v1"

	"kks/internal/domain"
	"kks/internal/i18n"
	"kks/internal/k8s"
	"kks/internal/ui/kit"
	"kks/internal/ui/pages"
)

func (a *App) FilteredPods(status string) []*corev1.Pod {
	return domain.MatchPods(a.Pods, a.Search, a.Namespace, status)
}

func (a *App) SortedPods() []*corev1.Pod {
	pods := a.FilteredPods(a.Status)
	domain.SortPods(pods, a.PodSort.Column, a.PodSort.Descending, a.PodUsageOf)
	return pods
}

func (a *App) PodUsageOf(p *corev1.Pod) k8s.PodUsage {
	return a.PodUsage[domain.PodKey(p)]
}

func (a *App) podStatusHint(p *corev1.Pod) string {
	st := k8s.PodStatusText(p)
	if steps := a.PodHistory[p.UID]; len(steps) > 1 && steps[len(steps)-1] == st {
		return i18n.T("最近状态：") + strings.Join(steps, " → ")
	}
	return st
}

// ============ Pod 列表页 ============

// podCols 的最小宽度收着定：1440 默认窗口下整行（含两列用量）刚好不触发横向滚动；
// 状态与数值列定宽防宽屏拉空，同时留足常见长状态胶囊（如 CrashLoopBackOff）与英文表头宽度，
// 命名空间与节点温和弹性并设上限，多余宽度优先让给 Pod 名称。
var PodCols = []kit.Column{
	{W: kit.TableMarkW},
	{Title: "名称", Sort: "name", Grow: 2.8, Min: 184},
	{Title: "命名空间", Sort: "ns", Grow: 1, Min: 92, Max: 136},
	{Title: "节点", Grow: 1.1, Min: 92, Max: 164},
	{Title: "状态", Sort: "status", W: 136},
	{Title: "就绪", W: 48},
	{Title: "重启", Sort: "restarts", W: 58, Descending: true},
	// CPU/内存是 metrics-server 的实时用量（kubectl top 口径），没采到时显示 —。
	{Title: "CPU", Sort: "cpu", W: 54, Descending: true},
	{Title: "内存", Sort: "mem", W: 62, Descending: true},
	{Title: "创建", Sort: "age", W: 68, Descending: true},
	{Title: "操作", W: 48},
}

// allNamespaces、allStatuses 是命名空间与状态筛选里「不筛」的那一项；
// app.namespace、app.status 用空串表示它们。
const AllNamespaces, allStatuses = "全部命名空间", "全部状态"

func (a *App) namespaceOptions() []string {
	opts := []string{AllNamespaces}
	for _, ns := range a.Namespaces {
		opts = append(opts, ns.Name)
	}
	return opts
}

// 下拉框首项表示不限，查询条件用空字符串表示。
func filterSelect(c *ui.Context, p *kit.Palette, value *string, opts []string, label string) bool {
	cur := cmp.Or(*value, opts[0])
	if !kit.DropDown(c, p, &cur, opts, label).Changed() {
		return false
	}
	if cur == opts[0] {
		cur = ""
	}
	*value = cur
	return true
}

func (a *App) podList(c *ui.Context, p *kit.Palette) {
	pods := a.SortedPods()
	problems := 0
	for _, pod := range pods {
		if domain.PodProblem(*pod) {
			problems++
		}
	}
	sub := fmt.Sprintf(i18n.T("%d 个"), len(pods))
	if problems > 0 {
		sub += fmt.Sprintf(i18n.T(" · %d 个需要关注"), problems)
	}

	sel := a.SelectedPods()
	useGlass := kit.UseGlass(c)

	ui.Box(c).Fill().Children(func() {
		ui.Column(c).Fill().Children(func() {
			kit.PageHead(c, p, i18n.T("资源"), "Pod", sub, nil)
			// 查询栏：非玻璃态下选中 Pod 时原位切换为批量操作条；玻璃态下保留筛选上下文，由底部悬浮玻璃胶囊承接批量操作。
			ui.Row(c).Gap(kit.TableGap).Padding(6, kit.PageListInset, 12, kit.PageListInset).AlignItems(ui.End).Children(func() {
				if !useGlass && len(sel) > 0 {
					a.podBatchBar(c, p, sel)
					return
				}
				kit.SearchField(c, p, &a.Search, i18n.T("搜索名称、命名空间"), i18n.T("搜索 Pod"))
				filterSelect(c, p, &a.Namespace, a.namespaceOptions(), i18n.T("筛选命名空间"))
				filterSelect(c, p, &a.Status, append([]string{allStatuses}, domain.PodStatusOptions...), i18n.T("筛选状态"))
				if a.Search != "" || a.Namespace != "" || a.Status != "" {
					kit.Btn(c, p, i18n.T("清除筛选")).OnClick(func() {
						a.Search, a.resourceSearch, a.Namespace, a.Status = "", "", "", ""
					})
				}
			})
			a.PodState.Key = func(i int) any { return [2]string{pods[i].Namespace, pods[i].Name} }
			// 重排序后列表跟着原来的滚动位置走，而不是跟着原来顶部那个 Pod 滚到新位置。
			a.PodState.KeepOffset = true
			a.PodState.Sort = &a.PodSort
			kit.Table(c, p, &a.PodState, PodCols, len(pods), func(i int) { a.PodRow(c, p, pods[i]) }, i18n.T("没有符合条件的 Pod"))
		})
		if useGlass && len(sel) > 0 {
			a.podFloatingBatchBar(c, p, sel)
		}
	})
}

// podRow 是 Pod 表的一行：点开是这个 Pod 的详情。
func (a *App) PodRow(c *ui.Context, p *kit.Palette, pod *corev1.Pod) {
	ready, total := domain.PodReadyCount(*pod)
	restarts := domain.PodRestarts(*pod)
	color := pages.PodStatusColor(p, *pod)
	readyCol := color
	if ready == total && color == p.Good {
		readyCol = p.Ink2
	}
	restartCol := p.Ink2
	switch {
	case restarts >= 5:
		restartCol = p.Signal
	case restarts > 0:
		restartCol = p.Warn
	}
	cpu, mem, usageCol := "—", "—", p.Mute
	if u, ok := a.PodUsage[pod.Namespace+"/"+pod.Name]; ok {
		cpu, mem, usageCol = domain.CPUText(u.Cores), domain.MemText(u.MemBytes), p.Ink2
	}
	shell := kit.RowShell(c)
	// 状态文字立即更新，行底色短暂淡出，不改变高度和位置。
	status := k8s.PodStatusText(pod)
	previous := ui.Local(shell, "上次状态", func() string { return "" })
	if *previous != status {
		if *previous != "" || (!pod.CreationTimestamp.IsZero() && time.Since(pod.CreationTimestamp.Time) < 3*time.Second) {
			shell.Jump("状态提醒", 1)
		}
		*previous = status
	}
	flash := shell.AnimateTo("状态提醒", 0, ui.Animation{Duration: 1200 * time.Millisecond, Ease: ui.EaseOut})
	// 右键菜单挂着的行保持高亮（菜单打开会拿走 hover），选中行铺选中色。
	switch {
	case a.PodSelected(pod):
		shell.Background(p.Selected)
	case a.menuShown && a.menuPod == domain.PodKey(pod):
		shell.Background(p.Hover)
	case shell.Hovered():
		shell.Background(p.Hover)
	case flash > 0:
		shell.Background(p.Card.Mix(color, .105*flash))
	}
	shell.Children(func() {
		// 标记列放在可点击的行外：平时是状态点，悬停行或进入多选后换成复选框，兼顾整洁与可发现性。
		kit.ColCell(ui.Row(c), PodCols, 0).AlignItems(ui.Center).Children(func() {
			if len(a.PodSel) > 0 || shell.Hovered() {
				a.podCheck(c, p, pod)
			} else {
				kit.Dot(c, color)
			}
		})
		// 中间区域只占标记列和操作列之间的剩余宽度，避免长文本撑宽整行。
		row := kit.StyleTableRow(ui.ButtonBase(c)).Grow(1).Basis(0).MinWidth(0).Padding(0).Label(pod.Name + " " + pod.Namespace)
		row.OnClick(func() { a.Router.Push("/pod/" + pod.Namespace + "/" + pod.Name) }).PopoverMenu(func(m *ui.Menu) {
			a.podSelectItems(m, pod, func() {
				for _, q := range a.SortedPods() {
					a.SetPodSel(q, true)
				}
			})
			a.podActionItems(m, pod)
		}, kit.PopoverMenuOptions(c, p)).Children(func() {
			kit.TableCell(c, PodCols, 1, pod.Name, p.Ink).FontWeight(600)
			kit.TableCell(c, PodCols, 2, pod.Namespace, p.Ink2)
			kit.TableCell(c, PodCols, 3, kit.OrDash(pod.Spec.NodeName), p.Ink2)
			kit.ColCell(ui.Row(c).AlignItems(ui.Center).ClipX(), PodCols, 4).Children(func() { kit.Tag(c, p, status, color).Tooltip(a.podStatusHint(pod)) })
			kit.TableCell(c, PodCols, 5, fmt.Sprintf("%d/%d", ready, total), readyCol)
			kit.TableCell(c, PodCols, 6, fmt.Sprint(restarts), restartCol)
			kit.TableCell(c, PodCols, 7, cpu, usageCol)
			kit.TableCell(c, PodCols, 8, mem, usageCol)
			kit.TableCell(c, PodCols, 9, kit.HumanAge(pod.CreationTimestamp.Time), p.Mute)
		})
		kit.ColCell(ui.Row(c), PodCols, 10).AlignItems(ui.Center).Gap(6).Children(func() { a.podActionMenu(c, p, pod) })
	})
}

// podCheck 是行首的复选框：纸墨风小方框，选中时青柠底加对勾。
// 自己画而不用 ui.Checkbox：选区存在 map 里拿不出稳定的 *bool。
func (a *App) podCheck(c *ui.Context, p *kit.Palette, pod *corev1.Pod) {
	on := a.PodSelected(pod)
	b := ui.ButtonBase(c).Size(18, 36).Shrink(0).Center().Radius(6).
		Label(i18n.T("选中 Pod ") + pod.Namespace + "/" + pod.Name).Tooltip(i18n.T("选中"))
	if b.Hovered() {
		b.Background(p.Hair2)
	}
	if b.Clicked() {
		a.SetPodSel(pod, !on)
	}
	b.Children(func() {
		box := ui.Row(c).Size(14, 14).Radius(4).Shrink(0).Center()
		if on {
			box.Background(p.Accent).Children(func() {
				ui.Text(c, "✓").FontSize(10).FontWeight(700).TextColor(p.OnAccent)
			})
		} else {
			box.Background(p.Card).Border(1, p.Mute)
		}
	})
}

// podBatchBar 选中 Pod 后替换筛选栏的批量操作条，高度一致所以切页不跳动。
func (a *App) podBatchBar(c *ui.Context, p *kit.Palette, pods []*corev1.Pod) {
	ui.Text(c, fmt.Sprintf(i18n.T("已选 %d 个 Pod"), len(pods))).FontSize(13).FontWeight(600).TextColor(p.Ink)
	ui.Box(c).Grow(1)
	a.podBatchActions(c, p, pods, false)
	if kit.Btn(c, p, i18n.T("取消选择")).Clicked() {
		a.PodSel = nil
	}
}

func (a *App) podBatchActions(c *ui.Context, p *kit.Palette, pods []*corev1.Pod, floating bool) {
	for _, action := range []string{k8s.RestartPod, k8s.StopPod, k8s.DeletePod} {
		var applicable []*corev1.Pod
		reason := ""
		for _, pod := range pods {
			if k8s.PodActionReason(pod, action) == "" {
				applicable = append(applicable, pod)
			}
		}
		if len(applicable) == 0 {
			reason = i18n.T("选中的 Pod 都不支持此操作")
		}
		label := fmt.Sprintf(i18n.T("%s选中"), i18n.T(action))
		disabled := reason != "" || a.Refreshing || a.PodAction.Busy
		var b ui.Element
		if floating {
			b = floatingBatchButton(c, p, label, action == k8s.DeletePod, disabled)
		} else {
			b = kit.Btn(c, p, label).Disabled(disabled)
			if action == k8s.DeletePod {
				b.TextColor(p.Signal)
			}
		}
		if reason != "" {
			b.Tooltip(reason)
		}
		b.OnClick(func() { a.preparePodBatch(action, applicable) })
	}
}

// 外层浮条已经使用玻璃材质，内部按钮只叠加半透明底色。
func floatingBatchButton(c *ui.Context, p *kit.Palette, label string, danger, disabled bool) ui.Element {
	b := ui.ButtonBase(c).Padding(5, 12).Radius(15).Label(label).Disabled(disabled)
	col := p.Ink
	light, dark, hover := float32(.06), float32(.10), float32(.06)
	if danger {
		col, light, dark, hover = p.Signal, .12, .18, .08
	}
	if p.Dark {
		light = dark
	}
	if disabled {
		b.Opacity(.45)
	} else if b.Hovered() {
		light += hover
	}
	return b.Background(col.Alpha(light)).Children(func() {
		ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(col).NoWrap()
	})
}

// podFloatingBatchBar 是 macOS Liquid Glass 下的底部悬浮批量操作胶囊：不打断顶部筛选上下文，下方表格滚动穿透折射。
func (a *App) podFloatingBatchBar(c *ui.Context, p *kit.Palette, pods []*corev1.Pod) {
	ui.Row(c).Absolute().Bottom(20).Left(20).Right(20).Justify(ui.Center).PassThrough().Children(func() {
		pill := ui.Row(c).AlignItems(ui.Center).Gap(8).Padding(7, 10, 7, 16).Radius(24).
			Material(glass.Glass{Tint: kit.GlassTint(p, .44, .56)}).
			Shadow(0, 10, 30, 0, ui.RGBA(0, 0, 0, .16))
		first := ui.Local(pill, "首帧", func() bool { return true })
		if *first {
			pill.Jump("浮现", 0)
			*first = false
		}
		v := pill.AnimateTo("浮现", 1, ui.Animation{Duration: 190 * time.Millisecond, Ease: ui.EaseOut})
		pill.Opacity(v).Translate(0, 10*(1-v))
		pill.Children(func() {
			kit.Dot(c, p.Accent)
			ui.Text(c, fmt.Sprintf(i18n.T("已选 %d 个 Pod"), len(pods))).FontSize(12.5).FontWeight(600).TextColor(p.Ink).NoWrap()
			ui.Box(c).Width(1).Height(16).Margin(0, 4).Background(p.Ink.Alpha(.14))
			a.podBatchActions(c, p, pods, true)
			cancel := ui.ButtonBase(c).Padding(5, 11).Radius(15).Label(i18n.T("取消选择")).OnClick(func() { a.PodSel = nil })
			cancelCol := p.Mute
			if cancel.Hovered() {
				cancel.Background(p.Ink.Alpha(.07))
				cancelCol = p.Ink
			}
			cancel.Children(func() {
				ui.Text(c, i18n.T("取消选择")).FontSize(12).FontWeight(500).TextColor(cancelCol).NoWrap()
			})
		})
	})
}
