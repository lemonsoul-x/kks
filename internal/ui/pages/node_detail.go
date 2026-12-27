package pages

import (
	"fmt"
	"strconv"

	"github.com/egoist/mygo/ui"
	corev1 "k8s.io/api/core/v1"

	"kks/internal/domain"
	"kks/internal/i18n"
	"kks/internal/k8s"
	"kks/internal/ui/kit"
)

// NodeOverviewProps 传入节点详情概览页签所需的数据与交互回调。
type NodeOverviewProps struct {
	Node         *corev1.Node
	Pods         []corev1.Pod
	LiveUsage    k8s.ClusterUsage
	HasLive      bool
	Demo         bool
	ShowLabels   *bool
	RenderPodRow func(c *ui.Context, p *kit.Palette, pod *corev1.Pod, rightMeta string)
}

// RenderNodeOverview 渲染节点详情页的「概览」页签（概况、容量、状况、污点标签、节点 Pod）。
func RenderNodeOverview(c *ui.Context, p *kit.Palette, props NodeOverviewProps) {
	node := props.Node
	var nodePods []*corev1.Pod
	var reqCPU, limCPU, reqMem, limMem int64
	for i := range props.Pods {
		pd := &props.Pods[i]
		if pd.Spec.NodeName != node.Name {
			continue
		}
		nodePods = append(nodePods, pd)
		if pd.Status.Phase != corev1.PodSucceeded && pd.Status.Phase != corev1.PodFailed {
			reqCPU += domain.PodCPURequest(*pd)
			limCPU += domain.PodCPULimit(*pd)
			reqMem += domain.PodMemRequest(*pd)
			limMem += domain.PodMemLimit(*pd)
		}
	}
	allocCPU := node.Status.Allocatable.Cpu().MilliValue()
	allocMem := node.Status.Allocatable.Memory().Value()
	allocPods := node.Status.Allocatable.Pods().Value()
	live, hasLive := props.LiveUsage, props.HasLive
	if props.Demo {
		live = k8s.ClusterUsage{Cores: float64(allocCPU) * 0.36 / 1000, MemBytes: int64(float64(allocMem) * 0.52)}
		hasLive = true
	}

	ui.Box(c).Grow(1).MinHeight(0).Children(func() {
		ui.Scroll(c).Fill().Padding(6, 0, kit.CardGap, 0).ScrollbarInsets(12, 0, 0).Gap(kit.CardGap).Children(func() {
			kit.CardRow(c, func() {
				kit.Card(c, p, i18n.T("节点概况"), func() {
					info := node.Status.NodeInfo
					kit.FactRow(c, func() {
						kit.Fact(c, p, "IP", kit.OrDash(domain.NodeIP(*node)), p.Ink)
						kit.Fact(c, p, "Kubelet", kit.OrDash(info.KubeletVersion), p.Ink)
						kit.Fact(c, p, i18n.T("容器运行时"), kit.OrDash(info.ContainerRuntimeVersion), p.Ink2)
						kit.Fact(c, p, i18n.T("架构"), kit.OrDash(info.OperatingSystem+"/"+info.Architecture), p.Ink2)
					})
					kit.FactRow(c, func() {
						kit.Fact(c, p, i18n.T("操作系统"), kit.OrDash(info.OSImage), p.Ink2)
						kit.Fact(c, p, i18n.T("内核版本"), kit.OrDash(info.KernelVersion), p.Ink2)
						kit.Fact(c, p, "Pod CIDR", kit.OrDash(node.Spec.PodCIDR), p.Ink2)
						kit.Fact(c, p, i18n.T("创建"), kit.HumanAge(node.CreationTimestamp.Time), p.Mute)
					})
				})
				kit.Card(c, p, i18n.T("容量与资源"), func() {
					liveCPU, liveMem := "—", "—"
					if hasLive {
						liveCPU = fmt.Sprintf("%.2f %s", live.Cores, i18n.T("核"))
						liveMem = domain.GiBs(live.MemBytes) + " GiB"
					}
					podCap := strconv.Itoa(len(nodePods))
					if allocPods > 0 {
						podCap = fmt.Sprintf("%d / %d", len(nodePods), allocPods)
					}
					kit.FactRow(c, func() {
						kit.Fact(c, p, i18n.T("实时 CPU"), liveCPU, p.Green)
						kit.Fact(c, p, i18n.T("实时内存"), liveMem, p.Blue)
						kit.Fact(c, p, "Pod", podCap, p.Ink)
					})
					kit.KVLine(c, p, i18n.T("CPU 请求 / 上限 / 可分配"), fmt.Sprintf("%s / %s / %s %s (%d%%)", domain.MilliCores(reqCPU), domain.MilliCores(limCPU), domain.MilliCores(allocCPU), i18n.T("核"), domain.PctOf(reqCPU, allocCPU)))
					kit.KVLine(c, p, i18n.T("内存请求 / 上限 / 可分配"), fmt.Sprintf("%s / %s / %s GiB (%d%%)", domain.GiBs(reqMem), domain.GiBs(limMem), domain.GiBs(allocMem), domain.PctOf(reqMem, allocMem)))
				})
			})
			kit.CardRow(c, func() {
				kit.Card(c, p, i18n.T("节点状况"), func() {
					if len(node.Status.Conditions) == 0 {
						ui.Text(c, i18n.T("暂无状况数据")).FontSize(12).TextColor(p.Mute)
					}
					for _, cond := range node.Status.Conditions {
						col := p.Good
						if (cond.Type == corev1.NodeReady && cond.Status != corev1.ConditionTrue) ||
							(cond.Type != corev1.NodeReady && cond.Status == corev1.ConditionTrue) {
							col = p.Signal
						}
						ui.Row(c).AlignItems(ui.Center).Gap(8).Padding(3, 0).Children(func() {
							kit.Dot(c, col)
							ui.Text(c, string(cond.Type)).FontSize(12.5).FontWeight(600).TextColor(p.Ink).Width(150)
							kit.Tag(c, p, string(cond.Status), col)
							kit.Clip(ui.Text(c, kit.OrDash(cond.Message)).FontSize(11.5).TextColor(p.Mute)).Grow(1).MinWidth(0).Tooltip(cond.Message)
						})
					}
				})
				kit.Card(c, p, i18n.T("污点与标签"), func() {
					if len(node.Spec.Taints) == 0 {
						kit.KVLine(c, p, i18n.T("污点 (Taints)"), i18n.T("无"))
					} else {
						for _, t := range node.Spec.Taints {
							val := t.Key
							if t.Value != "" {
								val += "=" + t.Value
							}
							val += ":" + string(t.Effect)
							kit.KVLine(c, p, i18n.T("污点"), val)
						}
					}
					if len(node.Labels) > 0 {
						ui.Box(c).Height(1).Background(p.Hair2).Margin(4, 0)
						keys := kit.SortedKeys(node.Labels)
						const maxPreview = 8
						limit := len(keys)
						show := props.ShowLabels != nil && *props.ShowLabels
						if !show && limit > maxPreview {
							limit = maxPreview
						}
						for _, k := range keys[:limit] {
							kit.KVLine(c, p, k, node.Labels[k])
						}
						if len(keys) > maxPreview && props.ShowLabels != nil {
							lbl := fmt.Sprintf(i18n.T("展开全部 %d 个标签"), len(keys))
							if *props.ShowLabels {
								lbl = i18n.T("收起标签")
							}
							kit.Btn(c, p, lbl).OnClick(func() { *props.ShowLabels = !*props.ShowLabels })
						}
					}
				})
			})
			kit.CardRow(c, func() {
				kit.Card(c, p, fmt.Sprintf(i18n.T("节点上的 Pod（%d）"), len(nodePods)), func() {
					if len(nodePods) == 0 {
						ui.Text(c, i18n.T("当前节点没有 Pod")).FontSize(12).TextColor(p.Mute)
						return
					}
					for _, pd := range nodePods {
						if props.RenderPodRow != nil {
							props.RenderPodRow(c, p, pd, pd.Namespace)
						}
					}
				})
			})
		})
		kit.ScrollEdgeTop(c, p, 18)
	})
}
