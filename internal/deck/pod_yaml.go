package deck

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"kks/internal/domain"
	"kks/internal/i18n"
	"kks/internal/k8s"
	"kks/internal/service"
	"kks/internal/ui/kit"
)

// podYAMLEditState 保存 Pod 详情页 YAML 编辑态、校验结果与二次确认弹窗状态。
type PodYAMLEditState struct {
	YAMLEditor
	errorTitle                   string
	bannerDismissed              bool
	confirmTitle, confirmMessage string
	plan                         k8s.PodYAMLApplyPlan
}

// beginPodYAMLEdit 进入 Pod YAML 编辑态，加载去掉只读噪声字段后的清单并聚焦编辑器。
func (a *App) beginPodYAMLEdit(c *ui.Context, ns, podName, rawYAML string) {
	editable := k8s.EditablePodYAML(rawYAML)
	a.YAMLFindOpen = false
	a.YAMLEdit = PodYAMLEditState{YAMLEditor: YAMLEditor{
		Active: true, Key: ns + "/" + podName, original: editable, Draft: editable, seq: a.YAMLEdit.seq + 1,
	}}
	a.YAMLEdit.focus.Focus(c)
}

func (a *App) cancelPodYAMLEdit() {
	a.YAMLEdit = PodYAMLEditState{YAMLEditor: YAMLEditor{seq: a.YAMLEdit.seq + 1}}
}

func (a *App) ResetPodYAMLEdit() {
	st := &a.YAMLEdit
	st.Draft = st.original
	st.Check = yamlCheck{}
	st.errorTitle = ""
	st.Errors = nil
	st.bannerDismissed = false
	st.Confirm = false
	st.plan = k8s.PodYAMLApplyPlan{}
}

// yamlEditPanel 渲染 Pod YAML 编辑模式：工具栏、规范检查反馈条与等宽高亮编辑器。
func (a *App) yamlEditPanel(c *ui.Context, p *kit.Palette, ns, podName string) {
	st := &a.YAMLEdit
	errTitle := st.errorTitle
	if errTitle == "" && len(st.Errors) > 0 {
		errTitle = fmt.Sprintf(i18n.T("YAML 规范检查未通过（%d 项）"), len(st.Errors))
	}
	st.panel(c, p, kit.YAMLEditorConfig{
		Title:        i18n.T("编辑 Pod YAML"),
		EditorKey:    "pod-yaml-editor:" + st.Key,
		EditorLabel:  i18n.T("编辑 Pod YAML"),
		ErrorTitle:   errTitle,
		SuccessNote:  i18n.T("规范检查通过") + " · ",
		BannerHidden: st.bannerDismissed,
		OnDismiss:    func() { st.bannerDismissed = true },
		CheckLabel:   i18n.T("检查规范"),
		CheckTip:     i18n.T("检查 YAML 语法、Pod 字段规范与服务端校验"),
		ErrorTag:     i18n.T("规范未通过"),
		CheckedTag:   i18n.T("规范已通过"),
		ResetTip:     i18n.T("还原为当前集群 Pod YAML"),
		ApplyTip:     i18n.T("先检查规范，通过后弹窗确认执行 kubectl apply · ⌘S"),
		OnCancel:     a.cancelPodYAMLEdit,
		OnReset:      a.ResetPodYAMLEdit,
		OnCheck:      func() { a.checkPodYAML(ns, podName, false) },
		OnApply:      func() { a.checkPodYAML(ns, podName, true) },
	})
}

// checkPodYAML 先执行本地规范检查；若连有真实集群则继续做 kubectl apply --dry-run=server 校验。
// openConfirm 为 true 时，校验通过后弹出二次确认弹窗准备执行 kubectl apply。
func (a *App) checkPodYAML(ns, podName string, openConfirm bool) {
	st := &a.YAMLEdit
	if st.busyLabel != "" {
		return
	}
	draft := st.Draft
	st.errorTitle = ""
	st.Errors = nil
	st.bannerDismissed = false
	st.Confirm = false
	st.plan = k8s.PodYAMLApplyPlan{}

	// 第一步：本地语法与 Pod 规范检查（同步快速完成）。
	if _, issues := k8s.ValidatePodYAML(draft, ns, podName); len(issues) > 0 {
		st.Check = yamlCheck{}
		st.errorTitle = fmt.Sprintf(i18n.T("YAML 规范检查未通过（%d 项）"), len(issues))
		st.Errors = issues
		return
	}

	// 第二步：服务端 dry-run 校验（kubectl apply --dry-run=server -f -）。
	key := ns + "/" + podName
	seq := st.start(i18n.T("正在检查规范…"))

	a.RunClusterTask(20*time.Second, func(ctx context.Context, client k8s.ClusterClient) func() {
		plan, err := k8s.PreparePodYAMLApply(ctx, client, ns, podName, draft)
		return func() {
			if st.Key != key || !st.finish(seq) {
				return
			}
			if err != nil {
				a.YAMLEdit.Check = yamlCheck{}
				a.YAMLEdit.bannerDismissed = false
				var valErr *k8s.PodYAMLValidationError
				if errors.As(err, &valErr) {
					a.YAMLEdit.errorTitle = fmt.Sprintf(i18n.T("YAML 规范检查未通过（%d 项）"), len(valErr.Issues))
					a.YAMLEdit.Errors = valErr.Issues
				} else {
					a.YAMLEdit.errorTitle = i18n.T("服务端规范校验未通过")
					a.YAMLEdit.Errors = domain.SplitErrorLines(err.Error())
				}
				return
			}
			a.YAMLEdit.Check.Draft = draft
			a.YAMLEdit.Check.note = plan.DryRunOutput
			if a.YAMLEdit.Check.note == "" {
				a.YAMLEdit.Check.note = i18n.T("服务端 dry-run 校验通过")
			}
			a.YAMLEdit.Errors = nil
			a.YAMLEdit.bannerDismissed = false
			if !openConfirm {
				a.Notice = i18n.T("Pod YAML 规范检查通过")
				return
			}
			a.openPodYAMLConfirm(ns, podName, plan)
		}
	})
}

func (a *App) openPodYAMLConfirm(ns, podName string, plan k8s.PodYAMLApplyPlan) {
	st := &a.YAMLEdit
	added, removed := k8s.YAMLChangeStats(st.original, st.Draft)
	diffLine := fmt.Sprintf(i18n.T("变更概览：+%d / -%d 行"), added, removed)
	if added == 0 && removed == 0 {
		diffLine = i18n.T("变更概览：与当前集群配置一致（无行变更）")
	}
	dryNote := plan.DryRunOutput
	if dryNote == "" {
		dryNote = i18n.T("dry-run 校验通过")
	}
	clusterName := ""
	if a.Client != nil {
		clusterName = a.Client.Config().Name
	}
	st.confirmTitle = fmt.Sprintf(i18n.T("应用 Pod YAML · %s"), clusterName)
	st.confirmMessage = fmt.Sprintf(i18n.T("%s/%s\n规范检查已通过（%s）。\n%s\n\n将执行：%s\n确认后将直接把修改应用到目标集群。"),
		ns, podName, dryNote, diffLine, plan.Command)
	st.plan = plan
	st.Confirm = true
}

// confirmPodYAMLApply 渲染 Pod YAML 应用的二次确认弹窗（含行级 Diff 预览）；确认后才真正执行 apply。
func (a *App) confirmPodYAMLApply(c *ui.Context, p *kit.Palette) {
	st := &a.YAMLEdit
	if !st.Confirm {
		return
	}
	diffLines := k8s.YAMLDiff(st.original, st.Draft)
	kit.YAMLDiffConfirmDialog(c, p, kit.YAMLDiffConfirmConfig{
		Open:         &st.Confirm,
		Title:        st.confirmTitle,
		Message:      st.confirmMessage,
		DiffLines:    toKitDiffLines(diffLines),
		ConfirmLabel: i18n.T("确认执行 apply"),
		Danger:       true,
		OnCancel:     func() { st.plan = k8s.PodYAMLApplyPlan{} },
		OnConfirm:    func() { a.executePodYAMLApply() },
	})
}

func (a *App) executePodYAMLApply() {
	st := &a.YAMLEdit
	key := st.Key
	runPlan := st.plan.Run
	st.plan = k8s.PodYAMLApplyPlan{}
	if runPlan == nil {
		return
	}
	seq := st.start(i18n.T("正在执行 kubectl apply…"))
	st.Errors = nil
	st.errorTitle = ""

	a.RunClusterTask(30*time.Second, func(ctx context.Context, client k8s.ClusterClient) func() {
		out, err := runPlan(ctx)
		return func() {
			a.recordAudit(key, "应用 YAML", err)
			if st.Key != key || !st.finish(seq) {
				return
			}
			if err != nil {
				a.YAMLEdit.Check = yamlCheck{}
				a.YAMLEdit.errorTitle = i18n.T("kubectl apply 执行失败")
				a.YAMLEdit.Errors = domain.SplitErrorLines(err.Error())
				a.YAMLEdit.bannerDismissed = false
				a.Notice = i18n.T("kubectl apply 失败：") + domain.FirstLine(err.Error())
				a.desktop("/pods", i18n.T("Pod YAML 应用失败"), service.LevelCritical)
				return
			}
			a.cancelPodYAMLEdit()
			a.YAMLCache.Clear()
			notice := i18n.T("kubectl apply 已执行")
			if out != "" {
				notice = i18n.T("kubectl apply 成功：") + domain.FirstLine(out)
			}
			a.Notice = notice
			a.desktop("/pods", notice, service.LevelInfo)
			a.RefreshResources(false)
		}
	})
}

func (a *App) yamlView(c *ui.Context, p *kit.Palette, y, query string) {
	kit.YAMLView(c, p, y, query, a.YAMLFold)
}

// yamlPanel 是 Pod 的 YAML：等宽字体，可以选中复制，也支持编辑、规范检查与 kubectl apply。
// ⌘F 在工具栏原位展开查找框（不遮挡按钮），显示命中行数；Esc 关闭。
func (a *App) yamlPanel(c *ui.Context, p *kit.Palette, ns, podName string) {
	if a.YAMLEdit.Active && a.YAMLEdit.Key != ns+"/"+podName {
		a.cancelPodYAMLEdit()
	}
	if a.YAMLEdit.Active {
		a.yamlEditPanel(c, p, ns, podName)
		return
	}
	if c.Shortcut(ui.Cmd, ui.KeyF) {
		a.YAMLFindOpen = true
		a.yamlFindFocus.SelectAll()
	}
	client := a.Client
	y, yErr, loading := a.cachedDetail(&a.YAMLCache, ns, podName, func(ctx context.Context) (string, error) {
		return client.PodYAML(ctx, ns, podName)
	})
	if loading {
		kit.PanelNote(c, p, i18n.T("正在加载…"), p.Mute)
		return
	}
	if yErr != nil {
		kit.PanelNote(c, p, i18n.T("读取 YAML 失败：")+yErr.Error(), p.Signal)
		return
	}
	query := ""
	if a.YAMLFindOpen {
		query = a.YAMLSearch
	}
	filtered, hits := kit.FilterYAML(y, query)
	ls := kit.YAMLTree(y)
	topPaths, allPaths := kit.YAMLBranchPaths(ls)
	allCollapsed := len(topPaths) > 0
	for _, path := range topPaths {
		if *a.YAMLOpen(path) {
			allCollapsed = false
			break
		}
	}
	ui.Row(c).Gap(8).Padding(10, kit.DiagnosticInset, 10, kit.DiagnosticInset).
		BorderWidth(0, 0, 1, 0).BorderColor(p.Hair2).
		AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, "Pod YAML").FontSize(12).FontWeight(600).TextColor(p.Mute).Grow(1).NoWrap()
		if a.YAMLFindOpen {
			kit.SearchField(c, p, &a.YAMLSearch, i18n.T("搜索 YAML"), i18n.T("搜索 YAML")).Bind(&a.yamlFindFocus)
			if strings.TrimSpace(query) != "" {
				ui.Text(c, fmt.Sprintf(i18n.T("命中 %d 行"), hits)).FontSize(11).FontFeatures("tnum").TextColor(p.Mute).NoWrap()
			}
			if kit.IconBtn(c, p, i18n.T("关闭查找"), func(col ui.Color) { ui.Text(c, "×").FontSize(16).TextColor(col) }).Tooltip(i18n.T("关闭查找 · Esc")).Clicked() {
				a.YAMLFindOpen = false
			}
		} else {
			if len(topPaths) > 0 {
				foldLabel := i18n.T("全部收起")
				if allCollapsed {
					foldLabel = i18n.T("全部展开")
				}
				if kit.Btn(c, p, foldLabel).Clicked() {
					if allCollapsed {
						for _, path := range allPaths {
							*a.YAMLOpen(path) = true
						}
					} else {
						for _, path := range topPaths {
							*a.YAMLOpen(path) = false
						}
					}
				}
			}
			if kit.Btn(c, p, i18n.T("查找")).Tooltip(i18n.T("查找 · ⌘F")).Clicked() {
				a.YAMLFindOpen = true
				a.yamlFindFocus.SelectAll()
			}
		}
		if kit.Btn(c, p, i18n.T("复制 YAML")).Clicked() {
			c.WriteClipboard(y)
			a.Notice = i18n.T("YAML 已复制")
		}
		kit.Btn(c, p, i18n.T("编辑")).Disabled(a.PodAction.Busy || a.YAMLEdit.busyLabel != "").Tooltip(i18n.T("编辑 Pod YAML 并通过 kubectl apply 应用")).OnClick(func() {
			a.beginPodYAMLEdit(c, ns, podName, y)
		})
	})
	if filtered == "" {
		kit.PanelNote(c, p, i18n.T("没有匹配「")+strings.TrimSpace(query)+i18n.T("」的行"), p.Mute)
	} else {
		a.yamlView(c, p, filtered, query)
	}
}

func (a *App) YAMLOpen(path string) *bool {
	return kit.YAMLOpen(a.YAMLFold, path)
}
