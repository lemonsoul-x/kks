package deck

import (
	"context"
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/yaml"

	"kks/internal/i18n"
	"kks/internal/k8s"
)

const (
	coreAPI = "/api/v1"
	netAPI  = "/apis/networking.k8s.io/v1"
	rbacAPI = "/apis/rbac.authorization.k8s.io/v1"
)

var catalogPages = map[string]struct {
	title string
	kinds []k8s.ResourceType
}{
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
	list                    listState
	err                     error
	cancel                  context.CancelFunc
	selected                *resourceRow
	manifest                string
}

func (a *app) closeBrowser() {
	if a.browser != nil && a.browser.cancel != nil {
		a.browser.cancel()
	}
	a.browser = nil
}

func (a *app) loadBrowser(route string, kind k8s.ResourceType, ns, query string) {
	previous := a.browser
	a.closeBrowser()
	b := &resourceBrowser{route: route, kind: kind, namespace: ns, query: query}
	if previous != nil && previous.route == route && previous.kind == kind && previous.namespace == ns && previous.query == query {
		b.list.scroll = previous.list.scroll
	}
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
			a.win.Update(change(done))
		}
	}
	if a.win == nil {
		fetch()
	} else {
		go fetch()
	}
}

var resourceCols = []column{
	{title: "名称", grow: 3, min: 180}, {title: "命名空间", grow: 1.5, min: 98}, {title: "摘要", grow: 3, min: 164}, {title: "创建", w: 76},
}

func (a *app) catalog(p *pal, route string) {
	c := ui.Current()
	page := catalogPages[route]
	if a.browser == nil || a.browser.route != route {
		a.loadBrowser(route, page.kinds[0], "", "")
	}
	b := a.browser
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		if b.selected != nil {
			ui.Shortcut(0, ui.KeyEscape, func() {
				defer refreshView()
				b.selected = nil
				b.manifest = ""
			})
		}
		if b.selected != nil {
			ui.Row().Style(s.Align(s.Center), s.Padding(14, 20), s.Gap(10)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
					kicker(p, i18n.T(page.title)+" · "+b.kind.Name)
					clip(ui.Text(b.selected.name).Style(s.FontSize(22), s.FontWeight(700), s.TextColor(p.ink))).Tooltip(b.selected.name)
				})
				if b.kind == page.kinds[0] && route == "/custom" {
					btn(p, i18n.T("查看实例")).OnClick(func() {
						defer refreshView()
						kind, err := k8s.CustomType(b.selected.obj)
						if err != nil {
							a.notice = err.Error()
							return
						}
						a.loadBrowser(route, kind, "", "")
					})
				}
				btn(p, i18n.T("复制 YAML")).OnClick(func() {
					defer refreshView()
					c.WriteClipboard(b.manifest)
					a.notice = i18n.T("YAML 已复制")
				})
				btn(p, i18n.T("返回列表")).OnClick(func() { defer refreshView(); b.selected = nil; b.manifest = "" })
			})
			ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Margin(0, 20, 12, 20), s.Padding(12, 0), s.Radius(11), s.Background(p.card), s.Overflow(s.Clip)).Children(func() { a.yamlView(p, b.manifest, "") })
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
		pageHead(p, group, i18n.T(page.title), sub, nil)
		ui.Row().Style(s.Padding(6, 20, 12, 20), s.Gap(12), s.Align(s.Center)).Children(func() {
			searchField(p, &b.query, i18n.T("搜索名称、命名空间或摘要"), i18n.T("搜索")+i18n.T(page.title))
			if len(page.kinds) > 1 {
				names := make([]string, len(page.kinds))
				for i, k := range page.kinds {
					names[i] = k.Name
				}
				name := b.kind.Name
				dropDown(p, &name, names, i18n.T("资源类型")).OnChange(func() {
					defer refreshView()
					for _, k := range page.kinds {
						if k.Name == name {
							a.loadBrowser(route, k, "", "")
							break
						}
					}
				})
			} else if b.kind != page.kinds[0] {
				btn(p, i18n.T("返回定义")).OnClick(func() { defer refreshView(); a.loadBrowser(route, page.kinds[0], "", "") })
				clip(ui.Text(b.kind.Name).Style(s.FontSize(13), s.TextColor(p.ink2))).Style(s.MinWidth(0), s.Shrink(1))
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
				dropDown(p, &sel, namespaces, i18n.T("筛选命名空间")).OnChange(func() {
					defer refreshView()
					if sel == allNamespaces {
						sel = ""
					}
					a.loadBrowser(route, b.kind, sel, b.query)
				})
			}
		})
		if b.cancel != nil {
			panelNote(p, i18n.T("正在加载…"), p.mute)
			return
		}
		if b.err != nil {
			ui.Column().Style(s.Margin(0, 20), s.Padding(18), s.Gap(12), s.Radius(11), s.Background(p.card), s.Align(s.Start)).Children(func() {
				ui.Text(i18n.T("无法读取 ")+b.kind.Name).Style(s.FontSize(14), s.FontWeight(600), s.TextColor(p.signal))
				ui.Text(b.err.Error()).Style(s.FontSize(12), s.TextColor(p.ink2), s.Width(s.Fill), s.MaxLines(4), s.Ellipsis("…")).Tooltip(b.err.Error())
				btn(p, i18n.T("重试")).OnClick(func() { defer refreshView(); a.loadBrowser(route, b.kind, b.namespace, b.query) })
			})
			return
		}
		b.list.Key = func(i int) any { return rows[i].obj.GetNamespace() + "/" + rows[i].obj.GetName() }
		table(p, &b.list, resourceCols, len(rows), func(i int) {
			r := rows[i]
			tableRow(p).Label(i18n.T("查看 ") + r.obj.GetNamespace() + "/" + r.obj.GetName()).OnClick(func() {
				defer refreshView()
				data, err := yaml.Marshal(r.obj.Object)
				if err != nil {
					a.notice = err.Error()
					return
				}
				delete(a.mainView.scrolls, "catalog/yaml")
				b.selected = &r
				b.manifest = string(data)
			}).Children(func() {
				tableCell(resourceCols, 0, r.name, p.ink).Style(s.FontWeight(600))
				tableCell(resourceCols, 1, orDash(r.obj.GetNamespace()), p.ink2)
				tableCell(resourceCols, 2, orDash(r.summary), p.ink2)
				tableCell(resourceCols, 3, humanAge(r.obj.GetCreationTimestamp().Time), p.mute)
			})
		}, i18n.T("没有符合条件的资源"))
	})
}
