package deck

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/netproxy"
	"github.com/egoist/mygo/ui"

	"kks/internal/i18n"
	"kks/internal/service"
	"kks/internal/ui/kit"
)

type updateState struct {
	checking          bool
	modalOpen         bool
	autoCheck         bool
	includePrerelease bool
	skippedVersion    string
	hasChecked        bool
	lastResult        service.UpdateResult
	lastErr           string
	revision          uint64

	// 测试钩子：默认走真实 GitHub Releases、mygo.App.Version 与系统浏览器。
	checker          *service.UpdateChecker
	currentVersionFn func() string
	openURLFn        func(string) error
}

func (a *app) appVersion() string {
	v := ""
	if a.update.currentVersionFn != nil {
		v = a.update.currentVersionFn()
	} else {
		v = mygo.App.Version()
	}
	return service.DisplayVersion(v)
}

func (a *app) updateChecker() *service.UpdateChecker {
	if a.update.checker != nil {
		return a.update.checker
	}
	return &service.UpdateChecker{
		Repo: service.DefaultUpdateRepo,
		HTTPClient: &http.Client{
			Transport: netproxy.Transport(),
			Timeout:   15 * time.Second,
		},
	}
}

func (a *app) releasesPageURL() string {
	repo := service.DefaultUpdateRepo
	if a.update.checker != nil && strings.TrimSpace(a.update.checker.Repo) != "" {
		repo = strings.TrimSpace(a.update.checker.Repo)
	}
	return "https://github.com/" + repo + "/releases"
}

func (a *app) openExternalURL(raw string) {
	if !service.IsSafeExternalURL(raw) {
		a.notice = i18n.T("无效的外部链接")
		return
	}
	open := mygo.Shell.OpenExternal
	if a.update.openURLFn != nil {
		open = a.update.openURLFn
	}
	if err := open(raw); err != nil {
		a.notice = i18n.T("无法打开浏览器：") + err.Error()
	}
}

// hasAvailableUpdate 判断是否存在未跳过的新版本可供提示。
func (a *app) hasAvailableUpdate() bool {
	res := a.update.lastResult
	if !res.HasUpdate || res.Latest == nil {
		return false
	}
	return a.update.skippedVersion == "" || a.update.skippedVersion != res.Latest.TagName
}

// checkForUpdates 异步查询 GitHub Release 检查更新；manual=true 表示用户手动触发。
func (a *app) checkForUpdates(manual bool) {
	if a.update.checking {
		return
	}
	a.update.checking = true
	a.update.lastErr = ""
	a.update.revision++
	rev := a.update.revision
	curVer := a.appVersion()
	includePre := a.update.includePrerelease
	checker := a.updateChecker()

	a.background(func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		res, err := checker.Check(ctx, curVer, includePre)
		return func() {
			if a.update.revision != rev {
				return
			}
			a.update.checking = false
			a.update.hasChecked = true
			if err != nil {
				a.update.lastErr = err.Error()
				if manual {
					a.notice = i18n.T("检查更新失败：") + err.Error()
				}
				return
			}
			a.update.lastErr = ""
			a.update.lastResult = res
			if res.HasUpdate && res.Latest != nil {
				if manual {
					a.update.modalOpen = true
					return
				}
				if a.update.skippedVersion != res.Latest.TagName {
					a.desktop("/settings", fmt.Sprintf(i18n.T("发现新版本 %s"), service.DisplayVersion(res.Latest.Version)), service.LevelInfo)
				}
				return
			}
			if manual {
				a.notice = fmt.Sprintf(i18n.T("当前已是最新版本（%s）"), service.DisplayVersion(res.CurrentVersion))
			}
		}
	})
}

func (a *app) setAutoUpdate(on bool) {
	if a.update.autoCheck == on {
		return
	}
	a.update.autoCheck = on
	if a.cacheFile != "" && service.SaveSetting(a.cacheFile+".autoupdate", strconv.FormatBool(on)) != nil {
		a.notice = i18n.T("更新设置已生效，但无法保存")
	}
}

func (a *app) setIncludePrerelease(on bool) {
	if a.update.includePrerelease == on {
		return
	}
	a.update.includePrerelease = on
	if a.cacheFile != "" && service.SaveSetting(a.cacheFile+".prerelease", strconv.FormatBool(on)) != nil {
		a.notice = i18n.T("更新设置已生效，但无法保存")
	}
}

func (a *app) skipLatestUpdate() {
	latest := a.update.lastResult.Latest
	if latest == nil {
		a.update.modalOpen = false
		return
	}
	a.update.skippedVersion = latest.TagName
	a.update.modalOpen = false
	if a.cacheFile != "" && service.SaveSetting(a.cacheFile+".skipped-update", latest.TagName) != nil {
		a.notice = i18n.T("已跳过此版本，但无法保存记录")
		return
	}
	a.notice = fmt.Sprintf(i18n.T("已跳过版本 %s"), service.DisplayVersion(latest.Version))
}

func (a *app) updateStatusHint() (text string, isErr bool, isAvail bool) {
	cur := a.appVersion()
	if a.update.checking {
		return fmt.Sprintf(i18n.T("当前版本 %s · 正在检查 GitHub Release…"), cur), false, false
	}
	if a.update.lastErr != "" {
		return fmt.Sprintf(i18n.T("当前版本 %s · 检查失败：%s"), cur, a.update.lastErr), true, false
	}
	if !a.update.hasChecked {
		return fmt.Sprintf(i18n.T("当前版本 %s · 通过 GitHub Release 检查新版本"), cur), false, false
	}
	res := a.update.lastResult
	if res.HasUpdate && res.Latest != nil {
		ver := service.DisplayVersion(res.Latest.Version)
		if a.update.skippedVersion == res.Latest.TagName {
			return fmt.Sprintf(i18n.T("当前版本 %s · 发现新版本 %s（已跳过）"), cur, ver), false, false
		}
		return fmt.Sprintf(i18n.T("当前版本 %s · 发现新版本 %s"), cur, ver), false, true
	}
	if res.Latest == nil {
		return fmt.Sprintf(i18n.T("当前版本 %s · 暂无已发布的 Release"), cur), false, false
	}
	return fmt.Sprintf(i18n.T("当前版本 %s · 已是最新版本"), cur), false, false
}

func (a *app) updateModal(c *ui.Context, p *kit.Palette) {
	st := &a.update
	if !st.modalOpen || st.lastResult.Latest == nil {
		return
	}
	res := st.lastResult
	latest := res.Latest
	nextVer := service.DisplayVersion(latest.Version)
	curVer := service.DisplayVersion(res.CurrentVersion)

	ui.DialogBase(c, &st.modalOpen, func(back, panel ui.Element) {
		kit.StyleModalDialog(c, p, back, panel, 560)
		ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Image(c, kit.Mascot.SVG(p)).Size(36, 36).Shrink(0)
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Text(c, i18n.T("发现新版本")).FontSize(16).FontWeight(700).TextColor(p.Ink)
					kit.Tag(c, p, curVer+" → "+nextVer, p.Accent)
					if latest.Prerelease {
						kit.Tag(c, p, i18n.T("预发布"), p.Warn)
					}
				})
				meta := latest.Name
				if !latest.PublishedAt.IsZero() {
					meta += " · " + latest.PublishedAt.Local().Format("2006-01-02")
				}
				kit.Clip(ui.Text(c, meta).FontSize(12).TextColor(p.Mute))
			})
		})

		blocks := service.ParseReleaseNotes(latest.Body)
		ui.Scroll(c).MaxHeight(280).Radius(9).Background(p.Card).Border(1, p.Hair2).Padding(12, 14).Gap(6).Children(func() {
			if len(blocks) == 0 {
				ui.Text(c, i18n.T("该版本未附带更新说明，可在 GitHub Release 页面查看详情。")).FontSize(12).TextColor(p.Mute)
				return
			}
			for _, blk := range blocks {
				switch blk.Kind {
				case service.NoteHeading:
					ui.Text(c, blk.Text).FontSize(13).FontWeight(600).TextColor(p.Ink).Padding(4, 0, 1, 0)
				case service.NoteBullet:
					ui.Row(c).Gap(6).AlignItems(ui.Start).Children(func() {
						ui.Text(c, "•").FontSize(12).TextColor(p.Accent).Shrink(0)
						ui.Text(c, blk.Text).FontSize(12).LineHeight(1.5).TextColor(p.Ink2).Grow(1).MinWidth(0)
					})
				case service.NoteQuote:
					ui.Text(c, blk.Text).FontSize(11.5).LineHeight(1.45).TextColor(p.Mute).Padding(2, 8).
						BorderWidth(0, 0, 0, 2).BorderColor(p.Hair)
				default:
					ui.Text(c, blk.Text).FontSize(12).LineHeight(1.5).TextColor(p.Ink2)
				}
			}
		})

		if asset := res.RecommendedAsset; asset != nil {
			detail := asset.Name
			if sz := service.FormatByteSize(asset.Size); sz != "" {
				detail += " · " + sz
			}
			ui.Row(c).AlignItems(ui.Center).Gap(8).Padding(8, 12).Radius(8).Background(p.Card).Border(1, p.Hair2).Children(func() {
				ui.Text(c, i18n.T("当前平台安装包")).FontSize(11.5).FontWeight(600).TextColor(p.Mute).NoWrap()
				kit.Clip(ui.Text(c, detail).FontSize(12).Font(kit.CodeFont).TextColor(p.Ink).Grow(1).MinWidth(0)).Tooltip(detail)
			})
		}

		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			kit.Btn(c, p, i18n.T("跳过此版本")).OnClick(a.skipLatestUpdate)
			ui.Box(c).Grow(1)
			kit.Btn(c, p, i18n.T("稍后再说")).OnClick(func() { st.modalOpen = false })
			if asset := res.RecommendedAsset; asset != nil {
				kit.Btn(c, p, i18n.T("前往 Release 页面")).OnClick(func() {
					a.openExternalURL(latest.HTMLURL)
				})
				kit.PrimaryBtn(c, p, i18n.T("下载安装包")).OnClick(func() {
					a.openExternalURL(asset.DownloadURL)
					st.modalOpen = false
				})
			} else {
				kit.PrimaryBtn(c, p, i18n.T("前往下载")).OnClick(func() {
					a.openExternalURL(latest.HTMLURL)
					st.modalOpen = false
				})
			}
		})
	})
}
