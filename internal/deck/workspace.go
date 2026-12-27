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

func workspaceMaterial(c *ui.Context) mygo.Vibrancy {
	prefs := c.Preferences()
	if !c.Vibrancy() || prefs.ReduceTransparency || prefs.HighContrast {
		return mygo.VibrancyNone
	}
	return windowMaterial()
}

func (a *app) titleBar(c *ui.Context, p *pal, dark bool) {
	bar := c.TitleBar()
	shortcut := "Ctrl+K"
	if runtime.GOOS == "darwin" {
		shortcut = "⌘ K"
	}
	problems := a.problemCount()
	ui.Row(c).Height(max(bar.Height, 54)).Shrink(0).Padding(0, max(bar.Right, 20), 0, max(bar.Left+8, 20)).
		Gap(10).AlignItems(ui.Center).DragWindow().Children(func() {
		toggleTip := i18n.T("收起侧边栏")
		if a.sidebarCollapsed {
			toggleTip = i18n.T("展开侧边栏")
		}
		iconBtn(c, p, toggleTip, func(col ui.Color) {
			ui.Icon(c, iconSidebar).Size(18, 18).TextColor(col)
		}).OnClick(func() { a.sidebarCollapsed = !a.sidebarCollapsed })
		ui.Text(c, "KKS").FontSize(15).FontWeight(700).TextColor(p.ink).NoWrap()
		ui.Box(c).Grow(1)
		// 保留入口的布局位置，收回时等浮层文字淡出再显示提示。
		slot := ui.Box(c).Size(290, filterHeight).Shrink(0)
		slot.Children(func() {
			if a.palette.open {
				slot.Jump("搜索提示", 0)
				return
			}
			opacity := slot.AnimateTo("搜索提示", 1, ui.Animation{Delay: 115 * time.Millisecond, Duration: 135 * time.Millisecond})

			ui.ButtonBase(c).Transition(searchTransition(280*time.Millisecond)).Label(i18n.T("搜索资源")).OnClick(a.showSearch).Fill().Clip().Radius(11).Background(p.card).Border(1, p.hair2).
				AlignItems(ui.Center).Children(func() {
				ui.Row(c).Fill().Padding(0, 12).Gap(10).AlignItems(ui.Center).Opacity(opacity).Children(func() {
					figSearch.draw(c, p, 17)
					text, col := a.resourceSearch, p.ink
					if text == "" {
						text, col = i18n.T("搜索资源、命名空间或页面"), p.mute
					}
					ui.Text(c, text).FontSize(12).TextColor(col).Grow(1).MinWidth(0).SingleLine()
					ui.Text(c, shortcut).FontSize(11).TextColor(p.mute).NoWrap()
				})
			})
		})
		if a.refreshing {
			ui.Text(c, i18n.T("刷新中…")).FontSize(12).TextColor(p.mute)
		}
		iconBtn(c, p, i18n.T("应用 YAML 清单"), func(col ui.Color) {
			ui.Text(c, "+").FontSize(20).FontWeight(500).TextColor(col)
		}).Disabled(a.client == nil).OnClick(func() { a.openApplyYAMLModal(c) })
		iconBtn(c, p, i18n.T("刷新全部数据"), func(col ui.Color) {
			ui.Icon(c, iconRefresh).Size(19, 19).TextColor(col)
		}).Disabled(a.refreshing || a.client == nil).OnClick(a.refresh)
		bellTip, bellRoute := i18n.T("集群事件"), "/events"
		if problems > 0 {
			bellTip, bellRoute = fmt.Sprintf(i18n.T("需要关注 · %d 个问题"), problems), "/attention"
		}
		iconBtn(c, p, bellTip, func(ui.Color) {
			ui.Box(c).Size(20, 20).Center().Children(func() {
				figBell.draw(c, p, 20)
				if problems > 0 {
					ui.Box(c).Absolute().Top(-1).Right(-1).Size(7, 7).Radius(4).Background(p.signal).Border(1.5, p.paper)
				}
			})
		}).OnClick(func() { a.openPage(bellRoute) })
		tip := i18n.T("切换到深色")
		if dark {
			tip = i18n.T("切换到浅色")
		}
		iconBtn(c, p, tip, func(col ui.Color) {
			if dark {
				ui.Icon(c, iconSun).Size(20, 20).TextColor(col)
			} else {
				figMoon.draw(c, p, 20)
			}
		}).OnClick(func() { a.setDark(!dark) })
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
		{"工作负载", "/workloads", figDeployment},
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

func (a *app) sidebar(c *ui.Context, p *pal) {
	// 展开度 0=收起 1=展开：宽度、发丝线宽度与文字透明度都跟随这一个动画值。
	// 两态共用同一棵树，图标与集群徽标位置在动画全程严格不动，收起时文字被滚动区裁掉。
	s := ui.Scroll(c).Shrink(0).Padding(12, 12, 14, 12).Gap(13)
	open := float32(0)
	if !a.sidebarCollapsed {
		open = 1
	}
	open = s.AnimateTo("展开", open, pageMotion)
	s.Width(62 + (205-62)*open)
	s.Children(func() {
		a.clusterPill(c, p, open)
		for i, group := range navGroups {
			if i > 0 {
				// 发丝线随展开度从 24pt 居中加宽到与内容同宽；收起态与展开态都保留分组分隔。
				ui.Box(c).Height(1).Width(24 + 157*open).AlignSelf(ui.Center).Background(p.hair)
			}
			groupBox := ui.Column(c).Gap(2)
			groupBox.Children(func() {
				if group.title != "" && open > 0 {
					// 标题高度随展开度收放（Collapsible 的做法：套一层按上一帧内容高度裁剪的壳），
					// 高度连续过渡，图标列不会上下漂移；open 归零（高度已为 0）时才真正移除，
					// 让收起态 HasText 不再命中标题。
					title := ui.Column(c).Shrink(0)
					title.Children(func() {
						inner := ui.Column(c).Shrink(0)
						inner.Children(func() {
							ui.Text(c, i18n.T(group.title)).FontSize(10).FontWeight(600).LetterSpacing(0.8).TextColor(p.mute).
								Opacity(open).Padding(0, 10, 2, 10)
						})
						if open < 1 {
							// 负 bottom margin 同步抵消标题槽与按钮间残留的 Gap(2)：
							// 不抵消的话，open 归零移除节点那一刻，每个分组会瞬跳 2pt。
							title.ClipY().Height(open*inner.Bounds().H).Margin(0, 0, -2*(1-open), 0)
						}
					})
				}
				for _, item := range group.items {
					a.navButton(c, p, item, groupBox, open)
				}
			})
		}
	})
}

func sidebarTip(c *ui.Context, p *pal, b ui.Element, label string) {
	// 仅让收起态图标立即显示提示，保留其他控件的默认延迟。
	theme := c.Theme()
	delay := theme.TooltipDelay
	theme.TooltipDelay = -1
	defer func() { theme.TooltipDelay = delay }()
	ui.TooltipBase(c, b, func(tip ui.Element) {
		tip.AttachTo(b, ui.AnchorEnd, ui.AnchorStart).MarginStart(12).
			Padding(5, 9).Radius(6).Background(p.sheet).Shadow(0, 2, 8, 0, ui.RGBA(0, 0, 0, .2)).
			Children(func() {
				ui.Text(c, label).FontSize(12).TextColor(p.ink).NoWrap()
			})
	})
}

func (a *app) navButton(c *ui.Context, p *pal, item navItem, group ui.Element, open float32) {
	col, weight := p.mute, 500
	bg := p.active.Alpha(0)
	selected := false
	b := ui.ButtonBase(c.Key(item.label)).Row().Height(32).Radius(7).
		AlignItems(ui.Center).Label(i18n.T(item.label)).Disabled(item.route == "").
		Padding(0, 10).Gap(10).Justify(ui.Start)
	if a.sidebarCollapsed {
		sidebarTip(c, p, b, i18n.T(item.label))
	}
	switch {
	case pageOf(a.router.Path()) == strings.TrimPrefix(item.route, "/"):
		selected, weight = true, 600
		// 选中背景跨组滑动时始终在其他导航文字下方。
		group.ZIndex(-1)
		b.ZIndex(-1)
	case b.Hovered():
		bg = p.hover
	}
	highlight := tabHighlight(b, selected)
	b.Background(bg)
	col = col.Mix(p.accent, highlight)
	b.OnClick(func() { a.openPage(item.route) }).Children(func() {
		if selected {
			type navSelection struct{}
			ui.Box(c).Absolute().ZIndex(-1).Top(0).Bottom(0).Left(0).Right(0).Radius(7).Background(p.active).IgnoreInput(true).
				Transition(ui.ElementTransition{Match: navSelection{}, Position: true, Animation: &pageMotion})
		}
		ui.Icon(c, item.icon.svg(p)).Size(18, 18).Shrink(0).TextColor(col)
		if open > 0 {
			// 标签随展开度淡入淡出；收起时超出滚动区被裁掉，图标位置不变。
			ui.Text(c, i18n.T(item.label)).FontSize(13).FontWeight(weight).TextColor(col).NoWrap().Opacity(open)
			if item.route == "/forward" && len(a.forwards.sessions) > 0 {
				ui.Box(c).Grow(1)
				ui.Text(c, fmt.Sprint(len(a.forwards.sessions))).FontSize(11).FontWeight(600).FontFeatures("tnum").TextColor(p.accent).Opacity(open)
			}
		}
	})
}

func (a *app) connection(p *pal) (name, status string, col ui.Color) {
	if a.client != nil {
		return a.client.Config().Name, i18n.T("已连接"), p.good
	}
	return i18n.T("集群"), i18n.T("未连接"), p.signal
}

func (a *app) statusBar(c *ui.Context, p *pal) {
	name, status, col := a.connection(p)
	ui.Row(c).Height(32).Shrink(0).Padding(0, 20, 0, 20).Gap(14).AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(p.hair2).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Grow(1).MinWidth(0).Children(func() {
			dot(c, col)
			ui.Text(c, name+" · "+status).FontSize(11).TextColor(p.mute).SingleLine().Tooltip(a.loadErr)
			if a.demoMetrics() {
				demo := ui.ButtonBase(c).Row().Padding(2, 7).Radius(5).Background(p.card.Mix(p.warn, .14)).
					Tooltip(i18n.T("当前使用演示数据，点击加载 kubeconfig")).OnClick(a.chooseKubeconfig)
				if demo.Hovered() {
					demo.Background(p.card.Mix(p.warn, .24))
				}
				demo.Children(func() {
					ui.Text(c, i18n.T("演示模式")).FontSize(10.5).FontWeight(500).TextColor(p.warn).NoWrap()
				})
			}
		})
		b := ui.ButtonBase(c).Row().Gap(6).Padding(4, 6).Radius(5).AlignItems(ui.Center).Label(i18n.T("终端"))
		if b.Hovered() {
			b.Background(p.hover)
		}
		b.OnClick(func() { a.openPage("/terminal") }).Children(func() {
			figStatusTerminal.draw(c, p, 14)
			ui.Text(c, i18n.T("终端")).FontSize(11).TextColor(p.mute)
		})
		forward := ui.ButtonBase(c).Row().Gap(6).Padding(4, 6).Radius(5).AlignItems(ui.Center).Label(i18n.T("端口转发"))
		if forward.Hovered() {
			forward.Background(p.hover)
		}
		forward.OnClick(func() { a.openPage("/forward") }).Children(func() {
			ui.Icon(c, iconPortForward).Size(14, 14).Shrink(0).TextColor(p.mute)
			ui.Text(c, i18n.T("端口转发")).FontSize(11).TextColor(p.ink2)
			if n := len(a.forwards.sessions); n > 0 {
				ui.Text(c, fmt.Sprint(n)).FontSize(11).FontWeight(600).TextColor(p.accent)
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
	palette := [16]ui.Color{
		p.ink, p.signal, p.good, p.warn, p.blue, ui.Hex("#a98cff"), ui.Hex("#4cc9d8"), p.ink2,
		p.mute, p.signal.Mix(p.card, .15), p.good.Mix(p.card, .15), p.warn.Mix(p.card, .15),
		p.blue.Mix(p.card, .15), ui.Hex("#c4a9ff"), ui.Hex("#7be5f0"), p.ink,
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

func (a *app) terminalPage(c *ui.Context, p *pal) {
	if a.localTerminal == nil && a.terminalErr == "" {
		a.startLocalTerminal()
	}
	ui.Column(c).Fill().Children(func() {
		pageHead(c, p, i18n.T("工具"), i18n.T("终端"), i18n.T("在 KKS 内运行本地 shell"), func() {
			btn(c, p, i18n.T("重启终端")).OnClick(a.restartLocalTerminal)
		})
		if a.terminalErr != "" {
			ui.Column(c).Margin(20).Padding(18).Gap(12).Radius(11).Background(p.card).AlignItems(ui.Start).Children(func() {
				ui.Text(c, i18n.T("无法启动终端")).FontSize(14).FontWeight(600).TextColor(p.signal)
				ui.Text(c, a.terminalErr).FontSize(12).TextColor(p.ink2).FillWidth().MaxLines(4).Ellipsis("…").Tooltip(a.terminalErr)
				btn(c, p, i18n.T("重试")).OnClick(a.restartLocalTerminal)
			})
			return
		}
		if a.localTerminal != nil {
			theme := terminalTheme(p)
			a.localTerminal.SetTheme(theme, theme)
			// 终端自绘的背景是方角（Draw 回调不受自身 Clip 约束），
			// 必须套一层圆角裁剪的卡片容器才能裁出 11pt 圆角。
			// Padding(5) 让终端内容与卡片边缘保持 5pt 间距。
			ui.Column(c).Grow(1).MinHeight(0).Margin(0, 20, 12, 20).Padding(5).Radius(11).Background(p.card).Clip().Children(func() {
				myterminal.View(c, a.localTerminal).Grow(1).MinHeight(0)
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

func (a *app) clusterList(c *ui.Context, p *pal) {
	a.clusterState.Key = func(i int) any { return a.clusters[i].Name }
	ui.Column(c).Fill().Children(func() {
		pageHead(c, p, i18n.T("工作区"), i18n.T("集群"), fmt.Sprintf(i18n.T("%d 个"), len(a.clusters)), func() {
			btn(c, p, i18n.T("选择 kubeconfig…")).OnClick(a.chooseKubeconfig)
		})
		table(c, p, &a.clusterState, clusterCols, len(a.clusters), func(i int) {
			cl := a.clusters[i]
			tableRow(c, p).OnClick(func() { a.switchCluster(cl.Name) }).Children(func() {
				figContext.draw(c, p, tableMarkW)
				tableCell(c, clusterCols, 1, cl.Name, p.ink).FontWeight(600)
				tableCell(c, clusterCols, 2, orDash(cl.Server), p.ink2)
				if a.client != nil && a.client.Config().Name == cl.Name {
					tableBadge(c, p, clusterCols, 3, i18n.T("当前集群"), p.good)
				} else {
					tableCell(c, clusterCols, 3, "—", p.mute)
				}
			})
		}, i18n.T("暂无集群"))
	})
}

func (a *app) settings(c *ui.Context, p *pal) {
	useGlass := workspaceMaterial(c) == mygo.VibrancyGlass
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
	ui.Column(c).Fill().Children(func() {
		pageHead(c, p, i18n.T("工具"), i18n.T("设置"), "", func() { a.languagePicker(c, p) })
		// settingChoice 用柔和轨道 + 青柠淡底选中态，与侧边栏和详情页页签保持同一克制调性。
		settingChoice := func(items func()) {
			ui.Row(c).Padding(3).Gap(2).Radius(8).Background(p.paper2).Border(1, p.hair2).AlignItems(ui.Center).Children(items)
		}
		option := func(label string, selected bool, action func()) {
			b := ui.ButtonBase(c).Padding(5, 11).Radius(6).Label(label).OnClick(action)
			col, weight := p.ink2, 500
			if selected {
				b.Background(p.active)
				col, weight = p.accent, 600
			} else if b.Hovered() {
				b.Background(p.hover)
				col = p.ink
			}
			b.Children(func() { ui.Text(c, label).FontSize(12).FontWeight(weight).TextColor(col).NoWrap() })
		}
		group := func(title string, icon themeIcon, body func()) {
			ui.Column(c).Gap(9).Shrink(0).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
					icon.draw(c, p, 17)
					ui.Text(c, title).FontSize(14).FontWeight(600).TextColor(p.ink2)
				})
				panel := ui.Column(c).Radius(11).Padding(0, 20)
				if !useGlass {
					panel.Background(card).Border(1, p.hair2).Children(body)
					return
				}
				panel.Clip().Children(func() {
					// 玻璃材质自带明暗边缘，把这圈边缘裁在卡片圆角之外。
					const bleed = 16
					// 绝对定位元素默认盖在普通内容上方，玻璃必须先于正文绘制。
					ui.Box(c).Absolute().ZIndex(-1).IgnoreInput(true).Left(-bleed).Right(-bleed).Top(-bleed).Bottom(-bleed).
						Radius(11 + bleed).Material(glass.Glass{Tint: card.Alpha(.68)})
					body()
				})
			})
		}
		setting := func(title, hint string, controls func()) {
			ui.Row(c).Gap(16).AlignItems(ui.Center).Padding(15, 0).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
					ui.Text(c, title).FontSize(14).FontWeight(600).TextColor(p.ink)
					ui.Text(c, hint).FontSize(12).TextColor(p.mute)
				})
				ui.Row(c).Shrink(0).Gap(8).Children(controls)
			})
		}
		ui.Scroll(c).Grow(1).MinHeight(0).Padding(4, 20, 20, 20).Gap(22).Children(func() {
			group(i18n.T("界面与监控"), figSettings, func() {
				setting(i18n.T("外观"), i18n.T("选择应用的深浅色模式。"), func() {
					override := a.darkOverride
					settingChoice(func() {
						option(i18n.T("跟随系统"), override == nil, func() { a.setAppearance(nil) })
						option(i18n.T("浅色"), override != nil && !*override, func() { a.setDark(false) })
						option(i18n.T("深色"), override != nil && *override, func() { a.setDark(true) })
					})
				})
				ui.Box(c).Height(1).Background(p.hair2)
				if runtime.GOOS == "darwin" {
					setting(i18n.T("点击关闭按钮时"), i18n.T("关闭窗口但保留在后台，点 Dock 图标重新打开。"), func() {
						settingChoice(func() {
							option(i18n.T("关闭窗口"), !a.closeQuits, func() { a.setCloseQuits(false) })
							option(i18n.T("退出应用"), a.closeQuits, func() { a.setCloseQuits(true) })
						})
					})
					ui.Box(c).Height(1).Background(p.hair2)
				}
				if runtime.GOOS == "darwin" {
					setting(i18n.T("菜单栏图标"), i18n.T("在 macOS 菜单栏中快速查看集群资源。"), func() {
						settingChoice(func() {
							option(i18n.T("显示"), !a.panel.hidden, func() { a.setMenuHidden(false) })
							option(i18n.T("隐藏"), a.panel.hidden, func() { a.setMenuHidden(true) })
						})
					})
					ui.Box(c).Height(1).Background(p.hair2)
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
					btn(c, p, i18n.T("选择 kubeconfig…")).OnClick(a.chooseKubeconfig)
					back := btn(c, p, i18n.T("返回启动页")).Disabled(a.podAction.busy || a.detecting).OnClick(a.returnToWelcome)
					if len(a.forwards.sessions) > 0 {
						back.Disabled(true).Tooltip(i18n.T("请先停止端口转发"))
					}
				})
				if a.loadErr != "" {
					ui.Text(c, a.loadErr).FontSize(12).TextColor(p.signal).Padding(0, 0, 12, 0)
				}
				ui.Box(c).Height(1).Background(p.hair2)
				setting(i18n.T("本地缓存"), i18n.T("清除配置路径、资源缓存和指标历史。保留当前连接和原配置文件，下次启动时重新选择。"), func() {
					btn(c, p, i18n.T("清除缓存")).Disabled(a.refreshing).OnClick(a.clearCache)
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
				ui.Box(c).Height(1).Background(p.hair2)
				setting(i18n.T("系统权限"), a.notificationHint(), func() {
					if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
						btn(c, p, i18n.T("系统设置")).OnClick(a.openNotificationSettings)
					}
					btn(c, p, i18n.T("发送测试通知")).OnClick(func() { a.desktop("/test", i18n.T("测试通知"), levelInfo) })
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

func (a *app) languagePicker(c *ui.Context, p *pal) {
	ui.Text(c, i18n.T("语言")).FontSize(12).TextColor(p.mute).AlignSelf(ui.Center).Margin(0, 10, 0, 0)
	current := i18n.Current()
	if displayDropDown(c, p, &current, i18n.Codes(), i18n.T("语言"), i18n.Name, true).Changed() {
		a.setLanguage(current)
	}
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
