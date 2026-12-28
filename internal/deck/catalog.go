package deck

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/yaml"

	"kks/internal/domain"
	"kks/internal/i18n"
	"kks/internal/k8s"
	"kks/internal/service"
	"kks/internal/ui/kit"
)

type resourceBrowser struct {
	route, Namespace, Query string
	Kind                    k8s.ResourceType
	Rows                    []domain.ResourceRow
	list                    ui.ListState
	Err                     error
	cancel                  context.CancelFunc
	Selected                *domain.ResourceRow
	manifest                string

	// Secret 按需解密状态
	secretLoading  bool
	secretErr      error
	secretDecoded  map[string]string
	secretRevealed map[string]bool
	secretFullYAML string

	// Service Endpoints 状态
	epKey     string
	epLoading bool
	epErr     error
	endpoints []k8s.ServiceEndpoint
}

func (a *App) closeBrowser() {
	if a.Browser != nil && a.Browser.cancel != nil {
		a.Browser.cancel()
	}
	a.Browser = nil
}

func (a *App) LoadBrowser(route string, kind k8s.ResourceType, ns, query string) {
	a.closeBrowser()
	b := &resourceBrowser{route: route, Kind: kind, Namespace: ns, Query: query}
	a.Browser = b
	if a.Client == nil {
		b.Err = fmt.Errorf("%s", i18n.T("请先连接集群"))
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	b.cancel = cancel
	client := a.Client
	a.background(func() func() {
		defer cancel()
		objs, err := kind.List(ctx, client, ns)
		rows := make([]domain.ResourceRow, len(objs))
		for i, obj := range objs {
			rows[i] = domain.DescribeResource(kind, obj)
		}
		return func() {
			if a.Browser != b {
				return
			}
			b.Rows, b.Err, b.cancel = rows, err, nil
			if err != nil {
				a.desktop(route, i18n.T("读取资源列表失败"), service.LevelWarning)
			}
		}
	})
}

func (a *App) loadSecretDetail(b *resourceBrowser, row *domain.ResourceRow) {
	if b.secretLoading || a.Client == nil {
		return
	}
	b.secretLoading = true
	b.secretErr = nil
	kind, ns, name := b.Kind, row.Obj.GetNamespace(), row.Obj.GetName()
	a.RunClusterTask(15*time.Second, func(ctx context.Context, client k8s.ClusterClient) func() {
		obj, err := kind.Get(ctx, client, ns, name)
		return func() {
			if a.Browser != b {
				return
			}
			b.secretLoading = false
			if err != nil {
				b.secretErr = err
				return
			}
			decoded := map[string]string{}
			if data, ok := obj.Object["data"].(map[string]any); ok {
				for k, v := range data {
					if enc, ok := v.(string); ok {
						if raw, decErr := base64.StdEncoding.DecodeString(enc); decErr == nil {
							decoded[k] = string(raw)
						} else {
							decoded[k] = enc
						}
					}
				}
			}
			if strData, ok := obj.Object["stringData"].(map[string]any); ok {
				for k, v := range strData {
					if str, ok := v.(string); ok {
						decoded[k] = str
					}
				}
			}
			b.secretDecoded = decoded
			b.secretRevealed = map[string]bool{}
			if full, mErr := yaml.Marshal(obj.Object); mErr == nil {
				b.secretFullYAML = string(full)
			}
		}
	})
}

func (a *App) ensureServiceEndpoints(b *resourceBrowser, row *domain.ResourceRow) {
	key := row.Obj.GetNamespace() + "/" + row.Obj.GetName()
	if b.epKey == key || b.epLoading || a.Client == nil {
		return
	}
	b.epKey = key
	b.epLoading = true
	b.epErr = nil
	b.endpoints = nil
	ns, name := row.Obj.GetNamespace(), row.Obj.GetName()
	a.RunClusterTask(10*time.Second, func(ctx context.Context, client k8s.ClusterClient) func() {
		eps, err := k8s.ListServiceEndpoints(ctx, client, ns, name)
		return func() {
			if a.Browser != b || b.epKey != key {
				return
			}
			b.epLoading = false
			b.endpoints = eps
			b.epErr = err
		}
	})
}

var resourceCols = []kit.Column{
	{Title: "名称", Grow: 3, Min: 180}, {Title: "命名空间", Grow: 1.5, Min: 98}, {Title: "摘要", Grow: 3, Min: 164}, {Title: "创建", W: 76},
}

func (a *App) workloadTabs(c *ui.Context, p *kit.Palette, active int) {
	kinds := domain.CatalogPages["/workloads"].Kinds
	labels := make([]string, 0, len(kinds)+1)
	labels = append(labels, "Deployment")
	for _, k := range kinds {
		name := k.Name
		if name == "HorizontalPodAutoscaler" {
			name = "HPA"
		}
		labels = append(labels, name)
	}
	ui.Row(c).Padding(0, kit.PageListInset, 8, kit.PageListInset).AlignItems(ui.Center).Children(func() {
		kit.SlideTabsOnSelect(c, p, active, false, func(i int) {
			if i == active {
				return
			}
			if i == 0 {
				a.OpenPage("/deployments")
				return
			}
			kind := kinds[i-1]
			a.OpenPage("/workloads")
			a.LoadBrowser("/workloads", kind, "", "")
		}, labels...)
	})
}

func (a *App) catalog(c *ui.Context, p *kit.Palette, route string) {
	page := domain.CatalogPages[route]
	if a.Browser == nil || a.Browser.route != route {
		a.LoadBrowser(route, page.Kinds[0], "", "")
	}
	b := a.Browser
	ui.Column(c).Fill().Children(func() {
		if b.Selected != nil && !a.ResEdit.Active && c.Shortcut(0, ui.KeyEscape) {
			b.Selected = nil
			b.manifest = ""
			b.secretDecoded = nil
			b.secretRevealed = nil
			b.secretFullYAML = ""
		}
		if b.Selected != nil {
			a.catalogDetail(c, p, route, page.Title, page.Kinds[0], b)
			return
		}
		rows := b.Rows
		if q := strings.ToLower(strings.TrimSpace(b.Query)); q != "" {
			rows = nil
			for _, r := range b.Rows {
				if strings.Contains(strings.ToLower(r.Name+" "+r.Obj.GetNamespace()+" "+r.Summary), q) {
					rows = append(rows, r)
				}
			}
		}
		sub := fmt.Sprintf(i18n.T("%d 个"), len(rows))
		if b.Kind.Helm() {
			sub = fmt.Sprintf(i18n.T("%d 条发布记录"), len(rows))
		}
		group := i18n.T("资源")
		if IsExtraResourceRoute(route) {
			group = i18n.T("配置与扩展")
		}
		kit.PageHead(c, p, group, i18n.T(page.Title), sub, func() {
			if !b.Kind.Helm() {
				kit.Btn(c, p, i18n.T("应用 YAML")).OnClick(func() { a.OpenApplyYAMLModal(c) })
			}
		})
		if route == "/workloads" {
			active := 1
			for i, k := range page.Kinds {
				if k == b.Kind {
					active = i + 1
					break
				}
			}
			a.workloadTabs(c, p, active)
		}
		ui.Row(c).Padding(6, 20, 12, 20).Gap(12).AlignItems(ui.Center).Children(func() {
			kit.SearchField(c, p, &b.Query, i18n.T("搜索名称、命名空间或摘要"), i18n.T("搜索")+i18n.T(page.Title))
			if len(page.Kinds) > 1 && route != "/workloads" {
				names := make([]string, len(page.Kinds))
				for i, k := range page.Kinds {
					names[i] = k.Name
				}
				name := b.Kind.Name
				if kit.DropDown(c, p, &name, names, i18n.T("资源类型")).Changed() {
					for _, k := range page.Kinds {
						if k.Name == name {
							a.LoadBrowser(route, k, "", "")
							break
						}
					}
				}
			} else if len(page.Kinds) == 1 && b.Kind != page.Kinds[0] {
				kit.Btn(c, p, i18n.T("返回定义")).OnClick(func() { a.LoadBrowser(route, page.Kinds[0], "", "") })
				kit.Clip(ui.Text(c, b.Kind.Name).FontSize(13).TextColor(p.Ink2)).MinWidth(0).Shrink(1)
			}
			if !b.Kind.Global {
				sel := b.Namespace
				if filterSelect(c, p, &sel, a.namespaceOptions(), i18n.T("筛选命名空间")) {
					a.LoadBrowser(route, b.Kind, sel, b.Query)
				}
			}
		})
		if b.cancel != nil {
			kit.PanelNote(c, p, i18n.T("正在加载…"), p.Mute)
			return
		}
		if b.Err != nil {
			ui.Column(c).Margin(0, 20).Padding(18).Gap(12).Radius(11).Background(p.Card).AlignItems(ui.Start).Children(func() {
				ui.Text(c, i18n.T("无法读取 ")+b.Kind.Name).FontSize(14).FontWeight(600).TextColor(p.Signal)
				ui.Text(c, b.Err.Error()).FontSize(12).TextColor(p.Ink2).FillWidth().MaxLines(4).Ellipsis("…").Tooltip(b.Err.Error())
				kit.Btn(c, p, i18n.T("重试")).OnClick(func() { a.LoadBrowser(route, b.Kind, b.Namespace, b.Query) })
			})
			return
		}
		b.list.Key = func(i int) any { return rows[i].Obj.GetNamespace() + "/" + rows[i].Obj.GetName() }
		kit.Table(c, p, &b.list, resourceCols, len(rows), func(i int) {
			r := rows[i]
			kit.TableRow(c, p).Label(i18n.T("查看 ") + r.Obj.GetNamespace() + "/" + r.Obj.GetName()).OnClick(func() {
				data, err := yaml.Marshal(r.Obj.Object)
				if err != nil {
					a.Notice = err.Error()
					return
				}
				b.Selected = &r
				b.manifest = string(data)
				b.secretDecoded = nil
				b.secretRevealed = nil
				b.secretFullYAML = ""
				b.secretErr = nil
				b.epKey = ""
				b.endpoints = nil
				b.epErr = nil
				a.cancelResourceYAMLEdit()
			}).Children(func() {
				kit.TableCell(c, resourceCols, 0, r.Name, p.Ink).FontWeight(600)
				kit.TableCell(c, resourceCols, 1, kit.OrDash(r.Obj.GetNamespace()), p.Ink2)
				kit.TableCell(c, resourceCols, 2, kit.OrDash(r.Summary), p.Ink2)
				kit.TableCell(c, resourceCols, 3, kit.HumanAge(r.Obj.GetCreationTimestamp().Time), p.Mute)
			})
		}, i18n.T("没有符合条件的资源"))
	})
}

func (a *App) catalogDetail(c *ui.Context, p *kit.Palette, route, pageTitle string, defaultKind k8s.ResourceType, b *resourceBrowser) {
	sel := b.Selected
	ns, name := sel.Obj.GetNamespace(), sel.Obj.GetName()
	editKey := b.Kind.Name + "/" + ns + "/" + name
	editing := a.ResEdit.Active && a.ResEdit.Key == editKey

	ui.Row(c).AlignItems(ui.Center).Padding(14, 20).Gap(8).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
			kit.Kicker(c, p, i18n.T(pageTitle)+" · "+b.Kind.Name)
			kit.Clip(ui.Text(c, sel.Name).FontSize(22).FontWeight(700).TextColor(p.Ink)).Tooltip(sel.Name)
		})
		if !editing {
			switch b.Kind.Resource {
			case "statefulsets", "replicasets":
				cur, _, _ := unstructured.NestedInt64(sel.Obj.Object, "spec", "replicas")
				kit.Btn(c, p, i18n.T("扩缩容")).OnClick(func() {
					a.openScaleModal(b.Kind.Name, ns, name, int32(cur), func() {
						a.LoadBrowser(route, b.Kind, b.Namespace, b.Query)
					})
				})
			}
			if b.Kind.Resource == "statefulsets" || b.Kind.Resource == "daemonsets" {
				kit.Btn(c, p, i18n.T("滚动重启")).OnClick(func() {
					kindName := b.Kind.Name
					a.openGenericConfirm(
						fmt.Sprintf(i18n.T("滚动重启 %s · %s"), kindName, name),
						fmt.Sprintf(i18n.T("%s/%s\n将触发滚动重建该工作负载的 Pod。"), ns, name),
						i18n.T("确认重启"), true, ns+"/"+name, "滚动重启 "+kindName,
						func(ctx context.Context, client k8s.ClusterClient) (string, error) {
							if err := k8s.RestartWorkload(ctx, client, kindName, ns, name); err != nil {
								return "", err
							}
							return fmt.Sprintf(i18n.T("已触发 %s/%s 滚动重启"), kindName, name), nil
						}, func() { a.LoadBrowser(route, b.Kind, b.Namespace, b.Query) },
					)
				})
			}
			if b.Kind.Resource == "cronjobs" {
				suspended, _, _ := unstructured.NestedBool(sel.Obj.Object, "spec", "suspend")
				kit.Btn(c, p, i18n.T("立即触发")).OnClick(func() {
					a.openGenericConfirm(
						fmt.Sprintf(i18n.T("触发 CronJob · %s"), name),
						fmt.Sprintf(i18n.T("立即基于 %s/%s 创建一个一次性 Job 执行。"), ns, name),
						i18n.T("确认触发"), false, ns+"/"+name, "触发 CronJob",
						func(ctx context.Context, client k8s.ClusterClient) (string, error) {
							jobName, err := k8s.TriggerCronJob(ctx, client, ns, name)
							if err != nil {
								return "", err
							}
							return fmt.Sprintf(i18n.T("已创建一次性 Job：%s"), jobName), nil
						}, nil,
					)
				})
				suspLabel := i18n.T("暂停调度")
				nextSuspend := true
				if suspended {
					suspLabel = i18n.T("恢复调度")
					nextSuspend = false
				}
				kit.Btn(c, p, suspLabel).OnClick(func() {
					a.openGenericConfirm(
						suspLabel+" · "+name,
						fmt.Sprintf(i18n.T("确认对 CronJob %s/%s 执行「%s」？"), ns, name, suspLabel),
						suspLabel, nextSuspend, ns+"/"+name, suspLabel+" CronJob",
						func(ctx context.Context, client k8s.ClusterClient) (string, error) {
							if err := k8s.SetCronJobSuspend(ctx, client, ns, name, nextSuspend); err != nil {
								return "", err
							}
							return fmt.Sprintf(i18n.T("已对 CronJob/%s 执行%s"), name, suspLabel), nil
						}, func() { a.LoadBrowser(route, b.Kind, b.Namespace, b.Query) },
					)
				})
			}
			if b.Kind == defaultKind && route == "/custom" {
				kit.Btn(c, p, i18n.T("查看实例")).OnClick(func() {
					kind, err := k8s.CustomType(sel.Obj)
					if err != nil {
						a.Notice = err.Error()
						return
					}
					a.LoadBrowser(route, kind, "", "")
				})
			}
			if !b.Kind.Helm() {
				editYAML := b.manifest
				if b.Kind.Resource == "secrets" && b.secretFullYAML != "" {
					editYAML = b.secretFullYAML
				}
				editDisabled := b.Kind.Resource == "secrets" && b.secretFullYAML == ""
				eb := kit.Btn(c, p, i18n.T("编辑")).Disabled(editDisabled)
				if editDisabled {
					eb.Tooltip(i18n.T("请先点击「解密查看」加载完整 Secret 后再编辑"))
				}
				eb.OnClick(func() {
					a.BeginResourceYAMLEdit(c, b.Kind.Name, ns, name, editYAML, func() {
						a.LoadBrowser(route, b.Kind, b.Namespace, b.Query)
					})
				})
				kit.Btn(c, p, i18n.T("删除")).TextColor(p.Signal).OnClick(func() {
					kind := b.Kind
					target := name
					if ns != "" {
						target = ns + "/" + name
					}
					a.openGenericConfirm(
						fmt.Sprintf(i18n.T("删除 %s · %s"), kind.Name, name),
						fmt.Sprintf(i18n.T("%s\n将从集群永久删除该资源，操作不可撤销。"), target),
						i18n.T("确认删除"), true, target, "删除 "+kind.Name,
						func(ctx context.Context, client k8s.ClusterClient) (string, error) {
							if err := kind.Delete(ctx, client, ns, name); err != nil {
								return "", err
							}
							return fmt.Sprintf(i18n.T("已删除 %s/%s"), kind.Name, name), nil
						}, func() {
							b.Selected = nil
							b.manifest = ""
							a.LoadBrowser(route, b.Kind, b.Namespace, b.Query)
						},
					)
				})
			}
			if kit.Btn(c, p, i18n.T("复制 YAML")).Clicked() {
				text := b.manifest
				if b.Kind.Resource == "secrets" && b.secretFullYAML != "" {
					text = b.secretFullYAML
				}
				c.WriteClipboard(text)
				a.Notice = i18n.T("YAML 已复制")
			}
		}
		kit.Btn(c, p, i18n.T("返回列表")).OnClick(func() {
			a.cancelResourceYAMLEdit()
			b.Selected = nil
			b.manifest = ""
		})
	})

	if editing {
		ui.Column(c).Grow(1).MinHeight(0).Margin(0, 20, 12, 20).Radius(11).Background(p.Card).Border(1, p.Hair2).Clip().Children(func() {
			a.resourceYAMLEditPanel(c, p)
		})
		return
	}

	a.catalogStructuredCard(c, p, b, sel)

	ui.Column(c).Grow(1).MinHeight(0).Margin(0, 20, 12, 20).Padding(12, 0).Radius(11).Background(p.Card).Border(1, p.Hair2).Clip().Children(func() {
		a.yamlView(c, p, b.manifest, "")
	})
}

func (a *App) catalogStructuredCard(c *ui.Context, p *kit.Palette, b *resourceBrowser, sel *domain.ResourceRow) {
	switch b.Kind.Resource {
	case "secrets":
		if b.Kind.Helm() {
			return
		}
		ui.Column(c).Margin(0, 20, 10, 20).Padding(14, 18).Gap(10).Radius(11).Background(p.Card).Border(1, p.Hair2).Shrink(0).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
				ui.Text(c, i18n.T("密钥内容（Base64 解码）")).FontSize(13.5).FontWeight(600).TextColor(p.Ink).Grow(1)
				if b.secretDecoded == nil {
					kit.PrimaryBtn(c, p, i18n.T("解密查看")).Disabled(b.secretLoading).OnClick(func() {
						a.loadSecretDetail(b, sel)
					})
				} else {
					kit.Btn(c, p, i18n.T("隐藏密钥")).OnClick(func() {
						b.secretDecoded = nil
						b.secretRevealed = nil
						b.secretFullYAML = ""
					})
				}
			})
			if b.secretLoading {
				ui.Text(c, i18n.T("正在按需拉取完整 Secret…")).FontSize(12).TextColor(p.Mute)
			} else if b.secretErr != nil {
				ui.Text(c, i18n.T("读取密钥失败：")+b.secretErr.Error()).FontSize(12).TextColor(p.Signal)
			} else if b.secretDecoded == nil {
				ui.Text(c, i18n.T("列表默认只加载元数据以防泄漏。点击「解密查看」按需拉取并解码此 Secret 的键值。")).FontSize(12).TextColor(p.Mute)
			} else if len(b.secretDecoded) == 0 {
				ui.Text(c, i18n.T("此 Secret 不包含数据项")).FontSize(12).TextColor(p.Mute)
			} else {
				keys := kit.SortedKeys(b.secretDecoded)
				ui.Scroll(c).MaxHeight(200).Gap(6).Children(func() {
					for _, k := range keys {
						keyName, plain := k, b.secretDecoded[k]
						shown := b.secretRevealed[keyName]
						disp := "••••••••••••"
						if shown {
							disp = plain
						}
						ui.Row(c).AlignItems(ui.Center).Gap(10).Padding(6, 10).Radius(8).Background(p.Paper2).Children(func() {
							ui.Text(c, keyName).Font(kit.CodeFont).FontSize(12).FontWeight(600).TextColor(p.Ink).Width(170).Shrink(0).SingleLine().Tooltip(keyName)
							kit.Clip(ui.Text(c, disp).Font(kit.CodeFont).FontSize(11.5).TextColor(p.Ink2)).Grow(1).MinWidth(0).Tooltip(disp)
							toggleText := i18n.T("显示")
							if shown {
								toggleText = i18n.T("隐藏")
							}
							kit.Btn(c, p, toggleText).OnClick(func() {
								if b.secretRevealed == nil {
									b.secretRevealed = map[string]bool{}
								}
								b.secretRevealed[keyName] = !shown
							})
							if kit.Btn(c, p, i18n.T("复制")).Clicked() {
								c.WriteClipboard(plain)
								a.Notice = fmt.Sprintf(i18n.T("已复制 %s"), keyName)
							}
						})
					}
				})
			}
		})

	case "configmaps":
		if b.Kind.Helm() {
			return
		}
		data, _ := sel.Obj.Object["data"].(map[string]any)
		if len(data) == 0 {
			return
		}
		keys := kit.SortedKeys(data)
		ui.Column(c).Margin(0, 20, 10, 20).Padding(14, 18).Gap(8).Radius(11).Background(p.Card).Border(1, p.Hair2).Shrink(0).Children(func() {
			ui.Text(c, fmt.Sprintf(i18n.T("配置项（%d）"), len(keys))).FontSize(13.5).FontWeight(600).TextColor(p.Ink)
			ui.Scroll(c).MaxHeight(190).Gap(6).Children(func() {
				for _, k := range keys {
					keyName := k
					val := fmt.Sprint(data[k])
					preview := strings.ReplaceAll(val, "\n", " ↵ ")
					ui.Row(c).AlignItems(ui.Center).Gap(10).Padding(6, 10).Radius(8).Background(p.Paper2).Children(func() {
						ui.Text(c, keyName).Font(kit.CodeFont).FontSize(12).FontWeight(600).TextColor(p.Ink).Width(170).Shrink(0).SingleLine().Tooltip(keyName)
						kit.Clip(ui.Text(c, preview).Font(kit.CodeFont).FontSize(11.5).TextColor(p.Ink2)).Grow(1).MinWidth(0).Tooltip(val)
						if kit.Btn(c, p, i18n.T("复制")).Clicked() {
							c.WriteClipboard(val)
							a.Notice = fmt.Sprintf(i18n.T("已复制 %s"), keyName)
						}
					})
				}
			})
		})

	case "services":
		a.ensureServiceEndpoints(b, sel)
		svcType, _, _ := unstructured.NestedString(sel.Obj.Object, "spec", "type")
		clusterIP, _, _ := unstructured.NestedString(sel.Obj.Object, "spec", "clusterIP")
		ui.Column(c).Margin(0, 20, 10, 20).Padding(14, 18).Gap(8).Radius(11).Background(p.Card).Border(1, p.Hair2).Shrink(0).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(12).Children(func() {
				ui.Text(c, i18n.T("服务后端端点 (Endpoints)")).FontSize(13.5).FontWeight(600).TextColor(p.Ink).Grow(1)
				ui.Text(c, fmt.Sprintf("%s · ClusterIP %s", kit.OrDash(svcType), kit.OrDash(clusterIP))).FontSize(12).TextColor(p.Mute)
			})
			if b.epLoading {
				ui.Text(c, i18n.T("正在查询后端端点…")).FontSize(12).TextColor(p.Mute)
			} else if b.epErr != nil {
				ui.Text(c, i18n.T("读取端点失败：")+b.epErr.Error()).FontSize(12).TextColor(p.Warn)
			} else if len(b.endpoints) == 0 {
				ui.Text(c, i18n.T("当前没有就绪或关联的后端端点（请检查 Selector 标签与 Pod 就绪状态）")).FontSize(12).TextColor(p.Warn)
			} else {
				ui.Scroll(c).MaxHeight(160).Gap(6).Children(func() {
					for _, ep := range b.endpoints {
						item := ep
						col := p.Good
						stateLabel := i18n.T("就绪")
						if !item.Ready {
							col = p.Signal
							stateLabel = i18n.T("未就绪")
						}
						addr := item.Address
						if item.Port > 0 {
							addr = fmt.Sprintf("%s:%d", item.Address, item.Port)
						}
						ui.Row(c).AlignItems(ui.Center).Gap(10).Padding(6, 10).Radius(8).Background(p.Paper2).Children(func() {
							kit.Dot(c, col)
							ui.Text(c, addr).Font(kit.CodeFont).FontSize(12).FontWeight(600).TextColor(p.Ink).Width(170).Shrink(0)
							kit.Tag(c, p, stateLabel, col)
							target := kit.OrDash(item.TargetName)
							if item.NodeName != "" {
								target += " · " + item.NodeName
							}
							kit.Clip(ui.Text(c, target).FontSize(12).TextColor(p.Ink2)).Grow(1).MinWidth(0)
							if item.TargetKind == "Pod" && item.TargetName != "" {
								tns := item.TargetNS
								if tns == "" {
									tns = sel.Obj.GetNamespace()
								}
								kit.Btn(c, p, i18n.T("查看 Pod")).OnClick(func() {
									a.OpenPage("/pod/" + tns + "/" + item.TargetName)
								})
							}
						})
					}
				})
			}
		})

	case "ingresses":
		rules, _, _ := unstructured.NestedSlice(sel.Obj.Object, "spec", "rules")
		tlsList, _, _ := unstructured.NestedSlice(sel.Obj.Object, "spec", "tls")
		className, _, _ := unstructured.NestedString(sel.Obj.Object, "spec", "ingressClassName")
		ui.Column(c).Margin(0, 20, 10, 20).Padding(14, 18).Gap(8).Radius(11).Background(p.Card).Border(1, p.Hair2).Shrink(0).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
				ui.Text(c, i18n.T("Ingress 路由规则")).FontSize(13.5).FontWeight(600).TextColor(p.Ink).Grow(1)
				if className != "" {
					kit.Tag(c, p, "Class: "+className, p.Ink2)
				}
				if len(tlsList) > 0 {
					kit.Tag(c, p, fmt.Sprintf("TLS (%d)", len(tlsList)), p.Good)
				}
			})
			if len(rules) == 0 {
				ui.Text(c, i18n.T("未定义 HTTP 路由规则")).FontSize(12).TextColor(p.Mute)
			} else {
				ui.Scroll(c).MaxHeight(160).Gap(6).Children(func() {
					for _, rawRule := range rules {
						rm, _ := rawRule.(map[string]any)
						host, _ := rm["host"].(string)
						if host == "" {
							host = "*"
						}
						httpMap, _ := rm["http"].(map[string]any)
						paths, _ := httpMap["paths"].([]any)
						if len(paths) == 0 {
							kit.KVLine(c, p, host, "—")
							continue
						}
						for _, rawPath := range paths {
							pm, _ := rawPath.(map[string]any)
							pathStr, _ := pm["path"].(string)
							pathType, _ := pm["pathType"].(string)
							backend, _ := pm["backend"].(map[string]any)
							svc, _ := backend["service"].(map[string]any)
							svcName, _ := svc["name"].(string)
							portMap, _ := svc["port"].(map[string]any)
							portVal := fmt.Sprint(portMap["number"])
							if portVal == "<nil>" || portVal == "" {
								portVal = fmt.Sprint(portMap["name"])
							}
							left := host + pathStr
							if pathType != "" {
								left += " (" + pathType + ")"
							}
							kit.KVLine(c, p, left, fmt.Sprintf("→ %s:%s", kit.OrDash(svcName), portVal))
						}
					}
				})
			}
		})

	case "persistentvolumeclaims":
		phase, _, _ := unstructured.NestedString(sel.Obj.Object, "status", "phase")
		volName, _, _ := unstructured.NestedString(sel.Obj.Object, "spec", "volumeName")
		sc, _, _ := unstructured.NestedString(sel.Obj.Object, "spec", "storageClassName")
		capSize, _, _ := unstructured.NestedString(sel.Obj.Object, "status", "capacity", "storage")
		modes, _, _ := unstructured.NestedStringSlice(sel.Obj.Object, "spec", "accessModes")
		var mountedPods []string
		for i := range a.Pods {
			pd := &a.Pods[i]
			if pd.Namespace != sel.Obj.GetNamespace() {
				continue
			}
			for _, v := range pd.Spec.Volumes {
				if v.PersistentVolumeClaim != nil && v.PersistentVolumeClaim.ClaimName == sel.Obj.GetName() {
					mountedPods = append(mountedPods, pd.Name)
					break
				}
			}
		}
		ui.Column(c).Margin(0, 20, 10, 20).Padding(14, 18).Gap(8).Radius(11).Background(p.Card).Border(1, p.Hair2).Shrink(0).Children(func() {
			ui.Text(c, i18n.T("存储申领概况")).FontSize(13.5).FontWeight(600).TextColor(p.Ink)
			kit.FactRow(c, func() {
				kit.Fact(c, p, i18n.T("状态"), kit.OrDash(phase), p.Good)
				kit.Fact(c, p, i18n.T("容量"), kit.OrDash(capSize), p.Ink)
				kit.Fact(c, p, "StorageClass", kit.OrDash(sc), p.Ink2)
				kit.Fact(c, p, i18n.T("访问模式"), kit.OrDash(strings.Join(modes, ", ")), p.Ink2)
			})
			kit.KVLine(c, p, i18n.T("绑定 PV"), kit.OrDash(volName))
			if len(mountedPods) == 0 {
				kit.KVLine(c, p, i18n.T("挂载此卷的 Pod"), i18n.T("无"))
			} else {
				ui.Row(c).AlignItems(ui.Center).Gap(8).Wrap().Children(func() {
					ui.Text(c, i18n.T("挂载此卷的 Pod")).FontSize(12).TextColor(p.Mute)
					for _, pn := range mountedPods {
						podName := pn
						kit.Btn(c, p, podName).OnClick(func() {
							a.OpenPage("/pod/" + sel.Obj.GetNamespace() + "/" + podName)
						})
					}
				})
			}
		})
	}
}
