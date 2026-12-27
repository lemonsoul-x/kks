package domain

import (
	"slices"
	"strings"

	corev1 "k8s.io/api/core/v1"
)

// NodeReady 判断节点是否处于 Ready 状态。
func NodeReady(n corev1.Node) bool {
	for _, c := range n.Status.Conditions {
		if c.Type == corev1.NodeReady {
			return c.Status == corev1.ConditionTrue
		}
	}
	return false
}

// NodeRoles 从节点标签提取角色名并按字典序稳定拼接。
func NodeRoles(n corev1.Node) string {
	var roles []string
	for k := range n.Labels {
		if r, ok := strings.CutPrefix(k, "node-role.kubernetes.io/"); ok && r != "" {
			roles = append(roles, r)
		}
	}
	slices.Sort(roles)
	return strings.Join(roles, ",")
}

// NodeIP 返回节点内网 IP。
func NodeIP(n corev1.Node) string {
	for _, a := range n.Status.Addresses {
		if a.Type == corev1.NodeInternalIP {
			return a.Address
		}
	}
	return ""
}

// NodeAllocatable 返回节点可分配 CPU 与内存的原始数量字符串。
func NodeAllocatable(n corev1.Node) (string, string) {
	cpu, mem := "—", "—"
	if v := n.Status.Allocatable.Cpu(); v != nil && !v.IsZero() {
		cpu = v.String()
	}
	if v := n.Status.Allocatable.Memory(); v != nil && !v.IsZero() {
		mem = v.String()
	}
	return cpu, mem
}

// ClusterAllocatable 汇总集群所有节点的可分配 CPU（毫核）与内存（字节）。
func ClusterAllocatable(nodes []corev1.Node) (cpu, mem int64) {
	for _, n := range nodes {
		cpu += n.Status.Allocatable.Cpu().MilliValue()
		mem += n.Status.Allocatable.Memory().Value()
	}
	return cpu, mem
}
