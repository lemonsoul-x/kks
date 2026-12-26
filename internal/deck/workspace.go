package deck

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/glass"
	myterminal "github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"kks/internal/i18n"
)

var iconRefresh = mustIcon(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M21 4v6h-6M3 20v-6h6M4 9a8.5 8.5 0 0 1 14-3l3 4M20 15a8.5 8.5 0 0 1-14 3l-3-4"/></svg>`)

func windowMaterial() mygo.Vibrancy {
	switch runtime.GOOS {
	case "darwin":
		return mygo.VibrancyGlass
	case "windows":
		return mygo.VibrancyMica
	default:
		return mygo.VibrancyNone
	}
}

func workspaceMaterial() mygo.Vibrancy {
	c := ui.Current()
	prefs := c.Preferences()
	if !c.Vibrancy().Get() || prefs.ReduceTransparency || prefs.HighContrast {
		return mygo.VibrancyNone
	}
	return windowMaterial()
}

func (a *app) toggleSidebar() {
	a.sidebarCollapsed = !a.sidebarCollapsed
	a.mainView.chrome.Update(func(s *chromeState) { s.Collapsed = a.sidebarCollapsed })
}

func (a *app) titleBar(p *pal, dark bool, problems int) {
	c := ui.Current()
	bar := ui.Untrack(c.TitleBar().Get)
	shortcut := "Ctrl+K"
	if runtime.GOOS == "darwin" {
		shortcut = "⌘ K"
	}

	ui.Row().Style(style.Height(max(bar.Height, 54)), style.NoShrink(true), style.Padding(0, max(bar.Right, 20), 0, max(bar.Left+8, 20)), style.Gap(10), style.Align(style.Center)).DragWindow().Children(func() {
		collapsed := a.mainView.chrome.Field(func(s *chromeState) *bool { return &s.Collapsed })
		toggleTip := func() string {
			if collapsed.Get() {
				return i18n.T("展开侧边栏")
			}
			return i18n.T("收起侧边栏")
		}
		iconBtn(p, toggleTip, func(col style.Color) {
			ui.Icon(iconSidebar).Style(style.Width(18), style.Height(18), style.TextColor(col))
		}).OnClick(a.toggleSidebar)
		ui.Text("KKS").Style(style.FontSize(15), style.FontWeight(700), style.TextColor(p.ink), style.NoWrap(true))
		ui.Box().Style(style.Grow(1))
		// 保留入口的布局位置，收回时等浮层文字淡出再显示提示。
		slot := ui.Box().Style(style.Width(290), style.Height(filterHeight), style.NoShrink(true))
		slot.Children(func() {
			wasOpen := viewLocal("搜索提示", func() bool { return false })
			if a.palette.open {
				*wasOpen = true
				return
			}
			opacity := ui.NewAnimated(1, ui.Animation{Delay: 115 * time.Millisecond, Duration: 135 * time.Millisecond})
			if *wasOpen {
				*wasOpen = false
				opacity.Jump(0)
				opacity.Set(1)
			}
			ui.ButtonBase().Style(searchTransition(280*time.Millisecond)).Label(i18n.T("搜索资源")).OnClick(a.showSearch).Style(style.Width(style.Fill), style.Height(style.Fill), style.Overflow(style.Clip), style.Radius(11), style.Background(p.card), style.BorderWidth(1), style.BorderColor(p.hair2), style.Align(style.Center)).Children(func() {
				ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(0, 12), style.Gap(10), style.Align(style.Center), style.Opacity(opacity.Get)).Children(func() {
					figSearch.draw(p, 17)
					text, col := a.resourceSearch, p.ink
					if text == "" {
						text, col = i18n.T("搜索资源、命名空间或页面"), p.mute
					}
					ui.Text(text).Style(style.FontSize(12), style.TextColor(col), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
					ui.Text(shortcut).Style(style.FontSize(11), style.TextColor(p.mute), style.NoWrap(true))
				})
			})
		})
		if a.refreshing {
			ui.Text(i18n.T("刷新中…")).Style(style.FontSize(12), style.TextColor(p.mute))
		}
		iconBtn(p, i18n.T("刷新全部数据"), func(col style.Color) {
			ui.Icon(iconRefresh).Style(style.Width(19), style.Height(19), style.TextColor(col))
		}).Disabled(a.refreshing || a.client == nil).OnClick(change(a.refresh))
		bellTip, bellRoute := i18n.T("集群事件"), "/events"
		if problems > 0 {
			bellTip, bellRoute = fmt.Sprintf(i18n.T("需要关注 · %d 个问题"), problems), "/attention"
		}
		iconBtn(p, bellTip, func(style.Color) {
			ui.Box().Style(style.Width(20), style.Height(20), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				figBell.draw(p, 20)
				if problems > 0 {
					ui.Box().Style(style.Position(style.Absolute), style.Top(-1), style.Right(-1), style.Width(7), style.Height(7), style.Radius(4), style.Background(p.signal), style.BorderWidth(1.5), style.BorderColor(p.paper))
				}
			})
		}).OnClick(func() { defer refreshView(); a.openPage(bellRoute) })
		tip := i18n.T("切换到深色")
		if dark {
			tip = i18n.T("切换到浅色")
		}
		iconBtn(p, tip, func(col style.Color) {
			if dark {
				ui.Icon(iconSun).Style(style.Width(20), style.Height(20), style.TextColor(col))
			} else {
				figMoon.draw(p, 20)
			}
		}).OnClick(func() { defer refreshView(); a.setDark(!dark) })
	})
}

func (a *app) setDark(dark bool) { a.setAppearance(&dark) }

func windowAppearance(dark *bool) mygo.ThemeSource {
	if dark == nil {
		return mygo.ThemeSystem
	}
	if *dark {
		return mygo.ThemeDark
	}
	return mygo.ThemeLight
}

func (a *app) setAppearance(dark *bool) {
	a.darkOverride = dark
	if a.win == nil {
		return
	}
	// 同步原生窗口按钮和系统材质，避免手动切换后 Mica 仍跟随桌面主题。
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		mygo.Theme.SetSource(windowAppearance(dark))
	}
}

func (a *app) openPage(route string) {
	if a.router.Path() != route {
		a.router.Push(route)
	}
}

type navItem struct {
	label, route string
	icon         themeIcon
}

var navGroups = []struct {
	title string
	items []navItem
}{
	{"工作区", []navItem{
		{"概览", "/overview", figOverview},
		{"资源地图", "/map", figMap},
		{"集群", "/clusters", figContext},
		{"节点", "/nodes", figNode},
		{"命名空间", "/namespaces", figNamespace},
	}},
	{"资源", []navItem{
		{"Pod", "/pods", figPod},
		{"部署", "/deployments", figDeployment},
		{"网络", "/network", figNetwork},
		{"存储", "/storage", figStorage},
		{"配置", "/config", figConfiguration},
		{"访问控制", "/access", figAccess},
		{"集群事件", "/events", figEvent},
	}},
	{"扩展", []navItem{
		{"Helm", "/helm", figNamespace},
		{"自定义资源", "/custom", figPod},
	}},
	{"工具", []navItem{
		{"终端", "/terminal", figTerminal},
		{"端口转发", "/forward", figPortForward},
		{"设置", "/settings", figSidebarSettings},
	}},
}

func (a *app) sidebar(p *pal) {
	// 展开度 0=收起 1=展开：宽度、发丝线宽度与文字透明度都跟随这一个动画值。
	// 两态共用同一棵树，图标与集群徽标位置在动画全程严格不动，收起时文字被滚动区裁掉。
	s := a.pageScroll("sidebar").Style(style.NoShrink(true), style.Padding(12, 12, 14, 12), style.Gap(13))
	open := a.mainView.side
	s.Style(style.Width(func() float32 { return 62 + 143*open.Get() }))
	s.Children(func() {
		collapsed := a.mainView.chrome.Field(func(s *chromeState) *bool { return &s.Collapsed })
		ui.Dynamic(func() { collapsed.Get(); a.clusterPill(p, open) })
		theme := deckTheme(p)
		theme.TooltipDelay = -1
		for i, group := range navGroups {
			if i > 0 {
				// 发丝线随展开度从 24pt 居中加宽到与内容同宽；收起态与展开态都保留分组分隔。
				ui.Box().Style(style.Height(1), style.Width(func() float32 { return 24 + 157*open.Get() }), style.AlignSelf(style.Center), style.Background(p.hair))
			}
			groupBox := ui.Themed(theme).Style(style.Background(style.Transparent), style.Gap(2))
			groupBox.Children(func() {
				if group.title != "" {
					ui.Show(func() bool { return open.Get() > 0 }, func() {
						// 标题槽和相邻间距一起收起，避免移除标题时分组跳动。
						const titleHeight = 16.5
						ui.Column().Style(style.NoShrink(true), style.Overflow(style.ClipY), style.Dynamic(func() style.Attr {
							v := open.Get()
							return style.Of(style.Height(v*titleHeight), style.Margin(0, 0, -2*(1-v), 0))
						})).Children(func() {
							ui.Text(i18n.T(group.title)).Style(style.FontSize(10), style.FontWeight(600), style.LetterSpacing(.8), style.TextColor(p.mute), style.Opacity(open.Get), style.Padding(0, 10, 2, 10), style.NoShrink(true))
						})
					})
				}
				for _, item := range group.items {
					a.navButton(p, item, groupBox, open)
				}
			})
		}
	})
}

func sidebarTip(p *pal, b ui.Element, label func() string) {
	// 仅让收起态图标立即显示提示，保留其他控件的默认延迟。
	b.TooltipPlacement(ui.Placement{Side: ui.SideRight, Offset: 12})
	ui.TooltipBase(b, label, func(tip ui.Element) {
		tip.Style(style.MarginStart(12), style.Padding(5, 9), style.Radius(6), style.Background(p.sheet), style.Shadow(style.BoxShadow{X: 0, Y: 2, Blur: 8, Spread: 0, Color: style.RGBA(0, 0, 0, .2)})).
			Children(func() {
				ui.Text(label).Style(style.FontSize(12), style.TextColor(p.ink), style.NoWrap(true))
			})
	})
}

func (a *app) navButton(p *pal, item navItem, group ui.Element, open *ui.Animated) {
	weight := 500
	bg := p.active.Alpha(0)
	selected := false
	b := ui.ButtonBase().Key(item.label).Style(style.Direction(style.Horizontal), style.Height(32), style.Radius(7), style.Align(style.Center), style.Padding(0, 10), style.Gap(10), style.Justify(style.Start)).Label(i18n.T(item.label)).Disabled(item.route == "")

	sidebarTip(p, b, func() string {
		if open.Get() == 0 {
			return i18n.T(item.label)
		}
		return ""
	})
	switch {
	case pageOf(ui.Untrack(a.router.Path)) == strings.TrimPrefix(item.route, "/"):
		selected, weight = true, 600
		// 选中背景跨组滑动时始终在其他导航文字下方。
		group.Style(style.ZIndex(-1))
		b.Style(style.ZIndex(-1))
	default:
		b.Style(style.Hover(style.Background(p.hover)))
	}
	highlight := tabHighlight(item.route, selected, p)
	b.Style(style.Background(bg))

	b.OnClick(func() { defer refreshView(); a.openPage(item.route) }).Children(func() {
		if selected {
			ui.Dynamic(func() {
				background := ui.Box().Style(style.Position(style.Absolute), style.ZIndex(-1), style.Top(0), style.Bottom(0), style.Left(0), style.Right(0), style.Radius(7), style.Background(p.active)).IgnoreInput(true)
				// 收放时按钮随布局移动，额外的位置过渡会让底色追在按钮后面。
				if open.Settled() {
					type navSelection struct{}
					background.Style(ui.Animate(&ui.Transition{Animation: pageMotion, Match: navSelection{}, Position: true}))
				}
			})
		}
		ui.Icon(item.icon.svg(p)).Style(style.Width(18), style.Height(18), style.NoShrink(true), style.TextColor(highlight))
		ui.Show(func() bool { return open.Get() > 0 }, func() {
			// 标签随展开度淡入淡出；收起时超出滚动区被裁掉，图标位置不变。
			ui.Text(i18n.T(item.label)).Style(style.FontSize(13), style.FontWeight(style.Weight(weight)), style.TextColor(highlight), style.NoWrap(true), style.Opacity(open.Get))
			if item.route == "/forward" && len(a.forwards.sessions) > 0 {
				ui.Box().Style(style.Grow(1))
				ui.Text(fmt.Sprint(len(a.forwards.sessions))).Style(style.FontSize(11), style.FontWeight(600), style.FontFeatures("tnum"), style.TextColor(p.accent), style.Opacity(open.Get))
			}
		})
	})
}

func (a *app) connection(p *pal) (name, status string, col style.Color) {
	if a.client != nil {
		return a.client.Config().Name, i18n.T("已连接"), p.good
	}
	return i18n.T("集群"), i18n.T("未连接"), p.signal
}

func (a *app) statusBar(p *pal) {
	name, status, col := a.connection(p)
	ui.Row().Style(style.Height(32), style.NoShrink(true), style.Padding(0, 20, 0, 20), style.Gap(14), style.Align(style.Center), style.BorderColor(p.hair2), style.BorderWidth(1, 0, 0, 0)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Grow(1), style.MinWidth(0)).Children(func() {
			dot(col)
			ui.Text(name+" · "+status).Style(style.FontSize(11), style.TextColor(p.mute), style.SingleLine(true)).Tooltip(a.loadErr)
			if a.demoMetrics() {
				demo := ui.ButtonBase().Style(style.Direction(style.Horizontal), style.Padding(2, 7), style.Radius(5), style.Background(p.card.Mix(p.warn, .14))).
					Tooltip(i18n.T("当前使用演示数据，点击加载 kubeconfig")).OnClick(change(a.chooseKubeconfig))
				demo.Style(style.Hover(style.Background(p.card.Mix(p.warn, .24))))
				demo.Children(func() {
					ui.Text(i18n.T("演示模式")).Style(style.FontSize(10.5), style.FontWeight(500), style.TextColor(p.warn), style.NoWrap(true))
				})
			}
		})
		b := ui.ButtonBase().Style(style.Direction(style.Horizontal), style.Gap(6), style.Padding(4, 6), style.Radius(5), style.Align(style.Center)).Label(i18n.T("终端"))
		b.Style(style.Hover(style.Background(p.hover)))
		b.OnClick(func() { defer refreshView(); a.openPage("/terminal") }).Children(func() {
			figStatusTerminal.draw(p, 14)
			ui.Text(i18n.T("终端")).Style(style.FontSize(11), style.TextColor(p.mute))
		})
		forward := ui.ButtonBase().Style(style.Direction(style.Horizontal), style.Gap(6), style.Padding(4, 6), style.Radius(5), style.Align(style.Center)).Label(i18n.T("端口转发"))
		forward.Style(style.Hover(style.Background(p.hover)))
		forward.OnClick(func() { defer refreshView(); a.openPage("/forward") }).Children(func() {
			ui.Icon(iconPortForward).Style(style.Width(14), style.Height(14), style.NoShrink(true), style.TextColor(p.mute))
			ui.Text(i18n.T("端口转发")).Style(style.FontSize(11), style.TextColor(p.ink2))
			if n := len(a.forwards.sessions); n > 0 {
				ui.Text(fmt.Sprint(n)).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(p.accent))
			}
		})
	})
}

func (a *app) startLocalTerminal() {
	if a.localTerminal != nil {
		return
	}
	t, err := myterminal.New(myterminal.Options{
		ShellIntegration: true,
		CopyOnSelect:     myterminal.CopyOnSelectClipboard,
		Scrollback:       10 << 20,
	})
	if err != nil {
		a.terminalErr = err.Error()
		return
	}
	a.terminalErr = ""
	a.localTerminal = t
}

func (a *app) restartLocalTerminal() {
	if a.localTerminal != nil {
		a.localTerminal.Close()
		a.localTerminal = nil
	}
	a.terminalErr = ""
	a.startLocalTerminal()
}

func terminalTheme(p *pal) *myterminal.Theme {
	palette := [16]style.Color{
		p.ink, p.signal, p.good, p.warn, p.blue, style.Hex("#a98cff"), style.Hex("#4cc9d8"), p.ink2,
		p.mute, p.signal.Mix(p.card, .15), p.good.Mix(p.card, .15), p.warn.Mix(p.card, .15),
		p.blue.Mix(p.card, .15), style.Hex("#c4a9ff"), style.Hex("#7be5f0"), p.ink,
	}
	return &myterminal.Theme{
		Foreground:         p.ink2,
		Background:         p.card,
		Cursor:             p.accent,
		CursorText:         p.onAccent,
		Selection:          p.accent.Alpha(.32),
		SelectionText:      p.ink,
		Search:             p.warn.Alpha(.35),
		SearchText:         p.ink,
		SearchSelected:     p.accent,
		SearchSelectedText: p.onAccent,
		Palette:            palette,
	}
}

func (a *app) terminalPage(p *pal) {
	if a.localTerminal == nil && a.terminalErr == "" {
		a.startLocalTerminal()
	}
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		pageHead(p, i18n.T("工具"), i18n.T("终端"), i18n.T("在 KKS 内运行本地 shell"), func() {
			btn(p, i18n.T("重启终端")).OnClick(change(a.restartLocalTerminal))
		})
		if a.terminalErr != "" {
			ui.Column().Style(style.Margin(20), style.Padding(18), style.Gap(12), style.Radius(11), style.Background(p.card), style.Align(style.Start)).Children(func() {
				ui.Text(i18n.T("无法启动终端")).Style(style.FontSize(14), style.FontWeight(600), style.TextColor(p.signal))
				ui.Text(a.terminalErr).Style(style.FontSize(12), style.TextColor(p.ink2), style.Width(style.Fill), style.MaxLines(4), style.Ellipsis("…")).Tooltip(a.terminalErr)
				btn(p, i18n.T("重试")).OnClick(change(a.restartLocalTerminal))
			})
			return
		}
		if a.localTerminal != nil {
			theme := terminalTheme(p)
			a.localTerminal.SetTheme(theme, theme)
			// 终端自绘的背景是方角（Draw 回调不受自身 Clip 约束），
			// 必须套一层圆角裁剪的卡片容器才能裁出 11pt 圆角。
			// Padding(5) 让终端内容与卡片边缘保持 5pt 间距。
			ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Margin(0, 20, 12, 20), style.Padding(5), style.Radius(11), style.Background(p.card), style.Overflow(style.Clip)).Children(func() {
				myterminal.View(a.localTerminal).Style(style.Grow(1), style.MinHeight(0))
			})
		}
	})
}

var clusterCols = []column{
	{w: tableMarkW},
	{title: "名称", grow: 2, min: 170},
	{title: "服务器地址", grow: 3, min: 220},
	{title: "状态", w: 100},
}

func (a *app) clusterList(p *pal) {
	a.clusterState.Key = func(i int) any { return a.clusters[i].Name }
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		pageHead(p, i18n.T("工作区"), i18n.T("集群"), fmt.Sprintf(i18n.T("%d 个"), len(a.clusters)), func() {
			btn(p, i18n.T("选择 kubeconfig…")).OnClick(change(a.chooseKubeconfig))
		})
		table(p, &a.clusterState, clusterCols, len(a.clusters), func(i int) {
			cl := a.clusters[i]
			tableRow(p).OnClick(func() { defer refreshView(); a.switchCluster(cl.Name) }).Children(func() {
				figContext.draw(p, tableMarkW)
				tableCell(clusterCols, 1, cl.Name, p.ink).Style(style.FontWeight(600))
				tableCell(clusterCols, 2, orDash(cl.Server), p.ink2)
				if a.client != nil && a.client.Config().Name == cl.Name {
					tableBadge(p, clusterCols, 3, i18n.T("当前集群"), p.good)
				} else {
					tableCell(clusterCols, 3, "—", p.mute)
				}
			})
		}, i18n.T("暂无集群"))
	})
}

func (a *app) settings(p *pal) {
	useGlass := workspaceMaterial() == mygo.VibrancyGlass
	card := p.card
	if useGlass {
		// 只在分组上绘制玻璃，控件用半透明底色保留层次。
		controls := *p
		controls.card = p.card.Alpha(.56)
		controls.paper2 = p.ink.Alpha(.055)
		controls.hair = p.ink.Alpha(.12)
		controls.hover = p.ink.Alpha(.07)
		controls.active = p.active.Alpha(.9)
		p = &controls
	}
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		pageHead(p, i18n.T("工具"), i18n.T("设置"), "", func() { a.languagePicker(p) })
		// settingChoice 用柔和轨道 + 青柠淡底选中态，与侧边栏和详情页页签保持同一克制调性。
		settingChoice := func(items func()) {
			ui.Row().Style(style.Padding(3), style.Gap(2), style.Radius(8), style.Background(p.paper2), style.BorderWidth(1), style.BorderColor(p.hair2), style.Align(style.Center)).Children(items)
		}
		option := func(label string, selected bool, action func()) {
			b := ui.ButtonBase().Style(style.Padding(5, 11), style.Radius(6)).Label(label).OnClick(change(action))
			col, weight := p.ink2, 500
			if selected {
				b.Style(style.Background(p.active))
				col, weight = p.accent, 600
			} else {
				b.Style(style.Hover(style.Background(p.hover), style.TextColor(p.ink)))
			}
			b.Children(func() {
				ui.Text(label).Style(style.FontSize(12), style.FontWeight(style.Weight(weight)), style.TextColor(col), style.NoWrap(true))
			})
		}
		group := func(title string, icon themeIcon, body func()) {
			ui.Column().Style(style.Gap(9), style.NoShrink(true)).Children(func() {
				ui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
					icon.draw(p, 17)
					ui.Text(title).Style(style.FontSize(14), style.FontWeight(600), style.TextColor(p.ink2))
				})
				panel := ui.Column().Style(style.Radius(11), style.Padding(0, 20))
				if !useGlass {
					panel.Style(style.Background(card), style.BorderWidth(1), style.BorderColor(p.hair2)).Children(body)
					return
				}
				panel.Style(style.Overflow(style.Clip)).Children(func() {
					// 玻璃材质自带明暗边缘，把这圈边缘裁在卡片圆角之外。
					const bleed = 16
					// 绝对定位元素默认盖在普通内容上方，玻璃必须先于正文绘制。
					ui.Box().Style(style.Position(style.Absolute), style.ZIndex(-1), style.Left(-bleed), style.Right(-bleed), style.Top(-bleed), style.Bottom(-bleed), style.Radius(11+bleed)).IgnoreInput(true).
						Material(glass.Glass{Tint: card.Alpha(.68)})
					body()
				})
			})
		}
		setting := func(title, hint string, controls func()) {
			ui.Row().Style(style.Gap(16), style.Align(style.Center), style.Padding(15, 0)).Children(func() {
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(5)).Children(func() {
					ui.Text(title).Style(style.FontSize(14), style.FontWeight(600), style.TextColor(p.ink))
					ui.Text(hint).Style(style.FontSize(12), style.TextColor(p.mute))
				})
				ui.Row().Style(style.NoShrink(true), style.Gap(8)).Children(controls)
			})
		}
		a.pageScroll("settings").Style(style.Grow(1), style.MinHeight(0), style.Padding(4, 20, 20, 20), style.Gap(22)).Children(func() {
			group(i18n.T("界面与监控"), figSettings, func() {
				setting(i18n.T("外观"), i18n.T("选择应用的深浅色模式。"), func() {
					override := a.darkOverride
					settingChoice(func() {
						option(i18n.T("跟随系统"), override == nil, func() { a.setAppearance(nil) })
						option(i18n.T("浅色"), override != nil && !*override, func() { a.setDark(false) })
						option(i18n.T("深色"), override != nil && *override, func() { a.setDark(true) })
					})
				})
				ui.Box().Style(style.Height(1), style.Background(p.hair2))
				if runtime.GOOS == "darwin" {
					setting(i18n.T("点击关闭按钮时"), i18n.T("关闭窗口但保留在后台，点 Dock 图标重新打开。"), func() {
						settingChoice(func() {
							option(i18n.T("关闭窗口"), !a.closeQuits, func() { a.setCloseQuits(false) })
							option(i18n.T("退出应用"), a.closeQuits, func() { a.setCloseQuits(true) })
						})
					})
					ui.Box().Style(style.Height(1), style.Background(p.hair2))
				}
				if runtime.GOOS == "darwin" {
					setting(i18n.T("菜单栏图标"), i18n.T("在 macOS 菜单栏中快速查看集群资源。"), func() {
						settingChoice(func() {
							option(i18n.T("显示"), !a.panel.hidden, func() { a.setMenuHidden(false) })
							option(i18n.T("隐藏"), a.panel.hidden, func() { a.setMenuHidden(true) })
						})
					})
					ui.Box().Style(style.Height(1), style.Background(p.hair2))
				}
				setting(i18n.T("资源利用率采样间隔"), i18n.T("调整后立即生效，保留已有采样记录。"), func() {
					settingChoice(func() {
						for i, label := range []string{i18n.T("15 秒"), i18n.T("30 秒"), i18n.T("1 分钟"), i18n.T("2 分钟"), i18n.T("5 分钟")} {
							interval := sampleIntervals[i]
							option(label, a.sampleInterval == interval, func() { a.setSampleInterval(interval) })
						}
					})
				})
			})
			group(i18n.T("集群与数据"), figContext, func() {
				name, _, _ := a.connection(p)
				setting(i18n.T("集群配置"), i18n.T("当前集群 · ")+name, func() {
					btn(p, i18n.T("选择 kubeconfig…")).OnClick(change(a.chooseKubeconfig))
					back := btn(p, i18n.T("返回启动页")).Disabled(a.podAction.busy || a.detecting).OnClick(change(a.returnToWelcome))
					if len(a.forwards.sessions) > 0 {
						back.Disabled(true).Tooltip(i18n.T("请先停止端口转发"))
					}
				})
				if a.loadErr != "" {
					ui.Text(a.loadErr).Style(style.FontSize(12), style.TextColor(p.signal), style.Padding(0, 0, 12, 0))
				}
				ui.Box().Style(style.Height(1), style.Background(p.hair2))
				setting(i18n.T("本地缓存"), i18n.T("清除配置路径、资源缓存和指标历史。保留当前连接和原配置文件，下次启动时重新选择。"), func() {
					btn(p, i18n.T("清除缓存")).Disabled(a.refreshing).OnClick(change(a.clearCache))
				})
			})
			group(i18n.T("系统通知"), figBell, func() {
				setting(i18n.T("通知等级"), a.notifications.modeHint(), func() {
					settingChoice(func() {
						option(i18n.T("全部"), a.notifications.mode == notifyAll, func() { a.setNotificationMode(notifyAll) })
						option(i18n.T("警告及以上"), a.notifications.mode == notifyWarnings, func() { a.setNotificationMode(notifyWarnings) })
						option(i18n.T("仅严重"), a.notifications.mode == notifyCritical, func() { a.setNotificationMode(notifyCritical) })
						option(i18n.T("关闭"), a.notifications.mode == notifyOff, func() { a.setNotificationMode(notifyOff) })
					})
				})
				ui.Box().Style(style.Height(1), style.Background(p.hair2))
				setting(i18n.T("系统权限"), a.notificationHint(), func() {
					if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
						btn(p, i18n.T("系统设置")).OnClick(change(a.openNotificationSettings))
					}
					btn(p, i18n.T("发送测试通知")).OnClick(func() { defer refreshView(); a.desktop("/test", i18n.T("测试通知"), levelInfo) })
				})
			})
		})
	})
}

func (a *app) setCloseQuits(quits bool) {
	if a.closeQuits == quits {
		return
	}
	a.closeQuits = quits
	if a.cacheFile != "" && saveSetting(a.cacheFile+".closequits", strconv.FormatBool(quits)) != nil {
		a.notice = i18n.T("关闭按钮设置已生效，但无法保存")
	}
}

func (a *app) setSampleInterval(interval time.Duration) {
	if a.sampleInterval == interval {
		return
	}
	a.sampleInterval = interval
	if a.metricsCancel != nil {
		a.metricsCancel()
		a.metricsCancel = nil
	}
	if a.cacheFile != "" {
		if err := saveSetting(a.cacheFile+".interval", interval.String()); err != nil {
			a.desktop("/settings", i18n.T("采样间隔已生效，但无法保存设置"), levelWarning)
			a.notice = i18n.T("采样间隔已生效，但无法保存设置")
		}
	}
}

func (a *app) clearCache() {
	if a.cacheFile != "" {
		if err := os.RemoveAll(filepath.Join(filepath.Dir(a.cacheFile), "metrics")); err != nil {
			a.desktop("/settings", i18n.T("清除采样缓存失败"), levelWarning)
			a.notice = i18n.T("清除采样缓存失败：") + err.Error()
			return
		}
		if err := os.Remove(a.cacheFile); err != nil && !os.IsNotExist(err) {
			a.desktop("/settings", i18n.T("清除缓存失败"), levelWarning)
			a.notice = i18n.T("清除缓存失败：") + err.Error()
			return
		}
	}
	a.clustersLoaded = false
	a.resetData()
	a.desktop("/settings", i18n.T("缓存已清除"), levelInfo)
	a.notice = i18n.T("缓存已清除")
}

func (a *app) languagePicker(p *pal) {
	ui.Text(i18n.T("语言")).Style(style.FontSize(12), style.TextColor(p.mute), style.AlignSelf(style.Center), style.Margin(0, 10, 0, 0))
	current := i18n.Current()
	displayDropDown(p, &current, i18n.Codes(), i18n.T("语言"), i18n.Name, true).OnChange(func() {
		defer refreshView()
		a.setLanguage(current)
	})
}

func (a *app) setLanguage(code string) {
	i18n.Set(code)
	a.updateMenu()
	if a.cacheFile != "" {
		if err := saveSetting(a.cacheFile+".language", i18n.Current()); err != nil {
			a.notice = i18n.T("语言已切换，但无法保存设置")
		}
	}
}
