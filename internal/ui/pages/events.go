package pages

import (
	"fmt"

	"github.com/egoist/mygo/ui"
	corev1 "k8s.io/api/core/v1"

	"kks/internal/domain"
	"kks/internal/i18n"
	"kks/internal/ui/kit"
)

var eventCols = []kit.Column{
	{W: kit.TableMarkW},
	{Title: "事件", Grow: 3, Min: 220},
	{Title: "对象", Grow: 2, Min: 145},
	{Title: "命名空间", Grow: 1.3, Min: 104},
	{Title: "类型", W: 82},
	{Title: "时间", W: 76},
}

// EventsProps 传入集群事件页所需的数据与路由跳转回调。
type EventsProps struct {
	Events      []*corev1.Event
	ScopeLabel  string
	ListState   *ui.ListState
	TargetRoute func(ev corev1.Event) string
	OnOpenPage  func(route string)
}

// RenderEvents 渲染集群事件列表页。
func RenderEvents(c *ui.Context, p *kit.Palette, props EventsProps) {
	props.ListState.Key = func(i int) any { return [2]string{props.Events[i].Namespace, props.Events[i].Name} }
	ui.Column(c).Fill().Children(func() {
		kit.PageHead(c, p, i18n.T("资源"), i18n.T("事件"), fmt.Sprintf(i18n.T("%d 条 · %s"), len(props.Events), i18n.T(props.ScopeLabel)), nil)
		kit.Table(c, p, props.ListState, eventCols, len(props.Events), func(i int) {
			ev := props.Events[i]
			color := p.Good
			switch ev.Type {
			case "Warning":
				color = p.Warn
			case "Error":
				color = p.Signal
			}
			route := ""
			if props.TargetRoute != nil {
				route = props.TargetRoute(*ev)
			}
			cells := func() {
				kit.ColCell(ui.Row(c), eventCols, 0).Children(func() { kit.Dot(c, color) })
				kit.ColCell(ui.Column(c).Gap(2), eventCols, 1).Children(func() {
					if ev.Reason != "" && ev.Reason != ev.Type && ev.Reason != ev.Message {
						kit.Clip(ui.Text(c, ev.Reason).FontSize(13).FontWeight(600).TextColor(p.Ink))
						kit.Clip(ui.Text(c, kit.OrDash(ev.Message)).FontSize(11).TextColor(p.Mute)).Tooltip(ev.Message)
					} else {
						kit.Clip(ui.Text(c, kit.OrDash(ev.Message)).FontSize(13).FontWeight(600).TextColor(p.Ink)).Tooltip(ev.Message)
					}
				})
				kit.TableCell(c, eventCols, 2, kit.OrDash(ev.InvolvedObject.Name), p.Ink2)
				kit.TableCell(c, eventCols, 3, kit.OrDash(ev.Namespace), p.Ink2)
				kit.TableBadge(c, p, eventCols, 4, kit.OrDash(ev.Type), color)
				kit.TableCell(c, eventCols, 5, kit.HumanAge(domain.EventTime(*ev)), p.Mute)
			}
			if route != "" {
				kit.TableRow(c, p).Label(i18n.T("查看 ") + ev.InvolvedObject.Name).OnClick(func() {
					if props.OnOpenPage != nil {
						props.OnOpenPage(route)
					}
				}).Children(cells)
			} else {
				kit.RowShell(c).Children(cells)
			}
		}, i18n.T("暂无事件"))
	})
}
