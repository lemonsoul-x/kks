package k8s

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"

	"kube-deck/internal/i18n"
)

// PodTraffic 是 kubelet 对 Pod 网络接口的累计计数。
type PodTraffic struct {
	Time             time.Time
	RxBytes, TxBytes *uint64
}

func ReadPodTraffic(ctx context.Context, client ClusterClient, pod *core.Pod) (PodTraffic, error) {
	c, ok := client.(*clusterClient)
	if !ok || pod.Spec.NodeName == "" || pod.UID == "" {
		return PodTraffic{}, fmt.Errorf("%s", i18n.T("暂无节点网络统计"))
	}
	raw, err := c.client.CoreV1().RESTClient().Get().Resource("nodes").Name(pod.Spec.NodeName).SubResource("proxy", "stats", "summary").SetHeader("Accept", "application/json").DoRaw(ctx)
	if err != nil {
		return PodTraffic{}, err
	}
	var summary struct {
		Pods []struct {
			PodRef  struct{ UID types.UID }
			Network PodTraffic
		}
	}
	if err = json.Unmarshal(raw, &summary); err != nil {
		return PodTraffic{}, err
	}
	for _, item := range summary.Pods {
		if item.PodRef.UID == pod.UID && item.Network.RxBytes != nil && item.Network.TxBytes != nil && !item.Network.Time.IsZero() {
			return item.Network, nil
		}
	}
	return PodTraffic{}, fmt.Errorf("%s", i18n.T("节点未提供该 Pod 的网络统计"))
}
