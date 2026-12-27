package deck

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"kks/internal/i18n"
	"kks/internal/k8s"
	"kks/internal/service"
)

type notificationState struct {
	permission  string
	mode        string
	ctx         context.Context
	cancel      context.CancelFunc
	revision    uint64
	failed      string
	initialized bool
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
	if mode == service.NotifyOff && a.win != nil {
		mygo.ClearNotifications()
	}
	if a.cacheFile != "" && service.SaveSetting(a.cacheFile+".notifications", mode) != nil {
		a.notice = i18n.T("通知设置已生效，但无法保存")
	}
}

func (s *notificationState) minLevel() service.AlertLevel     { return service.MinAlertLevel(s.mode) }
func (s *notificationState) allows(l service.AlertLevel) bool { return service.AllowsAlert(s.mode, l) }
func (s *notificationState) modeHint() string                 { return service.NotifyModeHint(s.mode) }

// 系统通知可能出现在锁屏上，只传入简短摘要，原始错误留在应用内。
func (a *app) desktop(route, summary string, level service.AlertLevel) {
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
		ID: "kks" + route, Group: "KKS", Title: level.Title(), Body: summary, Silent: level < service.LevelWarning,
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

func (a *app) connected(data service.Snapshot, failed []string) {
	data.ObservedAt = time.Now()
	a.Snapshot = data
	defer a.updateMenu()
	if a.notifications.initialized && a.notifications.failed == service.HealthFailures(failed) {
		return
	}
	a.notifications.initialized = true
	a.notifications.failed = service.HealthFailures(failed)
	if len(failed) > 0 {
		a.desktop("/clusters", i18n.T("集群资源读取失败：")+service.FailureNames(failed), service.LevelCritical)
	} else {
		a.desktop("/clusters", i18n.T("已连接集群"), service.LevelInfo)
	}
}

func (a *app) updateHealth(next service.Snapshot, failed []string, manual bool) {
	next.ObservedAt = time.Now()
	s := &a.notifications
	if len(a.Pods) > 0 && (len(next.Pods) == 0 || &a.Pods[0] != &next.Pods[0]) {
		a.invalidatePodDetails(next.Pods)
	}
	if a.PodsLoaded && s.mode != service.NotifyOff {
		old := a.Snapshot
		if strings.Contains(s.failed, "事件") {
			old.Events = next.Events
		}
		if msg, level, route := service.HealthChangesFor(old, next, s.minLevel()); msg != "" {
			a.desktop(route, msg, level)
			if a.notice == "" {
				a.notice = msg
			}
		}
	}
	a.Snapshot = next
	defer a.updateMenu()
	key := service.HealthFailures(failed)
	if key != s.failed {
		s.failed = key
		if manual || s.mode == service.NotifyOff {
			return
		}
		if key != "" {
			a.desktop("/clusters", i18n.T("无法读取集群资源：")+service.FailureNames(strings.Split(key, "、")), service.LevelCritical)
		} else {
			a.desktop("/clusters", i18n.T("集群资源读取已恢复"), service.LevelInfo)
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
