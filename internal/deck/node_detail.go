package deck

import (
	"context"
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/yaml"

	"kks/internal/domain"
	"kks/internal/i18n"
	"kks/internal/k8s"
	"kks/internal/ui/kit"
	"kks/internal/ui/pages"
)

type nodeDetailState struct {
	tab        int
	name       string
	showLabels bool
	usage      map[string]k8s.ClusterUsage
	usageAt    time.Time
	usageBusy  bool
	eventState ui.ListState
}

func (a *app) nodeByName(name string) *corev1.Node {
	for i := range a.Nodes {
		if a.Nodes[i].Name == name {
			return &a.Nodes[i]
		}
	}
	return nil
}

func (a *app) ensureNodeUsage() {
	st := &a.nodeDet
	if st.usageBusy || a.client == nil || a.demoMetrics() {
		return
	}
	if time.Since(st.usageAt) < 15*time.Second && st.usage != nil {
		return
	}
	src, ok := a.client.(k8s.NodeUsageSource)
	if !ok {
		return
	}
	st.usageBusy = true
	a.runClusterTask(10*time.Second, func(ctx context.Context, client k8s.ClusterClient) func() {
		m, err := src.NodeUsageMap(ctx)
		return func() {
			a.nodeDet.usageBusy = false
			if err == nil {
				a.nodeDet.usage = m
				a.nodeDet.usageAt = time.Now()
			}
		}
	})
}

func (a *app) nodeDetail(c *ui.Context, p *kit.Palette, r *ui.Route) {
	name := r.Param("name")
	node := a.nodeByName(name)
	st := &a.nodeDet
	if st.name != name {
		st.tab = 0
		st.name = name
		st.showLabels = false
		if a.resEdit.active && a.resEdit.key != "Node//"+name {
			a.cancelResourceYAMLEdit()
		}
	}
	a.ensureNodeUsage()
	ui.Column(c).Fill().Children(func() {
		if node == nil {
			ui.Row(c).Padding(16, kit.PageListInset).AlignItems(ui.Center).Gap(12).Children(func() {
				ui.Text(c, i18n.T("未找到节点：")+name).FontSize(17).FontWeight(700).TextColor(p.Ink2).Grow(1)
				kit.Btn(c, p, i18n.T("返回列表")).OnClick(func() { a.openPage("/nodes") })
			})
			return
		}
		ready := domain.NodeReady(*node)
		stateCol, statusLabel := p.Good, "Ready"
		if !ready {
			stateCol, statusLabel = p.Signal, "NotReady"
		}
		ui.Row(c).Gap(10).Padding(14, kit.PageListInset, 12, kit.PageListInset).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Gap(4).Grow(1).MinWidth(0).Children(func() {
				kit.Kicker(c, p, i18n.T("节点")+" · "+kit.OrDash(domain.NodeRoles(*node)))
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, node.Name).FontSize(22).FontWeight(700).TextColor(p.Ink).SingleLine().Shrink(1).Tooltip(node.Name)
					kit.Tag(c, p, statusLabel, stateCol)
					if node.Spec.Unschedulable {
						kit.Tag(c, p, i18n.T("已禁止调度"), p.Warn)
					}
				})
			})
			cordonLabel := i18n.T("禁止调度")
			cordonDesc := fmt.Sprintf(i18n.T("将节点 %s 标记为不可调度（Cordon），现有 Pod 保持运行，新 Pod 不会调度到此节点。"), node.Name)
			targetSched := false
			if node.Spec.Unschedulable {
				cordonLabel = i18n.T("恢复调度")
				cordonDesc = fmt.Sprintf(i18n.T("恢复节点 %s 的调度能力（Uncordon），允许调度器向此节点分配新 Pod。"), node.Name)
				targetSched = true
			}
			a.clusterBtn(c, p, cordonLabel, false).OnClick(func() {
				nodeName := node.Name
				a.openGenericConfirm(
					cordonLabel+" · "+nodeName,
					cordonDesc,
					cordonLabel, !targetSched, nodeName, cordonLabel+" Node",
					func(ctx context.Context, client k8s.ClusterClient) (string, error) {
						if err := k8s.SetNodeSchedulable(ctx, client, nodeName, targetSched); err != nil {
							return "", err
						}
						if targetSched {
							return fmt.Sprintf(i18n.T("节点 %s 已恢复调度"), nodeName), nil
						}
						return fmt.Sprintf(i18n.T("节点 %s 已设为不可调度"), nodeName), nil
					}, nil,
				)
			})
			a.clusterBtn(c, p, i18n.T("驱逐节点"), true).OnClick(func() {
				nodeName := node.Name
				a.openGenericConfirm(
					fmt.Sprintf(i18n.T("驱逐节点 · %s"), nodeName),
					fmt.Sprintf(i18n.T("将先禁止节点 %s 调度，然后安全驱逐其上的普通 Pod（自动跳过 DaemonSet 与静态 Pod）。服务可能发生短暂迁移。"), nodeName),
					i18n.T("确认驱逐"), true, nodeName, "驱逐节点",
					func(ctx context.Context, client k8s.ClusterClient) (string, error) {
						res, err := k8s.DrainNode(ctx, client, nodeName)
						if err != nil {
							return "", err
						}
						msg := fmt.Sprintf(i18n.T("节点 %s 驱逐完成：驱逐 %d、跳过 %d"), nodeName, res.Evicted, res.Skipped)
						if res.Failed > 0 {
							msg += fmt.Sprintf(i18n.T("、失败 %d（%s）"), res.Failed, res.FirstErr)
						}
						return msg, nil
					}, nil,
				)
			})
			kit.IconBtn(c, p, i18n.T("收起"), func(col ui.Color) { ui.Text(c, "×").FontSize(18).TextColor(col) }).Tooltip(i18n.T("收起 · Esc")).OnClick(func() {
				if a.router.CanGoBack() {
					a.router.Back()
				} else {
					a.openPage("/nodes")
				}
			})
		})

		panelBG := p.Card
		if st.tab == 0 {
			panelBG = ui.Transparent
		}
		ui.Column(c).Grow(1).MinHeight(0).Gap(10).Margin(0, kit.PageListInset, 12, kit.PageListInset).Children(func() {
			kit.SlideTabs(c, p, &st.tab, false, i18n.T("概览"), "YAML", i18n.T("事件"))
			surface := ui.Column(c).Grow(1).MinHeight(0).Radius(kit.CardRadius(c)).Background(panelBG).Clip()
			if panelBG != ui.Transparent {
				surface.Border(1, p.Hair2)
			}
			surface.Children(func() {
				switch st.tab {
				case 1:
					a.nodeYAMLPanel(c, p, node)
				case 2:
					a.nodeEventsPanel(c, p, node)
				default:
					a.nodeOverviewPanel(c, p, node)
				}
			})
		})
	})
}

func (a *app) nodeOverviewPanel(c *ui.Context, p *kit.Palette, node *corev1.Node) {
	live, hasLive := a.nodeDet.usage[node.Name]
	pages.RenderNodeOverview(c, p, pages.NodeOverviewProps{
		Node:         node,
		Pods:         a.Pods,
		LiveUsage:    live,
		HasLive:      hasLive,
		Demo:         a.demoMetrics(),
		ShowLabels:   &a.nodeDet.showLabels,
		RenderPodRow: a.linkedPodRow,
	})
}

func (a *app) nodeYAMLPanel(c *ui.Context, p *kit.Palette, node *corev1.Node) {
	cp := node.DeepCopy()
	cp.APIVersion = "v1"
	cp.Kind = "Node"
	cp.ManagedFields = nil
	rawBytes, _ := yaml.Marshal(cp)
	a.objectYAMLPanel(c, p, "Node", "", node.Name, string(rawBytes))
}

func (a *app) nodeEventsPanel(c *ui.Context, p *kit.Palette, node *corev1.Node) {
	var evs []*corev1.Event
	for i := range a.Events {
		ev := &a.Events[i]
		if ev.InvolvedObject.Kind == "Node" && ev.InvolvedObject.Name == node.Name {
			evs = append(evs, ev)
		}
	}
	a.eventsPanel(c, p, i18n.T("节点事件"), i18n.T("该节点暂无事件"), &a.nodeDet.eventState, evs)
}
