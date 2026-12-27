package service

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"

	"kks/internal/domain"
	"kks/internal/i18n"
	"kks/internal/k8s"
)

// UsageSample 是一个时间点的集群利用率（0..1）。
type UsageSample struct {
	At       time.Time
	CPU, Mem float64
}

// ContainerPoint 记录单个容器在某时刻的 CPU/内存与重启数采样点。
type ContainerPoint struct {
	Name                  string
	CPU, Memory, Restarts int64
}

// PodPoint 记录单个 Pod 在某时刻的汇总与各容器采样点。
type PodPoint struct {
	Containers            []ContainerPoint
	At                    time.Time
	UID                   types.UID
	CPU, Memory, Restarts int64
}

// 按最短采样间隔保留一小时的历史数据。
const (
	MinSampleInterval = 15 * time.Second
	MetricsWindow     = int(time.Hour/MinSampleInterval) + 1
)

// SampleIntervals 是用户可选的采样周期列表。
var SampleIntervals = []time.Duration{MinSampleInterval, 30 * time.Second, time.Minute, 2 * time.Minute, 5 * time.Minute}

// PushSample 追加一个集群利用率采样点，超出窗口时淘汰最旧记录。
func PushSample(samples []UsageSample, s UsageSample) []UsageSample {
	if len(samples) >= MetricsWindow {
		copy(samples, samples[1:])
		samples[len(samples)-1] = s
		return samples
	}
	return append(samples, s)
}

// DemoSamples 生成演示模式的一小时模拟利用率曲线。
func DemoSamples(now time.Time) []UsageSample {
	const points = 61
	cpu, mem := domain.GenSeries(points, 0.25, 0.84), domain.GenSeries(points, 0.15, 0.65)
	out := make([]UsageSample, 0, points)
	for i := range cpu {
		out = append(out, UsageSample{
			At:  now.Add(time.Duration(i-points+1) * time.Minute),
			CPU: cpu[i],
			Mem: mem[i],
		})
	}
	return out
}

// MetricsFile 返回指定集群的采样历史磁盘缓存路径。
func MetricsFile(cacheFile string, client k8s.ClusterClient) string {
	if cacheFile == "" || client == nil {
		return ""
	}
	if _, demo := client.(*k8s.Mock); demo {
		return ""
	}
	cfg := client.Config()
	key := sha256.Sum256([]byte(cfg.Host + "\x00" + cfg.Name))
	return filepath.Join(filepath.Dir(cacheFile), "metrics", fmt.Sprintf("%x.json", key))
}

// RestoreSamples 从本地缓存恢复最近一小时内的合法采样历史。
func RestoreSamples(path string, now time.Time) []UsageSample {
	if path == "" {
		return nil
	}
	raw, err := os.ReadFile(path)
	var history []UsageSample
	if err != nil || json.Unmarshal(raw, &history) != nil {
		return nil
	}
	var out []UsageSample
	last := now.Add(-time.Hour)
	for _, s := range history {
		if !s.At.After(last) || s.At.After(now) || s.CPU < 0 || s.CPU > 1 || s.Mem < 0 || s.Mem > 1 {
			continue
		}
		out = PushSample(out, s)
		last = s.At
	}
	return out
}

// SaveSamples 将集群利用率历史原子落盘到缓存文件。
func SaveSamples(path string, samples []UsageSample) {
	if path == "" {
		return
	}
	raw, err := json.Marshal(samples)
	if err == nil {
		err = SaveSetting(path+".tmp", string(raw))
	}
	if err == nil {
		err = os.Rename(path+".tmp", path)
	}
	if err != nil {
		log.Printf(i18n.T("保存采样数据失败：%v"), err)
	}
}

// CapturePodMetrics 依据当前 Pod 列表与实时用量更新各 Pod 的一小时趋势曲线（同名重建按 UID 隔离）。
func CapturePodMetrics(pods []corev1.Pod, usage map[string]k8s.PodUsage, prev map[string][]PodPoint, now time.Time) map[string][]PodPoint {
	next := make(map[string][]PodPoint)
	for i := range pods {
		pod := &pods[i]
		key := domain.PodKey(pod)
		u, ok := usage[key]
		if !ok {
			continue
		}
		pts := prev[key]
		if len(pts) > 0 && pts[0].UID != pod.UID {
			pts = nil
		}
		for len(pts) > 0 && now.Sub(pts[0].At) > time.Hour {
			pts = pts[1:]
		}
		point := PodPoint{
			At:       now,
			UID:      pod.UID,
			CPU:      int64(u.Cores*1000 + .5),
			Memory:   u.MemBytes,
			Restarts: int64(domain.PodRestarts(*pod)),
		}
		if len(pod.Spec.Containers) > 1 || len(pod.Spec.InitContainers) > 0 {
			for _, group := range [][]corev1.ContainerStatus{pod.Status.InitContainerStatuses, pod.Status.ContainerStatuses} {
				for _, ct := range group {
					if v, found := u.Containers[ct.Name]; found {
						point.Containers = append(point.Containers, ContainerPoint{
							Name:     ct.Name,
							CPU:      int64(v.Cores*1000 + .5),
							Memory:   v.MemBytes,
							Restarts: int64(ct.RestartCount),
						})
					}
				}
			}
		}
		if len(pts) > 0 && now.Sub(pts[len(pts)-1].At) < MinSampleInterval/2 {
			pts = pts[:len(pts)-1]
		}
		next[key] = append(pts, point)
	}
	return next
}
