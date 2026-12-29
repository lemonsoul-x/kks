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
				healthCard := kit.DashboardCard(c, ui.Column(c.Key("工作负载健康")), p).Basis(380).Grow(696).MinHeight(268).Gap(11)
				hoveredPhase := ui.Local(healthCard, "悬停阶段", func() int { return -1 })
				activePhase := *hoveredPhase
				healthCard.Children(func() {
					nextHovered := -1
					kit.DashboardHeading(c, p, i18n.T("工作负载健康"), func() {
						ui.Text(c, fmt.Sprintf(i18n.T("%d 个 Pod"), pods)).FontSize(11).TextColor(p.Mute)
					})
					ui.Row(c).Height(8).Gap(2).Radius(4).Background(p.Track).AlignItems(ui.Stretch).Children(func() {
						for i, phase := range phases {
							if phase.count > 0 {
								seg := ui.Box(c.Key(phase.label)).Basis(0).Grow(float32(phase.count)).Radius(4).Background(phase.color)
								if seg.Hovered() {
									nextHovered = i
								}
								isHot := activePhase == i
								isDim := activePhase >= 0 && activePhase != i
								var hotTarget, dimTarget float32
								if isHot {
									hotTarget = 1
								}
								if isDim {
									dimTarget = 1
								}
								hot := seg.AnimateTo("段高亮", hotTarget, overviewIconColorMotion)
								dim := seg.AnimateTo("段变淡", dimTarget, overviewIconColorMotion)
								seg.Opacity(progress * (1 - .48*dim))
								if hot > .005 {
									seg.Shadow(0, 2, 8, 0, phase.color.Alpha(.34*hot))
								}
								if !c.Preferences().ReduceMotion {
									lift := seg.AnimateTo("段缩放", hotTarget, overviewBarHoverMotion)
									if lift != 0 {
										seg.TransformOrigin(.5, .5).Scale(1, max(float32(0.85), 1+.45*lift))
									}
								}
							}
						}
					})
					ui.Column(c).Gap(6).Children(func() {
						for i, phase := range phases {
							if i < 3 || phase.count > 0 {
								row := ui.Row(c.Key(phase.label)).AlignItems(ui.Center).Gap(8).
									Padding(3, 6).Margin(-3, -6).Radius(6)
								if row.Hovered() {
									nextHovered = i
								}
								isHot := activePhase == i
								var hotTarget float32
								if isHot {
									hotTarget = 1
								}
								hot := row.AnimateTo("行高亮", hotTarget, overviewIconColorMotion)
								if hot > .005 {
									row.Background(p.Hover.Alpha(hot))
								}
								row.Children(func() {
									var dotPose ui.Pose
									if isHot && !c.Preferences().ReduceMotion {
										dotPose = ui.Pose{Scale: 1.35}
									}
									dot := kit.Dot(c, phase.color).TransformOrigin(.5, .5).AnimatePose(dotPose, overviewIconBadgeMotion)
									if hot > .005 {
										dot.Shadow(0, 0, 6, 0, phase.color.Alpha(.45*hot))
									}
									ui.Text(c, phase.label).FontSize(12).TextColor(p.Ink2.Mix(p.Ink, hot)).Grow(1)
									ui.Text(c, strconv.Itoa(phase.count)).FontSize(13).FontWeight(600).FontFeatures("tnum").TextColor(p.Ink.Mix(phase.color, hot))
								})
							}
						}
					})
					if nextHovered != *hoveredPhase {
						*hoveredPhase = nextHovered
						c.Invalidate()
					}
					ui.Box(c).Height(1).Background(p.Hair2).Margin(2, 0)
					nodeRequests(c, p, props)
				})
				recentEventsCard(c, p, props)
			})
		})
		kit.ScrollEdgeTop(c, p, 20)
	})
}

var (
	// overviewIconBadgeMotion 控制概览页图标底盒移入时的轻弹抬升与缩放。
	overviewIconBadgeMotion = ui.Animation{Spring: ui.SpringOptions{Duration: 260 * time.Millisecond, Bounce: 0.28}}
	// overviewIconArtMotion 控制图标本体移入时的微倾与二次缩放，与底盒形成层次。
	overviewIconArtMotion = ui.Animation{Spring: ui.SpringOptions{Duration: 300 * time.Millisecond, Bounce: 0.34}}
	// overviewIconColorMotion 控制图标底色、描边与光晕的柔和过渡（减弱动态效果下仍保留）。
	overviewIconColorMotion = ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.EaseOut, NonMotion: true}
	// overviewChartFadeMotion 控制折线图十字标线、数据点与浮层卡片的显隐过渡。
	overviewChartFadeMotion = ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.EaseOut, NonMotion: true}
	// overviewChartCursorMotion 控制折线图选中标线与高亮圆点在采样点间的丝滑跟手移动。
	overviewChartCursorMotion = ui.Animation{Spring: ui.SpringOptions{Duration: 180 * time.Millisecond, Bounce: 0.10}}
	// overviewBarHoverMotion 控制健康状态条与节点资源条移入时的弹性微涨。
	overviewBarHoverMotion = ui.Animation{Spring: ui.SpringOptions{Duration: 240 * time.Millisecond, Bounce: 0.24}}
)

func kpiAccent(p *kit.Palette, index int) ui.Color {
	switch index {
	case 0:
		return p.Green
	case 1:
		return p.Blue
	case 2:
		if p.Dark {
			return ui.Hex("#a584f7")
		}
		return ui.Hex("#8962e8")
	default:
		return p.HealthFailed
	}
}

func overviewIconBadge(c *ui.Context, p *kit.Palette, host ui.Element, icon kit.ThemeIcon, boxSize, iconSize, radius, lift float32, bg, accent ui.Color) {
	hovered := host.Hovered()
	var target float32
	if hovered {
		target = 1
	}
	hover := host.AnimateTo("图标悬停", target, overviewIconColorMotion)
	shadowAlpha := float32(.22)
	if p.Dark {
		shadowAlpha = .30
	}
	var badgePose, artPose ui.Pose
	if hovered && !c.Preferences().ReduceMotion {
		badgePose = ui.Pose{Y: lift, Scale: 1.08}
		artPose = ui.Pose{Scale: 1.06, Rotate: -6}
	}
	ui.Row(c).Size(boxSize, boxSize).Shrink(0).Radius(radius).Center().
		Background(bg.Mix(accent, .12*hover)).
		Border(1, accent.Alpha(.28*hover)).
		Shadow(0, 3, 10, 0, accent.Alpha(shadowAlpha*hover)).
		TransformOrigin(.5, .5).
		AnimatePose(badgePose, overviewIconBadgeMotion).
		Children(func() {
			icon.Draw(c, p, iconSize).
				TransformOrigin(.5, .5).
				AnimatePose(artPose, overviewIconArtMotion)
		})
}

func metricCard(c *ui.Context, p *kit.Palette, props OverviewProps, index int, icon kit.ThemeIcon, title, value, status string, col ui.Color, route string) {
	b := kit.DashboardCard(c, ui.ButtonBase(c.Key(route)), p).Basis(145).MinHeight(152).AlignItems(ui.Start).Justify(ui.Start).Gap(5).
		Label(i18n.T("查看") + title).
		Transition(ui.ElementTransition{Colors: true, Duration: 160 * time.Millisecond})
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
		overviewIconBadge(c, p, b, icon, 40, 23, 9, -2, p.KPI[index], kpiAccent(p, index))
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
			sel := ui.Local(area, "选中点", func() int { return -1 })
			lastIdx := ui.Local(area, "上次点", func() int { return -1 })
			wasActive := ui.Local(area, "曾激活", func() bool { return false })
			if *sel >= n {
				*sel = -1
			}
			if *lastIdx >= n {
				*lastIdx = n - 1
			}
			chart.Select(c, area, sel, xs, func(i int) string {
				s := samples[i]
				return fmt.Sprintf("%s · CPU %.1f%% · %s %.1f%%", s.At.Local().Format("15:04:05"), s.CPU*100, i18n.T("内存"), s.Mem*100)
			})
			active := *sel >= 0 && *sel < n
			if active {
				if !*wasActive {
					area.Jump("光标X", xs[*sel])
					area.Jump("光标CPU", cpu[*sel])
					area.Jump("光标内存", mem[*sel])
				}
				*lastIdx = *sel
			}
			*wasActive = active
			var showTarget float32
			if active {
				showTarget = 1
			}
			show := area.AnimateTo("悬停显隐", showTarget, overviewChartFadeMotion)
			var gx, gcpu, gmem float32
			if *lastIdx >= 0 && *lastIdx < n {
				if c.Preferences().ReduceMotion {
					gx, gcpu, gmem = xs[*lastIdx], cpu[*lastIdx], mem[*lastIdx]
				} else {
					gx = area.AnimateTo("光标X", xs[*lastIdx], overviewChartCursorMotion)
					gcpu = area.AnimateTo("光标CPU", cpu[*lastIdx], overviewChartCursorMotion)
					gmem = area.AnimateTo("光标内存", mem[*lastIdx], overviewChartCursorMotion)
				}
			}
			area.Draw(func(pt *ui.Painter, r ui.Rect) {
				visible := r
				visible.W *= xs[0] + progress*(1-xs[0])
				visible.Y -= 1
				visible.H += 2
				pt.Clip(visible, 0, func() {
					pt.FillPathGradient(chart.Area(r, xs, nil, cpu, chart.CurveMonotone), ui.LinearGradient{
						From: p.Green.Alpha(.23 + .09*show), To: p.Green.Alpha(0), Angle: 180,
					})
					stroke := 2 + .5*show
					pt.StrokePath(chart.Line(r, xs, cpu, chart.CurveMonotone), stroke, p.Green)
					pt.StrokePath(chart.Line(r, xs, mem, chart.CurveMonotone), stroke, p.Blue)
				})
			})
			if *lastIdx >= 0 && *lastIdx < n && show > .005 {
				sample := samples[*lastIdx]
				chart.RuleX(c, gx, 1).Background(p.Ink.Alpha(.18 * show)).PassThrough()
				dotScale := float32(1)
				if !c.Preferences().ReduceMotion {
					dotScale = .65 + .35*show
				}
				for _, ptItem := range []struct {
					y   float32
					col ui.Color
				}{{gcpu, p.Green}, {gmem, p.Blue}} {
					chart.Point(c, gx, ptItem.y, 18, 18).Radius(9).Background(ptItem.col.Alpha(.24*show)).
						TransformOrigin(.5, .5).Scale(dotScale, dotScale).PassThrough()
					chart.Point(c, gx, ptItem.y, 9, 9).Radius(4.5).Background(ptItem.col).Border(2, p.Card).
						Opacity(show).TransformOrigin(.5, .5).Scale(dotScale, dotScale).PassThrough()
				}
				hAlign := ui.Start
				marginL, marginR := float32(10), float32(0)
				if gx > .62 {
					hAlign = ui.End
					marginL, marginR = 0, 10
				}
				shadowAlpha := float32(.12)
				if p.Dark {
					shadowAlpha = .34
				}
				tipY := float32(0)
				if !c.Preferences().ReduceMotion {
					tipY = 4 * (1 - show)
				}
				chart.Anchor(c, gx, .96, hAlign, ui.Start, func() {
					ui.Column(c).Margin(0, marginR, 0, marginL).Padding(6, 9).Gap(3).Radius(8).
						Background(p.Sheet).Border(1, p.Hair).
						Shadow(0, 4, 14, 0, ui.RGBA(0, 0, 0, shadowAlpha*show)).
						Opacity(show).Translate(0, tipY).PassThrough().Children(func() {
						ui.Text(c, sample.At.Local().Format("15:04:05")).FontSize(10.5).FontFeatures("tnum").TextColor(p.Mute).NoWrap()
						for _, rowItem := range []struct {
							label string
							val   float64
							col   ui.Color
						}{{"CPU", sample.CPU * 100, p.Green}, {i18n.T("内存"), sample.Mem * 100, p.Blue}} {
							ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
								kit.Dot(c, rowItem.col)
								ui.Text(c, rowItem.label).FontSize(11).TextColor(p.Ink2).NoWrap()
								ui.Text(c, fmt.Sprintf("%.1f%%", rowItem.val)).FontSize(11).FontWeight(600).FontFeatures("tnum").TextColor(p.Ink).NoWrap()
							})
						}
					})
				}).PassThrough()
			}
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
			row := ui.Row(c.Key(st.node.Name)).Gap(10).AlignItems(ui.Center).Padding(3, 6).Margin(-3, -6).Radius(6)
			hovered := row.Hovered()
			var target float32
			if hovered {
				target = 1
			}
			hover := row.AnimateTo("节点悬停", target, overviewIconColorMotion)
			if hover > .005 {
				row.Background(p.Hover.Alpha(hover))
			}
			row.Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Grow(4).Basis(0).MinWidth(0).Children(func() {
					if !st.ready {
						kit.Dot(c, p.Signal)
					}
					textCol := nameCol
					if st.ready {
						textCol = p.Mute.Mix(p.Ink, hover)
					}
					kit.Clip(ui.Text(c, st.node.Name).FontSize(12).TextColor(textCol)).Tooltip(st.node.Name)
				})
				track := ui.Box(c).Grow(5).Basis(0).Height(7).Radius(4).Background(p.Track.Mix(barCol, .08*hover))
				if !c.Preferences().ReduceMotion {
					lift := row.AnimateTo("进度条缩放", target, overviewBarHoverMotion)
					if lift != 0 {
						track.TransformOrigin(.5, .5).Scale(1, max(float32(0.85), 1+.35*lift))
					}
				}
				track.Children(func() {
					fill := ui.Box(c).WidthPercent(min(100, st.pct) * props.Progress).Height(7).Radius(4).Background(barCol)
					if hover > .005 {
						fill.Shadow(0, 1, 6, 0, barCol.Alpha(.34*hover))
					}
				})
				val := st.label
				valCol := p.Ink
				if !st.ready {
					val = i18n.T("未就绪")
					valCol = p.Signal
				} else if hover > .005 {
					valCol = p.Ink.Mix(barCol, hover)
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
			for i, ev := range events[:n] {
				recentEventRow(c, p, props, i, *ev)
			}
		})
	})
}

func recentEventRow(c *ui.Context, p *kit.Palette, props OverviewProps, index int, ev corev1.Event) {
	icon, bg, accent := kit.FigCheck, p.KPI[0], p.Green
	switch ev.Type {
	case "Warning":
		icon, bg, accent = kit.FigWarning, p.Card.Mix(p.Warn, .15), p.Warn
	case "Error":
		icon, bg, accent = kit.FigError, p.KPI[3], p.HealthFailed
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
	key := string(ev.UID)
	if key == "" {
		key = fmt.Sprintf("%s/%s/%s/%d", ev.Namespace, ev.Name, ev.Reason, index)
	}
	row := ui.ButtonBase(c.Key(key)).Row().MinHeight(38).Shrink(0).Gap(10).AlignItems(ui.Center).
		Padding(4, 6).Margin(-4, -6).Radius(8).Label(title + " " + ev.InvolvedObject.Name).
		Transition(ui.ElementTransition{Colors: true, Duration: 150 * time.Millisecond})
	if row.Hovered() {
		row.Background(p.Hover)
	}
	row.OnClick(func() {
		if props.OnOpenPage != nil {
			props.OnOpenPage(route)
		}
	}).Children(func() {
		overviewIconBadge(c, p, row, icon, 34, 18, 7, 0, bg, accent)
		ui.Column(c).Gap(3).Grow(1).MinWidth(0).Children(func() {
			kit.Clip(ui.Text(c, title).FontSize(13).FontWeight(600).TextColor(p.Ink)).Tooltip(ev.Message)
			kit.Clip(ui.Text(c, ev.InvolvedObject.Name).FontSize(11).TextColor(p.Mute))
		})
		ui.Text(c, kit.HumanAge(domain.EventTime(ev))).FontSize(11).TextColor(p.Mute).NoWrap()
	})
}
