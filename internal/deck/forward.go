package deck

import (
	"context"
	"fmt"
	"sort"
	"strconv"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	corev1 "k8s.io/api/core/v1"

	"kks/internal/i18n"
	"kks/internal/k8s"
)

type forwardSession struct {
	target        string
	local, remote uint16
	cancel        context.CancelFunc
	ready         bool
}

type forwarding struct {
	pod, local, remote string
	sessions           []*forwardSession
}

func (a *app) stopForwards() {
	for _, f := range a.forwards.sessions {
		f.cancel()
	}
	a.forwards = forwarding{}
}

func parsePort(s string) uint16 {
	n, err := strconv.ParseUint(s, 10, 16)
	if err != nil {
		return 0
	}
	return uint16(n)
}

func (a *app) startForward(pod corev1.Pod) {
	state := &a.forwards
	local, remote := parsePort(state.local), parsePort(state.remote)
	if local == 0 || remote == 0 {
		a.notice = i18n.T("请输入 1 到 65535 之间的端口号")
		return
	}
	for _, f := range state.sessions {
		if f.local == local {
			a.notice = i18n.T("该本地端口已有转发任务")
			return
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	f := &forwardSession{target: pod.Namespace + "/" + pod.Name, local: local, remote: remote, cancel: cancel}
	state.sessions = append(state.sessions, f)
	client := a.client
	ready := make(chan struct{})
	go func() {
		select {
		case <-ready:
			a.win.Update(func() {
				defer refreshView()
				if ctx.Err() == nil {
					f.ready = true
					a.recordAudit(f.target, "建立端口转发", nil)
					a.desktop("/forward", i18n.T("端口转发已建立"), levelInfo)
				}
			})
		case <-ctx.Done():
		}
	}()
	go func() {
		err := k8s.ForwardPod(ctx, client, pod, local, remote, ready)
		a.win.Update(func() {
			defer refreshView()
			defer cancel()
			for i, current := range state.sessions {
				if current != f {
					continue
				}
				state.sessions = append(state.sessions[:i], state.sessions[i+1:]...)
				if err != nil && ctx.Err() == nil {
					a.recordAudit(f.target, "端口转发", err)
					a.desktop("/forward", i18n.T("端口转发失败或中断"), levelWarning)
					a.notice = i18n.T("转发失败：") + err.Error()
				} else {
					a.notice = i18n.T("已停止转发")
					a.desktop("/forward", a.notice, levelInfo)
				}
				return
			}
		})
	}()
}

func (a *app) forwardPage(p *pal) {
	state := &a.forwards
	running := map[string]*corev1.Pod{}
	var options []string
	for i := range a.pods {
		pod := &a.pods[i]
		if pod.Status.Phase != corev1.PodRunning || pod.DeletionTimestamp != nil {
			continue
		}
		name := pod.Namespace + "/" + pod.Name
		running[name] = pod
		options = append(options, name)
	}
	sort.Strings(options)
	if running[state.pod] == nil {
		state.pod = i18n.T("选择运行中的 Pod")
	}
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		pageHead(p, i18n.T("工具"), i18n.T("端口转发"), fmt.Sprintf(i18n.T("%d 个任务"), len(state.sessions)), nil)
		a.pageScroll("forward").Style(style.Grow(1), style.MinHeight(0), style.Padding(0, 20, 16, 20), style.Gap(18)).Children(func() {
			ui.Column().Style(style.Gap(14), style.Padding(20), style.Radius(11), style.Background(p.card)).Children(func() {
				ui.Text(i18n.T("新建 TCP 转发")).Style(style.FontSize(16), style.FontWeight(600), style.TextColor(p.ink))
				ui.Row().Style(style.Align(style.Center), style.Gap(12)).Children(func() {
					ui.Text(i18n.T("目标 Pod")).Style(style.FontSize(13), style.TextColor(p.ink2))
					dropDown(p, &state.pod, options, i18n.T("目标 Pod")).Disabled(len(options) == 0).OnChange(func() {
						defer refreshView()
						state.remote = ""
						if pod := running[state.pod]; pod != nil {
							for _, container := range pod.Spec.Containers {
								for _, port := range container.Ports {
									if port.Protocol == corev1.ProtocolTCP || port.Protocol == "" {
										state.remote = strconv.Itoa(int(port.ContainerPort))
										break
									}
								}
								if state.remote != "" {
									break
								}
							}
						}
					})
				})
				ui.Row().Style(style.Align(style.Center), style.Gap(12)).Children(func() {
					port := func(label string, s *string) {
						ui.Text(label).Style(style.FontSize(13), style.TextColor(p.ink2))
						filterControl(ui.TextInputBase(bindValue(s)).Placeholder(i18n.T("端口号")).Element, p).Style(style.Width(88), style.Padding(0, 10), style.FontSize(13), style.TextColor(p.ink)).Label(label)
					}
					port(i18n.T("本地端口"), &state.local)
					port(i18n.T("Pod 端口"), &state.remote)
					ui.Box().Style(style.Grow(1))
					btn(p, i18n.T("开始转发")).Disabled(a.demoMetrics() || running[state.pod] == nil).OnClick(func() { defer refreshView(); a.startForward(*running[state.pod]) })
				})
				hint := i18n.T("仅监听 127.0.0.1，切换集群或关闭窗口时自动停止。")
				if a.demoMetrics() {
					hint = i18n.T("演示模式仅供预览，连接真实集群后可启动转发。")
				} else if len(options) == 0 {
					hint = i18n.T("当前没有运行中的 Pod。")
				}
				ui.Text(hint).Style(style.FontSize(12), style.TextColor(p.mute))
			})
			for _, f := range state.sessions {
				ui.Row().Style(style.Padding(15, 20), style.Radius(11), style.Background(p.card), style.Gap(12), style.Align(style.Center)).Children(func() {
					status, col := i18n.T("连接中"), p.warn
					if f.ready {
						status, col = i18n.T("转发中"), p.good
					}
					dot(col)
					ui.Text(status).Style(style.FontSize(12), style.TextColor(col))
					target := fmt.Sprintf("127.0.0.1:%d  →  %s:%d", f.local, f.target, f.remote)
					clip(ui.Text(target).Style(style.FontSize(13), style.TextColor(p.ink))).Style(style.Grow(1), style.MinWidth(0)).Tooltip(target)
					btn(p, i18n.T("停止转发")).OnClick(change(f.cancel))
				})
			}
		})
	})
}
