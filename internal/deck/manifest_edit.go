package deck

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"kks/internal/domain"
	"kks/internal/i18n"
	"kks/internal/k8s"
	"kks/internal/ui/kit"
)

func toKitDiffLines(lines []k8s.DiffLine) []kit.DiffLine {
	out := make([]kit.DiffLine, len(lines))
	for i, ln := range lines {
		out[i] = kit.DiffLine{Kind: kit.DiffKind(ln.Kind), Text: ln.Text}
	}
	return out
}

// objectYAMLPanel 是 Deployment / Node 等标准对象共用的 YAML 查看与在线编辑面板。
func (a *App) objectYAMLPanel(c *ui.Context, p *kit.Palette, kind, ns, name string, raw string) {
	editKey := kind + "/" + ns + "/" + name
	if a.ResEdit.Active && a.ResEdit.Key == editKey {
		a.resourceYAMLEditPanel(c, p)
		return
	}
	ui.Row(c).Gap(8).Padding(10, kit.DiagnosticInset, 10, kit.DiagnosticInset).
		BorderWidth(0, 0, 1, 0).BorderColor(p.Hair2).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, kind+" YAML").FontSize(12).FontWeight(600).TextColor(p.Mute).Grow(1)
		if kit.Btn(c, p, i18n.T("复制 YAML")).Clicked() {
			c.WriteClipboard(raw)
			a.Notice = i18n.T("YAML 已复制")
		}
		kit.Btn(c, p, i18n.T("编辑")).OnClick(func() {
			a.BeginResourceYAMLEdit(c, kind, ns, name, raw, nil)
		})
	})
	a.yamlView(c, p, raw, "")
}

// 编辑后立即废弃上次校验，改回原文也需要重新校验。
type yamlCheck struct {
	Draft, note string
}

func (v *yamlCheck) valid(draft string) bool {
	if v.Draft != draft {
		*v = yamlCheck{}
	}
	return v.Draft != ""
}

type YAMLEditor struct {
	Active, Confirm      bool
	Key, original, Draft string
	focus                ui.Handle
	hl                   kit.YAMLHighlighter
	Check                yamlCheck
	Errors               []string
	busyLabel            string
	seq                  uint64
}

func (e *YAMLEditor) start(label string) uint64 {
	e.seq++
	e.busyLabel = label
	return e.seq
}

// 关闭编辑器或发起新请求后，旧回调不能改写当前草稿。
func (e *YAMLEditor) finish(seq uint64) bool {
	if !e.Active || e.seq != seq {
		return false
	}
	e.busyLabel = ""
	return true
}

func (e *YAMLEditor) panel(c *ui.Context, p *kit.Palette, cfg kit.YAMLEditorConfig) {
	cfg.Draft, cfg.Original = &e.Draft, e.original
	cfg.Focus, cfg.Highlighter = &e.focus, &e.hl
	cfg.BusyLabel, cfg.Errors = e.busyLabel, e.Errors
	cfg.Checked = e.Check.valid(e.Draft)
	if cfg.Checked {
		cfg.SuccessNote += e.Check.note
	}
	kit.YAMLEditorPanel(c, p, cfg)
}

type resourceYAMLEditState struct {
	YAMLEditor
	kind, namespace, name string
	diffLines             []k8s.DiffLine
	onApplied             func()
}

func (a *App) BeginResourceYAMLEdit(c *ui.Context, kind, ns, name, rawYAML string, onApplied func()) {
	editable := k8s.EditableResourceYAML(rawYAML)
	a.ResEdit = resourceYAMLEditState{
		YAMLEditor: YAMLEditor{Active: true, Key: kind + "/" + ns + "/" + name, original: editable, Draft: editable, seq: a.ResEdit.seq + 1},
		kind:       kind, namespace: ns, name: name,
		onApplied: onApplied,
	}
	if c != nil {
		a.ResEdit.focus.Focus(c)
	}
}

func (a *App) cancelResourceYAMLEdit() {
	a.ResEdit = resourceYAMLEditState{YAMLEditor: YAMLEditor{seq: a.ResEdit.seq + 1}}
}

// resourceYAMLEditPanel 渲染通用资源 YAML 编辑器（语法高亮、服务端 Dry-Run 与 Diff 确认应用）。
func (a *App) resourceYAMLEditPanel(c *ui.Context, p *kit.Palette) {
	st := &a.ResEdit
	st.panel(c, p, kit.YAMLEditorConfig{
		Title:       i18n.T("编辑") + " " + st.kind + " YAML",
		EditorKey:   "res-yaml-editor:" + st.Key,
		EditorLabel: i18n.T("编辑资源 YAML"),
		CheckTip:    i18n.T("执行语法与服务端 Dry-Run 校验"),
		ApplyTip:    i18n.T("校验通过后预览变更差异并应用到集群 · ⌘S"),
		OnCancel:    a.cancelResourceYAMLEdit,
		OnReset: func() {
			st.Draft = st.original
			st.Check = yamlCheck{}
			st.Errors = nil
		},
		OnCheck: func() { a.checkResourceYAML(false) },
		OnApply: func() { a.checkResourceYAML(true) },
	})
}

func (a *App) checkResourceYAML(openConfirm bool) {
	st := &a.ResEdit
	if st.busyLabel != "" {
		return
	}
	draft := st.Draft
	st.Errors = nil
	st.Check = yamlCheck{}
	if _, err := k8s.ParseManifestDocuments(draft); err != nil {
		st.Errors = domain.SplitErrorLines(err.Error())
		return
	}
	ns := st.namespace
	seq := st.start(i18n.T("正在执行服务端校验…"))
	a.RunClusterTask(20*time.Second, func(ctx context.Context, client k8s.ClusterClient) func() {
		_, err := k8s.ApplyManifestYAML(ctx, client, ns, draft, true)
		return func() {
			if !st.finish(seq) {
				return
			}
			if err != nil {
				a.ResEdit.Errors = domain.SplitErrorLines(err.Error())
				return
			}
			a.ResEdit.Check = yamlCheck{draft, i18n.T("服务端 Dry-Run 校验通过")}
			if openConfirm {
				a.ResEdit.diffLines = k8s.YAMLDiff(a.ResEdit.original, draft)
				a.ResEdit.Confirm = true
			}
		}
	})
}

func (a *App) confirmResourceYAMLApply(c *ui.Context, p *kit.Palette) {
	st := &a.ResEdit
	if !st.Confirm {
		return
	}
	clusterName := ""
	if a.Client != nil {
		clusterName = a.Client.Config().Name
	}
	target := st.kind + "/" + st.name
	if st.namespace != "" {
		target = st.kind + " · " + st.namespace + "/" + st.name
	}
	added, removed := k8s.YAMLChangeStats(st.original, st.Draft)
	kit.YAMLDiffConfirmDialog(c, p, kit.YAMLDiffConfirmConfig{
		Open:         &st.Confirm,
		Title:        fmt.Sprintf(i18n.T("确认应用变更 · %s"), clusterName),
		Message:      fmt.Sprintf(i18n.T("%s · +%d / -%d 行（服务端 Dry-Run 已通过）"), target, added, removed),
		DiffLines:    toKitDiffLines(st.diffLines),
		ConfirmLabel: i18n.T("确认应用"),
		OnConfirm:    func() { a.executeResourceYAMLApply() },
	})
}

func (a *App) executeResourceYAMLApply() {
	st := &a.ResEdit
	draft, ns, key, onApplied := st.Draft, st.namespace, st.Key, st.onApplied
	seq := st.start(i18n.T("正在应用到集群…"))
	a.RunClusterTask(30*time.Second, func(ctx context.Context, client k8s.ClusterClient) func() {
		items, err := k8s.ApplyManifestYAML(ctx, client, ns, draft, false)
		return func() {
			a.recordAudit(key, "应用 YAML", err)
			if !st.finish(seq) {
				return
			}
			if err != nil {
				a.ResEdit.Errors = domain.SplitErrorLines(err.Error())
				a.Notice = i18n.T("应用 YAML 失败：") + domain.FirstLine(err.Error())
				return
			}
			a.cancelResourceYAMLEdit()
			if len(items) > 0 {
				a.Notice = i18n.T("已应用：") + items[0].Summary()
			} else {
				a.Notice = i18n.T("YAML 已应用")
			}
			a.RefreshResources(false)
			if onApplied != nil {
				onApplied()
			}
		}
	})
}

// ============ 全局「应用 YAML / 创建资源」弹窗 ============

type ApplyYAMLModalState struct {
	Open         bool
	namespace    string
	Draft        string
	focus        ui.Handle
	busy         bool
	busyLabel    string
	Checked      bool
	checkedDraft string
	Items        []k8s.ManifestApplyItem
	Errors       []string

	hl kit.YAMLHighlighter
}

func (a *App) OpenApplyYAMLModal(c *ui.Context) {
	ns := a.OverviewNamespace
	if ns == "" || ns == AllNamespaces {
		ns = "default"
		if a.Client != nil && a.Client.Config().Namespace != "" {
			ns = a.Client.Config().Namespace
		}
	}
	a.ApplyModal = ApplyYAMLModalState{
		Open:      true,
		namespace: ns,
		Draft:     a.ApplyModal.Draft,
	}
	if c != nil {
		a.ApplyModal.focus.Focus(c)
	}
}

func (a *App) applyYAMLModal(c *ui.Context, p *kit.Palette) {
	st := &a.ApplyModal
	if !st.Open {
		return
	}
	ui.DialogBase(c, &st.Open, func(back, panel ui.Element) {
		kit.StyleModalDialog(c, p, back, panel, 720)
		if st.Checked && st.Draft != st.checkedDraft {
			st.Checked = false
			st.Items = nil
		}
		ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				ui.Text(c, i18n.T("应用 YAML 清单")).FontSize(16).FontWeight(700).TextColor(p.Ink)
				ui.Text(c, i18n.T("支持单资源或多文档（--- 分隔），直接通过 Server-Side Apply 创建或更新资源。")).FontSize(12).TextColor(p.Mute)
			})
			kit.Btn(c, p, i18n.T("导入文件…")).Disabled(st.busy).OnClick(func() { a.pickYAMLFileForApply() })
		})
		ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Text(c, i18n.T("默认命名空间")).FontSize(12).TextColor(p.Ink2)
			nsOpts := []string{"default"}
			for _, ns := range a.Namespaces {
				if ns.Name != "default" {
					nsOpts = append(nsOpts, ns.Name)
				}
			}
			kit.DropDown(c, p, &st.namespace, nsOpts, i18n.T("默认命名空间"))
			ui.Box(c).Grow(1)
			if st.busy {
				ui.Text(c, st.busyLabel).FontSize(12).TextColor(p.Mute)
			}
		})
		ranges := st.hl.RangesFor(st.Draft, p)
		ui.Column(c).Height(300).Radius(9).Background(p.Card).Border(1, p.Hair2).Clip().Children(func() {
			c.Key("apply-yaml-modal-editor")
			ui.TextAreaBase(c, &st.Draft).
				Grow(1).MinHeight(0).Padding(10, 12).
				Font(kit.CodeFont).FontSize(11.5).LineHeight(1.5).TextColor(p.Ink2).
				NoWrap().
				TextRanges(ranges...).
				Placeholder("apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: example-config\ndata:\n  key: value").
				Label(i18n.T("YAML 清单内容")).
				Disabled(st.busy).
				Bind(&st.focus)
		})
		if len(st.Errors) > 0 {
			ui.Column(c).Gap(4).Padding(8, 12).Radius(8).Background(p.Card.Mix(p.Signal, .08)).Border(1, p.Signal.Alpha(.28)).Children(func() {
				for _, msg := range st.Errors {
					ui.Text(c, "• "+msg).Font(kit.CodeFont).FontSize(11).TextColor(p.Signal)
				}
			})
		} else if st.Checked && len(st.Items) > 0 {
			ui.Column(c).Gap(4).Padding(8, 12).Radius(8).Background(p.Card.Mix(p.Good, .08)).Border(1, p.Good.Alpha(.28)).Children(func() {
				ui.Text(c, fmt.Sprintf(i18n.T("服务端 Dry-Run 通过，将处理 %d 个资源："), len(st.Items))).FontSize(12).FontWeight(600).TextColor(p.Good)
				for _, it := range st.Items {
					ui.Text(c, "• "+it.Summary()+" → "+it.Action).Font(kit.CodeFont).FontSize(11).TextColor(p.Ink2)
				}
			})
		}
		ui.Row(c).Justify(ui.End).Gap(8).Padding(2, 0, 0, 0).Children(func() {
			kit.Btn(c, p, i18n.T("取消")).Disabled(st.busy).OnClick(func() { st.Open = false })
			kit.Btn(c, p, i18n.T("预检 (Dry-Run)")).Disabled(st.busy || strings.TrimSpace(st.Draft) == "").OnClick(func() {
				a.runApplyYAMLModal(true)
			})
			kit.PrimaryBtn(c, p, i18n.T("应用到集群")).Disabled(st.busy || strings.TrimSpace(st.Draft) == "").Tooltip(i18n.T("直接将清单应用到当前集群")).OnClick(func() {
				a.runApplyYAMLModal(false)
			})
		})
	})
}

func (a *App) pickYAMLFileForApply() {
	if a.win == nil {
		return
	}
	win, client := a.win, a.Client
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:  win,
			Title:   i18n.T("选择 YAML 文件"),
			Filters: []mygo.FileFilter{{Name: "YAML", Extensions: []string{"yaml", "yml"}}},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		raw, readErr := os.ReadFile(paths[0])
		win.Update(func() {
			if a.Client != client || !a.ApplyModal.Open {
				return
			}
			if readErr != nil {
				a.ApplyModal.Errors = []string{i18n.T("读取文件失败：") + readErr.Error()}
				return
			}
			a.ApplyModal.Draft = string(raw)
			a.ApplyModal.Errors = nil
			a.ApplyModal.Checked = false
			a.ApplyModal.Items = nil
		})
	}()
}

func (a *App) runApplyYAMLModal(dryRun bool) {
	st := &a.ApplyModal
	st.Errors = nil
	st.Checked = false
	st.Items = nil
	if _, err := k8s.ParseManifestDocuments(st.Draft); err != nil {
		st.Errors = domain.SplitErrorLines(err.Error())
		return
	}
	draft, ns := st.Draft, st.namespace
	st.busy = true
	if dryRun {
		st.busyLabel = i18n.T("正在执行服务端 Dry-Run 校验…")
	} else {
		st.busyLabel = i18n.T("正在应用清单到集群…")
	}
	a.RunClusterTask(30*time.Second, func(ctx context.Context, client k8s.ClusterClient) func() {
		items, applyErr := k8s.ApplyManifestYAML(ctx, client, ns, draft, dryRun)
		return func() {
			a.ApplyModal.busy = false
			a.ApplyModal.busyLabel = ""
			if applyErr != nil {
				a.ApplyModal.Errors = domain.SplitErrorLines(applyErr.Error())
				if !dryRun {
					a.recordAudit(ns+"/manifest", "应用 YAML 清单", applyErr)
				}
				return
			}
			if dryRun {
				a.ApplyModal.Checked = true
				a.ApplyModal.checkedDraft = draft
				a.ApplyModal.Items = items
				return
			}
			for _, it := range items {
				a.recordAudit(it.Summary(), "应用 YAML 清单", nil)
			}
			a.ApplyModal.Open = false
			a.ApplyModal.Draft = ""
			a.ApplyModal.Items = nil
			a.Notice = fmt.Sprintf(i18n.T("已成功应用 %d 个资源"), len(items))
			a.RefreshResources(false)
			if a.Browser != nil {
				a.LoadBrowser(a.Browser.route, a.Browser.Kind, a.Browser.Namespace, a.Browser.Query)
			}
		}
	})
}
