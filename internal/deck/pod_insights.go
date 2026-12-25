package deck

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"

	"kks/internal/i18n"
)

type podInsights struct {
	metricContainer string
	podMetricErr    error
	network         *networkSamples
	shell           podShell
	trends          map[string][]podPoint
	period          int
	audit           []auditEntry
}

func (a *app) containerCards(c *ui.Context, p *pal, pod *core.Pod) {
	live := a.podUsageOf(pod).Containers
	cardRow(c, func() {
		card(c, p, i18n.T("容器"), func() {
			if pod.Status.Message != "" {
				ui.Text(c, pod.Status.Message).FontSize(12).TextColor(p.warn).MaxLines(3).Tooltip(pod.Status.Message)
			}
			var ephemeral []core.Container
			for _, ct := range pod.Spec.EphemeralContainers {
				ephemeral = append(ephemeral, core.Container(ct.EphemeralContainerCommon))
			}
			// 以声明顺序展示，等待调度或拉取镜像时也能看到完整配置。
			for _, group := range []struct {
				title    string
				specs    []core.Container
				statuses []core.ContainerStatus
			}{
				{i18n.T("初始化容器"), pod.Spec.InitContainers, pod.Status.InitContainerStatuses},
				{"", pod.Spec.Containers, pod.Status.ContainerStatuses},
				{i18n.T("临时容器"), ephemeral, pod.Status.EphemeralContainerStatuses},
			} {
				if len(group.specs) == 0 {
					continue
				}
				if group.title != "" {
					subhead(c, p, group.title)
				}
				for _, ct := range group.specs {
					cs := core.ContainerStatus{Name: ct.Name, Image: ct.Image}
					for _, st := range group.statuses {
						if st.Name == ct.Name {
							cs = st
							break
						}
					}
					subCardBG := p.card.Mix(p.paper, .65)
					if p.dark {
						subCardBG = p.card.Mix(p.paper, .5)
					}
					ui.Column(c.Key(ct.Name)).Radius(9).Background(subCardBG).Border(1, p.hair2).Padding(3, 14, 12, 14).Gap(6).Children(func() {
						containerRow(c, p, *pod, cs)
						ui.Box(c).Height(1).Background(p.hair2)
						u, ok := live[ct.Name]
						cpu, mem := "—", "—"
						if ok {
							cpu = cpuQuantity(int64(u.Cores*1000 + .5))
							mem = fmt.Sprintf("%.1f MiB", float64(u.MemBytes)/(1<<20))
						}
						ports := []string{}
						for _, port := range ct.Ports {
							ports = append(ports, fmt.Sprintf("%d/%s", port.ContainerPort, port.Protocol))
						}
						// 资源列与右侧操作槽分离：无论容器有 1 个还是 2 个按钮，
						// CPU、内存、端口列都在多容器之间保持同一垂直基准线。
						ui.Row(c).FillWidth().Gap(cardGap).AlignItems(ui.Center).Children(func() {
							ui.Row(c).Grow(1).MinWidth(0).Gap(cardGap).AlignItems(ui.Start).Children(func() {
								for _, item := range []struct {
									name, value string
									kind        core.ResourceName
								}{{"CPU", cpu, core.ResourceCPU}, {i18n.T("内存"), mem, core.ResourceMemory}} {
									v := item.value
									if desc := resLine(ct.Resources, item.kind); desc != "" {
										v += "  ·  " + desc
									}
									fact(c, p, item.name, v, p.ink2).Grow(2)
								}
								tcp := 0
								for _, port := range ct.Ports {
									if port.Protocol == core.ProtocolTCP || port.Protocol == "" {
										tcp = int(port.ContainerPort)
										break
									}
								}
								if tcp != 0 && pod.Status.Phase == core.PodRunning {
									factLink(c, p, i18n.T("端口"), strings.Join(ports, i18n.T("、")), p.ink2, i18n.T("配置 TCP 端口转发"), func() {
										a.forwards.pod = podKey(pod)
										a.forwards.remote = fmt.Sprint(tcp)
										a.forwards.local = ""
										a.openPage("/forward")
									})
								} else {
									fact(c, p, i18n.T("端口"), strings.Join(ports, i18n.T("、")), p.ink2)
								}
							})
							ui.Row(c).Width(158).Shrink(0).Justify(ui.End).AlignItems(ui.Center).Gap(6).Children(func() {
								btn(c, p, i18n.T("查看日志")).OnClick(func() { a.logContainer = ct.Name; a.detailTab = 2 })
								if cs.State.Running != nil {
									btn(c, p, i18n.T("进入终端")).OnClick(func() {
										if a.shell.container != ct.Name {
											a.shell.close()
										}
										a.shell.container = ct.Name
										a.detailTab = 6
									})
								}
							})
						})
					})
				}
			}
		})
	})
}

type containerPoint struct {
	name                  string
	cpu, memory, restarts int64
}

type podPoint struct {
	containers            []containerPoint
	at                    time.Time
	uid                   types.UID
	cpu, memory, restarts int64
}

// 复用全局采样，不因打开页签额外请求集群。重建同名 Pod 时隔离旧实例的曲线。
func (a *app) capturePodMetrics(now time.Time) {
	next := make(map[string][]podPoint)
	for i := range a.pods {
		pod := &a.pods[i]
		key := podKey(pod)
		u, ok := a.podUsage[key]
		if !ok {
			continue
		}
		pts := a.trends[key]
		if len(pts) > 0 && pts[0].uid != pod.UID {
			pts = nil
		}
		for len(pts) > 0 && now.Sub(pts[0].at) > time.Hour {
			pts = pts[1:]
		}
		point := podPoint{at: now, uid: pod.UID, cpu: int64(u.Cores*1000 + .5), memory: u.MemBytes, restarts: int64(podRestarts(*pod))}
		if len(pod.Spec.Containers) > 1 || len(pod.Spec.InitContainers) > 0 {
			for _, group := range [][]core.ContainerStatus{pod.Status.InitContainerStatuses, pod.Status.ContainerStatuses} {
				for _, ct := range group {
					if v, found := u.Containers[ct.Name]; found {
						point.containers = append(point.containers, containerPoint{ct.Name, int64(v.Cores*1000 + .5), v.MemBytes, int64(ct.RestartCount)})
					}
				}
			}
		}
		if len(pts) > 0 && now.Sub(pts[len(pts)-1].at) < minSampleInterval/2 {
			pts = pts[:len(pts)-1]
		}
		next[key] = append(pts, point)
	}
	a.trends = next
}

func (a *app) podMetricsPanel(c *ui.Context, p *pal, pod *core.Pod) {
	a.sampleNetwork(c, pod)
	pts := a.trends[podKey(pod)]
	if len(pts) > 0 && pts[0].uid != pod.UID {
		pts = nil
	}
	if a.demoMetrics() && len(pts) == 1 {
		last := pts[0]
		pts = nil
		for i, y := range genSeries(61, .55, 1) {
			pt := last
			pt.at = last.at.Add(time.Duration(i-60) * time.Minute)
			if i < 60 {
				pt.cpu = int64(float64(last.cpu) * y)
				pt.memory = int64(float64(last.memory) * (.6 + .4*y))
			}
			pts = append(pts, pt)
		}
	}
	options := []string{i18n.T("整个 Pod")}
	for _, ct := range podContainers(*pod) {
		options = append(options, ct.Name)
	}
	if !slices.Contains(options, a.metricContainer) || len(options) <= 2 {
		a.metricContainer = options[0]
	}
	ui.Row(c).Wrap().Padding(4, 0, 14, 0).AlignItems(ui.Center).Gap(12).Children(func() {
		seg(c, p, &a.period, i18n.T("15 分钟"), i18n.T("30 分钟"), i18n.T("1 小时"))
		if len(options) > 2 {
			dropDown(c, p, &a.metricContainer, options, i18n.T("指标容器"))
		}
		note := i18n.T("当前连接期间采集")
		if a.demoMetrics() {
			note = i18n.T("演示数据")
		}
		if len(pts) > 0 {
			note += i18n.T(" · 最后采样 ") + pts[len(pts)-1].at.Format("15:04:05")
		}
		if a.podMetricErr != nil {
			ui.Text(c, i18n.T("采样中断 · ")+note).FontSize(12).TextColor(p.warn).Tooltip(a.podMetricErr.Error()).SingleLine().Shrink(1)
		} else {
			ui.Text(c, note).FontSize(12).TextColor(p.mute).SingleLine().Shrink(1)
		}
	})
	span := []time.Duration{15 * time.Minute, 30 * time.Minute, time.Hour}[a.period]
	now := time.Now()
	for len(pts) > 0 && now.Sub(pts[0].at) > span {
		pts = pts[1:]
	}
	if a.metricContainer != options[0] {
		var selected []podPoint
		for _, pt := range pts {
			for _, ct := range pt.containers {
				if ct.name == a.metricContainer {
					pt.cpu, pt.memory, pt.restarts = ct.cpu, ct.memory, ct.restarts
					selected = append(selected, pt)
					break
				}
			}
		}
		pts = selected
	}
	ui.Scroll(c).Grow(1).MinHeight(0).Padding(2, 0, cardGap, 0).Gap(cardGap).Children(func() {
		if a.metricContainer == options[0] {
			cardRow(c, func() { a.podResources(c, p, pod) })
		}
		if len(pts) < 2 {
			panelNote(c, p, i18n.T("至少需要两个采样点才能展示趋势"), p.mute)
			cardRow(c, func() { a.podNetworkCard(c, p, pod, now, span) })
			return
		}
		cardRow(c, func() {
			for i, title := range []string{i18n.T("CPU 用量"), i18n.T("内存用量"), i18n.T("累计重启")} {
				ys := make([]float32, len(pts))
				xs := make([]float32, len(pts))
				var peak int64
				format := []func(int64) string{cpuQuantity, func(n int64) string { return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20)) }, func(n int64) string { return fmt.Sprint(n) }}[i]
				for j, s := range pts {
					v := [3]int64{s.cpu, s.memory, s.restarts}[i]
					peak = max(peak, v)
					ys[j] = float32(v)
					xs[j] = 1 - float32(now.Sub(s.at))/float32(span)
				}
				for j := range ys {
					ys[j] /= float32(max(peak, 1))
				}
				col := []ui.Color{p.green, p.blue, p.ink2}[i]
				card(c, p, title, func() {
					ui.Text(c, i18n.T("峰值 ")+format(peak)).FontSize(12).TextColor(p.mute)
					podPlot(c, p, now, span, xs, ys, nil, col, i == 2)
				}).Basis(414)
			}
			a.podNetworkCard(c, p, pod, now, span)
		})
	})
}

func podPlot(c *ui.Context, p *pal, now time.Time, span time.Duration, xs, ys, other []float32, col ui.Color, steps bool) {
	curve := chart.CurveLinear
	if steps {
		curve = chart.CurveStepAfter
	}
	axes := chart.Axes{Bottom: []chart.Tick{{At: 0, Label: now.Add(-span).Format("15:04")}, {At: 1, Label: now.Format("15:04")}}, Label: func(_ chart.Side, t chart.Tick) { ui.Text(c, t.Label).FontSize(10).TextColor(p.mute).NoWrap() }}
	chart.Plot(c, axes, func(area ui.Element) {
		area.Draw(func(pt *ui.Painter, r ui.Rect) {
			for j := 0; j <= 4; j++ {
				y := r.Y + r.H*float32(j)/4
				pt.Line(r.X, y, r.X+r.W, y, 1, p.hair2)
			}
			pt.FillPathGradient(chart.Area(r, xs, nil, ys, curve), ui.LinearGradient{From: col.Alpha(.2), To: col.Alpha(0), Angle: 180})
			pt.StrokePath(chart.Line(r, xs, ys, curve), 2, col)
			if other != nil {
				pt.StrokePath(chart.Line(r, xs, other, curve), 2, p.blue)
			}
		})
	}).Height(148).Margin(2, 14, 0, 14)
}

type auditEntry struct {
	at          time.Time
	key, action string
	failed      bool
}

// 本地只保留操作类型和结果，不保存日志、终端输入或清单内容。
func (a *app) recordAudit(key, action string, err error) {
	a.audit = append(a.audit, auditEntry{time.Now(), key, action, err != nil})
	if len(a.audit) > 500 {
		a.audit = a.audit[1:]
	}
}

func (a *app) podAuditPanel(c *ui.Context, p *pal, pod *core.Pod) {
	ui.Column(c).Padding(16, 20).Gap(6).Children(func() {
		dashboardHeading(c, p, i18n.T("操作记录"), func() {
			if a.client != nil {
				cfg := a.client.Config()
				label := cfg.Name
				if cfg.Account != "" {
					label += " · " + cfg.Account
				}
				ui.Text(c, label).FontSize(12).TextColor(p.mute).SingleLine().MaxWidthPercent(65).Tooltip(i18n.T("当前上下文和凭据名称"))
			}
		})
		ui.Text(c, i18n.T("仅显示本次连接中 KKS 对该名称的操作，最多 50 条。")).FontSize(12).TextColor(p.mute)
	})
	ui.Scroll(c).Grow(1).MinHeight(0).Padding(0, 20).Children(func() {
		n := 0
		for _, e := range slices.Backward(a.audit) {
			if e.key != podKey(pod) {
				continue
			}
			ui.Row(c).Height(42).Gap(16).AlignItems(ui.Center).Children(func() {
				ui.Text(c, e.at.Format("01-02 15:04:05")).FontSize(12).TextColor(p.mute)
				action, container, _ := strings.Cut(e.action, " · ")
				label := i18n.T(action)
				if container != "" {
					label += " · " + container
				}
				ui.Text(c, label).FontSize(13).TextColor(p.ink).Grow(1).SingleLine()
				if e.failed {
					tag(c, p, i18n.T("失败"), p.signal)
				} else {
					tag(c, p, i18n.T("成功"), p.good)
				}
			})
			n++
			if n == 50 {
				break
			}
		}
		if n == 0 {
			panelNote(c, p, i18n.T("暂无操作记录"), p.mute)
		}
	})
}
