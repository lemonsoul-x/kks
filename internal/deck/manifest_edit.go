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

// clusterBtn 构造受「演示模式」保护的集群写操作按钮（danger=true 时标红）。
func (a *app) clusterBtn(c *ui.Context, p *kit.Palette, label string, danger bool) ui.Element {
	b := kit.Btn(c, p, label).Disabled(a.demoMetrics())
	if danger {
		b.TextColor(p.Signal)
	}
	if a.demoMetrics() {
		b.Tooltip(i18n.T("演示模式不执行集群操作"))
	}
	return b
}

// objectYAMLPanel 是 Deployment / Node 等标准对象共用的 YAML 查看与在线编辑面板。
func (a *app) objectYAMLPanel(c *ui.Context, p *kit.Palette, kind, ns, name string, raw string) {
	editKey := kind + "/" + ns + "/" + name
	if a.resEdit.active && a.resEdit.key == editKey {
		a.resourceYAMLEditPanel(c, p)
		return
	}
	ui.Row(c).Gap(8).Padding(10, kit.DiagnosticInset, 10, kit.DiagnosticInset).
		BorderWidth(0, 0, 1, 0).BorderColor(p.Hair2).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, kind+" YAML").FontSize(12).FontWeight(600).TextColor(p.Mute).Grow(1)
		if kit.Btn(c, p, i18n.T("复制 YAML")).Clicked() {
			c.WriteClipboard(raw)
			a.notice = i18n.T("YAML 已复制")
		}
		kit.Btn(c, p, i18n.T("编辑")).OnClick(func() {
			a.beginResourceYAMLEdit(c, kind, ns, name, raw, nil)
		})
	})
	a.yamlView(c, p, raw, "")
}

// 编辑后立即废弃上次校验，改回原文也需要重新校验。
type yamlCheck struct {
	draft, note string
}

func (v *yamlCheck) valid(draft string) bool {
	if v.draft != draft {
		*v = yamlCheck{}
	}
	return v.draft != ""
}

type yamlEditor struct {
	active, confirm      bool
	key, original, draft string
	focus                ui.Handle
	hl                   kit.YAMLHighlighter
	check                yamlCheck
	errors               []string
	busyLabel            string
	seq                  uint64
}

func (e *yamlEditor) start(label string) uint64 {
	e.seq++
	e.busyLabel = label
	return e.seq
}

// 关闭编辑器或发起新请求后，旧回调不能改写当前草稿。
func (e *yamlEditor) finish(seq uint64) bool {
	if !e.active || e.seq != seq {
		return false
	}
	e.busyLabel = ""
	return true
}

func (e *yamlEditor) panel(c *ui.Context, p *kit.Palette, demo bool, cfg kit.YAMLEditorConfig) {
	cfg.Draft, cfg.Original = &e.draft, e.original
	cfg.Focus, cfg.Highlighter = &e.focus, &e.hl
	cfg.BusyLabel, cfg.Errors = e.busyLabel, e.errors
	cfg.Checked = e.check.valid(e.draft)
	if cfg.Checked {
		cfg.SuccessNote += e.check.note
	}
	cfg.Demo = demo
	kit.YAMLEditorPanel(c, p, cfg)
}

type resourceYAMLEditState struct {
	yamlEditor
	kind, namespace, name string
	diffLines             []k8s.DiffLine
	onApplied             func()
}

func (a *app) beginResourceYAMLEdit(c *ui.Context, kind, ns, name, rawYAML string, onApplied func()) {
	editable := k8s.EditableResourceYAML(rawYAML)
	a.resEdit = resourceYAMLEditState{
		yamlEditor: yamlEditor{active: true, key: kind + "/" + ns + "/" + name, original: editable, draft: editable, seq: a.resEdit.seq + 1},
		kind:       kind, namespace: ns, name: name,
		onApplied: onApplied,
	}
	if c != nil {
		a.resEdit.focus.Focus(c)
	}
}

func (a *app) cancelResourceYAMLEdit() {
	a.resEdit = resourceYAMLEditState{yamlEditor: yamlEditor{seq: a.resEdit.seq + 1}}
}

// resourceYAMLEditPanel 渲染通用资源 YAML 编辑器（语法高亮、服务端 Dry-Run 与 Diff 确认应用）。
func (a *app) resourceYAMLEditPanel(c *ui.Context, p *kit.Palette) {
	st := &a.resEdit
	st.panel(c, p, a.demoMetrics(), kit.YAMLEditorConfig{
		Title:       i18n.T("编辑") + " " + st.kind + " YAML",
		EditorKey:   "res-yaml-editor:" + st.key,
		EditorLabel: i18n.T("编辑资源 YAML"),
		CheckTip:    i18n.T("执行语法与服务端 Dry-Run 校验"),
		ApplyTip:    i18n.T("校验通过后预览变更差异并应用到集群 · ⌘S"),
		OnCancel:    a.cancelResourceYAMLEdit,
		OnReset: func() {
			st.draft = st.original
			st.check = yamlCheck{}
			st.errors = nil
		},
		OnCheck: func() { a.checkResourceYAML(false) },
		OnApply: func() { a.checkResourceYAML(true) },
	})
}

func (a *app) checkResourceYAML(openConfirm bool) {
	st := &a.resEdit
	if st.busyLabel != "" {
		return
	}
	draft := st.draft
	st.errors = nil
	st.check = yamlCheck{}
	if _, err := k8s.ParseManifestDocuments(draft); err != nil {
		st.errors = domain.SplitErrorLines(err.Error())
		return
	}
	if a.demoMetrics() {
		st.check = yamlCheck{draft, i18n.T("本地 YAML 格式校验通过（演示模式跳过服务端校验）")}
		return
	}
	ns := st.namespace
	seq := st.start(i18n.T("正在执行服务端校验…"))
	a.runClusterTask(20*time.Second, func(ctx context.Context, client k8s.ClusterClient) func() {
		_, err := k8s.ApplyManifestYAML(ctx, client, ns, draft, true)
		return func() {
			if !st.finish(seq) {
				return
			}
			if err != nil {
				a.resEdit.errors = domain.SplitErrorLines(err.Error())
				return
			}
			a.resEdit.check = yamlCheck{draft, i18n.T("服务端 Dry-Run 校验通过")}
			if openConfirm {
				a.resEdit.diffLines = k8s.YAMLDiff(a.resEdit.original, draft)
				a.resEdit.confirm = true
			}
		}
	})
}

func (a *app) confirmResourceYAMLApply(c *ui.Context, p *kit.Palette) {
	st := &a.resEdit
	if !st.confirm {
		return
	}
	clusterName := ""
	if a.client != nil {
		clusterName = a.client.Config().Name
	}
	target := st.kind + "/" + st.name
	if st.namespace != "" {
		target = st.kind + " · " + st.namespace + "/" + st.name
	}
	added, removed := k8s.YAMLChangeStats(st.original, st.draft)
	kit.YAMLDiffConfirmDialog(c, p, kit.YAMLDiffConfirmConfig{
		Open:         &st.confirm,
		Title:        fmt.Sprintf(i18n.T("确认应用变更 · %s"), clusterName),
		Message:      fmt.Sprintf(i18n.T("%s · +%d / -%d 行（服务端 Dry-Run 已通过）"), target, added, removed),
		DiffLines:    toKitDiffLines(st.diffLines),
		ConfirmLabel: i18n.T("确认应用"),
		OnConfirm:    func() { a.executeResourceYAMLApply() },
	})
}

func (a *app) executeResourceYAMLApply() {
	st := &a.resEdit
	draft, ns, key, onApplied := st.draft, st.namespace, st.key, st.onApplied
	seq := st.start(i18n.T("正在应用到集群…"))
	a.runClusterTask(30*time.Second, func(ctx context.Context, client k8s.ClusterClient) func() {
		items, err := k8s.ApplyManifestYAML(ctx, client, ns, draft, false)
		return func() {
			a.recordAudit(key, "应用 YAML", err)
			if !st.finish(seq) {
				return
			}
			if err != nil {
				a.resEdit.errors = domain.SplitErrorLines(err.Error())
				a.notice = i18n.T("应用 YAML 失败：") + domain.FirstLine(err.Error())
				return
			}
			a.cancelResourceYAMLEdit()
			if len(items) > 0 {
				a.notice = i18n.T("已应用：") + items[0].Summary()
			} else {
				a.notice = i18n.T("YAML 已应用")
			}
			a.refreshResources(false)
			if onApplied != nil {
				onApplied()
			}
		}
	})
}

// ============ 全局「应用 YAML / 创建资源」弹窗 ============

type applyYAMLModalState struct {
	open         bool
	namespace    string
	draft        string
	focus        ui.Handle
	busy         bool
	busyLabel    string
	checked      bool
	checkedDraft string
	items        []k8s.ManifestApplyItem
	errors       []string

	hl kit.YAMLHighlighter
}

func (a *app) openApplyYAMLModal(c *ui.Context) {
	ns := a.overviewNamespace
	if ns == "" || ns == allNamespaces {
		ns = "default"
		if a.client != nil && a.client.Config().Namespace != "" {
			ns = a.client.Config().Namespace
		}
	}
	a.applyModal = applyYAMLModalState{
		open:      true,
		namespace: ns,
		draft:     a.applyModal.draft,
	}
	if c != nil {
		a.applyModal.focus.Focus(c)
	}
}

func (a *app) applyYAMLModal(c *ui.Context, p *kit.Palette) {
	st := &a.applyModal
	if !st.open {
		return
	}
	ui.DialogBase(c, &st.open, func(back, panel ui.Element) {
		kit.StyleModalDialog(c, p, back, panel, 720)
		if st.checked && st.draft != st.checkedDraft {
			st.checked = false
			st.items = nil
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
		ranges := st.hl.RangesFor(st.draft, p)
		ui.Column(c).Height(300).Radius(9).Background(p.Card).Border(1, p.Hair2).Clip().Children(func() {
			c.Key("apply-yaml-modal-editor")
			ui.TextAreaBase(c, &st.draft).
				Grow(1).MinHeight(0).Padding(10, 12).
				Font(kit.CodeFont).FontSize(11.5).LineHeight(1.5).TextColor(p.Ink2).
				NoWrap().
				TextRanges(ranges...).
				Placeholder("apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: example-config\ndata:\n  key: value").
				Label(i18n.T("YAML 清单内容")).
				Disabled(st.busy).
				Bind(&st.focus)
		})
		if len(st.errors) > 0 {
			ui.Column(c).Gap(4).Padding(8, 12).Radius(8).Background(p.Card.Mix(p.Signal, .08)).Border(1, p.Signal.Alpha(.28)).Children(func() {
				for _, msg := range st.errors {
					ui.Text(c, "• "+msg).Font(kit.CodeFont).FontSize(11).TextColor(p.Signal)
				}
			})
		} else if st.checked && len(st.items) > 0 {
			ui.Column(c).Gap(4).Padding(8, 12).Radius(8).Background(p.Card.Mix(p.Good, .08)).Border(1, p.Good.Alpha(.28)).Children(func() {
				ui.Text(c, fmt.Sprintf(i18n.T("服务端 Dry-Run 通过，将处理 %d 个资源："), len(st.items))).FontSize(12).FontWeight(600).TextColor(p.Good)
				for _, it := range st.items {
					ui.Text(c, "• "+it.Summary()+" → "+it.Action).Font(kit.CodeFont).FontSize(11).TextColor(p.Ink2)
				}
			})
		}
		ui.Row(c).Justify(ui.End).Gap(8).Padding(2, 0, 0, 0).Children(func() {
			kit.Btn(c, p, i18n.T("取消")).Disabled(st.busy).OnClick(func() { st.open = false })
			kit.Btn(c, p, i18n.T("预检 (Dry-Run)")).Disabled(st.busy || strings.TrimSpace(st.draft) == "").OnClick(func() {
				a.runApplyYAMLModal(true)
			})
			tip := i18n.T("直接将清单应用到当前集群")
			if a.demoMetrics() {
				tip = i18n.T("演示模式不执行集群操作")
			}
			kit.PrimaryBtn(c, p, i18n.T("应用到集群")).Disabled(st.busy || a.demoMetrics() || strings.TrimSpace(st.draft) == "").Tooltip(tip).OnClick(func() {
				a.runApplyYAMLModal(false)
			})
		})
	})
}

func (a *app) pickYAMLFileForApply() {
	if a.win == nil {
		return
	}
	win, client := a.win, a.client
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
			if a.client != client || !a.applyModal.open {
				return
			}
			if readErr != nil {
				a.applyModal.errors = []string{i18n.T("读取文件失败：") + readErr.Error()}
				return
			}
			a.applyModal.draft = string(raw)
			a.applyModal.errors = nil
			a.applyModal.checked = false
			a.applyModal.items = nil
		})
	}()
}

func (a *app) runApplyYAMLModal(dryRun bool) {
	st := &a.applyModal
	st.errors = nil
	st.checked = false
	st.items = nil
	objs, err := k8s.ParseManifestDocuments(st.draft)
	if err != nil {
		st.errors = domain.SplitErrorLines(err.Error())
		return
	}
	if a.demoMetrics() {
		st.checked = true
		st.checkedDraft = st.draft
		for _, o := range objs {
			st.items = append(st.items, k8s.ManifestApplyItem{Kind: o.GetKind(), Namespace: o.GetNamespace(), Name: o.GetName(), Action: "dry-run"})
		}
		return
	}
	draft, ns := st.draft, st.namespace
	st.busy = true
	if dryRun {
		st.busyLabel = i18n.T("正在执行服务端 Dry-Run 校验…")
	} else {
		st.busyLabel = i18n.T("正在应用清单到集群…")
	}
	a.runClusterTask(30*time.Second, func(ctx context.Context, client k8s.ClusterClient) func() {
		items, applyErr := k8s.ApplyManifestYAML(ctx, client, ns, draft, dryRun)
		return func() {
			a.applyModal.busy = false
			a.applyModal.busyLabel = ""
			if applyErr != nil {
				a.applyModal.errors = domain.SplitErrorLines(applyErr.Error())
				if !dryRun {
					a.recordAudit(ns+"/manifest", "应用 YAML 清单", applyErr)
				}
				return
			}
			if dryRun {
				a.applyModal.checked = true
				a.applyModal.checkedDraft = draft
				a.applyModal.items = items
				return
			}
			for _, it := range items {
				a.recordAudit(it.Summary(), "应用 YAML 清单", nil)
			}
			a.applyModal.open = false
			a.applyModal.draft = ""
			a.applyModal.items = nil
			a.notice = fmt.Sprintf(i18n.T("已成功应用 %d 个资源"), len(items))
			a.refreshResources(false)
			if a.browser != nil {
				a.loadBrowser(a.browser.route, a.browser.kind, a.browser.namespace, a.browser.query)
			}
		}
	})
}
