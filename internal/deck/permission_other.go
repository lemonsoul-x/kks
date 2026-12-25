//go:build !darwin

package deck

import "kube-deck/internal/i18n"

func (a *app) checkNotificationPermission(test bool) {
	if test {
		a.notice = i18n.T("测试通知已提交给系统")
	}
}
