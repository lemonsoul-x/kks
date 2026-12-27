package deck

import (
	"github.com/egoist/mygo/ui"
	corev1 "k8s.io/api/core/v1"

	"kks/internal/service"
	"kks/internal/ui/kit"
	"kks/internal/ui/pages"
)

func (a *app) startForward(pod corev1.Pod) {
	a.forwards.Start(a.client, pod, a.runAfter, service.ForwardCallbacks{
		OnAudit:  a.recordAudit,
		OnNotice: func(msg string) { a.notice = msg },
		OnAlert: func(route, summary string, warning bool) {
			lvl := service.LevelInfo
			if warning {
				lvl = service.LevelWarning
			}
			a.desktop(route, summary, lvl)
		},
	})
}

func (a *app) forwardPage(c *ui.Context, p *kit.Palette) {
	pages.RenderForward(c, p, pages.ForwardProps{
		Pods:    a.Pods,
		State:   &a.forwards,
		Demo:    a.demoMetrics(),
		OnStart: a.startForward,
	})
}
