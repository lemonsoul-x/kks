package deck

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"kks/internal/i18n"
	"kks/internal/k8s"
)

// podYAMLEditState 保存 Pod 详情页 YAML 编辑态、校验结果与二次确认弹窗状态。
type podYAMLEditState struct {
	active bool
	// key 为「命名空间/名称」，切换到其它 Pod 时自动重置编辑态。
	key      string
	original string
	draft    string
	focus    ui.Handle

	busy      bool
	busyLabel string
	// seq 递增用于丢弃已取消或过期的异步校验/应用结果。
	seq uint64

	checked         bool
	checkedDraft    string
	checkOutput     string
	errorTitle      string
	errors          []string
	bannerDismissed bool

	confirm        bool
	confirmTitle   string
	confirmMessage string
	plan           k8s.PodYAMLApplyPlan

	hl yamlHighlighter
}

// beginPodYAMLEdit 进入 Pod YAML 编辑态，加载去掉只读噪声字段后的清单并聚焦编辑器。
func (a *app) beginPodYAMLEdit(c *ui.Context, ns, podName, rawYAML string) {
	editable := k8s.EditablePodYAML(rawYAML)
	a.yamlFindOpen = false
	a.yamlEdit = podYAMLEditState{
		active:   true,
		key:      ns + "/" + podName,
		original: editable,
		draft:    editable,
		seq:      a.yamlEdit.seq + 1,
	}
	a.yamlEdit.focus.Focus(c)
}

func (a *app) cancelPodYAMLEdit() {
	seq := a.yamlEdit.seq + 1
	a.yamlEdit = podYAMLEditState{seq: seq}
}

func (a *app) resetPodYAMLEdit() {
	st := &a.yamlEdit
	st.draft = st.original
	st.checked = false
	st.checkedDraft = ""
	st.checkOutput = ""
	st.errorTitle = ""
	st.errors = nil
	st.bannerDismissed = false
	st.confirm = false
	st.plan = k8s.PodYAMLApplyPlan{}
}

// primaryBtn 是主强调色操作按钮，尺寸与 btn 一致，用于「应用」等主要提交动作。
func primaryBtn(c *ui.Context, p *pal, label string) ui.Element {
	b := ui.ButtonBase(c).Padding(6, 11).Radius(7).TextColor(p.onAccent)
	bg := p.accent
	if b.Hovered() {
		bg = bg.Mix(p.ink, .12)
	}
	return b.Background(bg).Border(1, bg).Children(func() {
		ui.Text(c, label).FontSize(12).FontWeight(600).NoWrap()
	})
}

// yamlEditPanel 渲染 Pod YAML 编辑模式：工具栏、规范检查反馈条与等宽高亮编辑器。
func (a *app) yamlEditPanel(c *ui.Context, p *pal, ns, podName string) {
	st := &a.yamlEdit
	// 内容变化后使旧的「规范已通过」标记失效，保留错误列表方便对照修改。
	if st.checked && st.draft != st.checkedDraft {
		st.checked = false
	}

	if c.Shortcut(ui.Cmd, ui.KeyS) && !st.busy && strings.TrimSpace(st.draft) != "" {
		a.checkPodYAML(ns, podName, !a.demoMetrics())
	}

	dirty := st.draft != st.original
	ui.Row(c).Gap(8).Padding(10, diagnosticInset, 10, diagnosticInset).
		BorderWidth(0, 0, 1, 0).BorderColor(p.hair2).
		AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Grow(1).MinWidth(0).Children(func() {
			ui.Text(c, i18n.T("编辑 Pod YAML")).FontSize(12).FontWeight(600).TextColor(p.ink).NoWrap()
			switch {
			case st.busy:
				ui.Text(c, st.busyLabel).FontSize(11).TextColor(p.mute).NoWrap()
			case len(st.errors) > 0:
				tag(c, p, i18n.T("规范未通过"), p.signal)
			case st.checked && st.checkedDraft == st.draft:
				tag(c, p, i18n.T("规范已通过"), p.good)
			case dirty:
				tag(c, p, i18n.T("已修改"), p.accent)
			default:
				ui.Text(c, i18n.T("未修改")).FontSize(11).TextColor(p.mute).NoWrap()
			}
		})

		btn(c, p, i18n.T("取消")).Disabled(st.busy).OnClick(func() { a.cancelPodYAMLEdit() })
		btn(c, p, i18n.T("重置")).Disabled(st.busy || !dirty).Tooltip(i18n.T("还原为当前集群 Pod YAML")).OnClick(func() {
			a.resetPodYAMLEdit()
		})
		btn(c, p, i18n.T("检查规范")).Disabled(st.busy).Tooltip(i18n.T("检查 YAML 语法、Pod 字段规范与服务端校验")).OnClick(func() {
			a.checkPodYAML(ns, podName, false)
		})

		applyDisabled := st.busy || a.demoMetrics() || strings.TrimSpace(st.draft) == ""
		applyTip := i18n.T("先检查规范，通过后弹窗确认执行 kubectl apply · ⌘S")
		if a.demoMetrics() {
			applyTip = i18n.T("演示模式不执行集群操作")
		}
		primaryBtn(c, p, i18n.T("应用")).Disabled(applyDisabled).Tooltip(applyTip).OnClick(func() {
			a.checkPodYAML(ns, podName, true)
		})
	})

	a.yamlEditBanner(c, p)

	ranges := st.hl.rangesFor(st.draft, p)
	c.Key("pod-yaml-editor:" + st.key)
	ui.TextAreaBase(c, &st.draft).
		Grow(1).MinHeight(0).MinWidth(0).
		Padding(10, diagnosticInset, 16, diagnosticInset).
		Font(codeFont).FontSize(11.5).LineHeight(1.5).TextColor(p.ink2).
		NoWrap().
		TextRanges(ranges...).
		Label(i18n.T("编辑 Pod YAML")).
		Disabled(st.busy).
		Bind(&st.focus)
}

// yamlEditBanner 在编辑器上方展示规范检查错误或通过提示。
func (a *app) yamlEditBanner(c *ui.Context, p *pal) {
	st := &a.yamlEdit
	if st.bannerDismissed {
		return
	}
	switch {
	case len(st.errors) > 0:
		title := st.errorTitle
		if title == "" {
			title = fmt.Sprintf(i18n.T("YAML 规范检查未通过（%d 项）"), len(st.errors))
		}
		ui.Column(c).Gap(6).Padding(8, diagnosticInset).Shrink(0).
			Background(p.card.Mix(p.signal, .08)).
			BorderWidth(0, 0, 1, 0).BorderColor(p.signal.Alpha(.28)).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Size(6, 6).Radius(3).Shrink(0).Background(p.signal)
				ui.Text(c, title).FontSize(12).FontWeight(600).TextColor(p.signal).Grow(1).MinWidth(0)
				if iconBtn(c, p, i18n.T("关闭错误提示"), func(col ui.Color) { ui.Text(c, "×").FontSize(15).TextColor(col) }).Clicked() {
					st.bannerDismissed = true
				}
			})
			ui.Scroll(c).MaxHeight(140).Gap(4).Selectable().Children(func() {
				for _, msg := range st.errors {
					ui.Text(c, "• "+msg).Font(codeFont).FontSize(11).LineHeight(1.45).TextColor(p.ink2)
				}
			})
		})
	case st.checked && st.checkedDraft == st.draft:
		msg := i18n.T("规范检查通过")
		if st.checkOutput != "" {
			msg += " · " + st.checkOutput
		}
		ui.Row(c).Gap(8).Padding(6, diagnosticInset).Shrink(0).AlignItems(ui.Center).
			Background(p.card.Mix(p.good, .08)).
			BorderWidth(0, 0, 1, 0).BorderColor(p.good.Alpha(.25)).Children(func() {
			ui.Box(c).Size(6, 6).Radius(3).Shrink(0).Background(p.good)
			ui.Text(c, msg).FontSize(12).TextColor(p.good).Grow(1).MinWidth(0).SingleLine().Tooltip(msg)
			if iconBtn(c, p, i18n.T("关闭校验提示"), func(col ui.Color) { ui.Text(c, "×").FontSize(15).TextColor(col) }).Clicked() {
				st.bannerDismissed = true
			}
		})
	}
}

// checkPodYAML 先执行本地规范检查；若连有真实集群则继续做 kubectl apply --dry-run=server 校验。
// openConfirm 为 true 时，校验通过后弹出二次确认弹窗准备执行 kubectl apply。
func (a *app) checkPodYAML(ns, podName string, openConfirm bool) {
	st := &a.yamlEdit
	if st.busy {
		return
	}
	draft := st.draft
	st.errorTitle = ""
	st.errors = nil
	st.bannerDismissed = false
	st.confirm = false
	st.plan = k8s.PodYAMLApplyPlan{}

	// 第一步：本地语法与 Pod 规范检查（同步快速完成）。
	if _, issues := k8s.ValidatePodYAML(draft, ns, podName); len(issues) > 0 {
		st.checked = false
		st.checkedDraft = ""
		st.errorTitle = fmt.Sprintf(i18n.T("YAML 规范检查未通过（%d 项）"), len(issues))
		st.errors = issues
		return
	}

	// 演示模式下只做本地规范检查，不触发服务端 dry-run 或集群写入。
	if a.demoMetrics() {
		st.checked = true
		st.checkedDraft = draft
		st.checkOutput = i18n.T("本地语法与字段规范通过（演示模式跳过服务端校验）")
		if openConfirm {
			a.notice = i18n.T("演示模式不执行集群操作")
		}
		return
	}

	// 第二步：服务端 dry-run 校验（kubectl apply --dry-run=server -f -）。
	client := a.client
	key := ns + "/" + podName
	st.seq++
	seq := st.seq
	st.busy = true
	st.busyLabel = i18n.T("正在检查规范…")

	run := func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		plan, err := k8s.PreparePodYAMLApply(ctx, client, ns, podName, draft)
		return func() {
			if a.client != client || !a.yamlEdit.active || a.yamlEdit.key != key || a.yamlEdit.seq != seq {
				return
			}
			a.yamlEdit.busy = false
			a.yamlEdit.busyLabel = ""
			if err != nil {
				a.yamlEdit.checked = false
				a.yamlEdit.checkedDraft = ""
				a.yamlEdit.bannerDismissed = false
				var valErr *k8s.PodYAMLValidationError
				if errors.As(err, &valErr) {
					a.yamlEdit.errorTitle = fmt.Sprintf(i18n.T("YAML 规范检查未通过（%d 项）"), len(valErr.Issues))
					a.yamlEdit.errors = valErr.Issues
				} else {
					a.yamlEdit.errorTitle = i18n.T("服务端规范校验未通过")
					a.yamlEdit.errors = splitErrorLines(err.Error())
				}
				return
			}
			a.yamlEdit.checked = true
			a.yamlEdit.checkedDraft = draft
			a.yamlEdit.checkOutput = plan.DryRunOutput
			if a.yamlEdit.checkOutput == "" {
				a.yamlEdit.checkOutput = i18n.T("服务端 dry-run 校验通过")
			}
			a.yamlEdit.errors = nil
			a.yamlEdit.bannerDismissed = false
			if !openConfirm {
				a.notice = i18n.T("Pod YAML 规范检查通过")
				return
			}
			a.openPodYAMLConfirm(ns, podName, plan)
		}
	}
	if a.win == nil {
		apply := run()
		apply()
		return
	}
	go func() { a.win.Update(run()) }()
}

func (a *app) openPodYAMLConfirm(ns, podName string, plan k8s.PodYAMLApplyPlan) {
	st := &a.yamlEdit
	added, removed := k8s.YAMLChangeStats(st.original, st.draft)
	diffLine := fmt.Sprintf(i18n.T("变更概览：+%d / -%d 行"), added, removed)
	if added == 0 && removed == 0 {
		diffLine = i18n.T("变更概览：与当前集群配置一致（无行变更）")
	}
	dryNote := plan.DryRunOutput
	if dryNote == "" {
		dryNote = i18n.T("dry-run 校验通过")
	}
	clusterName := ""
	if a.client != nil {
		clusterName = a.client.Config().Name
	}
	st.confirmTitle = fmt.Sprintf(i18n.T("应用 Pod YAML · %s"), clusterName)
	st.confirmMessage = fmt.Sprintf(i18n.T("%s/%s\n规范检查已通过（%s）。\n%s\n\n将执行：%s\n确认后将直接把修改应用到目标集群。"),
		ns, podName, dryNote, diffLine, plan.Command)
	st.plan = plan
	st.confirm = true
}

// confirmPodYAMLApply 渲染 Pod YAML 应用的二次确认弹窗（含行级 Diff 预览）；确认后才真正执行 apply。
func (a *app) confirmPodYAMLApply(c *ui.Context, p *pal) {
	st := &a.yamlEdit
	if !st.confirm {
		return
	}
	diffLines := k8s.YAMLDiff(st.original, st.draft)
	ui.DialogBase(c, &st.confirm, func(back, panel ui.Element) {
		styleModalDialog(p, back, panel, 640)
		ui.Text(c, st.confirmTitle).FontSize(16).FontWeight(700).TextColor(p.ink)
		ui.Text(c, st.confirmMessage).FontSize(12.5).LineHeight(1.45).TextColor(p.ink2)
		diffPreviewBox(c, p, diffLines)
		ui.Row(c).Justify(ui.End).Gap(8).Padding(4, 0, 0, 0).Children(func() {
			btn(c, p, i18n.T("取消")).OnClick(func() {
				st.confirm = false
				st.plan = k8s.PodYAMLApplyPlan{}
			})
			primaryBtn(c, p, i18n.T("确认执行 apply")).Background(p.signal).Border(1, p.signal).OnClick(func() {
				st.confirm = false
				a.executePodYAMLApply()
			})
		})
	})
}

func (a *app) executePodYAMLApply() {
	st := &a.yamlEdit
	client := a.client
	key := st.key
	runPlan := st.plan.Run
	st.plan = k8s.PodYAMLApplyPlan{}
	if runPlan == nil {
		return
	}
	st.seq++
	seq := st.seq
	st.busy = true
	st.busyLabel = i18n.T("正在执行 kubectl apply…")
	st.errors = nil
	st.errorTitle = ""

	run := func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		out, err := runPlan(ctx)
		return func() {
			if a.client == client {
				a.recordAudit(key, "应用 YAML", err)
			}
			if a.client != client || !a.yamlEdit.active || a.yamlEdit.key != key || a.yamlEdit.seq != seq {
				return
			}
			a.yamlEdit.busy = false
			a.yamlEdit.busyLabel = ""
			if err != nil {
				a.yamlEdit.checked = false
				a.yamlEdit.errorTitle = i18n.T("kubectl apply 执行失败")
				a.yamlEdit.errors = splitErrorLines(err.Error())
				a.yamlEdit.bannerDismissed = false
				a.notice = i18n.T("kubectl apply 失败：") + firstLine(err.Error())
				a.desktop("/pods", i18n.T("Pod YAML 应用失败"), levelCritical)
				return
			}
			a.yamlEdit = podYAMLEditState{seq: seq + 1}
			a.yamlCache = podDetailCache{}
			notice := i18n.T("kubectl apply 已执行")
			if out != "" {
				notice = i18n.T("kubectl apply 成功：") + firstLine(out)
			}
			a.notice = notice
			a.desktop("/pods", notice, levelInfo)
			a.refreshResources(false)
		}
	}
	if a.win == nil {
		apply := run()
		apply()
		return
	}
	go func() { a.win.Update(run()) }()
}

// yamlTextRanges 复用 yamlSpans 与 yamlTree，把 YAML 文本转成 TextArea 使用的 rune 区间着色表。
func yamlTextRanges(text string, p *pal) []ui.TextRange {
	if text == "" {
		return []ui.TextRange{}
	}
	tree := yamlTree(text)
	rawLines := strings.Split(text, "\n")
	ranges := make([]ui.TextRange, 0, len(rawLines)*2)
	pos := 0
	for i, rawLine := range rawLines {
		line := strings.TrimSuffix(rawLine, "\r")
		var spans []ui.Span
		if i < len(tree) && tree[i].verbatim {
			spans = []ui.Span{{Text: line, Color: p.good}}
		} else {
			spans = yamlSpans(line, p)
		}
		cursor := pos
		for _, s := range spans {
			n := utf8.RuneCountInString(s.Text)
			if n > 0 && (s.Color.A > 0 || s.Weight != 0) {
				ranges = append(ranges, ui.TextRange{
					Start:  cursor,
					End:    cursor + n,
					Color:  s.Color,
					Weight: s.Weight,
				})
			}
			cursor += n
		}
		pos += utf8.RuneCountInString(rawLine) + 1
	}
	return ranges
}

func splitErrorLines(s string) []string {
	var out []string
	for _, ln := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		if t := strings.TrimSpace(ln); t != "" {
			out = append(out, t)
		}
	}
	if len(out) == 0 && strings.TrimSpace(s) != "" {
		return []string{strings.TrimSpace(s)}
	}
	return out
}

func firstLine(s string) string {
	for _, ln := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		if t := strings.TrimSpace(ln); t != "" {
			return t
		}
	}
	return strings.TrimSpace(s)
}
