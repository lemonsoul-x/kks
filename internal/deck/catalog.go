package deck

import (
	"context"
	"encoding/base64"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/yaml"

	"kks/internal/i18n"
	"kks/internal/k8s"
)

const (
	coreAPI        = "/api/v1"
	appsAPI        = "/apis/apps/v1"
	batchAPI       = "/apis/batch/v1"
	autoscalingAPI = "/apis/autoscaling/v2"
	netAPI         = "/apis/networking.k8s.io/v1"
	rbacAPI        = "/apis/rbac.authorization.k8s.io/v1"
)

var catalogPages = map[string]struct {
	title string
	kinds []k8s.ResourceType
}{
	"/workloads": {"工作负载", []k8s.ResourceType{
		{Name: "StatefulSet", API: appsAPI, Resource: "statefulsets"},
		{Name: "DaemonSet", API: appsAPI, Resource: "daemonsets"},
		{Name: "ReplicaSet", API: appsAPI, Resource: "replicasets"},
		{Name: "Job", API: batchAPI, Resource: "jobs"},
		{Name: "CronJob", API: batchAPI, Resource: "cronjobs"},
		{Name: "HorizontalPodAutoscaler", API: autoscalingAPI, Resource: "horizontalpodautoscalers"},
	}},
	"/network": {"网络", []k8s.ResourceType{
		{Name: "Service", API: coreAPI, Resource: "services"},
		{Name: "Ingress", API: netAPI, Resource: "ingresses"},
		{Name: "NetworkPolicy", API: netAPI, Resource: "networkpolicies"},
	}},
	"/storage": {"存储", []k8s.ResourceType{
		{Name: "PersistentVolumeClaim", API: coreAPI, Resource: "persistentvolumeclaims"},
		{Name: "PersistentVolume", API: coreAPI, Resource: "persistentvolumes", Global: true},
		{Name: "StorageClass", API: "/apis/storage.k8s.io/v1", Resource: "storageclasses", Global: true},
	}},
	"/config": {"配置", []k8s.ResourceType{
		{Name: "ConfigMap", API: coreAPI, Resource: "configmaps"},
		{Name: "Secret", API: coreAPI, Resource: "secrets"},
	}},
	"/access": {"访问控制", []k8s.ResourceType{
		{Name: "ServiceAccount", API: coreAPI, Resource: "serviceaccounts"},
		{Name: "Role", API: rbacAPI, Resource: "roles"},
		{Name: "RoleBinding", API: rbacAPI, Resource: "rolebindings"},
		{Name: "ClusterRole", API: rbacAPI, Resource: "clusterroles", Global: true},
		{Name: "ClusterRoleBinding", API: rbacAPI, Resource: "clusterrolebindings", Global: true},
	}},
	"/helm": {"Helm", []k8s.ResourceType{
		{Name: "Helm · Secret", API: coreAPI, Resource: "secrets"},
		{Name: "Helm · ConfigMap", API: coreAPI, Resource: "configmaps"},
	}},
	"/custom": {"自定义资源", []k8s.ResourceType{
		{Name: "CustomResourceDefinition", API: "/apis/apiextensions.k8s.io/v1", Resource: "customresourcedefinitions", Global: true},
	}},
}

type resourceRow struct {
	obj           unstructured.Unstructured
	name, summary string
}

func describeResource(kind k8s.ResourceType, obj unstructured.Unstructured) resourceRow {
	row := resourceRow{obj: obj, name: obj.GetName()}
	get := func(path ...string) string {
		v, _, _ := unstructured.NestedString(obj.Object, path...)
		return v
	}
	getInt := func(path ...string) int64 {
		v, _, _ := unstructured.NestedInt64(obj.Object, path...)
		return v
	}
	list := func(path ...string) []any {
		v, _, _ := unstructured.NestedFieldNoCopy(obj.Object, path...)
		items, _ := v.([]any)
		return items
	}
	switch {
	case kind.Helm():
		labels := obj.GetLabels()
		row.name = labels["name"]
		row.summary = i18n.T("修订 ") + labels["version"] + " · " + labels["status"]
	case kind.MetadataOnly():
		row.summary = i18n.T("仅元数据")
	default:
		switch kind.Resource {
		case "statefulsets", "replicasets":
			desired := getInt("spec", "replicas")
			ready := getInt("status", "readyReplicas")
			row.summary = fmt.Sprintf(i18n.T("就绪 %d / %d"), ready, desired)
		case "daemonsets":
			desired := getInt("status", "desiredNumberScheduled")
			ready := getInt("status", "numberReady")
			row.summary = fmt.Sprintf(i18n.T("就绪 %d / %d"), ready, desired)
		case "jobs":
			comp := getInt("spec", "completions")
			if comp == 0 {
				comp = 1
			}
			succ := getInt("status", "succeeded")
			row.summary = fmt.Sprintf(i18n.T("完成 %d / %d"), succ, comp)
		case "cronjobs":
			sched := orDash(get("spec", "schedule"))
			suspended, _, _ := unstructured.NestedBool(obj.Object, "spec", "suspend")
			state := i18n.T("运行中")
			if suspended {
				state = i18n.T("已暂停")
			}
			row.summary = sched + " · " + state
		case "horizontalpodautoscalers":
			cur := getInt("status", "currentReplicas")
			minR := getInt("spec", "minReplicas")
			maxR := getInt("spec", "maxReplicas")
			target := get("spec", "scaleTargetRef", "name")
			row.summary = fmt.Sprintf("%d (%d–%d) · %s", cur, minR, maxR, orDash(target))
		case "services":
			info := []string{get("spec", "type"), orDash(get("spec", "clusterIP"))}
			ports := list("spec", "ports")
			for _, port := range ports {
				m, _ := port.(map[string]any)
				info = append(info, fmt.Sprint(m["port"]))
			}
			row.summary = strings.Join(info, " · ")
		case "ingresses":
			rules := list("spec", "rules")
			var hosts []string
			for _, rule := range rules {
				m, _ := rule.(map[string]any)
				if host, ok := m["host"].(string); ok {
					hosts = append(hosts, host)
				}
			}
			row.summary = strings.Join(hosts, ", ")
		case "networkpolicies":
			types, _, _ := unstructured.NestedStringSlice(obj.Object, "spec", "policyTypes")
			row.summary = strings.Join(types, " / ")
		case "persistentvolumes", "persistentvolumeclaims":
			size := get("status", "capacity", "storage")
			if size == "" {
				size = get("spec", "capacity", "storage")
			}
			if size == "" {
				size = get("spec", "resources", "requests", "storage")
			}
			row.summary = get("status", "phase") + " · " + orDash(size) + " · " + orDash(get("spec", "storageClassName"))
		case "storageclasses":
			row.summary = get("provisioner")
		case "configmaps":
			data, _ := obj.Object["data"].(map[string]any)
			binary, _ := obj.Object["binaryData"].(map[string]any)
			row.summary = fmt.Sprintf(i18n.T("%d 个配置项"), len(data)+len(binary))
		case "roles", "clusterroles":
			row.summary = fmt.Sprintf(i18n.T("%d 条规则"), len(list("rules")))
		case "rolebindings", "clusterrolebindings":
			row.summary = fmt.Sprintf(i18n.T("%s · %d 个主体"), get("roleRef", "name"), len(list("subjects")))
		case "serviceaccounts":
			row.summary = fmt.Sprintf(i18n.T("%d 个镜像拉取凭据"), len(list("imagePullSecrets")))
		case "customresourcedefinitions":
			row.summary = get("spec", "names", "kind") + " · " + get("spec", "scope")
		default:
			row.summary = get("status", "phase")
		}
	}
	return row
}

type resourceBrowser struct {
	route, namespace, query string
	kind                    k8s.ResourceType
	rows                    []resourceRow
	list                    ui.ListState
	err                     error
	cancel                  context.CancelFunc
	selected                *resourceRow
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

func (a *app) closeBrowser() {
	if a.browser != nil && a.browser.cancel != nil {
		a.browser.cancel()
	}
	a.browser = nil
}

func (a *app) loadBrowser(route string, kind k8s.ResourceType, ns, query string) {
	a.closeBrowser()
	b := &resourceBrowser{route: route, kind: kind, namespace: ns, query: query}
	a.browser = b
	if a.client == nil {
		b.err = fmt.Errorf("%s", i18n.T("请先连接集群"))
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	b.cancel = cancel
	client := a.client
	fetch := func() {
		defer cancel()
		objs, err := kind.List(ctx, client, ns)
		rows := make([]resourceRow, len(objs))
		for i, obj := range objs {
			rows[i] = describeResource(kind, obj)
		}
		done := func() {
			if a.browser != b {
				return
			}
			b.rows, b.err, b.cancel = rows, err, nil
			if err != nil {
				a.desktop(route, i18n.T("读取资源列表失败"), levelWarning)
			}
		}
		if a.win == nil {
			done()
		} else {
			a.win.Update(done)
		}
	}
	if a.win == nil {
		fetch()
	} else {
		go fetch()
	}
}

func (a *app) loadSecretDetail(b *resourceBrowser, row *resourceRow) {
	if b.secretLoading || a.client == nil {
		return
	}
	b.secretLoading = true
	b.secretErr = nil
	client, kind, ns, name := a.client, b.kind, row.obj.GetNamespace(), row.obj.GetName()
	fetch := func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		obj, err := kind.Get(ctx, client, ns, name)
		return func() {
			if a.browser != b || a.client != client {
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
	}
	if a.win == nil || a.demoMetrics() {
		fetch()()
		return
	}
	go func() { a.win.Update(fetch()) }()
}

func (a *app) ensureServiceEndpoints(b *resourceBrowser, row *resourceRow) {
	key := row.obj.GetNamespace() + "/" + row.obj.GetName()
	if b.epKey == key || b.epLoading || a.client == nil {
		return
	}
	b.epKey = key
	b.epLoading = true
	b.epErr = nil
	b.endpoints = nil
	client, ns, name := a.client, row.obj.GetNamespace(), row.obj.GetName()
	fetch := func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		eps, err := k8s.ListServiceEndpoints(ctx, client, ns, name)
		return func() {
			if a.browser != b || b.epKey != key || a.client != client {
				return
			}
			b.epLoading = false
			b.endpoints = eps
			b.epErr = err
		}
	}
	if a.win == nil || a.demoMetrics() {
		fetch()()
		return
	}
	go func() { a.win.Update(fetch()) }()
}

var resourceCols = []column{
	{title: "名称", grow: 3, min: 180}, {title: "命名空间", grow: 1.5, min: 98}, {title: "摘要", grow: 3, min: 164}, {title: "创建", w: 76},
}

func (a *app) catalog(c *ui.Context, p *pal, route string) {
	page := catalogPages[route]
	if a.browser == nil || a.browser.route != route {
		a.loadBrowser(route, page.kinds[0], "", "")
	}
	b := a.browser
	ui.Column(c).Fill().Children(func() {
		if b.selected != nil && !a.resEdit.active && c.Shortcut(0, ui.KeyEscape) {
			b.selected = nil
			b.manifest = ""
			b.secretDecoded = nil
			b.secretRevealed = nil
			b.secretFullYAML = ""
		}
		if b.selected != nil {
			a.catalogDetail(c, p, route, page.title, page.kinds[0], b)
			return
		}
		rows := b.rows
		if q := strings.ToLower(strings.TrimSpace(b.query)); q != "" {
			rows = nil
			for _, r := range b.rows {
				if strings.Contains(strings.ToLower(r.name+" "+r.obj.GetNamespace()+" "+r.summary), q) {
					rows = append(rows, r)
				}
			}
		}
		sub := fmt.Sprintf(i18n.T("%d 个"), len(rows))
		if b.kind.Helm() {
			sub = fmt.Sprintf(i18n.T("%d 条发布记录"), len(rows))
		}
		group := i18n.T("资源")
		if route == "/helm" || route == "/custom" {
			group = i18n.T("扩展")
		}
		pageHead(c, p, group, i18n.T(page.title), sub, func() {
			if !b.kind.Helm() {
				btn(c, p, i18n.T("应用 YAML")).OnClick(func() { a.openApplyYAMLModal(c) })
			}
		})
		ui.Row(c).Padding(6, 20, 12, 20).Gap(12).AlignItems(ui.Center).Children(func() {
			searchField(c, p, &b.query, i18n.T("搜索名称、命名空间或摘要"), i18n.T("搜索")+i18n.T(page.title))
			if len(page.kinds) > 1 {
				names := make([]string, len(page.kinds))
				for i, k := range page.kinds {
					names[i] = k.Name
				}
				name := b.kind.Name
				if dropDown(c, p, &name, names, i18n.T("资源类型")).Changed() {
					for _, k := range page.kinds {
						if k.Name == name {
							a.loadBrowser(route, k, "", "")
							break
						}
					}
				}
			} else if b.kind != page.kinds[0] {
				btn(c, p, i18n.T("返回定义")).OnClick(func() { a.loadBrowser(route, page.kinds[0], "", "") })
				clip(ui.Text(c, b.kind.Name).FontSize(13).TextColor(p.ink2)).MinWidth(0).Shrink(1)
			}
			if !b.kind.Global {
				namespaces := []string{allNamespaces}
				for _, ns := range a.namespaces {
					namespaces = append(namespaces, ns.Name)
				}
				sel := b.namespace
				if sel == "" {
					sel = allNamespaces
				}
				if dropDown(c, p, &sel, namespaces, i18n.T("筛选命名空间")).Changed() {
					if sel == allNamespaces {
						sel = ""
					}
					a.loadBrowser(route, b.kind, sel, b.query)
				}
			}
		})
		if b.cancel != nil {
			panelNote(c, p, i18n.T("正在加载…"), p.mute)
			return
		}
		if b.err != nil {
			ui.Column(c).Margin(0, 20).Padding(18).Gap(12).Radius(11).Background(p.card).AlignItems(ui.Start).Children(func() {
				ui.Text(c, i18n.T("无法读取 ")+b.kind.Name).FontSize(14).FontWeight(600).TextColor(p.signal)
				ui.Text(c, b.err.Error()).FontSize(12).TextColor(p.ink2).FillWidth().MaxLines(4).Ellipsis("…").Tooltip(b.err.Error())
				btn(c, p, i18n.T("重试")).OnClick(func() { a.loadBrowser(route, b.kind, b.namespace, b.query) })
			})
			return
		}
		b.list.Key = func(i int) any { return rows[i].obj.GetNamespace() + "/" + rows[i].obj.GetName() }
		table(c, p, &b.list, resourceCols, len(rows), func(i int) {
			r := rows[i]
			tableRow(c, p).Label(i18n.T("查看 ") + r.obj.GetNamespace() + "/" + r.obj.GetName()).OnClick(func() {
				data, err := yaml.Marshal(r.obj.Object)
				if err != nil {
					a.notice = err.Error()
					return
				}
				b.selected = &r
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
				tableCell(c, resourceCols, 0, r.name, p.ink).FontWeight(600)
				tableCell(c, resourceCols, 1, orDash(r.obj.GetNamespace()), p.ink2)
				tableCell(c, resourceCols, 2, orDash(r.summary), p.ink2)
				tableCell(c, resourceCols, 3, humanAge(r.obj.GetCreationTimestamp().Time), p.mute)
			})
		}, i18n.T("没有符合条件的资源"))
	})
}

func (a *app) catalogDetail(c *ui.Context, p *pal, route, pageTitle string, defaultKind k8s.ResourceType, b *resourceBrowser) {
	sel := b.selected
	ns, name := sel.obj.GetNamespace(), sel.obj.GetName()
	editKey := b.kind.Name + "/" + ns + "/" + name
	editing := a.resEdit.active && a.resEdit.key == editKey

	ui.Row(c).AlignItems(ui.Center).Padding(14, 20).Gap(8).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
			kicker(c, p, i18n.T(pageTitle)+" · "+b.kind.Name)
			clip(ui.Text(c, sel.name).FontSize(22).FontWeight(700).TextColor(p.ink)).Tooltip(sel.name)
		})
		if !editing {
			switch b.kind.Resource {
			case "statefulsets", "replicasets":
				cur, _, _ := unstructured.NestedInt64(sel.obj.Object, "spec", "replicas")
				btn(c, p, i18n.T("扩缩容")).OnClick(func() {
					a.openScaleModal(b.kind.Name, ns, name, int32(cur), func() {
						a.loadBrowser(route, b.kind, b.namespace, b.query)
					})
				})
			}
			if b.kind.Resource == "statefulsets" || b.kind.Resource == "daemonsets" {
				a.clusterBtn(c, p, i18n.T("滚动重启"), false).OnClick(func() {
					kindName := b.kind.Name
					a.openGenericConfirm(
						fmt.Sprintf(i18n.T("滚动重启 %s · %s"), kindName, name),
						fmt.Sprintf(i18n.T("%s/%s\n将触发滚动重建该工作负载的 Pod。"), ns, name),
						i18n.T("确认重启"), true, ns+"/"+name, "滚动重启 "+kindName,
						func(ctx context.Context) (string, error) {
							if err := k8s.RestartWorkload(ctx, a.client, kindName, ns, name); err != nil {
								return "", err
							}
							return fmt.Sprintf(i18n.T("已触发 %s/%s 滚动重启"), kindName, name), nil
						}, func() { a.loadBrowser(route, b.kind, b.namespace, b.query) },
					)
				})
			}
			if b.kind.Resource == "cronjobs" {
				suspended, _, _ := unstructured.NestedBool(sel.obj.Object, "spec", "suspend")
				a.clusterBtn(c, p, i18n.T("立即触发"), false).OnClick(func() {
					a.openGenericConfirm(
						fmt.Sprintf(i18n.T("触发 CronJob · %s"), name),
						fmt.Sprintf(i18n.T("立即基于 %s/%s 创建一个一次性 Job 执行。"), ns, name),
						i18n.T("确认触发"), false, ns+"/"+name, "触发 CronJob",
						func(ctx context.Context) (string, error) {
							jobName, err := k8s.TriggerCronJob(ctx, a.client, ns, name)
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
				a.clusterBtn(c, p, suspLabel, false).OnClick(func() {
					a.openGenericConfirm(
						suspLabel+" · "+name,
						fmt.Sprintf(i18n.T("确认对 CronJob %s/%s 执行「%s」？"), ns, name, suspLabel),
						suspLabel, nextSuspend, ns+"/"+name, suspLabel+" CronJob",
						func(ctx context.Context) (string, error) {
							if err := k8s.SetCronJobSuspend(ctx, a.client, ns, name, nextSuspend); err != nil {
								return "", err
							}
							return fmt.Sprintf(i18n.T("已对 CronJob/%s 执行%s"), name, suspLabel), nil
						}, func() { a.loadBrowser(route, b.kind, b.namespace, b.query) },
					)
				})
			}
			if b.kind == defaultKind && route == "/custom" {
				btn(c, p, i18n.T("查看实例")).OnClick(func() {
					kind, err := k8s.CustomType(sel.obj)
					if err != nil {
						a.notice = err.Error()
						return
					}
					a.loadBrowser(route, kind, "", "")
				})
			}
			if !b.kind.Helm() {
				editYAML := b.manifest
				if b.kind.Resource == "secrets" && b.secretFullYAML != "" {
					editYAML = b.secretFullYAML
				}
				editDisabled := b.kind.Resource == "secrets" && b.secretFullYAML == ""
				eb := btn(c, p, i18n.T("编辑")).Disabled(editDisabled)
				if editDisabled {
					eb.Tooltip(i18n.T("请先点击「解密查看」加载完整 Secret 后再编辑"))
				}
				eb.OnClick(func() {
					a.beginResourceYAMLEdit(c, b.kind.Name, ns, name, editYAML, func() {
						a.loadBrowser(route, b.kind, b.namespace, b.query)
					})
				})
				a.clusterBtn(c, p, i18n.T("删除"), true).OnClick(func() {
					kind := b.kind
					target := name
					if ns != "" {
						target = ns + "/" + name
					}
					a.openGenericConfirm(
						fmt.Sprintf(i18n.T("删除 %s · %s"), kind.Name, name),
						fmt.Sprintf(i18n.T("%s\n将从集群永久删除该资源，操作不可撤销。"), target),
						i18n.T("确认删除"), true, target, "删除 "+kind.Name,
						func(ctx context.Context) (string, error) {
							if err := kind.Delete(ctx, a.client, ns, name); err != nil {
								return "", err
							}
							return fmt.Sprintf(i18n.T("已删除 %s/%s"), kind.Name, name), nil
						}, func() {
							b.selected = nil
							b.manifest = ""
							a.loadBrowser(route, b.kind, b.namespace, b.query)
						},
					)
				})
			}
			if btn(c, p, i18n.T("复制 YAML")).Clicked() {
				text := b.manifest
				if b.kind.Resource == "secrets" && b.secretFullYAML != "" {
					text = b.secretFullYAML
				}
				c.WriteClipboard(text)
				a.notice = i18n.T("YAML 已复制")
			}
		}
		btn(c, p, i18n.T("返回列表")).OnClick(func() {
			a.cancelResourceYAMLEdit()
			b.selected = nil
			b.manifest = ""
		})
	})

	if editing {
		ui.Column(c).Grow(1).MinHeight(0).Margin(0, 20, 12, 20).Radius(11).Background(p.card).Border(1, p.hair2).Clip().Children(func() {
			a.resourceYAMLEditPanel(c, p)
		})
		return
	}

	a.catalogStructuredCard(c, p, b, sel)

	ui.Column(c).Grow(1).MinHeight(0).Margin(0, 20, 12, 20).Padding(12, 0).Radius(11).Background(p.card).Border(1, p.hair2).Clip().Children(func() {
		a.yamlView(c, p, b.manifest, "")
	})
}

func (a *app) catalogStructuredCard(c *ui.Context, p *pal, b *resourceBrowser, sel *resourceRow) {
	switch b.kind.Resource {
	case "secrets":
		if b.kind.Helm() {
			return
		}
		ui.Column(c).Margin(0, 20, 10, 20).Padding(14, 18).Gap(10).Radius(11).Background(p.card).Border(1, p.hair2).Shrink(0).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
				ui.Text(c, i18n.T("密钥内容（Base64 解码）")).FontSize(13.5).FontWeight(600).TextColor(p.ink).Grow(1)
				if b.secretDecoded == nil {
					primaryBtn(c, p, i18n.T("解密查看")).Disabled(b.secretLoading).OnClick(func() {
						a.loadSecretDetail(b, sel)
					})
				} else {
					btn(c, p, i18n.T("隐藏密钥")).OnClick(func() {
						b.secretDecoded = nil
						b.secretRevealed = nil
						b.secretFullYAML = ""
					})
				}
			})
			if b.secretLoading {
				ui.Text(c, i18n.T("正在按需拉取完整 Secret…")).FontSize(12).TextColor(p.mute)
			} else if b.secretErr != nil {
				ui.Text(c, i18n.T("读取密钥失败：")+b.secretErr.Error()).FontSize(12).TextColor(p.signal)
			} else if b.secretDecoded == nil {
				ui.Text(c, i18n.T("列表默认只加载元数据以防泄漏。点击「解密查看」按需拉取并解码此 Secret 的键值。")).FontSize(12).TextColor(p.mute)
			} else if len(b.secretDecoded) == 0 {
				ui.Text(c, i18n.T("此 Secret 不包含数据项")).FontSize(12).TextColor(p.mute)
			} else {
				keys := make([]string, 0, len(b.secretDecoded))
				for k := range b.secretDecoded {
					keys = append(keys, k)
				}
				sort.Strings(keys)
				ui.Scroll(c).MaxHeight(200).Gap(6).Children(func() {
					for _, k := range keys {
						keyName, plain := k, b.secretDecoded[k]
						shown := b.secretRevealed[keyName]
						disp := "••••••••••••"
						if shown {
							disp = plain
						}
						ui.Row(c).AlignItems(ui.Center).Gap(10).Padding(6, 10).Radius(8).Background(p.paper2).Children(func() {
							ui.Text(c, keyName).Font(codeFont).FontSize(12).FontWeight(600).TextColor(p.ink).Width(170).Shrink(0).SingleLine().Tooltip(keyName)
							clip(ui.Text(c, disp).Font(codeFont).FontSize(11.5).TextColor(p.ink2)).Grow(1).MinWidth(0).Tooltip(disp)
							toggleText := i18n.T("显示")
							if shown {
								toggleText = i18n.T("隐藏")
							}
							btn(c, p, toggleText).OnClick(func() {
								if b.secretRevealed == nil {
									b.secretRevealed = map[string]bool{}
								}
								b.secretRevealed[keyName] = !shown
							})
							if btn(c, p, i18n.T("复制")).Clicked() {
								c.WriteClipboard(plain)
								a.notice = fmt.Sprintf(i18n.T("已复制 %s"), keyName)
							}
						})
					}
				})
			}
		})

	case "configmaps":
		if b.kind.Helm() {
			return
		}
		data, _ := sel.obj.Object["data"].(map[string]any)
		if len(data) == 0 {
			return
		}
		keys := make([]string, 0, len(data))
		for k := range data {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		ui.Column(c).Margin(0, 20, 10, 20).Padding(14, 18).Gap(8).Radius(11).Background(p.card).Border(1, p.hair2).Shrink(0).Children(func() {
			ui.Text(c, fmt.Sprintf(i18n.T("配置项（%d）"), len(keys))).FontSize(13.5).FontWeight(600).TextColor(p.ink)
			ui.Scroll(c).MaxHeight(190).Gap(6).Children(func() {
				for _, k := range keys {
					keyName := k
					val := fmt.Sprint(data[k])
					preview := strings.ReplaceAll(val, "\n", " ↵ ")
					ui.Row(c).AlignItems(ui.Center).Gap(10).Padding(6, 10).Radius(8).Background(p.paper2).Children(func() {
						ui.Text(c, keyName).Font(codeFont).FontSize(12).FontWeight(600).TextColor(p.ink).Width(170).Shrink(0).SingleLine().Tooltip(keyName)
						clip(ui.Text(c, preview).Font(codeFont).FontSize(11.5).TextColor(p.ink2)).Grow(1).MinWidth(0).Tooltip(val)
						if btn(c, p, i18n.T("复制")).Clicked() {
							c.WriteClipboard(val)
							a.notice = fmt.Sprintf(i18n.T("已复制 %s"), keyName)
						}
					})
				}
			})
		})

	case "services":
		a.ensureServiceEndpoints(b, sel)
		svcType, _, _ := unstructured.NestedString(sel.obj.Object, "spec", "type")
		clusterIP, _, _ := unstructured.NestedString(sel.obj.Object, "spec", "clusterIP")
		ui.Column(c).Margin(0, 20, 10, 20).Padding(14, 18).Gap(8).Radius(11).Background(p.card).Border(1, p.hair2).Shrink(0).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(12).Children(func() {
				ui.Text(c, i18n.T("服务后端端点 (Endpoints)")).FontSize(13.5).FontWeight(600).TextColor(p.ink).Grow(1)
				ui.Text(c, fmt.Sprintf("%s · ClusterIP %s", orDash(svcType), orDash(clusterIP))).FontSize(12).TextColor(p.mute)
			})
			if b.epLoading {
				ui.Text(c, i18n.T("正在查询后端端点…")).FontSize(12).TextColor(p.mute)
			} else if b.epErr != nil {
				ui.Text(c, i18n.T("读取端点失败：")+b.epErr.Error()).FontSize(12).TextColor(p.warn)
			} else if len(b.endpoints) == 0 {
				ui.Text(c, i18n.T("当前没有就绪或关联的后端端点（请检查 Selector 标签与 Pod 就绪状态）")).FontSize(12).TextColor(p.warn)
			} else {
				ui.Scroll(c).MaxHeight(160).Gap(6).Children(func() {
					for _, ep := range b.endpoints {
						item := ep
						col := p.good
						stateLabel := i18n.T("就绪")
						if !item.Ready {
							col = p.signal
							stateLabel = i18n.T("未就绪")
						}
						addr := item.Address
						if item.Port > 0 {
							addr = fmt.Sprintf("%s:%d", item.Address, item.Port)
						}
						ui.Row(c).AlignItems(ui.Center).Gap(10).Padding(6, 10).Radius(8).Background(p.paper2).Children(func() {
							dot(c, col)
							ui.Text(c, addr).Font(codeFont).FontSize(12).FontWeight(600).TextColor(p.ink).Width(170).Shrink(0)
							tag(c, p, stateLabel, col)
							target := orDash(item.TargetName)
							if item.NodeName != "" {
								target += " · " + item.NodeName
							}
							clip(ui.Text(c, target).FontSize(12).TextColor(p.ink2)).Grow(1).MinWidth(0)
							if item.TargetKind == "Pod" && item.TargetName != "" {
								tns := item.TargetNS
								if tns == "" {
									tns = sel.obj.GetNamespace()
								}
								btn(c, p, i18n.T("查看 Pod")).OnClick(func() {
									a.openPage("/pod/" + tns + "/" + item.TargetName)
								})
							}
						})
					}
				})
			}
		})

	case "ingresses":
		rules, _, _ := unstructured.NestedSlice(sel.obj.Object, "spec", "rules")
		tlsList, _, _ := unstructured.NestedSlice(sel.obj.Object, "spec", "tls")
		className, _, _ := unstructured.NestedString(sel.obj.Object, "spec", "ingressClassName")
		ui.Column(c).Margin(0, 20, 10, 20).Padding(14, 18).Gap(8).Radius(11).Background(p.card).Border(1, p.hair2).Shrink(0).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
				ui.Text(c, i18n.T("Ingress 路由规则")).FontSize(13.5).FontWeight(600).TextColor(p.ink).Grow(1)
				if className != "" {
					tag(c, p, "Class: "+className, p.ink2)
				}
				if len(tlsList) > 0 {
					tag(c, p, fmt.Sprintf("TLS (%d)", len(tlsList)), p.good)
				}
			})
			if len(rules) == 0 {
				ui.Text(c, i18n.T("未定义 HTTP 路由规则")).FontSize(12).TextColor(p.mute)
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
							kvLine(c, p, host, "—")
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
							kvLine(c, p, left, fmt.Sprintf("→ %s:%s", orDash(svcName), portVal))
						}
					}
				})
			}
		})

	case "persistentvolumeclaims":
		phase, _, _ := unstructured.NestedString(sel.obj.Object, "status", "phase")
		volName, _, _ := unstructured.NestedString(sel.obj.Object, "spec", "volumeName")
		sc, _, _ := unstructured.NestedString(sel.obj.Object, "spec", "storageClassName")
		capSize, _, _ := unstructured.NestedString(sel.obj.Object, "status", "capacity", "storage")
		modes, _, _ := unstructured.NestedStringSlice(sel.obj.Object, "spec", "accessModes")
		var mountedPods []string
		for i := range a.pods {
			pd := &a.pods[i]
			if pd.Namespace != sel.obj.GetNamespace() {
				continue
			}
			for _, v := range pd.Spec.Volumes {
				if v.PersistentVolumeClaim != nil && v.PersistentVolumeClaim.ClaimName == sel.obj.GetName() {
					mountedPods = append(mountedPods, pd.Name)
					break
				}
			}
		}
		ui.Column(c).Margin(0, 20, 10, 20).Padding(14, 18).Gap(8).Radius(11).Background(p.card).Border(1, p.hair2).Shrink(0).Children(func() {
			ui.Text(c, i18n.T("存储申领概况")).FontSize(13.5).FontWeight(600).TextColor(p.ink)
			factRow(c, func() {
				fact(c, p, i18n.T("状态"), orDash(phase), p.good)
				fact(c, p, i18n.T("容量"), orDash(capSize), p.ink)
				fact(c, p, "StorageClass", orDash(sc), p.ink2)
				fact(c, p, i18n.T("访问模式"), orDash(strings.Join(modes, ", ")), p.ink2)
			})
			kvLine(c, p, i18n.T("绑定 PV"), orDash(volName))
			if len(mountedPods) == 0 {
				kvLine(c, p, i18n.T("挂载此卷的 Pod"), i18n.T("无"))
			} else {
				ui.Row(c).AlignItems(ui.Center).Gap(8).Wrap().Children(func() {
					ui.Text(c, i18n.T("挂载此卷的 Pod")).FontSize(12).TextColor(p.mute)
					for _, pn := range mountedPods {
						podName := pn
						btn(c, p, podName).OnClick(func() {
							a.openPage("/pod/" + sel.obj.GetNamespace() + "/" + podName)
						})
					}
				})
			}
		})
	}
}
