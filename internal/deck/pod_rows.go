package deck

import (
	"fmt"
	"reflect"
	"slices"

	core "k8s.io/api/core/v1"

	"kks/internal/i18n"
)

type usageCells struct {
	cores  float64
	memory int64
	ok     bool
}

type podSnapshot struct {
	pod  *core.Pod
	hint string
}

type podRows struct {
	keys    []string
	byKey   map[string]*core.Pod
	summary string
}

// Watch 返回整批快照。列表只订阅顺序，已挂载的行再独立比较资源版本与状态历史。
func (a *app) collectPodRows(query string) podRows {
	pods := a.sortedPodMatches(query)
	rows := podRows{keys: make([]string, 0, len(pods)), byKey: make(map[string]*core.Pod, len(pods))}
	problems := 0
	for _, pod := range pods {
		key := podKey(pod)
		rows.keys = append(rows.keys, key)
		rows.byKey[key] = pod
		if podProblem(*pod) {
			problems++
		}
	}
	rows.summary = fmt.Sprintf(i18n.T("%d 个"), len(pods))
	if problems > 0 {
		rows.summary += fmt.Sprintf(i18n.T(" · %d 个需要关注"), problems)
	}
	return rows
}

// 组件会跨批次保留比较值和事件回调。只为已挂载的行复制 Pod 结构体，
// 避免一个元素的指针留住整批数组。嵌套数据沿用 Watch 的只读快照。
func detachedPod(pod *core.Pod) *core.Pod {
	if pod == nil {
		return nil
	}
	row := *pod
	return &row
}

func (a *app) snapshotPod(pod *core.Pod) podSnapshot {
	if pod == nil {
		return podSnapshot{}
	}
	return podSnapshot{pod: detachedPod(pod), hint: a.podStatusHint(pod)}
}

func samePod(left, right podSnapshot) bool {
	a, b := left.pod, right.pod
	if a == nil || b == nil {
		return a == b
	}
	if a.UID != b.UID || left.hint != right.hint {
		return false
	}
	if a.ResourceVersion != "" {
		return a.ResourceVersion == b.ResourceVersion
	}
	// 演示数据和离线快照可能不带资源版本。
	return reflect.DeepEqual(a, b)
}

func (r *resources) podByKey(key string) *core.Pod {
	for i := range r.pods {
		if podKey(&r.pods[i]) == key {
			return &r.pods[i]
		}
	}
	return nil
}

func logContainers(pod *core.Pod) []string {
	var names []string
	if pod == nil {
		return nil
	}
	add := func(name string) {
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	for _, ct := range pod.Spec.InitContainers {
		add(ct.Name)
	}
	for _, ct := range pod.Spec.Containers {
		add(ct.Name)
	}
	for _, ct := range pod.Spec.EphemeralContainers {
		add(ct.Name)
	}
	return names
}

func sameContainers(a, b *core.Pod) bool { return slices.Equal(logContainers(a), logContainers(b)) }
