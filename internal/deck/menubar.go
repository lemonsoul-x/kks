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
	hidden bool
	tab    int
}

// 以 2 倍分辨率绘制，眼睛、顶面和两层之间的缝隙留空。
var menuSymbol = kit.MustIcon(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 36 36" fill="currentColor">
 <path fill-rule="evenodd" d="
 M3 12 Q3.2 8.7 6.3 7.1 L15.5 2.4 Q17.4 1.4 20 2 L30.5 4.8 Q34.4 5.8 34 10.5
 L33.5 16 Q33.4 18 31.4 19.6 L25 24.5 Q23.4 25.8 20.8 25.3 L6 22.3 Q2.1 21.5 2.5 17.4 Z
 M8 8.5 L16.9 4.5 Q17.9 4 19.5 4.4 L29.7 7.1 L23.7 11 Q22.9 11.6 21.5 11.2 Z
 M9 15.3 a1.75 1.75 0 0 1 3.5 .5 l-.5 3 a1.75 1.75 0 0 1 -3.5 -.5 Z
 M15.6 14.5 a1.75 1.75 0 0 1 3.5 .5 l-.5 3 a1.75 1.75 0 0 1 -3.5 -.5 Z"/>
 <path d="M2.6 23.3 Q3.7 24.1 5.6 24.5 L20.4 27.5 Q23.7 28.2 26.3 26.2 L33 21 Q33.4 26 30.4 28.1 L25.3 32.3 Q23.1 34.3 19.8 33.6 L6 30.7 Q1.3 29.7 2.6 23.3Z"/>
</svg>`)

func (a *app) setMenuHidden(hidden bool) {
	if a.panel.hidden == hidden {
		return
	}
	if hidden {
		a.removeMenuBar()
	} else if a.win != nil && !a.installMenuBar() {
		a.notice = i18n.T("无法显示菜单栏图标")
		return
	}
	a.panel.hidden = hidden
	if a.cacheFile != "" && service.SaveSetting(a.cacheFile+".menubar", strconv.FormatBool(!hidden)) != nil {
		a.notice = i18n.T("菜单栏设置已生效，但无法保存")
	}
}

func (a *app) removeMenuBar() {
	if w := a.panel.window; w != nil {
		a.panel.window = nil
		w.Destroy()
	}
	if t := a.panel.tray; t != nil {
		a.panel.tray = nil
		t.Destroy()
	}
}

func (a *app) installMenuBar() bool {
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
	a.panel.tray = tray
	tray.OnClick(func() {
		if w := a.panel.window; w != nil {
			w.Close()
			return
		}
		w := mygo.NewFlyout(mygo.FlyoutOptions{
			Tray: tray, Placement: mygo.PlacementBottom, Popover: true, Focusable: true,
			Width: 380, Height: 440, Content: ui.View(a.newMenuView()),
			BackgroundColor: kit.WindowBackground,
		})
		a.panel.window = w
		w.OnClosed(func() {
			if a.panel.window == w {
				a.panel.window = nil
			}
		})
	})
	return true
}

func (a *app) updateMenu() {
	if w := a.panel.window; w != nil {
		w.Invalidate()
	}
}

func (a *app) menuOpen(route string) {
	if a.win == nil {
		a.openPage(route)
		return
	}
	a.win.Update(func() {
		if w := a.panel.window; w != nil {
			w.Close()
		}
		a.win.Show()
		if a.win.IsMinimized() {
			a.win.Restore()
		}
		a.win.Focus()
		if a.mgr != nil && !a.connecting {
			a.openPage(route)
		}
	})
}

// 每个弹窗独占列表状态。mygo dev 恢复 ui.Local 时会丢失行高数据块，却保留块索引。
func (a *app) newMenuView() func(*ui.Context) {
	var lists [4]ui.ListState
	return func(c *ui.Context) { a.menuView(c, &lists) }
}

func (a *app) menuView(c *ui.Context, lists *[4]ui.ListState) {
	root := ui.Column(c).Fill().Padding(14).Gap(10)
	p, _ := kit.AnimatedPalette(root, c.Theme().Dark, &kit.DarkPal)
	kit.ApplyTheme(c, p)
	if !c.Vibrancy() {
		root.Background(p.Paper)
	}
	root.Children(func() {
		name, status, col := a.connection(p)
		connected := a.client != nil && !a.connecting
		if !connected {
			name = "KKS"
			status = i18n.T("未连接")
			col = p.Mute
		}
		if a.connecting {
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
				if a.refreshing {
					ui.Text(c, i18n.T("刷新中…")).FontSize(12).TextColor(p.Mute)
				}
				kit.IconBtn(c, p, i18n.T("刷新全部数据"), func(col ui.Color) { ui.Icon(c, kit.IconRefresh).Size(18, 18).TextColor(col) }).Disabled(a.refreshing).OnClick(func() {
					a.refresh()
					if a.win != nil {
						a.win.Invalidate()
					}
				})
			}
		})
		if !connected {
			ui.Column(c).Grow(1).Center().Gap(14).Children(func() {
				hint := i18n.T("连接集群后即可查看资源")
				if a.connecting {
					hint = i18n.T("正在加载集群资源…")
				} else if a.loadErr != "" {
					hint = i18n.T("连接失败，请检查集群配置")
				}
				ui.Text(c, hint).FontSize(13).TextColor(p.Mute)
				kit.Btn(c, p, i18n.T("前往主窗口")).OnClick(func() { a.menuOpen("/settings") })
			})
			return
		}
		tab := &a.panel.tab
		kit.SlideTabs(c, p, tab, true, "Pod", i18n.T("节点"), i18n.T("事件"), i18n.T("需关注"))
		count, row := a.menuRows(p)
		if count == 0 {
			empty := []string{i18n.T("暂无 Pod"), i18n.T("暂无节点"), i18n.T("暂无事件"), i18n.T("暂无需要关注的问题")}[*tab]
			if a.notifications.failed != "" {
				empty = i18n.T("部分资源读取失败，请刷新重试")
			}
			ui.Column(c).Grow(1).Center().Children(func() { ui.Text(c, empty).FontSize(13).TextColor(p.Mute) })
		} else {
			ui.List(c.Key(*tab), &lists[*tab], count, func(i int) {
				item := row(i)
				b := ui.ButtonBase(c).Row().Height(54).Padding(0, 8).AlignItems(ui.Center).Radius(7).Gap(8).Label(item.name)
				if b.Hovered() {
					b.Background(p.Hover)
				}
				b.OnClick(func() { a.menuOpen(item.route) }).Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
						kit.Clip(ui.Text(c, item.name).FontSize(13).FontWeight(600).TextColor(p.Ink))
						kit.Clip(ui.Text(c, item.note).FontSize(11).TextColor(p.Mute))
					})
					kit.Tag(c, p, item.status, item.col)
				})
			}).Grow(1).MinHeight(0)
		}
		ui.Box(c).Height(1).Background(p.Hair)
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			scope := i18n.T(a.overviewNamespace)
			if *tab == 1 {
				scope = i18n.T("集群节点")
			}
			caption := fmt.Sprintf(i18n.T("%s · %d 项"), scope, count)
			if a.notifications.failed != "" {
				caption = i18n.T("读取失败：") + service.FailureNames(strings.Split(a.notifications.failed, "、"))
			}
			kit.Clip(ui.Text(c, caption).Grow(1).MinWidth(0).FontSize(12).TextColor(p.Mute)).Tooltip(caption)
			kit.Btn(c, p, i18n.T("打开 KKS")).OnClick(func() { a.menuOpen("/overview") })
		})
	})
}

// 复用概览的命名空间范围，长列表只为可见行生成文案。
func (a *app) menuRows(p *kit.Palette) (int, func(int) issue) {
	switch a.panel.tab {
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
		events := a.scopedEvents()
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
		problems := a.problems(p)
		return len(problems), func(i int) issue { return problems[i] }
	}
}
