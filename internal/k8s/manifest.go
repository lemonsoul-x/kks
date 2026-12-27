package k8s

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/discovery/cached/memory"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/restmapper"
	"sigs.k8s.io/yaml"

	"kks/internal/i18n"
)

// ManifestApplier 表示具备直接向集群应用任意 YAML 清单能力的客户端（无需本机安装 kubectl）。
type ManifestApplier interface {
	ApplyManifest(ctx context.Context, defaultNS, rawYAML string, dryRun bool) ([]ManifestApplyItem, error)
}

// ManifestApplyItem 描述单个被校验或应用的 YAML 文档结果。
type ManifestApplyItem struct {
	Kind      string
	Namespace string
	Name      string
	Action    string // "configured" / "created"
}

func (m ManifestApplyItem) Summary() string {
	if m.Namespace != "" {
		return fmt.Sprintf("%s/%s (%s)", m.Kind, m.Name, m.Namespace)
	}
	return fmt.Sprintf("%s/%s", m.Kind, m.Name)
}

// EditableResourceYAML 清理任意资源 YAML 中的只读噪声字段（status 与 metadata.managedFields）。
func EditableResourceYAML(raw string) string {
	return editableYAML(raw, false)
}

func editableYAML(raw string, pod bool) string {
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(raw), &doc); err != nil || doc == nil {
		return raw
	}
	delete(doc, "status")
	meta, _ := doc["metadata"].(map[string]any)
	delete(meta, "managedFields")
	if pod {
		if _, ok := doc["apiVersion"]; !ok {
			doc["apiVersion"] = "v1"
		}
		if _, ok := doc["kind"]; !ok {
			doc["kind"] = "Pod"
		}
	} else {
		for _, key := range []string{"resourceVersion", "uid", "generation", "creationTimestamp"} {
			delete(meta, key)
		}
	}
	out, err := yaml.Marshal(doc)
	if err != nil {
		return raw
	}
	return string(out)
}

// ParseManifestDocuments 解析一个或多个 YAML 清单文档并执行基础结构检查。
func ParseManifestDocuments(rawYAML string) ([]*unstructured.Unstructured, error) {
	trimmed := strings.TrimSpace(rawYAML)
	if trimmed == "" {
		return nil, fmt.Errorf("%s", i18n.T("YAML 内容不能为空"))
	}
	chunks, err := splitYAMLDocuments(trimmed)
	if err != nil {
		return nil, fmt.Errorf(i18n.T("YAML 文档解析失败：%w"), err)
	}
	if len(chunks) == 0 {
		return nil, fmt.Errorf("%s", i18n.T("YAML 内容不能为空"))
	}
	objs := make([]*unstructured.Unstructured, 0, len(chunks))
	for i, chunk := range chunks {
		var m map[string]any
		if err := yaml.Unmarshal([]byte(chunk), &m); err != nil {
			return nil, fmt.Errorf(i18n.T("第 %d 个文档语法错误：%s"), i+1, cleanYAMLUnmarshalErr(err))
		}
		if len(m) == 0 {
			continue
		}
		obj := &unstructured.Unstructured{Object: m}
		if obj.GetAPIVersion() == "" || obj.GetKind() == "" {
			return nil, fmt.Errorf(i18n.T("第 %d 个文档缺少 apiVersion 或 kind"), i+1)
		}
		if obj.GetName() == "" {
			return nil, fmt.Errorf(i18n.T("第 %d 个文档（%s）缺少 metadata.name"), i+1, obj.GetKind())
		}
		unstructured.RemoveNestedField(obj.Object, "status")
		obj.SetManagedFields(nil)
		objs = append(objs, obj)
	}
	if len(objs) == 0 {
		return nil, fmt.Errorf("%s", i18n.T("YAML 内容不能为空"))
	}
	return objs, nil
}

// applyDeps 惰性初始化并复用 dynamic client 与 discovery RESTMapper，避免连续 Dry-Run/Apply 重复全量拉取 API 发现文档。
func (c *clusterClient) applyDeps() (dynamic.Interface, *restmapper.DeferredDiscoveryRESTMapper, error) {
	c.applyMu.Lock()
	defer c.applyMu.Unlock()
	if c.dynClient != nil && c.restMapper != nil {
		return c.dynClient, c.restMapper, nil
	}
	dyn, err := dynamic.NewForConfig(c.restConfig)
	if err != nil {
		return nil, nil, fmt.Errorf(i18n.T("构建动态客户端失败：%w"), err)
	}
	dc, err := discovery.NewDiscoveryClientForConfig(c.restConfig)
	if err != nil {
		return nil, nil, fmt.Errorf(i18n.T("构建资源发现客户端失败：%w"), err)
	}
	c.dynClient = dyn
	c.restMapper = restmapper.NewDeferredDiscoveryRESTMapper(memory.NewMemCacheClient(dc))
	return c.dynClient, c.restMapper, nil
}

// ApplyManifest 实现 ManifestApplier：直接通过 client-go dynamic client + Server-Side Apply 应用清单，不依赖外部 kubectl。
func (c *clusterClient) ApplyManifest(ctx context.Context, defaultNS, rawYAML string, dryRun bool) ([]ManifestApplyItem, error) {
	if c.restConfig == nil {
		return nil, fmt.Errorf("%s", i18n.T("当前连接不支持服务端应用"))
	}
	objs, err := ParseManifestDocuments(rawYAML)
	if err != nil {
		return nil, err
	}
	dyn, mapper, err := c.applyDeps()
	if err != nil {
		return nil, err
	}
	var results []ManifestApplyItem
	force := true
	patchOpts := metav1.PatchOptions{
		FieldManager: "kks",
		Force:        &force,
	}
	if dryRun {
		patchOpts.DryRun = []string{metav1.DryRunAll}
	}
	for _, obj := range objs {
		gvk := obj.GroupVersionKind()
		mapping, err := mapper.RESTMapping(gvk.GroupKind(), gvk.Version)
		if err != nil {
			mapper.Reset()
			mapping, err = mapper.RESTMapping(gvk.GroupKind(), gvk.Version)
			if err != nil {
				return nil, fmt.Errorf(i18n.T("无法识别资源类型 %s：%w"), gvk.String(), err)
			}
		}
		var ri dynamic.ResourceInterface
		ns := ""
		if mapping.Scope.Name() == meta.RESTScopeNameNamespace {
			ns = obj.GetNamespace()
			if ns == "" {
				ns = defaultNS
				if ns == "" {
					ns = "default"
				}
				obj.SetNamespace(ns)
			}
			ri = dyn.Resource(mapping.Resource).Namespace(ns)
		} else {
			ri = dyn.Resource(mapping.Resource)
		}
		payload, err := json.Marshal(obj.Object)
		if err != nil {
			return nil, err
		}
		action := "configured"
		if _, getErr := ri.Get(ctx, obj.GetName(), metav1.GetOptions{}); apierrors.IsNotFound(getErr) {
			action = "created"
		}
		if _, err := ri.Patch(ctx, obj.GetName(), types.ApplyPatchType, payload, patchOpts); err != nil {
			return nil, fmt.Errorf("%s/%s: %w", gvk.Kind, obj.GetName(), err)
		}
		results = append(results, ManifestApplyItem{
			Kind:      gvk.Kind,
			Namespace: ns,
			Name:      obj.GetName(),
			Action:    action,
		})
	}
	return results, nil
}

// ApplyManifestYAML 封装统一的校验与写入流程。
func ApplyManifestYAML(ctx context.Context, client ClusterClient, defaultNS, rawYAML string, dryRun bool) ([]ManifestApplyItem, error) {
	if _, err := ParseManifestDocuments(rawYAML); err != nil {
		return nil, err
	}
	applier, ok := client.(ManifestApplier)
	if !ok {
		return nil, fmt.Errorf("%s", i18n.T("当前连接不支持应用 YAML 清单"))
	}
	return applier.ApplyManifest(ctx, defaultNS, rawYAML, dryRun)
}

// DiffKind 表示行级 Diff 类型。
type DiffKind int

const (
	DiffContext DiffKind = iota
	DiffAdded
	DiffRemoved
	DiffSkip
)

// DiffLine 表示 Diff 视图中的一行。
type DiffLine struct {
	Kind DiffKind
	Text string
}

// YAMLDiff 计算编辑前后的行级统一差异（带上下文折叠，便于确认弹窗直接展示变更内容）。
func YAMLDiff(before, after string) []DiffLine {
	a := splitLines(before)
	b := splitLines(after)
	if len(a)*len(b) > 400000 {
		return fallbackDiff(a, b)
	}
	n, m := len(a), len(b)
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}
	var full []DiffLine
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case a[i] == b[j]:
			full = append(full, DiffLine{DiffContext, a[i]})
			i++
			j++
		case dp[i+1][j] >= dp[i][j+1]:
			full = append(full, DiffLine{DiffRemoved, a[i]})
			i++
		default:
			full = append(full, DiffLine{DiffAdded, b[j]})
			j++
		}
	}
	for ; i < n; i++ {
		full = append(full, DiffLine{DiffRemoved, a[i]})
	}
	for ; j < m; j++ {
		full = append(full, DiffLine{DiffAdded, b[j]})
	}
	return compactDiff(full, 2)
}

func compactDiff(full []DiffLine, ctx int) []DiffLine {
	keep := make([]bool, len(full))
	hasChange := false
	for i, ln := range full {
		if ln.Kind == DiffAdded || ln.Kind == DiffRemoved {
			hasChange = true
			for j := max(0, i-ctx); j <= min(len(full)-1, i+ctx); j++ {
				keep[j] = true
			}
		}
	}
	if !hasChange {
		return nil
	}
	var out []DiffLine
	skipping := false
	for i, ln := range full {
		if keep[i] {
			skipping = false
			out = append(out, ln)
		} else if !skipping {
			skipping = true
			out = append(out, DiffLine{DiffSkip, "…"})
		}
	}
	return out
}

func fallbackDiff(a, b []string) []DiffLine {
	oldSet := make(map[string]int, len(a))
	for _, s := range a {
		oldSet[s]++
	}
	newSet := make(map[string]int, len(b))
	for _, s := range b {
		newSet[s]++
	}
	var out []DiffLine
	for _, s := range a {
		if newSet[s] > 0 {
			newSet[s]--
		} else {
			out = append(out, DiffLine{DiffRemoved, s})
		}
	}
	for _, s := range b {
		if oldSet[s] > 0 {
			oldSet[s]--
		} else {
			out = append(out, DiffLine{DiffAdded, s})
		}
	}
	return out
}
