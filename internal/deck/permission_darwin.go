package deck

import (
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"

	"kks/internal/i18n"
	"kks/internal/service"
)

// macOS 可能接受投递请求却不展示横幅，须单独读取授权状态。
func (a *app) checkNotificationPermission(test bool) {
	if !mygo.NotificationsSupported() {
		return
	}
	center := objc.ID(objc.GetClass("UNUserNotificationCenter")).Send(objc.RegisterName("currentNotificationCenter"))
	name := mygo.App.Name()
	callback := objc.NewBlock(func(_ objc.Block, settings objc.ID) {
		status := settings.Send(objc.RegisterName("authorizationStatus"))
		alerts := settings.Send(objc.RegisterName("alertSetting"))
		style := settings.Send(objc.RegisterName("alertStyle"))
		hint := macPermissionHint(name, int(status), int(alerts), int(style))
		a.win.Update(func() {
			previous := a.notifications.permission
			a.notifications.permission = hint
			if hint != "" && (test || previous != hint && a.notifications.mode != service.NotifyOff) {
				a.notice = hint
			} else if test && hint == "" {
				a.notice = i18n.T("测试通知已提交给系统")
			}
		})
	})
	defer callback.Release()
	center.Send(objc.RegisterName("getNotificationSettingsWithCompletionHandler:"), uintptr(callback))
}

func macPermissionHint(name string, status, alerts, style int) string {
	switch status {
	case 1: // UNAuthorizationStatusDenied
		return i18n.T("请在系统设置的「通知」中允许「") + name + i18n.T("」发送通知")
	case 2, 3:
		if alerts == 1 || style == 0 {
			return i18n.T("请在系统设置的「通知」中为「") + name + i18n.T("」开启横幅")
		}
	}
	return ""
}
