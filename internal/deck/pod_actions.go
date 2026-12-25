package deck

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	corev1 "k8s.io/api/core/v1"

	"kks/internal/i18n"
	"kks/internal/k8s"
)

type podActionState struct {
	busy, confirm      bool
	action, title, key string
	plan               k8s.PodAction
	// batch 非空时这是批量操作：一次确认，逐个执行列表里的 Pod。
	batch []*corev1.Pod
}

// ============ 选区 ============

// podKey 是选区里标识一个 Pod 的键。
func podKey(pod *corev1.Pod) string { return pod.Namespace + "/" + pod.Name }

func (a *app) podSelected(pod *corev1.Pod) bool {
	_, ok := a.podSel[podKey(pod)]
	return ok
}

// setPodSel 打开或关闭一个 Pod 的选中，不惊动其余选区。
func (a *app) setPodSel(pod *corev1.Pod, on bool) {
	if a.podSel == nil {
		a.podSel = make(map[string]struct{})
	}
	if on {
		a.podSel[podKey(pod)] = struct{}{}
	} else {
		delete(a.podSel, podKey(pod))
	}
}

// selectedPods 返回仍然存在的选中 Pod，并顺手清掉已消失的键。
func (a *app) selectedPods() []*corev1.Pod {
	var out []*corev1.Pod
	for i := range a.pods {
		if _, ok := a.podSel[podKey(&a.pods[i])]; ok {
			out = append(out, &a.pods[i])
		}
	}
	for k := range a.podSel {
		found := false
		for i := range a.pods {
			if podKey(&a.pods[i]) == k {
				found = true
				break
			}
		}
		if !found {
			delete(a.podSel, k)
		}
	}
	return out
}

// ============ 菜单 ============

// menuMarks 是右键菜单的构建钩子：标记菜单挂在这个 Pod 上（行据此保持高亮），
// 供 podRow 判断「右键菜单正开着、挂的是我」。
func (a *app) menuMarks(pod *corev1.Pod) {
	a.menuSeen, a.menuPod = true, podKey(pod)
}

// podSelectItems 是菜单里的选区部分：选中/取消选中、全选，随后的操作项接在后面。
// selectAll 选上本页可见的全部（列表页是全部 Pod，需要关注页只是其中的问题 Pod）。
func (a *app) podSelectItems(m *ui.Menu, pod *corev1.Pod, selectAll func()) {
	a.menuMarks(pod)
	if a.podSelected(pod) {
		if m.Item(i18n.T("取消选中")).Chosen() {
			a.setPodSel(pod, false)
		}
	} else if m.Item(i18n.T("选中 Pod")).Chosen() {
		a.setPodSel(pod, true)
	}
	if m.Item(i18n.T("全选")).Chosen() {
		selectAll()
	}
	m.Separator()
}

// podActionItems 把这个 Pod 的三个操作加进菜单，⋯菜单与右键菜单共用。
func (a *app) podActionItems(m *ui.Menu, pod *corev1.Pod) {
	for _, action := range []string{k8s.RestartPod, k8s.StopPod, k8s.DeletePod} {
		reason := k8s.PodActionReason(pod, action)
		if a.demoMetrics() {
			reason = i18n.T("演示模式不执行集群操作")
		}
		// 菜单项带上「Pod」后缀：比表头「重启」等列名更明确，也避免无歧义性问题。
		item := m.Item(i18n.T(action) + " Pod").Disabled(reason != "" || a.refreshing || a.podAction.busy)
		if reason != "" {
			item.Tooltip(reason)
		}
		if action == k8s.DeletePod {
			item.Danger()
		}
		if item.Chosen() {
			a.preparePodAction(pod, action)
		}
	}
}

// podMenuOptions 是右键菜单的样式：只统一高亮色，不做展开动画——
// 右键菜单出现在指针下方，半透明面板淡入会先遮住行 hover 再出现，看着像行在闪。
func podMenuOptions(p *pal) ui.PopoverMenuOptions {
	return ui.PopoverMenuOptions{Item: menuItemStyle(p)}
}

// menuItemStyle 把菜单项的高亮换成侧边栏选中色（p.active）配墨色文字，
// 取代主题默认的青柠底配深色字：全应用「选中」一个色。
func menuItemStyle(p *pal) func(item ui.Element) {
	return func(item ui.Element) {
		if item.Highlighted() {
			item.Background(p.active).TextColor(p.ink)
		}
	}
}

// podActionMenu 是列表行里的「⋯」操作菜单：一个幽灵图标按钮，弹出选区与重启/停止/删除。
// 列表页保持安静（无描边盒子、删除的红色只出现在菜单里）；详情页仍用完整的 podActions。
func (a *app) podActionMenu(c *ui.Context, p *pal, pod *corev1.Pod) {
	more := iconBtn(c, p, i18n.T("操作 Pod ")+pod.Namespace+"/"+pod.Name, func(col ui.Color) {
		ui.Text(c, "⋯").FontSize(18).TextColor(col)
	})
	more.PopoverMenuButton(func(m *ui.Menu) {
		a.podSelectItems(m, pod, func() {
			for _, q := range a.sortedPods() {
				a.setPodSel(q, true)
			}
		})
		a.podActionItems(m, pod)
	}, ui.PopoverMenuButtonOptions{Panel: menuPanelMotion, Item: menuItemStyle(p)})
}

// menuPanelMotion 是弹出菜单面板的展开动画：每次打开从「⋯」按钮的挂点
// 淡入并放大到位。AnimateTo 首次调用直接落在目标值，所以每次打开的首帧
// 先用 ui.Local 探测并把进度 Jump 回 0，再向 1 动画。
func menuPanelMotion(panel ui.Element) {
	first := ui.Local(panel, "首帧", func() bool { return true })
	if *first {
		panel.Jump("展开", 0)
		*first = false
	}
	progress := panel.AnimateTo("展开", 1, ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.EaseOut})
	// 圆角与列表容器一致（表格是 Radius(11)，默认弹层是主题 6+2）。
	panel.Radius(11)
	if progress < 1 {
		s := .94 + .06*progress
		panel.AttachedOrigin().Opacity(progress).Scale(s, s)
	}
}

// podActions 是详情页头的三个操作按钮。
func (a *app) podActions(c *ui.Context, p *pal, pod *corev1.Pod) {
	for _, action := range []string{k8s.RestartPod, k8s.StopPod, k8s.DeletePod} {
		reason := k8s.PodActionReason(pod, action)
		if a.demoMetrics() {
			reason = i18n.T("演示模式不执行集群操作")
		}
		b := btn(c, p, i18n.T(action)).Label(i18n.T(action) + " Pod " + pod.Namespace + "/" + pod.Name).Disabled(reason != "" || a.refreshing || a.podAction.busy)
		if reason != "" {
			b.Tooltip(reason)
		}
		if action == k8s.DeletePod {
			b.TextColor(p.signal)
			if p.dark {
				b.Background(p.card.Mix(p.signal, .12)).BorderColor(p.signal.Alpha(.28))
				if b.Hovered() {
					b.Background(p.card.Mix(p.signal, .20)).BorderColor(p.signal.Alpha(.55))
				}
			}
		}
		b.OnClick(func() { a.preparePodAction(pod, action) })
	}
}

func (a *app) preparePodAction(pod *corev1.Pod, action string) {
	client, path := a.client, a.router.Path()
	show := func(plan k8s.PodAction, err error) {
		if a.client != client {
			return
		}
		a.podAction = podActionState{}
		if a.router.Path() != path {
			return
		}
		if err != nil {
			a.desktop("/pods", "Pod "+i18n.T(action)+i18n.T("检查失败"), levelWarning)
			a.notice = err.Error()
			return
		}
		title := fmt.Sprintf("%s Pod · %s", i18n.T(action), client.Config().Name)
		plan.Message = pod.Namespace + "/" + pod.Name + "\n" + plan.Message
		a.podAction = podActionState{confirm: true, action: action, title: title, plan: plan, key: podKey(pod)}
	}
	// 只有停止需要先查询所属工作负载的副本数。
	if action != k8s.StopPod {
		show(k8s.PreparePodAction(context.Background(), client, pod, action))
		return
	}
	a.podAction = podActionState{busy: true}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		plan, err := k8s.PreparePodAction(ctx, client, pod, action)
		a.runAfter(func() { show(plan, err) })
	}()
}

// preparePodBatch 打开批量操作的确认：一次确认，随后逐个执行。
func (a *app) preparePodBatch(action string, pods []*corev1.Pod) {
	hint := map[string]string{
		k8s.RestartPod: i18n.T("将驱逐这些 Pod，由控制器补建实例。服务可能短暂中断，未持久化的数据会丢失。"),
		k8s.StopPod:    i18n.T("将把这些 Pod 所属的单副本工作负载缩容到 0，整个工作负载停止。恢复时需重新扩容。"),
		k8s.DeletePod:  i18n.T("将正常终止并删除这些 Pod。未持久化的数据会丢失，控制器可能自动补建实例。"),
	}[action]
	var names []string
	for i, pod := range pods {
		if i == 8 {
			names = append(names, fmt.Sprintf(i18n.T("…等 %d 个"), len(pods)))
			break
		}
		names = append(names, pod.Namespace+"/"+pod.Name)
	}
	a.podAction = podActionState{
		confirm: true, action: action, batch: pods,
		title: fmt.Sprintf(i18n.T("%s %d 个 Pod · %s"), i18n.T(action), len(pods), a.client.Config().Name),
		plan:  k8s.PodAction{Message: strings.Join(names, "\n") + "\n\n" + hint},
	}
}

// runPodBatch 在后台逐个执行批量操作，完成后汇报成功/跳过/失败数并清空选区。
func (a *app) runPodBatch() {
	state := &a.podAction
	client, action, pods := a.client, state.action, state.batch
	state.busy = true
	go func() {
		done, skip, fail := 0, 0, 0
		var firstErr string
		results := map[string]error{}
		for _, pod := range pods {
			if k8s.PodActionReason(pod, action) != "" {
				skip++
				continue
			}
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			plan, err := k8s.PreparePodAction(ctx, client, pod, action)
			if err == nil {
				if err = plan.Run(ctx); err == nil {
					done++
				}
			}
			if err != nil {
				fail++
				if firstErr == "" {
					firstErr = err.Error()
				}
			}
			results[podKey(pod)] = err
			cancel()
		}
		a.runAfter(func() {
			if a.client != client {
				return
			}
			a.podAction = podActionState{}
			for key, err := range results {
				a.recordAudit(key, action, err)
			}
			a.podSel = nil
			notice := fmt.Sprintf(i18n.T("%s %d 个 Pod 请求已提交"), i18n.T(action), done)
			if skip > 0 {
				notice += fmt.Sprintf(i18n.T("，跳过 %d 个"), skip)
			}
			if fail > 0 {
				notice += fmt.Sprintf(i18n.T("，%d 个失败：%s"), fail, firstErr)
			}
			a.notice = notice
			batchLevel := levelInfo
			if fail > 0 {
				batchLevel = levelCritical
			}
			a.desktop("/pods", i18n.T("批量")+notice, batchLevel)
			a.refreshResources(false)
		})
	}()
}

func (a *app) confirmPodAction(c *ui.Context) {
	state := &a.podAction
	if !state.confirm {
		return
	}
	// 批量确认的按钮带上数量，和表头等列名区分开。
	label := i18n.T(state.action)
	if state.batch != nil {
		label = fmt.Sprintf(i18n.T("%s %d 个"), label, len(state.batch))
	}
	if ui.AlertDialogWith(c, &state.confirm, state.title, state.plan.Message,
		ui.AlertButton{Label: i18n.T("取消")}, ui.AlertButton{Label: label, Destructive: true}) != 1 {
		return
	}
	if state.batch != nil {
		a.runPodBatch()
		return
	}
	key := state.key
	client, run, action, path := a.client, state.plan.Run, state.action, a.router.Path()
	state.busy = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		err := run(ctx)
		a.runAfter(func() {
			if a.client != client {
				return
			}
			a.podAction = podActionState{}
			a.recordAudit(key, action, err)
			if err != nil {
				a.desktop("/pods", fmt.Sprintf(i18n.T("Pod %s失败"), i18n.T(action)), levelCritical)
				a.notice = i18n.T(action) + i18n.T("失败：") + err.Error()
				return
			}
			if a.router.Path() == path {
				a.openPage("/pods")
			}
			a.notice = i18n.T(action) + i18n.T("请求已提交")
			a.desktop("/pods", "Pod "+a.notice, levelInfo)
			a.refreshResources(false)
		})
	}()
}
