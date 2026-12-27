package k8s

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/validation"
	utilyaml "k8s.io/apimachinery/pkg/util/yaml"
	"sigs.k8s.io/yaml"

	"kks/internal/i18n"
)

// PodYAMLApplier 是 ClusterClient 的可选能力：通过 kubectl apply 校验并应用 Pod YAML。
// mock 客户端不实现它，真实集群（clusterClient）及测试替身实现它。
type PodYAMLApplier interface {
	// ApplyPodYAML 对 Pod YAML 执行 kubectl apply；dryRun 为 true 时加上 --dry-run=server 仅做服务端校验。
	ApplyPodYAML(ctx context.Context, ns, rawYAML string, dryRun bool) (string, error)
	// KubectlApplyCommand 返回用于展示给用户确认的 kubectl apply 命令文本。
	KubectlApplyCommand(ns string) string
}

// PodYAMLValidationError 表示 Pod YAML 未通过本地规范检查。
type PodYAMLValidationError struct {
	Issues []string
}

func (e *PodYAMLValidationError) Error() string {
	return strings.Join(e.Issues, "\n")
}

// PodYAMLApplyPlan 把已通过校验的 Pod YAML、确认信息与真正执行的 apply 绑定在一起。
type PodYAMLApplyPlan struct {
	DryRunOutput string
	Command      string
	Run          func(context.Context) (string, error)
}

// kubectlRunner 封装外部 kubectl 命令执行，测试时可替换。
var kubectlRunner = runKubectlCommand

// EditablePodYAML 清理 Pod YAML 中的只读噪声字段（metadata.managedFields 与 status），
// 保留 apiVersion、kind、metadata、spec，便于编辑与 kubectl apply。
// 若原文不是合法 YAML 映射则原样返回。
func EditablePodYAML(raw string) string {
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(raw), &doc); err != nil || doc == nil {
		return raw
	}
	if _, ok := doc["apiVersion"]; !ok {
		doc["apiVersion"] = "v1"
	}
	if _, ok := doc["kind"]; !ok {
		doc["kind"] = "Pod"
	}
	delete(doc, "status")
	if meta, ok := doc["metadata"].(map[string]any); ok {
		delete(meta, "managedFields")
	}
	out, err := yaml.Marshal(doc)
	if err != nil {
		return raw
	}
	return string(out)
}

// ValidatePodYAML 对编辑后的 Pod YAML 执行本地规范检查：
// 1. 非空且仅包含单个 YAML 文档；
// 2. 严格 YAML 语法与 Pod Schema 校验（拒绝未知字段、重复键与类型错误）；
// 3. apiVersion/kind、metadata.name/namespace 及标签/注解格式；
// 4. spec.containers 必填项、端口范围与常用策略字段。
func ValidatePodYAML(raw, expectedNS, expectedName string) (*corev1.Pod, []string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, []string{i18n.T("YAML 内容不能为空")}
	}
	// 检查是否包含多个非空文档，防止误应用额外资源。
	docs, err := splitYAMLDocuments(trimmed)
	if err != nil {
		return nil, []string{i18n.T("YAML 文档解析失败：") + err.Error()}
	}
	if len(docs) == 0 {
		return nil, []string{i18n.T("YAML 内容不能为空")}
	}
	if len(docs) > 1 {
		return nil, []string{fmt.Sprintf(i18n.T("只允许编辑单个 Pod 清单，当前检测到 %d 个 YAML 文档"), len(docs))}
	}

	var pod corev1.Pod
	if err := yaml.UnmarshalStrict([]byte(docs[0]), &pod); err != nil {
		return nil, []string{i18n.T("YAML 语法或字段不规范：") + cleanYAMLUnmarshalErr(err)}
	}

	var issues []string
	switch strings.TrimSpace(pod.APIVersion) {
	case "":
		issues = append(issues, i18n.T("缺少必填字段 apiVersion（应为 v1）"))
	case "v1":
	default:
		issues = append(issues, fmt.Sprintf(i18n.T("apiVersion 必须为 v1，当前为 %q"), pod.APIVersion))
	}

	switch strings.TrimSpace(pod.Kind) {
	case "":
		issues = append(issues, i18n.T("缺少必填字段 kind（应为 Pod）"))
	case "Pod":
	default:
		issues = append(issues, fmt.Sprintf(i18n.T("kind 必须为 Pod，当前为 %q"), pod.Kind))
	}

	if pod.Name == "" {
		issues = append(issues, i18n.T("缺少必填字段 metadata.name"))
	} else {
		if errs := validation.IsDNS1123Subdomain(pod.Name); len(errs) > 0 {
			issues = append(issues, fmt.Sprintf(i18n.T("metadata.name %q 不符合 Kubernetes 命名规范：%s"), pod.Name, errs[0]))
		}
		if expectedName != "" && pod.Name != expectedName {
			issues = append(issues, fmt.Sprintf(i18n.T("metadata.name 不能修改（当前 Pod 为 %q，编辑值为 %q）"), expectedName, pod.Name))
		}
	}

	if pod.Namespace != "" {
		if errs := validation.IsDNS1123Label(pod.Namespace); len(errs) > 0 {
			issues = append(issues, fmt.Sprintf(i18n.T("metadata.namespace %q 不符合命名空间规范：%s"), pod.Namespace, errs[0]))
		}
		if expectedNS != "" && pod.Namespace != expectedNS {
			issues = append(issues, fmt.Sprintf(i18n.T("metadata.namespace 不能修改（当前为 %q，编辑值为 %q）"), expectedNS, pod.Namespace))
		}
	}

	for k, v := range pod.Labels {
		if errs := validation.IsQualifiedName(k); len(errs) > 0 {
			issues = append(issues, fmt.Sprintf(i18n.T("metadata.labels 键 %q 不规范：%s"), k, errs[0]))
		}
		if errs := validation.IsValidLabelValue(v); len(errs) > 0 {
			issues = append(issues, fmt.Sprintf(i18n.T("metadata.labels[%q] 值 %q 不规范：%s"), k, v, errs[0]))
		}
	}
	for k := range pod.Annotations {
		if errs := validation.IsQualifiedName(k); len(errs) > 0 {
			issues = append(issues, fmt.Sprintf(i18n.T("metadata.annotations 键 %q 不规范：%s"), k, errs[0]))
		}
	}

	if len(pod.Spec.Containers) == 0 {
		issues = append(issues, i18n.T("spec.containers 至少需要包含一个容器"))
	}
	seenContainers := make(map[string]struct{}, len(pod.Spec.Containers)+len(pod.Spec.InitContainers))
	checkContainer := func(kind string, idx int, c corev1.Container) {
		prefix := fmt.Sprintf("%s[%d]", kind, idx)
		if c.Name == "" {
			issues = append(issues, prefix+i18n.T(" 缺少必填字段 name"))
		} else {
			if errs := validation.IsDNS1123Label(c.Name); len(errs) > 0 {
				issues = append(issues, fmt.Sprintf(i18n.T("%s.name %q 不符合容器命名规范：%s"), prefix, c.Name, errs[0]))
			}
			if _, dup := seenContainers[c.Name]; dup {
				issues = append(issues, fmt.Sprintf(i18n.T("容器名称 %q 重复"), c.Name))
			}
			seenContainers[c.Name] = struct{}{}
		}
		if strings.TrimSpace(c.Image) == "" {
			label := prefix
			if c.Name != "" {
				label = fmt.Sprintf(i18n.T("容器 %q"), c.Name)
			}
			issues = append(issues, label+i18n.T(" 缺少必填字段 image"))
		}
		for _, port := range c.Ports {
			if port.ContainerPort < 1 || port.ContainerPort > 65535 {
				issues = append(issues, fmt.Sprintf(i18n.T("%s.ports 端口 %d 超出有效范围（1–65535）"), prefix, port.ContainerPort))
			}
		}
	}
	for i, c := range pod.Spec.Containers {
		checkContainer("spec.containers", i, c)
	}
	for i, c := range pod.Spec.InitContainers {
		checkContainer("spec.initContainers", i, c)
	}

	if pod.Spec.RestartPolicy != "" {
		switch pod.Spec.RestartPolicy {
		case corev1.RestartPolicyAlways, corev1.RestartPolicyOnFailure, corev1.RestartPolicyNever:
		default:
			issues = append(issues, fmt.Sprintf(i18n.T("spec.restartPolicy 值 %q 无效（可选 Always、OnFailure、Never）"), pod.Spec.RestartPolicy))
		}
	}
	if pod.Spec.DNSPolicy != "" {
		switch pod.Spec.DNSPolicy {
		case corev1.DNSClusterFirstWithHostNet, corev1.DNSClusterFirst, corev1.DNSDefault, corev1.DNSNone:
		default:
			issues = append(issues, fmt.Sprintf(i18n.T("spec.dnsPolicy 值 %q 无效"), pod.Spec.DNSPolicy))
		}
	}
	if pod.Spec.TerminationGracePeriodSeconds != nil && *pod.Spec.TerminationGracePeriodSeconds < 0 {
		issues = append(issues, i18n.T("spec.terminationGracePeriodSeconds 不能为负数"))
	}
	if pod.Spec.ActiveDeadlineSeconds != nil && *pod.Spec.ActiveDeadlineSeconds <= 0 {
		issues = append(issues, i18n.T("spec.activeDeadlineSeconds 必须大于 0"))
	}

	if len(issues) > 0 {
		return nil, issues
	}
	return &pod, nil
}

// PreparePodYAMLApply 先执行本地规范检查，再调用 kubectl apply --dry-run=server 做服务端校验。
// 两步都通过后返回绑定本次 YAML 快照的 PodYAMLApplyPlan；确认后调用 Run 才真正写入集群。
func PreparePodYAMLApply(ctx context.Context, client ClusterClient, ns, name, rawYAML string) (PodYAMLApplyPlan, error) {
	if _, issues := ValidatePodYAML(rawYAML, ns, name); len(issues) > 0 {
		return PodYAMLApplyPlan{}, &PodYAMLValidationError{Issues: issues}
	}
	applier, ok := client.(PodYAMLApplier)
	if !ok {
		return PodYAMLApplyPlan{}, fmt.Errorf("%s", i18n.T("当前连接不支持执行 kubectl apply"))
	}
	dryOut, err := applier.ApplyPodYAML(ctx, ns, rawYAML, true)
	if err != nil {
		return PodYAMLApplyPlan{}, fmt.Errorf(i18n.T("服务端校验未通过：%w"), err)
	}
	snapshot := rawYAML
	return PodYAMLApplyPlan{
		DryRunOutput: dryOut,
		Command:      applier.KubectlApplyCommand(ns),
		Run: func(runCtx context.Context) (string, error) {
			return applier.ApplyPodYAML(runCtx, ns, snapshot, false)
		},
	}, nil
}

// YAMLChangeStats 统计编辑前后行级新增与删除数量，用于二次确认弹窗展示变更概览。
func YAMLChangeStats(before, after string) (added, removed int) {
	oldLines := splitLines(before)
	newLines := splitLines(after)
	oldCount := make(map[string]int, len(oldLines))
	for _, ln := range oldLines {
		oldCount[ln]++
	}
	for _, ln := range newLines {
		if oldCount[ln] > 0 {
			oldCount[ln]--
		} else {
			added++
		}
	}
	for _, rem := range oldCount {
		removed += rem
	}
	return added, removed
}

func splitLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func splitYAMLDocuments(raw string) ([]string, error) {
	reader := utilyaml.NewYAMLReader(bufio.NewReader(strings.NewReader(raw)))
	var docs []string
	for {
		chunk, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if hasYAMLContent(string(chunk)) {
			docs = append(docs, string(chunk))
		}
	}
	return docs, nil
}

// hasYAMLContent 判断文档片段在去掉空行和注释后是否还有实际内容。
func hasYAMLContent(doc string) bool {
	for _, ln := range strings.Split(doc, "\n") {
		s := strings.TrimSpace(ln)
		if s == "" || s == "---" || s == "..." || strings.HasPrefix(s, "#") {
			continue
		}
		return true
	}
	return false
}

func cleanYAMLUnmarshalErr(err error) string {
	msg := strings.TrimSpace(err.Error())
	msg = strings.TrimPrefix(msg, "error converting YAML to JSON: ")
	msg = strings.TrimPrefix(msg, "error unmarshaling JSON: while decoding JSON: ")
	return msg
}

// kubectlArgs 构造当前集群连接对应的 kubectl apply 参数列表。
func (c *clusterClient) kubectlArgs(ns string, dryRun bool) []string {
	var args []string
	if c.kubeconfigPath != "" {
		args = append(args, "--kubeconfig", c.kubeconfigPath)
	}
	if c.cfg.Name != "" {
		args = append(args, "--context", c.cfg.Name)
	}
	if ns != "" {
		args = append(args, "-n", ns)
	}
	args = append(args, "apply")
	if dryRun {
		args = append(args, "--dry-run=server")
	}
	args = append(args, "-f", "-")
	return args
}

// KubectlApplyCommand 实现 PodYAMLApplier：返回人类可读的确认说明。
// 真实连接优先通过内置 Kubernetes Server-Side Apply 执行（无需本机安装 kubectl）。
func (c *clusterClient) KubectlApplyCommand(ns string) string {
	if c.restConfig != nil {
		if ns != "" {
			return fmt.Sprintf("Server-Side Apply (%s · -n %s)", c.cfg.Name, ns)
		}
		return fmt.Sprintf("Server-Side Apply (%s)", c.cfg.Name)
	}
	parts := append([]string{"kubectl"}, c.kubectlArgs(ns, false)...)
	for i, part := range parts {
		if strings.ContainsAny(part, " \t") {
			parts[i] = fmt.Sprintf("%q", part)
		}
	}
	return strings.Join(parts, " ")
}

// ApplyPodYAML 实现 PodYAMLApplier：真实连接直接走内置 Server-Side Apply（无需本机 kubectl），
// 无 restConfig 时回退至 kubectlRunner 以兼容测试。
func (c *clusterClient) ApplyPodYAML(ctx context.Context, ns, rawYAML string, dryRun bool) (string, error) {
	if c.restConfig != nil {
		items, err := c.ApplyManifest(ctx, ns, rawYAML, dryRun)
		if err != nil {
			return "", err
		}
		var parts []string
		for _, it := range items {
			s := strings.ToLower(it.Kind) + "/" + it.Name + " " + it.Action
			if dryRun {
				s += " (server dry run)"
			}
			parts = append(parts, s)
		}
		return strings.Join(parts, "\n"), nil
	}
	return kubectlRunner(ctx, c.kubectlArgs(ns, dryRun), rawYAML)
}

func runKubectlCommand(ctx context.Context, args []string, stdin string) (string, error) {
	bin, err := findKubectl()
	if err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = strings.TrimSpace(stdout.String())
		}
		if detail == "" {
			detail = err.Error()
		}
		return "", fmt.Errorf("%s", detail)
	}
	out := strings.TrimSpace(stdout.String())
	if out == "" {
		out = strings.TrimSpace(stderr.String())
	}
	return out, nil
}

// findKubectl 查找本机 kubectl 可执行文件，兼容桌面应用未继承 shell PATH 的场景。
func findKubectl() (string, error) {
	if p, err := exec.LookPath("kubectl"); err == nil {
		return p, nil
	}
	candidates := []string{
		"/opt/homebrew/bin/kubectl",
		"/usr/local/bin/kubectl",
		"/usr/bin/kubectl",
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates,
			filepath.Join(home, ".rd", "bin", "kubectl"),
			filepath.Join(home, ".orbstack", "bin", "kubectl"),
			filepath.Join(home, "bin", "kubectl"),
		)
	}
	for _, p := range candidates {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p, nil
		}
	}
	return "", fmt.Errorf("%s", i18n.T("未找到 kubectl 命令，请确认已安装 kubectl 并加入 PATH"))
}
