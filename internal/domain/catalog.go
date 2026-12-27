package domain

import (
	"fmt"
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"kks/internal/i18n"
	"kks/internal/k8s"
)

const (
	CoreAPI        = "/api/v1"
	AppsAPI        = "/apis/apps/v1"
	BatchAPI       = "/apis/batch/v1"
	AutoscalingAPI = "/apis/autoscaling/v2"
	NetAPI         = "/apis/networking.k8s.io/v1"
	RBACAPI        = "/apis/rbac.authorization.k8s.io/v1"
)

// CatalogPage 描述通用资源目录中一个路由页的资源类型分组。
type CatalogPage struct {
	Title string
	Kinds []k8s.ResourceType
}

// CatalogPages 定义全部通用资源目录路由映射。
var CatalogPages = map[string]CatalogPage{
	"/workloads": {"工作负载", []k8s.ResourceType{
		{Name: "StatefulSet", API: AppsAPI, Resource: "statefulsets"},
		{Name: "DaemonSet", API: AppsAPI, Resource: "daemonsets"},
		{Name: "ReplicaSet", API: AppsAPI, Resource: "replicasets"},
		{Name: "Job", API: BatchAPI, Resource: "jobs"},
		{Name: "CronJob", API: BatchAPI, Resource: "cronjobs"},
		{Name: "HorizontalPodAutoscaler", API: AutoscalingAPI, Resource: "horizontalpodautoscalers"},
	}},
	"/network": {"网络", []k8s.ResourceType{
		{Name: "Service", API: CoreAPI, Resource: "services"},
		{Name: "Ingress", API: NetAPI, Resource: "ingresses"},
		{Name: "NetworkPolicy", API: NetAPI, Resource: "networkpolicies"},
	}},
	"/storage": {"存储", []k8s.ResourceType{
		{Name: "PersistentVolumeClaim", API: CoreAPI, Resource: "persistentvolumeclaims"},
		{Name: "PersistentVolume", API: CoreAPI, Resource: "persistentvolumes", Global: true},
		{Name: "StorageClass", API: "/apis/storage.k8s.io/v1", Resource: "storageclasses", Global: true},
	}},
	"/config": {"配置", []k8s.ResourceType{
		{Name: "ConfigMap", API: CoreAPI, Resource: "configmaps"},
		{Name: "Secret", API: CoreAPI, Resource: "secrets"},
	}},
	"/access": {"访问控制", []k8s.ResourceType{
		{Name: "ServiceAccount", API: CoreAPI, Resource: "serviceaccounts"},
		{Name: "Role", API: RBACAPI, Resource: "roles"},
		{Name: "RoleBinding", API: RBACAPI, Resource: "rolebindings"},
		{Name: "ClusterRole", API: RBACAPI, Resource: "clusterroles", Global: true},
		{Name: "ClusterRoleBinding", API: RBACAPI, Resource: "clusterrolebindings", Global: true},
	}},
	"/helm": {"Helm", []k8s.ResourceType{
		{Name: "Helm · Secret", API: CoreAPI, Resource: "secrets"},
		{Name: "Helm · ConfigMap", API: CoreAPI, Resource: "configmaps"},
	}},
	"/custom": {"自定义资源", []k8s.ResourceType{
		{Name: "CustomResourceDefinition", API: "/apis/apiextensions.k8s.io/v1", Resource: "customresourcedefinitions", Global: true},
	}},
}

// ResourceRow 保存通用资源列表中的一行对象与展示摘要。
type ResourceRow struct {
	Obj           unstructured.Unstructured
	Name, Summary string
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

// DescribeResource 提取非结构化 Kubernetes 对象的名称与一行摘要描述。
func DescribeResource(kind k8s.ResourceType, obj unstructured.Unstructured) ResourceRow {
	row := ResourceRow{Obj: obj, Name: obj.GetName()}
	get := func(path ...string) string {
		v, _, _ := unstructured.NestedString(obj.Object, path...)
		return v
	}
	getInt := func(path ...string) int64 {
		v, _, _ := unstructured.NestedInt64(obj.Object, path...)
		return v
	}
	list := func(path ...string) []any {
		v, _, _ := unstructured.NestedFieldNoCopy(obj.Object, path...)
		items, _ := v.([]any)
		return items
	}
	switch {
	case kind.Helm():
		labels := obj.GetLabels()
		row.Name = labels["name"]
		row.Summary = i18n.T("修订 ") + labels["version"] + " · " + labels["status"]
	case kind.MetadataOnly():
		row.Summary = i18n.T("仅元数据")
	default:
		switch kind.Resource {
		case "statefulsets", "replicasets":
			desired := getInt("spec", "replicas")
			ready := getInt("status", "readyReplicas")
			row.Summary = fmt.Sprintf(i18n.T("就绪 %d / %d"), ready, desired)
		case "daemonsets":
			desired := getInt("status", "desiredNumberScheduled")
			ready := getInt("status", "numberReady")
			row.Summary = fmt.Sprintf(i18n.T("就绪 %d / %d"), ready, desired)
		case "jobs":
			comp := getInt("spec", "completions")
			if comp == 0 {
				comp = 1
			}
			succ := getInt("status", "succeeded")
			row.Summary = fmt.Sprintf(i18n.T("完成 %d / %d"), succ, comp)
		case "cronjobs":
			sched := orDash(get("spec", "schedule"))
			suspended, _, _ := unstructured.NestedBool(obj.Object, "spec", "suspend")
			state := i18n.T("运行中")
			if suspended {
				state = i18n.T("已暂停")
			}
			row.Summary = sched + " · " + state
		case "horizontalpodautoscalers":
			cur := getInt("status", "currentReplicas")
			minR := getInt("spec", "minReplicas")
			maxR := getInt("spec", "maxReplicas")
			target := get("spec", "scaleTargetRef", "name")
			row.Summary = fmt.Sprintf("%d (%d–%d) · %s", cur, minR, maxR, orDash(target))
		case "services":
			info := []string{get("spec", "type"), orDash(get("spec", "clusterIP"))}
			ports := list("spec", "ports")
			for _, port := range ports {
				m, _ := port.(map[string]any)
				info = append(info, fmt.Sprint(m["port"]))
			}
			row.Summary = strings.Join(info, " · ")
		case "ingresses":
			rules := list("spec", "rules")
			var hosts []string
			for _, rule := range rules {
				m, _ := rule.(map[string]any)
				if host, ok := m["host"].(string); ok {
					hosts = append(hosts, host)
				}
			}
			row.Summary = strings.Join(hosts, ", ")
		case "networkpolicies":
			types, _, _ := unstructured.NestedStringSlice(obj.Object, "spec", "policyTypes")
			row.Summary = strings.Join(types, " / ")
		case "persistentvolumes", "persistentvolumeclaims":
			size := get("status", "capacity", "storage")
			if size == "" {
				size = get("spec", "capacity", "storage")
			}
			if size == "" {
				size = get("spec", "resources", "requests", "storage")
			}
			row.Summary = get("status", "phase") + " · " + orDash(size) + " · " + orDash(get("spec", "storageClassName"))
		case "storageclasses":
			row.Summary = get("provisioner")
		case "configmaps":
			data, _ := obj.Object["data"].(map[string]any)
			binary, _ := obj.Object["binaryData"].(map[string]any)
			row.Summary = fmt.Sprintf(i18n.T("%d 个配置项"), len(data)+len(binary))
		case "roles", "clusterroles":
			row.Summary = fmt.Sprintf(i18n.T("%d 条规则"), len(list("rules")))
		case "rolebindings", "clusterrolebindings":
			row.Summary = fmt.Sprintf(i18n.T("%s · %d 个主体"), get("roleRef", "name"), len(list("subjects")))
		case "serviceaccounts":
			row.Summary = fmt.Sprintf(i18n.T("%d 个镜像拉取凭据"), len(list("imagePullSecrets")))
		case "customresourcedefinitions":
			row.Summary = get("spec", "names", "kind") + " · " + get("spec", "scope")
		default:
			row.Summary = get("status", "phase")
		}
	}
	return row
}
