package pages

import (
	"fmt"

	"github.com/egoist/mygo/ui"
	corev1 "k8s.io/api/core/v1"

	"kks/internal/i18n"
	"kks/internal/ui/kit"
)

var namespaceCols = []kit.Column{
	{W: kit.TableMarkW},
	{Title: "名称", Grow: 2.5, Min: 150},
	{Title: "状态", Grow: 1.5, Min: 110},
	{Title: "Pod", Grow: 1, Min: 56},
	{Title: "创建", Grow: 1, Min: 76},
	{Title: "操作", W: 168},
}

// NamespacesProps 传入命名空间列表页所需的数据与操作回调。
type NamespacesProps struct {
	Namespaces []corev1.Namespace
	PodsPerNS  map[string]int
	ListState  *ui.ListState
	Demo       bool
	Highlight  func(row ui.Element, name string) ui.Element
	OnCreate   func()
	OnViewPods func(nsName string)
	OnDeleteNS func(nsName string)
}

// RenderNamespaces 渲染命名空间列表页面。
func RenderNamespaces(c *ui.Context, p *kit.Palette, props NamespacesProps) {
	props.ListState.Key = func(i int) any { return props.Namespaces[i].Name }
	ui.Column(c).Fill().Children(func() {
		kit.PageHead(c, p, i18n.T("集群"), i18n.T("命名空间"), fmt.Sprintf(i18n.T("%d 个"), len(props.Namespaces)), func() {
			kit.Btn(c, p, i18n.T("新建命名空间")).OnClick(props.OnCreate)
		})
		kit.Table(c, p, props.ListState, namespaceCols, len(props.Namespaces), func(i int) {
			ns := props.Namespaces[i]
			phase, col := string(ns.Status.Phase), p.Good
			if phase == "Terminating" {
				col = p.Warn
			} else if phase != "Active" {
				phase, col = i18n.T("未知"), p.Mute
			}
			row := kit.RowShell(c)
			if props.Highlight != nil {
				row = props.Highlight(row, ns.Name)
			}
			row.Children(func() {
				kit.FigNamespace.Draw(c, p, kit.TableMarkW)
				kit.TableCell(c, namespaceCols, 1, ns.Name, p.Ink).FontWeight(600)
				kit.TableBadge(c, p, namespaceCols, 2, phase, col)
				kit.TableCell(c, namespaceCols, 3, fmt.Sprint(props.PodsPerNS[ns.Name]), p.Ink2)
				kit.TableCell(c, namespaceCols, 4, kit.HumanAge(ns.CreationTimestamp.Time), p.Mute)
				kit.ColCell(ui.Row(c).Gap(6), namespaceCols, 5).Children(func() {
					if kit.Btn(c, p, i18n.T("查看 Pod")).Clicked() && props.OnViewPods != nil {
						props.OnViewPods(ns.Name)
					}
					sysNS := ns.Name == "default" || ns.Name == "kube-system" || ns.Name == "kube-public" || ns.Name == "kube-node-lease"
					delBtn := kit.Btn(c, p, i18n.T("删除")).TextColor(p.Signal).Disabled(props.Demo || sysNS || phase == "Terminating")
					if sysNS {
						delBtn.Tooltip(i18n.T("系统命名空间不允许直接删除"))
					} else if props.Demo {
						delBtn.Tooltip(i18n.T("演示模式不执行集群操作"))
					}
					nsName := ns.Name
					delBtn.OnClick(func() {
						if props.OnDeleteNS != nil {
							props.OnDeleteNS(nsName)
						}
					})
				})
			})
		}, i18n.T("暂无命名空间"))
	})
}
