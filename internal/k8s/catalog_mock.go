package k8s

import (
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// 演示资源与真实资源共用列表、筛选和详情。
func demoResources(r ResourceType) []unstructured.Unstructured {
	name := "api-gateway"
	obj := unstructured.Unstructured{Object: map[string]any{}}
	spec := map[string]any{}
	switch r.Resource {
	case "services":
		spec["type"] = "ClusterIP"
		spec["clusterIP"] = "10.96.0.42"
		spec["ports"] = []any{map[string]any{"port": int64(80), "targetPort": int64(8080)}}
	case "ingresses":
		spec["rules"] = []any{map[string]any{"host": "api.example.test"}}
	case "networkpolicies":
		spec["podSelector"] = map[string]any{"matchLabels": map[string]any{"app": name}}
		spec["policyTypes"] = []any{"Ingress"}
	case "persistentvolumes", "persistentvolumeclaims":
		name = "payments-data"
		spec["storageClassName"] = "standard"
		spec["accessModes"] = []any{"ReadWriteOnce"}
		obj.Object["status"] = map[string]any{"phase": "Bound", "capacity": map[string]any{"storage": "20Gi"}}
	case "storageclasses":
		name = "standard"
		obj.Object["provisioner"] = "kubernetes.io/no-provisioner"
	case "configmaps":
		obj.Object["data"] = map[string]any{"LOG_LEVEL": "info", "PORT": "8080"}
	case "secrets":
		name = "gateway-tls"
	case "roles", "clusterroles":
		name = "pod-reader"
		obj.Object["rules"] = []any{map[string]any{"apiGroups": []any{""}, "resources": []any{"pods"}, "verbs": []any{"list", "get"}}}
	case "rolebindings", "clusterrolebindings":
		name = "gateway-reader"
		obj.Object["roleRef"] = map[string]any{"kind": "ClusterRole", "name": "pod-reader"}
		obj.Object["subjects"] = []any{map[string]any{"kind": "ServiceAccount", "name": "api-gateway", "namespace": "default"}}
	case "serviceaccounts":
		name = "api-gateway"
	case "customresourcedefinitions":
		name = "backups.demo.example"
		spec["names"] = map[string]any{"kind": "Backup", "plural": "backups"}
		spec["group"] = "demo.example"
		spec["scope"] = "Namespaced"
		spec["versions"] = []any{map[string]any{"name": "v1", "served": true, "storage": true}}
	case "backups":
		name = "daily-backup"
		spec["schedule"] = "0 2 * * *"
		obj.Object["status"] = map[string]any{"phase": "Ready"}
	default:
		return nil
	}
	if len(spec) > 0 {
		obj.Object["spec"] = spec
	}
	obj.SetName(name)
	if !r.Global {
		obj.SetNamespace("default")
	}
	obj.SetCreationTimestamp(metav1.NewTime(time.Now().Add(-56 * 24 * time.Hour)))
	if r.Helm() {
		obj.SetName("sh.helm.release.v1.gateway.v2")
		obj.SetLabels(map[string]string{"owner": "helm", "name": "gateway", "version": "2", "status": "deployed"})
		old := obj.DeepCopy()
		old.SetName("sh.helm.release.v1.gateway.v1")
		old.SetCreationTimestamp(metav1.NewTime(time.Now().Add(-60 * 24 * time.Hour)))
		old.SetLabels(map[string]string{"owner": "helm", "name": "gateway", "version": "1", "status": "superseded"})
		return []unstructured.Unstructured{obj, *old}
	}
	obj.SetKind(r.Name)
	return []unstructured.Unstructured{obj}
}
