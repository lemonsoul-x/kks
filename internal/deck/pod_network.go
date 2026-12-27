package deck

import (
	"context"
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"

	"kks/internal/domain"
	"kks/internal/i18n"
	"kks/internal/k8s"
	"kks/internal/service"
	"kks/internal/ui/kit"
	"kks/internal/ui/pages"
)

type networkSamples struct {
	uid    types.UID
	next   time.Time
	busy   bool
	err    error
	points []k8s.PodTraffic
}

// 网络计数不在 Metrics API 中，仅在查看指标时读取当前 Pod 所在节点。
func (a *app) sampleNetwork(c *ui.Context, pod *core.Pod) {
	if a.demoMetrics() || pod.Spec.NodeName == "" || pod.Spec.HostNetwork || a.win == nil {
		return
	}
	if a.network == nil || a.network.uid != pod.UID {
		a.network = &networkSamples{uid: pod.UID}
	}
	s := a.network
	if s.busy {
		return
	}
	if wait := time.Until(s.next); wait > 0 {
		c.After(wait)
		return
	}
	s.busy = true
	client, win := a.client, a.win
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		point, err := k8s.ReadPodTraffic(ctx, client, pod)
		win.Update(func() {
			if a.network != s || client != a.client {
				return
			}
			s.busy = false
			s.err = err
			s.next = time.Now().Add(max(a.sampleInterval, service.MinSampleInterval))
			if err != nil {
				return
			}
			n := len(s.points)
			if n > 0 && !point.Time.After(s.points[n-1].Time) {
				return
			}
			if n >= service.MetricsWindow {
				s.points = s.points[1:]
			}
			s.points = append(s.points, point)
		})
	}()
}

func (a *app) podNetworkCard(c *ui.Context, p *kit.Palette, pod *core.Pod, now time.Time, span time.Duration) {
	kit.Card(c, p, i18n.T("网络吞吐"), func() {
		if pod.Spec.NodeName == "" {
			kit.PanelNote(c, p, i18n.T("Pod 尚未调度"), p.Mute)
			return
		}
		if pod.Spec.HostNetwork {
			kit.PanelNote(c, p, i18n.T("使用主机网络，无法单独统计此 Pod 的流量"), p.Mute)
			return
		}
		var xs, rx, tx []float32
		if a.demoMetrics() {
			for i, v := range domain.GenSeries(31, 8, 52) {
				xs = append(xs, float32(i)/30)
				rx = append(rx, float32(v))
				tx = append(tx, float32(32-v*.4))
			}
		} else if s := a.network; s != nil && s.uid == pod.UID {
			if s.err != nil {
				ui.Text(c, i18n.T("无法读取节点网络统计")).FontSize(12).TextColor(p.Mute).Tooltip(s.err.Error())
				return
			}
			for i, b := range s.points {
				if i == 0 || now.Sub(b.Time) > span {
					continue
				}
				prev := s.points[i-1]
				if *b.RxBytes < *prev.RxBytes || *b.TxBytes < *prev.TxBytes {
					continue
				}
				sec := b.Time.Sub(prev.Time).Seconds()
				xs = append(xs, min(1, 1-float32(now.Sub(b.Time))/float32(span)))
				rx = append(rx, float32(float64(*b.RxBytes-*prev.RxBytes)/sec/1024))
				tx = append(tx, float32(float64(*b.TxBytes-*prev.TxBytes)/sec/1024))
			}
		}
		if len(xs) == 0 {
			kit.PanelNote(c, p, i18n.T("等待节点上报网络采样"), p.Mute)
			return
		}
		n := len(xs) - 1
		ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
			kit.Dot(c, p.Green)
			ui.Text(c, fmt.Sprintf(i18n.T("接收 %.1f KiB/s"), rx[n])).FontSize(12).TextColor(p.Ink2)
			kit.Dot(c, p.Blue)
			ui.Text(c, fmt.Sprintf(i18n.T("发送 %.1f KiB/s"), tx[n])).FontSize(12).TextColor(p.Ink2)
		})
		if n == 0 {
			return
		}
		var peak float32 = 1
		for i := range xs {
			peak = max(peak, rx[i], tx[i])
		}
		for i := range xs {
			rx[i] /= peak
			tx[i] /= peak
		}
		pages.PodMetricPlot(c, p, now, span, xs, rx, tx, p.Green, false)
	}).Basis(414)
}
