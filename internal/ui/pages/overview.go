package pages

import (
	"fmt"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"
	corev1 "k8s.io/api/core/v1"

	"kks/internal/domain"
	"kks/internal/i18n"
	"kks/internal/service"
	"kks/internal/ui/kit"
)

// OverviewProps 传入概览仪表盘所需的集群快照、采样数据与交互回调。
type OverviewProps struct {
	Snapshot          service.Snapshot
	AllNamespaces     string
	OverviewNamespace *string
	MetricPeriod      *string
	Samples           []service.UsageSample
	MetricsErr        string
	Demo              bool
	Progress          float32
	EventTargetRoute  func(ev corev1.Event) string
	OnOpenPage        func(route string)
	OnOpenPods        func(namespace string)
}

func inScope(ns, selected, allNS string) bool {
	return selected == "" || selected == allNS || ns == selected
}

// RenderOverview 渲染集群概览页面。
func RenderOverview(c *ui.Context, p *kit.Palette, props OverviewProps) {
	progress := props.Progress
	selectedNS := *props.OverviewNamespace
	count := func(n int) int { return int(float64(n)*float64(progress) + .5) }
	type phaseStat struct {
		phase corev1.PodPhase
		label string
		color ui.Color
		count int
	}
	phases := []phaseStat{
		{phase: corev1.PodRunning, label: "Running", color: p.HealthRunning},
		{phase: corev1.PodPending, label: "Pending", color: p.HealthPending},
		{phase: corev1.PodFailed, label: "Failed", color: p.HealthFailed},
		{phase: corev1.PodSucceeded, label: "Completed", color: p.Mute},
		{phase: corev1.PodUnknown, label: "Unknown", color: p.Mute},
	}
	pods, ready, warnings, deployments, available := 0, 0, 0, 0, 0
	for _, pod := range props.Snapshot.Pods {
		if !inScope(pod.Namespace, selectedNS, props.AllNamespaces) {
			continue
		}
		pods++
		index := len(phases) - 1
		for i, phase := range phases {
			if pod.Status.Phase == phase.phase {
				index = i
				break
			}
		}
		phases[index].count++
		if domain.PodProblem(pod) {
			warnings++
		}
	}
	for _, node := range props.Snapshot.Nodes {
		if domain.NodeReady(node) {
			ready++
		} else {
			warnings++
		}
	}
	deploymentCount, deploymentStatus := "—", i18n.T("数据不可用")
	if props.Snapshot.Deployments != nil {
		for _, dep := range props.Snapshot.Deployments.Items {
			if inScope(dep.Namespace, selectedNS, props.AllNamespaces) {
				deployments++
				if dep.Status.AvailableReplicas > 0 {
					available++
				}
			}
		}
		deploymentCount, deploymentStatus = strconv.Itoa(count(deployments)), fmt.Sprintf(i18n.T("%d 个可用"), count(available))
	}
	warningStatus, warningColor := i18n.T("需要关注"), p.Signal
	if warnings == 0 {
		warningStatus, warningColor = i18n.T("无待处理问题"), p.Good
	}
	nodeStatus, nodeColor := fmt.Sprintf(i18n.T("%d 个未就绪"), count(len(props.Snapshot.Nodes))-count(ready)), p.Warn
	switch {
	case len(props.Snapshot.Nodes) == 0:
		nodeStatus, nodeColor = i18n.T("暂无节点"), p.Mute
	case ready == len(props.Snapshot.Nodes):
		nodeStatus, nodeColor = i18n.T("所有节点已就绪"), p.Good
	}

	ui.Box(c).Fill().Children(func() {
		ui.Scroll(c).Fill().Padding(14, 20, 16, 20).ScrollbarInsets(14, 0, 0).Gap(15).Children(func() {
			ui.Row(c).Gap(12).AlignItems(ui.End).Shrink(0).Children(func() {
				ui.Column(c).Gap(5).Grow(1).MinWidth(0).Children(func() {
					ui.Text(c, i18n.T("概览")).FontSize(28).FontWeight(700).TextColor(p.Ink)
					ui.Text(c, i18n.T("监控和管理 Kubernetes 集群")).FontSize(13).TextColor(p.Mute)
				})
				kit.DropDown(c, p, props.MetricPeriod, []string{"最近 15 分钟", "最近 30 分钟", "最近 1 小时"}, i18n.T("指标时间范围"), kit.FigClock)
				namespaces := []string{props.AllNamespaces}
				for _, ns := range props.Snapshot.Namespaces {
					namespaces = append(namespaces, ns.Name)
				}
				kit.DropDown(c, p, props.OverviewNamespace, namespaces, i18n.T("概览命名空间"))
			})
			ui.Row(c).Wrap().Gap(15).Shrink(0).AlignItems(ui.Stretch).Children(func() {
				metricCard(c, p, props, 0, kit.FigKPINode, i18n.T("节点"), fmt.Sprintf("%d / %d", count(ready), count(len(props.Snapshot.Nodes))), nodeStatus, nodeColor, "/nodes")
				metricCard(c, p, props, 1, kit.FigKPIPod, "Pod", strconv.Itoa(count(pods)), fmt.Sprintf(i18n.T("%d 个运行中"), count(phases[0].count)), p.Good, "/pods")
				metricCard(c, p, props, 2, kit.FigKPIDeployment, i18n.T("部署"), deploymentCount, deploymentStatus, p.Good, "/deployments")
				metricCard(c, p, props, 3, kit.FigKPIWarning, i18n.T("警告"), strconv.Itoa(count(warnings)), warningStatus, warningColor, "/attention")
			})
			ui.Row(c).Wrap().Gap(15).Shrink(0).AlignItems(ui.Stretch).Children(func() {
				utilizationCard(c, p, props)
				capacityCard(c, p, props)
			})
			ui.Row(c).Wrap().Gap(15).Shrink(0).AlignItems(ui.Stretch).Children(func() {
				kit.DashboardCard(c, ui.Column(c), p).Basis(380).Grow(696).MinHeight(268).Gap(11).Children(func() {
					kit.DashboardHeading(c, p, i18n.T("工作负载健康"), func() {
						ui.Text(c, fmt.Sprintf(i18n.T("%d 个 Pod"), pods)).FontSize(11).TextColor(p.Mute)
					})
					ui.Row(c).Height(8).Gap(2).Radius(4).Background(p.Track).AlignItems(ui.Stretch).Children(func() {
						for _, phase := range phases {
							if phase.count > 0 {
								ui.Box(c).Basis(0).Grow(float32(phase.count)).Radius(4).Background(phase.color).Opacity(progress)
							}
						}
					})
					ui.Column(c).Gap(6).Children(func() {
						for i, phase := range phases {
							if i < 3 || phase.count > 0 {
								kit.StatusRow(c, p, phase.label, phase.color, strconv.Itoa(phase.count))
							}
						}
					})
					ui.Box(c).Height(1).Background(p.Hair2).Margin(2, 0)
					nodeRequests(c, p, props)
				})
				recentEventsCard(c, p, props)
			})
		})
		kit.ScrollEdgeTop(c, p, 20)
	})
}

func metricCard(c *ui.Context, p *kit.Palette, props OverviewProps, index int, icon kit.ThemeIcon, title, value, status string, col ui.Color, route string) {
	b := kit.DashboardCard(c, ui.ButtonBase(c.Key(route)), p).Basis(145).MinHeight(152).AlignItems(ui.Start).Justify(ui.Start).Gap(5).Label(i18n.T("查看") + title)
	if b.Hovered() {
		b.Background(p.Paper2)
	}
	b.OnClick(func() {
		if route == "/pods" && props.OnOpenPods != nil {
			ns := ""
			if *props.OverviewNamespace != props.AllNamespaces {
				ns = *props.OverviewNamespace
			}
			props.OnOpenPods(ns)
			return
		}
		if props.OnOpenPage != nil {
			props.OnOpenPage(route)
		}
	}).Children(func() {
		ui.Row(c).Size(40, 40).Shrink(0).Background(p.KPI[index]).Radius(9).Center().Children(func() {
			icon.Draw(c, p, 23)
		})
		ui.Text(c, title).FontSize(13).FontWeight(500).TextColor(p.Mute)
		ui.Text(c, value).FontSize(36).FontWeight(700).FontFeatures("tnum").TextColor(p.Ink).NoWrap()
		ui.Text(c, status).FontSize(12).TextColor(col).SingleLine()
	})
}

func utilizationCard(c *ui.Context, p *kit.Palette, props OverviewProps) {
	period := *props.MetricPeriod
	span := 60
	switch period {
	case "最近 15 分钟":
		span = 15
	case "最近 30 分钟":
		span = 30
	}
	window := time.Duration(span) * time.Minute
	samples := props.Samples
	if len(samples) > 0 {
		start := samples[len(samples)-1].At.Add(-window)
		for samples[0].At.Before(start) {
			samples = samples[1:]
		}
	}
	n := len(samples)
	kit.DashboardCard(c, ui.Column(c), p).Basis(380).Grow(696).Height(244).Gap(10).Children(func() {
		kit.DashboardHeading(c, p, i18n.T("资源利用率"), func() {
			switch {
			case props.Demo:
				ui.Text(c, i18n.T("演示 · ")+i18n.T(period)).FontSize(11).TextColor(p.Mute)
			case props.MetricsErr != "":
				ui.Text(c, i18n.T("采样中断")).FontSize(11).TextColor(p.Warn).Tooltip(props.MetricsErr)
			case n >= 2 && samples[n-1].At.Sub(samples[0].At) < window:
				ui.Text(c, fmt.Sprintf(i18n.T("已采集 %d 个点"), n)).FontSize(11).TextColor(p.Mute)
			}
		})
		if n < 2 {
			if props.MetricsErr != "" {
				ui.Column(c).FillWidth().Grow(1).Children(func() {
					ui.Text(c, props.MetricsErr).FontSize(12.5).TextColor(p.Mute).Padding(32, 0).TextAlign(ui.Center).FillWidth().MaxLines(3).Ellipsis("…").Tooltip(props.MetricsErr)
				})
			} else if n == 1 {
				sample := samples[0]
				kit.PanelNote(c, p, fmt.Sprintf(i18n.T("CPU %.1f%%  ·  内存 %.1f%%，下一次采样后显示趋势"), sample.CPU*100, sample.Mem*100), p.Mute)
			} else {
				kit.PanelNote(c, p, i18n.T("正在采集指标…"), p.Mute)
			}
			return
		}
		xs, cpu, mem := make([]float32, n), make([]float32, n), make([]float32, n)
		for i, s := range samples {
			xs[i] = 1 - float32(samples[n-1].At.Sub(s.At))/float32(window)
			cpu[i], mem[i] = float32(s.CPU), float32(s.Mem)
		}
		axes := chart.Axes{
			Left:  []chart.Tick{{At: 0, Label: "0%"}, {At: .25, Label: "25%"}, {At: .5, Label: "50%"}, {At: .75, Label: "75%"}, {At: 1, Label: "100%"}},
			Label: func(_ chart.Side, t chart.Tick) { ui.Text(c, t.Label).FontSize(10).TextColor(p.Mute).NoWrap() },
		}
		for i := 0; i < 4; i++ {
			label := fmt.Sprintf(i18n.T("%d 分钟前"), span-i*span/3)
			if i == 3 {
				label = i18n.T("现在")
			}
			axes.Bottom = append(axes.Bottom, chart.Tick{At: float32(i) / 3, Label: label})
		}
		progress := props.Progress
		chart.Plot(c, axes, func(area ui.Element) {
			area.Draw(func(pt *ui.Painter, r ui.Rect) {
				visible := r
				visible.W *= xs[0] + progress*(1-xs[0])
				visible.Y -= 1
				visible.H += 2
				pt.Clip(visible, 0, func() {
					pt.FillPathGradient(chart.Area(r, xs, nil, cpu, chart.CurveMonotone), ui.LinearGradient{
						From: p.Green.Alpha(.23), To: p.Green.Alpha(0), Angle: 180,
					})
					pt.StrokePath(chart.Line(r, xs, cpu, chart.CurveMonotone), 2, p.Green)
					pt.StrokePath(chart.Line(r, xs, mem, chart.CurveMonotone), 2, p.Blue)
				})
			})
		}).Grow(1).Margin(5, 16, 1, 0).Gap(9).Label(i18n.T("CPU 和内存趋势"))
		ui.Row(c).Gap(18).Children(func() {
			for _, item := range []struct {
				label string
				color ui.Color
			}{{"CPU", p.Green}, {i18n.T("内存"), p.Blue}} {
				ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
					kit.Dot(c, item.color)
					ui.Text(c, item.label).FontSize(11).TextColor(p.Mute)
				})
			}
		})
	})
}

func capacityCard(c *ui.Context, p *kit.Palette, props OverviewProps) {
	kit.DashboardCard(c, ui.Column(c), p).Basis(280).Grow(490).Height(244).Gap(10).Children(func() {
		kit.DashboardHeading(c, p, i18n.T("集群容量"), func() {})
		if len(props.Snapshot.Nodes) == 0 {
			kit.PanelNote(c, p, i18n.T("暂无节点数据"), p.Mute)
			return
		}
		var reqC, reqM int64
		for _, pod := range props.Snapshot.Pods {
			if pod.Spec.NodeName == "" || pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed {
				continue
			}
			reqC += domain.PodCPURequest(pod)
			reqM += domain.PodMemRequest(pod)
		}
		allocC, allocM := domain.ClusterAllocatable(props.Snapshot.Nodes)
		ui.Row(c).Gap(12).AlignItems(ui.Center).Grow(1).Children(func() {
			kit.CapacityRing(c, p, i18n.T("CPU 请求"), domain.MilliCores(reqC)+" / "+domain.MilliCores(allocC)+i18n.T(" 核"), domain.PctOf(reqC, allocC), p.Green, props.Progress)
			kit.CapacityRing(c, p, i18n.T("内存请求"), domain.GiBs(reqM)+" / "+domain.GiBs(allocM)+" GiB", domain.PctOf(reqM, allocM), p.Blue, props.Progress)
		})
	})
}

func nodeRequests(c *ui.Context, p *kit.Palette, props OverviewProps) {
	nodes := props.Snapshot.Nodes
	ui.Column(c).Gap(7).Grow(1).MinHeight(0).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, i18n.T("节点资源")).FontSize(13).FontWeight(600).TextColor(p.Ink2).SingleLine().Grow(1)
			ui.Text(c, i18n.T("CPU 请求 / 可分配")).FontSize(11).TextColor(p.Mute).NoWrap()
			if len(nodes) > 3 {
				ui.ButtonBase(c).Label(i18n.T("查看全部节点")).OnClick(func() {
					if props.OnOpenPage != nil {
						props.OnOpenPage("/nodes")
					}
				}).Children(func() {
					ui.Text(c, fmt.Sprintf(i18n.T("共 %d 个 ↗"), len(nodes))).FontSize(11).TextColor(p.Good).NoWrap()
				})
			}
		})
		if len(nodes) == 0 {
			ui.Text(c, i18n.T("暂无节点数据")).FontSize(12).TextColor(p.Mute)
			return
		}
		requests := make(map[string]int64)
		for _, pod := range props.Snapshot.Pods {
			if pod.Spec.NodeName == "" || pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed {
				continue
			}
			requests[pod.Spec.NodeName] += domain.PodCPURequest(pod)
		}
		type nodeStat struct {
			node  corev1.Node
			pct   float32
			label string
			ready bool
		}
		stats := make([]nodeStat, len(nodes))
		for i, node := range nodes {
			pct, label := float32(0), "—"
			if capacity := node.Status.Allocatable.Cpu().MilliValue(); capacity > 0 {
				pct = 100 * float32(requests[node.Name]) / float32(capacity)
				label = fmt.Sprintf("%.0f%%", pct*props.Progress)
			}
			stats[i] = nodeStat{node: node, pct: pct, label: label, ready: domain.NodeReady(node)}
		}
		for i := 1; i < len(stats); i++ {
			for j := i; j > 0; j-- {
				aReady, bReady := stats[j-1].ready, stats[j].ready
				swap := (!bReady && aReady) || (aReady == bReady && stats[j].pct > stats[j-1].pct)
				if !swap {
					break
				}
				stats[j-1], stats[j] = stats[j], stats[j-1]
			}
		}
		for _, st := range stats[:min(len(stats), 3)] {
			barCol := p.Green
			nameCol := p.Mute
			if !st.ready {
				barCol = p.Signal
				nameCol = p.Signal
			}
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Grow(4).Basis(0).MinWidth(0).Children(func() {
					if !st.ready {
						kit.Dot(c, p.Signal)
					}
					kit.Clip(ui.Text(c, st.node.Name).FontSize(12).TextColor(nameCol)).Tooltip(st.node.Name)
				})
				ui.Box(c).Grow(5).Basis(0).Height(7).Radius(4).Background(p.Track).Children(func() {
					ui.Box(c).WidthPercent(min(100, st.pct) * props.Progress).Height(7).Radius(4).Background(barCol)
				})
				val := st.label
				valCol := p.Ink
				if !st.ready {
					val = i18n.T("未就绪")
					valCol = p.Signal
				}
				ui.Text(c, val).FontSize(12).FontFeatures("tnum").TextColor(valCol).Width(42).TextAlign(ui.End).NoWrap()
			})
		}
	})
}

func recentEventsCard(c *ui.Context, p *kit.Palette, props OverviewProps) {
	var events [4]*corev1.Event
	n := 0
	for i := range props.Snapshot.Events {
		if inScope(props.Snapshot.Events[i].Namespace, *props.OverviewNamespace, props.AllNamespaces) {
			events[n] = &props.Snapshot.Events[i]
			n++
			if n == len(events) {
				break
			}
		}
	}
	kit.DashboardCard(c, ui.Column(c), p).Basis(280).Grow(490).MinHeight(268).Gap(12).Children(func() {
		kit.DashboardHeading(c, p, i18n.T("最近事件"), func() {
			ui.ButtonBase(c).Label(i18n.T("查看全部事件")).OnClick(func() {
				if props.OnOpenPage != nil {
					props.OnOpenPage("/events")
				}
			}).Children(func() {
				ui.Text(c, i18n.T("查看全部 ↗")).FontSize(11).TextColor(p.Good).NoWrap()
			})
		})
		if n == 0 {
			ui.Text(c, i18n.T("暂无事件")).FontSize(12).TextColor(p.Mute)
		}
		ui.Column(c).Grow(1).MinHeight(0).Justify(ui.SpaceBetween).Children(func() {
			for _, ev := range events[:n] {
				recentEventRow(c, p, props, *ev)
			}
		})
	})
}

func recentEventRow(c *ui.Context, p *kit.Palette, props OverviewProps, ev corev1.Event) {
	icon, bg := kit.FigCheck, p.KPI[0]
	switch ev.Type {
	case "Warning":
		icon, bg = kit.FigWarning, p.Card.Mix(p.Warn, .15)
	case "Error":
		icon, bg = kit.FigError, p.KPI[3]
	}
	title := ev.Reason
	if title == "" || title == ev.Type {
		title = ev.Message
	}
	route := ""
	if props.EventTargetRoute != nil {
		route = props.EventTargetRoute(ev)
	}
	if route == "" {
		route = "/events"
	}
	row := ui.ButtonBase(c).Row().MinHeight(38).Shrink(0).Gap(10).AlignItems(ui.Center).
		Padding(4, 6).Margin(-4, -6).Radius(8).Label(title + " " + ev.InvolvedObject.Name)
	if row.Hovered() {
		row.Background(p.Hover)
	}
	row.OnClick(func() {
		if props.OnOpenPage != nil {
			props.OnOpenPage(route)
		}
	}).Children(func() {
		ui.Row(c).Size(34, 34).Shrink(0).Center().Radius(7).Background(bg).Children(func() {
			icon.Draw(c, p, 18)
		})
		ui.Column(c).Gap(3).Grow(1).MinWidth(0).Children(func() {
			kit.Clip(ui.Text(c, title).FontSize(13).FontWeight(600).TextColor(p.Ink)).Tooltip(ev.Message)
			kit.Clip(ui.Text(c, ev.InvolvedObject.Name).FontSize(11).TextColor(p.Mute))
		})
		ui.Text(c, kit.HumanAge(domain.EventTime(ev))).FontSize(11).TextColor(p.Mute).NoWrap()
	})
}
