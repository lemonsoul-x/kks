package k8s

import (
	"context"
	"fmt"

	autoscalingv1 "k8s.io/api/autoscaling/v1"
	corev1 "k8s.io/api/core/v1"
	policyv1 "k8s.io/api/policy/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"kube-deck/internal/i18n"
)

const (
	RestartPod = "重启"
	StopPod    = "停止"
	DeletePod  = "删除"
)

func PodActionReason(pod *corev1.Pod, action string) string {
	if pod.DeletionTimestamp != nil {
		return i18n.T("Pod 正在终止")
	}
	if pod.Annotations[corev1.MirrorPodAnnotationKey] != "" {
		return i18n.T("静态 Pod 由节点管理")
	}
	if pod.UID == "" {
		return i18n.T("缺少 Pod 标识")
	}
	if action == DeletePod {
		return ""
	}
	ref := metav1.GetControllerOf(pod)
	if ref == nil || ref.APIVersion != "apps/v1" || ref.UID == "" {
		return i18n.T("需要受支持的工作负载控制器")
	}
	if ref.Kind == "ReplicaSet" || ref.Kind == "StatefulSet" || (ref.Kind == "DaemonSet" && action == RestartPod) {
		return ""
	}
	return i18n.T("该控制器不支持此操作")
}

// PodAction 将确认文案和对应的写操作绑定在同一份资源快照上。
type PodAction struct {
	Message string
	Run     func(context.Context) error
}

func PreparePodAction(ctx context.Context, client ClusterClient, pod *corev1.Pod, action string) (PodAction, error) {
	if reason := PodActionReason(pod, action); reason != "" {
		return PodAction{}, fmt.Errorf("%s", reason)
	}
	pods := client.Kubernetes().CoreV1().Pods(pod.Namespace)
	opts := metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &pod.UID}}
	switch action {
	case DeletePod:
		return PodAction{i18n.T("将正常终止并删除此 Pod。未持久化的数据会丢失，控制器可能自动补建实例。"), func(ctx context.Context) error {
			return pods.Delete(ctx, pod.Name, opts)
		}}, nil
	case RestartPod:
		opts.Preconditions.ResourceVersion = &pod.ResourceVersion
		return PodAction{i18n.T("将驱逐此 Pod，由控制器补建实例。服务可能短暂中断，未持久化的数据会丢失。"), func(ctx context.Context) error {
			return pods.EvictV1(ctx, &policyv1.Eviction{ObjectMeta: metav1.ObjectMeta{Name: pod.Name, Namespace: pod.Namespace}, DeleteOptions: &opts})
		}}, nil
	case StopPod:
		return prepareStop(ctx, client, pod)
	default:
		return PodAction{}, fmt.Errorf("%s", i18n.T("未知 Pod 操作"))
	}
}

type scaleClient interface {
	GetScale(context.Context, string, metav1.GetOptions) (*autoscalingv1.Scale, error)
	UpdateScale(context.Context, string, *autoscalingv1.Scale, metav1.UpdateOptions) (*autoscalingv1.Scale, error)
}

func prepareStop(ctx context.Context, client ClusterClient, pod *corev1.Pod) (PodAction, error) {
	ref := metav1.GetControllerOf(pod)
	apps := client.Kubernetes().AppsV1()
	var target scaleClient
	if ref.Kind == "StatefulSet" {
		target = apps.StatefulSets(pod.Namespace)
	} else {
		sets := apps.ReplicaSets(pod.Namespace)
		rs, err := sets.Get(ctx, ref.Name, metav1.GetOptions{})
		if err != nil {
			return PodAction{}, err
		}
		if rs.UID != ref.UID || rs.DeletionTimestamp != nil {
			return PodAction{}, fmt.Errorf("%s", i18n.T("ReplicaSet 已变更，请刷新"))
		}
		target = sets
		if parent := metav1.GetControllerOf(rs); parent != nil {
			if parent.APIVersion != "apps/v1" || parent.Kind != "Deployment" {
				return PodAction{}, fmt.Errorf("%s", i18n.T("不支持停止此工作负载"))
			}
			ref = parent
			target = apps.Deployments(pod.Namespace)
		}
	}
	scale, err := target.GetScale(ctx, ref.Name, metav1.GetOptions{})
	if err != nil {
		return PodAction{}, err
	}
	if scale.UID == "" || scale.UID != ref.UID || scale.ResourceVersion == "" {
		return PodAction{}, fmt.Errorf("%s", i18n.T("工作负载已变更，请刷新"))
	}
	if scale.Spec.Replicas != 1 || scale.Status.Replicas > 1 {
		return PodAction{}, fmt.Errorf(i18n.T("仅允许停止单副本工作负载，当前期望 %d 个、实际 %d 个"), scale.Spec.Replicas, scale.Status.Replicas)
	}
	return PodAction{fmt.Sprintf(i18n.T("将 %s/%s 从 1 个副本缩容到 0，整个工作负载将停止。恢复时需重新扩容。"), ref.Kind, ref.Name), func(ctx context.Context) error {
		current, err := GetPod(ctx, client, pod.Namespace, pod.Name)
		if err != nil {
			return err
		}
		owner := metav1.GetControllerOf(current)
		if current.UID != pod.UID || current.DeletionTimestamp != nil || owner == nil || owner.UID != metav1.GetControllerOf(pod).UID {
			return fmt.Errorf("%s", i18n.T("Pod 已变更，请刷新"))
		}
		scale.Spec.Replicas = 0
		_, err = target.UpdateScale(ctx, ref.Name, scale, metav1.UpdateOptions{})
		return err
	}}, nil
}
