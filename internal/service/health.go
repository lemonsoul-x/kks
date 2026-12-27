package service

import (
	"fmt"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"

	"kks/internal/domain"
	"kks/internal/i18n"
)

// AlertLevel 表示通知与告警的严重等级（数值越大越严重）。
type AlertLevel int

const (
	LevelNone AlertLevel = iota
	// LevelInfo：常规动态与恢复（连接集群、刷新完成、异常恢复、操作提交等）。
	LevelInfo
	// LevelWarning：一般警告（Pod 等待/未就绪/重启偏多、K8s Warning 事件、采样或转发中断等）。
	LevelWarning
	// LevelCritical：严重故障（节点未就绪、Pod 崩溃/失败/镜像错误、集群或核心资源读写失败等）。
	LevelCritical
)

// Title 返回当前告警等级对应的系统通知标题。
func (l AlertLevel) Title() string {
	switch l {
	case LevelCritical:
		return i18n.T("KKS · 严重")
	case LevelWarning:
		return i18n.T("KKS · 警告")
	default:
		return "KKS"
	}
}

const (
	NotifyAll      = ""
	NotifyWarnings = "warnings"
	NotifyCritical = "critical"
	NotifyOff      = "off"
)

// MinAlertLevel 返回指定通知模式要求触发的最低告警等级；关闭时返回高于最高等级的哨兵值。
func MinAlertLevel(mode string) AlertLevel {
	switch mode {
	case NotifyOff:
		return LevelCritical + 1
	case NotifyCritical:
		return LevelCritical
	case NotifyWarnings:
		return LevelWarning
	default:
		return LevelInfo
	}
}

// AllowsAlert 判断给定通知模式是否允许派发该等级告警。
func AllowsAlert(mode string, level AlertLevel) bool {
	return level >= MinAlertLevel(mode)
}

// NotifyModeHint 返回通知模式的人类可读说明。
func NotifyModeHint(mode string) string {
	switch mode {
	case NotifyOff:
		return i18n.T("已关闭系统通知，集群资源仍会自动同步。")
	case NotifyCritical:
		return i18n.T("仅严重故障（节点未就绪、Pod 崩溃/失败/镜像错误）触发通知。")
	case NotifyWarnings:
		return i18n.T("仅警告（等待/未就绪/告警事件）与严重故障触发通知。")
	default:
		return i18n.T("信息、警告与严重告警均触发通知。")
	}
}

// PodAlertAt 判定单个 Pod 在指定时刻的告警等级。
func PodAlertAt(p corev1.Pod, at time.Time) AlertLevel {
	if at.IsZero() {
		at = time.Now()
	}
	if !domain.PodProblemAt(p, at) {
		return LevelNone
	}
	if p.Status.Phase == corev1.PodFailed {
		return LevelCritical
	}
	switch domain.PodStatusText(p) {
	case string(corev1.PodRunning), string(corev1.PodPending), string(corev1.PodUnknown),
		"ContainerCreating", "PodInitializing", "Not ready", "Unschedulable", "SchedulingGated":
		return LevelWarning
	default:
		return LevelCritical
	}
}

// EventAlertLevel 判定单条集群事件的告警等级。
func EventAlertLevel(e corev1.Event) AlertLevel {
	if e.Type == "Error" {
		return LevelCritical
	}
	switch e.Reason {
	case "OOMKilling", "NodeNotReady":
		return LevelCritical
	}
	if e.Type == corev1.EventTypeWarning {
		return LevelWarning
	}
	return LevelNone
}

// HealthChangesFor 计算两帧快照之间的健康变化，仅汇总达到 minLevel 的告警与恢复项。
func HealthChangesFor(old, next Snapshot, minLevel AlertLevel) (string, AlertLevel, string) {
	pods, nodes, events, recovered := 0, 0, 0, 0
	highest := LevelNone
	oldPodLevel := make(map[[2]string]AlertLevel, len(old.Pods))
	for _, p := range old.Pods {
		if p.DeletionTimestamp != nil {
			continue
		}
		oldPodLevel[[2]string{p.Namespace, p.Name}] = PodAlertAt(p, old.ObservedAt)
	}
	for _, p := range next.Pods {
		if p.DeletionTimestamp != nil {
			continue
		}
		was := oldPodLevel[[2]string{p.Namespace, p.Name}]
		now := PodAlertAt(p, next.ObservedAt)
		switch {
		case now > was:
			if now >= minLevel {
				pods++
				highest = max(highest, now)
			}
		case now == LevelNone && was > LevelNone:
			if LevelInfo >= minLevel {
				recovered++
				highest = max(highest, LevelInfo)
			}
		}
	}
	unavailable := map[string]bool{}
	for _, n := range old.Nodes {
		unavailable[n.Name] = !domain.NodeReady(n)
	}
	for _, n := range next.Nodes {
		if bad := !domain.NodeReady(n); bad != unavailable[n.Name] {
			if bad {
				if LevelCritical >= minLevel {
					nodes++
					highest = max(highest, LevelCritical)
				}
			} else if LevelInfo >= minLevel {
				recovered++
				highest = max(highest, LevelInfo)
			}
		}
	}
	counts := make(map[[2]string]int32, len(old.Events))
	for _, e := range old.Events {
		counts[[2]string{e.Namespace, e.Name}] = e.Count
	}
	for _, e := range next.Events {
		lvl := EventAlertLevel(e)
		if lvl < minLevel || lvl == LevelNone {
			continue
		}
		if count, ok := counts[[2]string{e.Namespace, e.Name}]; !ok || count < e.Count {
			events++
			highest = max(highest, lvl)
		}
	}
	var parts []string
	labels := []string{i18n.T("个 Pod 异常"), i18n.T("个节点未就绪"), i18n.T("条告警事件"), i18n.T("项已恢复")}
	for i, n := range []int{pods, nodes, events, recovered} {
		if n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, labels[i]))
		}
	}
	route := "/attention"
	if events > 0 && pods == 0 && nodes == 0 {
		route = "/events"
	} else if nodes > 0 && pods == 0 && events == 0 {
		route = "/nodes"
	} else if recovered > 0 && pods == 0 && nodes == 0 && events == 0 {
		route = "/overview"
	}
	return strings.Join(parts, i18n.T("，")), highest, route
}

// FailureNames 翻译并拼接读取失败的资源名列表。
func FailureNames(failed []string) string {
	names := make([]string, len(failed))
	for i, name := range failed {
		names[i] = i18n.T(name)
	}
	return strings.Join(names, i18n.T("、"))
}

// HealthFailures 筛选出影响集群健康巡检的三类核心失败资源并生成稳定签名。
func HealthFailures(failed []string) string {
	var names []string
	for _, name := range failed {
		switch name {
		case "Pod", "节点", "事件":
			names = append(names, name)
		}
	}
	return strings.Join(names, "、")
}

// RefreshResult 汇总一次集群刷新的用户提示文案与告警级别。
func RefreshResult(failed []string, metricsFailed bool) (string, AlertLevel) {
	if metricsFailed {
		if len(failed) == 0 {
			return i18n.T("集群资源已刷新，暂时无法获取利用率"), LevelWarning
		}
		failed = append(failed, "资源利用率")
	}
	if len(failed) > 0 {
		level := LevelWarning
		if HealthFailures(failed) != "" {
			level = LevelCritical
		}
		return i18n.T("刷新失败：") + FailureNames(failed), level
	}
	return i18n.T("已刷新集群数据"), LevelInfo
}
