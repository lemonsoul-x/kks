package pages

import (
	"fmt"

	"github.com/egoist/mygo/ui"
	appsv1 "k8s.io/api/apps/v1"

	"kks/internal/i18n"
	"kks/internal/ui/kit"
)

var deploymentCols = []kit.Column{
	{W: kit.TableMarkW},
	{Title: "名称", Grow: 2, Min: 180},
	{Title: "命名空间", Grow: 1.5, Min: 120},
	{Title: "可用副本", W: 145},
}

// DeploymentListProps 传入 Deployment 列表页的数据与交互回调。
type DeploymentListProps struct {
	Deployments  []*appsv1.Deployment
	Available    bool
	ScopeLabel   string
	ListState    *ui.ListState
	RenderTabs   func()
	Highlight    func(row ui.Element, name, ns string) ui.Element
	OnApplyYAML  func()
	OnOpenDetail func(ns, name string)
}

// RenderDeploymentList 渲染 Deployment 列表页面。
func RenderDeploymentList(c *ui.Context, p *kit.Palette, props DeploymentListProps) {
	empty := i18n.T("暂无部署")
	if !props.Available {
		empty = i18n.T("部署数据不可用")
	}
	props.ListState.Key = func(i int) any { return [2]string{props.Deployments[i].Namespace, props.Deployments[i].Name} }
	ui.Column(c).Fill().Children(func() {
		kit.PageHead(c, p, i18n.T("资源"), i18n.T("工作负载"), fmt.Sprintf(i18n.T("%d 个 · %s"), len(props.Deployments), i18n.T(props.ScopeLabel)), func() {
			kit.Btn(c, p, i18n.T("应用 YAML")).OnClick(props.OnApplyYAML)
		})
		if props.RenderTabs != nil {
			props.RenderTabs()
		}
		kit.Table(c, p, props.ListState, deploymentCols, len(props.Deployments), func(i int) {
			dep := props.Deployments[i]
			desired := dep.Status.Replicas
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
			row := kit.TableRow(c, p)
			if props.Highlight != nil {
				row = props.Highlight(row, dep.Name, dep.Namespace)
			}
			row.Label(i18n.T("查看 ") + dep.Name).OnClick(func() {
				if props.OnOpenDetail != nil {
					props.OnOpenDetail(dep.Namespace, dep.Name)
				}
			}).Children(func() {
				kit.ColCell(ui.Row(c), deploymentCols, 0).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, kit.IconDeployment).Size(16, 16).TextColor(repCol)
				})
				kit.TableCell(c, deploymentCols, 1, dep.Name, p.Ink).FontWeight(600)
				kit.TableCell(c, deploymentCols, 2, dep.Namespace, p.Ink2)
				kit.TableCell(c, deploymentCols, 3, fmt.Sprintf("%d / %d", dep.Status.AvailableReplicas, desired), repCol).FontWeight(600)
			})
		}, empty)
	})
}
