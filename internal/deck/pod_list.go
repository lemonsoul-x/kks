package deck

import (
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

func (a *app) filteredPods(status string) []*corev1.Pod {
	return domain.MatchPods(a.Pods, a.search, a.namespace, status)
}

func (a *app) sortedPods() []*corev1.Pod {
	pods := a.filteredPods(a.status)
	domain.SortPods(pods, a.podSort.Column, a.podSort.Descending, a.podUsageOf)
	return pods
}

func (a *app) podUsageOf(p *corev1.Pod) k8s.PodUsage {
	return a.podUsage[domain.PodKey(p)]
}

func (a *app) podStatusHint(p *corev1.Pod) string {
	st := k8s.PodStatusText(p)
	if steps := a.PodHistory[p.UID]; len(steps) > 1 && steps[len(steps)-1] == st {
		return i18n.T("最近状态：") + strings.Join(steps, " → ")
	}
	return st
}

// ============ Pod 列表页 ============

// podCols 的最小宽度收着定：1440 默认窗口下整行（含两列用量）刚好不触发横向滚动，
// 名称列靠省略号兜底，完整名字在提示与详情页。
var podCols = []kit.Column{
	{W: kit.TableMarkW},
	{Title: "名称", Sort: "name", Grow: 3, Min: 200},
	{Title: "命名空间", Sort: "ns", Grow: 1.5, Min: 100},
	{Title: "节点", Grow: 1.5, Min: 90},
	{Title: "状态", Sort: "status", Grow: 2, Min: 132},
	{Title: "就绪", W: 50},
	{Title: "重启", Sort: "restarts", W: 56, Descending: true},
	// CPU/内存是 metrics-server 的实时用量（kubectl top 口径），没采到时显示 —。
	{Title: "CPU", Sort: "cpu", W: 52, Descending: true},
	{Title: "内存", Sort: "mem", W: 58, Descending: true},
	{Title: "创建", Sort: "age", W: 72, Descending: true},
	{Title: "操作", W: 48},
}

// allNamespaces、allStatuses 是命名空间与状态筛选里「不筛」的那一项；
// app.namespace、app.status 用空串表示它们。
const allNamespaces, allStatuses = "全部命名空间", "全部状态"

func (a *app) podList(c *ui.Context, p *kit.Palette) {
	pods := a.sortedPods()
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

	sel := a.selectedPods()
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
				kit.SearchField(c, p, &a.search, i18n.T("搜索名称、命名空间"), i18n.T("搜索 Pod"))
				opts := []string{allNamespaces}
				for _, ns := range a.Namespaces {
					opts = append(opts, ns.Name)
				}
				cur := a.namespace
				if cur == "" {
					cur = allNamespaces
				}
				if kit.DropDown(c, p, &cur, opts, i18n.T("筛选命名空间")).Changed() {
					a.namespace = ""
					if cur != allNamespaces {
						a.namespace = cur
					}
				}
				cur = a.status
				if cur == "" {
					cur = allStatuses
				}
				if kit.DropDown(c, p, &cur, append([]string{allStatuses}, domain.PodStatusOptions...), i18n.T("筛选状态")).Changed() {
					a.status = ""
					if cur != allStatuses {
						a.status = cur
					}
				}
				if a.search != "" || a.namespace != "" || a.status != "" {
					kit.Btn(c, p, i18n.T("清除筛选")).OnClick(func() {
						a.search, a.resourceSearch, a.namespace, a.status = "", "", "", ""
					})
				}
			})
			a.podState.Key = func(i int) any { return [2]string{pods[i].Namespace, pods[i].Name} }
			// 重排序后列表跟着原来的滚动位置走，而不是跟着原来顶部那个 Pod 滚到新位置。
			a.podState.KeepOffset = true
			a.podState.Sort = &a.podSort
			kit.Table(c, p, &a.podState, podCols, len(pods), func(i int) { a.podRow(c, p, pods[i]) }, i18n.T("没有符合条件的 Pod"))
		})
		if useGlass && len(sel) > 0 {
			a.podFloatingBatchBar(c, p, sel)
		}
	})
}

// podRow 是 Pod 表的一行：点开是这个 Pod 的详情。
func (a *app) podRow(c *ui.Context, p *kit.Palette, pod *corev1.Pod) {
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
	if u, ok := a.podUsage[pod.Namespace+"/"+pod.Name]; ok {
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
	case a.podSelected(pod):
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
		kit.ColCell(ui.Row(c), podCols, 0).AlignItems(ui.Center).Children(func() {
			if len(a.podSel) > 0 || shell.Hovered() {
				a.podCheck(c, p, pod)
			} else {
				kit.Dot(c, color)
			}
		})
		// 中间区域只占标记列和操作列之间的剩余宽度，避免长文本撑宽整行。
		row := kit.StyleTableRow(ui.ButtonBase(c)).Grow(1).Basis(0).MinWidth(0).Padding(0).Label(pod.Name + " " + pod.Namespace)
		row.OnClick(func() { a.router.Push("/pod/" + pod.Namespace + "/" + pod.Name) }).PopoverMenu(func(m *ui.Menu) {
			a.podSelectItems(m, pod, func() {
				for _, q := range a.sortedPods() {
					a.setPodSel(q, true)
				}
			})
			a.podActionItems(m, pod)
		}, kit.PopoverMenuOptions(c, p)).Children(func() {
			kit.TableCell(c, podCols, 1, pod.Name, p.Ink).FontWeight(600)
			kit.TableCell(c, podCols, 2, pod.Namespace, p.Ink2)
			kit.TableCell(c, podCols, 3, kit.OrDash(pod.Spec.NodeName), p.Ink2)
			kit.ColCell(ui.Row(c).AlignItems(ui.Center).ClipX(), podCols, 4).Children(func() { kit.Tag(c, p, status, color).Tooltip(a.podStatusHint(pod)) })
			kit.TableCell(c, podCols, 5, fmt.Sprintf("%d/%d", ready, total), readyCol)
			kit.TableCell(c, podCols, 6, fmt.Sprint(restarts), restartCol)
			kit.TableCell(c, podCols, 7, cpu, usageCol)
			kit.TableCell(c, podCols, 8, mem, usageCol)
			kit.TableCell(c, podCols, 9, kit.HumanAge(pod.CreationTimestamp.Time), p.Mute)
		})
		kit.ColCell(ui.Row(c), podCols, 10).AlignItems(ui.Center).Gap(6).Children(func() { a.podActionMenu(c, p, pod) })
	})
}

// podCheck 是行首的复选框：纸墨风小方框，选中时青柠底加对勾。
// 自己画而不用 ui.Checkbox：选区存在 map 里拿不出稳定的 *bool。
func (a *app) podCheck(c *ui.Context, p *kit.Palette, pod *corev1.Pod) {
	on := a.podSelected(pod)
	b := ui.ButtonBase(c).Size(18, 36).Shrink(0).Center().Radius(6).
		Label(i18n.T("选中 Pod ") + pod.Namespace + "/" + pod.Name).Tooltip(i18n.T("选中"))
	if b.Hovered() {
		b.Background(p.Hair2)
	}
	if b.Clicked() {
		a.setPodSel(pod, !on)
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
func (a *app) podBatchBar(c *ui.Context, p *kit.Palette, pods []*corev1.Pod) {
	ui.Text(c, fmt.Sprintf(i18n.T("已选 %d 个 Pod"), len(pods))).FontSize(13).FontWeight(600).TextColor(p.Ink)
	ui.Box(c).Grow(1)
	for _, action := range []string{k8s.RestartPod, k8s.StopPod, k8s.DeletePod} {
		var applicable []*corev1.Pod
		reason := ""
		if a.demoMetrics() {
			reason = i18n.T("演示模式不执行集群操作")
		} else {
			for _, pod := range pods {
				if k8s.PodActionReason(pod, action) == "" {
					applicable = append(applicable, pod)
				}
			}
			if len(applicable) == 0 {
				reason = i18n.T("选中的 Pod 都不支持此操作")
			}
		}
		b := kit.Btn(c, p, fmt.Sprintf(i18n.T("%s选中"), i18n.T(action))).Disabled(reason != "" || a.refreshing || a.podAction.busy)
		if reason != "" {
			b.Tooltip(reason)
		}
		if action == k8s.DeletePod {
			b.TextColor(p.Signal)
		}
		b.OnClick(func() { a.preparePodBatch(action, applicable) })
	}
	if kit.Btn(c, p, i18n.T("取消选择")).Clicked() {
		a.podSel = nil
	}
}

// podFloatingBatchBar 是 macOS Liquid Glass 下的底部悬浮批量操作胶囊：不打断顶部筛选上下文，下方表格滚动穿透折射。
func (a *app) podFloatingBatchBar(c *ui.Context, p *kit.Palette, pods []*corev1.Pod) {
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
			for _, action := range []string{k8s.RestartPod, k8s.StopPod, k8s.DeletePod} {
				var applicable []*corev1.Pod
				reason := ""
				if a.demoMetrics() {
					reason = i18n.T("演示模式不执行集群操作")
				} else {
					for _, pod := range pods {
						if k8s.PodActionReason(pod, action) == "" {
							applicable = append(applicable, pod)
						}
					}
					if len(applicable) == 0 {
						reason = i18n.T("选中的 Pod 都不支持此操作")
					}
				}
				label := fmt.Sprintf(i18n.T("%s选中"), i18n.T(action))
				disabled := reason != "" || a.refreshing || a.podAction.busy
				// 外层浮条已是 Liquid Glass，内部按钮遵守“不叠玻璃”原则，采用清晰半透胶囊。
				b := ui.ButtonBase(c).Padding(5, 12).Radius(15).Label(label).Disabled(disabled).
					OnClick(func() { a.preparePodBatch(action, applicable) })
				col := p.Ink
				if action == k8s.DeletePod {
					col = p.Signal
					bgAlpha := float32(.12)
					if p.Dark {
						bgAlpha = .18
					}
					if b.Hovered() && !disabled {
						bgAlpha += .08
					}
					b.Background(p.Signal.Alpha(bgAlpha))
				} else {
					bgAlpha := float32(.06)
					if p.Dark {
						bgAlpha = .10
					}
					if b.Hovered() && !disabled {
						bgAlpha += .06
					}
					b.Background(p.Ink.Alpha(bgAlpha))
				}
				if disabled {
					b.Opacity(.45)
				}
				if reason != "" {
					b.Tooltip(reason)
				}
				b.Children(func() {
					ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(col).NoWrap()
				})
			}
			cancel := ui.ButtonBase(c).Padding(5, 11).Radius(15).Label(i18n.T("取消选择")).OnClick(func() { a.podSel = nil })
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
