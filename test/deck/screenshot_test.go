package deck_test

import (
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"kks/internal/k8s"
	"kks/internal/service"

	"kks/internal/deck"
)

func shotPath(name string) string {
	dir := os.Getenv("KKS_SHOT_DIR")
	if dir == "" {
		dir = "/tmp"
	}
	return filepath.Join(dir, name)
}

// shot 把 tt 当前的页面画成 PNG（2x 视网膜分辨率）；等动效走完再画。
func shot(t *testing.T, tt *ui.Tester, dark bool, path string) {
	t.Helper()
	tt.SetDark(dark)
	settleView(tt)
	img := tt.Image()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

// TestScreenshot 输出各页面深浅色截图，供人工查看 UI 效果。
func TestScreenshot(t *testing.T) {
	a := newLoadedApp()
	now := time.Now()
	for i := 0; i < 60; i++ {
		p := float64(i) / 59
		cpu := 0.24 + 0.19*p + 0.035*math.Sin(2*math.Pi*p*3.2-0.6) + 0.02*math.Sin(2*math.Pi*p*7.4)
		mem := 0.42 + 0.14*p + 0.025*math.Sin(2*math.Pi*p*2.6+0.4) + 0.015*math.Cos(2*math.Pi*p*6.1)
		a.PushSample(service.UsageSample{At: now.Add(-time.Duration(59-i) * time.Minute), CPU: cpu, Mem: mem})
	}
	a.RecordPodUsage(map[string]k8s.PodUsage{
		"default/api-gateway-7d9f8c5b6d-4xh2q": {
			Cores: .175, MemBytes: 287 << 20,
			Containers: map[string]k8s.ContainerUsage{"app": {Cores: .175, MemBytes: 287 << 20}},
		},
		"default/api-gateway-7d9f8c5b6d-8kt3w": {
			Cores: .3, MemBytes: 187 << 20,
			Containers: map[string]k8s.ContainerUsage{"app": {Cores: .3, MemBytes: 187 << 20}},
		},
	}, nil)

	// 同一个 app 的列表状态只能交给一个渲染器，所以所有截图共用一个；
	// 标题栏按 main 里的窗口选项留出红绿灯的位置。
	tt := ui.NewTester(a.View, 1440, 900)
	tt.SetScale(2)
	tt.SetTitleBar(ui.TitleBar{Height: 54, Left: 78, Right: 0})

	pages := []struct{ route, name string }{
		{"/overview", "overview"},
		{"/map", "map"},
		{"/pod/default/api-gateway-7d9f8c5b6d-2xq9d", "detail"},
		{"/pod/default/api-gateway-7d9f8c5b6d-4xh2q", "detail-running"}, // 运行中的 Pod：带用量占比条
		{"/pods", "pods"},
		{"/nodes", "nodes"},
		{"/namespaces", "namespaces"},
		{"/clusters", "clusters"},
		{"/events", "cluster-events"},
		{"/deployments", "deployments"},
		{"/attention", "attention"},
		{"/terminal", "terminal"},
		{"/settings", "settings"},
	}
	for _, pg := range pages {
		for _, mode := range []string{"dark", "light"} {
			a.Router = ui.NewRouter(pg.route)
			shot(t, tt, mode == "dark", shotPath("kks-"+pg.name+"-"+mode+".png"))
		}
	}

	// 详情页的其余页签。
	for tab, name := range map[int]string{1: "yaml", 2: "logs", 3: "events", 4: "map"} {
		a.DetailTab, a.Router = tab, ui.NewRouter("/pod/default/api-gateway-7d9f8c5b6d-2xq9d")
		shot(t, tt, true, shotPath("kks-detail-"+name+"-dark.png"))
	}
	// 浅色 YAML 截图：演示收起胶囊与悬停展开行的视觉效果。
	a.DetailTab, a.Router = 1, ui.NewRouter("/pod/default/api-gateway-7d9f8c5b6d-2xq9d")
	*a.YAMLOpen("/metadata/ownerReferences") = false
	tt.SetDark(false)
	settleView(tt)
	if r, ok := tt.Find("spec:"); ok {
		tt.Move(r.X+40, r.Y+r.H/2)
	}
	shot(t, tt, false, shotPath("kks-detail-yaml-light.png"))
	a.YAMLFold = map[string]*bool{}
	a.DetailTab = 0

	// 最小窗口使用独立的列表状态。
	a = newApp()
	a.EnsurePods(nil)
	small := ui.NewTester(a.View, 900, 600)
	small.SetScale(2)
	small.SetTitleBar(ui.TitleBar{Height: 54, Left: 78, Right: 0})
	for _, pg := range []struct{ route, name string }{{"/overview", "overview"},
		{"/map", "map"}, {"/pods", "pods"}, {"/pod/default/api-gateway-7d9f8c5b6d-2xq9d", "detail"}, {"/settings", "settings"}} {
		a.Router = ui.NewRouter(pg.route)
		shot(t, small, true, shotPath("kks-small-"+pg.name+"-dark.png"))
	}
}

func TestWelcomeScreenshot(t *testing.T) {
	a := deck.NewWindowApp()
	a.RestoreConfig(t.TempDir(), nil)
	a.LocalConfigs = []service.LocalConfig{{Name: "Kubernetes · docker-desktop", Path: "~/.kube/config"}, {Name: "K3s · default", Path: "/etc/rancher/k3s/k3s.yaml"}}
	tt := ui.NewTester(a.View, 900, 600)
	settleView(tt)
	r, _ := tt.Find("Kubernetes · docker-desktop")
	tt.Move(r.X-20, r.Y+5)
	tt.Frame()
	shot(t, tt, false, "/tmp/kks-welcome-light.png")
	shot(t, tt, true, "/tmp/kks-welcome-dark.png")
}
