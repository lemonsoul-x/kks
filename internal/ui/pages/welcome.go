package pages

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"kks/internal/i18n"
	"kks/internal/service"
	"kks/internal/ui/kit"
)

// WelcomeProps 传入欢迎页所需的配置发现状态与操作回调。
type WelcomeProps struct {
	Progress        float32
	LocalConfigs    []service.LocalConfig
	Detecting       bool
	Connecting      bool
	Locked          bool
	StartupError    string
	HasCacheFile    bool
	RenderLangPick  func(c *ui.Context, p *kit.Palette)
	OnConnectConfig func(path string)
	OnChooseConfig  func()
	OnDemo          func()
}

// RenderWelcome 渲染启动引导页。
func RenderWelcome(c *ui.Context, p *kit.Palette, props WelcomeProps) {
	useGlass := kit.UseGlass(c)
	cardRadius := kit.CardRadius(c)
	bar := c.TitleBar()
	ui.Row(c).Height(max(bar.Height, 54)).Shrink(0).Padding(0, max(bar.Right+8, 24), 0, max(bar.Left+8, 20)).AlignItems(ui.Center).DragWindow().Children(func() {
		ui.Text(c, "KKS").FontSize(15).FontWeight(700).TextColor(p.Ink)
		ui.Box(c).Grow(1)
		if props.RenderLangPick != nil {
			props.RenderLangPick(c, p)
		}
	})
	body := ui.Column(c).Grow(1).Padding(0, 0, 54, 0).AlignItems(ui.Center).Justify(ui.Center).Gap(18)
	target := float32(0)
	if len(props.LocalConfigs) > 0 {
		target = 1
	}
	show := body.AnimateTo("发现配置", target, kit.PageMotion)
	body.Children(func() {
		ui.Image(c, kit.Mascot.SVG(p)).Size(94, 94).Shrink(0).Label(i18n.T("集群核心"))
		ui.Column(c).AlignItems(ui.Center).Gap(9).Children(func() {
			ui.Text(c, i18n.T("连接你的集群")).FontSize(30).FontWeight(700).TextColor(p.Ink)
			hint := i18n.T("选择可信的 kubeconfig 文件，查看集群资源与运行状态。")
			if len(props.LocalConfigs) > 0 {
				hint = i18n.T("已在本机找到以下配置，请选择你信任的连接。")
			}
			if props.Detecting {
				hint = i18n.T("正在查找本机配置…")
			}
			if props.Connecting {
				hint = i18n.T("正在加载集群资源…")
			}
			ui.Text(c, hint).FontSize(14).TextColor(p.Ink2)
		})
		if len(props.LocalConfigs) > 0 {
			height := float32(min(len(props.LocalConfigs), 2)*68 - 8)
			ui.Scroll(c).Width(440).Height(height*show).Margin(0, 0, -18*(1-show), 0).Opacity(show).Gap(8).Children(func() {
				for i, cfg := range props.LocalConfigs {
					if name, ok := strings.CutPrefix(cfg.Name, "上次使用 · "); ok {
						cfg.Name = i18n.T("上次使用 · ") + name
					}
					delay := .18 + .14*float32(min(i, 3))
					reveal := max(0, (props.Progress-delay)/(1-delay))
					slot := ui.Column(c.Key(cfg.Path)).Height(60).Shrink(0).Padding(2, 0, 0, 0)
					var hoverTarget float32
					if !props.Locked && slot.Hovered() {
						hoverTarget = 1
					}
					hover := slot.AnimateTo("悬停", hoverTarget, ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.EaseOut})
					slot.Children(func() {
						row := ui.Row(c).Grow(1).AlignItems(ui.Center).Padding(0, 14).Gap(12).Background(p.Card).Radius(cardRadius).
							Border(1, p.Hair2.Mix(p.Mute, .35*hover)).Shadow(0, 2, 6, 0, ui.RGBA(0, 0, 0, .10*hover))
						row.Opacity(reveal).Translate(0, 12*(1-reveal)-2*hover).Children(func() {
							kit.FigContext.Draw(c, p, 20)
							ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
								kit.Clip(ui.Text(c, cfg.Name).FontSize(14).FontWeight(600).TextColor(p.Ink)).Tooltip(cfg.Name)
								kit.Clip(ui.Text(c, cfg.Path).FontSize(12).TextColor(p.Mute)).Tooltip(cfg.Path)
							})
							path := cfg.Path
							kit.Btn(c, p, i18n.T("直接连接")).Disabled(props.Locked).Label(i18n.T("直接连接 ") + cfg.Name).OnClick(func() {
								if props.OnConnectConfig != nil {
									props.OnConnectConfig(path)
								}
							})
						})
					})
				}
			})
		}
		if props.StartupError != "" {
			ui.Text(c, i18n.T(props.StartupError)).FontSize(13).TextColor(p.Warn)
		}
		ui.Row(c).Opacity(max(0, (props.Progress-.4)/.6)).Translate(0, 14*(1-props.Progress)).Gap(12).AlignItems(ui.Center).Children(func() {
			if useGlass {
				b := ui.ButtonBase(c).Padding(11, 22).Radius(22).TextColor(p.OnAccent).Label(i18n.T("选择配置文件")).Disabled(props.Locked).OnClick(props.OnChooseConfig)
				bg := p.Accent
				if b.Hovered() {
					bg = bg.Mix(p.Ink, .10)
				}
				b.Background(bg).Border(1, ui.RGBA(255, 255, 255, .28)).
					Shadow(0, 4, 14, 0, p.Accent.Alpha(.26)).
					Transition(ui.ElementTransition{Colors: true}).Children(func() {
					ui.Text(c, i18n.T("选择配置文件")).FontSize(14).FontWeight(600)
				})
				demo := kit.ChromeGlassSurface(p, ui.ButtonBase(c).Padding(11, 20).TextColor(p.Ink).Label(i18n.T("体验演示")).Disabled(props.Locked).OnClick(props.OnDemo), 22)
				if demo.Hovered() {
					if p.Dark {
						demo.Background(ui.RGBA(255, 255, 255, .14))
					} else {
						demo.Background(ui.RGBA(255, 255, 255, .86))
					}
				}
				demo.Children(func() {
					ui.Text(c, i18n.T("体验演示")).FontSize(14).FontWeight(500)
				})
			} else {
				b := ui.ButtonBase(c).Padding(11, 20).Radius(8).TextColor(p.OnAccent).Label(i18n.T("选择配置文件")).Disabled(props.Locked).OnClick(props.OnChooseConfig)
				bg := p.Accent
				if b.Hovered() {
					bg = bg.Mix(p.Ink, .12)
				}
				b.Background(bg).Transition(ui.ElementTransition{Colors: true}).Children(func() {
					ui.Text(c, i18n.T("选择配置文件")).FontSize(14).FontWeight(600)
				})
				kit.Btn(c, p, i18n.T("体验演示")).Padding(11, 18).Disabled(props.Locked).OnClick(props.OnDemo)
			}
		})
		if props.HasCacheFile {
			ui.Text(c, i18n.T("仅在本机记住文件路径，下次启动时自动加载。")).FontSize(12).TextColor(p.Mute)
		}
	})
}
