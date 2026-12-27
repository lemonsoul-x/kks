package deck

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"kks/internal/i18n"
	"kks/internal/k8s"
)

// yamlHighlighter 复用 YAML 语法高亮分词缓存，避免多处编辑态重复维护同一套缓存字段。
type yamlHighlighter struct {
	draft  string
	dark   bool
	ranges []ui.TextRange
}

func (h *yamlHighlighter) rangesFor(draft string, p *pal) []ui.TextRange {
	if h.draft == draft && h.dark == p.dark && h.ranges != nil {
		return h.ranges
	}
	h.draft = draft
	h.dark = p.dark
	h.ranges = yamlTextRanges(draft, p)
	return h.ranges
}

// clusterBtn 构造受「演示模式」保护的集群写操作按钮（danger=true 时标红）。
func (a *app) clusterBtn(c *ui.Context, p *pal, label string, danger bool) ui.Element {
	b := btn(c, p, label).Disabled(a.demoMetrics())
	if danger {
		b.TextColor(p.signal)
	}
	if a.demoMetrics() {
		b.Tooltip(i18n.T("演示模式不执行集群操作"))
	}
	return b
}

// objectYAMLPanel 是 Deployment / Node 等标准对象共用的 YAML 查看与在线编辑面板。
func (a *app) objectYAMLPanel(c *ui.Context, p *pal, kind, ns, name string, raw string) {
	editKey := kind + "/" + ns + "/" + name
	if a.resEdit.active && a.resEdit.key == editKey {
		a.resourceYAMLEditPanel(c, p)
		return
	}
	ui.Row(c).Gap(8).Padding(10, diagnosticInset, 10, diagnosticInset).
		BorderWidth(0, 0, 1, 0).BorderColor(p.hair2).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, kind+" YAML").FontSize(12).FontWeight(600).TextColor(p.mute).Grow(1)
		if btn(c, p, i18n.T("复制 YAML")).Clicked() {
			c.WriteClipboard(raw)
			a.notice = i18n.T("YAML 已复制")
		}
		btn(c, p, i18n.T("编辑")).OnClick(func() {
			a.beginResourceYAMLEdit(c, kind, ns, name, raw, nil)
		})
	})
	a.yamlView(c, p, raw, "")
}

// resourceYAMLEditState 管理任意非 Pod 资源（Deployment/Node/ConfigMap/Secret/CRD 等）的在线编辑与 Diff 确认状态。
type resourceYAMLEditState struct {
	active    bool
	key       string
	kind      string
	namespace string
	name      string
	original  string
	draft     string
	focus     ui.Handle

	busy         bool
	busyLabel    string
	seq          uint64
	checked      bool
	checkedDraft string
	checkNote    string
	errors       []string
	confirm      bool
	diffLines    []k8s.DiffLine
	applyItems   []k8s.ManifestApplyItem
	onApplied    func()

	hl yamlHighlighter
}

func (a *app) beginResourceYAMLEdit(c *ui.Context, kind, ns, name, rawYAML string, onApplied func()) {
	editable := k8s.EditableResourceYAML(rawYAML)
	a.resEdit = resourceYAMLEditState{
		active:    true,
		key:       kind + "/" + ns + "/" + name,
		kind:      kind,
		namespace: ns,
		name:      name,
		original:  editable,
		draft:     editable,
		seq:       a.resEdit.seq + 1,
		onApplied: onApplied,
	}
	if c != nil {
		a.resEdit.focus.Focus(c)
	}
}

func (a *app) cancelResourceYAMLEdit() {
	a.resEdit = resourceYAMLEditState{seq: a.resEdit.seq + 1}
}

// resourceYAMLEditPanel 渲染通用资源 YAML 编辑器（语法高亮、服务端 Dry-Run 与 Diff 确认应用）。
func (a *app) resourceYAMLEditPanel(c *ui.Context, p *pal) {
	st := &a.resEdit
	if st.checked && st.draft != st.checkedDraft {
		st.checked = false
		st.checkNote = ""
	}
	if c.Shortcut(ui.Cmd, ui.KeyS) && !st.busy && strings.TrimSpace(st.draft) != "" {
		a.checkResourceYAML(!a.demoMetrics())
	}
	dirty := st.draft != st.original
	ui.Row(c).Gap(8).Padding(10, diagnosticInset, 10, diagnosticInset).
		BorderWidth(0, 0, 1, 0).BorderColor(p.hair2).
		AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Grow(1).MinWidth(0).Children(func() {
			ui.Text(c, i18n.T("编辑")+" "+st.kind+" YAML").FontSize(12).FontWeight(600).TextColor(p.ink).NoWrap()
			switch {
			case st.busy:
				ui.Text(c, st.busyLabel).FontSize(11).TextColor(p.mute).NoWrap()
			case len(st.errors) > 0:
				tag(c, p, i18n.T("校验未通过"), p.signal)
			case st.checked:
				tag(c, p, i18n.T("校验通过"), p.good)
			case dirty:
				tag(c, p, i18n.T("已修改"), p.accent)
			default:
				ui.Text(c, i18n.T("未修改")).FontSize(11).TextColor(p.mute).NoWrap()
			}
		})
		btn(c, p, i18n.T("取消")).Disabled(st.busy).OnClick(func() { a.cancelResourceYAMLEdit() })
		btn(c, p, i18n.T("重置")).Disabled(st.busy || !dirty).OnClick(func() {
			st.draft = st.original
			st.checked = false
			st.errors = nil
		})
		btn(c, p, i18n.T("校验")).Disabled(st.busy).Tooltip(i18n.T("执行语法与服务端 Dry-Run 校验")).OnClick(func() {
			a.checkResourceYAML(false)
		})
		applyTip := i18n.T("校验通过后预览变更差异并应用到集群 · ⌘S")
		if a.demoMetrics() {
			applyTip = i18n.T("演示模式不执行集群操作")
		}
		primaryBtn(c, p, i18n.T("应用")).Disabled(st.busy || a.demoMetrics() || strings.TrimSpace(st.draft) == "").Tooltip(applyTip).OnClick(func() {
			a.checkResourceYAML(true)
		})
	})
	if len(st.errors) > 0 {
		ui.Column(c).Gap(4).Padding(8, diagnosticInset).Shrink(0).
			Background(p.card.Mix(p.signal, .08)).BorderWidth(0, 0, 1, 0).BorderColor(p.signal.Alpha(.28)).Children(func() {
			for _, msg := range st.errors {
				ui.Text(c, "• "+msg).Font(codeFont).FontSize(11).LineHeight(1.45).TextColor(p.signal)
			}
		})
	} else if st.checked && st.checkNote != "" {
		ui.Row(c).Gap(8).Padding(6, diagnosticInset).Shrink(0).AlignItems(ui.Center).
			Background(p.card.Mix(p.good, .08)).BorderWidth(0, 0, 1, 0).BorderColor(p.good.Alpha(.25)).Children(func() {
			dot(c, p.good)
			ui.Text(c, st.checkNote).FontSize(12).TextColor(p.good).SingleLine()
		})
	}
	ranges := st.hl.rangesFor(st.draft, p)
	c.Key("res-yaml-editor:" + st.key)
	ui.TextAreaBase(c, &st.draft).
		Grow(1).MinHeight(0).MinWidth(0).
		Padding(10, diagnosticInset, 16, diagnosticInset).
		Font(codeFont).FontSize(11.5).LineHeight(1.5).TextColor(p.ink2).
		NoWrap().
		TextRanges(ranges...).
		Label(i18n.T("编辑资源 YAML")).
		Disabled(st.busy).
		Bind(&st.focus)
}

func (a *app) checkResourceYAML(openConfirm bool) {
	st := &a.resEdit
	if st.busy {
		return
	}
	draft := st.draft
	st.errors = nil
	st.checked = false
	st.checkNote = ""
	if _, err := k8s.ParseManifestDocuments(draft); err != nil {
		st.errors = splitErrorLines(err.Error())
		return
	}
	if a.demoMetrics() {
		st.checked = true
		st.checkedDraft = draft
		st.checkNote = i18n.T("本地 YAML 格式校验通过（演示模式跳过服务端校验）")
		return
	}
	client := a.client
	ns := st.namespace
	st.seq++
	seq := st.seq
	st.busy = true
	st.busyLabel = i18n.T("正在执行服务端校验…")
	run := func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		items, err := k8s.ApplyManifestYAML(ctx, client, ns, draft, true)
		return func() {
			if a.client != client || !a.resEdit.active || a.resEdit.seq != seq {
				return
			}
			a.resEdit.busy = false
			a.resEdit.busyLabel = ""
			if err != nil {
				a.resEdit.errors = splitErrorLines(err.Error())
				return
			}
			a.resEdit.checked = true
			a.resEdit.checkedDraft = draft
			a.resEdit.applyItems = items
			a.resEdit.checkNote = i18n.T("服务端 Dry-Run 校验通过")
			if openConfirm {
				a.resEdit.diffLines = k8s.YAMLDiff(a.resEdit.original, draft)
				a.resEdit.confirm = true
			}
		}
	}
	if a.win == nil {
		run()()
		return
	}
	go func() { a.win.Update(run()) }()
}

func (a *app) confirmResourceYAMLApply(c *ui.Context, p *pal) {
	st := &a.resEdit
	if !st.confirm {
		return
	}
	ui.DialogBase(c, &st.confirm, func(back, panel ui.Element) {
		styleModalDialog(p, back, panel, 640)
		clusterName := ""
		if a.client != nil {
			clusterName = a.client.Config().Name
		}
		target := st.kind + "/" + st.name
		if st.namespace != "" {
			target = st.kind + " · " + st.namespace + "/" + st.name
		}
		added, removed := k8s.YAMLChangeStats(st.original, st.draft)
		ui.Text(c, fmt.Sprintf(i18n.T("确认应用变更 · %s"), clusterName)).FontSize(16).FontWeight(700).TextColor(p.ink)
		ui.Text(c, fmt.Sprintf(i18n.T("%s · +%d / -%d 行（服务端 Dry-Run 已通过）"), target, added, removed)).FontSize(12.5).TextColor(p.ink2)
		diffPreviewBox(c, p, st.diffLines)
		ui.Row(c).Justify(ui.End).Gap(8).Padding(4, 0, 0, 0).Children(func() {
			btn(c, p, i18n.T("取消")).OnClick(func() { st.confirm = false })
			primaryBtn(c, p, i18n.T("确认应用")).OnClick(func() {
				st.confirm = false
				a.executeResourceYAMLApply()
			})
		})
	})
}

func (a *app) executeResourceYAMLApply() {
	st := &a.resEdit
	client, draft, ns, key, onApplied := a.client, st.draft, st.namespace, st.key, st.onApplied
	st.seq++
	seq := st.seq
	st.busy = true
	st.busyLabel = i18n.T("正在应用到集群…")
	run := func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		items, err := k8s.ApplyManifestYAML(ctx, client, ns, draft, false)
		return func() {
			if a.client == client {
				a.recordAudit(key, "应用 YAML", err)
			}
			if a.client != client || !a.resEdit.active || a.resEdit.seq != seq {
				return
			}
			a.resEdit.busy = false
			a.resEdit.busyLabel = ""
			if err != nil {
				a.resEdit.errors = splitErrorLines(err.Error())
				a.notice = i18n.T("应用 YAML 失败：") + firstLine(err.Error())
				return
			}
			a.resEdit = resourceYAMLEditState{seq: seq + 1}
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
	}
	if a.win == nil {
		run()()
		return
	}
	go func() { a.win.Update(run()) }()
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

	hl yamlHighlighter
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

func (a *app) applyYAMLModal(c *ui.Context, p *pal) {
	st := &a.applyModal
	if !st.open {
		return
	}
	ui.DialogBase(c, &st.open, func(back, panel ui.Element) {
		styleModalDialog(p, back, panel, 720)
		if st.checked && st.draft != st.checkedDraft {
			st.checked = false
			st.items = nil
		}
		ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				ui.Text(c, i18n.T("应用 YAML 清单")).FontSize(16).FontWeight(700).TextColor(p.ink)
				ui.Text(c, i18n.T("支持单资源或多文档（--- 分隔），直接通过 Server-Side Apply 创建或更新资源。")).FontSize(12).TextColor(p.mute)
			})
			btn(c, p, i18n.T("导入文件…")).Disabled(st.busy).OnClick(func() { a.pickYAMLFileForApply() })
		})
		ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Text(c, i18n.T("默认命名空间")).FontSize(12).TextColor(p.ink2)
			nsOpts := []string{"default"}
			for _, ns := range a.namespaces {
				if ns.Name != "default" {
					nsOpts = append(nsOpts, ns.Name)
				}
			}
			dropDown(c, p, &st.namespace, nsOpts, i18n.T("默认命名空间"))
			ui.Box(c).Grow(1)
			if st.busy {
				ui.Text(c, st.busyLabel).FontSize(12).TextColor(p.mute)
			}
		})
		ranges := st.hl.rangesFor(st.draft, p)
		ui.Column(c).Height(300).Radius(9).Background(p.card).Border(1, p.hair2).Clip().Children(func() {
			c.Key("apply-yaml-modal-editor")
			ui.TextAreaBase(c, &st.draft).
				Grow(1).MinHeight(0).Padding(10, 12).
				Font(codeFont).FontSize(11.5).LineHeight(1.5).TextColor(p.ink2).
				NoWrap().
				TextRanges(ranges...).
				Placeholder("apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: example-config\ndata:\n  key: value").
				Label(i18n.T("YAML 清单内容")).
				Disabled(st.busy).
				Bind(&st.focus)
		})
		if len(st.errors) > 0 {
			ui.Column(c).Gap(4).Padding(8, 12).Radius(8).Background(p.card.Mix(p.signal, .08)).Border(1, p.signal.Alpha(.28)).Children(func() {
				for _, msg := range st.errors {
					ui.Text(c, "• "+msg).Font(codeFont).FontSize(11).TextColor(p.signal)
				}
			})
		} else if st.checked && len(st.items) > 0 {
			ui.Column(c).Gap(4).Padding(8, 12).Radius(8).Background(p.card.Mix(p.good, .08)).Border(1, p.good.Alpha(.28)).Children(func() {
				ui.Text(c, fmt.Sprintf(i18n.T("服务端 Dry-Run 通过，将处理 %d 个资源："), len(st.items))).FontSize(12).FontWeight(600).TextColor(p.good)
				for _, it := range st.items {
					ui.Text(c, "• "+it.Summary()+" → "+it.Action).Font(codeFont).FontSize(11).TextColor(p.ink2)
				}
			})
		}
		ui.Row(c).Justify(ui.End).Gap(8).Padding(2, 0, 0, 0).Children(func() {
			btn(c, p, i18n.T("取消")).Disabled(st.busy).OnClick(func() { st.open = false })
			btn(c, p, i18n.T("预检 (Dry-Run)")).Disabled(st.busy || strings.TrimSpace(st.draft) == "").OnClick(func() {
				a.runApplyYAMLModal(true)
			})
			tip := i18n.T("直接将清单应用到当前集群")
			if a.demoMetrics() {
				tip = i18n.T("演示模式不执行集群操作")
			}
			primaryBtn(c, p, i18n.T("应用到集群")).Disabled(st.busy || a.demoMetrics() || strings.TrimSpace(st.draft) == "").Tooltip(tip).OnClick(func() {
				a.runApplyYAMLModal(false)
			})
		})
	})
}

func (a *app) pickYAMLFileForApply() {
	if a.win == nil {
		return
	}
	win := a.win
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
		st.errors = splitErrorLines(err.Error())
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
	client, draft, ns := a.client, st.draft, st.namespace
	st.busy = true
	if dryRun {
		st.busyLabel = i18n.T("正在执行服务端 Dry-Run 校验…")
	} else {
		st.busyLabel = i18n.T("正在应用清单到集群…")
	}
	run := func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		items, applyErr := k8s.ApplyManifestYAML(ctx, client, ns, draft, dryRun)
		return func() {
			if a.client != client {
				return
			}
			a.applyModal.busy = false
			a.applyModal.busyLabel = ""
			if applyErr != nil {
				a.applyModal.errors = splitErrorLines(applyErr.Error())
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
	}
	if a.win == nil {
		run()()
		return
	}
	go func() { a.win.Update(run()) }()
}

// ============ 弹窗基础样式与 Diff 预览小件 ============

func styleModalDialog(p *pal, back, panel ui.Element, width float32) {
	back.Background(ui.RGBA(0, 0, 0, .35)).AlignItems(ui.Center).Justify(ui.Center).Padding(20)
	panel.Width(width).MaxWidthPercent(100).MaxHeightPercent(90).
		Padding(18, 20).Gap(12).Radius(13).
		Background(p.sheet).Border(1, p.hair2).
		Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, .24))
}

// diffPreviewBox 渲染可滚动的行级 Diff 对比预览。
func diffPreviewBox(c *ui.Context, p *pal, lines []k8s.DiffLine) {
	if len(lines) == 0 {
		ui.Text(c, i18n.T("与当前集群配置一致（无行变更）")).FontSize(12).TextColor(p.mute).Padding(12, 0)
		return
	}
	ui.Scroll(c).MaxHeight(260).Radius(9).Background(p.card).Border(1, p.hair2).Padding(6, 0).Children(func() {
		for _, ln := range lines {
			prefix, bg, col := "  ", ui.Transparent, p.ink2
			switch ln.Kind {
			case k8s.DiffAdded:
				prefix = "+ "
				bg = p.good.Alpha(.12)
				col = p.good
			case k8s.DiffRemoved:
				prefix = "- "
				bg = p.signal.Alpha(.12)
				col = p.signal
			case k8s.DiffSkip:
				prefix = "  "
				col = p.mute
			}
			ui.Row(c).FillWidth().Background(bg).Padding(2, 10).Children(func() {
				ui.Text(c, prefix+ln.Text).Font(codeFont).FontSize(11).LineHeight(1.45).TextColor(col)
			})
		}
	})
}
