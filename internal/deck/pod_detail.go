package deck

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"kks/internal/domain"
	"kks/internal/i18n"
	"kks/internal/service"
	"kks/internal/ui/kit"
	"kks/internal/ui/pages"
)

// ============ Pod 详情页 ============

func detailCloseButton(c *ui.Context, p *kit.Palette) ui.Element {
	return kit.IconBtn(c, p, i18n.T("收起"), func(col ui.Color) { ui.Text(c, "×").FontSize(18).TextColor(col) }).Tooltip(i18n.T("收起 · Esc"))
}

func detailTabs(c *ui.Context, p *kit.Palette, tab *int, transparent bool, labels []string, body func()) {
	ui.Column(c).Grow(1).MinHeight(0).Gap(10).Margin(0, kit.PageListInset, 12, kit.PageListInset).Children(func() {
		kit.SlideTabs(c, p, tab, false, labels...)
		surface := ui.Column(c).Grow(1).MinHeight(0).Radius(kit.CardRadius(c)).Clip()
		if !transparent {
			surface.Background(p.Card).Border(1, p.Hair2)
		}
		surface.Children(body)
	})
}

func (a *App) podDetail(c *ui.Context, p *kit.Palette, r *ui.Route) {
	name := r.Param("name")
	var pod *corev1.Pod
	for i := range a.Pods {
		if a.Pods[i].Namespace == r.Param("namespace") && a.Pods[i].Name == name {
			pod = &a.Pods[i]
			break
		}
	}
	// 用空菜单覆盖框架自带的选区菜单，日志和 YAML 保留独立选区。
	ui.Column(c).Fill().Selectable().ContextMenu(func(*ui.Menu) {}).Children(func() {
		if pod == nil || a.Shell.uid != pod.UID {
			a.Shell.close()
		}
		if pod == nil {
			ui.Text(c, i18n.T("未找到 Pod：")+name).FontSize(17).FontWeight(700).TextColor(p.Ink2).Padding(40, 26)
			return
		}
		// 头：kicker、名字、状态标签；最右是操作与收起按钮。左右边距统一 20pt，与页签和下方卡片对齐。
		ui.Row(c).Gap(14).Padding(14, kit.PageListInset, 12, kit.PageListInset).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Gap(4).Grow(1).MinWidth(0).Children(func() {
				kit.Kicker(c, p, "Pod · "+pod.Namespace)
				ui.Row(c).Gap(10).AlignItems(ui.Baseline).Children(func() {
					ui.Text(c, pod.Name).FontSize(22).FontWeight(700).TextColor(p.Ink).SingleLine().Shrink(1).Tooltip(pod.Name)
					kit.Tag(c, p, domain.PodStatusText(*pod), pages.PodStatusColor(p, *pod)).Tooltip(a.podStatusHint(pod))
				})
			})
			a.podActions(c, p, pod)
			if detailCloseButton(c, p).Clicked() {
				a.Router.Back()
			}
		})

		// 顶部页签和下方内容面板。
		// 概览卡片之间露出工作区底色，其余页签使用实色面板。
		// 切换动画只作用于卡片内的内容层，卡片本身不动，否则整页看着会抖。
		detailTabs(c, p, &a.DetailTab, a.DetailTab == 0 || a.DetailTab == 5, []string{i18n.T("概览"), "YAML", i18n.T("日志"), i18n.T("事件"), i18n.T("关系图"), i18n.T("指标"), i18n.T("终端"), i18n.T("审计")}, func() {
			panel := ui.Column(c).Grow(1).MinHeight(0).Children(func() {
				switch a.DetailTab {
				case 1:
					a.yamlPanel(c, p, pod.Namespace, pod.Name)
				case 2:
					a.logPanel(c, p, pod)
				case 3:
					a.PodEventsPanel(c, p, pod.Namespace, pod.Name)
				case 4:
					a.podMap(c, p, pod)
				case 5:
					a.podMetricsPanel(c, p, pod)
				case 6:
					a.podTerminal(c, p, pod)
				case 7:
					a.podAuditPanel(c, p, pod)
				default:
					a.podOverviewPanel(c, p, pod)
				}
			})
			kit.SlideTab(panel, a.DetailTab)
		})
	})
}

// podOverviewPanel 是详情页「概览」：一张张卡片摊在纸面上，按排查优先级排
// （概况·资源 → 容器 → 状况·归属 → 卷与配置·调度），放不下自己滚动。
// 窗口够宽时同一行的两张卡片并排，变窄放不下就整张换行（见 cardRow）。
func (a *App) podOverviewPanel(c *ui.Context, p *kit.Palette, pod *corev1.Pod) {
	ui.Box(c).Grow(1).MinHeight(0).Children(func() {
		ui.Scroll(c).Fill().Padding(6, 0, kit.CardGap, 0).ScrollbarInsets(12, 0, 0).Gap(kit.CardGap).Children(func() {
			kit.CardRow(c, func() {
				a.podFacts(c, p, pod)
				a.podResources(c, p, pod)
			})
			a.containerCards(c, p, pod)
			kit.CardRow(c, func() {
				pages.PodConditionsCard(c, p, pod)
				a.podOwnership(c, p, pod)
			})
			kit.CardRow(c, func() {
				a.podConfig(c, p, pod)
				pages.PodSchedulingCard(c, p, pod)
			})
		})
		kit.ScrollEdgeTop(c, p, 18)
	})
}

// podFacts 是概况：第一眼要看的运行事实，按固定 4 列排布保证上下对齐。
func (a *App) podFacts(c *ui.Context, p *kit.Palette, pod *corev1.Pod) {
	ready, total := domain.PodReadyCount(*pod)
	readyCol := pages.PodStatusColor(p, *pod)
	kit.Card(c, p, i18n.T("概况"), func() {
		ui.Column(c).Gap(kit.CardGap).Children(func() {
			kit.FactRow(c, func() {
				if pod.Spec.NodeName != "" {
					kit.FactLink(c, p, i18n.T("节点"), pod.Spec.NodeName, a.nodeColor(p, pod.Spec.NodeName), i18n.T("查看节点 ")+pod.Spec.NodeName, func() {
						a.OpenPage("/nodes")
					})
				} else {
					kit.Fact(c, p, i18n.T("节点"), "", p.Ink)
				}
				kit.Fact(c, p, i18n.T("就绪"), fmt.Sprintf("%d/%d", ready, total), readyCol)
				kit.Fact(c, p, i18n.T("重启次数"), fmt.Sprint(domain.PodRestarts(*pod)), p.Ink)
				factTime(c, p, i18n.T("创建时间"), &pod.CreationTimestamp)
			})
			kit.FactRow(c, func() {
				kit.Fact(c, p, "Pod IP", pod.Status.PodIP, p.Ink)
				kit.Fact(c, p, i18n.T("节点 IP"), pod.Status.HostIP, p.Ink)
				kit.Fact(c, p, i18n.T("服务质量等级（QoS）"), string(pod.Status.QOSClass), p.Ink)
				factTime(c, p, i18n.T("启动时间"), pod.Status.StartTime)
			})
			kit.FactRow(c, func() {
				kit.Fact(c, p, i18n.T("Pod 阶段"), string(pod.Status.Phase), p.Ink)
				if pod.Spec.ServiceAccountName == "" {
					kit.Fact(c, p, i18n.T("服务账号"), "", p.Ink)
				} else {
					kit.FactLink(c, p, i18n.T("服务账号"), pod.Spec.ServiceAccountName, p.Ink, i18n.T("查看服务账号"), func() {
						a.openMapRef(service.GraphRef{Kind: "ServiceAccount", Namespace: pod.Namespace, Name: pod.Spec.ServiceAccountName})
					})
				}
				kit.Fact(c, p, i18n.T("重启策略"), string(pod.Spec.RestartPolicy), p.Ink)
				if pod.Status.Reason != "" {
					kit.Fact(c, p, i18n.T("原因"), pod.Status.Reason, p.Warn)
				} else {
					kit.Fact(c, p, i18n.T("命名空间"), pod.Namespace, p.Ink)
				}
			})
		})
	})
}

// nodeColor 给节点名着色：Pod 落在没就绪的节点上时标红，一眼看得出卡在哪。
func (a *App) nodeColor(p *kit.Palette, name string) ui.Color {
	for i := range a.Nodes {
		if a.Nodes[i].Name == name && !domain.NodeReady(a.Nodes[i]) {
			return p.Signal
		}
	}
	return p.Ink
}

// factTime 是时间类的键值：值写「多久以前」，悬停看完整时间——对着日志和事件查的时候要用。
func factTime(c *ui.Context, p *kit.Palette, k string, t *metav1.Time) {
	if t == nil {
		kit.Fact(c, p, k, "", p.Ink)
		return
	}
	kit.Fact(c, p, k, kit.HumanAge(t.Time), p.Ink).Tooltip(kit.ExactTime((t).Time))
}

// exactTime 把时间写成当地的完整时间。

// podResources 是资源：实时用量对着请求和上限看，快顶到上限的占比标色。
// 用量读自 metrics-server（a.podUsage），没采到就只列请求和上限。
func (a *App) podResources(c *ui.Context, p *kit.Palette, pod *corev1.Pod) {
	u, has := a.PodUsage[domain.PodKey(pod)]
	cpuUsed, memUsed := int64(u.Cores*1000+.5), u.MemBytes>>20<<20 // 内存用量取整到 Mi，不然会写成一长串字节

	kit.Card(c, p, i18n.T("资源"), func() {
		ui.Column(c).Gap(14).Children(func() {
			kit.UsageRow(c, p, "CPU", has, cpuUsed, domain.PodCPURequest(*pod), domain.PodCPULimit(*pod), domain.CPUQuantity, p.Green)
			kit.UsageRow(c, p, i18n.T("内存"), has, memUsed, domain.PodMemRequest(*pod), domain.PodMemLimit(*pod), domain.MemQuantity, p.Blue)
			if !has {
				note := ui.Text(c, i18n.T("暂无用量数据")).FontSize(11).TextColor(p.Mute)
				if a.MetricsErr != "" {
					note.Tooltip(a.MetricsErr)
				}
			}
		})
	})
}

// podOwnership 是归属：谁创建的它（控制器）、标签和注解。
func (a *App) podOwnership(c *ui.Context, p *kit.Palette, pod *corev1.Pod) {
	if len(pod.OwnerReferences) == 0 && len(pod.Labels) == 0 && len(pod.Annotations) == 0 && pod.UID == "" && pod.ResourceVersion == "" {
		return
	}
	kit.Card(c, p, i18n.T("所属控制器与元数据"), func() {
		for _, ref := range pod.OwnerReferences {
			label := ref.Kind + " / " + ref.Name
			if ref.Kind == "ReplicaSet" || ref.Kind == "Deployment" {
				kit.KVLink(c, p, i18n.T("控制器"), label, i18n.T("查看部署"), func() { a.OpenPage("/deployments") })
			} else {
				kit.KVLine(c, p, i18n.T("控制器"), label)
			}
		}
		if pod.UID != "" {
			kit.KVLine(c, p, "UID", string(pod.UID))
		}
		if pod.ResourceVersion != "" {
			kit.KVLine(c, p, i18n.T("资源版本"), pod.ResourceVersion)
		}
		if manager := pod.Labels["app.kubernetes.io/managed-by"]; manager != "" {
			kit.KVLine(c, p, i18n.T("管理工具"), manager)
		}
		if len(pod.Labels) > 0 {
			kit.Subhead(c, p, i18n.T("标签"))
			ui.Row(c).Wrap().Gap(6).Children(func() {
				for _, k := range kit.SortedKeys(pod.Labels) {
					v := pod.Labels[k]
					pair := k + "=" + v
					// Shrink(1)：ButtonBase 默认 Shrink(0)，超长芯片不能收缩会整块顶出卡片；
					// 配合 SingleLine 的键值，放不下就按内容比例省略。
					chip := ui.ButtonBase(c).Row().Shrink(1).Gap(4).Padding(3, 8).Radius(6).Background(p.Paper2).Border(1, p.Hair).
						AlignItems(ui.Center).Tooltip(i18n.T("点击复制 ") + pair).OnClick(func() {
						c.WriteClipboard(pair)
						a.Notice = i18n.T("已复制 ") + pair
					})
					if chip.Hovered() {
						chip.BorderColor(p.Mute)
					}
					chip.Children(func() {
						// SingleLine 而不是 NoWrap：超长的键或值要能省略，
						// NoWrap 的最低宽度是整行，放不下会把整块芯片顶出卡片。
						ui.Text(c, k).FontSize(11.5).TextColor(p.Mute).SingleLine()
						ui.Text(c, "=").FontSize(11).TextColor(p.Mute.Alpha(.6)).NoWrap()
						ui.Text(c, v).FontSize(11.5).FontWeight(500).TextColor(p.Ink).SingleLine()
					})
				}
			})
		}
		if len(pod.Annotations) > 0 {
			kit.Subhead(c, p, i18n.T("注解"))
			for _, k := range kit.SortedKeys(pod.Annotations) {
				value := pod.Annotations[k]
				if k == "kubectl.kubernetes.io/last-applied-configuration" {
					value = i18n.T("完整配置见 YAML")
				}
				kit.KVLine(c, p, k, value)
			}
		}
	})
}

// podConfig 是卷与配置：挂了哪些卷、挂在哪个容器的什么路径，环境变量引用了哪些
// ConfigMap 和 Secret。只列来源名，不展示环境变量的值——那里面常有密钥。
func (a *App) podConfig(c *ui.Context, p *kit.Palette, pod *corev1.Pod) {
	var vols []corev1.Volume
	for _, v := range pod.Spec.Volumes {
		if !domain.IsServiceAccountToken(v) {
			vols = append(vols, v)
		}
	}
	envs := domain.EnvRefs(*pod)
	if len(vols) == 0 && len(envs) == 0 {
		return
	}
	kit.Card(c, p, i18n.T("卷与配置"), func() {
		for _, v := range vols {
			src := domain.VolumeSource(v)
			mounts := strings.Join(domain.VolumeMounts(*pod, v.Name), "  ")
			if v.ConfigMap != nil || v.Secret != nil {
				kindIdx, query := 0, ""
				if v.ConfigMap != nil {
					query = v.ConfigMap.Name
				} else {
					kindIdx, query = 1, v.Secret.SecretName
				}
				kit.KVLink(c, p, src, mounts, i18n.T("前往配置页查看 ")+query, func() {
					a.OpenPage("/config")
					a.LoadBrowser("/config", domain.CatalogPages["/config"].Kinds[kindIdx], pod.Namespace, query)
				})
			} else {
				kit.KVLine(c, p, src, mounts)
			}
		}
		if len(envs) > 0 {
			kit.KVLine(c, p, i18n.T("环境变量引用"), strings.Join(envs, " · "))
		}
	})
}

// podDetailCache 在主线程维护，后台只读取请求参数。
type PodDetailCache struct {
	Key, Text string
	Err       error
	Pending   context.Context
	cancel    context.CancelFunc
}

func (c *PodDetailCache) Clear() {
	if c.cancel != nil {
		c.cancel()
	}
	*c = PodDetailCache{}
}

func (c *PodDetailCache) Load(key string, timeout time.Duration, dispatch func(func()), fetch func(context.Context) (string, error), done func(error)) {
	if c.Key == key {
		return
	}
	c.Clear()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	c.Key, c.Pending, c.cancel = key, ctx, cancel
	run := func() func() {
		defer cancel()
		text, err := fetch(ctx)
		return func() {
			// 即使刷新后再次请求同一个键，也只接收最新请求。
			if c.Pending != ctx {
				return
			}
			*c = PodDetailCache{Key: key, Text: text, Err: err}
			done(err)
		}
	}
	if dispatch == nil {
		run()()
		return
	}
	go func() { dispatch(run()) }()
}

func (a *App) cachedDetail(cache *PodDetailCache, ns, name string, fetch func(context.Context) (string, error)) (string, error, bool) {
	timeout, action, msg := 15*time.Second, "读取日志", "读取 Pod 日志失败"
	if cache == &a.YAMLCache {
		timeout, action, msg = 10*time.Second, "查看 YAML", "读取 Pod YAML 失败"
	}
	var dispatch func(func())
	if a.win != nil {
		dispatch = a.win.Update
	}
	cache.Load(ns+"/"+name, timeout, dispatch, fetch, func(err error) {
		target, _, _ := strings.Cut(cache.Key, "#")
		a.recordAudit(target, action, err)
		if err != nil {
			a.desktop("/pods", i18n.T(msg), service.LevelWarning)
		}
	})
	return cache.Text, cache.Err, cache.Pending != nil
}

func (a *App) eventsPanel(c *ui.Context, p *kit.Palette, title, empty string, state *ui.ListState, matches func(*corev1.Event) bool) {
	var items []kit.EventItem
	for i := range a.Events {
		ev := &a.Events[i]
		if matches(ev) {
			items = append(items, kit.EventItem{Age: kit.HumanAge(domain.EventTime(*ev)), Type: ev.Type, Message: ev.Message})
		}
	}
	kit.EventPanel(c, p, title, empty, state, items)
}

// podEventsPanel 是这个 Pod 的事件：类型是小标签，正文可以换行读完整。
func (a *App) PodEventsPanel(c *ui.Context, p *kit.Palette, ns, podName string) {
	a.eventsPanel(c, p, i18n.T("Pod 事件"), i18n.T("该 Pod 暂无事件"), &a.eventState, func(ev *corev1.Event) bool {
		return ev.InvolvedObject.Namespace == ns && ev.InvolvedObject.Name == podName
	})
}
