package pages

import (
	"fmt"

	"github.com/egoist/mygo/ui"
	corev1 "k8s.io/api/core/v1"

	"kks/internal/domain"
	"kks/internal/i18n"
	"kks/internal/ui/kit"
)

var nodeCols = []kit.Column{
	{W: kit.TableMarkW},
	{Title: "名称", Grow: 2, Min: 140},
	{Title: "状态", W: 86},
	{Title: "角色", Grow: 1.4, Min: 110},
	{Title: "版本", Grow: 1, Min: 80},
	{Title: "IP", Grow: 1.3, Min: 100},
	{Title: "Pod", W: 54},
	{Title: "可分配", W: 140},
}

// NodeMark 返回节点的状态颜色与名称颜色（未就绪节点标红）。
func NodeMark(n corev1.Node, p *kit.Palette) (state, name ui.Color) {
	if domain.NodeReady(n) {
		return p.Good, p.Ink
	}
	return p.Signal, p.Ink2
}

// NodesProps 传入节点列表页所需的数据与回调。
type NodesProps struct {
	Nodes       []corev1.Node
	PodsPerNode map[string]int
	ListState   *ui.ListState
	Highlight   func(row ui.Element, name string) ui.Element
	OnOpenNode  func(name string)
}

// RenderNodes 渲染节点列表页面。
func RenderNodes(c *ui.Context, p *kit.Palette, props NodesProps) {
	ready := 0
	for _, n := range props.Nodes {
		if domain.NodeReady(n) {
			ready++
		}
	}
	props.ListState.Key = func(i int) any { return props.Nodes[i].Name }
	ui.Column(c).Fill().Children(func() {
		kit.PageHead(c, p, i18n.T("集群"), i18n.T("节点"), fmt.Sprintf(i18n.T("%d 个 · %d 个就绪"), len(props.Nodes), ready), nil)
		kit.Table(c, p, props.ListState, nodeCols, len(props.Nodes), func(i int) {
			n := props.Nodes[i]
			state, nameCol := NodeMark(n, p)
			cpu, mem := domain.NodeAllocatable(n)
			row := kit.TableRow(c, p).Label(i18n.T("查看 ") + n.Name).OnClick(func() {
				if props.OnOpenNode != nil {
					props.OnOpenNode(n.Name)
				}
			})
			if props.Highlight != nil {
				row = props.Highlight(row, n.Name)
			}
			row.Children(func() {
				kit.ColCell(ui.Row(c), nodeCols, 0).Children(func() { kit.Dot(c, state) })
				kit.TableCell(c, nodeCols, 1, n.Name, nameCol).FontWeight(600)
				status := "NotReady"
				if domain.NodeReady(n) {
					status = "Ready"
				}
				if n.Spec.Unschedulable {
					status += " · " + i18n.T("禁调")
					state = p.Warn
				}
				kit.TableBadge(c, p, nodeCols, 2, status, state)
				kit.TableCell(c, nodeCols, 3, kit.OrDash(domain.NodeRoles(n)), p.Ink2)
				kit.TableCell(c, nodeCols, 4, kit.OrDash(n.Status.NodeInfo.KubeletVersion), p.Ink2)
				kit.TableCell(c, nodeCols, 5, kit.OrDash(domain.NodeIP(n)), p.Ink2)
				kit.TableCell(c, nodeCols, 6, fmt.Sprint(props.PodsPerNode[n.Name]), p.Ink2)
				kit.TableCell(c, nodeCols, 7, cpu+i18n.T(" 核 · ")+mem, p.Ink2)
			})
		}, i18n.T("暂无节点"))
	})
}
