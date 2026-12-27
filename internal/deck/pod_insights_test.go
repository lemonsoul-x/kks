package deck

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	corev1 "k8s.io/api/core/v1"

	"kks/internal/domain"
	"kks/internal/k8s"
	"kks/internal/ui/kit"
)

func TestPodInsightTabs(t *testing.T) {
	a := newApp()
	a.ensurePods(nil)
	a.router = ui.NewRouter("/pod/default/api-gateway-7d9f8c5b6d-4xh2q")
	tt := ui.NewTester(a.view, 1180, 760)
	click := func(s string) {
		t.Helper()
		if err := tt.Click(s); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
		tt.Frame()
	}
	click("查看日志")
	if a.logContainer != "app" || a.detailTab != 2 {
		t.Fatal(a.logContainer, a.detailTab)
	}
	click("审计")
	if !tt.HasText("读取日志") {
		t.Fatal(tt.Texts())
	}
	click("指标")
	for _, s := range []string{"CPU 用量", "内存用量", "累计重启", "网络吞吐"} {
		if !tt.HasText(s) {
			t.Fatal(tt.Texts())
		}
	}
	shot(t, tt, true, shotPath("kks-detail-metrics.png"))
	a.detailTab = 0
	tt.Frame()
	tt.Advance(time.Second)
	click("进入终端")
	if !tt.HasText("演示集群不支持终端连接") || a.shell.term != nil {
		t.Fatal(tt.Texts())
	}
}

func TestPodMissingStatus(t *testing.T) {
	a := newApp()
	a.ensurePods(nil)
	pod := &a.Pods[0]
	pod.Status.ContainerStatuses = nil
	a.router = ui.NewRouter("/pod/" + domain.PodKey(pod))
	tt := ui.NewTester(a.view, 900, 650)
	if !tt.HasText(pod.Spec.Containers[0].Image) || !tt.HasText("等待上报") {
		t.Fatal(tt.Texts())
	}
	shot(t, tt, false, shotPath("kks-detail-narrow.png"))
}

func TestPodTrendIdentity(t *testing.T) {
	a := newApp()
	a.ensurePods(nil)
	for i := range a.Pods {
		pod := &a.Pods[i]
		key := domain.PodKey(pod)
		if len(a.trends[key]) == 0 {
			continue
		}
		now := time.Now()
		a.capturePodMetrics(now.Add(time.Minute))
		if len(a.trends[key]) != 2 {
			t.Fatal(a.trends[key])
		}
		pod.UID = "replaced"
		a.capturePodMetrics(now.Add(2 * time.Minute))
		if len(a.trends[key]) != 1 {
			t.Fatal("同名重建不应沿用历史")
		}
		return
	}
	t.Fatal("缺少演示指标")
}

// TestPodDetailCardAlignment 验证 Pod 详情页所有双列卡片左右边线与中缝严格对齐、
// 概况 4 列上下对齐，以及多容器（1 按钮 vs 2 按钮）子卡片内各列垂直对齐。
func TestPodDetailCardAlignment(t *testing.T) {
	a := newApp()
	a.ensurePods(nil)
	// 给第一个运行中的 Pod 补一个已完成的 init 容器，构造「1 按钮 + 2 按钮」多容器场景。
	var target *corev1.Pod
	for i := range a.Pods {
		if a.Pods[i].Name == "api-gateway-7d9f8c5b6d-4xh2q" {
			target = &a.Pods[i]
			break
		}
	}
	if target == nil {
		t.Fatal("缺少目标演示 Pod")
	}
	target.Namespace = "prod-ns"
	target.Spec.InitContainers = []corev1.Container{{
		Name:  "init-loader",
		Image: "busybox:1.36",
		Ports: []corev1.ContainerPort{{ContainerPort: 9090, Protocol: corev1.ProtocolTCP}},
	}}
	target.Status.InitContainerStatuses = []corev1.ContainerStatus{{
		Name:         "init-loader",
		Image:        "busybox:1.36",
		RestartCount: 1,
		State:        corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{ExitCode: 0, Reason: "Completed"}},
	}}
	// 主容器设为未就绪，避免与概况卡片里的「就绪」字段重名。
	if len(target.Status.ContainerStatuses) > 0 {
		target.Status.ContainerStatuses[0].Ready = false
	}

	// 收起侧边栏文字，避免 tt.Find 命中侧栏中的「资源」「节点」「命名空间」。
	a.sidebarCollapsed = true
	a.router = ui.NewRouter("/pod/" + domain.PodKey(target))
	tt := ui.NewTester(a.view, 1440, 1200)
	tt.Advance(time.Second)
	tt.Frame()

	find := func(label string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("未找到 %q", label)
		}
		return r
	}

	// 1. 左侧卡片（概况、容器、Pod 状态条件、卷与配置）左边缘严格对齐。
	facts := find("概况")
	for _, title := range []string{"容器", "Pod 状态条件", "卷与配置"} {
		if r := find(title); r.X != facts.X {
			t.Errorf("左列卡片 %q X=%.1f，与概况 %.1f 未对齐", title, r.X, facts.X)
		}
	}

	// 2. 右侧卡片（资源、所属控制器与元数据、调度）左边缘严格对齐，中缝贯通整页。
	res := find("资源")
	for _, title := range []string{"所属控制器与元数据", "调度"} {
		if r := find(title); r.X != res.X {
			t.Errorf("右列卡片 %q X=%.1f，与资源 %.1f 未对齐", title, r.X, res.X)
		}
	}

	// 3. 概况卡片内 3×4 列严格垂直对齐（第 1、4 列避开侧边栏图标 Label 重名，改用单元格内容定位；
	// factLink 按钮带 -4pt 水平外边距，文字起点在 Button.X+4）。
	if nodeBtn, ip, phase := find(target.Spec.NodeName), find("Pod IP"), find("Pod 阶段"); nodeBtn.X+4 != ip.X || ip.X != phase.X || ip.X != facts.X {
		t.Errorf("概况第 1 列未对齐：node=%.1f ip=%.1f phase=%.1f title=%.1f", nodeBtn.X+4, ip.X, phase.X, facts.X)
	}
	for _, col := range [][3]string{
		{"就绪", "节点 IP", "服务账号"},
		{"重启次数", "服务质量等级（QoS）", "重启策略"},
		{"创建时间", "启动时间", target.Namespace},
	} {
		r0, r1, r2 := find(col[0]), find(col[1]), find(col[2])
		if r0.X != r1.X || r0.X != r2.X {
			t.Errorf("概况列 %v X 未对齐：%.1f / %.1f / %.1f", col, r0.X, r1.X, r2.X)
		}
	}

	// 4. 多容器子卡片中，init 容器（1 个按钮、已完成）与主容器（2 个按钮、就绪）的列应严格对齐。
	initTitle := find("init-loader")
	appTitle := find("app")
	if initTitle.X != appTitle.X {
		t.Errorf("容器名称左边缘未对齐：init=%.1f app=%.1f", initTitle.X, appTitle.X)
	}
	initPort := find("9090/TCP")
	appPort := find("8080/TCP")
	if initPort.X != appPort.X {
		t.Errorf("多容器端口列未对齐：init=%.1f app=%.1f", initPort.X, appPort.X)
	}
	initRestart := find("重启 1")
	appRestart := find("重启 0")
	if initRestart.X+initRestart.W != appRestart.X+appRestart.W {
		t.Errorf("多容器重启列右边缘未对齐：init=%.1f app=%.1f", initRestart.X+initRestart.W, appRestart.X+appRestart.W)
	}
	initDone := find("已完成")
	appReady := find("未就绪")
	if initDone.X != appReady.X {
		t.Errorf("多容器就绪列未对齐：init=%.1f app=%.1f", initDone.X, appReady.X)
	}
}

type multiLogClient struct {
	k8s.ClusterClient
	logs map[string]string
	errs map[string]error
}

func (c *multiLogClient) PodLogs(_ context.Context, _, _ string, opts k8s.PodLogsOptions) (io.ReadCloser, error) {
	if err := c.errs[opts.Container]; err != nil {
		return nil, err
	}
	return io.NopCloser(strings.NewReader(c.logs[opts.Container])), nil
}

// TestPodAllContainersLogs 验证多容器 Pod 日志页提供「全部容器」汇总选项：
// 1. 默认汇总所有容器日志并按时间交错合并，单容器读取失败不影响其他容器；
// 2. 每行展示来源容器列，且复制格式带 [容器名] 前缀；
// 3. 支持按关键词搜索、按级别过滤（含 logfmt）以及切换单容器。
func TestPodAllContainersLogs(t *testing.T) {
	a := newApp()
	a.ensurePods(nil)
	var target *corev1.Pod
	for i := range a.Pods {
		if a.Pods[i].Name == "api-gateway-7d9f8c5b6d-4xh2q" {
			target = &a.Pods[i]
			break
		}
	}
	if target == nil {
		t.Fatal("缺少目标演示 Pod")
	}
	target.Spec.InitContainers = []corev1.Container{
		{Name: "init", Image: "argoexec:latest"},
		{Name: "minio-download", Image: "minio/mc:latest"},
	}
	target.Spec.Containers = []corev1.Container{
		{Name: "main", Image: "app:v1"},
		{Name: "wait", Image: "argoexec:latest"},
	}
	a.client = &multiLogClient{
		ClusterClient: a.client,
		logs: map[string]string{
			"init": "2026-12-25T02:33:40.100Z level=info msg=\"prepare workspace\"\n",
			"main": "2026-12-25T02:33:40.500Z level=error msg=\"upstream timeout\"\n",
			"wait": "2026-12-25T02:33:40.300Z level=info msg=\"waiting for main\"\n",
		},
		errs: map[string]error{
			"minio-download": errors.New("container is waiting to start"),
		},
	}

	a.router = ui.NewRouter("/pod/" + domain.PodKey(target))
	a.detailTab = 2
	tt := ui.NewTester(a.view, 1280, 800)
	tt.Advance(time.Second)
	tt.Frame()

	if a.logContainer != allLogContainers {
		t.Fatalf("多容器日志页应默认选中全部容器，实际 %q", a.logContainer)
	}
	for _, want := range []string{"全部容器", "init", "main", "wait", "prepare workspace", "upstream timeout", "waiting for main"} {
		if !tt.HasText(want) {
			t.Fatalf("汇总日志缺少 %q，实际文本：%v", want, tt.Texts())
		}
	}

	// 默认最新在前：main (0.500) 应在 wait (0.300) 上方，wait 应在 init (0.100) 上方。
	rMain, _ := tt.Find(`level=error msg="upstream timeout"`)
	rWait, _ := tt.Find(`level=info msg="waiting for main"`)
	rInit, _ := tt.Find(`level=info msg="prepare workspace"`)
	if !(rMain.Y < rWait.Y && rWait.Y < rInit.Y) {
		t.Errorf("汇总日志未按时间倒序排列：main=%.1f wait=%.1f init=%.1f", rMain.Y, rWait.Y, rInit.Y)
	}

	// logfmt 的 level=error 应命中「仅警告/错误」筛选。
	a.logLevel = 1
	tt.Frame()
	if !tt.HasText("upstream timeout") || tt.HasText("prepare workspace") {
		t.Errorf("仅警告/错误筛选未命中 logfmt error：%v", tt.Texts())
	}
	a.logLevel = 0

	// 复制格式化应带 [容器名] 前缀。
	copied := kit.FormatLogsForCopy([]string{"init\t[10:33:40.100] hello"}, true)
	if copied != "[init] [10:33:40.100] hello" {
		t.Errorf("汇总复制格式异常：%q", copied)
	}

	// 切换到单容器 init：仅显示 init 日志。
	a.logContainer = "init"
	a.logCache = podDetailCache{}
	tt.Frame()
	if !tt.HasText("prepare workspace") || tt.HasText("upstream timeout") {
		t.Errorf("切换单容器 init 后仍显示其他容器日志：%v", tt.Texts())
	}
}
