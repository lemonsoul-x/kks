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
	"kks/internal/service"
	"kks/internal/ui/kit"
	"kks/internal/ui/pages"
)

func (a *App) titleBar(c *ui.Context, p *kit.Palette, dark bool) {
	bar := c.TitleBar()
	useGlass := kit.UseGlass(c)
	shortcut := "Ctrl+K"
	if runtime.GOOS == "darwin" {
		shortcut = "⌘ K"
	}
	problems := a.problemCount()
	refreshState := a.refreshState()
	// 玻璃态下使用置于系统玻璃之上的明亮半透圆角胶囊按钮组，避免窗内 shader 采样透明背景发灰。
	capsuleIconBtn := func(label string, disabled bool, icon func(b ui.Element, col ui.Color), onClick func()) {
		b := ui.ButtonBase(c).Size(28, 28).Shrink(0).Radius(14).Label(label).Tooltip(label).Disabled(disabled)
		col := p.Mute
		switch {
		case b.Pressed():
			b.Background(p.Ink.Alpha(.12))
			col = p.Ink
		case b.Hovered():
			b.Background(p.Ink.Alpha(.07))
			col = p.Ink
		}
		if onClick != nil {
			b.OnClick(onClick)
		}
		b.Children(func() { icon(b, col) })
	}
	ui.Row(c).Height(max(bar.Height, 54)).Shrink(0).Padding(0, max(bar.Right, 20), 0, max(bar.Left+8, 20)).
		Gap(10).AlignItems(ui.Center).DragWindow().Children(func() {
		toggleTip := i18n.T("收起侧边栏")
		if a.SidebarCollapsed {
			toggleTip = i18n.T("展开侧边栏")
		}
		if useGlass {
			b := kit.ChromeGlassSurface(p, ui.ButtonBase(c).Size(32, 32).Shrink(0).Label(toggleTip).Tooltip(toggleTip), 16).
				OnClick(func() { a.SidebarCollapsed = !a.SidebarCollapsed })
			col := p.Mute
			if b.Pressed() {
				col = p.Ink
				if p.Dark {
					b.Background(ui.RGBA(255, 255, 255, .15))
				} else {
					b.Background(ui.RGBA(255, 255, 255, .90))
				}
			} else if b.Hovered() {
				col = p.Ink
				if p.Dark {
					b.Background(ui.RGBA(255, 255, 255, .12))
				} else {
					b.Background(ui.RGBA(255, 255, 255, .82))
				}
			}
			b.Children(func() {
				ui.Icon(c, kit.IconSidebar).Size(17, 17).TextColor(col)
			})
		} else {
			kit.IconBtn(c, p, toggleTip, func(col ui.Color) {
				ui.Icon(c, kit.IconSidebar).Size(18, 18).TextColor(col)
			}).OnClick(func() { a.SidebarCollapsed = !a.SidebarCollapsed })
		}
		ui.Text(c, "KKS").FontSize(15).FontWeight(700).TextColor(p.Ink).NoWrap()
		ui.Box(c).Grow(1)
		// 保留入口的布局位置，收回时等浮层文字淡出再显示提示。
		slot := ui.Box(c).Size(290, kit.FilterHeight).Shrink(0)
		slot.Children(func() {
			if a.Palette.Open {
				slot.Jump("搜索提示", 0)
				return
			}
			opacity := slot.AnimateTo("搜索提示", 1, ui.Animation{Delay: 115 * time.Millisecond, Duration: 135 * time.Millisecond})

			trigger := ui.ButtonBase(c).Transition(searchTransition(280 * time.Millisecond)).Label(i18n.T("搜索资源")).OnClick(a.ShowSearch).Fill().Clip().
				AlignItems(ui.Center)
			if useGlass {
				kit.ChromeGlassSurface(p, trigger, kit.SearchRadius(c, kit.FilterHeight))
				if trigger.Hovered() {
					if p.Dark {
						trigger.Background(ui.RGBA(255, 255, 255, .12))
					} else {
						trigger.Background(ui.RGBA(255, 255, 255, .82))
					}
				}
			} else {
				trigger.Radius(11).Background(p.Card).Border(1, p.Hair2)
			}
			trigger.Children(func() {
				ui.Row(c).Fill().Padding(0, 12).Gap(10).AlignItems(ui.Center).Opacity(opacity).Children(func() {
					kit.FigSearch.Draw(c, p, 17)
					text, col := a.resourceSearch, p.Ink
					if text == "" {
						text, col = i18n.T("搜索资源、命名空间或页面"), p.Mute
					}
					ui.Text(c, text).FontSize(12).TextColor(col).Grow(1).MinWidth(0).SingleLine()
					ui.Text(c, shortcut).FontSize(11).TextColor(p.Mute).NoWrap()
				})
			})
		})
		bellTip, bellRoute := i18n.T("集群事件"), "/events"
		if problems > 0 {
			bellTip, bellRoute = fmt.Sprintf(i18n.T("需要关注 · %d 个问题"), problems), "/attention"
		}
		tip := i18n.T("切换到深色")
		if dark {
			tip = i18n.T("切换到浅色")
		}
		refreshTip := i18n.T("刷新全部数据")
		if a.Refreshing {
			refreshTip = i18n.T("刷新中…")
		}
		if useGlass {
			// 按功能语义将右侧工具图标编成两组柔和的半透胶囊（集群操作组 + 状态外观组）。
			kit.ChromeGlassSurface(p, ui.Row(c).Height(34).Padding(0, 3).Gap(2).AlignItems(ui.Center).Shrink(0), 17).Children(func() {
				capsuleIconBtn(i18n.T("应用 YAML 清单"), a.Client == nil, func(_ ui.Element, col ui.Color) {
					ui.Icon(c, kit.IconPlus).Size(18, 18).TextColor(col)
				}, func() { a.OpenApplyYAMLModal(c) })
				capsuleIconBtn(i18n.T("刷新全部数据"), a.Refreshing || a.Client == nil, func(b ui.Element, col ui.Color) {
					b.Tooltip(refreshTip)
					m := kit.RefreshIcon(c, p, b, 18, col, refreshState)
					if m.Active {
						b.Background(p.Accent.Alpha(.12))
					} else if m.Pulse > 0 {
						glow := p.Accent
						if m.Failed {
							glow = p.Signal
						}
						b.Background(glow.Alpha(.14 * m.Pulse))
					}
				}, a.Refresh)
			})
			badgeRing := ui.RGB(255, 255, 255)
			if p.Dark {
				badgeRing = ui.RGB(28, 28, 30)
			}
			kit.ChromeGlassSurface(p, ui.Row(c).Height(34).Padding(0, 3).Gap(2).AlignItems(ui.Center).Shrink(0), 17).Children(func() {
				capsuleIconBtn(bellTip, false, func(_ ui.Element, _ ui.Color) {
					ui.Box(c).Size(19, 19).Center().Children(func() {
						kit.FigBell.Draw(c, p, 19)
						if problems > 0 {
							ui.Box(c).Absolute().Top(-1).Right(-1).Size(7, 7).Radius(4).Background(p.Signal).Border(1.5, badgeRing)
						}
					})
				}, func() { a.OpenPage(bellRoute) })
				capsuleIconBtn(tip, false, func(_ ui.Element, col ui.Color) {
					if dark {
						ui.Icon(c, kit.IconSun).Size(19, 19).TextColor(col)
					} else {
						kit.FigMoon.Draw(c, p, 19)
					}
				}, func() { a.SetDark(!dark) })
			})
		} else {
			kit.IconBtn(c, p, i18n.T("应用 YAML 清单"), func(col ui.Color) {
				ui.Icon(c, kit.IconPlus).Size(19, 19).TextColor(col)
			}).Disabled(a.Client == nil).OnClick(func() { a.OpenApplyYAMLModal(c) })
			refreshBtn := ui.ButtonBase(c).Size(32, 32).Shrink(0).Radius(8).Label(i18n.T("刷新全部数据")).Tooltip(refreshTip).
				Disabled(a.Refreshing || a.Client == nil).OnClick(a.Refresh)
			col := p.Mute
			switch {
			case refreshBtn.Pressed():
				refreshBtn.Background(p.Hair)
				col = p.Ink
			case refreshBtn.Hovered():
				refreshBtn.Background(p.Hair2)
				col = p.Ink
			}
			refreshBtn.Children(func() {
				m := kit.RefreshIcon(c, p, refreshBtn, 19, col, refreshState)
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
			kit.IconBtn(c, p, bellTip, func(ui.Color) {
				ui.Box(c).Size(20, 20).Center().Children(func() {
					kit.FigBell.Draw(c, p, 20)
					if problems > 0 {
						ui.Box(c).Absolute().Top(-1).Right(-1).Size(7, 7).Radius(4).Background(p.Signal).Border(1.5, p.Paper)
					}
				})
			}).OnClick(func() { a.OpenPage(bellRoute) })
			kit.IconBtn(c, p, tip, func(col ui.Color) {
				if dark {
					ui.Icon(c, kit.IconSun).Size(20, 20).TextColor(col)
				} else {
					kit.FigMoon.Draw(c, p, 20)
				}
			}).OnClick(func() { a.SetDark(!dark) })
		}
	})
}

func (a *App) SetDark(dark bool) { a.setAppearance(&dark) }

func (a *App) setAppearance(dark *bool) {
	a.DarkOverride = dark
	if a.win == nil {
		return
	}
	// 同步原生窗口按钮和系统材质，避免手动切换后 Mica 仍跟随桌面主题。
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		mygo.Theme.SetSource(kit.WindowAppearance(dark))
	}
}

func (a *App) OpenPage(route string) {
	if IsExtraResourceRoute(route) {
		a.sidebarExtraOpen = true
	}
	if a.Router.Path() != route {
		a.Router.Push(route)
	}
}

type navItem struct {
	label, route string
	icon         kit.ThemeIcon
}

var navGroups = []struct {
	title string
	items []navItem
}{
	{"工作区", []navItem{
		{"概览", "/overview", kit.FigOverview},
		{"资源地图", "/map", kit.FigMap},
		{"集群", "/clusters", kit.FigContext},
		{"节点", "/nodes", kit.FigNode},
		{"命名空间", "/namespaces", kit.FigNamespace},
	}},
	{"资源", []navItem{
		{"Pod", "/pods", kit.FigPod},
		{"工作负载", "/deployments", kit.FigDeployment},
		{"网络", "/network", kit.FigNetwork},
		{"集群事件", "/events", kit.FigEvent},
	}},
}

// extraNavItems 归入侧边栏可折叠分组「配置与扩展」，默认收起以保持左侧呼吸感，点击分组或打开对应页面时展开。
var extraNavItems = []navItem{
	{"存储", "/storage", kit.FigStorage},
	{"配置", "/config", kit.FigConfiguration},
	{"访问控制", "/access", kit.FigAccess},
	{"Helm", "/helm", kit.FigHelm},
	{"自定义资源", "/custom", kit.FigCatalog},
}

// footerNavItems 固定在侧边栏底部，让常用工具与设置始终触手可及。
var footerNavItems = []navItem{
	{"终端", "/terminal", kit.FigTerminal},
	{"端口转发", "/forward", kit.FigPortForward},
	{"设置", "/settings", kit.FigSidebarSettings},
}

func IsExtraResourceRoute(route string) bool {
	for _, item := range extraNavItems {
		if item.route == route {
			return true
		}
	}
	return false
}

// searchablePages 供 ⌘K 全局搜索跳转所有页面。
var searchablePages = []struct {
	label, route string
}{
	{"概览", "/overview"},
	{"资源地图", "/map"},
	{"集群", "/clusters"},
	{"节点", "/nodes"},
	{"命名空间", "/namespaces"},
	{"Pod", "/pods"},
	{"工作负载", "/deployments"},
	{"部署", "/deployments"},
	{"网络", "/network"},
	{"存储", "/storage"},
	{"配置", "/config"},
	{"访问控制", "/access"},
	{"Helm", "/helm"},
	{"自定义资源", "/custom"},
	{"集群事件", "/events"},
	{"终端", "/terminal"},
	{"端口转发", "/forward"},
	{"设置", "/settings"},
}

func navSelected(path, itemRoute string) bool {
	page := PageOf(path)
	if itemRoute == "/deployments" {
		return page == "deployments" || page == "workloads"
	}
	return page == strings.TrimPrefix(itemRoute, "/")
}

func (a *App) sidebar(c *ui.Context, p *kit.Palette) {
	// 展开度 0=收起 1=展开：宽度与文字透明度跟随同一个动画值，
	// 两态共用同一棵树，图标与集群徽标位置在动画全程严格不动，收起时文字被裁掉。
	rail := ui.Column(c).Shrink(0)
	open := float32(0)
	if !a.SidebarCollapsed {
		open = 1
	}
	open = rail.AnimateTo("展开", open, kit.PageMotion)
	rail.Width(62 + (205-62)*open).Children(func() {
		ui.Scroll(c).Grow(1).MinHeight(0).Padding(12, 12, 12, 12).Gap(14).Children(func() {
			a.clusterPill(c, p, open)
			for _, group := range navGroups {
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
								ui.Text(c, i18n.T(group.title)).FontSize(10.5).FontWeight(600).LetterSpacing(0.8).TextColor(p.Mute).
									Opacity(open).Padding(0, 10, 3, 10)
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
			// 「配置与扩展」手风琴分组：保留全部次级资源入口，默认收起避免左侧过密。
			extraGroup := ui.Column(c).Gap(2)
			extraTarget := float32(0)
			if a.sidebarExtraOpen {
				extraTarget = 1
			}
			extraOpen := extraGroup.AnimateTo("展开扩展", extraTarget, kit.PageMotion)
			extraGroup.Children(func() {
				if open > 0 {
					headerShell := ui.Column(c).Shrink(0)
					headerShell.Children(func() {
						inner := ui.Column(c).Shrink(0)
						inner.Children(func() {
							hdr := ui.ButtonBase(c).Row().Height(24).Radius(6).Padding(0, 10).Gap(6).AlignItems(ui.Center).
								Label(i18n.T("配置与扩展")).OnClick(func() { a.sidebarExtraOpen = !a.sidebarExtraOpen })
							col := p.Mute
							if hdr.Hovered() {
								hdr.Background(p.Hover)
								col = p.Ink2
							}
							hdr.Opacity(open).Children(func() {
								ui.Text(c, i18n.T("配置与扩展")).FontSize(10.5).FontWeight(600).LetterSpacing(0.8).TextColor(col).NoWrap()
								ui.Box(c).Grow(1)
								if !a.sidebarExtraOpen {
									ui.Text(c, strconv.Itoa(len(extraNavItems))).FontSize(10).FontWeight(600).FontFeatures("tnum").TextColor(p.Mute)
								}
								ui.Icon(c, kit.IconChevronRight).Size(12, 12).TextColor(col).Rotate(90 * extraOpen)
							})
						})
						if open < 1 {
							headerShell.ClipY().Height(open*inner.Bounds().H).Margin(0, 0, -2*(1-open), 0)
						}
					})
				}
				if extraOpen > 0 {
					body := ui.Column(c).Shrink(0)
					body.Children(func() {
						inner := ui.Column(c).Gap(2).Shrink(0)
						inner.Children(func() {
							for _, item := range extraNavItems {
								a.navButton(c, p, item, extraGroup, open)
							}
						})
						if extraOpen < 1 {
							body.ClipY().Height(extraOpen * inner.Bounds().H).Opacity(extraOpen)
						}
					})
				}
			})
		})
		footer := ui.Column(c).Shrink(0).Padding(8, 12, 10, 12).Gap(2).BorderWidth(1, 0, 0, 0).BorderColor(p.Hair2)
		footer.Children(func() {
			for _, item := range footerNavItems {
				a.navButton(c, p, item, footer, open)
			}
		})
	})
}

func sidebarTip(c *ui.Context, p *kit.Palette, b ui.Element, label string) {
	// 仅让收起态图标立即显示提示，保留其他控件的默认延迟。
	theme := c.Theme()
	delay := theme.TooltipDelay
	theme.TooltipDelay = -1
	defer func() { theme.TooltipDelay = delay }()
	useGlass := kit.UseGlass(c)
	ui.TooltipBase(c, b, func(tip ui.Element) {
		tip.AttachTo(b, ui.AnchorEnd, ui.AnchorStart).MarginStart(12)
		if useGlass {
			tip.Padding(6, 11).Radius(14).
				Material(glass.Glass{Tint: kit.GlassTint(p, .46, .58)}).
				Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, .14))
		} else {
			tip.Padding(5, 9).Radius(6).Background(p.Sheet).Shadow(0, 2, 8, 0, ui.RGBA(0, 0, 0, .2))
		}
		tip.Children(func() {
			ui.Text(c, label).FontSize(12).TextColor(p.Ink).NoWrap()
		})
	})
}

func (a *App) navButton(c *ui.Context, p *kit.Palette, item navItem, group ui.Element, open float32) {
	useGlass := kit.UseGlass(c)
	navRadius := float32(7)
	if useGlass {
		navRadius = 9
	}
	col, weight := p.Mute, 500
	bg := p.Active.Alpha(0)
	selected := false
	b := ui.ButtonBase(c.Key(item.label)).Row().Height(30).Radius(navRadius).
		AlignItems(ui.Center).Label(i18n.T(item.label)).Disabled(item.route == "").
		Padding(0, 10).Gap(10).Justify(ui.Start)
	if a.SidebarCollapsed {
		sidebarTip(c, p, b, i18n.T(item.label))
	}
	switch {
	case navSelected(a.Router.Path(), item.route):
		selected, weight = true, 600
		// 选中背景跨组滑动时始终在其他导航文字下方。
		group.ZIndex(-1)
		b.ZIndex(-1)
	case b.Hovered():
		bg = p.Hover
	}
	highlight := kit.TabHighlight(b, selected)
	b.Background(bg)
	col = col.Mix(p.Accent, highlight)
	b.OnClick(func() { a.OpenPage(item.route) }).Children(func() {
		if selected {
			type navSelection struct{}
			pill := ui.Box(c).Absolute().ZIndex(-1).Top(0).Bottom(0).Left(0).Right(0).Radius(navRadius).IgnoreInput(true).
				Transition(ui.ElementTransition{Match: navSelection{}, Position: true, Animation: &kit.PageMotion})
			if useGlass {
				kit.ChromeAccentPill(p, pill, navRadius)
			} else {
				pill.Background(p.Active)
			}
		}
		ui.Icon(c, item.icon.SVG(p)).Size(18, 18).Shrink(0).TextColor(col)
		if open > 0 {
			// 标签随展开度淡入淡出；收起时超出滚动区被裁掉，图标位置不变。
			ui.Text(c, i18n.T(item.label)).FontSize(13).FontWeight(weight).TextColor(col).NoWrap().Opacity(open)
			if item.route == "/forward" && len(a.Forwards.Sessions) > 0 {
				ui.Box(c).Grow(1)
				ui.Text(c, fmt.Sprint(len(a.Forwards.Sessions))).FontSize(11).FontWeight(600).FontFeatures("tnum").TextColor(p.Accent).Opacity(open)
			}
		}
	})
}

func (a *App) connection(p *kit.Palette) (name, status string, col ui.Color) {
	if a.Client != nil {
		return a.Client.Config().Name, i18n.T("已连接"), p.Good
	}
	return i18n.T("集群"), i18n.T("未连接"), p.Signal
}

func (a *App) statusBar(c *ui.Context, p *kit.Palette) {
	name, status, col := a.connection(p)
	ui.Row(c).Height(32).Shrink(0).Padding(0, 20, 0, 20).Gap(14).AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(p.Hair2).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Grow(1).MinWidth(0).Children(func() {
			kit.StatusDot(c, p, col, a.refreshState())
			ui.Text(c, name+" · "+status).FontSize(11).TextColor(p.Mute).SingleLine().Tooltip(a.loadErr)
		})
		if a.HasAvailableUpdate() {
			ver := service.DisplayVersion(a.Update.LastResult.Latest.Version)
			up := ui.ButtonBase(c).Row().Gap(6).Padding(2, 8).Radius(5).AlignItems(ui.Center).
				Background(p.Active).Tooltip(i18n.T("点击查看更新说明与下载链接")).
				Label(fmt.Sprintf(i18n.T("发现新版本 %s"), ver))
			if up.Hovered() {
				up.Background(p.Active.Mix(p.Accent, .16))
			}
			up.OnClick(func() { a.Update.ModalOpen = true }).Children(func() {
				kit.Dot(c, p.Accent)
				ui.Text(c, fmt.Sprintf(i18n.T("新版本 %s"), ver)).FontSize(10.5).FontWeight(600).TextColor(p.Accent).NoWrap()
			})
		}
		if n := len(a.Forwards.Sessions); n > 0 {
			forward := ui.ButtonBase(c).Row().Gap(6).Padding(4, 8).Radius(5).AlignItems(ui.Center).Label(i18n.T("端口转发"))
			if forward.Hovered() {
				forward.Background(p.Hover)
			}
			forward.OnClick(func() { a.OpenPage("/forward") }).Children(func() {
				ui.Icon(c, kit.IconPortForward).Size(14, 14).Shrink(0).TextColor(p.Accent)
				ui.Text(c, i18n.T("端口转发")).FontSize(11).TextColor(p.Ink2)
				ui.Text(c, fmt.Sprint(n)).FontSize(11).FontWeight(600).FontFeatures("tnum").TextColor(p.Accent)
			})
		}
	})
}

func (a *App) startLocalTerminal() {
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

func (a *App) restartLocalTerminal() {
	if a.localTerminal != nil {
		a.localTerminal.Close()
		a.localTerminal = nil
	}
	a.terminalErr = ""
	a.startLocalTerminal()
}

func terminalTheme(p *kit.Palette) *myterminal.Theme {
	palette := [16]ui.Color{
		p.Ink, p.Signal, p.Good, p.Warn, p.Blue, ui.Hex("#a98cff"), ui.Hex("#4cc9d8"), p.Ink2,
		p.Mute, p.Signal.Mix(p.Card, .15), p.Good.Mix(p.Card, .15), p.Warn.Mix(p.Card, .15),
		p.Blue.Mix(p.Card, .15), ui.Hex("#c4a9ff"), ui.Hex("#7be5f0"), p.Ink,
	}
	return &myterminal.Theme{
		Foreground:         p.Ink2,
		Background:         p.Card,
		Cursor:             p.Accent,
		CursorText:         p.OnAccent,
		Selection:          p.Accent.Alpha(.32),
		SelectionText:      p.Ink,
		Search:             p.Warn.Alpha(.35),
		SearchText:         p.Ink,
		SearchSelected:     p.Accent,
		SearchSelectedText: p.OnAccent,
		Palette:            palette,
	}
}

func (a *App) terminalPage(c *ui.Context, p *kit.Palette) {
	if a.localTerminal == nil && a.terminalErr == "" {
		a.startLocalTerminal()
	}
	ui.Column(c).Fill().Children(func() {
		kit.PageHead(c, p, i18n.T("工具"), i18n.T("终端"), i18n.T("在 KKS 内运行本地 shell"), func() {
			kit.Btn(c, p, i18n.T("重启终端")).OnClick(a.restartLocalTerminal)
		})
		if a.terminalErr != "" {
			ui.Column(c).Margin(20).Padding(18).Gap(12).Radius(11).Background(p.Card).AlignItems(ui.Start).Children(func() {
				ui.Text(c, i18n.T("无法启动终端")).FontSize(14).FontWeight(600).TextColor(p.Signal)
				ui.Text(c, a.terminalErr).FontSize(12).TextColor(p.Ink2).FillWidth().MaxLines(4).Ellipsis("…").Tooltip(a.terminalErr)
				kit.Btn(c, p, i18n.T("重试")).OnClick(a.restartLocalTerminal)
			})
			return
		}
		if a.localTerminal != nil {
			theme := terminalTheme(p)
			a.localTerminal.SetTheme(theme, theme)
			// 终端自绘的背景是方角（Draw 回调不受自身 Clip 约束），
			// 必须套一层圆角裁剪的卡片容器才能裁出 11pt 圆角。
			// Padding(5) 让终端内容与卡片边缘保持 5pt 间距。
			ui.Column(c).Grow(1).MinHeight(0).Margin(0, 20, 12, 20).Padding(5).Radius(11).Background(p.Card).Clip().Children(func() {
				myterminal.View(c, a.localTerminal).Grow(1).MinHeight(0)
			})
		}
	})
}

func (a *App) clusterList(c *ui.Context, p *kit.Palette) {
	currentName := ""
	if a.Client != nil {
		currentName = a.Client.Config().Name
	}
	pages.RenderClusters(c, p, pages.ClustersProps{
		Clusters:        a.Clusters,
		CurrentName:     currentName,
		ListState:       &a.clusterState,
		OnChooseConfig:  a.chooseKubeconfig,
		OnSwitchCluster: a.SwitchCluster,
	})
}

func (a *App) settings(c *ui.Context, p *kit.Palette) {
	cardRadius := kit.CardRadius(c)
	ui.Column(c).Fill().Children(func() {
		kit.PageHead(c, p, i18n.T("工具"), i18n.T("设置"), "", func() { a.languagePicker(c, p) })
		// settingChoice 用柔和轨道 + 青柠淡底选中态，与侧边栏和详情页页签保持同一克制调性。
		settingChoice := func(items func()) {
			ui.Row(c).Padding(3).Gap(2).Radius(8).Background(p.Paper2).Border(1, p.Hair2).AlignItems(ui.Center).Children(items)
		}
		option := func(label string, selected bool, action func()) {
			b := ui.ButtonBase(c).Padding(5, 11).Radius(6).Label(label).OnClick(action)
			col, weight := p.Ink2, 500
			if selected {
				b.Background(p.Active)
				col, weight = p.Accent, 600
			} else if b.Hovered() {
				b.Background(p.Hover)
				col = p.Ink
			}
			b.Children(func() { ui.Text(c, label).FontSize(12).FontWeight(weight).TextColor(col).NoWrap() })
		}
		// 设置页分组卡片属于静态内容层，回归统一的纸墨卡片与轻描边，避免在静态内容上滥用玻璃材质。
		group := func(title string, icon kit.ThemeIcon, body func()) {
			ui.Column(c).Gap(9).Shrink(0).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
					icon.Draw(c, p, 17)
					ui.Text(c, title).FontSize(14).FontWeight(600).TextColor(p.Ink2)
				})
				ui.Column(c).Radius(cardRadius).Padding(0, 20).Background(p.Card).Border(1, p.Hair2).Children(body)
			})
		}
		setting := func(title, hint string, controls func()) {
			ui.Row(c).Gap(16).AlignItems(ui.Center).Padding(15, 0).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
					ui.Text(c, title).FontSize(14).FontWeight(600).TextColor(p.Ink)
					ui.Text(c, hint).FontSize(12).TextColor(p.Mute)
				})
				if controls != nil {
					ui.Row(c).Shrink(0).Gap(8).Children(controls)
				}
			})
		}
		ui.Box(c).Grow(1).MinHeight(0).Children(func() {
			ui.Scroll(c).Fill().Padding(10, 20, 20, 20).ScrollbarInsets(14, 0, 0).Gap(22).Children(func() {
				group(i18n.T("界面与监控"), kit.FigSettings, func() {
					setting(i18n.T("外观"), i18n.T("选择应用的深浅色模式。"), func() {
						override := a.DarkOverride
						settingChoice(func() {
							option(i18n.T("跟随系统"), override == nil, func() { a.setAppearance(nil) })
							option(i18n.T("浅色"), override != nil && !*override, func() { a.SetDark(false) })
							option(i18n.T("深色"), override != nil && *override, func() { a.SetDark(true) })
						})
					})
					ui.Box(c).Height(1).Background(p.Hair2)
					if runtime.GOOS == "darwin" {
						setting(i18n.T("点击关闭按钮时"), i18n.T("关闭窗口但保留在后台，点 Dock 图标重新打开。"), func() {
							settingChoice(func() {
								option(i18n.T("关闭窗口"), !a.closeQuits, func() { a.setCloseQuits(false) })
								option(i18n.T("退出应用"), a.closeQuits, func() { a.setCloseQuits(true) })
							})
						})
						ui.Box(c).Height(1).Background(p.Hair2)
					}
					if runtime.GOOS == "darwin" {
						setting(i18n.T("菜单栏图标"), i18n.T("在 macOS 菜单栏中快速查看集群资源。"), func() {
							settingChoice(func() {
								option(i18n.T("显示"), !a.Panel.Hidden, func() { a.setMenuHidden(false) })
								option(i18n.T("隐藏"), a.Panel.Hidden, func() { a.setMenuHidden(true) })
							})
						})
						ui.Box(c).Height(1).Background(p.Hair2)
					}
					setting(i18n.T("资源利用率采样间隔"), i18n.T("调整后立即生效，保留已有采样记录。"), func() {
						settingChoice(func() {
							for i, label := range []string{i18n.T("15 秒"), i18n.T("30 秒"), i18n.T("1 分钟"), i18n.T("2 分钟"), i18n.T("5 分钟")} {
								interval := service.SampleIntervals[i]
								option(label, a.SampleInterval == interval, func() { a.setSampleInterval(interval) })
							}
						})
					})
				})
				group(i18n.T("集群与数据"), kit.FigContext, func() {
					name, _, _ := a.connection(p)
					setting(i18n.T("集群配置"), i18n.T("当前集群 · ")+name, func() {
						kit.Btn(c, p, i18n.T("选择 kubeconfig…")).OnClick(a.chooseKubeconfig)
						back := kit.Btn(c, p, i18n.T("返回启动页")).Disabled(a.PodAction.Busy || a.detecting).OnClick(a.returnToWelcome)
						if len(a.Forwards.Sessions) > 0 {
							back.Disabled(true).Tooltip(i18n.T("请先停止端口转发"))
						}
					})
					if a.loadErr != "" {
						ui.Text(c, a.loadErr).FontSize(12).TextColor(p.Signal).Padding(0, 0, 12, 0)
					}
					ui.Box(c).Height(1).Background(p.Hair2)
					setting(i18n.T("本地缓存"), i18n.T("清除配置路径、资源缓存和指标历史。保留当前连接和原配置文件，下次启动时重新选择。"), func() {
						kit.Btn(c, p, i18n.T("清除缓存")).Disabled(a.Refreshing).OnClick(a.ClearCache)
					})
				})
				group(i18n.T("系统通知"), kit.FigBell, func() {
					setting(i18n.T("通知等级"), a.Notifications.modeHint(), func() {
						settingChoice(func() {
							option(i18n.T("全部"), a.Notifications.Mode == service.NotifyAll, func() { a.SetNotificationMode(service.NotifyAll) })
							option(i18n.T("警告及以上"), a.Notifications.Mode == service.NotifyWarnings, func() { a.SetNotificationMode(service.NotifyWarnings) })
							option(i18n.T("仅严重"), a.Notifications.Mode == service.NotifyCritical, func() { a.SetNotificationMode(service.NotifyCritical) })
							option(i18n.T("关闭"), a.Notifications.Mode == service.NotifyOff, func() { a.SetNotificationMode(service.NotifyOff) })
						})
					})
					ui.Box(c).Height(1).Background(p.Hair2)
					var permissionControls func()
					if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
						permissionControls = func() {
							kit.Btn(c, p, i18n.T("系统设置")).OnClick(a.openNotificationSettings)
						}
					}
					setting(i18n.T("系统权限"), a.notificationHint(), permissionControls)
				})
				group(i18n.T("软件更新"), kit.FigUpdate, func() {
					hint, isErr, isAvail := a.UpdateStatusHint()
					ui.Row(c).Gap(16).AlignItems(ui.Center).Padding(15, 0).Children(func() {
						ui.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
							ui.Text(c, i18n.T("版本与更新")).FontSize(14).FontWeight(600).TextColor(p.Ink)
							col := p.Mute
							if isErr {
								col = p.Signal
							} else if isAvail {
								col = p.Accent
							}
							ui.Text(c, hint).FontSize(12).TextColor(col)
						})
						ui.Row(c).Shrink(0).Gap(8).Children(func() {
							if a.Update.LastResult.HasUpdate && a.Update.LastResult.Latest != nil {
								kit.PrimaryBtn(c, p, i18n.T("查看更新")).OnClick(func() { a.Update.ModalOpen = true })
							}
							checkLabel := i18n.T("检查更新")
							if a.Update.checking {
								checkLabel = i18n.T("检查中…")
							}
							kit.Btn(c, p, checkLabel).Disabled(a.Update.checking).OnClick(func() { a.CheckForUpdates(true) })
							kit.Btn(c, p, i18n.T("Release 页面")).OnClick(func() { a.openExternalURL(a.releasesPageURL()) })
						})
					})
					ui.Box(c).Height(1).Background(p.Hair2)
					setting(i18n.T("启动时自动检查"), i18n.T("每次启动应用时静默检查 GitHub Release 新版本。"), func() {
						settingChoice(func() {
							option(i18n.T("开启"), a.Update.AutoCheck, func() { a.SetAutoUpdate(true) })
							option(i18n.T("关闭"), !a.Update.AutoCheck, func() { a.SetAutoUpdate(false) })
						})
					})
					ui.Box(c).Height(1).Background(p.Hair2)
					setting(i18n.T("包含预发布版本"), i18n.T("开启后同时检查 beta / rc 等预发布（Pre-release）版本。"), func() {
						settingChoice(func() {
							option(i18n.T("关闭"), !a.Update.IncludePrerelease, func() { a.SetIncludePrerelease(false) })
							option(i18n.T("开启"), a.Update.IncludePrerelease, func() { a.SetIncludePrerelease(true) })
						})
					})
				})
			})
			kit.ScrollEdgeTop(c, p, 20)
		})
	})
}

func (a *App) setCloseQuits(quits bool) {
	if a.closeQuits == quits {
		return
	}
	a.closeQuits = quits
	if a.CacheFile != "" && service.SaveSetting(a.CacheFile+".closequits", strconv.FormatBool(quits)) != nil {
		a.Notice = i18n.T("关闭按钮设置已生效，但无法保存")
	}
}

func (a *App) setSampleInterval(interval time.Duration) {
	if a.SampleInterval == interval {
		return
	}
	a.SampleInterval = interval
	if a.MetricsCancel != nil {
		a.MetricsCancel()
		a.MetricsCancel = nil
	}
	if a.CacheFile != "" {
		if err := service.SaveSetting(a.CacheFile+".interval", interval.String()); err != nil {
			a.desktop("/settings", i18n.T("采样间隔已生效，但无法保存设置"), service.LevelWarning)
			a.Notice = i18n.T("采样间隔已生效，但无法保存设置")
		}
	}
}

func (a *App) ClearCache() {
	if a.CacheFile != "" {
		if err := os.RemoveAll(filepath.Join(filepath.Dir(a.CacheFile), "metrics")); err != nil {
			a.desktop("/settings", i18n.T("清除采样缓存失败"), service.LevelWarning)
			a.Notice = i18n.T("清除采样缓存失败：") + err.Error()
			return
		}
		if err := os.Remove(a.CacheFile); err != nil && !os.IsNotExist(err) {
			a.desktop("/settings", i18n.T("清除缓存失败"), service.LevelWarning)
			a.Notice = i18n.T("清除缓存失败：") + err.Error()
			return
		}
	}
	a.clustersLoaded = false
	a.resetData()
	a.desktop("/settings", i18n.T("缓存已清除"), service.LevelInfo)
	a.Notice = i18n.T("缓存已清除")
}

func (a *App) languagePicker(c *ui.Context, p *kit.Palette) {
	ui.Text(c, i18n.T("语言")).FontSize(12).TextColor(p.Mute).AlignSelf(ui.Center).Margin(0, 10, 0, 0)
	current := i18n.Current()
	if kit.DisplayDropDown(c, p, &current, i18n.Codes(), i18n.T("语言"), i18n.Name, true).Changed() {
		a.setLanguage(current)
	}
}

func (a *App) setLanguage(code string) {
	i18n.Set(code)
	a.updateMenu()
	if a.CacheFile != "" {
		if err := service.SaveSetting(a.CacheFile+".language", i18n.Current()); err != nil {
			a.Notice = i18n.T("语言已切换，但无法保存设置")
		}
	}
}
