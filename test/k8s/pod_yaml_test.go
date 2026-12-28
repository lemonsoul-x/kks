package k8s_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"kks/internal/k8s"
)

const sampleValidPodYAML = `apiVersion: v1
kind: Pod
metadata:
  name: web
  namespace: default
  labels:
    app: web
spec:
  restartPolicy: Always
  containers:
  - name: app
    image: nginx:1.27
    ports:
    - containerPort: 80
`

func TestPodYAMLIncludesTypeMeta(t *testing.T) {
	cc := fakeCluster(&corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "default"},
		Spec: corev1.PodSpec{
			Containers: []corev1.Container{{Name: "app", Image: "nginx:1.27"}},
		},
	})
	y, err := cc.PodYAML(context.Background(), "default", "web")
	if err != nil {
		t.Fatalf("PodYAML: %v", err)
	}
	for _, want := range []string{"apiVersion: v1", "kind: Pod", "name: web"} {
		if !strings.Contains(y, want) {
			t.Errorf("PodYAML 应包含 %q，实际:\n%s", want, y)
		}
	}
}

func TestEditablePodYAMLStripsReadOnlyNoise(t *testing.T) {
	raw := `apiVersion: v1
kind: Pod
metadata:
  name: web
  namespace: default
  managedFields:
  - manager: kubectl
    operation: Update
spec:
  containers:
  - name: app
    image: nginx:1.27
status:
  phase: Running
  podIP: 10.0.0.1
`
	got := k8s.EditablePodYAML(raw)
	if strings.Contains(got, "managedFields") || strings.Contains(got, "podIP") || strings.Contains(got, "phase: Running") {
		t.Fatalf("EditablePodYAML 应移除 managedFields 与 status，实际:\n%s", got)
	}
	for _, want := range []string{"apiVersion: v1", "kind: Pod", "name: web", "image: nginx:1.27"} {
		if !strings.Contains(got, want) {
			t.Errorf("EditablePodYAML 应保留 %q，实际:\n%s", want, got)
		}
	}
	if _, issues := k8s.ValidatePodYAML(got, "default", "web"); len(issues) > 0 {
		t.Fatalf("清理后的 YAML 应通过规范检查，实际错误：%v", issues)
	}
}

func TestValidatePodYAML(t *testing.T) {
	if pod, issues := k8s.ValidatePodYAML(sampleValidPodYAML, "default", "web"); len(issues) > 0 || pod == nil {
		t.Fatalf("合法 Pod YAML 应通过检查，实际：%v", issues)
	}

	cases := []struct {
		name string
		yaml string
		want string
	}{
		{"空内容", "   \n  ", "不能为空"},
		{"多文档", sampleValidPodYAML + "---\napiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cm\n", "单个 Pod"},
		{"语法错误", "apiVersion: v1\nkind: Pod\nmetadata:\n\tname: web\n", "不规范"},
		{"未知字段", "apiVersion: v1\nkind: Pod\nmetadata:\n  name: web\nspec:\n  containres:\n  - name: app\n    image: nginx\n", "unknown field"},
		{"缺少 apiVersion", "kind: Pod\nmetadata:\n  name: web\nspec:\n  containers:\n  - name: app\n    image: nginx\n", "apiVersion"},
		{"错误 kind", "apiVersion: v1\nkind: Deployment\nmetadata:\n  name: web\nspec:\n  containers:\n  - name: app\n    image: nginx\n", "kind 必须为 Pod"},
		{"修改 Pod 名称", strings.Replace(sampleValidPodYAML, "name: web", "name: other", 1), "metadata.name 不能修改"},
		{"修改命名空间", strings.Replace(sampleValidPodYAML, "namespace: default", "namespace: prod", 1), "metadata.namespace 不能修改"},
		{"非法标签值", strings.Replace(sampleValidPodYAML, "app: web", "app: invalid value!", 1), "metadata.labels"},
		{"无容器", "apiVersion: v1\nkind: Pod\nmetadata:\n  name: web\n  namespace: default\nspec:\n  containers: []\n", "至少需要包含一个容器"},
		{"容器缺镜像", strings.Replace(sampleValidPodYAML, "image: nginx:1.27", "image: \"\"", 1), "缺少必填字段 image"},
		{"重复容器名", "apiVersion: v1\nkind: Pod\nmetadata:\n  name: web\n  namespace: default\nspec:\n  containers:\n  - name: app\n    image: nginx\n  - name: app\n    image: busybox\n", "重复"},
		{"非法端口", strings.Replace(sampleValidPodYAML, "containerPort: 80", "containerPort: 70000", 1), "1–65535"},
		{"非法重启策略", strings.Replace(sampleValidPodYAML, "restartPolicy: Always", "restartPolicy: Sometimes", 1), "restartPolicy"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pod, issues := k8s.ValidatePodYAML(tc.yaml, "default", "web")
			if pod != nil || len(issues) == 0 {
				t.Fatalf("应拦截 %s，实际通过", tc.name)
			}
			joined := strings.Join(issues, "\n")
			if !strings.Contains(joined, tc.want) {
				t.Errorf("错误应包含 %q，实际：%s", tc.want, joined)
			}
		})
	}
}

func TestPrepareAndRunPodYAMLApply(t *testing.T) {
	origRunner := k8s.KubectlRunner
	t.Cleanup(func() { k8s.KubectlRunner = origRunner })

	type call struct {
		args  []string
		stdin string
	}
	var calls []call
	var failDryRun bool
	k8s.KubectlRunner = func(ctx context.Context, args []string, stdin string) (string, error) {
		calls = append(calls, call{args: slices.Clone(args), stdin: stdin})
		if failDryRun {
			return "", errors.New("The Pod \"web\" is invalid: spec: Forbidden")
		}
		if slices.Contains(args, "--dry-run=server") {
			return "pod/web configured (server dry run)", nil
		}
		return "pod/web configured", nil
	}

	client := k8s.NewClusterClient(
		k8s.Config{Name: "prod-ctx", Namespace: "default"},
		nil,
		nil,
		"/tmp/test kubeconfig",
	)

	// 1. 本地校验失败时，不能调用 kubectl。
	if _, err := k8s.PreparePodYAMLApply(context.Background(), client, "default", "web", "kind: Service\n"); err == nil {
		t.Fatal("非法 YAML 应被本地拦截")
	}
	if len(calls) != 0 {
		t.Fatalf("本地校验失败不应调用 kubectl，实际调用 %d 次", len(calls))
	}

	// 2. 服务端 dry-run 失败时，不能返回可执行计划。
	failDryRun = true
	if _, err := k8s.PreparePodYAMLApply(context.Background(), client, "default", "web", sampleValidPodYAML); err == nil || !strings.Contains(err.Error(), "Forbidden") {
		t.Fatalf("dry-run 失败应返回服务端错误，实际：%v", err)
	}
	if len(calls) != 1 || !slices.Contains(calls[0].args, "--dry-run=server") {
		t.Fatalf("应先执行一次 --dry-run=server，实际：%#v", calls)
	}

	// 3. 校验全部通过后返回计划，此时尚未真正 apply；调用 Run 后才执行 kubectl apply -f -。
	failDryRun = false
	calls = nil
	plan, err := k8s.PreparePodYAMLApply(context.Background(), client, "default", "web", sampleValidPodYAML)
	if err != nil {
		t.Fatalf("PreparePodYAMLApply: %v", err)
	}
	if len(calls) != 1 {
		t.Fatalf("确认前只应调用 dry-run 1 次，实际 %d 次", len(calls))
	}
	wantDryArgs := []string{"--kubeconfig", "/tmp/test kubeconfig", "--context", "prod-ctx", "-n", "default", "apply", "--dry-run=server", "-f", "-"}
	if !slices.Equal(calls[0].args, wantDryArgs) {
		t.Errorf("dry-run 参数 = %v，期望 %v", calls[0].args, wantDryArgs)
	}
	if !strings.Contains(plan.Command, `kubectl --kubeconfig "/tmp/test kubeconfig" --context prod-ctx -n default apply -f -`) {
		t.Errorf("确认展示命令不符合预期：%s", plan.Command)
	}

	out, err := plan.Run(context.Background())
	if err != nil {
		t.Fatalf("plan.Run: %v", err)
	}
	if out != "pod/web configured" {
		t.Errorf("apply 输出 = %q，期望 pod/web configured", out)
	}
	if len(calls) != 2 {
		t.Fatalf("确认后应再执行一次真正 apply，实际 %d 次", len(calls))
	}
	wantApplyArgs := []string{"--kubeconfig", "/tmp/test kubeconfig", "--context", "prod-ctx", "-n", "default", "apply", "-f", "-"}
	if !slices.Equal(calls[1].args, wantApplyArgs) {
		t.Errorf("apply 参数 = %v，期望 %v", calls[1].args, wantApplyArgs)
	}
	if calls[1].stdin != sampleValidPodYAML {
		t.Errorf("apply stdin 与编辑快照不一致")
	}
}

func TestYAMLChangeStats(t *testing.T) {
	before := "a: 1\nb: 2\nc: 3\n"
	after := "a: 1\nb: 9\nc: 3\nd: 4\n"
	add, del := k8s.YAMLChangeStats(before, after)
	if add != 2 || del != 1 {
		t.Errorf("YAMLChangeStats = (+%d, -%d)，期望 (+2, -1)", add, del)
	}
}

func TestYAMLDiffContext(t *testing.T) {
	before := "0\n1\n2\n3\n4\n5\n6\n7\n8\n9"
	after := "0\n1\n2\nx\n4\ny\n6\n7\n8\n9"
	want := []k8s.DiffLine{
		{Kind: k8s.DiffSkip, Text: "…"}, {Kind: k8s.DiffContext, Text: "1"}, {Kind: k8s.DiffContext, Text: "2"},
		{Kind: k8s.DiffRemoved, Text: "3"}, {Kind: k8s.DiffAdded, Text: "x"}, {Kind: k8s.DiffContext, Text: "4"}, {Kind: k8s.DiffRemoved, Text: "5"}, {Kind: k8s.DiffAdded, Text: "y"},
		{Kind: k8s.DiffContext, Text: "6"}, {Kind: k8s.DiffContext, Text: "7"}, {Kind: k8s.DiffSkip, Text: "…"},
	}
	if got := k8s.YAMLDiff(before, after); !slices.Equal(got, want) || len(k8s.YAMLDiff(before, before)) != 0 {
		t.Fatalf("相邻变更应共用上下文，实际 %v", got)
	}
	repeated := strings.Repeat("a\nb\n", 400)
	before, after = repeated+"a\na", repeated+"b"
	added, removed := k8s.YAMLChangeStats(before, after)
	want = []k8s.DiffLine{{Kind: k8s.DiffRemoved, Text: "a"}, {Kind: k8s.DiffRemoved, Text: "a"}, {Kind: k8s.DiffAdded, Text: "b"}}
	if got := k8s.YAMLDiff(before, after); added != 1 || removed != 2 || !slices.Equal(got, want) {
		t.Fatalf("大文件重复行计数有误 +%d/-%d %v", added, removed, got)
	}
}
