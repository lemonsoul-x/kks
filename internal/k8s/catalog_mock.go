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
	case "statefulsets":
		name = "payments-db"
		spec["replicas"] = int64(1)
		spec["serviceName"] = "payments-db"
		obj.Object["status"] = map[string]any{"replicas": int64(1), "readyReplicas": int64(1)}
	case "daemonsets":
		name = "node-exporter"
		obj.Object["status"] = map[string]any{"desiredNumberScheduled": int64(4), "numberReady": int64(3)}
	case "replicasets":
		name = "api-gateway-7d9f8c5b6d"
		spec["replicas"] = int64(3)
		obj.Object["status"] = map[string]any{"replicas": int64(3), "readyReplicas": int64(2)}
	case "jobs":
		name = "data-migrate-job"
		spec["completions"] = int64(1)
		obj.Object["status"] = map[string]any{"succeeded": int64(1)}
	case "cronjobs":
		name = "nightly-cleanup"
		spec["schedule"] = "0 3 * * *"
		spec["suspend"] = false
	case "horizontalpodautoscalers":
		name = "api-gateway-hpa"
		spec["minReplicas"] = int64(2)
		spec["maxReplicas"] = int64(10)
		spec["scaleTargetRef"] = map[string]any{"kind": "Deployment", "name": "api-gateway"}
		obj.Object["status"] = map[string]any{"currentReplicas": int64(3), "desiredReplicas": int64(3)}
	case "services":
		spec["type"] = "ClusterIP"
		spec["clusterIP"] = "10.96.0.42"
		spec["selector"] = map[string]any{"app": "api-gateway"}
		spec["ports"] = []any{map[string]any{"name": "http", "protocol": "TCP", "port": int64(80), "targetPort": int64(8080)}}
	case "ingresses":
		spec["ingressClassName"] = "nginx"
		spec["tls"] = []any{map[string]any{"hosts": []any{"api.example.test"}, "secretName": "gateway-tls"}}
		spec["rules"] = []any{map[string]any{
			"host": "api.example.test",
			"http": map[string]any{
				"paths": []any{map[string]any{
					"path":     "/v1",
					"pathType": "Prefix",
					"backend":  map[string]any{"service": map[string]any{"name": "api-gateway", "port": map[string]any{"number": int64(80)}}},
				}},
			},
		}}
	case "networkpolicies":
		spec["podSelector"] = map[string]any{"matchLabels": map[string]any{"app": name}}
		spec["policyTypes"] = []any{"Ingress"}
	case "persistentvolumes", "persistentvolumeclaims":
		name = "payments-data"
		spec["storageClassName"] = "standard"
		spec["volumeName"] = "pv-payments-01"
		spec["accessModes"] = []any{"ReadWriteOnce"}
		obj.Object["status"] = map[string]any{"phase": "Bound", "capacity": map[string]any{"storage": "20Gi"}}
	case "storageclasses":
		name = "standard"
		obj.Object["provisioner"] = "kubernetes.io/no-provisioner"
	case "configmaps":
		obj.Object["data"] = map[string]any{
			"LOG_LEVEL":   "info",
			"PORT":        "8080",
			"config.yaml": "upstream:\n  timeout: 3s\n  retries: 2\n",
		}
	case "secrets":
		name = "gateway-tls"
		obj.Object["type"] = "Opaque"
		obj.Object["data"] = map[string]any{
			"API_TOKEN":    "ZGVtby10b2tlbi0yMDI2",
			"DATABASE_URL": "cG9zdGdyZXM6Ly9hcHA6c2VjcmV0QHBheW1lbnRzLWRiOjU0MzIvYXBw",
		}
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
	r.ensureTypeMeta(&obj)
	return []unstructured.Unstructured{obj}
}
