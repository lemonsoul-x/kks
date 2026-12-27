package k8s

import (
	"context"
	"encoding/json"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	policyv1 "k8s.io/api/policy/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	"kks/internal/i18n"
)

// SetNodeSchedulable 控制节点是否允许调度新 Pod（schedulable=false 为 Cordon，true 为 Uncordon）。
func SetNodeSchedulable(ctx context.Context, client ClusterClient, name string, schedulable bool) error {
	if _, ok := client.(*Mock); ok {
		return fmt.Errorf("%s", i18n.T("演示模式不执行集群操作"))
	}
	raw, err := json.Marshal(map[string]any{
		"spec": map[string]any{"unschedulable": !schedulable},
	})
	if err != nil {
		return err
	}
	_, err = client.Kubernetes().CoreV1().Nodes().Patch(ctx, name, types.StrategicMergePatchType, raw, metav1.PatchOptions{})
	return err
}

// DrainResult 汇总节点驱逐结果。
type DrainResult struct {
	Evicted  int
	Skipped  int
	Failed   int
	FirstErr string
}

// DrainNode 先将节点设为不可调度（Cordon），再安全驱逐其上的普通 Pod（跳过静态 Pod、DaemonSet Pod 与已结束 Pod）。
func DrainNode(ctx context.Context, client ClusterClient, nodeName string) (DrainResult, error) {
	if _, ok := client.(*Mock); ok {
		return DrainResult{}, fmt.Errorf("%s", i18n.T("演示模式不执行集群操作"))
	}
	if err := SetNodeSchedulable(ctx, client, nodeName, false); err != nil {
		return DrainResult{}, fmt.Errorf(i18n.T("禁止节点调度失败：%w"), err)
	}
	pods, err := client.Kubernetes().CoreV1().Pods("").List(ctx, metav1.ListOptions{
		FieldSelector: "spec.nodeName=" + nodeName,
	})
	if err != nil {
		return DrainResult{}, err
	}
	var res DrainResult
	for i := range pods.Items {
		p := &pods.Items[i]
		if shouldSkipDrain(p) {
			res.Skipped++
			continue
		}
		ev := &policyv1.Eviction{
			ObjectMeta: metav1.ObjectMeta{Name: p.Name, Namespace: p.Namespace},
			DeleteOptions: &metav1.DeleteOptions{
				Preconditions: &metav1.Preconditions{UID: &p.UID},
			},
		}
		if err := client.Kubernetes().CoreV1().Pods(p.Namespace).EvictV1(ctx, ev); err != nil {
			res.Failed++
			if res.FirstErr == "" {
				res.FirstErr = p.Namespace + "/" + p.Name + ": " + err.Error()
			}
		} else {
			res.Evicted++
		}
	}
	return res, nil
}

func shouldSkipDrain(p *corev1.Pod) bool {
	if p.DeletionTimestamp != nil || p.Status.Phase == corev1.PodSucceeded || p.Status.Phase == corev1.PodFailed {
		return true
	}
	if p.Annotations[corev1.MirrorPodAnnotationKey] != "" {
		return true
	}
	if ref := metav1.GetControllerOf(p); ref != nil && ref.Kind == "DaemonSet" {
		return true
	}
	return false
}
