package deck

import (
	"bytes"
	"fmt"
	"image/png"
	"log"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"kks/internal/domain"
	"kks/internal/i18n"
	"kks/internal/service"
	"kks/internal/ui/kit"
	"kks/internal/ui/pages"
)

type menuPanel struct {
	window *mygo.Window
	tray   *mygo.Tray
	Hidden bool
	Tab    int
}

// 以 2 倍分辨率绘制纯平三切面容器模板图标，三条等距负空间通道在小尺寸下仍保持清晰。
var menuSymbol = kit.MustIcon(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 36 36" fill="currentColor">
<path d="M 17.30 15.50 A 1.40 1.40 0 0 0 18.70 15.50 L 26.81 10.81 A 1.40 1.40 0 0 0 26.81 8.39 L 18.70 3.70 A 1.40 1.40 0 0 0 17.30 3.70 L 9.19 8.39 A 1.40 1.40 0 0 0 9.19 10.81 Z"/>
<path d="M 15.48 18.65 A 1.40 1.40 0 0 1 16.18 19.86 L 16.18 29.23 A 1.40 1.40 0 0 1 14.08 30.44 L 5.97 25.75 A 1.40 1.40 0 0 1 5.27 24.54 L 5.27 15.17 A 1.40 1.40 0 0 1 7.37 13.96 Z"/>
<path d="M 19.82 19.86 A 1.40 1.40 0 0 1 20.52 18.65 L 28.63 13.96 A 1.40 1.40 0 0 1 30.73 15.17 L 30.73 24.54 A 1.40 1.40 0 0 1 30.03 25.75 L 21.92 30.44 A 1.40 1.40 0 0 1 19.82 29.23 Z"/>
</svg>`)

func (a *App) setMenuHidden(hidden bool) {
	if a.Panel.Hidden == hidden {
		return
	}
	if hidden {
		a.removeMenuBar()
	} else if a.win != nil && !a.installMenuBar() {
		a.Notice = i18n.T("无法显示菜单栏图标")
		return
	}
	a.Panel.Hidden = hidden
	if a.CacheFile != "" && service.SaveSetting(a.CacheFile+".menubar", strconv.FormatBool(!hidden)) != nil {
		a.Notice = i18n.T("菜单栏设置已生效，但无法保存")
	}
}

func (a *App) removeMenuBar() {
	if w := a.Panel.window; w != nil {
		a.Panel.window = nil
		w.Destroy()
	}
	if t := a.Panel.tray; t != nil {
		a.Panel.tray = nil
		t.Destroy()
	}
}

func (a *App) installMenuBar() bool {
	// macOS 根据菜单栏背景和选中状态为模板图标着色。
	var buf bytes.Buffer
	if err := png.Encode(&buf, menuSymbol.Image(36, 36, nil)); err != nil {
		log.Printf(i18n.T("生成菜单栏图标失败：%v"), err)
		return false
	}
	tray, err := mygo.NewTray(mygo.TrayOptions{ID: "kks", ToolTip: "KKS", Icon: buf.Bytes(), IconIsTemplate: true})
	if err != nil {
		log.Printf(i18n.T("创建菜单栏失败：%v"), err)
		return false
	}
	a.Panel.tray = tray
	tray.OnClick(func() {
		if w := a.Panel.window; w != nil {
			w.Close()
			return
		}
		w := mygo.NewFlyout(mygo.FlyoutOptions{
			Tray: tray, Placement: mygo.PlacementBottom, Popover: true, Focusable: true,
			Width: 380, Height: 440, Content: ui.View(a.NewMenuView()),
		})
		a.Panel.window = w
		w.OnClosed(func() {
			if a.Panel.window == w {
				a.Panel.window = nil
			}
		})
	})
	return true
}

func (a *App) updateMenu() {
	if w := a.Panel.window; w != nil {
		w.Invalidate()
	}
}

func (a *App) menuOpen(route string) {
	if a.win == nil {
		a.OpenPage(route)
		return
	}
	a.win.Update(func() {
		if w := a.Panel.window; w != nil {
			w.Close()
		}
		a.win.Show()
		if a.win.IsMinimized() {
			a.win.Restore()
		}
		a.win.Focus()
		if a.Mgr != nil && !a.Connecting {
			a.OpenPage(route)
		}
	})
}

// 每个弹窗独占列表状态。mygo dev 恢复 ui.Local 时会丢失行高数据块，却保留块索引。
func (a *App) NewMenuView() func(*ui.Context) {
	var lists [4]ui.ListState
	return func(c *ui.Context) { a.menuView(c, &lists) }
}

func (a *App) menuView(c *ui.Context, lists *[4]ui.ListState) {
	root := ui.Column(c).Fill().Padding(14).Gap(10)
	p, darkness := kit.AnimatedPalette(root, c.Theme().Dark, &kit.DarkPal)
	kit.ApplyTheme(c, p)
	if !c.Vibrancy() {
		root.Background(p.Paper)
	} else {
		// 原生 Popover 玻璃底上适当收敛发丝线与悬停层次，保持图文锐利。
		c.Root().Background(ui.Transparent)
		tinted := *p
		tinted.Mute = p.Mute.Mix(p.Ink, .18)
		tinted.Hair = p.Ink.Alpha(.12)
		tinted.Hair2 = p.Ink.Alpha(.085)
		tinted.Hover = p.Ink.Alpha(.07)
		tinted.Card = p.Card.Alpha(.62).MixOklab(p.Sheet.Alpha(.55), darkness)
		tinted.Active = p.Active.Alpha(.84).MixOklab(p.Accent.Alpha(.20), darkness)
		p = &tinted
	}
	root.Children(func() {
		name, status, col := a.connection(p)
		connected := a.Client != nil && !a.Connecting
		if !connected {
			name = "KKS"
			status = i18n.T("未连接")
			col = p.Mute
		}
		if a.Connecting {
			status = i18n.T("连接中")
		}
		ui.Row(c).AlignItems(ui.Center).Gap(9).Children(func() {
			ui.Icon(c, menuSymbol).Size(32, 32).Shrink(0).TextColor(p.Ink)
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				kit.Clip(ui.Text(c, name).FontSize(15).FontWeight(600).TextColor(p.Ink)).Tooltip(name)
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					kit.Dot(c, col)
					ui.Text(c, status).FontSize(11).TextColor(p.Ink2)
				})
			})
			if connected {
				refreshTip := i18n.T("刷新全部数据")
				if a.Refreshing {
					refreshTip = i18n.T("刷新中…")
				}
				refreshBtn := ui.ButtonBase(c).Size(32, 32).Shrink(0).Radius(8).Label(i18n.T("刷新全部数据")).Tooltip(refreshTip).
					Disabled(a.Refreshing).OnClick(func() {
					a.Refresh()
					if a.win != nil {
						a.win.Invalidate()
					}
				})
				btnCol := p.Mute
				switch {
				case refreshBtn.Pressed():
					refreshBtn.Background(p.Hair)
					btnCol = p.Ink
				case refreshBtn.Hovered():
					refreshBtn.Background(p.Hover)
					btnCol = p.Ink
				}
				refreshBtn.Children(func() {
					m := kit.RefreshIcon(c, p, refreshBtn, 18, btnCol, a.refreshState())
					if m.Active {
						refreshBtn.Background(p.Accent.Alpha(.12))
					} else if m.Pulse > 0 {
						glow := p.Accent
						if m.Failed {
							glow = p.Signal
						}
						refreshBtn.Background(glow.Alpha(.14 * m.Pulse))
					}
				})
			}
		})
		if !connected {
			ui.Column(c).Grow(1).Center().Gap(14).Children(func() {
				hint := i18n.T("连接集群后即可查看资源")
				if a.Connecting {
					hint = i18n.T("正在加载集群资源…")
				} else if a.loadErr != "" {
					hint = i18n.T("连接失败，请检查集群配置")
				}
				ui.Text(c, hint).FontSize(13).TextColor(p.Mute)
				kit.Btn(c, p, i18n.T("前往主窗口")).OnClick(func() { a.menuOpen("/settings") })
			})
			return
		}
		tab := &a.Panel.Tab
		kit.SlideTabs(c, p, tab, true, "Pod", i18n.T("节点"), i18n.T("事件"), i18n.T("需关注"))
		count, row := a.MenuRows(p)
		if count == 0 {
			empty := []string{i18n.T("暂无 Pod"), i18n.T("暂无节点"), i18n.T("暂无事件"), i18n.T("暂无需要关注的问题")}[*tab]
			if a.Notifications.Failed != "" {
				empty = i18n.T("部分资源读取失败，请刷新重试")
			}
			ui.Column(c).Grow(1).Center().Children(func() { ui.Text(c, empty).FontSize(13).TextColor(p.Mute) })
		} else {
			ui.List(c.Key(*tab), &lists[*tab], count, func(i int) {
				item := row(i)
				b := ui.ButtonBase(c).Row().Height(54).Padding(0, 8).AlignItems(ui.Center).Radius(7).Gap(8).Label(item.Name)
				if b.Hovered() {
					b.Background(p.Hover)
				}
				b.OnClick(func() { a.menuOpen(item.route) }).Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
						kit.Clip(ui.Text(c, item.Name).FontSize(13).FontWeight(600).TextColor(p.Ink))
						kit.Clip(ui.Text(c, item.Note).FontSize(11).TextColor(p.Mute))
					})
					kit.Tag(c, p, item.status, item.col)
				})
			}).Grow(1).MinHeight(0)
		}
		ui.Box(c).Height(1).Background(p.Hair)
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			scope := i18n.T(a.OverviewNamespace)
			if *tab == 1 {
				scope = i18n.T("集群节点")
			}
			caption := fmt.Sprintf(i18n.T("%s · %d 项"), scope, count)
			if a.Notifications.Failed != "" {
				caption = i18n.T("读取失败：") + service.FailureNames(strings.Split(a.Notifications.Failed, "、"))
			}
			kit.Clip(ui.Text(c, caption).Grow(1).MinWidth(0).FontSize(12).TextColor(p.Mute)).Tooltip(caption)
			kit.Btn(c, p, i18n.T("打开 KKS")).OnClick(func() { a.menuOpen("/overview") })
		})
	})
}

// 复用概览的命名空间范围，长列表只为可见行生成文案。
func (a *App) MenuRows(p *kit.Palette) (int, func(int) issue) {
	switch a.Panel.Tab {
	case 0:
		var indices []int
		count := len(a.Pods)
		if !a.allOverviewNamespaces() {
			for i := range a.Pods {
				if a.inOverviewNamespace(a.Pods[i].Namespace) {
					indices = append(indices, i)
				}
			}
			count = len(indices)
		}
		return count, func(i int) issue {
			if indices != nil {
				i = indices[i]
			}
			pod := a.Pods[i]
			return issue{pod.Name, fmt.Sprintf(i18n.T("%s · 重启 %d 次"), pod.Namespace, domain.PodRestarts(pod)), domain.PodStatusText(pod), "/pod/" + pod.Namespace + "/" + pod.Name, pages.PodStatusColor(p, pod), nil}
		}
	case 1:
		return len(a.Nodes), func(i int) issue {
			n := a.Nodes[i]
			status := "Ready"
			if !domain.NodeReady(n) {
				status = "NotReady"
			}
			col, _ := pages.NodeMark(n, p)
			return issue{n.Name, domain.NodeIP(n), status, "/nodes", col, nil}
		}
	case 2:
		events := a.ScopedEvents()
		return len(events), func(i int) issue {
			ev := events[i]
			col := p.Mute
			if ev.Type == "Warning" {
				col = p.Warn
			} else if ev.Type == "Error" {
				col = p.Signal
			}
			return issue{ev.Reason, ev.InvolvedObject.Name + " · " + ev.Message, kit.HumanAge(domain.EventTime(*ev)), "/events", col, nil}
		}
	default:
		problems := a.Problems(p)
		return len(problems), func(i int) issue { return problems[i] }
	}
}
