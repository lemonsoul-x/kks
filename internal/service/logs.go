package service

import (
	"context"
	"io"
	"strings"
	"sync"

	corev1 "k8s.io/api/core/v1"

	"kks/internal/domain"
	"kks/internal/k8s"
)

// ReadContainerLogs 一次性读取单个容器日志。
func ReadContainerLogs(ctx context.Context, client k8s.ClusterClient, ns, name, container string, opts domain.LogFetchOpts) (string, error) {
	rc, err := client.PodLogs(ctx, ns, name, opts.K8sOptions(container, false))
	if err != nil {
		return "", err
	}
	defer rc.Close()
	var b strings.Builder
	if _, err := io.Copy(&b, rc); err != nil {
		return "", err
	}
	return b.String(), nil
}

// FetchAllContainerLogs 并发读取各容器日志并按时间归并。
func FetchAllContainerLogs(ctx context.Context, client k8s.ClusterClient, ns, name string, containers []string, opts domain.LogFetchOpts) (string, error) {
	opts.Timestamps = true
	results := make([]domain.LogResult, len(containers))
	var wg sync.WaitGroup
	for i, container := range containers {
		wg.Go(func() {
			results[i].Source = container
			results[i].Text, results[i].Err = ReadContainerLogs(ctx, client, ns, name, container, opts)
		})
	}
	wg.Wait()
	return domain.MergeLogs(results)
}

// FetchMultiPodLogs 最多读取 12 个 Pod 的首个容器，每个保留最近 200 行。
func FetchMultiPodLogs(ctx context.Context, client k8s.ClusterClient, pods []*corev1.Pod) (string, error) {
	results := make([]domain.LogResult, min(len(pods), 12))
	var wg sync.WaitGroup
	for i, pod := range pods[:len(results)] {
		wg.Go(func() {
			container := ""
			if len(pod.Spec.Containers) > 0 {
				container = pod.Spec.Containers[0].Name
			}
			results[i].Source = pod.Name
			results[i].Text, results[i].Err = ReadContainerLogs(ctx, client, pod.Namespace, pod.Name, container, domain.LogFetchOpts{Tail: 200, Timestamps: true})
		})
	}
	wg.Wait()
	text, err := domain.MergeLogs(results)
	if text != "" {
		text += "\n"
	}
	return text, err
}
