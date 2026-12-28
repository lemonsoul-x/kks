package k8s_test

import (
	"context"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	autoscalingv1 "k8s.io/api/autoscaling/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	policyv1 "k8s.io/api/policy/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	kt "k8s.io/client-go/testing"

	"kks/internal/k8s"
)

func TestWorkloadActions(t *testing.T) {
	ctx := context.Background()
	dep := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "api", Namespace: "default", UID: "dep-1", Annotations: map[string]string{"deployment.kubernetes.io/revision": "2"}},
		Spec: appsv1.DeploymentSpec{
			Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: "app:v2"}}}},
		},
	}
	rs1 := &appsv1.ReplicaSet{
		ObjectMeta: metav1.ObjectMeta{
			Name: "api-v1", Namespace: "default",
			Annotations:     map[string]string{"deployment.kubernetes.io/revision": "1"},
			OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(dep, appsv1.SchemeGroupVersion.WithKind("Deployment"))},
		},
		Spec: appsv1.ReplicaSetSpec{
			Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: "app:v1"}}}},
		},
	}
	rs2 := &appsv1.ReplicaSet{
		ObjectMeta: metav1.ObjectMeta{
			Name: "api-v2", Namespace: "default",
			Annotations:     map[string]string{"deployment.kubernetes.io/revision": "2"},
			OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(dep, appsv1.SchemeGroupVersion.WithKind("Deployment"))},
		},
		Spec: appsv1.ReplicaSetSpec{
			Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: "app:v2"}}}},
		},
	}
	cj := &batchv1.CronJob{
		ObjectMeta: metav1.ObjectMeta{Name: "nightly", Namespace: "default", UID: "cj-1"},
		Spec: batchv1.CronJobSpec{
			Schedule: "0 3 * * *",
			JobTemplate: batchv1.JobTemplateSpec{
				Spec: batchv1.JobSpec{
					Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "job", Image: "busybox"}}}},
				},
			},
		},
	}
	client := fakeCluster(dep, rs1, rs2, cj)
	api := client.Kubernetes().(*fake.Clientset)

	scale := &autoscalingv1.Scale{ObjectMeta: dep.ObjectMeta, Spec: autoscalingv1.ScaleSpec{Replicas: 2}}
	api.PrependReactor("get", "deployments", func(a kt.Action) (bool, runtime.Object, error) {
		if a.GetSubresource() == "scale" {
			return true, scale.DeepCopy(), nil
		}
		return false, nil, nil
	})
	var scaledTo int32 = -1
	api.PrependReactor("update", "deployments", func(a kt.Action) (bool, runtime.Object, error) {
		if a.GetSubresource() == "scale" {
			s := a.(kt.UpdateAction).GetObject().(*autoscalingv1.Scale)
			scaledTo = s.Spec.Replicas
			return true, s, nil
		}
		return false, nil, nil
	})
	if err := k8s.ScaleWorkload(ctx, client, "Deployment", "default", "api", 5); err != nil {
		t.Fatalf("ScaleWorkload: %v", err)
	}
	if scaledTo != 5 {
		t.Fatalf("期望扩容至 5，实际 %d", scaledTo)
	}

	if err := k8s.RestartWorkload(ctx, client, "Deployment", "default", "api"); err != nil {
		t.Fatalf("RestartWorkload: %v", err)
	}
	gotDep, _ := api.AppsV1().Deployments("default").Get(ctx, "api", metav1.GetOptions{})
	if gotDep.Spec.Template.Annotations["kubectl.kubernetes.io/restartedAt"] == "" {
		t.Fatal("RestartWorkload 未写入 restartedAt 注解")
	}

	revs, err := k8s.DeploymentRevisions(ctx, client, "default", "api")
	if err != nil || len(revs) != 2 || revs[0].Revision != 2 || !revs[0].Current {
		t.Fatalf("DeploymentRevisions 异常: %v %+v", err, revs)
	}
	if err := k8s.RollbackDeployment(ctx, client, "default", "api", 1); err != nil {
		t.Fatalf("RollbackDeployment: %v", err)
	}
	gotDep, _ = api.AppsV1().Deployments("default").Get(ctx, "api", metav1.GetOptions{})
	if gotDep.Spec.Template.Spec.Containers[0].Image != "app:v1" {
		t.Fatalf("回滚后镜像应为 app:v1，实际 %s", gotDep.Spec.Template.Spec.Containers[0].Image)
	}

	if err := k8s.SetCronJobSuspend(ctx, client, "default", "nightly", true); err != nil {
		t.Fatalf("SetCronJobSuspend: %v", err)
	}
	jobName, err := k8s.TriggerCronJob(ctx, client, "default", "nightly")
	if err != nil || !strings.HasPrefix(jobName, "nightly-manual-") {
		t.Fatalf("TriggerCronJob 异常: %q %v", jobName, err)
	}
}

func TestNodeActions(t *testing.T) {
	ctx := context.Background()
	n := &corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "node-02"}}
	ds := &appsv1.DaemonSet{ObjectMeta: metav1.ObjectMeta{Name: "ds", Namespace: "kube-system", UID: "ds-1"}}
	podNormal := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "app-1", Namespace: "default", UID: "p1"}, Spec: corev1.PodSpec{NodeName: "node-02"}, Status: corev1.PodStatus{Phase: corev1.PodRunning}}
	podDS := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "ds-1", Namespace: "kube-system", UID: "p2", OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(ds, appsv1.SchemeGroupVersion.WithKind("DaemonSet"))}}, Spec: corev1.PodSpec{NodeName: "node-02"}, Status: corev1.PodStatus{Phase: corev1.PodRunning}}
	podStatic := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "static-1", Namespace: "kube-system", UID: "p3", Annotations: map[string]string{corev1.MirrorPodAnnotationKey: "hash"}}, Spec: corev1.PodSpec{NodeName: "node-02"}, Status: corev1.PodStatus{Phase: corev1.PodRunning}}
	client := fakeCluster(n, podNormal, podDS, podStatic)
	api := client.Kubernetes().(*fake.Clientset)

	evicted := 0
	api.PrependReactor("create", "pods", func(a kt.Action) (bool, runtime.Object, error) {
		if a.GetSubresource() == "eviction" {
			_ = a.(kt.CreateAction).GetObject().(*policyv1.Eviction)
			evicted++
			return true, nil, nil
		}
		return false, nil, nil
	})
	res, err := k8s.DrainNode(ctx, client, "node-02")
	if err != nil {
		t.Fatalf("DrainNode: %v", err)
	}
	if res.Evicted != 1 || res.Skipped != 2 || res.Failed != 0 || evicted != 1 {
		t.Fatalf("DrainNode 统计异常: %+v evicted=%d", res, evicted)
	}
	gotNode, _ := api.CoreV1().Nodes().Get(ctx, "node-02", metav1.GetOptions{})
	if !gotNode.Spec.Unschedulable {
		t.Fatal("DrainNode 后节点应为不可调度")
	}
	if err := k8s.SetNodeSchedulable(ctx, client, "node-02", true); err != nil {
		t.Fatalf("Uncordon: %v", err)
	}
	gotNode, _ = api.CoreV1().Nodes().Get(ctx, "node-02", metav1.GetOptions{})
	if gotNode.Spec.Unschedulable {
		t.Fatal("Uncordon 后节点应恢复可调度")
	}
}

func TestYAMLDiffAndParseManifest(t *testing.T) {
	before := "apiVersion: v1\nkind: ConfigMap\ndata:\n  a: \"1\"\n  b: \"2\"\n"
	after := "apiVersion: v1\nkind: ConfigMap\ndata:\n  a: \"1\"\n  b: \"9\"\n  c: \"3\"\n"
	diff := k8s.YAMLDiff(before, after)
	var added, removed int
	for _, ln := range diff {
		if ln.Kind == k8s.DiffAdded {
			added++
		}
		if ln.Kind == k8s.DiffRemoved {
			removed++
		}
	}
	if added != 2 || removed != 1 {
		t.Fatalf("YAMLDiff 期望 +2/-1，实际 +%d/-%d: %+v", added, removed, diff)
	}

	multi := "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cm1\n---\napiVersion: v1\nkind: Namespace\nmetadata:\n  name: ns1\n"
	objs, err := k8s.ParseManifestDocuments(multi)
	if err != nil || len(objs) != 2 {
		t.Fatalf("ParseManifestDocuments 失败: %v %d", err, len(objs))
	}
}

func TestResourceTypeEnsureMetaAndNamespaceValidation(t *testing.T) {
	rt := k8s.ResourceType{Name: "ConfigMap", API: "/api/v1", Resource: "configmaps"}
	obj := &unstructured.Unstructured{}
	obj.SetName("app-cfg")
	rt.EnsureTypeMeta(obj)
	if obj.GetAPIVersion() != "v1" || obj.GetKind() != "ConfigMap" {
		t.Fatalf("EnsureTypeMeta 未补齐 core 资源元数据: apiVersion=%q kind=%q", obj.GetAPIVersion(), obj.GetKind())
	}

	rtApps := k8s.ResourceType{Name: "StatefulSet", API: "/apis/apps/v1", Resource: "statefulsets"}
	sts := &unstructured.Unstructured{}
	rtApps.EnsureTypeMeta(sts)
	if sts.GetAPIVersion() != "apps/v1" || sts.GetKind() != "StatefulSet" {
		t.Fatalf("EnsureTypeMeta 未补齐 apps/v1 元数据: apiVersion=%q kind=%q", sts.GetAPIVersion(), sts.GetKind())
	}

	client := fakeCluster()
	if _, err := k8s.CreateNamespace(context.Background(), client, "Invalid_NS!"); err == nil {
		t.Fatal("CreateNamespace 应拦截非法 DNS-1123 命名空间名")
	}
	if _, err := k8s.CreateNamespace(context.Background(), client, "team-alpha"); err != nil {
		t.Fatalf("CreateNamespace 创建合法命名空间失败: %v", err)
	}
}
