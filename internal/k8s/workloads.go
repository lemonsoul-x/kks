package k8s

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	"kks/internal/i18n"
)

// ScaleWorkload 调整 Deployment / StatefulSet / ReplicaSet 的副本数量。
func ScaleWorkload(ctx context.Context, client ClusterClient, kind, ns, name string, replicas int32) error {
	if _, ok := client.(*Mock); ok {
		return fmt.Errorf("%s", i18n.T("演示模式不执行集群操作"))
	}
	if replicas < 0 {
		return fmt.Errorf("%s", i18n.T("副本数不能为负数"))
	}
	apps := client.Kubernetes().AppsV1()
	var target scaleClient
	switch kind {
	case "Deployment":
		target = apps.Deployments(ns)
	case "StatefulSet":
		target = apps.StatefulSets(ns)
	case "ReplicaSet":
		target = apps.ReplicaSets(ns)
	default:
		return fmt.Errorf(i18n.T("不支持对 %s 执行扩缩容"), kind)
	}
	sc, err := target.GetScale(ctx, name, metav1.GetOptions{})
	if err != nil {
		return err
	}
	sc.Spec.Replicas = replicas
	_, err = target.UpdateScale(ctx, name, sc, metav1.UpdateOptions{})
	return err
}

// RestartWorkload 通过写入 kubectl.kubernetes.io/restartedAt 注解触发工作负载滚动重启。
func RestartWorkload(ctx context.Context, client ClusterClient, kind, ns, name string) error {
	if _, ok := client.(*Mock); ok {
		return fmt.Errorf("%s", i18n.T("演示模式不执行集群操作"))
	}
	patch := map[string]any{
		"spec": map[string]any{
			"template": map[string]any{
				"metadata": map[string]any{
					"annotations": map[string]string{
						"kubectl.kubernetes.io/restartedAt": time.Now().UTC().Format(time.RFC3339),
					},
				},
			},
		},
	}
	raw, err := json.Marshal(patch)
	if err != nil {
		return err
	}
	apps := client.Kubernetes().AppsV1()
	switch kind {
	case "Deployment":
		_, err = apps.Deployments(ns).Patch(ctx, name, types.StrategicMergePatchType, raw, metav1.PatchOptions{})
	case "StatefulSet":
		_, err = apps.StatefulSets(ns).Patch(ctx, name, types.StrategicMergePatchType, raw, metav1.PatchOptions{})
	case "DaemonSet":
		_, err = apps.DaemonSets(ns).Patch(ctx, name, types.StrategicMergePatchType, raw, metav1.PatchOptions{})
	default:
		return fmt.Errorf(i18n.T("不支持对 %s 执行滚动重启"), kind)
	}
	return err
}

// SetCronJobSuspend 暂停或恢复 CronJob 的定时调度。
func SetCronJobSuspend(ctx context.Context, client ClusterClient, ns, name string, suspend bool) error {
	if _, ok := client.(*Mock); ok {
		return fmt.Errorf("%s", i18n.T("演示模式不执行集群操作"))
	}
	raw, err := json.Marshal(map[string]any{"spec": map[string]any{"suspend": suspend}})
	if err != nil {
		return err
	}
	_, err = client.Kubernetes().BatchV1().CronJobs(ns).Patch(ctx, name, types.StrategicMergePatchType, raw, metav1.PatchOptions{})
	return err
}

// TriggerCronJob 基于 CronJob 的 JobTemplate 手动创建一个一次性 Job（等效 kubectl create job --from=cronjob）。
func TriggerCronJob(ctx context.Context, client ClusterClient, ns, name string) (string, error) {
	if _, ok := client.(*Mock); ok {
		return "", fmt.Errorf("%s", i18n.T("演示模式不执行集群操作"))
	}
	cj, err := client.Kubernetes().BatchV1().CronJobs(ns).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return "", err
	}
	base := name
	if len(base) > 42 {
		base = base[:42]
	}
	jobName := fmt.Sprintf("%s-manual-%d", base, time.Now().Unix()%100000)
	annotations := map[string]string{"cronjob.kubernetes.io/instantiate": "manual"}
	for k, v := range cj.Spec.JobTemplate.Annotations {
		annotations[k] = v
	}
	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:        jobName,
			Namespace:   ns,
			Labels:      cj.Spec.JobTemplate.Labels,
			Annotations: annotations,
			OwnerReferences: []metav1.OwnerReference{
				*metav1.NewControllerRef(cj, batchv1.SchemeGroupVersion.WithKind("CronJob")),
			},
		},
		Spec: cj.Spec.JobTemplate.Spec,
	}
	created, err := client.Kubernetes().BatchV1().Jobs(ns).Create(ctx, job, metav1.CreateOptions{})
	if err != nil {
		return "", err
	}
	return created.Name, nil
}

// DeploymentRevision 表示 Deployment 的一个历史修订版本（关联 ReplicaSet）。
type DeploymentRevision struct {
	Revision  int64
	RSName    string
	Images    []string
	Replicas  int32
	Ready     int32
	CreatedAt time.Time
	Current   bool
	Cause     string
}

const (
	revisionAnnotation    = "deployment.kubernetes.io/revision"
	changeCauseAnnotation = "kubernetes.io/change-cause"
)

// DeploymentRevisions 列出指定 Deployment 拥有的 ReplicaSet 历史修订（按修订号降序）。
func DeploymentRevisions(ctx context.Context, client ClusterClient, ns, name string) ([]DeploymentRevision, error) {
	dep, err := client.Kubernetes().AppsV1().Deployments(ns).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	curRev, _ := strconv.ParseInt(dep.Annotations[revisionAnnotation], 10, 64)
	rsList, err := client.Kubernetes().AppsV1().ReplicaSets(ns).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	var out []DeploymentRevision
	for i := range rsList.Items {
		rs := &rsList.Items[i]
		owner := metav1.GetControllerOf(rs)
		if owner == nil || owner.Kind != "Deployment" || owner.Name != dep.Name {
			continue
		}
		if dep.UID != "" && owner.UID != "" && owner.UID != dep.UID {
			continue
		}
		rev, _ := strconv.ParseInt(rs.Annotations[revisionAnnotation], 10, 64)
		var images []string
		for _, c := range rs.Spec.Template.Spec.Containers {
			images = append(images, c.Image)
		}
		out = append(out, DeploymentRevision{
			Revision:  rev,
			RSName:    rs.Name,
			Images:    images,
			Replicas:  rs.Status.Replicas,
			Ready:     rs.Status.ReadyReplicas,
			CreatedAt: rs.CreationTimestamp.Time,
			Current:   rev > 0 && rev == curRev,
			Cause:     rs.Annotations[changeCauseAnnotation],
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Revision > out[j].Revision })
	return out, nil
}

// RollbackDeployment 将 Deployment 的 Pod 模板回滚至指定修订版本对应的 ReplicaSet。
func RollbackDeployment(ctx context.Context, client ClusterClient, ns, name string, revision int64) error {
	if _, ok := client.(*Mock); ok {
		return fmt.Errorf("%s", i18n.T("演示模式不执行集群操作"))
	}
	apps := client.Kubernetes().AppsV1()
	dep, err := apps.Deployments(ns).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return err
	}
	rsList, err := apps.ReplicaSets(ns).List(ctx, metav1.ListOptions{})
	if err != nil {
		return err
	}
	var target *appsv1.ReplicaSet
	for i := range rsList.Items {
		rs := &rsList.Items[i]
		owner := metav1.GetControllerOf(rs)
		if owner == nil || owner.Kind != "Deployment" || owner.Name != dep.Name {
			continue
		}
		rev, _ := strconv.ParseInt(rs.Annotations[revisionAnnotation], 10, 64)
		if rev == revision {
			target = rs
			break
		}
	}
	if target == nil {
		return fmt.Errorf(i18n.T("未找到修订版本 %d"), revision)
	}
	tpl := target.Spec.Template.DeepCopy()
	delete(tpl.Labels, "pod-template-hash")
	dep.Spec.Template = *tpl
	if dep.Annotations == nil {
		dep.Annotations = map[string]string{}
	}
	if cause := target.Annotations[changeCauseAnnotation]; cause != "" {
		dep.Annotations[changeCauseAnnotation] = cause
	} else {
		dep.Annotations[changeCauseAnnotation] = fmt.Sprintf("rollback to revision %d", revision)
	}
	_, err = apps.Deployments(ns).Update(ctx, dep, metav1.UpdateOptions{})
	return err
}
