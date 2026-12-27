package deck

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"k8s.io/client-go/tools/clientcmd"

	"kks/internal/i18n"
	"kks/internal/k8s"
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
		a.win.Update(func() { defer refreshView(); a.localConfigs, a.detecting = configs, false })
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
	if a.win == nil {
		if err := a.openConfig(path); err != nil {
			a.startupError = err.Error()
			return
		}
		a.saveConfigPath(path)
		return
	}
	a.loadCluster(k8s.NewManager(path), path, "")
}

func (a *app) stopConnecting() {
	if a.cancelConnect != nil {
		a.cancelConnect()
		a.cancelConnect = nil
	}
	a.connecting = false
}

// 新连接读取完成后再替换当前集群，取消或过期的结果不得覆盖后一次选择。
func (a *app) loadCluster(mgr clusterManager, path, name string) {
	a.stopConnecting()
	ctx, cancel := context.WithCancel(context.Background())
	a.cancelConnect = cancel
	a.connecting = true
	a.startupError = ""
	win := a.win
	var post func(func())
	if win != nil {
		post = win.Update
	} else {
		post = a.mainView.ctx.Post
	}
	go func() {
		clusters, err := mgr.ListClusters()
		if err == nil && len(clusters) == 0 {
			err = fmt.Errorf("%s", i18n.T("配置文件中没有可用的上下文"))
		}
		var client k8s.ClusterClient
		var data resources
		var failed []string
		if err == nil {
			client, err = mgr.Load()
		}
		if err == nil {
			failed = data.loadContext(ctx, client)
			if len(failed) == 5 {
				err = fmt.Errorf("%s", i18n.T("无法读取集群资源，请检查连接和权限后重试。"))
			}
		}
		if ctx.Err() != nil {
			if client != nil {
				client.Close()
			}
			return
		}
		post(func() {
			if ctx.Err() != nil {
				if client != nil {
					client.Close()
				}
				return
			}
			defer refreshView()
			a.stopConnecting()
			if err != nil {
				if client != nil {
					client.Close()
				}
				if a.mgr == nil || !a.podsLoaded {
					a.mgr = nil
					a.setClient(nil, nil)
					a.clusters, a.clustersLoaded = nil, false
					a.startupError = err.Error()
				} else {
					a.notice = i18n.T("切换集群失败") + " · " + err.Error()
				}
				a.desktop("/clusters", i18n.T("加载集群配置失败"), levelCritical)
				return
			}
			a.mgr = mgr
			a.clusters, a.clustersLoaded = clusters, true
			a.setClient(client, nil)
			a.connected(data, failed)
			if name != "" {
				a.notice = i18n.T("已切换到 ") + name
				a.desktop("/clusters", a.notice, levelInfo)
			}
			if path != "" {
				a.saveConfigPath(path)
			}
			if len(failed) > 0 {
				a.notice = i18n.T("部分集群资源无法读取，请检查连接和权限")
			}
		})
	}()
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

func (a *app) welcome(p *pal, progress float32) {
	c := ui.Current()
	bar := ui.Untrack(c.TitleBar().Get)
	ui.Row().Style(s.Height(max(bar.Height, 54)), s.Padding(0, 24, 0, max(bar.Left+8, 20)), s.Align(s.Center)).DragWindow().Children(func() {
		ui.Text("KKS").Style(s.FontSize(15), s.FontWeight(700), s.TextColor(p.ink))
		ui.Box().Style(s.Grow(1))
		a.languagePicker(p)
	})
	body := ui.Column().Style(s.Grow(1), s.Padding(0, 0, 54, 0), s.Align(s.Center), s.Justify(s.Center), s.Gap(18))
	show := a.mainView.configs.Get()
	body.Children(func() {
		locked := a.connecting || a.mgr != nil
		ui.Image(mascot).Style(s.Width(94), s.Height(94), s.NoShrink(true)).Label(i18n.T("集群核心"))
		ui.Column().Style(s.Align(s.Center), s.Gap(9)).Children(func() {
			ui.Text(i18n.T("连接你的集群")).Style(s.FontSize(30), s.FontWeight(700), s.TextColor(p.ink))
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
			ui.Text(hint).Style(s.FontSize(14), s.TextColor(p.ink2))
		})
		if len(a.localConfigs) > 0 {
			height := float32(min(len(a.localConfigs), 2)*68 - 8)
			a.pageScroll("welcome").Style(s.Width(440), s.Height(height*show), s.Margin(0, 0, -18*(1-show), 0), s.Opacity(show), s.Gap(8)).Children(func() {
				for i, cfg := range a.localConfigs {
					if name, ok := strings.CutPrefix(cfg.name, "上次使用 · "); ok {
						cfg.name = i18n.T("上次使用 · ") + name
					}
					delay := .18 + .14*float32(min(i, 3))
					reveal := max(0, (progress-delay)/(1-delay))
					slot := ui.Column().Key(cfg.path).Style(s.Height(60), s.NoShrink(true), s.Padding(2, 0, 0, 0))
					hover := ui.NewAnimated(0, ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.EaseOut})
					slot.OnHover(func(in bool) {
						if in && !locked {
							hover.Set(1)
						} else {
							hover.Set(0)
						}
					})
					slot.Children(func() {
						row := ui.Row().Style(s.Grow(1), s.Align(s.Center), s.Padding(0, 14), s.Gap(12), s.Background(p.card), s.Radius(10), s.BorderWidth(1), s.Dynamic(func() s.Attr {
							return s.Of(s.BorderColor(p.mute.Alpha(.4*hover.Get())), s.Shadow(s.BoxShadow{Y: 2, Blur: 4, Color: s.RGBA(0, 0, 0, .12*hover.Get())}))
						}))
						row.Style(ui.LiveOpacity(reveal), s.Y(func() float32 { return 12*(1-reveal) - 2*hover.Get() })).Children(func() {
							figContext.draw(p, 20)
							ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
								clip(ui.Text(cfg.name).Style(s.FontSize(14), s.FontWeight(600), s.TextColor(p.ink))).Tooltip(cfg.name)
								clip(ui.Text(cfg.path).Style(s.FontSize(12), s.TextColor(p.mute))).Tooltip(cfg.path)
							})
							btn(p, i18n.T("直接连接")).Disabled(locked).Label(i18n.T("直接连接 ") + cfg.name).OnClick(func() { defer refreshView(); a.connectConfig(cfg.path) })
						})
					})
				}
			})
		}
		if a.startupError != "" {
			ui.Text(i18n.T(a.startupError)).Style(s.FontSize(13), s.TextColor(p.warn))
		}
		ui.Row().Style(s.Opacity(max(0, (progress-.4)/.6)), s.Gap(12), s.Align(s.Center)).Style(s.Translate(0, 14*(1-progress))).Children(func() {
			b := ui.ButtonBase().Style(s.Padding(11, 20), s.Radius(8), s.TextColor(p.onAccent)).Label(i18n.T("选择配置文件")).Disabled(locked).OnClick(change(a.chooseKubeconfig))
			bg := p.accent
			b.Style(s.Hover(s.Background(bg.Mix(p.ink, .12))))
			b.Style(s.Background(bg), ui.Animate(&ui.Transition{Colors: true})).Children(func() {
				ui.Text(i18n.T("选择配置文件")).Style(s.FontSize(14), s.FontWeight(600))
			})
			btn(p, i18n.T("体验演示")).Style(s.Padding(11, 18)).Disabled(locked).OnClick(change(a.demo))
		})
		if a.cacheFile != "" {
			ui.Text(i18n.T("仅在本机记住文件路径，下次启动时自动加载。")).Style(s.FontSize(12), s.TextColor(p.mute))
		}
	})
}
