package k8s

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/util/validation"

	"kks/internal/i18n"
)

// ResourceType 描述一个只读列表。空命名空间表示查询全部命名空间。
type ResourceType struct {
	Name, API, Resource string
	Global              bool
}

func (r ResourceType) Helm() bool         { return r.Name == "Helm · Secret" || r.Name == "Helm · ConfigMap" }
func (r ResourceType) MetadataOnly() bool { return r.Resource == "secrets" || r.Helm() }

// APIVersion 根据 REST 前缀推导出标准的 apiVersion（如 v1、apps/v1）。
func (r ResourceType) APIVersion() string {
	if r.API == "/api/v1" {
		return "v1"
	}
	if len(r.API) > len("/apis/") && r.API[:len("/apis/")] == "/apis/" {
		return r.API[len("/apis/"):]
	}
	return ""
}

// ensureTypeMeta 补齐列表项或单对象缺失的 apiVersion 与 kind，保证序列化后的 YAML 可直接编辑并 Apply。
func (r ResourceType) ensureTypeMeta(obj *unstructured.Unstructured) {
	if obj.GetAPIVersion() == "" {
		if v := r.APIVersion(); v != "" {
			obj.SetAPIVersion(v)
		}
	}
	if obj.GetKind() == "" && !r.Helm() && r.Name != "" {
		obj.SetKind(r.Name)
	}
}

func (r ResourceType) resourcePath(ns, name string) (string, error) {
	path := r.API
	if !r.Global && ns != "" {
		if len(validation.IsDNS1123Label(ns)) > 0 {
			return "", fmt.Errorf("%s", i18n.T("命名空间名称无效"))
		}
		path += "/namespaces/" + ns
	}
	path += "/" + r.Resource
	if name != "" {
		path += "/" + name
	}
	return path, nil
}

func (r ResourceType) List(ctx context.Context, client ClusterClient, ns string) ([]unstructured.Unstructured, error) {
	var items []unstructured.Unstructured
	if _, ok := client.(*Mock); ok {
		items = demoResources(r)
	} else {
		path, err := r.resourcePath(ns, "")
		if err != nil {
			return nil, err
		}
		for token := ""; ; {
			req := client.Kubernetes().CoreV1().RESTClient().Get().AbsPath(path).Param("limit", "500")
			if token != "" {
				req.Param("continue", token)
			}
			accept := "application/json"
			if r.MetadataOnly() {
				accept = "application/json;as=PartialObjectMetadataList;g=meta.k8s.io;v=v1"
			}
			if r.Helm() {
				req.Param("labelSelector", "owner=helm")
			} else if r.API == "/api/v1" && r.Resource == "configmaps" {
				// Helm 的发布记录可能包含用户提供的敏感值，仅从 Helm 页读取元数据。
				req.Param("labelSelector", "owner!=helm")
			}
			raw, err := req.SetHeader("Accept", accept).DoRaw(ctx)
			if err != nil {
				return nil, err
			}
			var list unstructured.UnstructuredList
			if err := json.Unmarshal(raw, &list); err != nil {
				return nil, fmt.Errorf(i18n.T("解析资源列表失败：%w"), err)
			}
			items = append(items, list.Items...)
			token = list.GetContinue()
			if token == "" {
				break
			}
		}
	}
	out := items[:0]
	for i := range items {
		obj := items[i]
		if !r.Global && ns != "" && obj.GetNamespace() != ns {
			continue
		}
		if r.MetadataOnly() {
			// 丢弃注解和内容，避免展示 last-applied-configuration 中的密钥。
			meta := unstructured.Unstructured{}
			meta.SetName(obj.GetName())
			meta.SetNamespace(obj.GetNamespace())
			meta.SetCreationTimestamp(obj.GetCreationTimestamp())
			meta.SetUID(obj.GetUID())
			if r.Helm() {
				labels := obj.GetLabels()
				if labels["owner"] != "helm" || labels["name"] == "" || labels["version"] == "" {
					continue
				}
				meta.SetLabels(map[string]string{"name": labels["name"], "version": labels["version"], "status": labels["status"]})
			}
			obj = meta
		} else {
			obj.SetManagedFields(nil)
			r.ensureTypeMeta(&obj)
		}
		out = append(out, obj)
	}
	clear(items[len(out):])
	sort.Slice(out, func(i, j int) bool {
		if r.Helm() {
			return out[i].GetCreationTimestamp().Time.After(out[j].GetCreationTimestamp().Time)
		}
		if out[i].GetNamespace() != out[j].GetNamespace() {
			return out[i].GetNamespace() < out[j].GetNamespace()
		}
		return out[i].GetName() < out[j].GetName()
	})
	return out, nil
}

// CustomType 只使用 CRD 声明的可服务版本构造实例路径。
func CustomType(crd unstructured.Unstructured) (ResourceType, error) {
	group, _, _ := unstructured.NestedString(crd.Object, "spec", "group")
	plural, _, _ := unstructured.NestedString(crd.Object, "spec", "names", "plural")
	kind, _, _ := unstructured.NestedString(crd.Object, "spec", "names", "kind")
	scope, _, _ := unstructured.NestedString(crd.Object, "spec", "scope")
	versions, _, _ := unstructured.NestedSlice(crd.Object, "spec", "versions")
	version := ""
	for _, v := range versions {
		entry, _ := v.(map[string]any)
		if entry["served"] == true {
			version, _ = entry["name"].(string)
			if entry["storage"] == true {
				break
			}
		}
	}
	if len(validation.IsDNS1123Subdomain(group)) > 0 || len(validation.IsDNS1035Label(plural)) > 0 || len(validation.IsDNS1035Label(version)) > 0 || crd.GetName() != plural+"."+group || kind == "" || (scope != "Cluster" && scope != "Namespaced") {
		return ResourceType{}, fmt.Errorf("%s", i18n.T("该定义没有有效的服务版本或资源路径"))
	}
	return ResourceType{kind, "/apis/" + group + "/" + version, plural, scope == "Cluster"}, nil
}

// Get 按需拉取单个资源的完整内容（用于 Secret 解密查看与非 Pod 资源编辑前的最新快照）。
func (r ResourceType) Get(ctx context.Context, client ClusterClient, ns, name string) (*unstructured.Unstructured, error) {
	if _, ok := client.(*Mock); ok {
		for _, item := range demoResources(r) {
			if item.GetName() == name && (r.Global || ns == "" || item.GetNamespace() == ns) {
				cp := item.DeepCopy()
				r.ensureTypeMeta(cp)
				return cp, nil
			}
		}
		return nil, fmt.Errorf(i18n.T("未找到资源 %s/%s"), ns, name)
	}
	path, err := r.resourcePath(ns, name)
	if err != nil {
		return nil, err
	}
	raw, err := client.Kubernetes().CoreV1().RESTClient().Get().
		AbsPath(path).
		SetHeader("Accept", "application/json").
		DoRaw(ctx)
	if err != nil {
		return nil, err
	}
	var obj unstructured.Unstructured
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, fmt.Errorf(i18n.T("解析资源失败：%w"), err)
	}
	obj.SetManagedFields(nil)
	r.ensureTypeMeta(&obj)
	return &obj, nil
}

// Delete 删除指定资源对象。
func (r ResourceType) Delete(ctx context.Context, client ClusterClient, ns, name string) error {
	if _, ok := client.(*Mock); ok {
		return fmt.Errorf("%s", i18n.T("演示模式不执行集群操作"))
	}
	path, err := r.resourcePath(ns, name)
	if err != nil {
		return err
	}
	_, err = client.Kubernetes().CoreV1().RESTClient().Delete().
		AbsPath(path).
		SetHeader("Accept", "application/json").
		DoRaw(ctx)
	return err
}
