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

func (a *app) detectConfigs() {
	a.detecting = true
	a.localConfigs = nil
	file := a.cacheFile
	load := func() []service.LocalConfig {
		return service.DiscoverWithLast(file)
	}
	if a.win == nil {
		a.localConfigs, a.detecting = load(), false
		return
	}
	go func() {
		configs := load()
		a.win.Update(func() { a.localConfigs, a.detecting = configs, false })
	}()
}

func (a *app) returnToWelcome() {
	a.setClient(nil, nil)
	a.mgr, a.clusters, a.clustersLoaded = nil, nil, false
	a.search, a.resourceSearch = "", ""
	a.router = ui.NewRouter("/overview")
	a.router.Animation = &kit.PageMotion
	a.startupError = ""
	a.detectConfigs()
}

func (a *app) connectConfig(path string) {
	startup := a.mgr == nil
	if err := a.openConfig(path); err != nil {
		a.desktop("/clusters", i18n.T("加载集群配置失败"), service.LevelCritical)
		go mygo.Dialog.Error(i18n.T("加载失败"), err.Error())
		return
	}
	if startup && a.win != nil {
		a.connecting = true
		client := a.client
		go func() {
			var data service.Snapshot
			failed := data.Load(client)
			a.win.Update(func() {
				a.connecting = false
				if len(failed) == 5 {
					a.mgr, a.client = nil, nil
					a.clusters, a.clustersLoaded = nil, false
					a.resetData()
					a.startupError = "无法读取集群资源，请检查连接和权限后重试。"
					a.desktop("/clusters", i18n.T(a.startupError), service.LevelCritical)
					return
				}
				a.saveConfigPath(path)
				a.connected(data, failed)
				if len(failed) > 0 {
					a.notice = i18n.T("部分集群资源无法读取，请检查连接和权限")
				}
			})
		}()
		return
	}
	a.saveConfigPath(path)
}

func (a *app) saveConfigPath(path string) {
	if err := a.rememberConfig(path); err != nil {
		a.desktop("/settings", i18n.T("无法保存配置文件位置"), service.LevelWarning)
		go mygo.Dialog.Error(i18n.T("配置已加载，但无法记住文件位置"), err.Error())
	}
}

func (a *app) restoreConfig(dir string, err error) {
	if err != nil {
		a.startupError = "无法访问缓存目录，本次选择仅在当前窗口有效。"
		return
	}
	a.cacheFile = filepath.Join(dir, "KKS", "kubeconfig-path")
	if raw, err := os.ReadFile(a.cacheFile + ".language"); err == nil {
		i18n.Set(string(raw))
	}
	if runtime.GOOS == "darwin" {
		raw, _ := os.ReadFile(a.cacheFile + ".menubar")
		a.panel.hidden = string(raw) == "false"
	}
	if raw, err := os.ReadFile(a.cacheFile + ".notifications"); err == nil {
		switch string(raw) {
		case service.NotifyOff, service.NotifyWarnings, service.NotifyCritical:
			a.notifications.mode = string(raw)
		}
	}
	if raw, err := os.ReadFile(a.cacheFile + ".interval"); err == nil {
		if interval, err := time.ParseDuration(string(raw)); err == nil && slices.Contains(service.SampleIntervals, interval) {
			a.sampleInterval = interval
		}
	}
	if raw, err := os.ReadFile(a.cacheFile + ".closequits"); err == nil {
		a.closeQuits = string(raw) == "true"
	}
	if raw, err := os.ReadFile(a.cacheFile + ".autoupdate"); err == nil {
		a.update.autoCheck = strings.TrimSpace(string(raw)) != "false"
	}
	if raw, err := os.ReadFile(a.cacheFile + ".prerelease"); err == nil {
		a.update.includePrerelease = strings.TrimSpace(string(raw)) == "true"
	}
	if raw, err := os.ReadFile(a.cacheFile + ".skipped-update"); err == nil {
		a.update.skippedVersion = strings.TrimSpace(string(raw))
	}
	data, err := os.ReadFile(a.cacheFile)
	if os.IsNotExist(err) {
		return
	}
	if err != nil || !filepath.IsAbs(string(data)) || a.openConfig(string(data)) != nil {
		a.startupError = "无法加载上次的配置，请重新选择文件。"
	}
}

func (a *app) rememberConfig(path string) error {
	if a.cacheFile == "" {
		return nil
	}
	return service.SaveSetting(a.cacheFile, path)
}

// 新配置可用后再替换当前集群，避免选错文件时丢失工作区。
func (a *app) openConfig(path string) error {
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
	a.mgr = mgr
	a.clusters, a.clustersLoaded = clusters, true
	a.setClient(client, nil)
	return nil
}

func (a *app) demo() {
	a.mgr = k8s.NewMockManager()
	a.connectCurrent()
}

func (a *app) welcome(c *ui.Context, p *kit.Palette, progress float32) {
	pages.RenderWelcome(c, p, pages.WelcomeProps{
		Progress:        progress,
		LocalConfigs:    a.localConfigs,
		Detecting:       a.detecting,
		Connecting:      a.connecting,
		Locked:          a.connecting || a.mgr != nil,
		StartupError:    a.startupError,
		HasCacheFile:    a.cacheFile != "",
		RenderLangPick:  a.languagePicker,
		OnConnectConfig: a.connectConfig,
		OnChooseConfig:  a.chooseKubeconfig,
		OnDemo:          a.demo,
	})
}
