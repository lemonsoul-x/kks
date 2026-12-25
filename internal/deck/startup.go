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
	"k8s.io/client-go/tools/clientcmd"

	"kube-deck/internal/i18n"
	"kube-deck/internal/k8s"
)

type localConfig struct {
	name, path string
}

func configPaths() []string {
	paths := filepath.SplitList(os.Getenv("KUBECONFIG"))
	if home, err := os.UserHomeDir(); err == nil {
		paths = append(paths, filepath.Join(home, ".kube", "config"))
	}
	return append(paths, "/etc/rancher/k3s/k3s.yaml", "/etc/kubernetes/admin.conf")
}

// 发现阶段只读配置，不运行认证插件，也不向集群发送请求。
func discoverConfigs(paths []string) []localConfig {
	var configs []localConfig
	seen := make(map[string]bool)
	for _, path := range paths {
		if path == "" {
			continue
		}
		path, err := filepath.Abs(path)
		if err != nil || seen[path] {
			continue
		}
		seen[path] = true
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		raw, err := clientcmd.LoadFromFile(path)
		if err != nil || raw.CurrentContext == "" {
			continue
		}
		ctx := raw.Contexts[raw.CurrentContext]
		if ctx == nil {
			continue
		}
		cluster := raw.Clusters[ctx.Cluster]
		if cluster == nil || cluster.Server == "" {
			continue
		}
		name := "Kubernetes"
		if filepath.Base(path) == "k3s.yaml" {
			name = "K3s"
		}
		configs = append(configs, localConfig{name + " · " + raw.CurrentContext, path})
	}
	return configs
}

func (a *app) detectConfigs() {
	a.detecting = true
	a.localConfigs = nil
	file := a.cacheFile
	load := func() []localConfig {
		paths := configPaths()
		raw, err := os.ReadFile(file)
		last := string(raw)
		if err == nil && filepath.IsAbs(last) {
			last = filepath.Clean(last)
			paths = append([]string{last}, paths...)
		}
		configs := discoverConfigs(paths)
		if len(configs) > 0 && configs[0].path == last {
			configs[0].name = "上次使用 · " + configs[0].name
		}
		return configs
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
	a.router.Animation = &pageMotion
	a.startupError = ""
	a.detectConfigs()
}

func (a *app) connectConfig(path string) {
	startup := a.mgr == nil
	if err := a.openConfig(path); err != nil {
		a.desktop("/clusters", i18n.T("加载集群配置失败"), levelCritical)
		go mygo.Dialog.Error(i18n.T("加载失败"), err.Error())
		return
	}
	if startup && a.win != nil {
		a.connecting = true
		client := a.client
		go func() {
			var data resources
			failed := data.load(client)
			a.win.Update(func() {
				a.connecting = false
				if len(failed) == 5 {
					a.mgr, a.client = nil, nil
					a.clusters, a.clustersLoaded = nil, false
					a.resetData()
					a.startupError = "无法读取集群资源，请检查连接和权限后重试。"
					a.desktop("/clusters", i18n.T(a.startupError), levelCritical)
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
		a.desktop("/settings", i18n.T("无法保存配置文件位置"), levelWarning)
		go mygo.Dialog.Error(i18n.T("配置已加载，但无法记住文件位置"), err.Error())
	}
}

func (a *app) restoreConfig(dir string, err error) {
	if err != nil {
		a.startupError = "无法访问缓存目录，本次选择仅在当前窗口有效。"
		return
	}
	a.cacheFile = filepath.Join(dir, "KubeDeck", "kubeconfig-path")
	if raw, err := os.ReadFile(a.cacheFile + ".language"); err == nil {
		i18n.Set(string(raw))
	}
	if runtime.GOOS == "darwin" {
		raw, _ := os.ReadFile(a.cacheFile + ".menubar")
		a.panel.hidden = string(raw) == "false"
	}
	if raw, err := os.ReadFile(a.cacheFile + ".notifications"); err == nil {
		switch string(raw) {
		case notifyOff, notifyWarnings, notifyCritical:
			a.notifications.mode = string(raw)
		}
	}
	if raw, err := os.ReadFile(a.cacheFile + ".interval"); err == nil {
		if interval, err := time.ParseDuration(string(raw)); err == nil && slices.Contains(sampleIntervals, interval) {
			a.sampleInterval = interval
		}
	}
	if raw, err := os.ReadFile(a.cacheFile + ".closequits"); err == nil {
		a.closeQuits = string(raw) == "true"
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
	return saveSetting(a.cacheFile, path)
}

func saveSetting(file, value string) error {
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		return err
	}
	return os.WriteFile(file, []byte(value), 0600)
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

func (a *app) welcome(c *ui.Context, p *pal, progress float32) {
	bar := c.TitleBar()
	ui.Row(c).Height(max(bar.Height, 54)).Padding(0, 24, 0, max(bar.Left+8, 20)).AlignItems(ui.Center).DragWindow().Children(func() {
		ui.Text(c, "KubeDeck").FontSize(15).FontWeight(700).TextColor(p.ink)
		ui.Box(c).Grow(1)
		a.languagePicker(c, p)
	})
	body := ui.Column(c).Grow(1).Padding(0, 0, 54, 0).AlignItems(ui.Center).Justify(ui.Center).Gap(18)
	target := float32(0)
	if len(a.localConfigs) > 0 {
		target = 1
	}
	show := body.AnimateTo("发现配置", target, pageMotion)
	body.Children(func() {
		locked := a.connecting || a.mgr != nil
		ui.Image(c, mascot).Size(94, 94).Shrink(0).Label(i18n.T("集群核心"))
		ui.Column(c).AlignItems(ui.Center).Gap(9).Children(func() {
			ui.Text(c, i18n.T("连接你的集群")).FontSize(30).FontWeight(700).TextColor(p.ink)
			hint := i18n.T("选择可信的 kubeconfig 文件，查看集群资源与运行状态。")
			if len(a.localConfigs) > 0 {
				hint = i18n.T("已在本机找到以下配置，请选择你信任的连接。")
			}
			if a.detecting {
				hint = i18n.T("正在查找本机配置…")
			}
			if a.connecting {
				hint = i18n.T("正在加载集群资源…")
			}
			ui.Text(c, hint).FontSize(14).TextColor(p.ink2)
		})
		if len(a.localConfigs) > 0 {
			height := float32(min(len(a.localConfigs), 2)*68 - 8)
			ui.Scroll(c).Width(440).Height(height*show).Margin(0, 0, -18*(1-show), 0).Opacity(show).Gap(8).Children(func() {
				for i, cfg := range a.localConfigs {
					if name, ok := strings.CutPrefix(cfg.name, "上次使用 · "); ok {
						cfg.name = i18n.T("上次使用 · ") + name
					}
					delay := .18 + .14*float32(min(i, 3))
					reveal := max(0, (progress-delay)/(1-delay))
					slot := ui.Column(c.Key(cfg.path)).Height(60).Shrink(0).Padding(2, 0, 0, 0)
					var target float32
					if !locked && slot.Hovered() {
						target = 1
					}
					hover := slot.AnimateTo("悬停", target, ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.EaseOut})
					slot.Children(func() {
						row := ui.Row(c).Grow(1).AlignItems(ui.Center).Padding(0, 14).Gap(12).Background(p.card).Radius(10).
							Border(1, p.mute.Alpha(.4*hover)).Shadow(0, 2, 4, 0, ui.RGBA(0, 0, 0, .12*hover))
						row.Opacity(reveal).Translate(0, 12*(1-reveal)-2*hover).Children(func() {
							figContext.draw(c, p, 20)
							ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
								clip(ui.Text(c, cfg.name).FontSize(14).FontWeight(600).TextColor(p.ink)).Tooltip(cfg.name)
								clip(ui.Text(c, cfg.path).FontSize(12).TextColor(p.mute)).Tooltip(cfg.path)
							})
							btn(c, p, i18n.T("直接连接")).Disabled(locked).Label(i18n.T("直接连接 ") + cfg.name).OnClick(func() { a.connectConfig(cfg.path) })
						})
					})
				}
			})
		}
		if a.startupError != "" {
			ui.Text(c, i18n.T(a.startupError)).FontSize(13).TextColor(p.warn)
		}
		ui.Row(c).Opacity(max(0, (progress-.4)/.6)).Translate(0, 14*(1-progress)).Gap(12).AlignItems(ui.Center).Children(func() {
			b := ui.ButtonBase(c).Padding(11, 20).Radius(8).TextColor(p.onAccent).Label(i18n.T("选择配置文件")).Disabled(locked).OnClick(a.chooseKubeconfig)
			bg := p.accent
			if b.Hovered() {
				bg = bg.Mix(p.ink, .12)
			}
			b.Background(bg).Transition(ui.ElementTransition{Colors: true}).Children(func() {
				ui.Text(c, i18n.T("选择配置文件")).FontSize(14).FontWeight(600)
			})
			btn(c, p, i18n.T("体验演示")).Padding(11, 18).Disabled(locked).OnClick(a.demo)
		})
		if a.cacheFile != "" {
			ui.Text(c, i18n.T("仅在本机记住文件路径，下次启动时自动加载。")).FontSize(12).TextColor(p.mute)
		}
	})
}
