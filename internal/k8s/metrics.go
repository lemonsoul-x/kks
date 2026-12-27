package k8s

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"kks/internal/i18n"
)

// MetricsSample 分别记录节点和 Pod 的采样结果，单侧失败时另一侧仍可用。
type MetricsSample struct {
	Cluster ClusterUsage
	NodeErr error
	Pods    map[string]PodUsage
	PodErr  error
}

func (s MetricsSample) nodes() (ClusterUsage, error)       { return s.Cluster, s.NodeErr }
func (s MetricsSample) pods() (map[string]PodUsage, error) { return s.Pods, s.PodErr }

// SampleMetrics 仅在本轮内共享降级请求，禁止访问的指标不触发降级。
func SampleMetrics(ctx context.Context, source MetricsSource) MetricsSample {
	var result MetricsSample
	c, ok := source.(*clusterClient)
	if !ok {
		result.Cluster, result.NodeErr = source.NodeMetrics(ctx)
		result.Pods, result.PodErr = source.PodMetrics(ctx)
		return result
	}
	summary := sync.OnceValue(func() MetricsSample { return c.summaryMetrics(ctx) })
	var wg sync.WaitGroup
	wg.Go(func() { result.Cluster, result.NodeErr = c.nodeMetrics(ctx, summary) })
	result.Pods, result.PodErr = c.podMetrics(ctx, summary)
	wg.Wait()
	return result
}

type nodeSummary struct {
	Node struct {
		CPU    struct{ UsageNanoCores *uint64 }
		Memory struct{ WorkingSetBytes *int64 }
	}
	Pods []struct {
		Containers []struct {
			Name   string
			CPU    struct{ UsageNanoCores *uint64 }
			Memory struct{ WorkingSetBytes *int64 }
		}
		PodRef struct {
			Namespace string `json:"namespace"`
			Name      string `json:"name"`
		} `json:"podRef"`
		CPU struct {
			UsageNanoCores *uint64 `json:"usageNanoCores"`
		} `json:"cpu"`
		Memory struct {
			WorkingSetBytes *int64 `json:"workingSetBytes"`
		} `json:"memory"`
	} `json:"pods"`
}

func (c *clusterClient) readSummary(ctx context.Context, name string) (nodeSummary, error) {
	var summary nodeSummary
	raw, err := c.client.CoreV1().RESTClient().Get().Resource("nodes").Name(name).SubResource("proxy", "stats", "summary").SetHeader("Accept", "application/json").DoRaw(ctx)
	if err != nil {
		return summary, fmt.Errorf(i18n.T("指标服务不可用，读取节点 %s 统计失败：%w"), name, err)
	}
	if err := json.Unmarshal(raw, &summary); err != nil {
		return summary, fmt.Errorf(i18n.T("解析节点统计：%w"), err)
	}
	return summary, nil
}

func (c *clusterClient) summaryMetrics(ctx context.Context) MetricsSample {
	failed := func(err error) MetricsSample { return MetricsSample{NodeErr: err, PodErr: err} }
	nodes, err := ListNodes(ctx, c)
	if err != nil {
		return failed(fmt.Errorf(i18n.T("无法列出节点：%w"), err))
	}
	if len(nodes.Items) == 0 {
		return failed(fmt.Errorf("%s", i18n.T("暂无节点可供采样")))
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	result := MetricsSample{Pods: make(map[string]PodUsage)}
	// 每次最多保留四份节点摘要，按节点顺序汇总，避免无界并发。
	const limit = 4
	for start := 0; start < len(nodes.Items); start += limit {
		batch := nodes.Items[start:min(start+limit, len(nodes.Items))]
		var data [limit]nodeSummary
		var errs [limit]error
		var wg sync.WaitGroup
		for i := range batch {
			wg.Go(func() {
				data[i], errs[i] = c.readSummary(ctx, batch[i].Name)
				if errs[i] != nil {
					cancel(errs[i])
				}
			})
		}
		wg.Wait()
		for i := range batch {
			if errs[i] != nil {
				return failed(context.Cause(ctx))
			}
			summary := &data[i]
			cpu, mem := summary.Node.CPU.UsageNanoCores, summary.Node.Memory.WorkingSetBytes
			if cpu == nil || mem == nil {
				result.NodeErr = fmt.Errorf(i18n.T("节点 %s 未提供完整的 CPU 和内存统计"), batch[i].Name)
			} else {
				result.Cluster.Cores += float64(*cpu) / 1e9
				result.Cluster.MemBytes += *mem
			}
			summary.addPods(result.Pods)
		}
	}
	if result.NodeErr != nil {
		result.Cluster = ClusterUsage{}
	}
	return result
}

func (summary *nodeSummary) addPods(usage map[string]PodUsage) {
	for _, p := range summary.Pods {
		if p.PodRef.Namespace == "" || p.PodRef.Name == "" ||
			p.CPU.UsageNanoCores == nil || p.Memory.WorkingSetBytes == nil {
			continue
		}
		containers := map[string]ContainerUsage{}
		for _, ct := range p.Containers {
			if ct.CPU.UsageNanoCores != nil && ct.Memory.WorkingSetBytes != nil {
				containers[ct.Name] = ContainerUsage{float64(*ct.CPU.UsageNanoCores) / 1e9, *ct.Memory.WorkingSetBytes}
			}
		}
		usage[p.PodRef.Namespace+"/"+p.PodRef.Name] = PodUsage{
			Containers: containers,
			Cores:      float64(*p.CPU.UsageNanoCores) / 1e9,
			MemBytes:   *p.Memory.WorkingSetBytes,
		}
	}
}
