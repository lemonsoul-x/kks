package deck

import (
	"slices"

	myterminal "github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"

	"kks/internal/domain"
	"kks/internal/i18n"
	"kks/internal/k8s"
	"kks/internal/ui/kit"
)

type podShell struct {
	term                             *myterminal.Terminal
	key, container, command, message string
	mode                             int
	uid                              types.UID
}

func (s *podShell) close() {
	if s.term != nil {
		s.term.Close()
		s.term = nil
	}
}

func (a *app) connectShell(pod *core.Pod) {
	s := &a.shell
	s.message = ""
	key := domain.PodKey(pod)
	container := s.container
	action := "容器终端"
	if s.mode == 1 {
		action = "附加进程"
	}
	var term *myterminal.Terminal
	conn, err := k8s.OpenPodTerminal(a.client, pod, s.container, s.command, s.mode == 1, func(err error) {
		a.runAfter(func() {
			if term == nil || s.term != term {
				return
			}
			a.recordAudit(key, "结束"+action+" · "+container, err)
			s.message = i18n.T("会话已结束")
			if err != nil {
				s.message = i18n.T("连接已结束 · ") + err.Error()
			}
		})
	})
	if err == nil {
		term, err = myterminal.New(myterminal.Options{Conn: conn, Scrollback: 4 << 20})
		if err != nil {
			conn.Close()
		}
	}
	if err != nil {
		s.message = err.Error()
		a.recordAudit(key, action+" · "+container, err)
		return
	}
	s.term = term
	a.recordAudit(key, "发起"+action+" · "+container, nil)
}

func (a *app) podTerminal(c *ui.Context, p *kit.Palette, pod *core.Pod) {
	s := &a.shell
	if s.key != domain.PodKey(pod) || s.uid != pod.UID {
		s.close()
		*s = podShell{key: domain.PodKey(pod), uid: pod.UID, command: "/bin/sh", container: s.container}
	}
	var names []string
	for _, group := range [][]core.ContainerStatus{pod.Status.ContainerStatuses, pod.Status.InitContainerStatuses, pod.Status.EphemeralContainerStatuses} {
		for _, status := range group {
			if status.State.Running != nil {
				names = append(names, status.Name)
			}
		}
	}
	if s.term == nil && !slices.Contains(names, s.container) && len(names) > 0 {
		s.container = names[0]
	}
	ui.Row(c).Wrap().AlignItems(ui.Center).Gap(10).Padding(12, 16).Children(func() {
		if s.term != nil {
			ui.Text(c, s.container).TextColor(p.Ink).FontSize(13).Grow(1).SingleLine()
			label := i18n.T("断开连接")
			if s.message != "" {
				label = i18n.T("返回连接设置")
			}
			kit.Btn(c, p, label).OnClick(func() {
				if s.message == "" {
					a.recordAudit(s.key, "断开终端 · "+s.container, nil)
				}
				s.close()
				s.message = ""
			})
			return
		}
		if len(names) == 0 {
			return
		}
		kit.DropDown(c, p, &s.container, names, i18n.T("目标容器"))
		kit.Seg(c, p, &s.mode, i18n.T("新建终端"), i18n.T("附加进程"))
		if s.mode == 0 {
			kit.DropDown(c, p, &s.command, []string{"/bin/sh", "/bin/bash", "/bin/ash", "/bin/zsh"}, i18n.T("命令解释器"))
		}
		kit.PrimaryBtn(c, p, i18n.T("连接")).Disabled(a.demoMetrics() || pod.DeletionTimestamp != nil).OnClick(func() { a.connectShell(pod) })
	})
	if s.message != "" {
		ui.Text(c, s.message).FontSize(12).TextColor(p.Ink2).MaxLines(3).Tooltip(s.message).Margin(0, 16, 8, 16)
	}
	if s.term != nil {
		theme := terminalTheme(p)
		s.term.SetTheme(theme, theme)
		myterminal.View(c, s.term).Grow(1).MinHeight(0).Margin(4, 12, 12, 12)
		return
	}
	note := i18n.T("选择容器和命令解释器后连接，离开当前 Pod 将断开会话。")
	if s.mode == 1 {
		note = i18n.T("直接连接容器主进程，输入会发送给该进程。需要容器已启用标准输入和 TTY。")
	}
	if len(names) == 0 {
		note = i18n.T("没有正在运行的容器")
	}
	if a.demoMetrics() {
		note = i18n.T("演示集群不支持终端连接")
	}
	kit.PanelNote(c, p, note, p.Mute)
}
