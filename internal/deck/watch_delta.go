package deck

import (
	"cmp"
	"maps"
	"slices"
	"sort"

	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	"kks/internal/k8s"
)

func cacheKey(obj meta.Object) string {
	if obj.GetNamespace() == "" {
		return obj.GetName()
	}
	return obj.GetNamespace() + "/" + obj.GetName()
}

// 仅合并变动项。旧切片已排序，先去掉被替换的行，再和已排序的增量归并。
func mergeRows[T any, P interface {
	*T
	meta.Object
}](rows []T, edits k8s.Changes[T], compare func(*T, *T) int) []T {
	incoming := make([]T, 0, len(edits))
	for _, value := range edits {
		if value != nil {
			incoming = append(incoming, *value)
		}
	}
	if compare == nil {
		compare = func(a, b *T) int {
			if n := cmp.Compare(P(a).GetNamespace(), P(b).GetNamespace()); n != 0 {
				return n
			}
			return cmp.Compare(P(a).GetName(), P(b).GetName())
		}
	}
	slices.SortFunc(incoming, func(a, b T) int { return compare(&a, &b) })
	out := make([]T, 0, len(rows)+len(incoming))
	j := 0
	for i := range rows {
		if _, changed := edits[cacheKey(P(&rows[i]))]; changed {
			continue
		}
		for j < len(incoming) && compare(&incoming[j], &rows[i]) < 0 {
			out = append(out, incoming[j])
			j++
		}
		out = append(out, rows[i])
	}
	out = append(out, incoming[j:]...)
	// 初次列表或手动刷新可能来自不同排序的 API。
	less := func(i, j int) bool { return compare(&out[i], &out[j]) < 0 }
	if !sort.SliceIsSorted(out, less) {
		sort.Slice(out, less)
	}
	return out
}

func eventOrder(a, b *core.Event) int {
	if n := eventTime(*b).Compare(eventTime(*a)); n != 0 {
		return n
	}
	if n := cmp.Compare(a.Namespace, b.Namespace); n != 0 {
		return n
	}
	return cmp.Compare(a.Name, b.Name)
}

// Pod 数组只在窗口线程内写入。首次增量建立私有副本，后续仅替换变化的槽位。
// 跨线程和跨帧使用的 Pod 须先复制结构体，Informer 共享的嵌套字段始终只读。
type podIndex struct {
	rows      []core.Pod
	positions map[string]int
}

func (idx *podIndex) reset(rows []core.Pod) {
	idx.rows = rows
	idx.positions = make(map[string]int, len(rows))
	for i := range rows {
		idx.positions[podKey(&rows[i])] = i
	}
}

type podDiff struct {
	before, after []core.Pod
	changes       k8s.Changes[core.Pod]
}

func (a *app) mergeDelta(b *k8s.ResourceChanges) *podDiff {
	d := b.Delta
	if len(d.Nodes) > 0 {
		b.Nodes = mergeRows[core.Node, *core.Node](a.nodes, d.Nodes, nil)
	}
	if len(d.Namespaces) > 0 {
		b.Namespaces = mergeRows[core.Namespace, *core.Namespace](a.namespaces, d.Namespaces, nil)
	}
	if len(d.Events) > 0 {
		b.Events = mergeRows[core.Event, *core.Event](a.events, d.Events, eventOrder)
	}
	if len(d.Deployments) > 0 {
		var items []apps.Deployment
		if a.deployments != nil {
			items = a.deployments.Items
		}
		b.Deployments = mergeRows[apps.Deployment, *apps.Deployment](items, d.Deployments, nil)
	}
	if len(d.Pods) == 0 {
		return nil
	}
	idx := &a.watchPods
	if idx.positions == nil || !sameBatch(a.pods, idx.rows) {
		idx.reset(slices.Clone(a.pods))
		a.podHistory = maps.Clone(a.podHistory)
	}
	diff := &podDiff{
		before:  make([]core.Pod, 0, len(d.Pods)),
		after:   make([]core.Pod, 0, len(d.Pods)),
		changes: d.Pods,
	}
	structural := false
	history := a.podHistory
	if history == nil {
		history = make(map[types.UID][]string)
	}
	for key, p := range d.Pods {
		i, found := idx.positions[key]
		if found {
			old := idx.rows[i]
			diff.before = append(diff.before, old)
			if p == nil || old.UID != p.UID {
				delete(history, old.UID)
			}
		}
		if p != nil {
			diff.after = append(diff.after, *p)
			if steps := b.PodHistory[p.UID]; len(steps) > 0 {
				history[p.UID] = steps
			}
		}
		if found != (p != nil) {
			structural = true
		}
	}
	if structural {
		idx.reset(mergeRows[core.Pod, *core.Pod](idx.rows, d.Pods, nil))
	} else {
		for key, p := range d.Pods {
			if p != nil {
				idx.rows[idx.positions[key]] = *p
			}
		}
	}
	b.Pods = idx.rows
	b.PodHistory = history
	return diff
}

// 只有成员、过滤条件、顺序和告警计数均未变化时才跳过列表重排。
func (a *app) canPatchRows(before resources, changes k8s.Changes[core.Pod]) bool {
	if len(a.podSel) > 0 || len(before.pods) != len(changes) {
		return false
	}
	for i := range before.pods {
		old := &before.pods[i]
		next := changes[podKey(old)]
		if next == nil || old.UID != next.UID || !old.CreationTimestamp.Equal(&next.CreationTimestamp) {
			return false
		}
		if a.status != "" && old.Status.Phase != next.Status.Phase {
			return false
		}
		if podProblemAt(*old, before.observedAt) != podProblemAt(*next, a.observedAt) {
			return false
		}
		switch a.podSort.Column {
		case "status":
			if podRank(old) != podRank(next) {
				return false
			}
		case "restarts":
			if podRestarts(*old) != podRestarts(*next) {
				return false
			}
		}
	}
	return true
}
