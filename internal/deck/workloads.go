package deck

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"sigs.k8s.io/yaml"

	"kks/internal/domain"
	"kks/internal/i18n"
	"kks/internal/k8s"
	"kks/internal/service"
	"kks/internal/ui/kit"
	"kks/internal/ui/pages"
)

// ============ 通用扩缩容弹窗 ============

type scaleModalState struct {
	open      bool
	busy      bool
	kind      string
	namespace string
	name      string
	current   int32
	input     string
	err       string
	onDone    func()
}

func (a *app) openScaleModal(kind, ns, name string, current int32, onDone func()) {
	a.scaleModal = scaleModalState{
		open:      true,
		kind:      kind,
		namespace: ns,
		name:      name,
		current:   current,
		input:     strconv.Itoa(int(current)),
		onDone:    onDone,
	}
}

func (a *app) scaleDialog(c *ui.Context, p *kit.Palette) {
	st := &a.scaleModal
	if !st.open {
		return
	}
	ui.DialogBase(c, &st.open, func(back, panel ui.Element) {
		kit.StyleModalDialog(c, p, back, panel, 420)
		ui.Text(c, fmt.Sprintf(i18n.T("扩缩容 %s"), st.kind)).FontSize(16).FontWeight(700).TextColor(p.Ink)
		ui.Text(c, fmt.Sprintf("%s/%s · %s %d", st.namespace, st.name, i18n.T("当前副本数"), st.current)).FontSize(12.5).TextColor(p.Ink2)
		step := func(delta int) {
			n, _ := strconv.Atoi(strings.TrimSpace(st.input))
			n = max(0, n+delta)
			st.input = strconv.Itoa(n)
		}
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			kit.Btn(c, p, "−").Disabled(st.busy).OnClick(func() { step(-1) })
			kit.FilterControl(ui.TextInputBase(c, &st.input).Placeholder("0"), p).
				Width(96).Padding(0, 10).FontSize(14).TextColor(p.Ink).
				Label(i18n.T("目标副本数"))
			kit.Btn(c, p, "+").Disabled(st.busy).OnClick(func() { step(1) })
			ui.Box(c).Grow(1)
			for _, preset := range []int{0, 1, 3} {
				v := preset
				kit.Btn(c, p, strconv.Itoa(v)).Disabled(st.busy).OnClick(func() {
					st.input = strconv.Itoa(v)
				})
			}
		})
		if st.err != "" {
			ui.Text(c, st.err).FontSize(12).TextColor(p.Signal)
		}
		if a.demoMetrics() {
			ui.Text(c, i18n.T("演示模式不执行集群操作")).FontSize(12).TextColor(p.Mute)
		}
		ui.Row(c).Justify(ui.End).Gap(8).Children(func() {
			kit.Btn(c, p, i18n.T("取消")).Disabled(st.busy).OnClick(func() { st.open = false })
			kit.PrimaryBtn(c, p, i18n.T("确认扩缩容")).Disabled(st.busy || a.demoMetrics()).OnClick(func() {
				n, err := strconv.Atoi(strings.TrimSpace(st.input))
				if err != nil || n < 0 {
					st.err = i18n.T("请输入大于等于 0 的整数副本数")
					return
				}
				st.err = ""
				st.busy = true
				kind, ns, name, onDone := st.kind, st.namespace, st.name, st.onDone
				a.runClusterTask(15*time.Second, func(ctx context.Context, client k8s.ClusterClient) func() {
					err := k8s.ScaleWorkload(ctx, client, kind, ns, name, int32(n))
					return func() {
						a.scaleModal.busy = false
						a.recordAudit(ns+"/"+name, "扩缩容 "+kind, err)
						if err != nil {
							a.scaleModal.err = err.Error()
							return
						}
						a.scaleModal.open = false
						a.notice = fmt.Sprintf(i18n.T("%s/%s 副本数已调整为 %d"), kind, name, n)
						a.refreshResources(false)
						if onDone != nil {
							onDone()
						}
					}
				})
			})
		})
	})
}

// ============ 通用危险/运维操作二次确认弹窗 ============

type genericConfirmState struct {
	open        bool
	busy        bool
	destructive bool
	title       string
	message     string
	buttonLabel string
	auditKey    string
	auditAction string
	run         func(context.Context, k8s.ClusterClient) (string, error)
	onDone      func()
}

func (a *app) openGenericConfirm(title, message, buttonLabel string, destructive bool, auditKey, auditAction string, run func(context.Context, k8s.ClusterClient) (string, error), onDone func()) {
	a.genericConfirm = genericConfirmState{
		open:        true,
		destructive: destructive,
		title:       title,
		message:     message,
		buttonLabel: buttonLabel,
		auditKey:    auditKey,
		auditAction: auditAction,
		run:         run,
		onDone:      onDone,
	}
}

func (a *app) confirmGenericAction(c *ui.Context) {
	st := &a.genericConfirm
	if !st.open {
		return
	}
	if ui.AlertDialogWith(c, &st.open, st.title, st.message,
		ui.AlertButton{Label: i18n.T("取消")},
		ui.AlertButton{Label: st.buttonLabel, Destructive: st.destructive}) != 1 {
		return
	}
	if st.run == nil || st.busy {
		return
	}
	runFn, onDone := st.run, st.onDone
	auditKey, auditAction := st.auditKey, st.auditAction
	st.busy = true
	a.runClusterTask(30*time.Second, func(ctx context.Context, client k8s.ClusterClient) func() {
		msg, err := runFn(ctx, client)
		return func() {
			a.genericConfirm = genericConfirmState{}
			if auditKey != "" && auditAction != "" {
				a.recordAudit(auditKey, auditAction, err)
			}
			if err != nil {
				a.notice = i18n.T("操作失败：") + domain.FirstLine(err.Error())
				return
			}
			if msg != "" {
				a.notice = msg
			} else {
				a.notice = i18n.T("操作已提交")
			}
			a.refreshResources(false)
			if onDone != nil {
				onDone()
			}
		}
	})
}

// ============ 新建命名空间弹窗 ============

type createNSModalState struct {
	open bool
	busy bool
	name string
	err  string
}

func (a *app) createNSDialog(c *ui.Context, p *kit.Palette) {
	st := &a.createNSModal
	if !st.open {
		return
	}
	ui.DialogBase(c, &st.open, func(back, panel ui.Element) {
		kit.StyleModalDialog(c, p, back, panel, 420)
		ui.Text(c, i18n.T("新建命名空间")).FontSize(16).FontWeight(700).TextColor(p.Ink)
		ui.Text(c, i18n.T("命名空间名称只能包含小写字母、数字和连字符（DNS-1123 标签）。")).FontSize(12).TextColor(p.Mute)
		kit.FilterControl(ui.TextInputBase(c, &st.name).Placeholder("e.g. staging"), p).
			FillWidth().Padding(0, 10).FontSize(13).TextColor(p.Ink).
			Label(i18n.T("命名空间名称"))
		if st.err != "" {
			ui.Text(c, st.err).FontSize(12).TextColor(p.Signal)
		}
		if a.demoMetrics() {
			ui.Text(c, i18n.T("演示模式不执行集群操作")).FontSize(12).TextColor(p.Mute)
		}
		ui.Row(c).Justify(ui.End).Gap(8).Children(func() {
			kit.Btn(c, p, i18n.T("取消")).Disabled(st.busy).OnClick(func() { st.open = false })
			kit.PrimaryBtn(c, p, i18n.T("创建")).Disabled(st.busy || a.demoMetrics()).OnClick(func() {
				st.name = strings.TrimSpace(st.name)
				if st.name == "" {
					st.err = i18n.T("请输入命名空间名称")
					return
				}
				st.err = ""
				st.busy = true
				nsName := st.name
				a.runClusterTask(15*time.Second, func(ctx context.Context, client k8s.ClusterClient) func() {
					_, err := k8s.CreateNamespace(ctx, client, nsName)
					return func() {
						a.createNSModal.busy = false
						a.recordAudit(nsName, "创建命名空间", err)
						if err != nil {
							a.createNSModal.err = err.Error()
							return
						}
						a.createNSModal = createNSModalState{}
						a.notice = fmt.Sprintf(i18n.T("已创建命名空间 %s"), nsName)
						a.refreshResources(false)
					}
				})
			})
		})
	})
}

// ============ Deployment 详情页（概览 / YAML / 聚合日志 / 修订历史 / 事件） ============

type deploymentDetailState struct {
	tab          int
	key          string
	revisions    []k8s.DeploymentRevision
	revLoading   bool
	revErr       error
	revLoadedKey string

	logText      string
	logErr       error
	logLoading   bool
	logLoadedKey string
	logSearch    string
	logLevel     int
	logChrono    bool
	logListState ui.ListState
	eventState   ui.ListState
}

func (a *app) deploymentByKey(key string) *appsv1.Deployment {
	if a.Deployments == nil {
		return nil
	}
	for i := range a.Deployments.Items {
		d := &a.Deployments.Items[i]
		if d.Namespace+"/"+d.Name == key {
			return d
		}
	}
	return nil
}

func (a *app) podsOfDeployment(dep *appsv1.Deployment) []*corev1.Pod {
	var out []*corev1.Pod
	var sel labels.Selector
	if dep.Spec.Selector != nil {
		sel, _ = metav1.LabelSelectorAsSelector(dep.Spec.Selector)
	}
	for i := range a.Pods {
		pod := &a.Pods[i]
		if pod.Namespace != dep.Namespace {
			continue
		}
		if sel != nil && !sel.Empty() {
			if sel.Matches(labels.Set(pod.Labels)) {
				out = append(out, pod)
			}
		} else if strings.HasPrefix(pod.Name, dep.Name+"-") {
			out = append(out, pod)
		}
	}
	return out
}

func (a *app) deploymentDetail(c *ui.Context, p *kit.Palette, r *ui.Route) {
	ns, name := r.Param("namespace"), r.Param("name")
	key := ns + "/" + name
	dep := a.deploymentByKey(key)
	st := &a.depDetail
	if st.key != key {
		*st = deploymentDetailState{key: key}
		if a.resEdit.active && a.resEdit.key != "Deployment/"+key {
			a.cancelResourceYAMLEdit()
		}
	}
	ui.Column(c).Fill().Children(func() {
		if dep == nil {
			ui.Row(c).Padding(16, kit.PageListInset).AlignItems(ui.Center).Gap(12).Children(func() {
				ui.Text(c, i18n.T("未找到部署：")+key).FontSize(17).FontWeight(700).TextColor(p.Ink2).Grow(1)
				kit.Btn(c, p, i18n.T("返回列表")).OnClick(func() { a.openPage("/deployments") })
			})
			return
		}
		desired := int32(1)
		if dep.Spec.Replicas != nil {
			desired = *dep.Spec.Replicas
		}
		repCol := p.Good
		switch {
		case desired == 0:
			repCol = p.Mute
		case dep.Status.AvailableReplicas == 0:
			repCol = p.Signal
		case dep.Status.AvailableReplicas < desired:
			repCol = p.Warn
		}
		ui.Row(c).Gap(10).Padding(14, kit.PageListInset, 12, kit.PageListInset).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Gap(4).Grow(1).MinWidth(0).Children(func() {
				kit.Kicker(c, p, "Deployment · "+dep.Namespace)
				ui.Row(c).Gap(10).AlignItems(ui.Baseline).Children(func() {
					ui.Text(c, dep.Name).FontSize(22).FontWeight(700).TextColor(p.Ink).SingleLine().Shrink(1).Tooltip(dep.Name)
					kit.Tag(c, p, fmt.Sprintf("%d / %d", dep.Status.AvailableReplicas, desired), repCol)
				})
			})
			kit.Btn(c, p, i18n.T("扩缩容")).OnClick(func() {
				a.openScaleModal("Deployment", dep.Namespace, dep.Name, desired, nil)
			})
			a.clusterBtn(c, p, i18n.T("滚动重启"), false).OnClick(func() {
				a.openGenericConfirm(
					fmt.Sprintf(i18n.T("滚动重启 Deployment · %s"), dep.Name),
					fmt.Sprintf(i18n.T("%s/%s\n将触发滚动重建全部 Pod 实例，服务按发布策略逐步切换。"), dep.Namespace, dep.Name),
					i18n.T("确认重启"), true, dep.Namespace+"/"+dep.Name, "滚动重启 Deployment",
					func(ctx context.Context, client k8s.ClusterClient) (string, error) {
						if err := k8s.RestartWorkload(ctx, client, "Deployment", dep.Namespace, dep.Name); err != nil {
							return "", err
						}
						return fmt.Sprintf(i18n.T("已触发 Deployment/%s 滚动重启"), dep.Name), nil
					}, nil,
				)
			})
			a.clusterBtn(c, p, i18n.T("删除"), true).OnClick(func() {
				rt := k8s.ResourceType{Name: "Deployment", API: "/apis/apps/v1", Resource: "deployments"}
				a.openGenericConfirm(
					fmt.Sprintf(i18n.T("删除 Deployment · %s"), dep.Name),
					fmt.Sprintf(i18n.T("%s/%s\n将永久删除该 Deployment 及其管理的全部 Pod。"), dep.Namespace, dep.Name),
					i18n.T("确认删除"), true, dep.Namespace+"/"+dep.Name, "删除 Deployment",
					func(ctx context.Context, client k8s.ClusterClient) (string, error) {
						if err := rt.Delete(ctx, client, dep.Namespace, dep.Name); err != nil {
							return "", err
						}
						return fmt.Sprintf(i18n.T("已删除 Deployment/%s"), dep.Name), nil
					}, func() { a.openPage("/deployments") },
				)
			})
			kit.IconBtn(c, p, i18n.T("收起"), func(col ui.Color) { ui.Text(c, "×").FontSize(18).TextColor(col) }).Tooltip(i18n.T("收起 · Esc")).OnClick(func() {
				if a.router.CanGoBack() {
					a.router.Back()
				} else {
					a.openPage("/deployments")
				}
			})
		})

		panelBG := p.Card
		if st.tab == 0 {
			panelBG = ui.Transparent
		}
		ui.Column(c).Grow(1).MinHeight(0).Gap(10).Margin(0, kit.PageListInset, 12, kit.PageListInset).Children(func() {
			kit.SlideTabs(c, p, &st.tab, false, i18n.T("概览"), "YAML", i18n.T("聚合日志"), i18n.T("修订历史"), i18n.T("事件"))
			surface := ui.Column(c).Grow(1).MinHeight(0).Radius(kit.CardRadius(c)).Background(panelBG).Clip()
			if panelBG != ui.Transparent {
				surface.Border(1, p.Hair2)
			}
			surface.Children(func() {
				switch st.tab {
				case 1:
					a.deploymentYAMLPanel(c, p, dep)
				case 2:
					a.deploymentAggregatedLogsPanel(c, p, dep)
				case 3:
					a.deploymentRevisionsPanel(c, p, dep)
				case 4:
					a.deploymentEventsPanel(c, p, dep)
				default:
					a.deploymentOverviewPanel(c, p, dep, desired)
				}
			})
		})
	})
}

func (a *app) deploymentOverviewPanel(c *ui.Context, p *kit.Palette, dep *appsv1.Deployment, desired int32) {
	pods := a.podsOfDeployment(dep)
	ui.Box(c).Grow(1).MinHeight(0).Children(func() {
		ui.Scroll(c).Fill().Padding(6, 0, kit.CardGap, 0).ScrollbarInsets(12, 0, 0).Gap(kit.CardGap).Children(func() {
			kit.CardRow(c, func() {
				kit.Card(c, p, i18n.T("概况"), func() {
					strategy := string(dep.Spec.Strategy.Type)
					if strategy == "" {
						strategy = "RollingUpdate"
					}
					rev := dep.Annotations["deployment.kubernetes.io/revision"]
					kit.FactRow(c, func() {
						kit.Fact(c, p, i18n.T("命名空间"), dep.Namespace, p.Ink)
						kit.Fact(c, p, i18n.T("发布策略"), strategy, p.Ink)
						kit.Fact(c, p, i18n.T("当前修订"), kit.OrDash(rev), p.Ink)
						kit.Fact(c, p, i18n.T("创建"), kit.HumanAge(dep.CreationTimestamp.Time), p.Ink2)
					})
					kit.FactRow(c, func() {
						kit.Fact(c, p, i18n.T("期望副本"), strconv.Itoa(int(desired)), p.Ink)
						kit.Fact(c, p, i18n.T("就绪副本"), strconv.Itoa(int(dep.Status.ReadyReplicas)), p.Good)
						kit.Fact(c, p, i18n.T("可用副本"), strconv.Itoa(int(dep.Status.AvailableReplicas)), p.Ink)
						kit.Fact(c, p, i18n.T("已更新"), strconv.Itoa(int(dep.Status.UpdatedReplicas)), p.Ink2)
					})
				})
				kit.Card(c, p, i18n.T("容器镜像"), func() {
					if len(dep.Spec.Template.Spec.Containers) == 0 {
						ui.Text(c, i18n.T("无容器定义")).FontSize(12).TextColor(p.Mute)
					}
					for _, ct := range dep.Spec.Template.Spec.Containers {
						kit.KVLine(c, p, ct.Name, ct.Image)
					}
					if dep.Spec.Selector != nil && len(dep.Spec.Selector.MatchLabels) > 0 {
						ui.Box(c).Height(1).Background(p.Hair2).Margin(4, 0)
						var parts []string
						for _, k := range kit.SortedKeys(dep.Spec.Selector.MatchLabels) {
							parts = append(parts, k+"="+dep.Spec.Selector.MatchLabels[k])
						}
						kit.KVLine(c, p, i18n.T("标签选择器"), strings.Join(parts, ", "))
					}
				})
			})
			kit.CardRow(c, func() {
				kit.Card(c, p, fmt.Sprintf(i18n.T("所属 Pod（%d）"), len(pods)), func() {
					if len(pods) == 0 {
						ui.Text(c, i18n.T("当前无运行中的关联 Pod")).FontSize(12).TextColor(p.Mute)
						return
					}
					ui.Row(c).Justify(ui.End).Padding(0, 0, 4, 0).Children(func() {
						kit.Btn(c, p, i18n.T("在 Pod 列表查看 ↗")).OnClick(func() {
							a.namespace, a.search, a.resourceSearch = dep.Namespace, dep.Name, dep.Name
							a.status = ""
							a.openPage("/pods")
						})
					})
					for _, pod := range pods {
						a.linkedPodRow(c, p, pod, kit.OrDash(pod.Spec.NodeName))
					}
				})
			})
		})
		kit.ScrollEdgeTop(c, p, 18)
	})
}

// linkedPodRow 是 Deployment / Node 概览页共用的可点击关联 Pod 行。
func (a *app) linkedPodRow(c *ui.Context, p *kit.Palette, pd *corev1.Pod, rightMeta string) {
	col := pages.PodStatusColor(p, *pd)
	row := ui.ButtonBase(c).Row().FillWidth().Height(40).Padding(0, 10).Radius(8).Gap(10).AlignItems(ui.Center).
		Label(pd.Name).OnClick(func() { a.openPage("/pod/" + pd.Namespace + "/" + pd.Name) })
	if row.Hovered() {
		row.Background(p.Hover)
	}
	row.Children(func() {
		kit.Dot(c, col)
		kit.Clip(ui.Text(c, pd.Name).FontSize(13).FontWeight(600).TextColor(p.Ink)).Grow(1).MinWidth(0)
		ui.Text(c, rightMeta).FontSize(12).TextColor(p.Mute).NoWrap()
		kit.Tag(c, p, k8s.PodStatusText(pd), col)
		ui.Text(c, kit.HumanAge(pd.CreationTimestamp.Time)).FontSize(11.5).TextColor(p.Mute).Width(54).TextAlign(ui.End)
	})
}

func (a *app) deploymentYAMLPanel(c *ui.Context, p *kit.Palette, dep *appsv1.Deployment) {
	cp := dep.DeepCopy()
	cp.APIVersion = "apps/v1"
	cp.Kind = "Deployment"
	cp.ManagedFields = nil
	rawBytes, _ := yaml.Marshal(cp)
	a.objectYAMLPanel(c, p, "Deployment", dep.Namespace, dep.Name, string(rawBytes))
}

func (a *app) loadDeploymentLogs(dep *appsv1.Deployment) {
	st := &a.depDetail
	key := dep.Namespace + "/" + dep.Name
	st.logLoading = true
	st.logErr = nil
	st.logLoadedKey = key
	pods := a.podsOfDeployment(dep)
	a.runClusterTask(20*time.Second, func(ctx context.Context, client k8s.ClusterClient) func() {
		text, err := service.FetchMultiPodLogs(ctx, client, pods)
		return func() {
			if a.depDetail.key != key {
				return
			}
			a.depDetail.logLoading = false
			a.depDetail.logText = text
			a.depDetail.logErr = err
		}
	})
}

func (a *app) deploymentAggregatedLogsPanel(c *ui.Context, p *kit.Palette, dep *appsv1.Deployment) {
	st := &a.depDetail
	key := dep.Namespace + "/" + dep.Name
	if st.logLoadedKey != key && !st.logLoading {
		a.loadDeploymentLogs(dep)
	}
	var lines []string
	if st.logErr == nil && st.logText != "" {
		lines = kit.FilterLogLines(st.logText, st.logSearch, st.logLevel, st.logChrono)
	}
	ui.Row(c).Gap(10).Padding(10, kit.DiagnosticInset, 10, kit.DiagnosticInset).
		BorderWidth(0, 0, 1, 0).BorderColor(p.Hair2).AlignItems(ui.Center).Shrink(0).Children(func() {
		kit.SearchField(c, p, &st.logSearch, i18n.T("搜索多 Pod 聚合日志"), i18n.T("搜索日志"))
		kit.Seg(c, p, &st.logLevel, i18n.T("全部"), i18n.T("仅警告/错误"))
		ui.Box(c).Grow(1).MinWidth(0)
		kit.Btn(c, p, i18n.T("刷新")).Disabled(st.logLoading).OnClick(func() { a.loadDeploymentLogs(dep) })
		lbl := i18n.T("最新在前")
		if st.logChrono {
			lbl = i18n.T("最早在前")
		}
		if kit.Btn(c, p, lbl).Clicked() {
			st.logChrono = !st.logChrono
		}
		if kit.Btn(c, p, i18n.T("复制")).Disabled(len(lines) == 0).Clicked() {
			c.WriteClipboard(kit.FormatLogsForCopy(lines, true))
			a.notice = fmt.Sprintf(i18n.T("已复制 %d 行日志"), len(lines))
		}
		kit.Btn(c, p, i18n.T("导出")).Disabled(len(lines) == 0).OnClick(func() {
			a.exportLogs(fmt.Sprintf("%s-%s-all.log", dep.Namespace, dep.Name), kit.FormatLogsForCopy(lines, true))
		})
	})
	if st.logLoading {
		kit.PanelNote(c, p, i18n.T("正在聚合各 Pod 日志…"), p.Mute)
		return
	}
	if st.logErr != nil {
		kit.PanelNote(c, p, i18n.T("读取日志失败：")+st.logErr.Error(), p.Signal)
		return
	}
	if st.logText == "" {
		kit.PanelNote(c, p, i18n.T("（无日志输出）"), p.Mute)
		return
	}
	hasTS := false
	for _, ln := range lines {
		_, body := kit.SplitLogContainer(ln, true)
		if ts, _, _ := kit.ParseLogLine(body); ts != "" {
			hasTS = true
			break
		}
	}
	query := strings.TrimSpace(st.logSearch)
	ui.List(c, &st.logListState, len(lines), func(i int) { kit.LogLineWrap(c, p, lines[i], query, hasTS, true, true) }).
		Grow(1).MinHeight(0).Padding(4, kit.DiagnosticInset, 16, kit.DiagnosticInset).Selectable().Children(func() {
		if len(lines) == 0 {
			ui.Text(c, i18n.T("没有符合条件的日志")).FontSize(12.5).TextColor(p.Mute).Padding(40, 0).TextAlign(ui.Center).FillWidth()
		}
	})
}

func (a *app) loadDeploymentRevisions(dep *appsv1.Deployment) {
	st := &a.depDetail
	key := dep.Namespace + "/" + dep.Name
	st.revLoading = true
	st.revErr = nil
	st.revLoadedKey = key
	a.runClusterTask(15*time.Second, func(ctx context.Context, client k8s.ClusterClient) func() {
		revs, err := k8s.DeploymentRevisions(ctx, client, dep.Namespace, dep.Name)
		return func() {
			if a.depDetail.key != key {
				return
			}
			a.depDetail.revLoading = false
			a.depDetail.revisions = revs
			a.depDetail.revErr = err
		}
	})
}

func (a *app) deploymentRevisionsPanel(c *ui.Context, p *kit.Palette, dep *appsv1.Deployment) {
	st := &a.depDetail
	key := dep.Namespace + "/" + dep.Name
	if st.revLoadedKey != key && !st.revLoading {
		a.loadDeploymentRevisions(dep)
	}
	ui.Row(c).Gap(8).Padding(10, kit.DiagnosticInset, 10, kit.DiagnosticInset).
		BorderWidth(0, 0, 1, 0).BorderColor(p.Hair2).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, i18n.T("修订历史（ReplicaSet）")).FontSize(12).FontWeight(600).TextColor(p.Mute).Grow(1)
		kit.Btn(c, p, i18n.T("刷新")).Disabled(st.revLoading).OnClick(func() { a.loadDeploymentRevisions(dep) })
	})
	if st.revLoading {
		kit.PanelNote(c, p, i18n.T("正在加载修订历史…"), p.Mute)
		return
	}
	if st.revErr != nil {
		kit.PanelNote(c, p, i18n.T("读取修订历史失败：")+st.revErr.Error(), p.Signal)
		return
	}
	if len(st.revisions) == 0 {
		kit.PanelNote(c, p, i18n.T("暂无修订历史"), p.Mute)
		return
	}
	ui.Scroll(c).Grow(1).MinHeight(0).Padding(8, kit.DiagnosticInset, 16, kit.DiagnosticInset).Gap(8).Children(func() {
		for _, rev := range st.revisions {
			r := rev
			ui.Row(c).Padding(12, 14).Radius(9).Background(p.Paper2).Border(1, p.Hair2).AlignItems(ui.Center).Gap(12).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, fmt.Sprintf(i18n.T("修订 #%d"), r.Revision)).FontSize(13.5).FontWeight(700).TextColor(p.Ink)
						if r.Current {
							kit.Tag(c, p, i18n.T("当前版本"), p.Good)
						}
						ui.Text(c, r.RSName).Font(kit.CodeFont).FontSize(11.5).TextColor(p.Mute)
					})
					if len(r.Images) > 0 {
						ui.Text(c, strings.Join(r.Images, ", ")).Font(kit.CodeFont).FontSize(11.5).TextColor(p.Ink2).SingleLine().Tooltip(strings.Join(r.Images, "\n"))
					}
					meta := fmt.Sprintf(i18n.T("副本 %d/%d · %s"), r.Ready, r.Replicas, kit.HumanAge(r.CreatedAt))
					if r.Cause != "" {
						meta += " · " + r.Cause
					}
					ui.Text(c, meta).FontSize(11.5).TextColor(p.Mute)
				})
				if !r.Current && r.Revision > 0 {
					a.clusterBtn(c, p, i18n.T("回滚到此版本"), false).OnClick(func() {
						a.openGenericConfirm(
							fmt.Sprintf(i18n.T("回滚 Deployment · %s"), dep.Name),
							fmt.Sprintf(i18n.T("将 %s/%s 的 Pod 模板回滚至修订 #%d（%s）。"), dep.Namespace, dep.Name, r.Revision, strings.Join(r.Images, ", ")),
							i18n.T("确认回滚"), true, dep.Namespace+"/"+dep.Name, fmt.Sprintf("回滚至修订 #%d", r.Revision),
							func(ctx context.Context, client k8s.ClusterClient) (string, error) {
								if err := k8s.RollbackDeployment(ctx, client, dep.Namespace, dep.Name, r.Revision); err != nil {
									return "", err
								}
								return fmt.Sprintf(i18n.T("已回滚 Deployment/%s 至修订 #%d"), dep.Name, r.Revision), nil
							}, func() { a.loadDeploymentRevisions(dep) },
						)
					})
				}
			})
		}
	})
}

func (a *app) deploymentEventsPanel(c *ui.Context, p *kit.Palette, dep *appsv1.Deployment) {
	podNames := map[string]bool{}
	for _, pod := range a.podsOfDeployment(dep) {
		podNames[pod.Name] = true
	}
	var evs []*corev1.Event
	for i := range a.Events {
		ev := &a.Events[i]
		if ev.Namespace != dep.Namespace {
			continue
		}
		if ev.InvolvedObject.Name == dep.Name || podNames[ev.InvolvedObject.Name] {
			evs = append(evs, ev)
		}
	}
	a.eventsPanel(c, p, i18n.T("相关事件"), i18n.T("暂无相关事件"), &a.depDetail.eventState, evs)
}
