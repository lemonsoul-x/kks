package k8s

import corev1 "k8s.io/api/core/v1"

// PodStatusText 仅用于展示。筛选和阶段统计仍使用原始 phase。
func PodStatusText(p *corev1.Pod) string {
	s := &p.Status
	if p.DeletionTimestamp != nil {
		return "Terminating"
	}
	switch s.Phase {
	case corev1.PodSucceeded:
		return "Completed"
	case corev1.PodFailed:
		if s.Reason != "" {
			return s.Reason
		}
		for _, group := range [][]corev1.ContainerStatus{s.InitContainerStatuses, s.ContainerStatuses} {
			for _, cs := range group {
				if t := cs.State.Terminated; t != nil && t.ExitCode != 0 && t.Reason != "" {
					return t.Reason
				}
			}
		}
		return "Failed"
	}
	// 初始化失败优先于业务容器的 PodInitializing，成功退出的初始化容器不参与判断。
	starting := ""
	if s.Phase == corev1.PodPending {
		for _, init := range s.InitContainerStatuses {
			if init.State.Running != nil && (init.Started == nil || !*init.Started || !restartableInit(p, init.Name)) {
				starting = "PodInitializing"
				break
			}
		}
	}
	for _, group := range [][]corev1.ContainerStatus{s.InitContainerStatuses, s.ContainerStatuses} {
		for _, cs := range group {
			if w := cs.State.Waiting; w != nil && w.Reason != "" {
				switch w.Reason {
				case "PodInitializing":
					starting = w.Reason
				case "ContainerCreating":
					if starting == "" {
						starting = w.Reason
					}
				default:
					return w.Reason
				}
			}
			if t := cs.State.Terminated; t != nil && t.ExitCode != 0 {
				if t.Reason != "" {
					return t.Reason
				}
				return "Error"
			}
		}
	}
	for _, cond := range s.Conditions {
		if cond.Type == corev1.PodScheduled && cond.Status == corev1.ConditionFalse && cond.Reason != "" {
			return cond.Reason
		}
		if cond.Type == corev1.PodInitialized && cond.Status == corev1.ConditionFalse && len(p.Spec.InitContainers) > 0 && p.Spec.NodeName != "" {
			starting = "PodInitializing"
		}
	}
	if starting != "" {
		return starting
	}
	if s.Phase == corev1.PodRunning {
		for _, cond := range s.Conditions {
			if cond.Type == corev1.PodReady && cond.Status != corev1.ConditionTrue {
				return "Not ready"
			}
		}
		if len(s.ContainerStatuses) < len(p.Spec.Containers) {
			return "Not ready"
		}
		for _, cs := range s.ContainerStatuses {
			if !cs.Ready {
				return "Not ready"
			}
		}
	}
	if s.Phase == "" {
		return "Pending"
	}
	return string(s.Phase)
}

// 常驻的初始化边车启动后仍在运行，不应挡住业务容器的创建状态。
func restartableInit(p *corev1.Pod, name string) bool {
	for _, init := range p.Spec.InitContainers {
		if init.Name == name {
			return init.RestartPolicy != nil && *init.RestartPolicy == corev1.ContainerRestartPolicyAlways
		}
	}
	return false
}
