package k8s

import (
	"context"

	apps "k8s.io/api/apps/v1"
	batch "k8s.io/api/batch/v1"
	core "k8s.io/api/core/v1"
	net "k8s.io/api/networking/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"
)

// ObjectRef 用类型和命名空间区分同名资源。
type ObjectRef struct{ Kind, Namespace, Name string }
type SelectorRef struct {
	ObjectRef
	Selector labels.Selector
}
type parentRef struct {
	uid    types.UID
	parent ObjectRef
}

// Topology 只保留关系需要的元数据，不读取 Secret 和 ConfigMap 内容。
type Topology struct {
	Selectors map[string][]SelectorRef
	Ingresses map[ObjectRef][]ObjectRef
	Objects   []ObjectRef
	parents   map[ObjectRef]parentRef
	Missing   []string
}

func controller(m meta.ObjectMeta) ObjectRef {
	owner := meta.GetControllerOfNoCopy(&m)
	if owner == nil && len(m.OwnerReferences) == 1 && m.OwnerReferences[0].Controller == nil {
		owner = &m.OwnerReferences[0]
	}
	if owner == nil || owner.Kind == "Node" {
		return ObjectRef{}
	}
	return ObjectRef{owner.Kind, m.Namespace, owner.Name}
}

// Workload 将同一部署的不同版本归到一起，不根据名称猜测归属。
func (t *Topology) Workload(p *core.Pod) ObjectRef {
	ref := controller(p.ObjectMeta)
	if entry, ok := t.parents[ref]; ok {
		for _, o := range p.OwnerReferences {
			if o.Kind == ref.Kind && o.Name == ref.Name && o.UID == entry.uid {
				return entry.parent
			}
		}
	}
	return ref
}

func ReadTopology(ctx context.Context, client ClusterClient) *Topology {
	c := client.Kubernetes()
	t := &Topology{Selectors: map[string][]SelectorRef{}, Ingresses: map[ObjectRef][]ObjectRef{}, parents: map[ObjectRef]parentRef{}}
	check := func(kind string, err error) {
		if err != nil {
			t.Missing = append(t.Missing, kind)
		}
	}
	add := func(kind string, m meta.ObjectMeta) ObjectRef {
		ref := ObjectRef{kind, m.Namespace, m.Name}
		if kind == "ReplicaSet" || kind == "Job" {
			parent := controller(m)
			if (kind == "ReplicaSet" && parent.Kind == "Deployment") || (kind == "Job" && parent.Kind == "CronJob") {
				t.parents[ref] = parentRef{m.UID, parent}
				return ref
			}
		}
		t.Objects = append(t.Objects, ref)
		return ref
	}
	selectRef := func(ref ObjectRef, s labels.Selector) {
		t.Selectors[ref.Namespace] = append(t.Selectors[ref.Namespace], SelectorRef{ref, s})
	}
	check("Service", ListPages(ctx, c.CoreV1().Services("").List, func(l *core.ServiceList) {
		for i := range l.Items {
			s := &l.Items[i]
			ref := add("Service", s.ObjectMeta)
			if len(s.Spec.Selector) > 0 {
				selectRef(ref, labels.SelectorFromSet(s.Spec.Selector))
			}
		}
	}))
	check("Ingress", ListPages(ctx, c.NetworkingV1().Ingresses("").List, func(l *net.IngressList) {
		for i := range l.Items {
			in := &l.Items[i]
			ref := add("Ingress", in.ObjectMeta)
			link := func(b *net.IngressBackend) {
				if b != nil && b.Service != nil {
					svc := ObjectRef{"Service", in.Namespace, b.Service.Name}
					t.Ingresses[svc] = append(t.Ingresses[svc], ref)
				}
			}
			link(in.Spec.DefaultBackend)
			for _, rule := range in.Spec.Rules {
				if rule.HTTP != nil {
					for _, p := range rule.HTTP.Paths {
						link(&p.Backend)
					}
				}
			}
		}
	}))
	check("NetworkPolicy", ListPages(ctx, c.NetworkingV1().NetworkPolicies("").List, func(l *net.NetworkPolicyList) {
		for i := range l.Items {
			n := &l.Items[i]
			if s, err := meta.LabelSelectorAsSelector(&n.Spec.PodSelector); err == nil {
				selectRef(ObjectRef{"NetworkPolicy", n.Namespace, n.Name}, s)
			}
		}
	}))
	check("ReplicaSet", ListPages(ctx, c.AppsV1().ReplicaSets("").List, func(l *apps.ReplicaSetList) {
		for i := range l.Items {
			add("ReplicaSet", l.Items[i].ObjectMeta)
		}
	}))
	check("Job", ListPages(ctx, c.BatchV1().Jobs("").List, func(l *batch.JobList) {
		for i := range l.Items {
			add("Job", l.Items[i].ObjectMeta)
		}
	}))
	check("CronJob", ListPages(ctx, c.BatchV1().CronJobs("").List, func(l *batch.CronJobList) {
		for i := range l.Items {
			add("CronJob", l.Items[i].ObjectMeta)
		}
	}))
	check("StatefulSet", ListPages(ctx, c.AppsV1().StatefulSets("").List, func(l *apps.StatefulSetList) {
		for i := range l.Items {
			add("StatefulSet", l.Items[i].ObjectMeta)
		}
	}))
	check("DaemonSet", ListPages(ctx, c.AppsV1().DaemonSets("").List, func(l *apps.DaemonSetList) {
		for i := range l.Items {
			add("DaemonSet", l.Items[i].ObjectMeta)
		}
	}))
	check("PersistentVolumeClaim", ListPages(ctx, c.CoreV1().PersistentVolumeClaims("").List, func(l *core.PersistentVolumeClaimList) {
		for i := range l.Items {
			add("PersistentVolumeClaim", l.Items[i].ObjectMeta)
		}
	}))
	return t
}
