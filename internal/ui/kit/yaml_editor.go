package kit

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"kks/internal/i18n"
)

// YAMLEditorConfig 配置统一 YAML 在线编辑器（Pod 与通用资源编辑共用）。
type YAMLEditorConfig struct {
	Title        string
	EditorKey    string
	EditorLabel  string
	Draft        *string
	Original     string
	Focus        *ui.Handle
	Highlighter  *YAMLHighlighter
	BusyLabel    string
	Checked      bool
	Errors       []string
	ErrorTitle   string
	SuccessNote  string
	BannerHidden bool
	OnDismiss    func()
	CheckLabel   string
	CheckTip     string
	ErrorTag     string
	CheckedTag   string
	ResetTip     string
	Demo         bool
	ApplyTip     string
	OnCancel     func()
	OnReset      func()
	OnCheck      func()
	OnApply      func()
}

// YAMLEditorPanel 渲染统一的 YAML 编辑工具栏、校验反馈横幅与语法高亮编辑器。
func YAMLEditorPanel(c *ui.Context, p *Palette, cfg YAMLEditorConfig) {
	busy := cfg.BusyLabel != ""
	disabled := busy || strings.TrimSpace(*cfg.Draft) == ""
	if c.Shortcut(ui.Cmd, ui.KeyS) && !disabled {
		if cfg.Demo {
			cfg.OnCheck()
		} else {
			cfg.OnApply()
		}
	}
	if cfg.Demo {
		cfg.ApplyTip = i18n.T("演示模式不执行集群操作")
	}
	dirty := *cfg.Draft != cfg.Original
	errTag := cfg.ErrorTag
	if errTag == "" {
		errTag = i18n.T("校验未通过")
	}
	okTag := cfg.CheckedTag
	if okTag == "" {
		okTag = i18n.T("校验通过")
	}
	checkLabel := cfg.CheckLabel
	if checkLabel == "" {
		checkLabel = i18n.T("校验")
	}

	ui.Row(c).Gap(8).Padding(10, DiagnosticInset, 10, DiagnosticInset).
		BorderWidth(0, 0, 1, 0).BorderColor(p.Hair2).
		AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Grow(1).MinWidth(0).Children(func() {
			ui.Text(c, cfg.Title).FontSize(12).FontWeight(600).TextColor(p.Ink).NoWrap()
			switch {
			case busy:
				ui.Text(c, cfg.BusyLabel).FontSize(11).TextColor(p.Mute).NoWrap()
			case len(cfg.Errors) > 0:
				Tag(c, p, errTag, p.Signal)
			case cfg.Checked:
				Tag(c, p, okTag, p.Good)
			case dirty:
				Tag(c, p, i18n.T("已修改"), p.Accent)
			default:
				ui.Text(c, i18n.T("未修改")).FontSize(11).TextColor(p.Mute).NoWrap()
			}
		})
		Btn(c, p, i18n.T("取消")).Disabled(busy).OnClick(cfg.OnCancel)
		resetBtn := Btn(c, p, i18n.T("重置")).Disabled(busy || !dirty).OnClick(cfg.OnReset)
		if cfg.ResetTip != "" {
			resetBtn.Tooltip(cfg.ResetTip)
		}
		checkBtn := Btn(c, p, checkLabel).Disabled(busy).OnClick(cfg.OnCheck)
		if cfg.CheckTip != "" {
			checkBtn.Tooltip(cfg.CheckTip)
		}
		applyBtn := PrimaryBtn(c, p, i18n.T("应用")).Disabled(disabled || cfg.Demo).OnClick(cfg.OnApply)
		if cfg.ApplyTip != "" {
			applyBtn.Tooltip(cfg.ApplyTip)
		}
	})

	if !cfg.BannerHidden {
		switch {
		case len(cfg.Errors) > 0:
			ui.Column(c).Gap(6).Padding(8, DiagnosticInset).Shrink(0).
				Background(p.Card.Mix(p.Signal, .09)).
				BorderWidth(0, 0, 1, 0).BorderColor(p.Signal.Alpha(.28)).Children(func() {
				if cfg.ErrorTitle != "" || cfg.OnDismiss != nil {
					title := cfg.ErrorTitle
					if title == "" {
						title = i18n.T("校验未通过")
					}
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, title).FontSize(12).FontWeight(600).TextColor(p.Signal).Grow(1).MinWidth(0)
						if cfg.OnDismiss != nil {
							if IconBtn(c, p, i18n.T("关闭错误提示"), func(col ui.Color) { ui.Text(c, "×").FontSize(15).TextColor(col) }).Clicked() {
								cfg.OnDismiss()
							}
						}
					})
				}
				ui.Scroll(c).MaxHeight(140).Gap(4).Selectable().Children(func() {
					for _, msg := range cfg.Errors {
						ui.Text(c, "• "+msg).Font(CodeFont).FontSize(11).LineHeight(1.45).TextColor(p.Ink2)
					}
				})
			})
		case cfg.Checked && cfg.SuccessNote != "":
			ui.Row(c).Gap(8).Padding(6, DiagnosticInset).Shrink(0).AlignItems(ui.Center).
				Background(p.Card.Mix(p.Good, .08)).
				BorderWidth(0, 0, 1, 0).BorderColor(p.Good.Alpha(.25)).Children(func() {
				Dot(c, p.Good)
				ui.Text(c, cfg.SuccessNote).FontSize(12).TextColor(p.Good).Grow(1).MinWidth(0).SingleLine().Tooltip(cfg.SuccessNote)
				if cfg.OnDismiss != nil {
					if IconBtn(c, p, i18n.T("关闭校验提示"), func(col ui.Color) { ui.Text(c, "×").FontSize(15).TextColor(col) }).Clicked() {
						cfg.OnDismiss()
					}
				}
			})
		}
	}

	ranges := cfg.Highlighter.RangesFor(*cfg.Draft, p)
	c.Key(cfg.EditorKey)
	ta := ui.TextAreaBase(c, cfg.Draft).
		Grow(1).MinHeight(0).MinWidth(0).
		Padding(10, DiagnosticInset, 16, DiagnosticInset).
		Font(CodeFont).FontSize(11.5).LineHeight(1.5).TextColor(p.Ink2).
		NoWrap().
		TextRanges(ranges...).
		Label(cfg.EditorLabel).
		Disabled(busy)
	if cfg.Focus != nil {
		ta.Bind(cfg.Focus)
	}
}

// YAMLDiffConfirmConfig 配置 YAML 应用前的行级 Diff 二次确认弹窗。
type YAMLDiffConfirmConfig struct {
	Open         *bool
	Title        string
	Message      string
	DiffLines    []DiffLine
	ConfirmLabel string
	Danger       bool
	OnCancel     func()
	OnConfirm    func()
}

// YAMLDiffConfirmDialog 渲染带 Diff 预览的统一确认弹窗。
func YAMLDiffConfirmDialog(c *ui.Context, p *Palette, cfg YAMLDiffConfirmConfig) {
	if cfg.Open == nil || !*cfg.Open {
		return
	}
	ui.DialogBase(c, cfg.Open, func(back, panel ui.Element) {
		StyleModalDialog(c, p, back, panel, 640)
		ui.Text(c, cfg.Title).FontSize(16).FontWeight(700).TextColor(p.Ink)
		ui.Text(c, cfg.Message).FontSize(12.5).LineHeight(1.45).TextColor(p.Ink2)
		DiffPreviewBox(c, p, cfg.DiffLines)
		ui.Row(c).Justify(ui.End).Gap(8).Padding(4, 0, 0, 0).Children(func() {
			Btn(c, p, i18n.T("取消")).OnClick(func() {
				*cfg.Open = false
				if cfg.OnCancel != nil {
					cfg.OnCancel()
				}
			})
			confirm := PrimaryBtn(c, p, cfg.ConfirmLabel)
			if cfg.Danger {
				confirm.Background(p.Signal).Border(1, p.Signal)
			}
			confirm.OnClick(func() {
				*cfg.Open = false
				if cfg.OnConfirm != nil {
					cfg.OnConfirm()
				}
			})
		})
	})
}
