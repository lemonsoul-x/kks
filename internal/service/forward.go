package service

import (
	"context"
	"strconv"

	corev1 "k8s.io/api/core/v1"

	"kks/internal/i18n"
	"kks/internal/k8s"
)

// ForwardSession 表示一条活跃的本地到 Pod 的端口转发会话。
type ForwardSession struct {
	Target        string
	Local, Remote uint16
	Cancel        context.CancelFunc
	Ready         bool
}

// ForwardState 保存转发页的输入状态与活跃会话列表。
type ForwardState struct {
	Pod, Local, Remote string
	Sessions           []*ForwardSession
}

// ForwardCallbacks 将转发状态变化通知回上层（审计、桌面通知、Toast）。
type ForwardCallbacks struct {
	OnAudit  func(target, action string, err error)
	OnNotice func(msg string)
	OnAlert  func(route, summary string, warning bool)
}

// ParsePort 解析 1..65535 范围内的端口号，非法返回 0。
func ParsePort(s string) uint16 {
	n, err := strconv.ParseUint(s, 10, 16)
	if err != nil {
		return 0
	}
	return uint16(n)
}

// StopAll 停止并清空全部端口转发会话。
func (s *ForwardState) StopAll() {
	for _, f := range s.Sessions {
		if f.Cancel != nil {
			f.Cancel()
		}
	}
	*s = ForwardState{}
}

// Start 校验端口并启动一条新的 Pod 端口转发任务。
func (s *ForwardState) Start(client k8s.ClusterClient, pod corev1.Pod, dispatch func(func()), cb ForwardCallbacks) {
	if dispatch == nil {
		dispatch = func(fn func()) { fn() }
	}
	local, remote := ParsePort(s.Local), ParsePort(s.Remote)
	if local == 0 || remote == 0 {
		if cb.OnNotice != nil {
			cb.OnNotice(i18n.T("请输入 1 到 65535 之间的端口号"))
		}
		return
	}
	for _, f := range s.Sessions {
		if f.Local == local {
			if cb.OnNotice != nil {
				cb.OnNotice(i18n.T("该本地端口已有转发任务"))
			}
			return
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	f := &ForwardSession{Target: pod.Namespace + "/" + pod.Name, Local: local, Remote: remote, Cancel: cancel}
	s.Sessions = append(s.Sessions, f)
	ready := make(chan struct{})
	go func() {
		select {
		case <-ready:
			dispatch(func() {
				if ctx.Err() == nil {
					f.Ready = true
					if cb.OnAudit != nil {
						cb.OnAudit(f.Target, "建立端口转发", nil)
					}
					if cb.OnAlert != nil {
						cb.OnAlert("/forward", i18n.T("端口转发已建立"), false)
					}
				}
			})
		case <-ctx.Done():
		}
	}()
	go func() {
		err := k8s.ForwardPod(ctx, client, pod, local, remote, ready)
		dispatch(func() {
			defer cancel()
			for i, current := range s.Sessions {
				if current != f {
					continue
				}
				s.Sessions = append(s.Sessions[:i], s.Sessions[i+1:]...)
				if err != nil && ctx.Err() == nil {
					if cb.OnAudit != nil {
						cb.OnAudit(f.Target, "端口转发", err)
					}
					if cb.OnAlert != nil {
						cb.OnAlert("/forward", i18n.T("端口转发失败或中断"), true)
					}
					if cb.OnNotice != nil {
						cb.OnNotice(i18n.T("转发失败：") + err.Error())
					}
				} else {
					msg := i18n.T("已停止转发")
					if cb.OnNotice != nil {
						cb.OnNotice(msg)
					}
					if cb.OnAlert != nil {
						cb.OnAlert("/forward", msg, false)
					}
				}
				return
			}
		})
	}()
}
