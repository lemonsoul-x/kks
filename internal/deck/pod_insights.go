package deck

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	core "k8s.io/api/core/v1"

	"kks/internal/domain"
	"kks/internal/i18n"
	"kks/internal/service"
	"kks/internal/ui/kit"
	"kks/internal/ui/pages"
)

type podInsights struct {
	metricContainer string
	podMetricErr    error
	network         *networkSamples
	shell           podShell
	trends          map[string][]service.PodPoint
	period          int
	audit           []service.AuditEntry
}

func (a *app) containerCards(c *ui.Context, p *kit.Palette, pod *core.Pod) {
	live := a.podUsageOf(pod).Containers
	kit.CardRow(c, func() {
		kit.Card(c, p, i18n.T("容器"), func() {
			if pod.Status.Message != "" {
				ui.Text(c, pod.Status.Message).FontSize(12).TextColor(p.Warn).MaxLines(3).Tooltip(pod.Status.Message)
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
					kit.Subhead(c, p, group.title)
				}
				for _, ct := range group.specs {
					cs := core.ContainerStatus{Name: ct.Name, Image: ct.Image}
					for _, st := range group.statuses {
						if st.Name == ct.Name {
							cs = st
							break
						}
					}
					subCardBG := p.Card.Mix(p.Paper, .65)
					if p.Dark {
						subCardBG = p.Card.Mix(p.Paper, .5)
					}
					ui.Column(c.Key(ct.Name)).Radius(9).Background(subCardBG).Border(1, p.Hair2).Padding(3, 14, 12, 14).Gap(6).Children(func() {
						pages.PodContainerRow(c, p, *pod, cs)
						ui.Box(c).Height(1).Background(p.Hair2)
						u, ok := live[ct.Name]
						cpu, mem := "—", "—"
						if ok {
							cpu = domain.CPUQuantity(int64(u.Cores*1000 + .5))
							mem = fmt.Sprintf("%.1f MiB", float64(u.MemBytes)/(1<<20))
						}
						ports := []string{}
						for _, port := range ct.Ports {
							ports = append(ports, fmt.Sprintf("%d/%s", port.ContainerPort, port.Protocol))
						}
						// 资源列与右侧操作槽分离：无论容器有 1 个还是 2 个按钮，
						// CPU、内存、端口列都在多容器之间保持同一垂直基准线。
						ui.Row(c).FillWidth().Gap(kit.CardGap).AlignItems(ui.Center).Children(func() {
							ui.Row(c).Grow(1).MinWidth(0).Gap(kit.CardGap).AlignItems(ui.Start).Children(func() {
								for _, item := range []struct {
									name, value string
									kind        core.ResourceName
								}{{"CPU", cpu, core.ResourceCPU}, {i18n.T("内存"), mem, core.ResourceMemory}} {
									v := item.value
									if desc := domain.ResLine(ct.Resources, item.kind); desc != "" {
										v += "  ·  " + desc
									}
									kit.Fact(c, p, item.name, v, p.Ink2).Grow(2)
								}
								tcp := 0
								for _, port := range ct.Ports {
									if port.Protocol == core.ProtocolTCP || port.Protocol == "" {
										tcp = int(port.ContainerPort)
										break
									}
								}
								if tcp != 0 && pod.Status.Phase == core.PodRunning {
									kit.FactLink(c, p, i18n.T("端口"), strings.Join(ports, i18n.T("、")), p.Ink2, i18n.T("配置 TCP 端口转发"), func() {
										a.forwards.Pod = domain.PodKey(pod)
										a.forwards.Remote = fmt.Sprint(tcp)
										a.forwards.Local = ""
										a.openPage("/forward")
									})
								} else {
									kit.Fact(c, p, i18n.T("端口"), strings.Join(ports, i18n.T("、")), p.Ink2)
								}
							})
							ui.Row(c).Width(158).Shrink(0).Justify(ui.End).AlignItems(ui.Center).Gap(6).Children(func() {
								kit.Btn(c, p, i18n.T("查看日志")).OnClick(func() { a.logContainer = ct.Name; a.detailTab = 2 })
								if cs.State.Running != nil {
									kit.Btn(c, p, i18n.T("进入终端")).OnClick(func() {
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

// 复用全局采样，不因打开页签额外请求集群。重建同名 Pod 时隔离旧实例的曲线。
func (a *app) capturePodMetrics(now time.Time) {
	a.trends = service.CapturePodMetrics(a.Pods, a.podUsage, a.trends, now)
}

func (a *app) podMetricsPanel(c *ui.Context, p *kit.Palette, pod *core.Pod) {
	a.sampleNetwork(c, pod)
	pts := a.trends[domain.PodKey(pod)]
	if len(pts) > 0 && pts[0].UID != pod.UID {
		pts = nil
	}
	if a.demoMetrics() && len(pts) == 1 {
		last := pts[0]
		pts = nil
		for i, y := range domain.GenSeries(61, .55, 1) {
			pt := last
			pt.At = last.At.Add(time.Duration(i-60) * time.Minute)
			if i < 60 {
				pt.CPU = int64(float64(last.CPU) * y)
				pt.Memory = int64(float64(last.Memory) * (.6 + .4*y))
			}
			pts = append(pts, pt)
		}
	}
	options := []string{i18n.T("整个 Pod")}
	for _, ct := range domain.PodContainers(*pod) {
		options = append(options, ct.Name)
	}
	if !slices.Contains(options, a.metricContainer) || len(options) <= 2 {
		a.metricContainer = options[0]
	}
	ui.Row(c).Wrap().Padding(4, 0, 14, 0).AlignItems(ui.Center).Gap(12).Children(func() {
		kit.Seg(c, p, &a.period, i18n.T("15 分钟"), i18n.T("30 分钟"), i18n.T("1 小时"))
		if len(options) > 2 {
			kit.DropDown(c, p, &a.metricContainer, options, i18n.T("指标容器"))
		}
		note := i18n.T("当前连接期间采集")
		if a.demoMetrics() {
			note = i18n.T("演示数据")
		}
		if len(pts) > 0 {
			note += i18n.T(" · 最后采样 ") + pts[len(pts)-1].At.Format("15:04:05")
		}
		if a.podMetricErr != nil {
			ui.Text(c, i18n.T("采样中断 · ")+note).FontSize(12).TextColor(p.Warn).Tooltip(a.podMetricErr.Error()).SingleLine().Shrink(1)
		} else {
			ui.Text(c, note).FontSize(12).TextColor(p.Mute).SingleLine().Shrink(1)
		}
	})
	span := []time.Duration{15 * time.Minute, 30 * time.Minute, time.Hour}[a.period]
	now := time.Now()
	for len(pts) > 0 && now.Sub(pts[0].At) > span {
		pts = pts[1:]
	}
	if a.metricContainer != options[0] {
		var selected []service.PodPoint
		for _, pt := range pts {
			for _, ct := range pt.Containers {
				if ct.Name == a.metricContainer {
					pt.CPU, pt.Memory, pt.Restarts = ct.CPU, ct.Memory, ct.Restarts
					selected = append(selected, pt)
					break
				}
			}
		}
		pts = selected
	}
	ui.Scroll(c).Grow(1).MinHeight(0).Padding(2, 0, kit.CardGap, 0).Gap(kit.CardGap).Children(func() {
		if a.metricContainer == options[0] {
			kit.CardRow(c, func() { a.podResources(c, p, pod) })
		}
		if len(pts) < 2 {
			kit.PanelNote(c, p, i18n.T("至少需要两个采样点才能展示趋势"), p.Mute)
			kit.CardRow(c, func() { a.podNetworkCard(c, p, pod, now, span) })
			return
		}
		kit.CardRow(c, func() {
			for i, title := range []string{i18n.T("CPU 用量"), i18n.T("内存用量"), i18n.T("累计重启")} {
				ys := make([]float32, len(pts))
				xs := make([]float32, len(pts))
				var peak int64
				format := []func(int64) string{domain.CPUQuantity, func(n int64) string { return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20)) }, func(n int64) string { return fmt.Sprint(n) }}[i]
				for j, s := range pts {
					v := [3]int64{s.CPU, s.Memory, s.Restarts}[i]
					peak = max(peak, v)
					ys[j] = float32(v)
					xs[j] = 1 - float32(now.Sub(s.At))/float32(span)
				}
				for j := range ys {
					ys[j] /= float32(max(peak, 1))
				}
				col := []ui.Color{p.Green, p.Blue, p.Ink2}[i]
				kit.Card(c, p, title, func() {
					ui.Text(c, i18n.T("峰值 ")+format(peak)).FontSize(12).TextColor(p.Mute)
					pages.PodMetricPlot(c, p, now, span, xs, ys, nil, col, i == 2)
				}).Basis(414)
			}
			a.podNetworkCard(c, p, pod, now, span)
		})
	})
}

// 本地只保留操作类型和结果，不保存日志、终端输入或清单内容。
func (a *app) recordAudit(key, action string, err error) {
	a.audit = service.RecordAudit(a.audit, key, action, err)
}

func (a *app) podAuditPanel(c *ui.Context, p *kit.Palette, pod *core.Pod) {
	label := ""
	if a.client != nil {
		cfg := a.client.Config()
		label = cfg.Name
		if cfg.Account != "" {
			label += " · " + cfg.Account
		}
	}
	pages.RenderPodAudit(c, p, pages.PodAuditProps{
		ContextLabel: label,
		PodKey:       domain.PodKey(pod),
		Entries:      a.audit,
	})
}
