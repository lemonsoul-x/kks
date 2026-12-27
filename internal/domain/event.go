package domain

import (
	"sort"
	"time"

	corev1 "k8s.io/api/core/v1"
)

// EventTime 返回事件最新观测时间（兼容 Series/EventTime/LastTimestamp/CreationTimestamp）。
func EventTime(ev corev1.Event) time.Time {
	latest := ev.CreationTimestamp.Time
	if ev.Series != nil && ev.Series.LastObservedTime.Time.After(latest) {
		latest = ev.Series.LastObservedTime.Time
	}
	for _, at := range []time.Time{ev.EventTime.Time, ev.LastTimestamp.Time, ev.FirstTimestamp.Time} {
		if at.After(latest) {
			latest = at
		}
	}
	return latest
}

// SortEvents 按事件发生时间倒序稳定排列（最近优先）。
func SortEvents(events []corev1.Event) {
	sort.SliceStable(events, func(i, j int) bool { return EventTime(events[i]).After(EventTime(events[j])) })
}
