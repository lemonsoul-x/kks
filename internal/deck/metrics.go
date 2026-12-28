package deck

import (
	"context"
	"time"

	"kks/internal/domain"
	"kks/internal/i18n"
	"kks/internal/k8s"
	"kks/internal/service"
)

// recordPodUsage 更新 Pod 列表的实时用量；采样失败时保留上一次的值，等下次采样覆盖。
func (a *App) RecordPodUsage(usage map[string]k8s.PodUsage, err error) {
	a.podMetricErr = err
	if err != nil {
		return
	}
	a.PodUsage = usage
	a.CapturePodMetrics(time.Now())
}

// pushSample 追加一个采样点，满了就挤掉最旧的，内存恒定。
func (a *App) PushSample(s service.UsageSample) {
	a.Samples = service.PushSample(a.Samples, s)
}

// startMetricsSampler 立即采样一次，之后按设置的间隔采样。采样在后台 goroutine 做，
// 写入与重绘经 win.Update 回到主线程（mygo 的后台线程改状态模式），
// 因此 a.samples 不会与渲染并发访问。
func (a *App) startMetricsSampler(ms k8s.MetricsSource) {
	ctx, cancel := context.WithCancel(context.Background())
	a.MetricsCancel = cancel
	interval := a.SampleInterval
	go func() {
		tick := time.NewTicker(interval)
		defer tick.Stop()
		for {
			sctx, scancel := context.WithTimeout(ctx, 10*time.Second)
			u, err := ms.NodeMetrics(sctx)
			scancel()
			sctx, scancel = context.WithTimeout(ctx, 10*time.Second)
			pods, podErr := ms.PodMetrics(sctx)
			scancel()
			a.win.Update(func() {
				if ctx.Err() != nil {
					return // 已切走集群，丢弃过期结果。
				}
				a.recordMetrics(u, err, false)
				a.RecordPodUsage(pods, podErr)
			})
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
}

func (a *App) recordMetrics(u k8s.ClusterUsage, err error, manual bool) {
	wasFailed := a.MetricsErr != ""
	defer func() {
		if failed := a.MetricsErr != ""; failed != wasFailed && !manual {
			if failed {
				a.desktop("/overview", i18n.T("资源利用率采样失败"), service.LevelWarning)
			} else {
				a.desktop("/overview", i18n.T("资源利用率采样已恢复"), service.LevelInfo)
			}
		}
	}()
	if err != nil {
		a.MetricsErr = err.Error()
		return
	}
	allocC, allocM := domain.ClusterAllocatable(a.Nodes)
	if allocC <= 0 || allocM <= 0 {
		a.MetricsErr = i18n.T("无法获取节点可分配容量")
		return
	}
	a.MetricsErr = ""
	sample := service.UsageSample{At: time.Now(), CPU: min(u.Cores/(float64(allocC)/1000), 1), Mem: min(float64(u.MemBytes)/float64(allocM), 1)}
	// 同一采样周期内手动刷新只更新最后一个点。
	if n := len(a.Samples); n > 0 && a.Samples[n-1].At.Truncate(a.SampleInterval).Equal(sample.At.Truncate(a.SampleInterval)) {
		a.Samples[n-1] = sample
	} else {
		a.PushSample(sample)
	}
	a.SaveSamples()
}
