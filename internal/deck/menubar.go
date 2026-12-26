package deck

import (
	"bytes"
	"fmt"
	"image/png"
	"log"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"kks/internal/i18n"
)

type menuPanel struct {
	view   *windowView
	window *mygo.Window
	tray   *mygo.Tray
	hidden bool
	tab    int
}

// 以 2 倍分辨率绘制，眼睛、顶面和两层之间的缝隙留空。
var menuSymbol = mustIcon(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 36 36" fill="currentColor">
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
	if a.cacheFile != "" && saveSetting(a.cacheFile+".menubar", strconv.FormatBool(!hidden)) != nil {
		a.notice = i18n.T("菜单栏设置已生效，但无法保存")
	}
}

func (a *app) removeMenuBar() {
	if w := a.panel.window; w != nil {
		a.panel.window = nil
		a.panel.view = nil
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
		defer refreshView()
		if w := a.panel.window; w != nil {
			w.Close()
			return
		}
		w := mygo.NewFlyout(mygo.FlyoutOptions{
			Tray: tray, Placement: mygo.PlacementBottom, Popover: true, Focusable: true,
			Width: 380, Height: 440, Content: ui.View(a.newMenuView()),
			BackgroundColor: windowBackground,
		})
		a.panel.window = w
		w.OnClosed(func() {
			if a.panel.window == w {
				a.panel.window = nil
				a.panel.view = nil
			}
		})
	})
	return true
}

func (a *app) updateMenu() {
	if w := a.panel.window; w != nil {
		w.Update(refreshView)
	} else if a.panel.view != nil {
		a.panel.view.refresh()
	}
}

func (a *app) menuOpen(route string) {
	if a.win == nil {
		a.openPage(route)
		return
	}
	a.win.Update(func() {
		defer refreshView()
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

// 每个弹窗独占列表和滚动状态。
func (a *app) newMenuView() func() {
	var lists [4]listState
	return func() {
		mountView(nil, func() { a.panel.view = windows[ui.Current()]; a.panel.view.page.Get(); a.menuView(&lists) })
	}
}

func (a *app) menuView(lists *[4]listState) {
	c := ui.Current()
	root := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(14), s.Gap(10))
	p, _ := animatedPalette(c.Theme().Dark, &darkPal)

	if !c.Vibrancy().Get() {
		root.Style(s.Background(p.paper))
	}
	root.Children(func() {
		name, status, col := a.connection(p)
		connected := a.client != nil && !a.connecting
		if !connected {
			name = "KKS"
			status = i18n.T("未连接")
			col = p.mute
		}
		if a.connecting {
			status = i18n.T("连接中")
		}
		ui.Row().Style(s.Align(s.Center), s.Gap(9)).Children(func() {
			ui.Icon(menuSymbol).Style(s.Width(32), s.Height(32), s.NoShrink(true), s.TextColor(p.ink))
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
				clip(ui.Text(name).Style(s.FontSize(15), s.FontWeight(600), s.TextColor(p.ink))).Tooltip(name)
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					dot(col)
					ui.Text(status).Style(s.FontSize(11), s.TextColor(p.ink2))
				})
			})
			if connected {
				if a.refreshing {
					ui.Text(i18n.T("刷新中…")).Style(s.FontSize(12), s.TextColor(p.mute))
				}
				iconBtn(p, i18n.T("刷新全部数据"), func(col s.Color) { ui.Icon(iconRefresh).Style(s.Width(18), s.Height(18), s.TextColor(col)) }).Disabled(a.refreshing).OnClick(func() {
					defer refreshView()
					a.refresh()
					if a.win != nil {
						a.win.Update(refreshView)
					}
				})
			}
		})
		if !connected {
			ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(14)).Children(func() {
				hint := i18n.T("连接集群后即可查看资源")
				if a.connecting {
					hint = i18n.T("正在加载集群资源…")
				} else if a.loadErr != "" {
					hint = i18n.T("连接失败，请检查集群配置")
				}
				ui.Text(hint).Style(s.FontSize(13), s.TextColor(p.mute))
				btn(p, i18n.T("前往主窗口")).OnClick(func() { defer refreshView(); a.menuOpen("/settings") })
			})
			return
		}
		tab := &a.panel.tab
		slideTabs(p, tab, true, "Pod", i18n.T("节点"), i18n.T("事件"), i18n.T("需关注"))
		count, row := a.menuRows(p)
		if count == 0 {
			empty := []string{i18n.T("暂无 Pod"), i18n.T("暂无节点"), i18n.T("暂无事件"), i18n.T("暂无需要关注的问题")}[*tab]
			if a.notifications.failed != "" {
				empty = i18n.T("部分资源读取失败，请刷新重试")
			}
			ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Text(empty).Style(s.FontSize(13), s.TextColor(p.mute))
			})
		} else {
			renderList(&lists[*tab], count, func(i int) {
				item := row(i)
				b := ui.ButtonBase().Style(s.Direction(s.Horizontal), s.Height(54), s.Padding(0, 8), s.Align(s.Center), s.Radius(7), s.Gap(8)).Label(item.name)
				b.Style(s.Hover(s.Background(p.hover)))
				b.OnClick(func() { defer refreshView(); a.menuOpen(item.route) }).Children(func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
						clip(ui.Text(item.name).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(p.ink)))
						clip(ui.Text(item.note).Style(s.FontSize(11), s.TextColor(p.mute)))
					})
					tag(p, item.status, item.col)
				})
			}).Key(*tab).
				Style(s.Grow(1), s.MinHeight(0))
		}
		ui.Box().Style(s.Height(1), s.Background(p.hair))
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			scope := i18n.T(a.overviewNamespace)
			if *tab == 1 {
				scope = i18n.T("集群节点")
			}
			caption := fmt.Sprintf(i18n.T("%s · %d 项"), scope, count)
			if a.notifications.failed != "" {
				caption = i18n.T("读取失败：") + failureNames(strings.Split(a.notifications.failed, "、"))
			}
			clip(ui.Text(caption).Style(s.Grow(1), s.MinWidth(0), s.FontSize(12), s.TextColor(p.mute))).Tooltip(caption)
			btn(p, i18n.T("打开 KKS")).OnClick(func() { defer refreshView(); a.menuOpen("/overview") })
		})
	})
}

// 复用概览的命名空间范围，长列表只为可见行生成文案。
func (a *app) menuRows(p *pal) (int, func(int) issue) {
	switch a.panel.tab {
	case 0:
		var indices []int
		count := len(a.pods)
		if !a.allOverviewNamespaces() {
			for i := range a.pods {
				if a.inOverviewNamespace(a.pods[i].Namespace) {
					indices = append(indices, i)
				}
			}
			count = len(indices)
		}
		return count, func(i int) issue {
			if indices != nil {
				i = indices[i]
			}
			pod := a.pods[i]
			return issue{pod.Name, fmt.Sprintf(i18n.T("%s · 重启 %d 次"), pod.Namespace, podRestarts(pod)), podStatusText(pod), "/pod/" + pod.Namespace + "/" + pod.Name, podStatusColor(p, pod), nil}
		}
	case 1:
		return len(a.nodes), func(i int) issue {
			n := a.nodes[i]
			status := "Ready"
			if !nodeReady(n) {
				status = "NotReady"
			}
			col, _ := nodeMark(n, p)
			return issue{n.Name, nodeIP(n), status, "/nodes", col, nil}
		}
	case 2:
		events := a.scopedEvents()
		return len(events), func(i int) issue {
			ev := events[i]
			col := p.mute
			if ev.Type == "Warning" {
				col = p.warn
			} else if ev.Type == "Error" {
				col = p.signal
			}
			return issue{ev.Reason, ev.InvolvedObject.Name + " · " + ev.Message, humanAge(eventTime(*ev)), "/events", col, nil}
		}
	default:
		problems := a.problems(p)
		return len(problems), func(i int) issue { return problems[i] }
	}
}
