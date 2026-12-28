package deck

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"kks/internal/i18n"
	"kks/internal/k8s"
	"kks/internal/service"
	"kks/internal/ui/kit"
	"kks/internal/ui/pages"
)

func (a *App) detectConfigs() {
	a.detecting = true
	a.LocalConfigs = nil
	file := a.CacheFile
	load := func() []service.LocalConfig {
		return service.DiscoverWithLast(file)
	}
	if a.win == nil {
		a.LocalConfigs, a.detecting = load(), false
		return
	}
	go func() {
		configs := load()
		a.win.Update(func() { a.LocalConfigs, a.detecting = configs, false })
	}()
}

func (a *App) returnToWelcome() {
	a.SetClient(nil, nil)
	a.Mgr, a.Clusters, a.clustersLoaded = nil, nil, false
	a.Search, a.resourceSearch = "", ""
	a.Router = ui.NewRouter("/overview")
	a.Router.Animation = &kit.PageMotion
	a.StartupError = ""
	a.detectConfigs()
}

func (a *App) ConnectConfig(path string) {
	startup := a.Mgr == nil
	if err := a.OpenConfig(path); err != nil {
		a.desktop("/clusters", i18n.T("加载集群配置失败"), service.LevelCritical)
		go mygo.Dialog.Error(i18n.T("加载失败"), err.Error())
		return
	}
	if startup && a.win != nil {
		a.Connecting = true
		client := a.Client
		go func() {
			var data service.Snapshot
			failed := data.Load(client)
			a.win.Update(func() {
				a.Connecting = false
				if len(failed) == 5 {
					a.Mgr, a.Client = nil, nil
					a.Clusters, a.clustersLoaded = nil, false
					a.resetData()
					a.StartupError = "无法读取集群资源，请检查连接和权限后重试。"
					a.desktop("/clusters", i18n.T(a.StartupError), service.LevelCritical)
					return
				}
				a.saveConfigPath(path)
				a.Connected(data, failed)
				if len(failed) > 0 {
					a.Notice = i18n.T("部分集群资源无法读取，请检查连接和权限")
				}
			})
		}()
		return
	}
	a.saveConfigPath(path)
}

func (a *App) saveConfigPath(path string) {
	if err := a.RememberConfig(path); err != nil {
		a.desktop("/settings", i18n.T("无法保存配置文件位置"), service.LevelWarning)
		go mygo.Dialog.Error(i18n.T("配置已加载，但无法记住文件位置"), err.Error())
	}
}

func (a *App) RestoreConfig(dir string, err error) {
	if err != nil {
		a.StartupError = "无法访问缓存目录，本次选择仅在当前窗口有效。"
		return
	}
	a.CacheFile = filepath.Join(dir, "KKS", "kubeconfig-path")
	if raw, err := os.ReadFile(a.CacheFile + ".language"); err == nil {
		i18n.Set(string(raw))
	}
	if runtime.GOOS == "darwin" {
		raw, _ := os.ReadFile(a.CacheFile + ".menubar")
		a.Panel.Hidden = string(raw) == "false"
	}
	if raw, err := os.ReadFile(a.CacheFile + ".notifications"); err == nil {
		switch string(raw) {
		case service.NotifyOff, service.NotifyWarnings, service.NotifyCritical:
			a.Notifications.Mode = string(raw)
		}
	}
	if raw, err := os.ReadFile(a.CacheFile + ".interval"); err == nil {
		if interval, err := time.ParseDuration(string(raw)); err == nil && slices.Contains(service.SampleIntervals, interval) {
			a.SampleInterval = interval
		}
	}
	if raw, err := os.ReadFile(a.CacheFile + ".closequits"); err == nil {
		a.closeQuits = string(raw) == "true"
	}
	if raw, err := os.ReadFile(a.CacheFile + ".autoupdate"); err == nil {
		a.Update.AutoCheck = strings.TrimSpace(string(raw)) != "false"
	}
	if raw, err := os.ReadFile(a.CacheFile + ".prerelease"); err == nil {
		a.Update.IncludePrerelease = strings.TrimSpace(string(raw)) == "true"
	}
	if raw, err := os.ReadFile(a.CacheFile + ".skipped-update"); err == nil {
		a.Update.SkippedVersion = strings.TrimSpace(string(raw))
	}
	data, err := os.ReadFile(a.CacheFile)
	if os.IsNotExist(err) {
		return
	}
	if err != nil || !filepath.IsAbs(string(data)) || a.OpenConfig(string(data)) != nil {
		a.StartupError = "无法加载上次的配置，请重新选择文件。"
	}
}

func (a *App) RememberConfig(path string) error {
	if a.CacheFile == "" {
		return nil
	}
	return service.SaveSetting(a.CacheFile, path)
}

// 新配置可用后再替换当前集群，避免选错文件时丢失工作区。
func (a *App) OpenConfig(path string) error {
	mgr := k8s.NewManager(path)
	clusters, err := mgr.ListClusters()
	if err != nil {
		return err
	}
	if len(clusters) == 0 {
		return fmt.Errorf("%s", i18n.T("配置文件中没有可用的上下文"))
	}
	client, err := mgr.Load()
	if err != nil {
		return err
	}
	a.Mgr = mgr
	a.Clusters, a.clustersLoaded = clusters, true
	a.SetClient(client, nil)
	return nil
}

func (a *App) welcome(c *ui.Context, p *kit.Palette, progress float32) {
	pages.RenderWelcome(c, p, pages.WelcomeProps{
		Progress:        progress,
		LocalConfigs:    a.LocalConfigs,
		Detecting:       a.detecting,
		Connecting:      a.Connecting,
		Locked:          a.Connecting || a.Mgr != nil,
		StartupError:    a.StartupError,
		HasCacheFile:    a.CacheFile != "",
		RenderLangPick:  a.languagePicker,
		OnConnectConfig: a.ConnectConfig,
		OnChooseConfig:  a.chooseKubeconfig,
	})
}
