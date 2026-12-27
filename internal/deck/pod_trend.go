package deck

import (
	"time"

	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"
)

// 每个 Pod 只保存一次 UID 和容器名。采样点不持有指针，时间为 Unix 纳秒。
type podTrend struct {
	uid        types.UID
	total      pointSeries
	containers map[string]*pointSeries
}
type podPoint struct{ at, cpu, memory, restarts int64 }

func (p podPoint) time() time.Time { return time.Unix(0, p.at) }

type pointSeries struct {
	data       []podPoint
	head, size int
}

func (s *pointSeries) last() *podPoint { return &s.data[(s.head+s.size-1)%len(s.data)] }

// 仅查看详情时按时间顺序展开需要的区间。
func (s *pointSeries) window(start time.Time) []podPoint {
	if s == nil {
		return nil
	}
	out := make([]podPoint, 0, s.size)
	for i := range s.size {
		p := s.data[(s.head+i)%len(s.data)]
		if p.at >= start.UnixNano() {
			out = append(out, p)
		}
	}
	return out
}

func (s *pointSeries) add(p podPoint) {
	for s.size > 0 && p.at-s.data[s.head].at > int64(time.Hour) {
		s.head = (s.head + 1) % len(s.data)
		s.size--
	}
	if s.size > 0 && p.at-s.last().at < int64(minSampleInterval/2) {
		*s.last() = p
		return
	}
	if s.size == len(s.data) {
		// 先按需扩容，常用采样间隔对应 13、31、61、121 或 241 个点。
		n := min(max(4, 2*s.size), metricsWindow)
		if n <= s.size {
			// 手动刷新可能在两次自动采样之间追加数据。
			n = s.size * 2
		}
		data := make([]podPoint, n)
		copied := copy(data, s.data[s.head:])
		copy(data[copied:], s.data[:s.head])
		s.data, s.head = data, 0
	}
	s.data[(s.head+s.size)%len(s.data)] = p
	s.size++
}

func (a *app) trendFor(pod *core.Pod) *podTrend {
	tr := a.trends[podKey(pod)]
	if tr != nil && tr.uid == pod.UID {
		return tr
	}
	return nil
}

func (a *app) capturePodMetrics(now time.Time) {
	if a.trends == nil {
		a.trends = make(map[string]*podTrend)
	}
	for key := range a.trends {
		if _, ok := a.podUsage[key]; !ok {
			delete(a.trends, key)
		}
	}
	for i := range a.pods {
		pod := &a.pods[i]
		key := podKey(pod)
		u, ok := a.podUsage[key]
		if !ok {
			continue
		}
		tr := a.trends[key]
		if tr == nil || tr.uid != pod.UID {
			tr = &podTrend{uid: pod.UID}
			a.trends[key] = tr
		}
		tr.total.add(podPoint{now.UnixNano(), int64(u.Cores*1000 + .5), u.MemBytes, int64(podRestarts(*pod))})
		if len(pod.Spec.Containers) <= 1 && len(pod.Spec.InitContainers) == 0 {
			continue
		}
		if tr.containers == nil {
			tr.containers = make(map[string]*pointSeries)
		}
		for _, group := range [][]core.ContainerStatus{pod.Status.InitContainerStatuses, pod.Status.ContainerStatuses} {
			for _, ct := range group {
				v, found := u.Containers[ct.Name]
				if !found {
					continue
				}
				series := tr.containers[ct.Name]
				if series == nil {
					series = &pointSeries{}
					tr.containers[ct.Name] = series
				}
				series.add(podPoint{now.UnixNano(), int64(v.Cores*1000 + .5), v.MemBytes, int64(ct.RestartCount)})
			}
		}
		for name, series := range tr.containers {
			if now.Sub(series.last().time()) > time.Hour {
				delete(tr.containers, name)
			}
		}
	}
}
