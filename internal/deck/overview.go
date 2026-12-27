package deck

import (
	"fmt"

	"github.com/egoist/mygo/ui"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"

	"kks/internal/domain"
	"kks/internal/i18n"
	"kks/internal/k8s"
	"kks/internal/ui/kit"
	"kks/internal/ui/pages"
)

func (a *app) allOverviewNamespaces() bool {
	return a.overviewNamespace == allNamespaces || a.overviewNamespace == ""
}

func (a *app) inOverviewNamespace(namespace string) bool {
	return a.allOverviewNamespaces() || namespace == a.overviewNamespace
}

func (a *app) overview(c *ui.Context, p *kit.Palette, progress float32) {
	pages.RenderOverview(c, p, pages.OverviewProps{
		Snapshot:          a.Snapshot,
		AllNamespaces:     allNamespaces,
		OverviewNamespace: &a.overviewNamespace,
		MetricPeriod:      &a.metricPeriod,
		Samples:           a.samples,
		MetricsErr:        a.metricsErr,
		Demo:              a.demoMetrics(),
		Progress:          progress,
		EventTargetRoute:  a.eventTargetRoute,
		OnOpenPage:        a.openPage,
		OnOpenPods: func(ns string) {
			a.namespace, a.status, a.search = ns, "", ""
			a.openPage("/pods")
		},
	})
}

func (a *app) demoMetrics() bool {
	_, demo := a.client.(*k8s.Mock)
	return demo
}

func (a *app) scopedEvents() []*corev1.Event {
	events := make([]*corev1.Event, 0, len(a.Events))
	for i := range a.Events {
		if a.inOverviewNamespace(a.Events[i].Namespace) {
			events = append(events, &a.Events[i])
		}
	}
	return events
}

// eventTargetRoute 返回事件关联资源的可跳转路由（Pod 进详情、节点进节点页）。
func (a *app) eventTargetRoute(ev corev1.Event) string {
	obj := ev.InvolvedObject
	if obj.Name == "" {
		return ""
	}
	if obj.Kind == "Node" {
		return "/nodes"
	}
	ns := obj.Namespace
	if ns == "" {
		ns = ev.Namespace
	}
	for i := range a.Pods {
		if a.Pods[i].Name == obj.Name && (ns == "" || a.Pods[i].Namespace == ns) {
			return "/pod/" + a.Pods[i].Namespace + "/" + a.Pods[i].Name
		}
	}
	return ""
}

func (a *app) clusterEvents(c *ui.Context, p *kit.Palette) {
	pages.RenderEvents(c, p, pages.EventsProps{
		Events:      a.scopedEvents(),
		ScopeLabel:  a.overviewNamespace,
		ListState:   &a.clusterEventState,
		TargetRoute: a.eventTargetRoute,
		OnOpenPage:  a.openPage,
	})
}

func (a *app) deploymentList(c *ui.Context, p *kit.Palette) {
	var deployments []*appsv1.Deployment
	if a.Deployments != nil {
		for i := range a.Deployments.Items {
			dep := &a.Deployments.Items[i]
			if a.inOverviewNamespace(dep.Namespace) {
				deployments = append(deployments, dep)
			}
		}
	}
	pages.RenderDeploymentList(c, p, pages.DeploymentListProps{
		Deployments: deployments,
		Available:   a.Deployments != nil,
		ScopeLabel:  a.overviewNamespace,
		ListState:   &a.deploymentState,
		Highlight: func(row ui.Element, name, ns string) ui.Element {
			return a.searchRow(row, p, "/deployments", name, ns)
		},
		OnApplyYAML: func() { a.openApplyYAMLModal(c) },
		OnOpenDetail: func(ns, name string) {
			a.openPage("/deployment/" + ns + "/" + name)
		},
	})
}

var attentionCols = []kit.Column{
	{W: kit.TableMarkW},
	{Title: "名称", Grow: 2, Min: 180},
	{Title: "说明", Grow: 2, Min: 180},
	{Title: "状态", W: 160},
}

func (a *app) attentionList(c *ui.Context, p *kit.Palette) {
	issues := a.problems(p)
	var sel []*corev1.Pod
	for _, it := range issues {
		if it.pod != nil && a.podSelected(it.pod) {
			sel = append(sel, it.pod)
		}
	}
	useGlass := kit.UseGlass(c)
	ui.Box(c).Fill().Children(func() {
		ui.Column(c).Fill().Children(func() {
			kit.PageHead(c, p, i18n.T("概览"), i18n.T("需要关注"), fmt.Sprintf(i18n.T("%d 项 · %s"), len(issues), i18n.T(a.overviewNamespace)), func() {
				b := ui.ButtonBase(c).Row().Gap(4).Padding(6, 11).Radius(7).Background(p.Card).Border(1, p.Hair).AlignItems(ui.Center).
					Label(i18n.T("返回概览")).Tooltip(i18n.T("返回概览 · Esc")).OnClick(func() { a.openPage("/overview") })
				if b.Hovered() {
					b.BorderColor(p.Ink)
				}
				b.Children(func() {
					ui.Icon(c, kit.IconBack).Size(14, 14).TextColor(p.Ink2)
					ui.Text(c, i18n.T("返回概览")).FontSize(12).FontWeight(500).TextColor(p.Ink).NoWrap()
				})
			})
			if !useGlass && len(sel) > 0 {
				ui.Row(c).Gap(kit.TableGap).Padding(6, kit.PageListInset, 12, kit.PageListInset).AlignItems(ui.End).Children(func() {
					a.podBatchBar(c, p, sel)
				})
			}
			kit.Table(c, p, &a.attentionState, attentionCols, len(issues), func(i int) {
				it := issues[i]
				shell := kit.RowShell(c)
				// 右键菜单挂着的行保持高亮（菜单打开会拿走 hover），选中的行铺选中色。
				switch {
				case it.pod != nil && a.podSelected(it.pod):
					shell.Background(p.Selected)
				case it.pod != nil && a.menuShown && a.menuPod == domain.PodKey(it.pod):
					shell.Background(p.Hover)
				case shell.Hovered():
					shell.Background(p.Hover)
				}
				shell.Children(func() {
					kit.ColCell(ui.Row(c), attentionCols, 0).AlignItems(ui.Center).Children(func() {
						if it.pod != nil && (len(a.podSel) > 0 || shell.Hovered()) {
							a.podCheck(c, p, it.pod)
						} else {
							kit.Dot(c, it.col)
						}
					})
					row := kit.StyleTableRow(ui.ButtonBase(c)).Grow(1).Padding(0).Label(it.name + " " + it.status)
					row.OnClick(func() { a.openPage(it.route) })
					if it.pod != nil {
						row.PopoverMenu(func(m *ui.Menu) {
							a.podSelectItems(m, it.pod, func() {
								for _, q := range issues {
									if q.pod != nil {
										a.setPodSel(q.pod, true)
									}
								}
							})
							a.podActionItems(m, it.pod)
						}, kit.PopoverMenuOptions(c, p))
					}
					row.Children(func() {
						kit.TableCell(c, attentionCols, 1, it.name, p.Ink).FontWeight(600)
						kit.TableCell(c, attentionCols, 2, it.note, p.Ink2)
						kit.TableBadge(c, p, attentionCols, 3, it.status, it.col)
					})
				})
			}, i18n.T("无待处理问题"))
		})
		if useGlass && len(sel) > 0 {
			a.podFloatingBatchBar(c, p, sel)
		}
	})
}
