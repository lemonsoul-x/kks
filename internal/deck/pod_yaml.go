package deck

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"kks/internal/i18n"
	"kks/internal/k8s"
)

// 真集群读取随 YAML 面板挂载，切走页签后取消请求。演示数据直接从内存读取。
func (a *app) loadPodYAML(p *pal, ns, name string) {
	key := ns + "/" + name
	if a.yamlCache.key == key {
		a.yamlDocument(p, ns, name, a.yamlCache)
		return
	}
	client := a.client
	fetch := func(parent context.Context) podDetailCache {
		ctx, cancel := context.WithTimeout(parent, 10*time.Second)
		defer cancel()
		text, err := client.PodYAML(ctx, ns, name)
		return podDetailCache{key: key, text: text, err: err}
	}
	if a.demoMetrics() {
		a.yamlCache = fetch(context.Background())
		a.recordAudit(key, "查看 YAML", a.yamlCache.err)
		a.yamlDocument(p, ns, name, a.yamlCache)
		return
	}
	result := ui.NewAsync[bool](nil, func(ctx context.Context, _ bool) (*podDetailCache, error) {
		doc := fetch(ctx)
		return &doc, nil
	})
	loaded := ui.NewSignal[*podDetailCache](nil)
	ui.Watch(result.Get, func(doc, _ *podDetailCache) {
		if doc == nil || a.client != client {
			return
		}
		a.yamlCache = *doc
		a.recordAudit(key, "查看 YAML", doc.err)
		if doc.err != nil {
			a.desktop("/pods", i18n.T("读取 Pod YAML 失败"), levelWarning)
		}
		loaded.Set(doc)
	})
	ui.Dynamic(func() {
		if doc := loaded.Get(); doc != nil {
			a.yamlDocument(p, ns, name, *doc)
		} else {
			panelNote(p, i18n.T("正在读取 YAML…"), p.mute)
		}
	})
}

// podYAMLEditState 保存 Pod 详情页 YAML 编辑态、校验结果与二次确认弹窗状态。
type podYAMLEditState struct {
	active bool
	// key 为「命名空间/名称」，切换到其它 Pod 时自动重置编辑态。
	key      string
	original string
	draft    string

	conflict  bool
	applying  bool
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

	// 语法高亮缓存：草稿和深浅色主题不变时复用，避免空闲帧重复分词。
	hlDraft  string
	hlDark   bool
	hlRanges []ui.TextRange
}

// beginPodYAMLEdit 进入 Pod YAML 编辑态，加载去掉只读噪声字段后的清单并聚焦编辑器。
func (a *app) beginPodYAMLEdit(ns, podName, rawYAML string) {
	editable := k8s.EditablePodYAML(rawYAML)
	a.yamlFindOpen = false
	a.yamlEdit = podYAMLEditState{
		active:   true,
		key:      ns + "/" + podName,
		original: editable,
		draft:    editable,
		seq:      a.yamlEdit.seq + 1,
	}
}

func (a *app) cancelPodYAMLEdit() {
	seq := a.yamlEdit.seq + 1
	a.yamlEdit = podYAMLEditState{seq: seq}
}

// 版本变化后保留草稿，撤销旧校验和待确认计划。已提交的请求仍由原回调收尾。
func (st *podYAMLEditState) versionChanged() {
	st.conflict = true
	st.checked = false
	st.confirm = false
	st.plan = k8s.PodYAMLApplyPlan{}
	if !st.applying {
		st.seq++
		st.busy = false
		st.busyLabel = ""
	}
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
func primaryBtn(p *pal, label string) ui.Element {
	b := ui.ButtonBase().Style(style.Padding(6, 11), style.Radius(7), style.TextColor(p.onAccent))
	bg := p.accent
	b.Style(style.Hover(style.Background(bg.Mix(p.ink, .12))))
	return b.Style(style.Background(bg), style.BorderWidth(1), style.BorderColor(bg)).Children(func() {
		ui.Text(label).Style(style.FontSize(12), style.FontWeight(600), style.NoWrap(true))
	})
}

// yamlEditPanel 渲染 Pod YAML 编辑模式：工具栏、规范检查反馈条与等宽高亮编辑器。
func (a *app) yamlEditPanel(p *pal, ns, podName string) {
	st := &a.yamlEdit
	draft := ui.NewSignal(st.draft)
	ui.Shortcut(ui.Cmd, ui.KeyS, func() {
		if !st.conflict && !st.busy && strings.TrimSpace(st.draft) != "" {
			a.checkPodYAML(ns, podName, !a.demoMetrics())
			refreshView()
		}
	})
	// 输入只更新校验状态、工具栏和高亮，保留编辑器及其撤销历史。
	ui.Dynamic(func() {
		a.mainView.yamlStatus.Get()
		st.draft = draft.Get()
		if st.checked && st.draft != st.checkedDraft {
			st.checked = false
		}
		dirty := st.draft != st.original
		ui.Row().Style(style.Gap(8), style.Padding(10, diagnosticInset, 10, diagnosticInset), style.BorderColor(p.hair2), style.Align(style.Center), style.NoShrink(true), style.BorderWidth(0, 0, 1, 0)).Children(func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Grow(1), style.MinWidth(0)).Children(func() {
				ui.Text(i18n.T("编辑 Pod YAML")).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(p.ink), style.NoWrap(true))
				switch {
				case st.busy:
					ui.Text(st.busyLabel).Style(style.FontSize(11), style.TextColor(p.mute), style.NoWrap(true))
				case len(st.errors) > 0:
					tag(p, i18n.T("规范未通过"), p.signal)
				case st.checked && st.checkedDraft == st.draft:
					tag(p, i18n.T("规范已通过"), p.good)
				case dirty:
					tag(p, i18n.T("已修改"), p.accent)
				default:
					ui.Text(i18n.T("未修改")).Style(style.FontSize(11), style.TextColor(p.mute), style.NoWrap(true))
				}
			})

			btn(p, i18n.T("取消")).Disabled(st.busy).OnClick(func() { defer refreshView(); a.cancelPodYAMLEdit() })
			btn(p, i18n.T("重置")).Disabled(st.conflict || st.busy || !dirty).Tooltip(i18n.T("还原为当前集群 Pod YAML")).OnClick(func() {
				defer refreshView()
				a.resetPodYAMLEdit()
			})
			btn(p, i18n.T("检查规范")).Disabled(st.busy).Tooltip(i18n.T("检查 YAML 语法、Pod 字段规范与服务端校验")).OnClick(func() {
				defer refreshView()
				a.checkPodYAML(ns, podName, false)
			})

			applyDisabled := st.conflict || st.busy || a.demoMetrics() || strings.TrimSpace(st.draft) == ""
			applyTip := i18n.T("先检查规范，通过后弹窗确认执行 kubectl apply · ⌘S")
			if a.demoMetrics() {
				applyTip = i18n.T("演示模式不执行集群操作")
			}
			primaryBtn(p, i18n.T("应用")).Disabled(applyDisabled).Tooltip(applyTip).OnClick(func() {
				defer refreshView()
				a.checkPodYAML(ns, podName, true)
			})
		})

		if st.conflict {
			ui.Row().Style(style.Align(style.Center), style.Padding(6, diagnosticInset), style.Gap(8)).Children(func() {
				ui.Text(i18n.T("集群版本已变化，请复制草稿后取消编辑，再基于最新版本修改。")).Style(style.Grow(1), style.TextColor(p.warn), style.FontSize(12))
				btn(p, i18n.T("复制草稿")).OnClick(func() { c := ui.Current(); c.WriteClipboard(st.draft); c.Toast(i18n.T("已复制草稿")) })
			})
		}
		a.yamlEditBanner(p)
	})
	ui.TextAreaBase(draft).
		TextRanges(func() []ui.TextRange { draft.Get(); return st.highlightRanges(p) }).Style(style.Grow(1), style.MinHeight(0), style.MinWidth(0), style.Padding(10, diagnosticInset, 16, diagnosticInset), style.Font(codeFont), style.FontSize(11.5), style.LineHeight(1.5), style.TextColor(p.ink2), style.NoWrap(true)).
		Label(i18n.T("编辑 Pod YAML")).
		Disabled(func() bool { a.mainView.yamlStatus.Get(); return st.busy }).
		AutoFocus()
}

// yamlEditBanner 在编辑器上方展示规范检查错误或通过提示。
func (a *app) yamlEditBanner(p *pal) {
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
		ui.Column().Style(style.Gap(6), style.Padding(8, diagnosticInset), style.NoShrink(true), style.Background(p.card.Mix(p.signal, .08)), style.BorderColor(p.signal.Alpha(.28)), style.BorderWidth(0, 0, 1, 0)).Children(func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.NoShrink(true), style.Background(p.signal))
				ui.Text(title).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(p.signal), style.Grow(1), style.MinWidth(0))
				iconBtn(p, i18n.T("关闭错误提示"), func(col style.Color) { ui.Text("×").Style(style.FontSize(15), style.TextColor(col)) }).OnClick(func() {
					defer refreshView()
					st.bannerDismissed = true
				})
			})
			a.pageScroll("pod/errors").Style(style.MaxHeight(140), style.Gap(4)).Selectable().Children(func() {
				for _, msg := range st.errors {
					ui.Text("• "+msg).Style(style.Font(codeFont), style.FontSize(11), style.LineHeight(1.45), style.TextColor(p.ink2))
				}
			})
		})
	case st.checked && st.checkedDraft == st.draft:
		msg := i18n.T("规范检查通过")
		if st.checkOutput != "" {
			msg += " · " + st.checkOutput
		}
		ui.Row().Style(style.Gap(8), style.Padding(6, diagnosticInset), style.NoShrink(true), style.Align(style.Center), style.Background(p.card.Mix(p.good, .08)), style.BorderColor(p.good.Alpha(.25)), style.BorderWidth(0, 0, 1, 0)).Children(func() {
			ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.NoShrink(true), style.Background(p.good))
			ui.Text(msg).Style(style.FontSize(12), style.TextColor(p.good), style.Grow(1), style.MinWidth(0), style.SingleLine(true)).Tooltip(msg)
			iconBtn(p, i18n.T("关闭校验提示"), func(col style.Color) { ui.Text("×").Style(style.FontSize(15), style.TextColor(col)) }).OnClick(func() {
				defer refreshView()
				st.bannerDismissed = true
			})
		})
	}
}

// checkPodYAML 先执行本地规范检查；若连有真实集群则继续做 kubectl apply --dry-run=server 校验。
// openConfirm 为 true 时，校验通过后弹出二次确认弹窗准备执行 kubectl apply。
func (a *app) checkPodYAML(ns, podName string, openConfirm bool) {
	st := &a.yamlEdit
	if st.busy || st.conflict && openConfirm {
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
	go func() { a.win.Update(change(run())) }()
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

// confirmPodYAMLApply 渲染 Pod YAML 应用的二次确认弹窗；确认后才真正执行 kubectl apply。
func (a *app) confirmPodYAMLApply() {
	st := &a.yamlEdit
	if !st.confirm || st.conflict {
		return
	}
	ui.AlertDialog(bindValue(&st.confirm), st.confirmTitle, st.confirmMessage,
		ui.AlertButton{Label: i18n.T("取消"), OnClick: func() { st.plan = k8s.PodYAMLApplyPlan{} }}, ui.AlertButton{Label: i18n.T("确认执行 apply"), Destructive: true, OnClick: func() {
			client := a.client
			key := st.key
			runPlan := st.plan.Run
			st.plan = k8s.PodYAMLApplyPlan{}
			if runPlan == nil || st.conflict {
				return
			}
			st.seq++
			seq := st.seq
			st.busy = true
			st.applying = true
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
					a.yamlEdit.applying = false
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
			go func() { a.win.Update(change(run())) }()
		}})
}

// highlightRanges 为编辑器文本生成带缓存的 YAML 语法高亮区间（按 rune 偏移）。
func (st *podYAMLEditState) highlightRanges(p *pal) []ui.TextRange {
	if st.hlDraft == st.draft && st.hlDark == p.dark && st.hlRanges != nil {
		return st.hlRanges
	}
	st.hlDraft = st.draft
	st.hlDark = p.dark
	st.hlRanges = yamlTextRanges(st.draft, p)
	return st.hlRanges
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
			spans = []ui.Span{{Text: line, Style: style.TextColor(p.good)}}
		} else {
			spans = yamlSpans(line, p)
		}
		cursor := pos
		for _, s := range spans {
			n := utf8.RuneCountInString(s.Text)
			if n > 0 && (style.Resolve(s.Style).TextColor().A > 0 || style.Resolve(s.Style).FontWeight() != 0) {
				ranges = append(ranges, ui.TextRange{
					Start:  cursor,
					End:    cursor + n,
					Color:  style.Resolve(s.Style).TextColor(),
					Weight: style.Resolve(s.Style).FontWeight(),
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
