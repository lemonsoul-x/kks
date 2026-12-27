package pages

import (
	"fmt"
	"sort"
	"strconv"

	"github.com/egoist/mygo/ui"
	corev1 "k8s.io/api/core/v1"

	"kks/internal/i18n"
	"kks/internal/service"
	"kks/internal/ui/kit"
)

// ForwardProps 传入端口转发页面所需的状态与动作回调。
type ForwardProps struct {
	Pods    []corev1.Pod
	State   *service.ForwardState
	Demo    bool
	OnStart func(pod corev1.Pod)
}

// RenderForward 渲染端口转发管理页面。
func RenderForward(c *ui.Context, p *kit.Palette, props ForwardProps) {
	state := props.State
	running := map[string]*corev1.Pod{}
	var options []string
	for i := range props.Pods {
		pod := &props.Pods[i]
		if pod.Status.Phase != corev1.PodRunning || pod.DeletionTimestamp != nil {
			continue
		}
		name := pod.Namespace + "/" + pod.Name
		running[name] = pod
		options = append(options, name)
	}
	sort.Strings(options)
	if running[state.Pod] == nil {
		state.Pod = i18n.T("选择运行中的 Pod")
	}
	ui.Column(c).Fill().Children(func() {
		kit.PageHead(c, p, i18n.T("工具"), i18n.T("端口转发"), fmt.Sprintf(i18n.T("%d 个任务"), len(state.Sessions)), nil)
		ui.Scroll(c).Grow(1).MinHeight(0).Padding(0, 20, 16, 20).Gap(18).Children(func() {
			ui.Column(c).Gap(14).Padding(20).Radius(11).Background(p.Card).Children(func() {
				ui.Text(c, i18n.T("新建 TCP 转发")).FontSize(16).FontWeight(600).TextColor(p.Ink)
				ui.Row(c).AlignItems(ui.Center).Gap(12).Children(func() {
					ui.Text(c, i18n.T("目标 Pod")).FontSize(13).TextColor(p.Ink2)
					if kit.DropDown(c, p, &state.Pod, options, i18n.T("目标 Pod")).Disabled(len(options) == 0).Changed() {
						state.Remote = ""
						if pod := running[state.Pod]; pod != nil {
							for _, container := range pod.Spec.Containers {
								for _, port := range container.Ports {
									if port.Protocol == corev1.ProtocolTCP || port.Protocol == "" {
										state.Remote = strconv.Itoa(int(port.ContainerPort))
										break
									}
								}
								if state.Remote != "" {
									break
								}
							}
						}
					}
				})
				ui.Row(c).AlignItems(ui.Center).Gap(12).Children(func() {
					port := func(label string, s *string) {
						ui.Text(c, label).FontSize(13).TextColor(p.Ink2)
						kit.FilterControl(ui.TextInputBase(c, s), p).Width(88).Padding(0, 10).Label(label).Placeholder(i18n.T("端口号")).FontSize(13).TextColor(p.Ink)
					}
					port(i18n.T("本地端口"), &state.Local)
					port(i18n.T("Pod 端口"), &state.Remote)
					ui.Box(c).Grow(1)
					kit.Btn(c, p, i18n.T("开始转发")).Disabled(props.Demo || running[state.Pod] == nil).OnClick(func() {
						if props.OnStart != nil && running[state.Pod] != nil {
							props.OnStart(*running[state.Pod])
						}
					})
				})
				hint := i18n.T("仅监听 127.0.0.1，切换集群或关闭窗口时自动停止。")
				if props.Demo {
					hint = i18n.T("演示模式仅供预览，连接真实集群后可启动转发。")
				} else if len(options) == 0 {
					hint = i18n.T("当前没有运行中的 Pod。")
				}
				ui.Text(c, hint).FontSize(12).TextColor(p.Mute)
			})
			for _, f := range state.Sessions {
				ui.Row(c).Padding(15, 20).Radius(11).Background(p.Card).Gap(12).AlignItems(ui.Center).Children(func() {
					status, col := i18n.T("连接中"), p.Warn
					if f.Ready {
						status, col = i18n.T("转发中"), p.Good
					}
					kit.Dot(c, col)
					ui.Text(c, status).FontSize(12).TextColor(col)
					target := fmt.Sprintf("127.0.0.1:%d  →  %s:%d", f.Local, f.Target, f.Remote)
					kit.Clip(ui.Text(c, target).FontSize(13).TextColor(p.Ink)).Grow(1).MinWidth(0).Tooltip(target)
					kit.Btn(c, p, i18n.T("停止转发")).OnClick(f.Cancel)
				})
			}
		})
	})
}
