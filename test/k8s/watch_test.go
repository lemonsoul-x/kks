package k8s_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/kubernetes/fake"
	ktesting "k8s.io/client-go/testing"

	"kks/internal/k8s"
)

func TestWatchResources(t *testing.T) {
	client := fake.NewClientset()
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	updates := make(chan k8s.ResourceChanges, 10)
	done := make(chan struct{})
	go func() {
		defer close(done)
		k8s.WatchResources(ctx, k8s.NewClusterClient(k8s.Config{}, client, nil, ""), func(b k8s.ResourceChanges) {
			select {
			case updates <- b:
			case <-ctx.Done():
			}
		})
	}()
	next := func() k8s.ResourceChanges {
		t.Helper()
		select {
		case b := <-updates:
			return b
		case <-ctx.Done():
			t.Fatal("等待资源同步超时")
			return k8s.ResourceChanges{}
		}
	}
	var synced [5]bool
	for synced != [5]bool{true, true, true, true, true} {
		b := next()
		for i, ok := range []bool{b.Pods != nil, b.Nodes != nil, b.Events != nil, b.Namespaces != nil, b.Deployments != nil} {
			synced[i] = synced[i] || ok
		}
	}
	pods := client.CoreV1().Pods("default")
	for _, name := range []string{"b", "a"} {
		if _, err := pods.Create(ctx, &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default", UID: types.UID(name)}}, metav1.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	b := next()
	if len(b.Pods) != 2 || b.Pods[0].Name != "a" || b.Nodes != nil {
		t.Fatal("新增事件未合并或排序异常")
	}
	p := b.Pods[0].DeepCopy()
	for _, status := range []corev1.PodStatus{
		{Phase: corev1.PodPending, ContainerStatuses: []corev1.ContainerStatus{{State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "PodInitializing"}}}}},
		{Phase: corev1.PodRunning, ContainerStatuses: []corev1.ContainerStatus{{Ready: false}}},
		{Phase: corev1.PodRunning, ContainerStatuses: []corev1.ContainerStatus{{Ready: true}}},
	} {
		p.Status = status
		updated, err := pods.UpdateStatus(ctx, p, metav1.UpdateOptions{})
		if err != nil {
			t.Fatal(err)
		}
		p = updated.DeepCopy()
	}
	latest := next()
	if len(latest.Pods) != 2 || k8s.PodStatusText(&latest.Pods[0]) != "Running" {
		t.Fatal("状态未同步")
	}
	if steps := latest.PodHistory[p.UID]; !slices.Equal(steps, []string{"Pending", "PodInitializing", "Not ready", "Running"}) {
		t.Fatalf("快速切换丢失状态：%v", steps)
	}
	for _, name := range []string{"a", "b"} {
		if err := pods.Delete(ctx, name, metav1.DeleteOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	if got := next().Pods; got == nil || len(got) != 0 {
		t.Fatal("删除最后一个 Pod 未清空列表")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("取消后未退出")
	}
}

func TestWatchForbiddenRelists(t *testing.T) {
	c := fake.NewClientset()
	c.PrependWatchReactor("pods", func(action ktesting.Action) (bool, watch.Interface, error) {
		return true, nil, apierrors.NewForbidden(action.GetResource().GroupResource(), "", errors.New("禁止监听"))
	})
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	updates := make(chan []corev1.Pod, 4)
	go k8s.WatchResources(ctx, k8s.NewClusterClient(k8s.Config{}, c, nil, ""), func(b k8s.ResourceChanges) {
		if b.Pods != nil {
			select {
			case updates <- b.Pods:
			case <-ctx.Done():
			}
		}
	})
	select {
	case <-updates:
	case <-ctx.Done():
		t.Fatal("未收到初始列表")
	}
	_, err := c.CoreV1().Pods("default").Create(ctx, &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "new", Namespace: "default"}}, metav1.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for {
		select {
		case pods := <-updates:
			if len(pods) == 1 && pods[0].Name == "new" {
				return
			}
		case <-ctx.Done():
			t.Fatal("禁止监听时未通过重新列举同步")
		}
	}
}
