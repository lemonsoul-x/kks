package service

import (
	"context"
	"log"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"

	"kks/internal/domain"
	"kks/internal/i18n"
	"kks/internal/k8s"
)

// Snapshot 保存当前集群已同步的核心资源快照。
type Snapshot struct {
	Pods        []corev1.Pod
	PodsLoaded  bool
	PodHistory  map[types.UID][]string
	ObservedAt  time.Time
	Nodes       []corev1.Node
	Events      []corev1.Event
	Namespaces  []corev1.Namespace
	Deployments *appsv1.DeploymentList
}

// Versions 追踪各类资源经 Watch 更新的递增版本号，用于在手动刷新合并时保留较新的推送快照。
type Versions struct {
	Pods, Nodes, Events, Namespaces, Deployments uint64
}

// Load 全量拉取核心资源（Pod/节点/事件/命名空间/部署），返回读取失败的资源名称列表。
func (s *Snapshot) Load(client k8s.ClusterClient) (failed []string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	failed = s.LoadHealth(ctx, client)
	if ns, err := k8s.ListNamespaces(ctx, client); err == nil {
		for i := range ns.Items {
			ns.Items[i].ManagedFields = nil
		}
		s.Namespaces = ns.Items
	} else {
		failed = append(failed, "命名空间")
	}

	if deployments, err := k8s.ListDeploymentDetails(ctx, client, ""); err == nil {
		for i := range deployments.Items {
			deployments.Items[i].ManagedFields = nil
		}
		s.Deployments = deployments
	} else {
		failed = append(failed, "部署")
	}
	s.PodsLoaded = true
	return failed
}

// LoadHealth 仅拉取集群健康巡检所需的三类核心资源（Pod、节点、事件）。
func (s *Snapshot) LoadHealth(ctx context.Context, client k8s.ClusterClient) (failed []string) {
	if pods, err := k8s.ListPods(ctx, client, ""); err != nil {
		log.Printf(i18n.T("列出 Pod 失败: %v"), err)
		failed = append(failed, "Pod")
	} else {
		for i := range pods.Items {
			pods.Items[i].ManagedFields = nil
		}
		s.Pods = pods.Items
	}

	if nd, err := k8s.ListNodes(ctx, client); err == nil {
		for i := range nd.Items {
			nd.Items[i].ManagedFields = nil
			nd.Items[i].Status.Images = nil
		}
		s.Nodes = nd.Items
	} else {
		failed = append(failed, "节点")
	}

	if ev, err := k8s.ListEvents(ctx, client, ""); err == nil {
		for i := range ev.Items {
			ev.Items[i].ManagedFields = nil
		}
		domain.SortEvents(ev.Items)
		s.Events = ev.Items
	} else {
		failed = append(failed, "事件")
	}

	return failed
}

// MergeWatched 在手动刷新/定时校准落地时，保留期间已被 Watch 推送更新过的较新资源分片。
func MergeWatched(data *Snapshot, current Snapshot, currentVer, before Versions) {
	if currentVer.Pods != before.Pods {
		data.Pods = current.Pods
		data.PodHistory = current.PodHistory
	}
	if currentVer.Nodes != before.Nodes {
		data.Nodes = current.Nodes
	}
	if currentVer.Events != before.Events {
		data.Events = current.Events
	}
	if currentVer.Namespaces != before.Namespaces {
		data.Namespaces = current.Namespaces
	}
	if currentVer.Deployments != before.Deployments {
		data.Deployments = current.Deployments
	}
}

// ApplyChanges 将一批 Watch 变更合入快照，并递增受影响资源的版本号。
func ApplyChanges(current Snapshot, ver *Versions, b k8s.ResourceChanges) Snapshot {
	next := current
	if b.Pods != nil {
		next.Pods = b.Pods
		next.PodHistory = b.PodHistory
		ver.Pods++
	}
	if b.Nodes != nil {
		next.Nodes = b.Nodes
		ver.Nodes++
	}
	if b.Events != nil {
		next.Events = b.Events
		ver.Events++
	}
	if b.Namespaces != nil {
		next.Namespaces = b.Namespaces
		ver.Namespaces++
	}
	if b.Deployments != nil {
		next.Deployments = &appsv1.DeploymentList{Items: b.Deployments}
		ver.Deployments++
	}
	return next
}
