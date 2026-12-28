package deck_test

import (
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"kks/internal/deck"
)

// TestSidebarCollapseNoDrift 侧边栏收起/展开动画不得有纵向漂移与收尾瞬跳：
// 分组标题高度随展开度连续收放（Collapsible 的做法），负 margin 抵消残留
// Gap，节点移除一刻不再有 2pt×分组数的瞬跳。断言：
//  1. 图标列只朝最终方向单调移动（收起只上移、展开只下移）；
//  2. 单步不超过 25pt（「自定义资源」上方 3 个标题在不同平台字体下总高约 47–51pt，峰值单步约 43%）；
//  3. 动画后段（200ms 后）单步不超过 3pt——尾部瞬跳曾达 6.2pt，会被它抓住。
func TestSidebarCollapseNoDrift(t *testing.T) {
	a := newLoadedApp()
	tt := ui.NewTester(a.View, 1180, 760)
	a.Router = ui.NewRouter("/overview")

	// dir=−1 收起（只允许上移），dir=+1 展开（只允许下移）；「集群事件」位于两个分组标题下方，探针稳定。
	sample := func(dir float64) {
		t.Helper()
		cur, _ := tt.Find("集群事件")
		for i := 0; i < 10; i++ {
			prev := cur.Y
			tt.Advance(50 * time.Millisecond)
			tt.Frame()
			cur, _ = tt.Find("集群事件")
			moved := float64(cur.Y - prev)
			if moved*dir < -1e-6 {
				t.Errorf("动画反向漂移：Y %.1f→%.1f", prev, cur.Y)
			} else if d := absF(moved); d > 25 {
				t.Errorf("单步跳变 %.1fpt（Y %.1f→%.1f）：标题高度应连续过渡", d, prev, cur.Y)
			}
		}
	}

	// 高频采样动画尾部（20ms 一帧），抓收尾瞬跳。
	tail := func() {
		t.Helper()
		cur, _ := tt.Find("集群事件")
		for i := 0; i < 15; i++ {
			prev := cur.Y
			tt.Advance(20 * time.Millisecond)
			tt.Frame()
			cur, _ := tt.Find("集群事件")
			if d := absF(float64(cur.Y - prev)); d > 3 {
				t.Errorf("尾部瞬跳 %.1fpt（Y %.1f→%.1f）：标题槽占位应随展开度归零", d, prev, cur.Y)
			}
		}
	}

	tt.Key(ui.Cmd, ui.KeyBackslash) // 收起
	sample(-1)
	tail()
	if !a.SidebarCollapsed {
		t.Fatal("动画走完后应收起")
	}
	tt.Key(ui.Cmd, ui.KeyBackslash) // 展开
	sample(1)
	tail()
	if a.SidebarCollapsed {
		t.Fatal("动画走完后应展开")
	}
}

func absF(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

func TestSidebarFitsWithoutScroll(t *testing.T) {
	// 默认态下：覆盖 900 与 Windows 1080p@125%（784）高度，侧边栏不溢出且底部工具区固定在状态栏上方。
	for _, h := range []int{900, 784} {
		a := newLoadedApp()
		tt := ui.NewTester(a.View, 1440, h)
		tt.SetTitleBar(ui.TitleBar{Height: 54, Right: 138, Bottom: 54})
		settleView(tt)
		overview := mustFind(t, tt, "概览")
		extra := mustFind(t, tt, "配置与扩展")
		terminal := mustFind(t, tt, "终端")
		settings := mustFind(t, tt, "设置")
		if bottom := settings.Y + settings.H; bottom > float32(h-32) {
			t.Errorf("高度 %d 下底部「设置」底边 %.1f 超出状态栏顶部 %d", h, bottom, h-32)
		}
		if extra.Y+extra.H >= terminal.Y {
			t.Errorf("高度 %d 下中部导航末项 %.1f 与底部固定工具区 %.1f 重叠", h, extra.Y+extra.H, terminal.Y)
		}
		tt.Move(overview.X, overview.Y)
		tt.Scroll(overview.X, overview.Y, 0, 200)
		tt.Frame()
		after := mustFind(t, tt, "概览")
		if after.Y != overview.Y {
			t.Errorf("高度 %d 下默认侧边栏不应产生纵向滚动：概览 Y %.1f → %.1f", h, overview.Y, after.Y)
		}
	}

	// 展开「配置与扩展」后，1440×900 下仍应一屏完整显示且无纵向滚动。
	a := newLoadedApp()
	tt := ui.NewTester(a.View, 1440, 900)
	tt.SetTitleBar(ui.TitleBar{Height: 54, Right: 138, Bottom: 54})
	settleView(tt)
	mustClick(t, tt, "配置与扩展")
	settleView(tt)
	overview := mustFind(t, tt, "概览")
	custom := mustFind(t, tt, "自定义资源")
	terminal := mustFind(t, tt, "终端")
	if custom.Y+custom.H >= terminal.Y {
		t.Errorf("展开全部后「自定义资源」底边 %.1f 超出底部工具区 %.1f", custom.Y+custom.H, terminal.Y)
	}
	tt.Move(overview.X, overview.Y)
	tt.Scroll(overview.X, overview.Y, 0, 200)
	tt.Frame()
	if after := mustFind(t, tt, "概览"); after.Y != overview.Y {
		t.Errorf("展开全部后 900 高窗口不应产生纵向滚动：概览 Y %.1f → %.1f", overview.Y, after.Y)
	}
}

func TestInitialWindowSize(t *testing.T) {
	cases := []struct {
		name         string
		work         mygo.Rectangle
		wantW, wantH int
	}{
		{"空工作区回退默认尺寸", mygo.Rectangle{}, 1440, 900},
		{"2K 100% 保持默认尺寸", mygo.Rectangle{Width: 2560, Height: 1392}, 1440, 900},
		{"2K 150% 高度贴合工作区", mygo.Rectangle{Width: 1707, Height: 912}, 1440, 888},
		{"1080p 125% Windows 笔记本", mygo.Rectangle{Width: 1536, Height: 816}, 1440, 792},
		{"1080p 150% Windows 笔记本", mygo.Rectangle{Width: 1280, Height: 672}, 1248, 648},
		{"略高于最小尺寸时下限保底", mygo.Rectangle{Width: 910, Height: 610}, 900, 600},
		{"极小屏幕不超过工作区", mygo.Rectangle{Width: 800, Height: 550}, 800, 550},
	}
	for _, tc := range cases {
		w, h := deck.InitialWindowSize(tc.work)
		if w != tc.wantW || h != tc.wantH {
			t.Errorf("%s: work=%+v 得 %dx%d，期望 %dx%d", tc.name, tc.work, w, h, tc.wantW, tc.wantH)
		}
	}
}
