//go:build !darwin

package deck

import "kks/internal/i18n"

func (a *App) checkNotificationPermission(test bool) {
	if test {
		a.Notice = i18n.T("测试通知已提交给系统")
	}
}
