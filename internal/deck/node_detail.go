package deck

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/yaml"

	"kks/internal/i18n"
	"kks/internal/k8s"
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
	for i := range a.nodes {
		if a.nodes[i].Name == name {
			return &a.nodes[i]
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
	client := a.client
	fetch := func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		m, err := src.NodeUsageMap(ctx)
		return func() {
			if a.client != client {
				return
			}
			a.nodeDet.usageBusy = false
			if err == nil {
				a.nodeDet.usage = m
				a.nodeDet.usageAt = time.Now()
			}
		}
	}
	if a.win == nil {
		fetch()()
		return
	}
	go func() { a.win.Update(fetch()) }()
}

func (a *app) nodeDetail(c *ui.Context, p *pal, r *ui.Route) {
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
			ui.Row(c).Padding(16, pageListInset).AlignItems(ui.Center).Gap(12).Children(func() {
				ui.Text(c, i18n.T("未找到节点：")+name).FontSize(17).FontWeight(700).TextColor(p.ink2).Grow(1)
				btn(c, p, i18n.T("返回列表")).OnClick(func() { a.openPage("/nodes") })
			})
			return
		}
		ready := nodeReady(*node)
		stateCol, statusLabel := p.good, "Ready"
		if !ready {
			stateCol, statusLabel = p.signal, "NotReady"
		}
		ui.Row(c).Gap(10).Padding(14, pageListInset, 12, pageListInset).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Gap(4).Grow(1).MinWidth(0).Children(func() {
				kicker(c, p, i18n.T("节点")+" · "+orDash(nodeRoles(*node)))
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, node.Name).FontSize(22).FontWeight(700).TextColor(p.ink).SingleLine().Shrink(1).Tooltip(node.Name)
					tag(c, p, statusLabel, stateCol)
					if node.Spec.Unschedulable {
						tag(c, p, i18n.T("已禁止调度"), p.warn)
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
					func(ctx context.Context) (string, error) {
						if err := k8s.SetNodeSchedulable(ctx, a.client, nodeName, targetSched); err != nil {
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
					func(ctx context.Context) (string, error) {
						res, err := k8s.DrainNode(ctx, a.client, nodeName)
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
			iconBtn(c, p, i18n.T("收起"), func(col ui.Color) { ui.Text(c, "×").FontSize(18).TextColor(col) }).Tooltip(i18n.T("收起 · Esc")).OnClick(func() {
				if a.router.CanGoBack() {
					a.router.Back()
				} else {
					a.openPage("/nodes")
				}
			})
		})

		panelBG := p.card
		if st.tab == 0 {
			panelBG = ui.Transparent
		}
		ui.Column(c).Grow(1).MinHeight(0).Gap(10).Margin(0, pageListInset, 12, pageListInset).Children(func() {
			slideTabs(c, p, &st.tab, false, i18n.T("概览"), "YAML", i18n.T("事件"))
			surface := ui.Column(c).Grow(1).MinHeight(0).Radius(11).Background(panelBG).Clip()
			if panelBG != ui.Transparent {
				surface.Border(1, p.hair2)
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

func (a *app) nodeOverviewPanel(c *ui.Context, p *pal, node *corev1.Node) {
	var nodePods []*corev1.Pod
	var reqCPU, limCPU, reqMem, limMem int64
	for i := range a.pods {
		pd := &a.pods[i]
		if pd.Spec.NodeName != node.Name {
			continue
		}
		nodePods = append(nodePods, pd)
		if pd.Status.Phase != corev1.PodSucceeded && pd.Status.Phase != corev1.PodFailed {
			reqCPU += podCPURequest(*pd)
			limCPU += podCPULimit(*pd)
			reqMem += podMemRequest(*pd)
			limMem += podMemLimit(*pd)
		}
	}
	allocCPU := node.Status.Allocatable.Cpu().MilliValue()
	allocMem := node.Status.Allocatable.Memory().Value()
	allocPods := node.Status.Allocatable.Pods().Value()
	live, hasLive := a.nodeDet.usage[node.Name]
	if a.demoMetrics() {
		live = k8s.ClusterUsage{Cores: float64(allocCPU) * 0.36 / 1000, MemBytes: int64(float64(allocMem) * 0.52)}
		hasLive = true
	}

	ui.Scroll(c).Grow(1).MinHeight(0).Padding(2, 0, cardGap, 0).Gap(cardGap).Children(func() {
		cardRow(c, func() {
			card(c, p, i18n.T("节点概况"), func() {
				info := node.Status.NodeInfo
				factRow(c, func() {
					fact(c, p, "IP", orDash(nodeIP(*node)), p.ink)
					fact(c, p, "Kubelet", orDash(info.KubeletVersion), p.ink)
					fact(c, p, i18n.T("容器运行时"), orDash(info.ContainerRuntimeVersion), p.ink2)
					fact(c, p, i18n.T("架构"), orDash(info.OperatingSystem+"/"+info.Architecture), p.ink2)
				})
				factRow(c, func() {
					fact(c, p, i18n.T("操作系统"), orDash(info.OSImage), p.ink2)
					fact(c, p, i18n.T("内核版本"), orDash(info.KernelVersion), p.ink2)
					fact(c, p, "Pod CIDR", orDash(node.Spec.PodCIDR), p.ink2)
					fact(c, p, i18n.T("创建"), humanAge(node.CreationTimestamp.Time), p.mute)
				})
			})
			card(c, p, i18n.T("容量与资源"), func() {
				liveCPU, liveMem := "—", "—"
				if hasLive {
					liveCPU = fmt.Sprintf("%.2f %s", live.Cores, i18n.T("核"))
					liveMem = gibs(live.MemBytes) + " GiB"
				}
				podCap := strconv.Itoa(len(nodePods))
				if allocPods > 0 {
					podCap = fmt.Sprintf("%d / %d", len(nodePods), allocPods)
				}
				factRow(c, func() {
					fact(c, p, i18n.T("实时 CPU"), liveCPU, p.green)
					fact(c, p, i18n.T("实时内存"), liveMem, p.blue)
					fact(c, p, "Pod", podCap, p.ink)
				})
				kvLine(c, p, i18n.T("CPU 请求 / 上限 / 可分配"), fmt.Sprintf("%s / %s / %s %s (%d%%)", milliCores(reqCPU), milliCores(limCPU), milliCores(allocCPU), i18n.T("核"), pctOf(reqCPU, allocCPU)))
				kvLine(c, p, i18n.T("内存请求 / 上限 / 可分配"), fmt.Sprintf("%s / %s / %s GiB (%d%%)", gibs(reqMem), gibs(limMem), gibs(allocMem), pctOf(reqMem, allocMem)))
			})
		})
		cardRow(c, func() {
			card(c, p, i18n.T("节点状况"), func() {
				if len(node.Status.Conditions) == 0 {
					ui.Text(c, i18n.T("暂无状况数据")).FontSize(12).TextColor(p.mute)
				}
				for _, cond := range node.Status.Conditions {
					col := p.good
					if (cond.Type == corev1.NodeReady && cond.Status != corev1.ConditionTrue) ||
						(cond.Type != corev1.NodeReady && cond.Status == corev1.ConditionTrue) {
						col = p.signal
					}
					ui.Row(c).AlignItems(ui.Center).Gap(8).Padding(3, 0).Children(func() {
						dot(c, col)
						ui.Text(c, string(cond.Type)).FontSize(12.5).FontWeight(600).TextColor(p.ink).Width(150)
						tag(c, p, string(cond.Status), col)
						clip(ui.Text(c, orDash(cond.Message)).FontSize(11.5).TextColor(p.mute)).Grow(1).MinWidth(0).Tooltip(cond.Message)
					})
				}
			})
			card(c, p, i18n.T("污点与标签"), func() {
				if len(node.Spec.Taints) == 0 {
					kvLine(c, p, i18n.T("污点 (Taints)"), i18n.T("无"))
				} else {
					for _, t := range node.Spec.Taints {
						val := t.Key
						if t.Value != "" {
							val += "=" + t.Value
						}
						val += ":" + string(t.Effect)
						kvLine(c, p, i18n.T("污点"), val)
					}
				}
				if len(node.Labels) > 0 {
					ui.Box(c).Height(1).Background(p.hair2).Margin(4, 0)
					keys := sortedKeys(node.Labels)
					const maxPreview = 8
					limit := len(keys)
					if !a.nodeDet.showLabels && limit > maxPreview {
						limit = maxPreview
					}
					for _, k := range keys[:limit] {
						kvLine(c, p, k, node.Labels[k])
					}
					if len(keys) > maxPreview {
						lbl := fmt.Sprintf(i18n.T("展开全部 %d 个标签"), len(keys))
						if a.nodeDet.showLabels {
							lbl = i18n.T("收起标签")
						}
						btn(c, p, lbl).OnClick(func() { a.nodeDet.showLabels = !a.nodeDet.showLabels })
					}
				}
			})
		})
		cardRow(c, func() {
			card(c, p, fmt.Sprintf(i18n.T("节点上的 Pod（%d）"), len(nodePods)), func() {
				if len(nodePods) == 0 {
					ui.Text(c, i18n.T("当前节点没有 Pod")).FontSize(12).TextColor(p.mute)
					return
				}
				for _, pd := range nodePods {
					a.linkedPodRow(c, p, pd, pd.Namespace)
				}
			})
		})
	})
}

func (a *app) nodeYAMLPanel(c *ui.Context, p *pal, node *corev1.Node) {
	cp := node.DeepCopy()
	cp.APIVersion = "v1"
	cp.Kind = "Node"
	cp.ManagedFields = nil
	rawBytes, _ := yaml.Marshal(cp)
	a.objectYAMLPanel(c, p, "Node", "", node.Name, string(rawBytes))
}

func (a *app) nodeEventsPanel(c *ui.Context, p *pal, node *corev1.Node) {
	var evs []*corev1.Event
	for i := range a.events {
		ev := &a.events[i]
		if ev.InvolvedObject.Kind == "Node" && ev.InvolvedObject.Name == node.Name {
			evs = append(evs, ev)
		}
	}
	ui.Row(c).Gap(8).Padding(10, diagnosticInset, 10, diagnosticInset).
		BorderWidth(0, 0, 1, 0).BorderColor(p.hair2).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, i18n.T("节点事件")).FontSize(12).FontWeight(600).TextColor(p.mute).Grow(1)
		ui.Textf(c, i18n.T("%d 条"), len(evs)).FontSize(11).TextColor(p.mute)
	})
	if len(evs) == 0 {
		panelNote(c, p, i18n.T("该节点暂无事件"), p.mute)
		return
	}
	ui.List(c, &a.nodeDet.eventState, len(evs), func(i int) { eventLine(c, p, *evs[i]) }).
		Grow(1).MinHeight(0).Padding(4, diagnosticInset, 16, diagnosticInset)
}
