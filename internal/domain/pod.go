// Package domain 封装与 UI 无关的 Kubernetes 业务领域模型与纯计算逻辑。
// 本包仅依赖 internal/k8s、internal/i18n 与 k8s.io API 类型，不依赖任何 UI 框架。
package domain

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"

	"kks/internal/i18n"
	"kks/internal/k8s"
)

// PodStatusOptions 是 Pod 列表状态筛选的选项：对应 Kubernetes 定义的 status.phase，
// Succeeded 沿用 kubectl 习惯显示为 Completed。
var PodStatusOptions = []string{
	string(corev1.PodPending), string(corev1.PodRunning), "Completed",
	string(corev1.PodFailed), string(corev1.PodUnknown),
}

// PodKey 返回 Pod 的唯一键「命名空间/名称」。
func PodKey(pod *corev1.Pod) string {
	return pod.Namespace + "/" + pod.Name
}

// PodStatusText 返回 Pod 面向用户的细分状态文本。
func PodStatusText(p corev1.Pod) string { return k8s.PodStatusText(&p) }

// PodRank 按告警严重度对 Pod 排序：0=故障，1=警告/未就绪，2=启动中，3=健康运行，4=已完成。
func PodRank(p *corev1.Pod) int {
	switch k8s.PodStatusText(p) {
	case "Completed":
		return 4
	case "Running":
		if PodRestarts(*p) >= 5 {
			return 1
		}
		return 3
	case "Pending", "ContainerCreating", "PodInitializing":
		return 2
	case "Unknown", "Not ready", "Unschedulable", "SchedulingGated", "Terminating":
		return 1
	default:
		return 0
	}
}

// PodProblem 判断 Pod 当前是否需要关注。
func PodProblem(p corev1.Pod) bool {
	return PodProblemAt(p, time.Now())
}

// PodProblemAt 判断 Pod 在指定时刻是否需要关注（为正常启动留出 30 秒宽限期）。
func PodProblemAt(p corev1.Pod, now time.Time) bool {
	if p.DeletionTimestamp != nil || p.Status.Phase == corev1.PodSucceeded {
		return false
	}
	st := PodStatusText(p)
	if st == "Running" {
		return PodRestarts(p) >= 5
	}
	switch st {
	case "Pending", "Not ready", "ContainerCreating", "PodInitializing":
		if !p.CreationTimestamp.IsZero() && now.Sub(p.CreationTimestamp.Time) < 30*time.Second && PodRestarts(p) == 0 {
			return false
		}
	}
	return true
}

// PodProblemNote 用一句话说明 Pod 需要关注的原因。
func PodProblemNote(p corev1.Pod) string {
	st := PodStatusText(p)
	switch {
	case st == string(corev1.PodPending) || st == "ContainerCreating" || st == "PodInitializing":
		return i18n.T("等待调度或初始化")
	case st == "Not ready":
		return i18n.T("Pod 尚未通过就绪检查")
	case st == "Unschedulable":
		return i18n.T("暂无可调度节点")
	case st == string(corev1.PodFailed):
		return i18n.T("执行失败")
	case st == string(corev1.PodRunning):
		if PodRestarts(p) >= 5 {
			return fmt.Sprintf(i18n.T("重启 %d 次"), PodRestarts(p))
		}
		return i18n.T("容器未就绪")
	default:
		return fmt.Sprintf(i18n.T("重启 %d 次"), PodRestarts(p))
	}
}

// PodReadyCount 返回就绪容器数与容器总数。
func PodReadyCount(p corev1.Pod) (ready, total int) {
	for _, cs := range p.Status.ContainerStatuses {
		total++
		if cs.Ready {
			ready++
		}
	}
	total = max(total, len(p.Spec.Containers))
	return
}

// PodRestarts 返回 Pod 的累计容器重启次数。
func PodRestarts(p corev1.Pod) int32 {
	var n int32
	for _, cs := range p.Status.ContainerStatuses {
		n += cs.RestartCount
	}
	return n
}

// MatchPods 按关键词、命名空间与状态阶段筛选 Pod。
func MatchPods(pods []corev1.Pod, query, namespace, status string) []*corev1.Pod {
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]*corev1.Pod, 0, len(pods))
	for i := range pods {
		p := &pods[i]
		if namespace != "" && p.Namespace != namespace {
			continue
		}
		if status != "" {
			ph := status
			if ph == "Completed" {
				ph = string(corev1.PodSucceeded)
			}
			if string(p.Status.Phase) != ph {
				continue
			}
		}
		if q != "" && !strings.Contains(strings.ToLower(p.Name), q) &&
			!strings.Contains(strings.ToLower(p.Namespace), q) {
			continue
		}
		out = append(out, p)
	}
	return out
}

// SortPods 对筛选后的 Pod 切片按指定列名与升降序排序。
func SortPods(pods []*corev1.Pod, column string, descending bool, usageOf func(*corev1.Pod) k8s.PodUsage) {
	slices.SortFunc(pods, func(x, y *corev1.Pod) int {
		var order int
		switch column {
		case "status":
			order = cmp.Compare(PodRank(x), PodRank(y))
		case "ns":
			order = strings.Compare(x.Namespace, y.Namespace)
		case "name":
			order = strings.Compare(x.Name, y.Name)
		case "restarts":
			order = cmp.Compare(PodRestarts(*x), PodRestarts(*y))
		case "cpu":
			if usageOf != nil {
				order = cmp.Compare(usageOf(x).Cores, usageOf(y).Cores)
			}
		case "mem":
			if usageOf != nil {
				order = cmp.Compare(usageOf(x).MemBytes, usageOf(y).MemBytes)
			}
		case "age":
			order = x.CreationTimestamp.Time.Compare(y.CreationTimestamp.Time)
		}
		if order != 0 {
			if descending {
				return -order
			}
			return order
		}
		if n := y.CreationTimestamp.Time.Compare(x.CreationTimestamp.Time); n != 0 {
			return n
		}
		if n := strings.Compare(x.Namespace, y.Namespace); n != 0 {
			return n
		}
		return strings.Compare(x.Name, y.Name)
	})
}

// PodsPerNode 统计每个节点上的 Pod 数量。
func PodsPerNode(pods []corev1.Pod) map[string]int {
	out := map[string]int{}
	for _, p := range pods {
		if p.Spec.NodeName != "" {
			out[p.Spec.NodeName]++
		}
	}
	return out
}

// PodsPerNamespace 统计每个命名空间下的 Pod 数量。
func PodsPerNamespace(pods []corev1.Pod) map[string]int {
	out := map[string]int{}
	for _, p := range pods {
		out[p.Namespace]++
	}
	return out
}

// PodResourceTotal 按调度器 effective request/limit 语义计算单个 Pod 的资源总需求。
func PodResourceTotal(pod corev1.Pod, res corev1.ResourceName, which func(corev1.ResourceRequirements) corev1.ResourceList, value func(resource.Quantity) int64) int64 {
	if resources := pod.Spec.Resources; resources != nil {
		if q, ok := which(*resources)[res]; ok {
			return value(q) + value(*pod.Spec.Overhead.Name(res, resource.DecimalSI))
		}
	}
	var steady, startup, sidecars int64
	amount := func(r corev1.ResourceRequirements) int64 {
		list := which(r)
		return value(*list.Name(res, resource.DecimalSI))
	}
	for _, container := range pod.Spec.Containers {
		steady += amount(container.Resources)
	}
	for _, container := range pod.Spec.InitContainers {
		q := amount(container.Resources)
		if container.RestartPolicy != nil && *container.RestartPolicy == corev1.ContainerRestartPolicyAlways {
			sidecars += q
			startup = max(startup, sidecars)
		} else {
			startup = max(startup, sidecars+q)
		}
	}
	return max(steady+sidecars, startup) + value(*pod.Spec.Overhead.Name(res, resource.DecimalSI))
}

func resourceRequests(r corev1.ResourceRequirements) corev1.ResourceList { return r.Requests }
func resourceLimits(r corev1.ResourceRequirements) corev1.ResourceList   { return r.Limits }
func milli(q resource.Quantity) int64                                    { return q.MilliValue() }
func bytesOf(q resource.Quantity) int64                                  { return q.Value() }

// PodCPURequest 返回 Pod 的 CPU 请求（毫核）。
func PodCPURequest(pod corev1.Pod) int64 {
	return PodResourceTotal(pod, corev1.ResourceCPU, resourceRequests, milli)
}

// PodCPULimit 返回 Pod 的 CPU 上限（毫核）。
func PodCPULimit(pod corev1.Pod) int64 {
	return PodResourceTotal(pod, corev1.ResourceCPU, resourceLimits, milli)
}

// PodMemRequest 返回 Pod 的内存请求（字节）。
func PodMemRequest(pod corev1.Pod) int64 {
	return PodResourceTotal(pod, corev1.ResourceMemory, resourceRequests, bytesOf)
}

// PodMemLimit 返回 Pod 的内存上限（字节）。
func PodMemLimit(pod corev1.Pod) int64 {
	return PodResourceTotal(pod, corev1.ResourceMemory, resourceLimits, bytesOf)
}

// CPUText 将核数格式化为 kubectl top 风格紧凑字符串（如 "128m"、"2"）。
func CPUText(cores float64) string {
	if cores < 1 {
		return fmt.Sprintf("%dm", int64(cores*1000+.5))
	}
	return fmt.Sprintf("%d", int64(cores+.5))
}

// MemText 将字节数格式化为紧凑二进制单位字符串（如 "312Mi"、"2Gi"）。
func MemText(b int64) string {
	switch {
	case b >= 1<<30:
		return fmt.Sprintf("%dGi", int64(float64(b)/(1<<30)+.5))
	case b >= 1<<20:
		return fmt.Sprintf("%dMi", int64(float64(b)/(1<<20)+.5))
	default:
		return fmt.Sprintf("%dKi", int64(float64(b)/1024+.5))
	}
}

// CPUQuantity 把毫核格式化为 Kubernetes 资源数量字符串（如 "500m"）。
func CPUQuantity(milli int64) string {
	return resource.NewMilliQuantity(milli, resource.DecimalSI).String()
}

// MemQuantity 把字节格式化为 Kubernetes 二进制资源数量字符串（如 "512Mi"）。
func MemQuantity(b int64) string {
	return resource.NewQuantity(b, resource.BinarySI).String()
}

// PctOf 返回请求占可分配的百分比（0..100）。
func PctOf(req, alloc int64) int {
	if alloc <= 0 {
		return 0
	}
	return int(min(100*req/alloc, 100))
}

// MilliCores 把毫核格式化为紧凑核数字符串（如 "1.5"、"24"）。
func MilliCores(m int64) string {
	return strconv.FormatFloat(float64(m)/1000, 'f', -1, 64)
}

// GiBs 把字节格式化为紧凑 GiB 字符串（最多两位小数，去除尾零）。
func GiBs(b int64) string {
	v := math.Round(float64(b)/(1<<30)*100) / 100
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// GenSeries 生成 n 个在 [lo, hi] 区间平滑波动的演示采样点。
func GenSeries(n int, lo, hi float64) []float64 {
	out := make([]float64, n)
	mid := (lo + hi) / 2
	amp := (hi - lo) / 2
	for i := range out {
		t := float64(i) / float64(n)
		trend := -.76 + 1.48*t
		v := mid + amp*(trend+.14*math.Sin(2*math.Pi*t*3.8-.6)+
			.09*math.Sin(2*math.Pi*t*8.2-1.1))
		out[i] = v
	}
	return out
}

// DemoPodUsage 为演示模式生成按 Pod 键稳定分布的模拟实时用量。
func DemoPodUsage(pods []corev1.Pod) map[string]k8s.PodUsage {
	out := make(map[string]k8s.PodUsage, len(pods))
	for _, pod := range pods {
		if pod.Status.Phase != corev1.PodRunning {
			continue
		}
		seed := 0
		for _, r := range pod.Namespace + "/" + pod.Name {
			seed = seed*131 + int(r)
		}
		seed &= 0x7fffffff
		cpuLimit, memLimit := PodCPULimit(pod), PodMemLimit(pod)
		if cpuLimit == 0 {
			cpuLimit = 1000
		}
		if memLimit == 0 {
			memLimit = 1 << 30
		}
		u := k8s.PodUsage{
			Cores:    float64(cpuLimit) / 1000 * float64(15+seed%66) / 100,
			MemBytes: memLimit * int64(20+(seed>>6)%51) / 100,
		}
		if len(pod.Spec.Containers) == 1 {
			u.Containers = map[string]k8s.ContainerUsage{pod.Spec.Containers[0].Name: {Cores: u.Cores, MemBytes: u.MemBytes}}
		}
		out[PodKey(&pod)] = u
	}
	return out
}

// ContainerStateText 返回容器的状态文本（含等待/终止原因）。
func ContainerStateText(cs corev1.ContainerStatus) string {
	switch {
	case cs.State.Running != nil:
		return "Running"
	case cs.State.Waiting != nil && cs.State.Waiting.Reason != "":
		return cs.State.Waiting.Reason
	case cs.State.Waiting != nil:
		return "Waiting"
	case cs.State.Terminated != nil && cs.State.Terminated.Reason != "":
		return "Terminated · " + cs.State.Terminated.Reason
	case cs.State.Terminated != nil:
		return "Terminated"
	default:
		return "—"
	}
}

// ContainerNote 返回容器等待说明或终止退出码摘要。
func ContainerNote(cs corev1.ContainerStatus) string {
	switch {
	case cs.State.Waiting != nil && cs.State.Waiting.Message != "":
		return cs.State.Waiting.Message
	case cs.State.Terminated != nil:
		note := fmt.Sprintf(i18n.T("退出码 %d"), cs.State.Terminated.ExitCode)
		if cs.State.Terminated.Message != "" {
			note += " · " + cs.State.Terminated.Message
		}
		return note
	default:
		return ""
	}
}

// LastStateText 返回容器上一次终止的摘要与悬停详情。
func LastStateText(cs corev1.ContainerStatus, ageFn func(time.Time) string) (string, string) {
	t := cs.LastTerminationState.Terminated
	if t == nil {
		return "", ""
	}
	reason := t.Reason
	if reason == "" {
		reason = "—"
	}
	line := fmt.Sprintf(i18n.T("上次终止 · %s · 退出码 %d"), reason, t.ExitCode)
	if !t.FinishedAt.IsZero() && ageFn != nil {
		line += " · " + ageFn(t.FinishedAt.Time)
	}
	if t.Message != "" {
		return line, line + " · " + t.Message
	}
	return line, line
}

// ProbeLine 把容器探针配置整理为一行摘要与非默认参数悬停提示。
func ProbeLine(ct *corev1.Container) (line, tip string) {
	var probes, tips []string
	for _, pr := range []struct {
		name string
		p    *corev1.Probe
	}{{i18n.T("存活"), ct.LivenessProbe}, {i18n.T("就绪"), ct.ReadinessProbe}, {i18n.T("启动"), ct.StartupProbe}} {
		if pr.p == nil {
			continue
		}
		probes = append(probes, pr.name+" "+ProbeTarget(pr.p))
		detail := ""
		for _, v := range []struct {
			what   string
			n, def int32
		}{{i18n.T("延迟"), pr.p.InitialDelaySeconds, 0}, {i18n.T("间隔"), pr.p.PeriodSeconds, 10}, {i18n.T("超时"), pr.p.TimeoutSeconds, 1}, {i18n.T("失败"), pr.p.FailureThreshold, 3}} {
			if n := max(v.n, v.def); n != v.def {
				detail += fmt.Sprintf(" · %s %d", v.what, n)
			}
		}
		if detail != "" {
			tips = append(tips, pr.name+detail)
		}
	}
	if len(probes) == 0 {
		return "", ""
	}
	return i18n.T("探针 · ") + strings.Join(probes, " · "), strings.Join(tips, "；")
}

// ProbeTarget 格式化探针探测目标。
func ProbeTarget(p *corev1.Probe) string {
	switch {
	case p.HTTPGet != nil:
		return "GET " + p.HTTPGet.Path + ":" + p.HTTPGet.Port.String()
	case p.TCPSocket != nil:
		return "TCP " + p.TCPSocket.Port.String()
	case p.GRPC != nil:
		return "gRPC " + strconv.Itoa(int(p.GRPC.Port))
	case p.Exec != nil:
		return "exec " + strings.Join(p.Exec.Command, " ")
	default:
		return "—"
	}
}

// ResLine 返回某资源的「请求 x / 上限 y」文本。
func ResLine(rr corev1.ResourceRequirements, name corev1.ResourceName) string {
	q, hasQ := rr.Requests[name]
	l, hasL := rr.Limits[name]
	switch {
	case hasQ && hasL:
		return i18n.T("请求 ") + q.String() + i18n.T(" / 上限 ") + l.String()
	case hasQ:
		return i18n.T("请求 ") + q.String()
	case hasL:
		return i18n.T("上限 ") + l.String()
	default:
		return ""
	}
}

// SpecContainerOf 查找指定名称的业务容器或初始化容器定义。
func SpecContainerOf(pod corev1.Pod, name string) *corev1.Container {
	for i := range pod.Spec.Containers {
		if pod.Spec.Containers[i].Name == name {
			return &pod.Spec.Containers[i]
		}
	}
	for i := range pod.Spec.InitContainers {
		if pod.Spec.InitContainers[i].Name == name {
			return &pod.Spec.InitContainers[i]
		}
	}
	return nil
}

// PodContainers 返回 Pod 的全部业务容器与初始化容器。
func PodContainers(pod corev1.Pod) []corev1.Container {
	return append(append([]corev1.Container{}, pod.Spec.Containers...), pod.Spec.InitContainers...)
}

// VolumeSource 返回卷的类型与来源描述。
func VolumeSource(v corev1.Volume) string {
	k, n := i18n.T("卷"), v.Name
	switch {
	case v.ConfigMap != nil:
		k, n = "ConfigMap", v.ConfigMap.Name
	case v.Secret != nil:
		k, n = "Secret", v.Secret.SecretName
	case v.PersistentVolumeClaim != nil:
		k, n = i18n.T("持久卷申领（PVC）"), v.PersistentVolumeClaim.ClaimName
	case v.HostPath != nil:
		k, n = i18n.T("主机路径"), v.HostPath.Path
	case v.EmptyDir != nil:
		k = i18n.T("临时目录")
	case v.Projected != nil:
		k = i18n.T("投影卷")
	case v.NFS != nil:
		k, n = "NFS", v.NFS.Server+":"+v.NFS.Path
	case v.CSI != nil:
		k, n = "CSI", v.CSI.Driver
	case v.Ephemeral != nil:
		k = i18n.T("临时卷")
	}
	return k + " " + n
}

// VolumeMounts 列出指定卷挂载在各容器的路径。
func VolumeMounts(pod corev1.Pod, name string) []string {
	var out []string
	for _, cs := range PodContainers(pod) {
		for _, m := range cs.VolumeMounts {
			if m.Name == name {
				out = append(out, cs.Name+":"+m.MountPath)
			}
		}
	}
	return out
}

// IsServiceAccountToken 判断是否为 kubelet 自动注入的 ServiceAccount 令牌卷。
func IsServiceAccountToken(v corev1.Volume) bool {
	if v.Projected == nil || len(v.Projected.Sources) == 0 {
		return false
	}
	for _, s := range v.Projected.Sources {
		if s.ServiceAccountToken == nil {
			return false
		}
	}
	return true
}

// EnvRefs 提取 Pod 环境变量引用的 ConfigMap 与 Secret 名称（去重排序）。
func EnvRefs(pod corev1.Pod) []string {
	seen := map[string]struct{}{}
	for _, cs := range PodContainers(pod) {
		for _, e := range cs.Env {
			if e.ValueFrom == nil {
				continue
			}
			if r := e.ValueFrom.ConfigMapKeyRef; r != nil {
				seen["ConfigMap "+r.Name] = struct{}{}
			}
			if r := e.ValueFrom.SecretKeyRef; r != nil {
				seen["Secret "+r.Name] = struct{}{}
			}
		}
		for _, e := range cs.EnvFrom {
			if r := e.ConfigMapRef; r != nil {
				seen["ConfigMap "+r.Name] = struct{}{}
			}
			if r := e.SecretRef; r != nil {
				seen["Secret "+r.Name] = struct{}{}
			}
		}
	}
	return slices.Sorted(maps.Keys(seen))
}

// TolerationHint 返回污点容忍规则对调度或驱逐影响的中文说明。
func TolerationHint(t corev1.Toleration) string {
	switch t.Effect {
	case corev1.TaintEffectNoSchedule:
		return i18n.T("匹配该污点时，调度器不会因这条污点拒绝调度此 Pod。")
	case corev1.TaintEffectPreferNoSchedule:
		return i18n.T("匹配该污点时，调度器不会因这条污点降低该节点的优先级。")
	case corev1.TaintEffectNoExecute:
		if t.TolerationSeconds == nil {
			return i18n.T("节点出现匹配的污点后，Pod 不会因这条污点被驱逐。")
		}
		if *t.TolerationSeconds > 0 {
			return fmt.Sprintf(i18n.T("节点出现匹配的污点后，若污点持续存在，Pod 将在 %d 秒后被驱逐。"), *t.TolerationSeconds)
		}
		return i18n.T("节点出现匹配的污点后，Pod 将立即被驱逐。")
	default:
		return i18n.T("此规则匹配所有污点效果，包括调度限制和驱逐。")
	}
}

// TolerationText 格式化污点容忍表达式。
func TolerationText(t corev1.Toleration) string {
	s := t.Key
	if t.Operator == corev1.TolerationOpExists {
		s += "=*"
	} else if t.Value != "" {
		s += "=" + t.Value
	}
	if t.Effect != "" {
		s += ":" + string(t.Effect)
	}
	if t.Effect == corev1.TaintEffectNoExecute && t.TolerationSeconds != nil {
		s += fmt.Sprintf(i18n.T("（容忍 %d 秒）"), max(0, *t.TolerationSeconds))
	}
	return s
}
