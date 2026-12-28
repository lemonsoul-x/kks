package k8s_test

import (
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	autoscalingv1 "k8s.io/api/autoscaling/v1"
	corev1 "k8s.io/api/core/v1"
	policyv1 "k8s.io/api/policy/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	kt "k8s.io/client-go/testing"

	"kks/internal/k8s"
)

func TestPodActions(t *testing.T) {
	ctx := t.Context()
	p := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "dev", UID: "original", ResourceVersion: "5"}}
	rs := &appsv1.ReplicaSet{ObjectMeta: metav1.ObjectMeta{Name: "rs", Namespace: "dev", UID: "rs-id"}}
	if k8s.PodActionReason(p, k8s.RestartPod) == "" || k8s.PodActionReason(p, k8s.StopPod) == "" {
		t.Fatal("无控制器时不应提供重启或停止")
	}
	p.OwnerReferences = []metav1.OwnerReference{*metav1.NewControllerRef(rs, appsv1.SchemeGroupVersion.WithKind("ReplicaSet"))}
	dep := &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: "frontend", Namespace: "dev", UID: "deployment-id", ResourceVersion: "8"}}
	rs.OwnerReferences = []metav1.OwnerReference{*metav1.NewControllerRef(dep, appsv1.SchemeGroupVersion.WithKind("Deployment"))}
	client := fakeCluster(p, rs)
	api := client.Kubernetes().(*fake.Clientset)
	api.PrependReactor("create", "pods", func(a kt.Action) (bool, runtime.Object, error) {
		e := a.(kt.CreateAction).GetObject().(*policyv1.Eviction)
		if a.GetSubresource() != "eviction" || *e.DeleteOptions.Preconditions.UID != p.UID || e.Namespace != "dev" {
			t.Fatal(e)
		}
		return true, nil, nil
	})
	plan, err := k8s.PreparePodAction(ctx, client, p, k8s.RestartPod)
	if err != nil || len(api.Actions()) != 0 {
		t.Fatal("确认前不能写入", err)
	}
	if err := plan.Run(ctx); err != nil {
		t.Fatal(err)
	}
	scale := &autoscalingv1.Scale{ObjectMeta: dep.ObjectMeta, Spec: autoscalingv1.ScaleSpec{Replicas: 2}}
	api.PrependReactor("get", "deployments", func(a kt.Action) (bool, runtime.Object, error) { return true, scale.DeepCopy(), nil })
	if _, err := k8s.PreparePodAction(ctx, client, p, k8s.StopPod); err == nil {
		t.Fatal("应阻止多副本停机")
	}
	scale.Spec.Replicas = 1
	stopped := false
	api.PrependReactor("update", "deployments", func(a kt.Action) (bool, runtime.Object, error) {
		s := a.(kt.UpdateAction).GetObject().(*autoscalingv1.Scale)
		stopped = a.GetSubresource() == "scale" && s.Spec.Replicas == 0 && s.UID == dep.UID && s.ResourceVersion == "8"
		return true, s, nil
	})
	plan, err = k8s.PreparePodAction(ctx, client, p, k8s.StopPod)
	if err != nil || stopped {
		t.Fatal(err)
	}
	if err := plan.Run(ctx); err != nil || !stopped {
		t.Fatal("未缩容正确的部署", err)
	}
	plan, err = k8s.PreparePodAction(ctx, client, p, k8s.DeletePod)
	if err != nil {
		t.Fatal(err)
	}
	if err := plan.Run(ctx); err != nil {
		t.Fatal(err)
	}
	actions := api.Actions()
	d := actions[len(actions)-1].(kt.DeleteAction)
	if d.GetNamespace() != "dev" || d.GetName() != "web" || *d.GetDeleteOptions().Preconditions.UID != p.UID {
		t.Fatal(d)
	}
}
