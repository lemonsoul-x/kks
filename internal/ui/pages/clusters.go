// Package pages 实现可独立渲染测试的应用页面视图模块（Props 驱动，不依赖 internal/deck）。
package pages

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"kks/internal/i18n"
	"kks/internal/k8s"
	"kks/internal/ui/kit"
)

var clusterCols = []kit.Column{
	{W: kit.TableMarkW},
	{Title: "名称", Grow: 2, Min: 170},
	{Title: "服务器地址", Grow: 3, Min: 220},
	{Title: "状态", W: 100},
}

// ClustersProps 传入集群列表页所需的数据、列表状态与交互回调。
type ClustersProps struct {
	Clusters        []k8s.Cluster
	CurrentName     string
	ListState       *ui.ListState
	OnChooseConfig  func()
	OnSwitchCluster func(name string)
}

// RenderClusters 渲染集群列表页面。
func RenderClusters(c *ui.Context, p *kit.Palette, props ClustersProps) {
	props.ListState.Key = func(i int) any { return props.Clusters[i].Name }
	ui.Column(c).Fill().Children(func() {
		kit.PageHead(c, p, i18n.T("工作区"), i18n.T("集群"), fmt.Sprintf(i18n.T("%d 个"), len(props.Clusters)), func() {
			kit.Btn(c, p, i18n.T("选择 kubeconfig…")).OnClick(props.OnChooseConfig)
		})
		kit.Table(c, p, props.ListState, clusterCols, len(props.Clusters), func(i int) {
			cl := props.Clusters[i]
			kit.TableRow(c, p).OnClick(func() {
				if props.OnSwitchCluster != nil {
					props.OnSwitchCluster(cl.Name)
				}
			}).Children(func() {
				kit.FigContext.Draw(c, p, kit.TableMarkW)
				kit.TableCell(c, clusterCols, 1, cl.Name, p.Ink).FontWeight(600)
				kit.TableCell(c, clusterCols, 2, kit.OrDash(cl.Server), p.Ink2)
				if props.CurrentName != "" && props.CurrentName == cl.Name {
					kit.TableBadge(c, p, clusterCols, 3, i18n.T("当前集群"), p.Good)
				} else {
					kit.TableCell(c, clusterCols, 3, "—", p.Mute)
				}
			})
		}, i18n.T("暂无集群"))
	})
}
