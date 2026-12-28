package deck_test

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"kks/internal/service"
	"kks/internal/ui/kit"

	"kks/internal/deck"
)

func TestGlassWorkspace(t *testing.T) {
	if kit.WindowMaterial() != mygo.VibrancyGlass {
		t.Fatal("macOS 应使用 Liquid Glass 材质")
	}
	if kit.WindowVibrancyTint() == "" {
		t.Fatal("macOS 应提供窗口玻璃轻度染色")
	}
	a := newApp()
	tt := ui.NewTester(a.View, 1100, 720)
	tt.SetVibrancy(true)
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		for _, collapsed := range []bool{false, true} {
			a.SidebarCollapsed = collapsed
			tt.Frame()
			settleView(tt)
			img := tt.Image()
			// 标题栏、侧边栏与状态栏共享真正的半透明玻璃外壳（不应被 99% 实色盖死）。
			base := img.RGBAAt(4, 22)
			if base.A < 30 || base.A > 180 {
				t.Errorf("深色=%v 收起=%v 玻璃导航外壳透明度应保持真实通透感，实际 alpha=%d", dark, collapsed, base.A)
			}
			for _, xy := range [][2]int{{4, 160}, {4, 710}} {
				if got := img.RGBAAt(xy[0], xy[1]); got != base {
					t.Errorf("深色=%v 收起=%v 导航壳层 %v 底色 %v 与标题栏 %v 不一致", dark, collapsed, xy, got, base)
				}
			}
			// 右侧主工作区画布与指标卡片保持实色纸面，避免桌面壁纸冲淡高密度数据对比度。
			content := img.RGBAAt(500, 66)
			if content.A != 255 {
				t.Errorf("深色=%v 收起=%v 主工作区画布应保持实色，实际 %v", dark, collapsed, content)
			}
			kpiRect := mustFind(t, tt, "查看节点")
			card := img.RGBAAt(int(kpiRect.X+kpiRect.W-12), int(kpiRect.Y+12))
			if card.A != 255 {
				t.Errorf("深色=%v 收起=%v 指标卡片应保持实色，实际 %v", dark, collapsed, card)
			}
			if dark {
				if int(card.R)-int(content.R) < 6 || int(card.G)-int(content.G) < 6 || int(card.B)-int(content.B) < 6 {
					t.Errorf("深色卡片应明显亮于主工作区底色：content=%v card=%v", content, card)
				}
			}
		}
	}
	for _, prefs := range []ui.Preferences{{ReduceTransparency: true}, {HighContrast: true}} {
		tt.SetPreferences(prefs)
		if tt.Image().RGBAAt(4, 160).A != 255 {
			t.Error("辅助功能开启时侧边栏应回退为实色")
		}
	}
	tt.SetPreferences(ui.Preferences{})
	tt.SetVibrancy(false)
	if tt.Image().RGBAAt(4, 160).A != 255 {
		t.Error("无系统材质时侧边栏应回退为实色")
	}
}

func TestGlassWelcomeAndFloatingBatchBar(t *testing.T) {
	// 1. 欢迎页应透出窗口底层系统玻璃，而非被实色完全盖死。
	welcomeApp := deck.NewWindowApp()
	wtt := ui.NewTester(welcomeApp.View, 900, 600)
	wtt.SetVibrancy(true)
	wtt.Advance(time.Second)
	wtt.Frame()
	if alpha := wtt.Image().RGBAAt(8, 8).A; alpha < 30 || alpha > 180 {
		t.Errorf("玻璃态欢迎页应透出窗口系统玻璃，实际 alpha=%d", alpha)
	}

	// 2. 玻璃态下选中 Pod 时，顶部筛选栏保持可见，批量操作以底部悬浮玻璃胶囊呈现。
	a := newLoadedApp()
	a.Client = &testMetricsClient{ClusterClient: a.Client}
	a.OpenPage("/pods")
	tt := ui.NewTester(a.View, 1280, 760)
	tt.SetVibrancy(true)
	settleView(tt)

	a.SetPodSel(&a.Pods[0], true)
	a.Notice = "已选中 1 个 Pod"
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("筛选状态") {
		t.Fatal("玻璃态下多选 Pod 不应隐藏顶部筛选栏")
	}
	bar := mustFind(t, tt, "已选 1 个 Pod")
	if bar.Y < 600 {
		t.Errorf("悬浮批量操作条应位于页面底部，实际位置 %+v", bar)
	}
	if toast, ok := tt.Find("已选中 1 个 Pod"); ok && toast.Y+toast.H > bar.Y-6 {
		t.Errorf("Toast 与底部悬浮批量操作条重叠：toast=%+v bar=%+v", toast, bar)
	}
	mustClick(t, tt, "取消选择")
	tt.Frame()
	if len(a.PodSel) != 0 || tt.HasText("已选 1 个 Pod") {
		t.Fatal("点击取消选择后应关闭悬浮批量操作条")
	}
}

func TestGlassOverlaysAndMenubar(t *testing.T) {
	// 1. 菜单栏 Popover 在系统材质下应保持透明根画布，不强铺不透明纸底。
	a := newLoadedApp()
	mtt := ui.NewTester(a.NewMenuView(), 380, 440)
	mtt.SetVibrancy(true)
	mtt.Advance(time.Second)
	mtt.Frame()
	if alpha := mtt.Image().RGBAAt(4, 4).A; alpha != 0 {
		t.Errorf("菜单栏 Popover 启用系统材质时背景应透明以透出原生材质，实际 alpha=%d", alpha)
	}

	// 2. 标题栏融合工具组按钮在玻璃态下仍可正常点击触发。
	tt := ui.NewTester(a.View, 1280, 760)
	tt.SetVibrancy(true)
	settleView(tt)
	mustClick(t, tt, "应用 YAML 清单")
	tt.Frame()
	if !a.ApplyModal.Open {
		t.Fatal("点击应用 YAML 清单后应打开模态弹窗")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.ApplyModal.Open {
		t.Fatal("按 Esc 应关闭模态弹窗")
	}

	// 3. 刷新期间搜索框位置不应被「刷新中…」文字顶偏，且点击刷新按钮应触发旋转与顶部扫光。
	beforeSearch := mustFind(t, tt, "搜索资源")
	a.Refreshing = true
	a.RefreshSeq++
	tt.Frame()
	tt.Advance(220 * time.Millisecond)
	tt.Frame()
	duringSearch := mustFind(t, tt, "搜索资源")
	if duringSearch != beforeSearch {
		t.Errorf("刷新期间搜索框位置发生抖动：before=%+v during=%+v", beforeSearch, duringSearch)
	}
	a.Refreshing = false
	tt.Advance(2 * time.Second)
	tt.Frame()
}

// compositeOverWallpaper 将半透明窗口渲染图合成在柔和桌面渐变背景上，模拟 macOS 桌面透过系统玻璃的视觉效果。
func compositeOverWallpaper(src *image.RGBA, dark bool) *image.RGBA {
	b := src.Bounds()
	out := image.NewRGBA(b)
	w, h := float64(b.Dx()), float64(b.Dy())
	for y := b.Min.Y; y < b.Max.Y; y++ {
		ty := float64(y-b.Min.Y) / max(1, h)
		for x := b.Min.X; x < b.Max.X; x++ {
			tx := float64(x-b.Min.X) / max(1, w)
			var bgR, bgG, bgB float64
			if dark {
				// 深海青蓝到紫炭的柔和壁纸渐变
				bgR = 28 + 38*tx + 24*ty
				bgG = 46 + 44*(1-tx) + 18*ty
				bgB = 64 + 54*tx + 28*(1-ty)
			} else {
				// 柔和青空与暖雾的浅色壁纸渐变
				bgR = 175 + 48*tx + 18*(1-ty)
				bgG = 212 + 26*(1-tx) + 14*ty
				bgB = 228 + 20*ty + 8*(1-tx)
			}
			px := src.RGBAAt(x, y)
			a := float64(px.A) / 255
			// ui.Tester 输出为预乘 RGBA
			r := float64(px.R) + bgR*(1-a)
			g := float64(px.G) + bgG*(1-a)
			bl := float64(px.B) + bgB*(1-a)
			out.SetRGBA(x, y, color.RGBA{
				R: uint8(min(255, max(0, r+.5))),
				G: uint8(min(255, max(0, g+.5))),
				B: uint8(min(255, max(0, bl+.5))),
				A: 255,
			})
		}
	}
	return out
}

// TestGlassScreenshot 在设置 KKS_GLASS_SHOT=1 时输出 macOS Liquid Glass 各关键视图截图供视觉审查。
func TestGlassScreenshot(t *testing.T) {
	if os.Getenv("KKS_GLASS_SHOT") == "" {
		t.Skip("设置 KKS_GLASS_SHOT=1 生成 Liquid Glass 视觉审查截图")
	}
	dir := os.Getenv("KKS_SHOT_DIR")
	if dir == "" {
		dir = "/tmp"
	}
	save := func(tt *ui.Tester, dark bool, name string) {
		tt.SetDark(dark)
		settleView(tt)
		img := compositeOverWallpaper(tt.Image(), dark)
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, img); err != nil {
			t.Fatal(err)
		}
	}

	a := newLoadedApp()
	a.Client = &testMetricsClient{ClusterClient: a.Client}
	tt := ui.NewTester(a.View, 1440, 900)
	tt.SetScale(2)
	tt.SetVibrancy(true)
	tt.SetTitleBar(ui.TitleBar{Height: 54, Left: 78, Right: 0})

	for _, dark := range []bool{false, true} {
		mode := "light"
		if dark {
			mode = "dark"
		}
		a.Router = ui.NewRouter("/overview")
		save(tt, dark, "kks-glass-overview-"+mode+".png")

		// 刷新进行中态（青柠旋转图标 + 主工作区 2pt 顶部流光扫描条）
		a.Refreshing = true
		a.RefreshSeq++
		tt.SetDark(dark)
		tt.Frame()
		tt.Advance(260 * time.Millisecond)
		tt.Frame()
		{
			img := compositeOverWallpaper(tt.Image(), dark)
			f, err := os.Create(filepath.Join(dir, "kks-glass-refresh-"+mode+".png"))
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(f, img); err != nil {
				f.Close()
				t.Fatal(err)
			}
			f.Close()
		}
		a.Refreshing = false
		tt.Advance(2 * time.Second)
		tt.Frame()

		// ⌘K 全局搜索玻璃浮层
		a.ShowSearch()
		a.Palette.Query = "api"
		a.SearchResults()
		save(tt, dark, "kks-glass-search-"+mode+".png")
		a.Palette.Open = false

		// Pod 列表 + 底部悬浮批量操作胶囊 + Toast 提示（验证错层不重叠）
		a.Router = ui.NewRouter("/pods")
		a.SetPodSel(&a.Pods[0], true)
		a.SetPodSel(&a.Pods[1], true)
		a.Notice = "已选中 2 个 Pod · 支持批量重启或删除"
		tt.SetDark(dark)
		tt.Frame()
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
		img := compositeOverWallpaper(tt.Image(), dark)
		f, err := os.Create(filepath.Join(dir, "kks-glass-pods-batch-"+mode+".png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, img); err != nil {
			f.Close()
			t.Fatal(err)
		}
		f.Close()
		a.PodSel = nil
		// 等待 Toast 自动退场，避免残留到后续截图。
		tt.Advance(6 * time.Second)
		tt.Frame()

		// 设置页
		a.Router = ui.NewRouter("/settings")
		save(tt, dark, "kks-glass-settings-"+mode+".png")

		// Pod 详情页（含液态玻璃 SlideTabs 与卡片滚动边缘）
		a.Router = ui.NewRouter("/pod/default/api-gateway-7d9f8c5b6d-4xh2q")
		a.DetailTab = 0
		save(tt, dark, "kks-glass-detail-"+mode+".png")

		// 模态弹窗（创建命名空间）
		a.Router = ui.NewRouter("/namespaces")
		a.CreateNSModal = deck.CreateNSModalState{Open: true, Name: "staging-canary"}
		save(tt, dark, "kks-glass-modal-"+mode+".png")
		a.CreateNSModal = deck.CreateNSModalState{}
	}

	// 欢迎页
	wa := deck.NewWindowApp()
	wa.RestoreConfig(t.TempDir(), nil)
	wa.LocalConfigs = []service.LocalConfig{
		{Name: "Kubernetes · docker-desktop", Path: "~/.kube/config"},
		{Name: "K3s · staging-cluster", Path: "/etc/rancher/k3s/k3s.yaml"},
	}
	wtt := ui.NewTester(wa.View, 1000, 660)
	wtt.SetScale(2)
	wtt.SetVibrancy(true)
	wtt.SetTitleBar(ui.TitleBar{Height: 54, Left: 78, Right: 0})
	save(wtt, false, "kks-glass-welcome-light.png")
	save(wtt, true, "kks-glass-welcome-dark.png")

	// 菜单栏 Popover
	mtt := ui.NewTester(a.NewMenuView(), 380, 440)
	mtt.SetScale(2)
	mtt.SetVibrancy(true)
	save(mtt, false, "kks-glass-menubar-light.png")
	save(mtt, true, "kks-glass-menubar-dark.png")
}
