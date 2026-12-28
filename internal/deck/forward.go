package deck

import (
	"github.com/egoist/mygo/ui"
	corev1 "k8s.io/api/core/v1"

	"kks/internal/service"
	"kks/internal/ui/kit"
	"kks/internal/ui/pages"
)

func (a *App) startForward(pod corev1.Pod) {
	a.Forwards.Start(a.Client, pod, a.runAfter, service.ForwardCallbacks{
		OnAudit:  a.recordAudit,
		OnNotice: func(msg string) { a.Notice = msg },
		OnAlert: func(route, summary string, warning bool) {
			lvl := service.LevelInfo
			if warning {
				lvl = service.LevelWarning
			}
			a.desktop(route, summary, lvl)
		},
	})
}

func (a *App) forwardPage(c *ui.Context, p *kit.Palette) {
	pages.RenderForward(c, p, pages.ForwardProps{
		Pods:    a.Pods,
		State:   &a.Forwards,
		OnStart: a.startForward,
	})
}
