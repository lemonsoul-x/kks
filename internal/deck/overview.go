package deck

import (
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"

	"kks/internal/i18n"
	"kks/internal/k8s"
)

func (a *app) allOverviewNamespaces() bool {
	return a.overviewNamespace == allNamespaces || a.overviewNamespace == ""
}

func (a *app) inOverviewNamespace(namespace string) bool {
	return a.allOverviewNamespaces() || namespace == a.overviewNamespace
}

func (a *app) overview(c *ui.Context, p *pal, progress float32) {
	count := func(n int) int { return int(float64(n)*float64(progress) + .5) }
	type phaseStat struct {
		phase corev1.PodPhase
		label string
		color ui.Color
		count int
	}
	phases := []phaseStat{
		{phase: corev1.PodRunning, label: "Running", color: p.healthRunning},
		{phase: corev1.PodPending, label: "Pending", color: p.healthPending},
		{phase: corev1.PodFailed, label: "Failed", color: p.healthFailed},
		{phase: corev1.PodSucceeded, label: "Completed", color: p.mute},
		{phase: corev1.PodUnknown, label: "Unknown", color: p.mute},
	}
	pods, ready, warnings, deployments, available := 0, 0, 0, 0, 0
	for _, pod := range a.pods {
		if !a.inOverviewNamespace(pod.Namespace) {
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
		if podProblem(pod) {
			warnings++
		}
	}
	for _, node := range a.nodes {
		if nodeReady(node) {
			ready++
		} else {
			warnings++
		}
	}
	deploymentCount, deploymentStatus := "—", i18n.T("数据不可用")
	if a.deployments != nil {
		for _, dep := range a.deployments.Items {
			if a.inOverviewNamespace(dep.Namespace) {
				deployments++
				if dep.Status.AvailableReplicas > 0 {
					available++
				}
			}
		}
		deploymentCount, deploymentStatus = strconv.Itoa(count(deployments)), fmt.Sprintf(i18n.T("%d 个可用"), count(available))
	}
	warningStatus, warningColor := i18n.T("需要关注"), p.signal
	if warnings == 0 {
		warningStatus, warningColor = i18n.T("无待处理问题"), p.good
	}
	nodeStatus, nodeColor := fmt.Sprintf(i18n.T("%d 个未就绪"), count(len(a.nodes))-count(ready)), p.warn
	switch {
	case len(a.nodes) == 0:
		nodeStatus, nodeColor = i18n.T("暂无节点"), p.mute
	case ready == len(a.nodes):
		nodeStatus, nodeColor = i18n.T("所有节点已就绪"), p.good
	}

	ui.Scroll(c).Fill().Padding(14, 20, 16, 20).Gap(15).Children(func() {
		ui.Row(c).Gap(12).AlignItems(ui.End).Shrink(0).Children(func() {
			ui.Column(c).Gap(5).Grow(1).MinWidth(0).Children(func() {
				ui.Text(c, i18n.T("概览")).FontSize(28).FontWeight(700).TextColor(p.ink)
				ui.Text(c, i18n.T("监控和管理 Kubernetes 集群")).FontSize(13).TextColor(p.mute)
			})
			dropDown(c, p, &a.metricPeriod, []string{"最近 15 分钟", "最近 30 分钟", "最近 1 小时"}, i18n.T("指标时间范围"), figClock)
			namespaces := []string{allNamespaces}
			for _, ns := range a.namespaces {
				namespaces = append(namespaces, ns.Name)
			}
			dropDown(c, p, &a.overviewNamespace, namespaces, i18n.T("概览命名空间"))
		})
		ui.Row(c).Wrap().Gap(15).Shrink(0).AlignItems(ui.Stretch).Children(func() {
			a.metricCard(c, p, 0, figKPINode, i18n.T("节点"), fmt.Sprintf("%d / %d", count(ready), count(len(a.nodes))), nodeStatus, nodeColor, "/nodes")
			a.metricCard(c, p, 1, figKPIPod, "Pod", strconv.Itoa(count(pods)), fmt.Sprintf(i18n.T("%d 个运行中"), count(phases[0].count)), p.good, "/pods")
			a.metricCard(c, p, 2, figKPIDeployment, i18n.T("部署"), deploymentCount, deploymentStatus, p.good, "/deployments")
			a.metricCard(c, p, 3, figKPIWarning, i18n.T("警告"), strconv.Itoa(count(warnings)), warningStatus, warningColor, "/attention")
		})
		ui.Row(c).Wrap().Gap(15).Shrink(0).AlignItems(ui.Stretch).Children(func() {
			a.utilization(c, p, progress)
			a.capacity(c, p, progress)
		})
		ui.Row(c).Wrap().Gap(15).Shrink(0).AlignItems(ui.Stretch).Children(func() {
			dashboardCard(ui.Column(c), p).Basis(380).Grow(696).MinHeight(268).Gap(11).Children(func() {
				dashboardHeading(c, p, i18n.T("工作负载健康"), func() {
					ui.Text(c, fmt.Sprintf(i18n.T("%d 个 Pod"), pods)).FontSize(11).TextColor(p.mute)
				})
				ui.Row(c).Height(8).Gap(2).Radius(4).Background(p.track).AlignItems(ui.Stretch).Children(func() {
					for _, phase := range phases {
						if phase.count > 0 {
							ui.Box(c).Basis(0).Grow(float32(phase.count)).Radius(4).Background(phase.color).Opacity(progress)
						}
					}
				})
				ui.Column(c).Gap(6).Children(func() {
					for i, phase := range phases {
						if i < 3 || phase.count > 0 {
							statusRow(c, p, phase.label, phase.color, strconv.Itoa(phase.count))
						}
					}
				})
				ui.Box(c).Height(1).Background(p.hair2).Margin(2, 0)
				a.nodeRequests(c, p, progress)
			})
			a.recentEvents(c, p)
		})
	})
}

func dashboardCard(e ui.Element, p *pal) ui.Element {
	// 1pt 轻描边配 19pt 水平内边距，保持卡片内容左边缘严格落在 20pt 基准线上。
	return e.Column().MinWidth(0).Basis(0).Grow(1).Radius(11).Background(p.card).
		Border(1, p.hair2).Padding(17, 19, 15, 19)
}

func dashboardHeading(c *ui.Context, p *pal, title string, right func()) {
	ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Text(c, title).FontSize(16).FontWeight(600).TextColor(p.ink).SingleLine().Grow(1)
		if right != nil { // 详情页卡片只有标题，不带右上角的说明。
			right()
		}
	})
}

func (a *app) metricCard(c *ui.Context, p *pal, index int, icon themeIcon, title, value, status string, col ui.Color, route string) {
	b := dashboardCard(ui.ButtonBase(c.Key(route)), p).Basis(145).MinHeight(152).AlignItems(ui.Start).Justify(ui.Start).Gap(5).Label(i18n.T("查看") + title)
	if b.Hovered() {
		b.Background(p.paper2)
	}
	b.OnClick(func() {
		if route == "/pods" {
			a.namespace, a.status, a.search = "", "", ""
			if a.overviewNamespace != allNamespaces {
				a.namespace = a.overviewNamespace
			}
		}
		a.openPage(route)
	}).Children(func() {
		ui.Row(c).Size(40, 40).Shrink(0).Background(p.kpi[index]).Radius(9).Center().Children(func() {
			icon.draw(c, p, 23)
		})
		ui.Text(c, title).FontSize(13).FontWeight(500).TextColor(p.mute)
		ui.Text(c, value).FontSize(36).FontWeight(700).FontFeatures("tnum").TextColor(p.ink).NoWrap()
		ui.Text(c, status).FontSize(12).TextColor(col).SingleLine()
	})
}

func (a *app) demoMetrics() bool {
	_, demo := a.client.(*k8s.Mock)
	return demo
}

func (a *app) utilization(c *ui.Context, p *pal, progress float32) {
	span := 60
	switch a.metricPeriod {
	case "最近 15 分钟":
		span = 15
	case "最近 30 分钟":
		span = 30
	}
	window := time.Duration(span) * time.Minute
	samples := a.samples
	if len(samples) > 0 {
		start := samples[len(samples)-1].At.Add(-window)
		for samples[0].At.Before(start) {
			samples = samples[1:]
		}
	}
	n := len(samples)
	dashboardCard(ui.Column(c), p).Basis(380).Grow(696).Height(244).Gap(10).Children(func() {
		dashboardHeading(c, p, i18n.T("资源利用率"), func() {
			switch {
			case a.demoMetrics():
				ui.Text(c, i18n.T("演示 · ")+i18n.T(a.metricPeriod)).FontSize(11).TextColor(p.mute)
			case a.metricsErr != "":
				ui.Text(c, i18n.T("采样中断")).FontSize(11).TextColor(p.warn).Tooltip(a.metricsErr)
			case n >= 2 && samples[n-1].At.Sub(samples[0].At) < window:
				ui.Text(c, fmt.Sprintf(i18n.T("已采集 %d 个点"), n)).FontSize(11).TextColor(p.mute)
			}
		})
		if n < 2 {
			if a.metricsErr != "" {
				ui.Column(c).FillWidth().Grow(1).Children(func() {
					ui.Text(c, a.metricsErr).FontSize(12.5).TextColor(p.mute).Padding(32, 0).TextAlign(ui.Center).FillWidth().MaxLines(3).Ellipsis("…").Tooltip(a.metricsErr)
				})
			} else if n == 1 {
				sample := samples[0]
				panelNote(c, p, fmt.Sprintf(i18n.T("CPU %.1f%%  ·  内存 %.1f%%，下一次采样后显示趋势"), sample.CPU*100, sample.Mem*100), p.mute)
			} else {
				panelNote(c, p, i18n.T("正在采集指标…"), p.mute)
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
			Label: func(_ chart.Side, t chart.Tick) { ui.Text(c, t.Label).FontSize(10).TextColor(p.mute).NoWrap() },
		}
		for i := 0; i < 4; i++ {
			label := fmt.Sprintf(i18n.T("%d 分钟前"), span-i*span/3)
			if i == 3 {
				label = i18n.T("现在")
			}
			axes.Bottom = append(axes.Bottom, chart.Tick{At: float32(i) / 3, Label: label})
		}
		chart.Plot(c, axes, func(area ui.Element) {
			area.Draw(func(pt *ui.Painter, r ui.Rect) {
				visible := r
				visible.W *= xs[0] + progress*(1-xs[0])
				visible.Y -= 1
				visible.H += 2
				pt.Clip(visible, 0, func() {
					pt.FillPathGradient(chart.Area(r, xs, nil, cpu, chart.CurveMonotone), ui.LinearGradient{
						From: p.green.Alpha(.23), To: p.green.Alpha(0), Angle: 180,
					})
					pt.StrokePath(chart.Line(r, xs, cpu, chart.CurveMonotone), 2, p.green)
					pt.StrokePath(chart.Line(r, xs, mem, chart.CurveMonotone), 2, p.blue)
				})
			})
		}).Grow(1).Margin(5, 16, 1, 0).Gap(9).Label(i18n.T("CPU 和内存趋势"))
		ui.Row(c).Gap(18).Children(func() {
			for _, item := range []struct {
				label string
				color ui.Color
			}{{"CPU", p.green}, {i18n.T("内存"), p.blue}} {
				ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
					dot(c, item.color)
					ui.Text(c, item.label).FontSize(11).TextColor(p.mute)
				})
			}
		})
	})
}

func (a *app) capacity(c *ui.Context, p *pal, progress float32) {
	dashboardCard(ui.Column(c), p).Basis(280).Grow(490).Height(244).Gap(10).Children(func() {
		dashboardHeading(c, p, i18n.T("集群容量"), func() {})
		if len(a.nodes) == 0 {
			panelNote(c, p, i18n.T("暂无节点数据"), p.mute)
			return
		}
		// 已调度 Pod 的请求之和 ÷ 节点可分配之和（与 kubectl describe 的
		// Allocated resources 同口径），任何集群都有数据，不依赖 metrics-server。
		var reqC, reqM int64
		for _, pod := range a.pods {
			if pod.Spec.NodeName == "" || pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed {
				continue
			}
			reqC += podCPURequest(pod)
			reqM += podMemRequest(pod)
		}
		allocC, allocM := a.clusterAllocatable()
		ui.Row(c).Gap(12).AlignItems(ui.Center).Grow(1).Children(func() {
			capacityRing(c, p, i18n.T("CPU 请求"), milliCores(reqC)+" / "+milliCores(allocC)+i18n.T(" 核"), pctOf(reqC, allocC), p.green, progress)
			capacityRing(c, p, i18n.T("内存请求"), gibs(reqM)+" / "+gibs(allocM)+" GiB", pctOf(reqM, allocM), p.blue, progress)
		})
	})
}

// clusterAllocatable 汇总所有节点的可分配 CPU（毫核）与内存（字节）。
func (a *app) clusterAllocatable() (cpu, mem int64) {
	for i := range a.nodes {
		cpu += a.nodes[i].Status.Allocatable.Cpu().MilliValue()
		mem += a.nodes[i].Status.Allocatable.Memory().Value()
	}
	return
}

// pctOf 返回请求占可分配的比例（0..100 整数），分母无效时为 0。
func pctOf(req, alloc int64) int {
	if alloc <= 0 {
		return 0
	}
	return int(min(100*req/alloc, 100))
}

// milliCores 把毫核格式化成紧凑的核数字符串（如 "1.5"、"24"）。
func milliCores(m int64) string {
	return strconv.FormatFloat(float64(m)/1000, 'f', -1, 64)
}

// gibs 把字节数格式化为紧凑的 GiB 字符串（最多保留两位小数，去掉多余尾零）。
func gibs(b int64) string {
	v := math.Round(float64(b)/(1<<30)*100) / 100
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func capacityRing(c *ui.Context, p *pal, title, value string, percent int, col ui.Color, progress float32) {
	ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(5).AlignItems(ui.Center).Children(func() {
		ui.Box(c).WidthPercent(100).MaxWidth(142).Height(142).Center().Draw(func(pt *ui.Painter, r ui.Rect) {
			// 路径从圆环顶部起笔，顺时针显示占比。
			cx, cy, radius := r.X+r.W/2, r.Y+r.H/2, (min(r.W, r.H)-24)/2
			path := new(ui.Path).MoveTo(cx, cy-radius)
			k := radius * .5522847498
			path.CubeTo(cx+k, cy-radius, cx+radius, cy-k, cx+radius, cy).
				CubeTo(cx+radius, cy+k, cx+k, cy+radius, cx, cy+radius).
				CubeTo(cx-k, cy+radius, cx-radius, cy+k, cx-radius, cy).
				CubeTo(cx-radius, cy-k, cx-k, cy-radius, cx, cy-radius).Cap(ui.RoundCap)
			pt.StrokePath(path, 12, p.track)
			pt.StrokePath(path.Trim(0, float32(percent)*progress/100), 12, col)
		}).Children(func() {
			ui.Text(c, fmt.Sprintf("%d%%", int(float32(percent)*progress+.5))).FontSize(28).FontWeight(700).TextColor(col)
		})
		ui.Text(c, title).FontSize(14).FontWeight(600).TextColor(p.ink)
		ui.Text(c, value).FontSize(11).TextColor(p.mute).NoWrap()
	})
}

func statusRow(c *ui.Context, p *pal, label string, col ui.Color, value string) {
	ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
		dot(c, col)
		ui.Text(c, label).FontSize(12).TextColor(p.ink2).Grow(1)
		ui.Text(c, value).FontSize(13).FontWeight(600).TextColor(p.ink)
	})
}

func (a *app) nodeRequests(c *ui.Context, p *pal, progress float32) {
	ui.Column(c).Gap(7).Grow(1).MinHeight(0).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, i18n.T("节点资源")).FontSize(13).FontWeight(600).TextColor(p.ink2).SingleLine().Grow(1)
			ui.Text(c, i18n.T("CPU 请求 / 可分配")).FontSize(11).TextColor(p.mute).NoWrap()
			if len(a.nodes) > 3 {
				ui.ButtonBase(c).Label(i18n.T("查看全部节点")).OnClick(func() { a.openPage("/nodes") }).Children(func() {
					ui.Text(c, fmt.Sprintf(i18n.T("共 %d 个 ↗"), len(a.nodes))).FontSize(11).TextColor(p.good).NoWrap()
				})
			}
		})
		if len(a.nodes) == 0 {
			ui.Text(c, i18n.T("暂无节点数据")).FontSize(12).TextColor(p.mute)
			return
		}
		requests := make(map[string]int64)
		for _, pod := range a.pods {
			if pod.Spec.NodeName == "" || pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed {
				continue
			}
			requests[pod.Spec.NodeName] += podCPURequest(pod)
		}
		// 优先展示未就绪节点，其余按 CPU 请求占比从高到低排，避免关键节点被截断。
		type nodeStat struct {
			node  corev1.Node
			pct   float32
			label string
			ready bool
		}
		stats := make([]nodeStat, len(a.nodes))
		for i, node := range a.nodes {
			pct, label := float32(0), "—"
			if capacity := node.Status.Allocatable.Cpu().MilliValue(); capacity > 0 {
				pct = 100 * float32(requests[node.Name]) / float32(capacity)
				label = fmt.Sprintf("%.0f%%", pct*progress)
			}
			stats[i] = nodeStat{node: node, pct: pct, label: label, ready: nodeReady(node)}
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
			barCol := p.green
			nameCol := p.mute
			if !st.ready {
				barCol = p.signal
				nameCol = p.signal
			}
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Grow(4).Basis(0).MinWidth(0).Children(func() {
					if !st.ready {
						dot(c, p.signal)
					}
					clip(ui.Text(c, st.node.Name).FontSize(12).TextColor(nameCol)).Tooltip(st.node.Name)
				})
				ui.Box(c).Grow(5).Basis(0).Height(7).Radius(4).Background(p.track).Children(func() {
					ui.Box(c).WidthPercent(min(100, st.pct) * progress).Height(7).Radius(4).Background(barCol)
				})
				val := st.label
				valCol := p.ink
				if !st.ready {
					val = i18n.T("未就绪")
					valCol = p.signal
				}
				ui.Text(c, val).FontSize(12).FontFeatures("tnum").TextColor(valCol).Width(42).TextAlign(ui.End).NoWrap()
			})
		}
	})
}

// podResourceTotal 计算单个 Pod 对某资源的请求（或上限）之和：优先 Pod 级 Resources，
// 否则按容器求和；init 容器取「启动峰值」与「常驻」的较大值（与调度器的
// effective request 语义一致）。which 取容器的请求还是上限。
func podResourceTotal(pod corev1.Pod, res corev1.ResourceName, which func(corev1.ResourceRequirements) corev1.ResourceList, value func(resource.Quantity) int64) int64 {
	if resources := pod.Spec.Resources; resources != nil {
		if q, ok := which(*resources)[res]; ok {
			return value(q) + value(*pod.Spec.Overhead.Name(res, resource.DecimalSI))
		}
	}
	var steady, startup, sidecars int64
	// Name 是指针接收者，函数返回值不可寻址，先落到变量上再取。
	amount := func(r corev1.ResourceRequirements) int64 {
		list := which(r)
		return value(*list.Name(res, resource.DecimalSI))
	}
	for _, container := range pod.Spec.Containers {
		steady += amount(container.Resources)
	}
	for _, container := range pod.Spec.InitContainers {
		q := amount(container.Resources)
		if container.RestartPolicy != nil && *container.RestartPolicy == corev1.ContainerRestartPolicyAlways {
			sidecars += q
			startup = max(startup, sidecars)
		} else {
			startup = max(startup, sidecars+q)
		}
	}
	return max(steady+sidecars, startup) + value(*pod.Spec.Overhead.Name(res, resource.DecimalSI))
}

func resourceRequests(r corev1.ResourceRequirements) corev1.ResourceList { return r.Requests }
func resourceLimits(r corev1.ResourceRequirements) corev1.ResourceList   { return r.Limits }
func milli(q resource.Quantity) int64                                    { return q.MilliValue() }
func bytesOf(q resource.Quantity) int64                                  { return q.Value() }

// Pod 的请求与上限：CPU 按毫核、内存按字节。
func podCPURequest(pod corev1.Pod) int64 {
	return podResourceTotal(pod, corev1.ResourceCPU, resourceRequests, milli)
}
func podCPULimit(pod corev1.Pod) int64 {
	return podResourceTotal(pod, corev1.ResourceCPU, resourceLimits, milli)
}
func podMemRequest(pod corev1.Pod) int64 {
	return podResourceTotal(pod, corev1.ResourceMemory, resourceRequests, bytesOf)
}
func podMemLimit(pod corev1.Pod) int64 {
	return podResourceTotal(pod, corev1.ResourceMemory, resourceLimits, bytesOf)
}

func eventTime(ev corev1.Event) time.Time {
	latest := ev.CreationTimestamp.Time
	if ev.Series != nil && ev.Series.LastObservedTime.Time.After(latest) {
		latest = ev.Series.LastObservedTime.Time
	}
	for _, at := range []time.Time{ev.EventTime.Time, ev.LastTimestamp.Time, ev.FirstTimestamp.Time} {
		if at.After(latest) {
			latest = at
		}
	}
	return latest
}

func (a *app) scopedEvents() []*corev1.Event {
	events := make([]*corev1.Event, 0, len(a.events))
	for i := range a.events {
		if a.inOverviewNamespace(a.events[i].Namespace) {
			events = append(events, &a.events[i])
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
	for i := range a.pods {
		if a.pods[i].Name == obj.Name && (ns == "" || a.pods[i].Namespace == ns) {
			return "/pod/" + a.pods[i].Namespace + "/" + a.pods[i].Name
		}
	}
	return ""
}

func (a *app) recentEvents(c *ui.Context, p *pal) {
	var events [4]*corev1.Event
	n := 0
	for i := range a.events {
		if a.inOverviewNamespace(a.events[i].Namespace) {
			events[n] = &a.events[i]
			n++
			if n == len(events) {
				break
			}
		}
	}
	dashboardCard(ui.Column(c), p).Basis(280).Grow(490).MinHeight(268).Gap(12).Children(func() {
		dashboardHeading(c, p, i18n.T("最近事件"), func() {
			ui.ButtonBase(c).Label(i18n.T("查看全部事件")).OnClick(func() { a.openPage("/events") }).Children(func() {
				ui.Text(c, i18n.T("查看全部 ↗")).FontSize(11).TextColor(p.good).NoWrap()
			})
		})
		if n == 0 {
			ui.Text(c, i18n.T("暂无事件")).FontSize(12).TextColor(p.mute)
		}
		ui.Column(c).Grow(1).MinHeight(0).Justify(ui.SpaceBetween).Children(func() {
			for _, ev := range events[:n] {
				a.recentEvent(c, p, *ev)
			}
		})
	})
}

func (a *app) recentEvent(c *ui.Context, p *pal, ev corev1.Event) {
	icon, bg := figCheck, p.kpi[0]
	switch ev.Type {
	case "Warning":
		icon, bg = figWarning, p.card.Mix(p.warn, .15)
	case "Error":
		icon, bg = figError, p.kpi[3]
	}
	title := ev.Reason
	if title == "" || title == ev.Type {
		title = ev.Message
	}
	route := a.eventTargetRoute(ev)
	if route == "" {
		route = "/events"
	}
	row := ui.ButtonBase(c).Row().MinHeight(38).Shrink(0).Gap(10).AlignItems(ui.Center).
		Padding(4, 6).Margin(-4, -6).Radius(8).Label(title + " " + ev.InvolvedObject.Name)
	if row.Hovered() {
		row.Background(p.hover)
	}
	row.OnClick(func() { a.openPage(route) }).Children(func() {
		ui.Row(c).Size(34, 34).Shrink(0).Center().Radius(7).Background(bg).Children(func() {
			icon.draw(c, p, 18)
		})
		ui.Column(c).Gap(3).Grow(1).MinWidth(0).Children(func() {
			clip(ui.Text(c, title).FontSize(13).FontWeight(600).TextColor(p.ink)).Tooltip(ev.Message)
			clip(ui.Text(c, ev.InvolvedObject.Name).FontSize(11).TextColor(p.mute))
		})
		ui.Text(c, humanAge(eventTime(ev))).FontSize(11).TextColor(p.mute).NoWrap()
	})
}

var clusterEventCols = []column{
	{w: tableMarkW},
	{title: "事件", grow: 3, min: 220},
	{title: "对象", grow: 2, min: 145},
	{title: "命名空间", grow: 1.3, min: 104},
	{title: "类型", w: 82},
	{title: "时间", w: 76},
}

func (a *app) clusterEvents(c *ui.Context, p *pal) {
	events := a.scopedEvents()
	a.clusterEventState.Key = func(i int) any { return [2]string{events[i].Namespace, events[i].Name} }
	ui.Column(c).Fill().Children(func() {
		pageHead(c, p, i18n.T("资源"), i18n.T("事件"), fmt.Sprintf(i18n.T("%d 条 · %s"), len(events), i18n.T(a.overviewNamespace)), nil)
		table(c, p, &a.clusterEventState, clusterEventCols, len(events), func(i int) {
			ev := events[i]
			color := p.good
			switch ev.Type {
			case "Warning":
				color = p.warn
			case "Error":
				color = p.signal
			}
			route := a.eventTargetRoute(*ev)
			cells := func() {
				colCell(ui.Row(c), clusterEventCols, 0).Children(func() { dot(c, color) })
				colCell(ui.Column(c).Gap(2), clusterEventCols, 1).Children(func() {
					if ev.Reason != "" && ev.Reason != ev.Type && ev.Reason != ev.Message {
						clip(ui.Text(c, ev.Reason).FontSize(13).FontWeight(600).TextColor(p.ink))
						clip(ui.Text(c, orDash(ev.Message)).FontSize(11).TextColor(p.mute)).Tooltip(ev.Message)
					} else {
						clip(ui.Text(c, orDash(ev.Message)).FontSize(13).FontWeight(600).TextColor(p.ink)).Tooltip(ev.Message)
					}
				})
				tableCell(c, clusterEventCols, 2, orDash(ev.InvolvedObject.Name), p.ink2)
				tableCell(c, clusterEventCols, 3, orDash(ev.Namespace), p.ink2)
				tableBadge(c, p, clusterEventCols, 4, orDash(ev.Type), color)
				tableCell(c, clusterEventCols, 5, humanAge(eventTime(*ev)), p.mute)
			}
			if route != "" {
				tableRow(c, p).Label(i18n.T("查看 ") + ev.InvolvedObject.Name).OnClick(func() { a.openPage(route) }).Children(cells)
			} else {
				rowShell(c).Children(cells)
			}
		}, i18n.T("暂无事件"))
	})
}

var deploymentCols = []column{
	{w: tableMarkW},
	{title: "名称", grow: 2, min: 180},
	{title: "命名空间", grow: 1.5, min: 120},
	{title: "可用副本", w: 145},
}

func (a *app) deploymentList(c *ui.Context, p *pal) {
	var deployments []*appsv1.Deployment
	empty := i18n.T("暂无部署")
	if a.deployments == nil {
		empty = i18n.T("部署数据不可用")
	} else {
		for i := range a.deployments.Items {
			dep := &a.deployments.Items[i]
			if a.inOverviewNamespace(dep.Namespace) {
				deployments = append(deployments, dep)
			}
		}
	}
	a.deploymentState.Key = func(i int) any { return [2]string{deployments[i].Namespace, deployments[i].Name} }
	ui.Column(c).Fill().Children(func() {
		pageHead(c, p, i18n.T("资源"), i18n.T("部署"), fmt.Sprintf(i18n.T("%d 个 · %s"), len(deployments), i18n.T(a.overviewNamespace)), func() {
			btn(c, p, i18n.T("应用 YAML")).OnClick(func() { a.openApplyYAMLModal(c) })
		})
		table(c, p, &a.deploymentState, deploymentCols, len(deployments), func(i int) {
			dep := deployments[i]
			desired := dep.Status.Replicas
			if dep.Spec.Replicas != nil {
				desired = *dep.Spec.Replicas
			}
			repCol := p.good
			switch {
			case desired == 0:
				repCol = p.mute
			case dep.Status.AvailableReplicas == 0:
				repCol = p.signal
			case dep.Status.AvailableReplicas < desired:
				repCol = p.warn
			}
			a.searchRow(tableRow(c, p), p, "/deployments", dep.Name, dep.Namespace).Label(i18n.T("查看 ") + dep.Name).OnClick(func() {
				a.openPage("/deployment/" + dep.Namespace + "/" + dep.Name)
			}).Children(func() {
				colCell(ui.Row(c), deploymentCols, 0).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, iconDeployment).Size(16, 16).TextColor(repCol)
				})
				tableCell(c, deploymentCols, 1, dep.Name, p.ink).FontWeight(600)
				tableCell(c, deploymentCols, 2, dep.Namespace, p.ink2)
				tableCell(c, deploymentCols, 3, fmt.Sprintf("%d / %d", dep.Status.AvailableReplicas, desired), repCol).FontWeight(600)
			})
		}, empty)
	})
}

var attentionCols = []column{
	{w: tableMarkW},
	{title: "名称", grow: 2, min: 180},
	{title: "说明", grow: 2, min: 180},
	{title: "状态", w: 160},
}

func (a *app) attentionList(c *ui.Context, p *pal) {
	issues := a.problems(p)
	ui.Column(c).Fill().Children(func() {
		pageHead(c, p, i18n.T("概览"), i18n.T("需要关注"), fmt.Sprintf(i18n.T("%d 项 · %s"), len(issues), i18n.T(a.overviewNamespace)), func() {
			b := ui.ButtonBase(c).Row().Gap(4).Padding(6, 11).Radius(7).Background(p.card).Border(1, p.hair).AlignItems(ui.Center).
				Label(i18n.T("返回概览")).Tooltip(i18n.T("返回概览 · Esc")).OnClick(func() { a.openPage("/overview") })
			if b.Hovered() {
				b.BorderColor(p.ink)
			}
			b.Children(func() {
				ui.Icon(c, iconBack).Size(14, 14).TextColor(p.ink2)
				ui.Text(c, i18n.T("返回概览")).FontSize(12).FontWeight(500).TextColor(p.ink).NoWrap()
			})
		})
		// 选中了 Pod 后原位换成批量操作条，和 Pod 列表共用选区与批量逻辑。
		var sel []*corev1.Pod
		for _, it := range issues {
			if it.pod != nil && a.podSelected(it.pod) {
				sel = append(sel, it.pod)
			}
		}
		if len(sel) > 0 {
			ui.Row(c).Gap(tableGap).Padding(6, pageListInset, 12, pageListInset).AlignItems(ui.End).Children(func() {
				a.podBatchBar(c, p, sel)
			})
		}
		table(c, p, &a.attentionState, attentionCols, len(issues), func(i int) {
			it := issues[i]
			shell := rowShell(c)
			// 右键菜单挂着的行保持高亮（菜单打开会拿走 hover），选中的行铺选中色。
			switch {
			case it.pod != nil && a.podSelected(it.pod):
				shell.Background(p.selected)
			case it.pod != nil && a.menuShown && a.menuPod == podKey(it.pod):
				shell.Background(p.hover)
			case shell.Hovered():
				shell.Background(p.hover)
			}
			shell.Children(func() {
				colCell(ui.Row(c), attentionCols, 0).AlignItems(ui.Center).Children(func() {
					if it.pod != nil && (len(a.podSel) > 0 || shell.Hovered()) {
						a.podCheck(c, p, it.pod)
					} else {
						dot(c, it.col)
					}
				})
				row := styleTableRow(ui.ButtonBase(c)).Grow(1).Padding(0).Label(it.name + " " + it.status)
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
					}, podMenuOptions(p))
				}
				row.Children(func() {
					tableCell(c, attentionCols, 1, it.name, p.ink).FontWeight(600)
					tableCell(c, attentionCols, 2, it.note, p.ink2)
					tableBadge(c, p, attentionCols, 3, it.status, it.col)
				})
			})
		}, i18n.T("无待处理问题"))
	})
}
