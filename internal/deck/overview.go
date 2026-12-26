package deck

import (
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/egoist/mygo/style"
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

func (a *app) overview(p *pal) {
	progress := a.mainView.overview
	a.pageScroll("overview").Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(14, 20, 16, 20), style.Gap(15)).Children(func() {
		ui.Row().Style(style.Gap(12), style.Align(style.End), style.NoShrink(true)).Children(func() {
			ui.Column().Style(style.Gap(5), style.Grow(1), style.MinWidth(0)).Children(func() {
				ui.Text(i18n.T("概览")).Style(style.FontSize(28), style.FontWeight(700), style.TextColor(p.ink))
				ui.Text(i18n.T("监控和管理 Kubernetes 集群")).Style(style.FontSize(13), style.TextColor(p.mute))
			})
			dropDown(p, &a.metricPeriod, []string{"最近 15 分钟", "最近 30 分钟", "最近 1 小时"}, i18n.T("指标时间范围"), figClock)
			ui.Dynamic(func() {
				a.mainView.filters.Get()
				namespaces := []string{allNamespaces}
				for _, ns := range a.namespaces {
					namespaces = append(namespaces, ns.Name)
				}
				dropDown(p, &a.overviewNamespace, namespaces, i18n.T("概览命名空间"))
			})
		})
		ui.Dynamic(func() { a.mainView.data.Get(); a.overviewMetrics(p, progress) })
	})
}

func (a *app) overviewMetrics(p *pal, progress *ui.Animated) {
	// 统计只在资源变化时计算。入场动画只更新数字、透明度和绘图区域。
	count := func(n int) int { return int(float32(n)*progress.Get() + .5) }
	number := func(n int) func() string { return func() string { return strconv.Itoa(count(n)) } }
	fixed := func(text string) func() string { return func() string { return text } }
	type phaseStat struct {
		phase corev1.PodPhase
		label string
		color style.Color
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
	deploymentCount, deploymentStatus := fixed("—"), fixed(i18n.T("数据不可用"))
	if a.deployments != nil {
		for _, dep := range a.deployments.Items {
			if a.inOverviewNamespace(dep.Namespace) {
				deployments++
				if dep.Status.AvailableReplicas > 0 {
					available++
				}
			}
		}
		deploymentCount = number(deployments)
		deploymentStatus = func() string { return fmt.Sprintf(i18n.T("%d 个可用"), count(available)) }
	}
	warningStatus, warningColor := i18n.T("需要关注"), p.signal
	if warnings == 0 {
		warningStatus, warningColor = i18n.T("无待处理问题"), p.good
	}
	total := len(a.nodes)
	nodeStatus, nodeColor := func() string { return fmt.Sprintf(i18n.T("%d 个未就绪"), count(total-ready)) }, p.warn
	switch {
	case len(a.nodes) == 0:
		nodeStatus, nodeColor = fixed(i18n.T("暂无节点")), p.mute
	case ready == len(a.nodes):
		nodeStatus, nodeColor = fixed(i18n.T("所有节点已就绪")), p.good
	}

	ui.Row().Style(style.Wrap(true), style.Gap(15), style.NoShrink(true), style.Align(style.Stretch)).Children(func() {
		a.metricCard(p, 0, figKPINode, i18n.T("节点"), func() string { return fmt.Sprintf("%d / %d", count(ready), count(total)) }, nodeStatus, nodeColor, "/nodes")
		a.metricCard(p, 1, figKPIPod, "Pod", number(pods), func() string { return fmt.Sprintf(i18n.T("%d 个运行中"), count(phases[0].count)) }, p.good, "/pods")
		a.metricCard(p, 2, figKPIDeployment, i18n.T("部署"), deploymentCount, deploymentStatus, p.good, "/deployments")
		a.metricCard(p, 3, figKPIWarning, i18n.T("警告"), number(warnings), fixed(warningStatus), warningColor, "/attention")
	})
	ui.Row().Style(style.Wrap(true), style.Gap(15), style.NoShrink(true), style.Align(style.Stretch)).Children(func() {
		a.withMetrics(func() { a.utilization(p, progress) })
		a.capacity(p, progress)
	})
	ui.Row().Style(style.Wrap(true), style.Gap(15), style.NoShrink(true), style.Align(style.Stretch)).Children(func() {
		dashboardCard(ui.Column(), p).Style(style.Basis(380), style.Grow(696), style.MinHeight(268), style.Gap(11)).Children(func() {
			dashboardHeading(p, i18n.T("工作负载健康"), func() {
				ui.Textf(i18n.T("%d 个 Pod"), pods).Style(style.FontSize(11), style.TextColor(p.mute))
			})
			ui.Row().Style(style.Height(8), style.Gap(2), style.Radius(4), style.Background(p.track), style.Align(style.Stretch)).Children(func() {
				for _, phase := range phases {
					if phase.count > 0 {
						ui.Box().Style(style.Basis(0), style.Grow(float32(phase.count)), style.Radius(4), style.Background(phase.color), ui.LiveOpacity(progress))
					}
				}
			})
			ui.Column().Style(style.Gap(6)).Children(func() {
				for i, phase := range phases {
					if i < 3 || phase.count > 0 {
						statusRow(p, phase.label, phase.color, strconv.Itoa(phase.count))
					}
				}
			})
			ui.Box().Style(style.Height(1), style.Background(p.hair2), style.Margin(2, 0))
			a.nodeRequests(p, progress)
		})
		ui.Dynamic(func() { a.mainView.events.Get(); a.recentEvents(p) })
	})
}

func dashboardCard(e ui.Element, p *pal) ui.Element {
	// 1pt 轻描边配 19pt 水平内边距，保持卡片内容左边缘严格落在 20pt 基准线上。
	return e.Style(style.Direction(style.Vertical), style.MinWidth(0), style.Basis(0), style.Grow(1), style.Radius(11), style.Background(p.card), style.BorderWidth(1), style.BorderColor(p.hair2), style.Padding(17, 19, 15, 19))
}

func dashboardHeading(p *pal, title string, right func()) {
	ui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
		ui.Text(title).Style(style.FontSize(16), style.FontWeight(600), style.TextColor(p.ink), style.SingleLine(true), style.Grow(1))
		if right != nil { // 详情页卡片只有标题，不带右上角的说明。
			right()
		}
	})
}

func (a *app) metricCard(p *pal, index int, icon themeIcon, title string, value, status func() string, col style.Color, route string) {
	b := dashboardCard(ui.ButtonBase().Key(route), p).Style(style.Basis(145), style.MinHeight(152), style.Align(style.Start), style.Justify(style.Start), style.Gap(5)).Label(i18n.T("查看") + title)
	b.Style(style.Hover(style.Background(p.paper2)))
	b.OnClick(func() {
		defer refreshView()
		if route == "/pods" {
			a.namespace, a.status, a.search = "", "", ""
			if a.overviewNamespace != allNamespaces {
				a.namespace = a.overviewNamespace
			}
		}
		a.openPage(route)
	}).Children(func() {
		ui.Row().Style(style.Width(40), style.Height(40), style.NoShrink(true), style.Background(p.kpi[index]), style.Radius(9), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			icon.draw(p, 23)
		})
		ui.Text(title).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(p.mute))
		ui.Text(value).Style(style.FontSize(36), style.FontWeight(700), style.FontFeatures("tnum"), style.TextColor(p.ink), style.NoWrap(true))
		ui.Text(status).Style(style.FontSize(12), style.TextColor(col), style.SingleLine(true))
	})
}

func (a *app) demoMetrics() bool {
	_, demo := a.client.(*k8s.Mock)
	return demo
}

func (a *app) utilization(p *pal, progress *ui.Animated) {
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
	dashboardCard(ui.Column(), p).Style(style.Basis(380), style.Grow(696), style.Height(244), style.Gap(10)).Children(func() {
		dashboardHeading(p, i18n.T("资源利用率"), func() {
			switch {
			case a.demoMetrics():
				ui.Text(i18n.T("演示 · ")+i18n.T(a.metricPeriod)).Style(style.FontSize(11), style.TextColor(p.mute))
			case a.metricsErr != "":
				ui.Text(i18n.T("采样中断")).Style(style.FontSize(11), style.TextColor(p.warn)).Tooltip(a.metricsErr)
			case n >= 2 && samples[n-1].At.Sub(samples[0].At) < window:
				ui.Textf(i18n.T("已采集 %d 个点"), n).Style(style.FontSize(11), style.TextColor(p.mute))
			}
		})
		if n < 2 {
			if a.metricsErr != "" {
				ui.Column().Style(style.Width(style.Fill), style.Grow(1)).Children(func() {
					ui.Text(a.metricsErr).Style(style.FontSize(12.5), style.TextColor(p.mute), style.Padding(32, 0), style.TextAlign(style.Center), style.Width(style.Fill), style.MaxLines(3), style.Ellipsis("…")).Tooltip(a.metricsErr)
				})
			} else if n == 1 {
				sample := samples[0]
				panelNote(p, fmt.Sprintf(i18n.T("CPU %.1f%%  ·  内存 %.1f%%，下一次采样后显示趋势"), sample.CPU*100, sample.Mem*100), p.mute)
			} else {
				panelNote(p, i18n.T("正在采集指标…"), p.mute)
			}
			return
		}
		xs, cpu, mem := make([]float32, n), make([]float32, n), make([]float32, n)
		for i, s := range samples {
			xs[i] = 1 - float32(samples[n-1].At.Sub(s.At))/float32(window)
			cpu[i], mem[i] = float32(s.CPU), float32(s.Mem)
		}
		axes := chart.Axes{
			Left: []chart.Tick{{At: 0, Label: "0%"}, {At: .25, Label: "25%"}, {At: .5, Label: "50%"}, {At: .75, Label: "75%"}, {At: 1, Label: "100%"}},
			Label: func(_ chart.Side, t chart.Tick) {
				ui.Text(t.Label).Style(style.FontSize(10), style.TextColor(p.mute), style.NoWrap(true))
			},
		}
		for i := 0; i < 4; i++ {
			label := fmt.Sprintf(i18n.T("%d 分钟前"), span-i*span/3)
			if i == 3 {
				label = i18n.T("现在")
			}
			axes.Bottom = append(axes.Bottom, chart.Tick{At: float32(i) / 3, Label: label})
		}
		chart.Plot(axes, func(area ui.Element) {
			ui.Effect(func() { progress.Get(); area.Repaint() })
			area.Draw(func(pt *ui.Painter, r ui.Rect) {
				visible := r
				visible.W *= xs[0] + progress.Peek()*(1-xs[0])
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
		}).Style(style.Grow(1), style.Margin(5, 16, 1, 0), style.Gap(9)).Label(i18n.T("CPU 和内存趋势"))
		ui.Row().Style(style.Gap(18)).Children(func() {
			for _, item := range []struct {
				label string
				color style.Color
			}{{"CPU", p.green}, {i18n.T("内存"), p.blue}} {
				ui.Row().Style(style.Gap(7), style.Align(style.Center)).Children(func() {
					dot(item.color)
					ui.Text(item.label).Style(style.FontSize(11), style.TextColor(p.mute))
				})
			}
		})
	})
}

func (a *app) capacity(p *pal, progress *ui.Animated) {
	dashboardCard(ui.Column(), p).Style(style.Basis(280), style.Grow(490), style.Height(244), style.Gap(10)).Children(func() {
		dashboardHeading(p, i18n.T("集群容量"), func() {})
		if len(a.nodes) == 0 {
			panelNote(p, i18n.T("暂无节点数据"), p.mute)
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
		ui.Row().Style(style.Gap(12), style.Align(style.Center), style.Grow(1)).Children(func() {
			capacityRing(p, i18n.T("CPU 请求"), milliCores(reqC)+" / "+milliCores(allocC)+i18n.T(" 核"), pctOf(reqC, allocC), p.green, progress)
			capacityRing(p, i18n.T("内存请求"), gibs(reqM)+" / "+gibs(allocM)+" GiB", pctOf(reqM, allocM), p.blue, progress)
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

func capacityRing(p *pal, title, value string, percent int, col style.Color, progress *ui.Animated) {
	ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(5), style.Align(style.Center)).Children(func() {
		ring := ui.Box().Style(style.Width(style.Percent(100)), style.MaxWidth(142), style.Height(142), style.Align(style.Center), style.Justify(style.Center)).Draw(func(pt *ui.Painter, r ui.Rect) {
			// 路径从圆环顶部起笔，顺时针显示占比。
			cx, cy, radius := r.X+r.W/2, r.Y+r.H/2, (min(r.W, r.H)-24)/2
			path := new(ui.Path).MoveTo(cx, cy-radius)
			k := radius * .5522847498
			path.CubeTo(cx+k, cy-radius, cx+radius, cy-k, cx+radius, cy).
				CubeTo(cx+radius, cy+k, cx+k, cy+radius, cx, cy+radius).
				CubeTo(cx-k, cy+radius, cx-radius, cy+k, cx-radius, cy).
				CubeTo(cx-radius, cy-k, cx-k, cy-radius, cx, cy-radius).Cap(ui.RoundCap)
			pt.StrokePath(path, 12, p.track)
			pt.StrokePath(path.Trim(0, float32(percent)*progress.Peek()/100), 12, col)
		}).Children(func() {
			ui.Text(func() string { return fmt.Sprintf("%d%%", int(float32(percent)*progress.Get()+.5)) }).Style(style.FontSize(28), style.FontWeight(700), style.TextColor(col))
		})
		ui.Effect(func() { progress.Get(); ring.Repaint() })
		ui.Text(title).Style(style.FontSize(14), style.FontWeight(600), style.TextColor(p.ink))
		ui.Text(value).Style(style.FontSize(11), style.TextColor(p.mute), style.NoWrap(true))
	})
}

func statusRow(p *pal, label string, col style.Color, value string) {
	ui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
		dot(col)
		ui.Text(label).Style(style.FontSize(12), style.TextColor(p.ink2), style.Grow(1))
		ui.Text(value).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(p.ink))
	})
}

func (a *app) nodeRequests(p *pal, progress *ui.Animated) {
	ui.Column().Style(style.Gap(7), style.Grow(1), style.MinHeight(0)).Children(func() {
		ui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
			ui.Text(i18n.T("节点资源")).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(p.ink2), style.SingleLine(true), style.Grow(1))
			ui.Text(i18n.T("CPU 请求 / 可分配")).Style(style.FontSize(11), style.TextColor(p.mute), style.NoWrap(true))
			if len(a.nodes) > 3 {
				ui.ButtonBase().Label(i18n.T("查看全部节点")).OnClick(func() { defer refreshView(); a.openPage("/nodes") }).Children(func() {
					ui.Textf(i18n.T("共 %d 个 ↗"), len(a.nodes)).Style(style.FontSize(11), style.TextColor(p.good), style.NoWrap(true))
				})
			}
		})
		if len(a.nodes) == 0 {
			ui.Text(i18n.T("暂无节点数据")).Style(style.FontSize(12), style.TextColor(p.mute))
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
			node        corev1.Node
			pct         float32
			hasCapacity bool
			ready       bool
		}
		stats := make([]nodeStat, len(a.nodes))
		for i, node := range a.nodes {
			pct := float32(0)
			capacity := node.Status.Allocatable.Cpu().MilliValue()
			if capacity > 0 {
				pct = 100 * float32(requests[node.Name]) / float32(capacity)

			}
			stats[i] = nodeStat{node: node, pct: pct, hasCapacity: capacity > 0, ready: nodeReady(node)}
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
			ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
				ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Grow(4), style.Basis(0), style.MinWidth(0)).Children(func() {
					if !st.ready {
						dot(p.signal)
					}
					clip(ui.Text(st.node.Name).Style(style.FontSize(12), style.TextColor(nameCol))).Tooltip(st.node.Name)
				})
				ui.Box().Style(style.Grow(5), style.Basis(0), style.Height(7), style.Radius(4), style.Background(p.track)).Children(func() {
					ui.Box().Style(style.Width(func() style.Length { return style.Percent(min(100, st.pct) * progress.Get()) }), style.Height(7), style.Radius(4), style.Background(barCol))
				})
				val := func() string {
					if !st.ready {
						return i18n.T("未就绪")
					}
					if !st.hasCapacity {
						return "—"
					}
					return fmt.Sprintf("%.0f%%", st.pct*progress.Get())
				}
				valCol := p.ink
				if !st.ready {
					valCol = p.signal
				}
				ui.Text(val).Style(style.FontSize(12), style.FontFeatures("tnum"), style.TextColor(valCol), style.Width(42), style.TextAlign(style.End), style.NoWrap(true))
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

func (a *app) recentEvents(p *pal) {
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
	dashboardCard(ui.Column(), p).Style(style.Basis(280), style.Grow(490), style.MinHeight(268), style.Gap(12)).Children(func() {
		dashboardHeading(p, i18n.T("最近事件"), func() {
			ui.ButtonBase().Label(i18n.T("查看全部事件")).OnClick(func() { defer refreshView(); a.openPage("/events") }).Children(func() {
				ui.Text(i18n.T("查看全部 ↗")).Style(style.FontSize(11), style.TextColor(p.good), style.NoWrap(true))
			})
		})
		if n == 0 {
			ui.Text(i18n.T("暂无事件")).Style(style.FontSize(12), style.TextColor(p.mute))
		}
		ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Justify(style.SpaceBetween)).Children(func() {
			for _, ev := range events[:n] {
				a.recentEvent(p, *ev)
			}
		})
	})
}

func (a *app) recentEvent(p *pal, ev corev1.Event) {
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
	row := ui.ButtonBase().Style(style.Direction(style.Horizontal), style.MinHeight(38), style.NoShrink(true), style.Gap(10), style.Align(style.Center), style.Padding(4, 6), style.Margin(-4, -6), style.Radius(8)).Label(title + " " + ev.InvolvedObject.Name)
	row.Style(style.Hover(style.Background(p.hover)))
	row.OnClick(func() { defer refreshView(); a.openPage(route) }).Children(func() {
		ui.Row().Style(style.Width(34), style.Height(34), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center), style.Radius(7), style.Background(bg)).Children(func() {
			icon.draw(p, 18)
		})
		ui.Column().Style(style.Gap(3), style.Grow(1), style.MinWidth(0)).Children(func() {
			clip(ui.Text(title).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(p.ink))).Tooltip(ev.Message)
			clip(ui.Text(ev.InvolvedObject.Name).Style(style.FontSize(11), style.TextColor(p.mute)))
		})
		ui.Text(humanAge(eventTime(ev))).Style(style.FontSize(11), style.TextColor(p.mute), style.NoWrap(true))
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

func (a *app) clusterEvents(p *pal) {
	events := a.scopedEvents()
	a.clusterEventState.Key = func(i int) any { return [2]string{events[i].Namespace, events[i].Name} }
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		pageHead(p, i18n.T("资源"), i18n.T("事件"), fmt.Sprintf(i18n.T("%d 条 · %s"), len(events), i18n.T(a.overviewNamespace)), nil)
		table(p, &a.clusterEventState, clusterEventCols, len(events), func(i int) {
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
				colCell(ui.Row(), clusterEventCols, 0).Children(func() { dot(color) })
				colCell(ui.Column().Style(style.Gap(2)), clusterEventCols, 1).Children(func() {
					if ev.Reason != "" && ev.Reason != ev.Type && ev.Reason != ev.Message {
						clip(ui.Text(ev.Reason).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(p.ink)))
						clip(ui.Text(orDash(ev.Message)).Style(style.FontSize(11), style.TextColor(p.mute))).Tooltip(ev.Message)
					} else {
						clip(ui.Text(orDash(ev.Message)).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(p.ink))).Tooltip(ev.Message)
					}
				})
				tableCell(clusterEventCols, 2, orDash(ev.InvolvedObject.Name), p.ink2)
				tableCell(clusterEventCols, 3, orDash(ev.Namespace), p.ink2)
				tableBadge(p, clusterEventCols, 4, orDash(ev.Type), color)
				tableCell(clusterEventCols, 5, humanAge(eventTime(*ev)), p.mute)
			}
			if route != "" {
				tableRow(p).Label(i18n.T("查看 ") + ev.InvolvedObject.Name).OnClick(func() { defer refreshView(); a.openPage(route) }).Children(cells)
			} else {
				rowShell().Children(cells)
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

func (a *app) deploymentList(p *pal) {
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
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		pageHead(p, i18n.T("资源"), i18n.T("部署"), fmt.Sprintf(i18n.T("%d 个 · %s"), len(deployments), i18n.T(a.overviewNamespace)), nil)
		table(p, &a.deploymentState, deploymentCols, len(deployments), func(i int) {
			dep := deployments[i]
			repCol := p.good
			switch {
			case dep.Status.Replicas == 0:
				repCol = p.mute
			case dep.Status.AvailableReplicas == 0:
				repCol = p.signal
			case dep.Status.AvailableReplicas < dep.Status.Replicas:
				repCol = p.warn
			}
			a.searchRow(tableRow(p), p, "/deployments", dep.Name, dep.Namespace).Label(i18n.T("查看 ") + dep.Name).OnClick(func() {
				defer refreshView()
				a.namespace, a.search, a.resourceSearch = dep.Namespace, dep.Name, dep.Name
				a.status = ""
				a.openPage("/pods")
			}).Children(func() {
				colCell(ui.Row(), deploymentCols, 0).Style(style.Align(style.Center)).Children(func() {
					ui.Icon(iconDeployment).Style(style.Width(16), style.Height(16), style.TextColor(repCol))
				})
				tableCell(deploymentCols, 1, dep.Name, p.ink).Style(style.FontWeight(600))
				tableCell(deploymentCols, 2, dep.Namespace, p.ink2)
				tableCell(deploymentCols, 3, fmt.Sprintf("%d / %d", dep.Status.AvailableReplicas, dep.Status.Replicas), repCol).Style(style.FontWeight(600))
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

func (a *app) attentionList(p *pal) {
	issues := a.problems(p)
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		pageHead(p, i18n.T("概览"), i18n.T("需要关注"), fmt.Sprintf(i18n.T("%d 项 · %s"), len(issues), i18n.T(a.overviewNamespace)), func() {
			b := ui.ButtonBase().Style(style.Direction(style.Horizontal), style.Gap(4), style.Padding(6, 11), style.Radius(7), style.Background(p.card), style.BorderWidth(1), style.BorderColor(p.hair), style.Align(style.Center)).
				Label(i18n.T("返回概览")).Tooltip(i18n.T("返回概览 · Esc")).OnClick(func() { defer refreshView(); a.openPage("/overview") })
			b.Style(style.Hover(style.BorderColor(p.ink)))
			b.Children(func() {
				ui.Icon(iconBack).Style(style.Width(14), style.Height(14), style.TextColor(p.ink2))
				ui.Text(i18n.T("返回概览")).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(p.ink), style.NoWrap(true))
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
			ui.Row().Style(style.Gap(tableGap), style.Padding(6, pageListInset, 12, pageListInset), style.Align(style.End)).Children(func() {
				a.podBatchBar(p, sel)
			})
		}
		table(p, &a.attentionState, attentionCols, len(issues), func(i int) {
			it := issues[i]
			shell := rowShell()
			// 右键菜单挂着的行保持高亮（菜单打开会拿走 hover），选中的行铺选中色。
			switch {
			case it.pod != nil && a.podSelected(it.pod):
				shell.Style(style.Background(p.selected))
			case it.pod != nil:
				a.trackPodMenu(shell, p, podKey(it.pod))
			}
			over := hoverSignal(shell)
			shell.Style(style.Hover(style.Background(p.hover))).Children(func() {
				colCell(ui.Row(), attentionCols, 0).Style(style.Align(style.Center)).Children(func() {
					ui.Show(func() bool { return it.pod != nil && (len(a.podSel) > 0 || over.Get()) }, func() {
						a.podCheck(p, it.pod)
					}, func() {
						dot(it.col)
					})
				})
				row := styleTableRow(ui.ButtonBase()).Style(style.Grow(1), style.Padding(0)).Label(it.name + " " + it.status)
				row.OnClick(func() { defer refreshView(); a.openPage(it.route) })
				if it.pod != nil {
					row.PopoverMenu(func(m *ui.Menu) {
						m.ItemStyle(menuItemStyle(p))
						a.podSelectItems(m, it.pod, func() {
							for _, q := range issues {
								if q.pod != nil {
									a.setPodSel(q.pod, true)
								}
							}
						})
						a.podActionItems(m, it.pod)
					})
				}
				row.Children(func() {
					tableCell(attentionCols, 1, it.name, p.ink).Style(style.FontWeight(600))
					tableCell(attentionCols, 2, it.note, p.ink2)
					tableBadge(p, attentionCols, 3, it.status, it.col)
				})
			})
		}, i18n.T("无待处理问题"))
	})
}
