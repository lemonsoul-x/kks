package k8s

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	netv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
)

// Mock 提供一套逼真的模拟集群数据，供无真实集群环境下的开发与演示。
// 它实现 ClusterClient 接口，因此 UI 层无需感知数据来自 mock 还是真实集群。
type Mock struct {
	cfg    Config
	client kubernetes.Interface
	now    time.Time
}

// NewMock 构造一个模拟集群，包含若干命名空间、节点与 Pod。
func NewMock() *Mock {
	return NewMockCluster("mock-cluster")
}

// NewMockCluster 构造指定名称的模拟集群。
// 用于演示多集群切换：不同 context 名对应不同规模的模拟数据。
func NewMockCluster(name string) *Mock {
	now := time.Now()
	ns := func(name string, active corev1.NamespacePhase) *corev1.Namespace {
		return &corev1.Namespace{
			ObjectMeta: metav1.ObjectMeta{Name: name, CreationTimestamp: metav1.NewTime(now.Add(-24 * time.Hour))},
			Status:     corev1.NamespaceStatus{Phase: active},
		}
	}
	objs := []runtime.Object{
		ns("default", corev1.NamespaceActive),
		ns("kube-system", corev1.NamespaceActive),
		ns("orders", corev1.NamespaceActive),
		ns("payments", corev1.NamespaceActive),
		ns("web", corev1.NamespaceTerminating),

		&corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: "api-gateway", Namespace: "default"}, Spec: corev1.ServiceSpec{Selector: map[string]string{"app": "api-gateway"}, Ports: []corev1.ServicePort{{Name: "http", Port: 80, TargetPort: intstr.FromInt32(8080)}}}},
		&discoveryv1.EndpointSlice{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "api-gateway-demo",
				Namespace: "default",
				Labels:    map[string]string{"kubernetes.io/service-name": "api-gateway"},
			},
			AddressType: discoveryv1.AddressTypeIPv4,
			Ports:       []discoveryv1.EndpointPort{{Name: &[]string{"http"}[0], Port: &[]int32{8080}[0], Protocol: &[]corev1.Protocol{corev1.ProtocolTCP}[0]}},
			Endpoints: []discoveryv1.Endpoint{
				{Addresses: []string{"10.42.1.12"}, Conditions: discoveryv1.EndpointConditions{Ready: &[]bool{true}[0]}, NodeName: &[]string{"node-01"}[0], TargetRef: &corev1.ObjectReference{Kind: "Pod", Namespace: "default", Name: "api-gateway-7d9f8c5b6d-4xh2q"}},
				{Addresses: []string{"10.42.2.18"}, Conditions: discoveryv1.EndpointConditions{Ready: &[]bool{true}[0]}, NodeName: &[]string{"node-02"}[0], TargetRef: &corev1.ObjectReference{Kind: "Pod", Namespace: "default", Name: "api-gateway-7d9f8c5b6d-8kt3w"}},
				{Addresses: []string{"10.42.3.25"}, Conditions: discoveryv1.EndpointConditions{Ready: &[]bool{false}[0]}, NodeName: &[]string{"node-03"}[0], TargetRef: &corev1.ObjectReference{Kind: "Pod", Namespace: "default", Name: "api-gateway-7d9f8c5b6d-2xq9d"}},
			},
		},
		&netv1.Ingress{ObjectMeta: metav1.ObjectMeta{Name: "api-gateway", Namespace: "default"}, Spec: netv1.IngressSpec{DefaultBackend: &netv1.IngressBackend{Service: &netv1.IngressServiceBackend{Name: "api-gateway", Port: netv1.ServiceBackendPort{Number: 80}}}}},
		&appsv1.ReplicaSet{
			ObjectMeta: metav1.ObjectMeta{
				Name:              "api-gateway-7d9f8c5b6d",
				Namespace:         "default",
				CreationTimestamp: metav1.NewTime(now.Add(-3 * time.Hour)),
				Annotations:       map[string]string{"deployment.kubernetes.io/revision": "2", "kubernetes.io/change-cause": "upgrade gateway to v1.4.2"},
				OwnerReferences:   []metav1.OwnerReference{{Kind: "Deployment", Name: "api-gateway", APIVersion: "apps/v1", Controller: &[]bool{true}[0]}},
			},
			Spec: appsv1.ReplicaSetSpec{
				Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: "registry.local/api-gateway:v1.4.2"}}}},
			},
			Status: appsv1.ReplicaSetStatus{Replicas: 3, ReadyReplicas: 2},
		},
		&appsv1.ReplicaSet{
			ObjectMeta: metav1.ObjectMeta{
				Name:              "api-gateway-5a8b7c4d3e",
				Namespace:         "default",
				CreationTimestamp: metav1.NewTime(now.Add(-26 * time.Hour)),
				Annotations:       map[string]string{"deployment.kubernetes.io/revision": "1", "kubernetes.io/change-cause": "initial deploy v1.4.0"},
				OwnerReferences:   []metav1.OwnerReference{{Kind: "Deployment", Name: "api-gateway", APIVersion: "apps/v1", Controller: &[]bool{true}[0]}},
			},
			Spec: appsv1.ReplicaSetSpec{
				Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: "registry.local/api-gateway:v1.4.0"}}}},
			},
			Status: appsv1.ReplicaSetStatus{Replicas: 0, ReadyReplicas: 0},
		},
		&appsv1.ReplicaSet{ObjectMeta: metav1.ObjectMeta{Name: "orders-worker-3b2c8f", Namespace: "orders", OwnerReferences: []metav1.OwnerReference{{Kind: "Deployment", Name: "orders-worker", APIVersion: "apps/v1", Controller: &[]bool{true}[0]}}}},
		&appsv1.ReplicaSet{ObjectMeta: metav1.ObjectMeta{Name: "web-frontend-5k1qx", Namespace: "web", OwnerReferences: []metav1.OwnerReference{{Kind: "Deployment", Name: "web-frontend", APIVersion: "apps/v1", Controller: &[]bool{true}[0]}}}},
		&appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{
				Name:              "api-gateway",
				Namespace:         "default",
				CreationTimestamp: metav1.NewTime(now.Add(-26 * time.Hour)),
				Annotations:       map[string]string{"deployment.kubernetes.io/revision": "2"},
				Labels:            map[string]string{"app": "api-gateway"},
			},
			Spec: appsv1.DeploymentSpec{
				Replicas: &[]int32{3}[0],
				Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "api-gateway"}},
				Strategy: appsv1.DeploymentStrategy{Type: appsv1.RollingUpdateDeploymentStrategyType},
				Template: corev1.PodTemplateSpec{
					ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "api-gateway"}},
					Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: "registry.local/api-gateway:v1.4.2"}}},
				},
			},
			Status: appsv1.DeploymentStatus{Replicas: 3, UpdatedReplicas: 3, ReadyReplicas: 2, AvailableReplicas: 2},
		},
		&appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{
				Name:              "orders-worker",
				Namespace:         "orders",
				CreationTimestamp: metav1.NewTime(now.Add(-12 * time.Hour)),
				Annotations:       map[string]string{"deployment.kubernetes.io/revision": "1"},
				Labels:            map[string]string{"app": "orders-worker"},
			},
			Spec: appsv1.DeploymentSpec{
				Replicas: &[]int32{2}[0],
				Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "orders-worker"}},
				Strategy: appsv1.DeploymentStrategy{Type: appsv1.RollingUpdateDeploymentStrategyType},
				Template: corev1.PodTemplateSpec{
					ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "orders-worker"}},
					Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: "registry.local/orders-worker:v2.1.0"}}},
				},
			},
			Status: appsv1.DeploymentStatus{Replicas: 2, UpdatedReplicas: 2, ReadyReplicas: 2, AvailableReplicas: 2},
		},
		&appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{
				Name:              "web-frontend",
				Namespace:         "web",
				CreationTimestamp: metav1.NewTime(now.Add(-8 * time.Hour)),
				Annotations:       map[string]string{"deployment.kubernetes.io/revision": "1"},
				Labels:            map[string]string{"app": "web-frontend"},
			},
			Spec: appsv1.DeploymentSpec{
				Replicas: &[]int32{2}[0],
				Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "web-frontend"}},
				Strategy: appsv1.DeploymentStrategy{Type: appsv1.RollingUpdateDeploymentStrategyType},
				Template: corev1.PodTemplateSpec{
					ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "web-frontend"}},
					Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: "registry.local/web-frontend:v3.0.1"}}},
				},
			},
			Status: appsv1.DeploymentStatus{Replicas: 2, UpdatedReplicas: 2, ReadyReplicas: 1, AvailableReplicas: 1},
		},

		node("node-01", "control-plane", true, 1),
		node("node-02", "worker", true, 2),
		node("node-03", "worker", true, 3),
		node("node-04", "worker", false, 4),

		pod("api-gateway-7d9f8c5b6d-4xh2q", "default", "Running", 0, now.Add(-3*time.Hour),
			app("api-gateway"), ownerRS(), configRefs("api-gateway-config", "api-gateway-creds")),
		pod("api-gateway-7d9f8c5b6d-8kt3w", "default", "Running", 0, now.Add(-3*time.Hour),
			app("api-gateway"), ownerRS(), configRefs("api-gateway-config", "api-gateway-creds")),
		pod("api-gateway-7d9f8c5b6d-2xq9d", "default", "CrashLoopBackOff", 14, now.Add(-2*time.Hour),
			app("api-gateway"), ownerRS(), configRefs("api-gateway-config", "api-gateway-creds")),
		pod("orders-worker-3b2c8f-5k1zx", "orders", "Running", 0, now.Add(-1*time.Hour),
			app("orders-worker"), ownerRS()),
		pod("orders-worker-3b2c8f-9dl4q", "orders", "Running", 0, now.Add(-1*time.Hour),
			app("orders-worker"), ownerRS()),
		pod("payments-db-0", "payments", "Running", 0, now.Add(-5*time.Hour),
			app("payments-db"), ownerSTS(), resEqual("2", "4Gi"), configRefs("payments-db-config", "payments-db-creds"),
			ports(corev1.ContainerPort{Name: "pg", ContainerPort: 5432, Protocol: corev1.ProtocolTCP}),
			nodeSelector(map[string]string{"disktype": "ssd"}),
			annotations(map[string]string{"prometheus.io/scrape": "true", "prometheus.io/port": "5432"})),
		pod("web-frontend-5k1qx-77b2m", "web", "Pending", 0, now.Add(-15*time.Minute),
			app("web-frontend"), ownerRS()),
		pod("web-frontend-5k1qx-9c2dp", "web", "Running", 2, now.Add(-4*time.Hour),
			app("web-frontend"), ownerRS(),
			ports(corev1.ContainerPort{Name: "http", ContainerPort: 3000, Protocol: corev1.ProtocolTCP})),
		pod("coredns-7d9f8-abc12", "kube-system", "Running", 0, now.Add(-10*time.Hour),
			app("coredns"), ownerRS(), prio("system-cluster-critical", 2000000000),
			ports(
				corev1.ContainerPort{Name: "dns", ContainerPort: 53, Protocol: corev1.ProtocolUDP},
				corev1.ContainerPort{Name: "metrics", ContainerPort: 9153, Protocol: corev1.ProtocolTCP},
			),
			tolerations(
				corev1.Toleration{Key: "node.kubernetes.io/not-ready", Operator: corev1.TolerationOpExists, Effect: corev1.TaintEffectNoExecute, TolerationSeconds: &[]int64{300}[0]},
				corev1.Toleration{Key: "node.kubernetes.io/unreachable", Operator: corev1.TolerationOpExists, Effect: corev1.TaintEffectNoExecute, TolerationSeconds: &[]int64{300}[0]},
			)),
		pod("data-migrate-job-x7d2p", "default", "Succeeded", 0, now.Add(-8*time.Hour),
			app("data-migrate-job"), ownerJob(), restartPolicy(corev1.RestartPolicyNever), ports(), initWait()),

		event("api-gateway-7d9f8c5b6d-2xq9d", "default", "Warning", "Liveness probe failed: HTTP 500", now.Add(-2*time.Minute)),
		event("orders-worker-3b2c8f-5k1zx", "orders", "Normal", "Scaled replica set to 3", now.Add(-5*time.Minute)),
		event("payments-db-0", "payments", "Normal", "Container started", now.Add(-11*time.Minute)),
		event("web-frontend-5k1qx-9c2dp", "web", "Error", "Back-off restarting container", now.Add(-14*time.Minute)),
		event("api-gateway-7d9f8c5b6d-2xq9d", "default", "Warning", "Unhealthy: restarting (CrashLoopBackOff)", now.Add(-1*time.Minute)),
	}
	return &Mock{
		cfg: Config{
			Name:      name,
			Host:      "https://127.0.0.1:6443",
			Namespace: "default",
		},
		client: fake.NewClientset(objs...),
		now:    now,
	}
}

// MockManager 提供一组模拟集群，用于在没有真实 kubeconfig 时演示
// 集群选择与切换交互。它镜像真实 Manager 的能力。
type MockManager struct {
	clusters []Cluster
	current  string
}

// NewMockManager 构造含多个模拟集群的管理器。
func NewMockManager() *MockManager {
	names := []string{"prod-eu-01", "staging-us-02", "dev-local"}
	clusters := make([]Cluster, 0, len(names))
	for i, n := range names {
		clusters = append(clusters, Cluster{
			Name:      n,
			Server:    fmt.Sprintf("https://10.0.%d.1:6443", i+1),
			Namespace: "default",
			Current:   i == 0,
		})
	}
	return &MockManager{clusters: clusters, current: names[0]}
}

// ListClusters 返回模拟集群列表。
func (m *MockManager) ListClusters() ([]Cluster, error) {
	out := make([]Cluster, len(m.clusters))
	copy(out, m.clusters)
	return out, nil
}

// Load 加载当前选中的模拟集群。
func (m *MockManager) Load() (ClusterClient, error) {
	return NewMockCluster(m.current), nil
}

// Context 返回当前选中的 context 名。
func (m *MockManager) Context() string { return m.current }

// SetContext 切换当前 context。
func (m *MockManager) SetContext(name string) { m.current = name }

func event(name, ns, typ, msg string, at time.Time) *corev1.Event {
	return &corev1.Event{
		ObjectMeta: metav1.ObjectMeta{
			Name:      fmt.Sprintf("%s.%x", name, at.UnixNano()),
			Namespace: ns,
		},
		InvolvedObject: corev1.ObjectReference{
			Name:      name,
			Namespace: ns,
			Kind:      "Pod",
		},
		Type:          typ,
		Reason:        typ,
		Message:       msg,
		LastTimestamp: metav1.NewTime(at),
	}
}

func node(name, role string, ready bool, idx int) *corev1.Node {
	cond := corev1.ConditionFalse
	if ready {
		cond = corev1.ConditionTrue
	}
	return &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{
			Name:   name,
			Labels: map[string]string{"node-role.kubernetes.io/" + role: ""},
		},
		Status: corev1.NodeStatus{
			Conditions: []corev1.NodeCondition{{
				Type:   corev1.NodeReady,
				Status: cond,
			}},
			NodeInfo: corev1.NodeSystemInfo{KubeletVersion: "v1.31.2"},
			Addresses: []corev1.NodeAddress{{
				Type:    corev1.NodeInternalIP,
				Address: fmt.Sprintf("10.0.1.%d", idx),
			}},
			Allocatable: corev1.ResourceList{
				corev1.ResourceCPU:    resource.MustParse("8"),
				corev1.ResourceMemory: resource.MustParse("32Gi"),
			},
		},
	}
}

// podOpt 在造好一个 mock Pod 后补充因 Pod 而异的字段：归属、端口、调度参数。
type podOpt func(*corev1.Pod)

// app 打上 app 标签——真实集群里的 Pod 几乎都有。
func app(name string) podOpt {
	return func(p *corev1.Pod) { p.Labels = map[string]string{"app": name} }
}

// ownerRS 把 Pod 标注为 ReplicaSet（Deployment 造的）：RS 名按惯例去掉最后一段。
func ownerRS() podOpt {
	return func(p *corev1.Pod) {
		p.OwnerReferences = []metav1.OwnerReference{{
			APIVersion: "apps/v1", Kind: "ReplicaSet",
			Name: p.Name[:strings.LastIndex(p.Name, "-")],
		}}
	}
}

// ownerSTS 把 Pod 标注为 StatefulSet 的成员（Pod 名去掉序号就是 STS 名）。
func ownerSTS() podOpt {
	return func(p *corev1.Pod) {
		p.OwnerReferences = []metav1.OwnerReference{{
			APIVersion: "apps/v1", Kind: "StatefulSet",
			Name: p.Name[:strings.LastIndex(p.Name, "-")],
		}}
	}
}

// ownerJob 把 Pod 标注为 Job 的执行产物。
func ownerJob() podOpt {
	return func(p *corev1.Pod) {
		p.OwnerReferences = []metav1.OwnerReference{{
			APIVersion: "batch/v1", Kind: "Job",
			Name: p.Name[:strings.LastIndex(p.Name, "-")],
		}}
	}
}

// ports 替换默认端口（传空则没有端口，比如跑批任务）。
func ports(p ...corev1.ContainerPort) podOpt {
	return func(pd *corev1.Pod) { pd.Spec.Containers[0].Ports = p }
}

// resEqual 把容器的请求和上限设成一样（Guaranteed 档）。
func resEqual(cpu, mem string) podOpt {
	return func(pd *corev1.Pod) {
		pd.Spec.Containers[0].Resources = corev1.ResourceRequirements{
			Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse(cpu), corev1.ResourceMemory: resource.MustParse(mem)},
			Limits:   corev1.ResourceList{corev1.ResourceCPU: resource.MustParse(cpu), corev1.ResourceMemory: resource.MustParse(mem)},
		}
	}
}

func restartPolicy(rp corev1.RestartPolicy) podOpt {
	return func(p *corev1.Pod) { p.Spec.RestartPolicy = rp }
}

func nodeSelector(m map[string]string) podOpt {
	return func(p *corev1.Pod) { p.Spec.NodeSelector = m }
}

func annotations(m map[string]string) podOpt {
	return func(p *corev1.Pod) { p.Annotations = m }
}

func prio(class string, v int32) podOpt {
	return func(p *corev1.Pod) { p.Spec.PriorityClassName, p.Spec.Priority = class, &v }
}

func tolerations(ts ...corev1.Toleration) podOpt {
	return func(p *corev1.Pod) { p.Spec.Tolerations = ts }
}

// configRefs 挂一个 ConfigMap、让环境变量引用一个 Secret——真实集群里最常见的两种配置来源。
// 另带一个直接写值的变量，覆盖「不引用任何来源」的情况。
func configRefs(configMap, secret string) podOpt {
	return func(p *corev1.Pod) {
		p.Spec.Volumes = []corev1.Volume{{Name: "config", VolumeSource: corev1.VolumeSource{
			ConfigMap: &corev1.ConfigMapVolumeSource{LocalObjectReference: corev1.LocalObjectReference{Name: configMap}},
		}}}
		p.Spec.Containers[0].VolumeMounts = []corev1.VolumeMount{{Name: "config", MountPath: "/etc/app"}}
		p.Spec.Containers[0].Env = []corev1.EnvVar{
			{Name: "LOG_LEVEL", Value: "info"},
			{Name: "DB_PASSWORD", ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{
				LocalObjectReference: corev1.LocalObjectReference{Name: secret}, Key: "password",
			}}},
		}
	}
}

// httpProbe 是业务容器常见的 HTTP 探针，走容器的 8080 端口。
func httpProbe(path string) *corev1.Probe {
	return &corev1.Probe{ProbeHandler: corev1.ProbeHandler{HTTPGet: &corev1.HTTPGetAction{Path: path, Port: intstr.FromInt32(8080)}}}
}

// initWait 给 Pod 加一个跑完的 init 容器（等数据库就绪那种）。
func initWait() podOpt {
	return func(p *corev1.Pod) {
		p.Spec.InitContainers = append(p.Spec.InitContainers, corev1.Container{
			Name:    "wait-for-db",
			Image:   "registry.local/busybox:1.36",
			Command: []string{"sh", "-c", "until nc -z payments-db 5432; do sleep 2; done"},
		})
		at := metav1.NewTime(p.CreationTimestamp.Time)
		p.Status.InitContainerStatuses = []corev1.ContainerStatus{{
			Name:  "wait-for-db",
			Image: "registry.local/busybox:1.36",
			Ready: true,
			State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{
				Reason: "Completed", ExitCode: 0, StartedAt: at, FinishedAt: at,
			}},
		}}
	}
}

// podIPs 按名字稳定地编一个 Pod IP；主机 IP 对应所在节点的地址。
func podIPs(name, node string) (podIP, hostIP string) {
	hostIP = "10.0.1.1"
	if idx, err := strconv.Atoi(strings.TrimPrefix(node, "node-")); err == nil {
		hostIP = fmt.Sprintf("10.0.1.%d", idx)
	}
	h := 0
	for _, b := range name {
		h += int(b)
	}
	return fmt.Sprintf("10.42.%d.%d", h%16, 1+h%200), hostIP
}

// qosOf 按真实规则算服务质量档：所有容器请求=上限 → Guaranteed；
// 没有任何请求 → BestEffort；否则 Burstable。
// ponytail: 近似规则（不看 init 容器权重和临时存储），够 mock 用。
func qosOf(spec corev1.PodSpec) corev1.PodQOSClass {
	all, noReq := true, true
	for _, ct := range append(append([]corev1.Container{}, spec.Containers...), spec.InitContainers...) {
		if len(ct.Resources.Requests) > 0 {
			noReq = false
		}
		for name, q := range ct.Resources.Requests {
			if l, ok := ct.Resources.Limits[name]; !ok || l.Cmp(q) != 0 {
				all = false
			}
		}
		for name := range ct.Resources.Limits {
			if _, ok := ct.Resources.Requests[name]; !ok {
				all = false
			}
		}
	}
	switch {
	case noReq:
		return corev1.PodQOSBestEffort
	case all:
		return corev1.PodQOSGuaranteed
	default:
		return corev1.PodQOSBurstable
	}
}

func pod(name, ns, phase string, restarts int32, since time.Time, opts ...podOpt) *corev1.Pod {
	// 容器状态：Running → 运行中；Pending → ContainerCreating；Succeeded → 跑完的 Job；
	// 其余参数是容器的等待原因（CrashLoopBackOff 等）。等待中的 Pod 阶段仍是 Pending，
	// 和真实集群一致。
	var state corev1.ContainerState
	running, crashing := false, false
	switch phase {
	case "Running":
		running = true
		state = corev1.ContainerState{Running: &corev1.ContainerStateRunning{StartedAt: metav1.NewTime(since)}}
	case "Pending":
		state = corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{
			Reason:  "ContainerCreating",
			Message: "Pulling image " + name + ":v1",
		}}
	case "Succeeded":
		state = corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{
			Reason:   "Completed",
			ExitCode: 0,
		}}
	default:
		crashing = true
		state = corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{
			Reason:  phase,
			Message: "back-off 5m0s restarting failed container",
		}}
		phase = string(corev1.PodPending)
	}
	// 状况：Running 全 True；其余卡在 ContainersReady/Ready。
	// 崩溃循环的 Ready 带上原因——排查时比光秃秃的 False 有用。
	okOrNot := corev1.ConditionFalse
	if running {
		okOrNot = corev1.ConditionTrue
	}
	conds := []corev1.PodCondition{
		{Type: corev1.PodScheduled, Status: corev1.ConditionTrue, LastTransitionTime: metav1.NewTime(since)},
		{Type: corev1.PodInitialized, Status: corev1.ConditionTrue, LastTransitionTime: metav1.NewTime(since)},
		{Type: corev1.ContainersReady, Status: okOrNot, LastTransitionTime: metav1.NewTime(since)},
		{Type: corev1.PodReady, Status: okOrNot, LastTransitionTime: metav1.NewTime(since)},
	}
	if crashing {
		conds[3].Reason = "ContainersNotReady"
		conds[3].Message = "containers with unready status: [app]"
	}
	// 重启过的容器才有「上次终止」；崩溃循环的详情页靠它给出原因和退出码。
	var last corev1.ContainerState
	if crashing {
		last = corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{
			Reason: "Error", ExitCode: 1, FinishedAt: metav1.NewTime(time.Now().Add(-3 * time.Minute)),
			Message: "FATAL unable to reach upstream auth, exiting",
		}}
	}
	// 启动时间：容器真正跑起来过才有。
	var started *metav1.Time
	if running || phase == "Succeeded" || crashing {
		t := metav1.NewTime(since)
		started = &t
	}
	pip, hip := podIPs(name, nodeForName(name))
	p := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:              name,
			Namespace:         ns,
			CreationTimestamp: metav1.NewTime(since),
		},
		Spec: corev1.PodSpec{
			NodeName: nodeForName(name),
			Containers: []corev1.Container{{
				Name:           "app",
				Image:          "registry.local/" + name + ":v1",
				LivenessProbe:  httpProbe("/healthz"),
				ReadinessProbe: httpProbe("/ready"),
				Ports: []corev1.ContainerPort{{
					Name: "http", ContainerPort: 8080, Protocol: corev1.ProtocolTCP,
				}},
				Resources: corev1.ResourceRequirements{
					Requests: corev1.ResourceList{
						corev1.ResourceCPU:    resource.MustParse("100m"),
						corev1.ResourceMemory: resource.MustParse("128Mi"),
					},
					Limits: corev1.ResourceList{
						corev1.ResourceCPU:    resource.MustParse("500m"),
						corev1.ResourceMemory: resource.MustParse("512Mi"),
					},
				},
			}},
			ServiceAccountName:            "default",
			RestartPolicy:                 corev1.RestartPolicyAlways,
			SchedulerName:                 "default-scheduler",
			DNSPolicy:                     corev1.DNSClusterFirst,
			TerminationGracePeriodSeconds: &[]int64{30}[0],
		},
		Status: corev1.PodStatus{
			Phase:      corev1.PodPhase(phase),
			StartTime:  started,
			PodIP:      pip,
			HostIP:     hip,
			Conditions: conds,
			ContainerStatuses: []corev1.ContainerStatus{{
				Name:                 "app",
				RestartCount:         restarts,
				Ready:                running,
				Image:                "registry.local/" + name + ":v1",
				State:                state,
				LastTerminationState: last,
			}},
		},
	}
	for _, o := range opts {
		o(p)
	}
	p.Status.QOSClass = qosOf(p.Spec)
	return p
}

// nodeForName 根据 Pod 名稳定地分配一个节点名，使详情页展示更真实。
func nodeForName(name string) string {
	nodes := []string{"node-01", "node-02", "node-03"}
	h := 0
	for _, b := range name {
		h += int(b)
	}
	return nodes[h%len(nodes)]
}

func (m *Mock) Config() Config                   { return m.cfg }
func (m *Mock) Kubernetes() kubernetes.Interface { return m.client }
func (m *Mock) Close()                           {}

// PodLogs 返回一段模拟日志，模拟一个崩溃循环的网关容器。
func (m *Mock) PodLogs(ctx context.Context, ns, name string, opts PodLogsOptions) (io.ReadCloser, error) {
	if opts.Previous {
		prev := []string{
			"[16:15:10.102] INFO  starting gateway server (previous instance)",
			"[16:15:11.420] WARN  upstream auth TLS handshake timeout after 1000ms",
			"[16:15:12.885] ERROR panic: nil pointer dereference in auth.VerifyToken",
			"[16:15:12.886] FATAL process exiting with code 1",
		}
		return io.NopCloser(strings.NewReader(strings.Join(prev, "\n") + "\n")), nil
	}
	lines := []string{
		"[16:20:01.541] WARN  upstream auth service unhealthy, retrying...",
		"[16:20:01.650] INFO  loading config from /etc/gateway/config.yaml",
		"[16:20:01.774] INFO  starting gateway server on :8080",
		"[16:20:01.902] ERROR dial tcp 10.42.3.18:9090: connect: connection refused",
		"[16:20:02.310] INFO  registered health endpoint /healthz",
		"[16:20:02.887] WARN  upstream auth service unhealthy, retrying...",
		"[16:20:02.994] INFO  loading config from /etc/gateway/config.yaml",
		"[16:20:03.118] INFO  starting gateway server on :8080",
		"[16:20:03.221] ERROR dial tcp 10.42.3.18:9090: connect: connection refused",
		"[16:20:03.440] FATAL unable to reach upstream auth, exiting",
	}
	return io.NopCloser(strings.NewReader(strings.Join(lines, "\n") + "\n")), nil
}

// PodYAML 返回 Pod 的 YAML 清单：和真实集群一样取完整对象再序列化，
// 这样演示数据里的 YAML 和概览页看到的是同一个 Pod。
func (m *Mock) PodYAML(ctx context.Context, ns, name string) (string, error) {
	return PodYAML(ctx, m, ns, name)
}
