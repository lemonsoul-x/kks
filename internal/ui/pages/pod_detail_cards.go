package pages

import (
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"
	corev1 "k8s.io/api/core/v1"

	"kks/internal/domain"
	"kks/internal/i18n"
	"kks/internal/service"
	"kks/internal/ui/kit"
)

// PodStatusColor 根据 Pod 严重度返回对应语义色。
func PodStatusColor(p *kit.Palette, pod corev1.Pod) ui.Color {
	switch domain.PodRank(&pod) {
	case 4:
		return p.Mute
	case 3:
		return p.Good
	case 2:
		return p.Key
	case 1:
		return p.Warn
	default:
		return p.Signal
	}
}

// PodContainerRow 渲染单个容器的状态摘要行（名称、镜像、退出说明、探针、重启与就绪态）。
func PodContainerRow(c *ui.Context, p *kit.Palette, pod corev1.Pod, cs corev1.ContainerStatus) {
	st := domain.ContainerStateText(cs)
	col := p.Good
	if st == "—" {
		st = i18n.T("等待上报")
		col = p.Mute
	} else if st != "Running" {
		col = p.Signal
	} else if !cs.Ready {
		col = p.Warn
	}
	ct := domain.SpecContainerOf(pod, cs.Name)
	image := cs.Image
	if image == "" && ct != nil {
		image = ct.Image
	}
	ready, readyCol := i18n.T("未就绪"), p.Warn
	if cs.Ready {
		ready, readyCol = i18n.T("就绪"), p.Good
	}
	if t := cs.State.Terminated; t != nil && t.ExitCode == 0 && t.Signal == 0 && (t.Reason == "" || t.Reason == "Completed") {
		col, ready, readyCol = p.Mute, i18n.T("已完成"), p.Mute
	} else if pod.Status.Phase == corev1.PodSucceeded && cs.State.Terminated == nil {
		col, readyCol = p.Mute, p.Mute
	}
	ui.Row(c).Gap(16).AlignItems(ui.Center).Padding(8, 0).Children(func() {
		ui.Column(c).Gap(4).Grow(1).MinWidth(0).Children(func() {
			ui.Text(c, cs.Name).FontSize(13).FontWeight(600).TextColor(p.Ink).SingleLine()
			ui.Text(c, image).FontSize(11.5).TextColor(p.Mute).SingleLine().TruncateMiddle().Tooltip(image)
			if note := domain.ContainerNote(cs); note != "" {
				line := ui.Text(c, note).FontSize(11.5).TextColor(col).SingleLine().Tooltip(note)
				if col == p.Signal {
					line.AlignSelf(ui.Start).MaxWidthPercent(100).Padding(4, 8).Radius(6).
						FontWeight(500).Background(p.Card.Mix(col, .10))
				}
			}
			if last, tip := domain.LastStateText(cs, kit.HumanAge); last != "" {
				lastCol := p.Mute
				lastWeight := 400
				if t := cs.LastTerminationState.Terminated; t != nil && t.ExitCode != 0 {
					lastCol, lastWeight = p.Warn, 500
					if t.Reason == "OOMKilled" || t.Reason == "Error" {
						lastCol = p.Signal
					}
				}
				kit.Clip(ui.Text(c, last).FontSize(11.5).FontWeight(lastWeight).TextColor(lastCol)).Tooltip(tip)
			}
			if ct != nil {
				if probes, tip := domain.ProbeLine(ct); probes != "" {
					kit.Clip(ui.Text(c, probes).FontSize(11.5).TextColor(p.Mute)).Tooltip(tip)
				}
			}
		})
		ui.Column(c).MaxWidth(200).Shrink(0).Clip().AlignItems(ui.End).Children(func() { kit.Tag(c, p, st, col).Tooltip(st) })
		ui.Text(c, i18n.T("重启 ")+strconv.Itoa(int(cs.RestartCount))).FontSize(12).FontFeatures("tnum").TextColor(p.Ink2).Width(64).Shrink(0).NoWrap().TextAlign(ui.End)
		ui.Row(c).Width(56).Shrink(0).Gap(6).AlignItems(ui.Center).Children(func() {
			kit.Dot(c, readyCol)
			ui.Text(c, ready).FontSize(12).TextColor(p.Ink2).NoWrap()
		})
	})
}

var podCondRank = map[corev1.PodConditionType]int{
	corev1.PodReady: 0, corev1.ContainersReady: 1, corev1.PodInitialized: 2, corev1.PodScheduled: 3,
}

// PodConditionsCard 渲染 Pod 状态条件卡片。
func PodConditionsCard(c *ui.Context, p *kit.Palette, pod *corev1.Pod) {
	conds := append([]corev1.PodCondition(nil), pod.Status.Conditions...)
	sort.SliceStable(conds, func(i, j int) bool { return podCondRank[conds[i].Type] < podCondRank[conds[j].Type] })
	kit.Card(c, p, i18n.T("Pod 状态条件"), func() {
		if len(conds) == 0 {
			ui.Text(c, i18n.T("尚未上报 Pod 状态条件")).FontSize(12).TextColor(p.Mute)
		}
		for _, cond := range conds {
			podCondRow(c, p, *pod, cond)
		}
	})
}

func podCondRow(c *ui.Context, p *kit.Palette, pod corev1.Pod, cond corev1.PodCondition) {
	var col ui.Color
	switch cond.Status {
	case corev1.ConditionTrue:
		col = p.Good
	case corev1.ConditionUnknown:
		col = p.Warn
	default:
		col = p.Signal
		if pod.Status.Phase == corev1.PodSucceeded {
			col = p.Mute
		}
	}
	age := ""
	if !cond.LastTransitionTime.IsZero() {
		age = kit.HumanAge(cond.LastTransitionTime.Time)
	}
	ui.Column(c).Gap(2).Padding(3, 0).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			kit.Dot(c, col)
			kit.Clip(ui.Text(c, string(cond.Type)).FontSize(12.5).FontWeight(600).TextColor(p.Ink)).Width(168).Shrink(0).Tooltip(string(cond.Type))
			ui.Text(c, string(cond.Status)).FontSize(12).FontFeatures("tnum").TextColor(p.Mute).Width(48).Shrink(0)
			ui.Text(c, age).FontSize(12).FontFeatures("tnum").TextColor(p.Ink2).Width(64).Shrink(0).Tooltip(kit.ExactTime(cond.LastTransitionTime.Time))
			if cond.Reason != "" {
				ui.Row(c).Grow(1).MinWidth(0).ClipX().Children(func() {
					kit.Tag(c, p, cond.Reason, col).Tooltip(cond.Reason)
				})
			}
		})
		if cond.Message != "" {
			ui.Text(c, cond.Message).FontSize(11.5).TextColor(p.Mute).MaxLines(1).Ellipsis("…").Tooltip(cond.Message).Padding(0, 0, 0, 20)
		}
	})
}

// PodSchedulingCard 渲染 Pod 调度与运行时参数卡片。
func PodSchedulingCard(c *ui.Context, p *kit.Palette, pod *corev1.Pod) {
	s := pod.Spec
	prio := ""
	if s.PriorityClassName != "" {
		prio = s.PriorityClassName
	} else if s.Priority != nil {
		prio = strconv.Itoa(int(*s.Priority))
	}
	grace := ""
	if s.TerminationGracePeriodSeconds != nil {
		grace = strconv.FormatInt(*s.TerminationGracePeriodSeconds, 10) + i18n.T(" 秒")
	}
	kit.Card(c, p, i18n.T("调度"), func() {
		ui.Column(c).Gap(12).Children(func() {
			kit.FactRow(c, func() {
				kit.Fact(c, p, i18n.T("调度器"), s.SchedulerName, p.Ink)
				kit.Fact(c, p, i18n.T("优先级"), prio, p.Ink)
				kit.Fact(c, p, i18n.T("DNS 策略"), string(s.DNSPolicy), p.Ink)
				kit.Fact(c, p, i18n.T("终止宽限期"), grace, p.Ink)
			})
			if s.RuntimeClassName != nil {
				kit.KVLine(c, p, i18n.T("运行时类"), *s.RuntimeClassName)
			}
			var hosts []string
			if s.HostNetwork {
				hosts = append(hosts, i18n.T("网络"))
			}
			if s.HostPID {
				hosts = append(hosts, "PID")
			}
			if s.HostIPC {
				hosts = append(hosts, "IPC")
			}
			if len(hosts) > 0 {
				kit.KVLine(c, p, i18n.T("与宿主机共享的命名空间"), strings.Join(hosts, " / "))
			}
			for _, k := range kit.SortedKeys(s.NodeSelector) {
				kit.KVLine(c, p, i18n.T("节点标签要求 ")+k, s.NodeSelector[k])
			}
			for _, t := range s.Tolerations {
				kit.KVLineWithTip(c, p, i18n.T("节点污点容忍规则"), domain.TolerationText(t), domain.TolerationHint(t))
			}
		})
	})
}

// PodMetricPlot 绘制 Pod 指标趋势折线图/阶梯图。
func PodMetricPlot(c *ui.Context, p *kit.Palette, now time.Time, span time.Duration, xs, ys, other []float32, col ui.Color, steps bool) {
	curve := chart.CurveLinear
	if steps {
		curve = chart.CurveStepAfter
	}
	axes := chart.Axes{
		Bottom: []chart.Tick{
			{At: 0, Label: now.Add(-span).Format("15:04")},
			{At: 1, Label: now.Format("15:04")},
		},
		Label: func(_ chart.Side, t chart.Tick) {
			ui.Text(c, t.Label).FontSize(10).TextColor(p.Mute).NoWrap()
		},
	}
	chart.Plot(c, axes, func(area ui.Element) {
		area.Draw(func(pt *ui.Painter, r ui.Rect) {
			for j := 0; j <= 4; j++ {
				y := r.Y + r.H*float32(j)/4
				pt.Line(r.X, y, r.X+r.W, y, 1, p.Hair2)
			}
			pt.FillPathGradient(chart.Area(r, xs, nil, ys, curve), ui.LinearGradient{From: col.Alpha(.2), To: col.Alpha(0), Angle: 180})
			pt.StrokePath(chart.Line(r, xs, ys, curve), 2, col)
			if other != nil {
				pt.StrokePath(chart.Line(r, xs, other, curve), 2, p.Blue)
			}
		})
	}).Height(148).Margin(2, 14, 0, 14)
}

// PodAuditProps 传入 Pod 审计面板所需的上下文与审计条目。
type PodAuditProps struct {
	ContextLabel string
	PodKey       string
	Entries      []service.AuditEntry
}

// RenderPodAudit 渲染 Pod 详情页「审计」页签。
func RenderPodAudit(c *ui.Context, p *kit.Palette, props PodAuditProps) {
	ui.Column(c).Padding(16, 20).Gap(6).Children(func() {
		kit.DashboardHeading(c, p, i18n.T("操作记录"), func() {
			if props.ContextLabel != "" {
				ui.Text(c, props.ContextLabel).FontSize(12).TextColor(p.Mute).SingleLine().MaxWidthPercent(65).Tooltip(i18n.T("当前上下文和凭据名称"))
			}
		})
		ui.Text(c, i18n.T("仅显示本次连接中 KKS 对该名称的操作，最多 50 条。")).FontSize(12).TextColor(p.Mute)
	})
	ui.Scroll(c).Grow(1).MinHeight(0).Padding(0, 20).Children(func() {
		n := 0
		for _, e := range slices.Backward(props.Entries) {
			if e.Key != props.PodKey {
				continue
			}
			ui.Row(c).Height(42).Gap(16).AlignItems(ui.Center).Children(func() {
				ui.Text(c, e.At.Format("01-02 15:04:05")).FontSize(12).TextColor(p.Mute)
				action, container, _ := strings.Cut(e.Action, " · ")
				label := i18n.T(action)
				if container != "" {
					label += " · " + container
				}
				ui.Text(c, label).FontSize(13).TextColor(p.Ink).Grow(1).SingleLine()
				if e.Failed {
					kit.Tag(c, p, i18n.T("失败"), p.Signal)
				} else {
					kit.Tag(c, p, i18n.T("成功"), p.Good)
				}
			})
			n++
			if n == 50 {
				break
			}
		}
		if n == 0 {
			kit.PanelNote(c, p, i18n.T("暂无操作记录"), p.Mute)
		}
	})
}
