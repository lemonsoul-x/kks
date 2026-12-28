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
	ModalOpen         bool
	AutoCheck         bool
	IncludePrerelease bool
	SkippedVersion    string
	HasChecked        bool
	LastResult        service.UpdateResult
	lastErr           string
	revision          uint64

	// 测试钩子：默认走真实 GitHub Releases、mygo.App.Version 与系统浏览器。
	Checker          *service.UpdateChecker
	CurrentVersionFn func() string
	OpenURLFn        func(string) error
}

func (a *App) appVersion() string {
	v := ""
	if a.Update.CurrentVersionFn != nil {
		v = a.Update.CurrentVersionFn()
	} else {
		v = mygo.App.Version()
	}
	return service.DisplayVersion(v)
}

func (a *App) updateChecker() *service.UpdateChecker {
	if a.Update.Checker != nil {
		return a.Update.Checker
	}
	return &service.UpdateChecker{
		Repo: service.DefaultUpdateRepo,
		HTTPClient: &http.Client{
			Transport: netproxy.Transport(),
			Timeout:   15 * time.Second,
		},
	}
}

func (a *App) releasesPageURL() string {
	repo := service.DefaultUpdateRepo
	if a.Update.Checker != nil && strings.TrimSpace(a.Update.Checker.Repo) != "" {
		repo = strings.TrimSpace(a.Update.Checker.Repo)
	}
	return "https://github.com/" + repo + "/releases"
}

func (a *App) openExternalURL(raw string) {
	if !service.IsSafeExternalURL(raw) {
		a.Notice = i18n.T("无效的外部链接")
		return
	}
	open := mygo.Shell.OpenExternal
	if a.Update.OpenURLFn != nil {
		open = a.Update.OpenURLFn
	}
	if err := open(raw); err != nil {
		a.Notice = i18n.T("无法打开浏览器：") + err.Error()
	}
}

// hasAvailableUpdate 判断是否存在未跳过的新版本可供提示。
func (a *App) HasAvailableUpdate() bool {
	res := a.Update.LastResult
	if !res.HasUpdate || res.Latest == nil {
		return false
	}
	return a.Update.SkippedVersion == "" || a.Update.SkippedVersion != res.Latest.TagName
}

// checkForUpdates 异步查询 GitHub Release 检查更新；manual=true 表示用户手动触发。
func (a *App) CheckForUpdates(manual bool) {
	if a.Update.checking {
		return
	}
	a.Update.checking = true
	a.Update.lastErr = ""
	a.Update.revision++
	rev := a.Update.revision
	curVer := a.appVersion()
	includePre := a.Update.IncludePrerelease
	checker := a.updateChecker()

	a.background(func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		res, err := checker.Check(ctx, curVer, includePre)
		return func() {
			if a.Update.revision != rev {
				return
			}
			a.Update.checking = false
			a.Update.HasChecked = true
			if err != nil {
				a.Update.lastErr = err.Error()
				if manual {
					a.Notice = i18n.T("检查更新失败：") + err.Error()
				}
				return
			}
			a.Update.lastErr = ""
			a.Update.LastResult = res
			if res.HasUpdate && res.Latest != nil {
				if manual {
					a.Update.ModalOpen = true
					return
				}
				if a.Update.SkippedVersion != res.Latest.TagName {
					a.desktop("/settings", fmt.Sprintf(i18n.T("发现新版本 %s"), service.DisplayVersion(res.Latest.Version)), service.LevelInfo)
				}
				return
			}
			if manual {
				a.Notice = fmt.Sprintf(i18n.T("当前已是最新版本（%s）"), service.DisplayVersion(res.CurrentVersion))
			}
		}
	})
}

func (a *App) SetAutoUpdate(on bool) {
	if a.Update.AutoCheck == on {
		return
	}
	a.Update.AutoCheck = on
	if a.CacheFile != "" && service.SaveSetting(a.CacheFile+".autoupdate", strconv.FormatBool(on)) != nil {
		a.Notice = i18n.T("更新设置已生效，但无法保存")
	}
}

func (a *App) SetIncludePrerelease(on bool) {
	if a.Update.IncludePrerelease == on {
		return
	}
	a.Update.IncludePrerelease = on
	if a.CacheFile != "" && service.SaveSetting(a.CacheFile+".prerelease", strconv.FormatBool(on)) != nil {
		a.Notice = i18n.T("更新设置已生效，但无法保存")
	}
}

func (a *App) skipLatestUpdate() {
	latest := a.Update.LastResult.Latest
	if latest == nil {
		a.Update.ModalOpen = false
		return
	}
	a.Update.SkippedVersion = latest.TagName
	a.Update.ModalOpen = false
	if a.CacheFile != "" && service.SaveSetting(a.CacheFile+".skipped-update", latest.TagName) != nil {
		a.Notice = i18n.T("已跳过此版本，但无法保存记录")
		return
	}
	a.Notice = fmt.Sprintf(i18n.T("已跳过版本 %s"), service.DisplayVersion(latest.Version))
}

func (a *App) UpdateStatusHint() (text string, isErr bool, isAvail bool) {
	cur := a.appVersion()
	if a.Update.checking {
		return fmt.Sprintf(i18n.T("当前版本 %s · 正在检查 GitHub Release…"), cur), false, false
	}
	if a.Update.lastErr != "" {
		return fmt.Sprintf(i18n.T("当前版本 %s · 检查失败：%s"), cur, a.Update.lastErr), true, false
	}
	if !a.Update.HasChecked {
		return fmt.Sprintf(i18n.T("当前版本 %s · 通过 GitHub Release 检查新版本"), cur), false, false
	}
	res := a.Update.LastResult
	if res.HasUpdate && res.Latest != nil {
		ver := service.DisplayVersion(res.Latest.Version)
		if a.Update.SkippedVersion == res.Latest.TagName {
			return fmt.Sprintf(i18n.T("当前版本 %s · 发现新版本 %s（已跳过）"), cur, ver), false, false
		}
		return fmt.Sprintf(i18n.T("当前版本 %s · 发现新版本 %s"), cur, ver), false, true
	}
	if res.Latest == nil {
		return fmt.Sprintf(i18n.T("当前版本 %s · 暂无已发布的 Release"), cur), false, false
	}
	return fmt.Sprintf(i18n.T("当前版本 %s · 已是最新版本"), cur), false, false
}

func (a *App) updateModal(c *ui.Context, p *kit.Palette) {
	st := &a.Update
	if !st.ModalOpen || st.LastResult.Latest == nil {
		return
	}
	res := st.LastResult
	latest := res.Latest
	nextVer := service.DisplayVersion(latest.Version)
	curVer := service.DisplayVersion(res.CurrentVersion)

	ui.DialogBase(c, &st.ModalOpen, func(back, panel ui.Element) {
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
			kit.Btn(c, p, i18n.T("稍后再说")).OnClick(func() { st.ModalOpen = false })
			if asset := res.RecommendedAsset; asset != nil {
				kit.Btn(c, p, i18n.T("前往 Release 页面")).OnClick(func() {
					a.openExternalURL(latest.HTMLURL)
				})
				kit.PrimaryBtn(c, p, i18n.T("下载安装包")).OnClick(func() {
					a.openExternalURL(asset.DownloadURL)
					st.ModalOpen = false
				})
			} else {
				kit.PrimaryBtn(c, p, i18n.T("前往下载")).OnClick(func() {
					a.openExternalURL(latest.HTMLURL)
					st.ModalOpen = false
				})
			}
		})
	})
}
