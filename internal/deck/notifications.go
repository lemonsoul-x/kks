package deck

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	corev1 "k8s.io/api/core/v1"

	"kks/internal/i18n"
	"kks/internal/k8s"
)

// alertLevel 表示通知与告警的严重等级（数值越大越严重）。
type alertLevel int

const (
	levelNone alertLevel = iota
	// levelInfo：常规动态与恢复（连接集群、刷新完成、异常恢复、操作提交等）。
	levelInfo
	// levelWarning：一般警告（Pod 等待/未就绪/重启偏多、K8s Warning 事件、采样或转发中断等）。
	levelWarning
	// levelCritical：严重故障（节点未就绪、Pod 崩溃/失败/镜像错误、集群或核心资源读写失败等）。
	levelCritical
)

func (l alertLevel) title() string {
	switch l {
	case levelCritical:
		return i18n.T("KKS · 严重")
	case levelWarning:
		return i18n.T("KKS · 警告")
	default:
		return "KKS"
	}
}

const (
	notifyAll      = ""
	notifyWarnings = "warnings"
	notifyCritical = "critical"
	notifyOff      = "off"
)

type notificationState struct {
	podChecked   time.Time
	deltaChecked map[[2]string]time.Time
	permission   string
	mode         string
	ctx          context.Context
	cancel       context.CancelFunc
	revision     uint64
	failed       string
	initialized  bool
}

func (a *app) notificationHint() string {
	if a.notifications.permission != "" {
		return a.notifications.permission
	}
	switch runtime.GOOS {
	case "darwin":
		return i18n.T("请使用应用包启动，首次发送时允许 macOS 通知。")
	case "windows":
		return i18n.T("通过 Windows 系统托盘发送，请检查通知和勿扰设置。")
	default:
		return i18n.T("请在系统设置中允许桌面通知。")
	}
}

func (s *notificationState) reset() {
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.revision++
}

func (a *app) setNotificationMode(mode string) {
	s := &a.notifications
	if s.mode == mode {
		return
	}
	s.reset()
	s.mode = mode
	if mode == notifyOff && a.win != nil {
		mygo.ClearNotifications()
	}
	if a.cacheFile != "" && saveSetting(a.cacheFile+".notifications", mode) != nil {
		a.notice = i18n.T("通知设置已生效，但无法保存")
	}
}

// minLevel 返回当前通知配置要求触发的最低等级；关闭时返回高于最高等级的哨兵值。
func (s *notificationState) minLevel() alertLevel {
	switch s.mode {
	case notifyOff:
		return levelCritical + 1
	case notifyCritical:
		return levelCritical
	case notifyWarnings:
		return levelWarning
	default:
		return levelInfo
	}
}

func (s *notificationState) allows(level alertLevel) bool {
	return level >= s.minLevel()
}

func (s *notificationState) modeHint() string {
	switch s.mode {
	case notifyOff:
		return i18n.T("已关闭系统通知，集群资源仍会自动同步。")
	case notifyCritical:
		return i18n.T("仅严重故障（节点未就绪、Pod 崩溃/失败/镜像错误）触发通知。")
	case notifyWarnings:
		return i18n.T("仅警告（等待/未就绪/告警事件）与严重故障触发通知。")
	default:
		return i18n.T("信息、警告与严重告警均触发通知。")
	}
}

// 系统通知可能出现在锁屏上，只传入简短摘要，原始错误留在应用内。
func (a *app) desktop(route, summary string, level alertLevel) {
	s := &a.notifications
	test := route == "/test"
	if test {
		route = "/settings"
	}
	_, mock := a.client.(*k8s.Mock)
	if a.win == nil || !test && (mock || !s.allows(level)) {
		return
	}
	if !mygo.NotificationsSupported() {
		if test {
			a.notice = a.notificationHint()
		} else if a.notice == "" {
			a.notice = summary
		}
		return
	}
	if s.cancel == nil {
		s.ctx, s.cancel = context.WithCancel(context.Background())
	}
	ctx, w := s.ctx, a.win
	n := mygo.NewNotification(mygo.NotificationOptions{
		ID: "kks" + route, Group: "KKS", Title: level.title(), Body: summary, Silent: level < levelWarning,
	})
	n.OnClick(func() {
		if ctx.Err() != nil {
			return
		}
		w.Show()
		if w.IsMinimized() {
			w.Restore()
		}
		w.Focus()
		w.Update(func() {
			defer refreshView()
			if ctx.Err() == nil && a.client != nil {
				a.openPage(route)
			}
		})
	})
	go func() {
		err := n.ShowContext(ctx)
		if ctx.Err() != nil || err == nil && !test && runtime.GOOS != "darwin" {
			return
		}
		w.Update(func() {
			defer refreshView()
			if ctx.Err() != nil {
				return
			}
			switch {
			case err == nil:
				a.checkNotificationPermission(test)
			case errors.Is(err, mygo.ErrNotificationsDenied):
				a.checkNotificationPermission(test)
				a.notice = i18n.T("请在系统设置的「通知」中允许 KKS 发送通知")
			case test:
				a.notice = i18n.T("发送失败，") + a.notificationHint()
			case a.notice == "":
				a.notice = summary
			}
		})
	}()
}

// podAlertLevel 判定单个 Pod 的告警等级：正常或已完成返回 levelNone；
// Failed、CrashLoopBackOff、ImagePullBackOff、OOMKilled 等崩溃/致命异常为严重；
// Pending、ContainerCreating、容器未就绪或频繁重启为警告。
func podAlertLevel(p corev1.Pod) alertLevel {
	return podAlertAt(p, time.Now())
}

func podAlertAt(p corev1.Pod, at time.Time) alertLevel {
	if at.IsZero() {
		at = time.Now()
	}
	if !podProblemAt(p, at) {
		return levelNone
	}
	if p.Status.Phase == corev1.PodFailed {
		return levelCritical
	}
	switch podStatusText(p) {
	case string(corev1.PodRunning), string(corev1.PodPending), string(corev1.PodUnknown),
		"ContainerCreating", "PodInitializing", "Not ready", "Unschedulable", "SchedulingGated":
		return levelWarning
	default:
		return levelCritical
	}
}

// eventAlertLevel 判定单条集群事件的告警等级：Error 或致命原因（OOMKilling、NodeNotReady）为严重，
// 普通 Warning 事件为警告，Normal 事件不产生告警。
func eventAlertLevel(e corev1.Event) alertLevel {
	if e.Type == "Error" {
		return levelCritical
	}
	switch e.Reason {
	case "OOMKilling", "NodeNotReady":
		return levelCritical
	}
	if e.Type == corev1.EventTypeWarning {
		return levelWarning
	}
	return levelNone
}

func healthChanges(old, next resources) (string, alertLevel, string) {
	return healthChangesFor(old, next, levelInfo, nil)
}

// healthChangesFor 计算两帧之间的健康变化，并只汇总达到 minLevel 的告警项；
// Pod 从警告升级为严重（如 Pending → CrashLoopBackOff）也会触发严重告警。
func healthChangesFor(old, next resources, minLevel alertLevel, checked map[[2]string]time.Time) (string, alertLevel, string) {
	pods, nodes, events, recovered := 0, 0, 0, 0
	highest := levelNone
	oldPodLevel := make(map[[2]string]alertLevel, len(old.pods))
	for _, p := range old.pods {
		if p.DeletionTimestamp != nil {
			continue
		}
		key := [2]string{p.Namespace, p.Name}
		at := checked[key]
		if at.IsZero() {
			at = old.observedAt
		}
		oldPodLevel[key] = podAlertAt(p, at)
	}
	for _, p := range next.pods {
		if p.DeletionTimestamp != nil {
			continue
		}
		was := oldPodLevel[[2]string{p.Namespace, p.Name}]
		now := podAlertAt(p, next.observedAt)
		switch {
		case now > was:
			if now >= minLevel {
				pods++
				highest = max(highest, now)
			}
		case now == levelNone && was > levelNone:
			if levelInfo >= minLevel {
				recovered++
				highest = max(highest, levelInfo)
			}
		}
	}
	unavailable := map[string]bool{}
	for _, n := range old.nodes {
		unavailable[n.Name] = !nodeReady(n)
	}
	for _, n := range next.nodes {
		if bad := !nodeReady(n); bad != unavailable[n.Name] {
			if bad {
				if levelCritical >= minLevel {
					nodes++
					highest = max(highest, levelCritical)
				}
			} else if levelInfo >= minLevel {
				recovered++
				highest = max(highest, levelInfo)
			}
		}
	}
	counts := make(map[[2]string]int32, len(old.events))
	for _, e := range old.events {
		counts[[2]string{e.Namespace, e.Name}] = e.Count
	}
	for _, e := range next.events {
		lvl := eventAlertLevel(e)
		if lvl < minLevel || lvl == levelNone {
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

func failureNames(failed []string) string {
	names := make([]string, len(failed))
	for i, name := range failed {
		names[i] = i18n.T(name)
	}
	return strings.Join(names, i18n.T("、"))
}

// 巡检只读取这三类资源，避免将其他资源未重试误判为恢复。
func healthFailures(failed []string) string {
	var names []string
	for _, name := range failed {
		switch name {
		case "Pod", "节点", "事件":
			names = append(names, name)
		}
	}
	return strings.Join(names, "、")
}

func (a *app) connected(data resources, failed []string) {
	data.observedAt = time.Now()
	a.notifications.podChecked = data.observedAt
	a.notifications.deltaChecked = nil
	a.resources = data
	defer a.updateMenu()
	if a.notifications.initialized && a.notifications.failed == healthFailures(failed) {
		return
	}
	a.notifications.initialized = true
	a.notifications.failed = healthFailures(failed)
	if len(failed) > 0 {
		a.desktop("/clusters", i18n.T("集群资源读取失败：")+failureNames(failed), levelCritical)
	} else {
		a.desktop("/clusters", i18n.T("已连接集群"), levelInfo)
	}
}

// Watch 快照只读，未变化的资源会沿用原切片。
func sameBatch[T any](old, next []T) bool {
	return len(old) == len(next) && (len(old) == 0 || &old[0] == &next[0])
}

func (a *app) updateHealth(next resources, failed []string, manual bool) {
	a.updateHealthDiff(next, failed, manual, nil)
}

func (a *app) updateHealthDiff(next resources, failed []string, manual bool, diff *podDiff) {
	next.observedAt = time.Now()
	s := &a.notifications
	podsChanged := !sameBatch(a.pods, next.pods)
	if diff != nil {
		a.invalidatePodDetails(diff.before, diff.after)
	} else if podsChanged {
		a.watchPods = podIndex{}
		a.invalidatePodDetails(a.pods, next.pods)
	}
	if a.podsLoaded && s.mode != notifyOff {
		old, current := a.resources, next
		// 不让无关事件推进 Pod 的告警基准时间，避免错过启动宽限期后的告警。
		if !s.podChecked.IsZero() {
			old.observedAt = s.podChecked
		}
		if diff != nil {
			old.pods, current.pods = diff.before, diff.after
		} else if !podsChanged {
			old.pods, current.pods = nil, nil
		}
		if sameBatch(old.nodes, next.nodes) {
			old.nodes, current.nodes = nil, nil
		}
		if sameBatch(old.events, next.events) || strings.Contains(s.failed, "事件") {
			old.events, current.events = nil, nil
		}
		if msg, level, route := healthChangesFor(old, current, s.minLevel(), s.deltaChecked); msg != "" {
			a.desktop(route, msg, level)
			if a.notice == "" {
				a.notice = msg
			}
		}
	}
	// 增量只推进本批 Pod 的检查时间。全量校准后，所有 Pod 重新共用同一基准。
	if (diff == nil && podsChanged) || s.mode == notifyOff {
		s.podChecked = next.observedAt
		s.deltaChecked = nil
	} else if diff != nil {
		for i := range diff.before {
			p := &diff.before[i]
			delete(s.deltaChecked, [2]string{p.Namespace, p.Name})
		}
		for i := range diff.after {
			p := &diff.after[i]
			// 只有在上次全量检查时尚未过宽限期的 Pod 才需要额外的时间记录。
			if !p.CreationTimestamp.Time.Add(podStartupGrace).After(s.podChecked) {
				continue
			}
			if s.deltaChecked == nil {
				s.deltaChecked = make(map[[2]string]time.Time)
			}
			s.deltaChecked[[2]string{p.Namespace, p.Name}] = next.observedAt
		}
	}
	if podsChanged || diff != nil {
		a.topology.updatePods(next, diff)
	}
	if next.deployments != a.deployments {
		a.topology.updateDeployments(next)
	}
	a.resources = next
	defer a.updateMenu()
	key := healthFailures(failed)
	if key != s.failed {
		s.failed = key
		if manual || s.mode == notifyOff {
			return
		}
		if key != "" {
			a.desktop("/clusters", i18n.T("无法读取集群资源：")+failureNames(strings.Split(key, "、")), levelCritical)
		} else {
			a.desktop("/clusters", i18n.T("集群资源读取已恢复"), levelInfo)
		}
	}
}

func (a *app) openNotificationSettings() {
	url := "x-apple.systempreferences:com.apple.preference.notifications"
	if runtime.GOOS == "windows" {
		url = "ms-settings:notifications"
	}
	if err := mygo.Shell.OpenExternal(url); err != nil {
		a.notice = i18n.T("请在系统设置中打开通知设置")
	}
}
