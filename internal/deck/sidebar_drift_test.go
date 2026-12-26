package deck

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestSidebarCollapseNoDrift 侧边栏收起/展开动画不得有纵向漂移与收尾瞬跳：
// 分组标题高度随展开度连续收放（Collapsible 的做法），负 margin 抵消残留
// Gap，节点移除一刻不再有 2pt×分组数的瞬跳。断言：
//  1. 图标列只朝最终方向单调移动（收起只上移、展开只下移）；
//  2. 单步不超过 25pt（「自定义资源」上方 3 个标题在不同平台字体下总高约 47–51pt，峰值单步约 43%）；
//  3. 动画后段（200ms 后）单步不超过 3pt——尾部瞬跳曾达 6.2pt，会被它抓住。
func TestSidebarCollapseNoDrift(t *testing.T) {
	a := newApp()
	a.ensurePods()
	tt := ui.NewTester(a.view, 1180, 760)
	a.router = ui.NewRouter("/overview")

	// dir=−1 收起（只允许上移），dir=+1 展开（只允许下移）；「自定义资源」仅存在于侧边栏，探针稳定。
	sample := func(dir float64) {
		t.Helper()
		cur, _ := tt.Find("自定义资源")
		for i := 0; i < 10; i++ {
			prev := cur.Y
			tt.Advance(34 * time.Millisecond)
			cur, _ = tt.Find("自定义资源")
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
		cur, _ := tt.Find("自定义资源")
		for i := 0; i < 15; i++ {
			prev := cur.Y
			tt.Advance(4 * time.Millisecond)
			cur, _ := tt.Find("自定义资源")
			if d := absF(float64(cur.Y - prev)); d > 3 {
				t.Errorf("尾部瞬跳 %.1fpt（Y %.1f→%.1f）：标题槽占位应随展开度归零", d, prev, cur.Y)
			}
		}
	}

	tt.Key(ui.Cmd, ui.KeyBackslash) // 收起
	sample(-1)
	tail()
	if !a.sidebarCollapsed {
		t.Fatal("动画走完后应收起")
	}
	tt.Key(ui.Cmd, ui.KeyBackslash) // 展开
	sample(1)
	tail()
	if a.sidebarCollapsed {
		t.Fatal("动画走完后应展开")
	}
}

func absF(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

// 在图标左侧的留白取样，逐帧检查选中底色与按钮的上下边缘。
func TestSidebarSelectionTracksResize(t *testing.T) {
	a := newApp()
	a.openPage("/settings")
	tt := ui.NewTester(a.view, 1180, 1000)
	defer tt.Close()
	tt.SetScale(1)
	tt.SetDark(false)
	tt.Advance(time.Second)
	check := func(frame int) {
		t.Helper()
		r, ok := tt.Find("设置")
		if !ok || r.X >= 205 || r.H != 32 {
			t.Fatalf("找不到设置导航按钮：%+v", r)
		}
		img := tt.Image()
		x := int(r.X) + 8
		top, bottom := -1, -1
		col := lightPal.active
		for y := 54; y < img.Bounds().Dy()-32; y++ {
			pix := img.RGBAAt(x, y)
			if pix.R == col.R && pix.G == col.G && pix.B == col.B {
				if top < 0 {
					top = y
				}
				bottom = y + 1
			}
		}
		if absF(float64(top)-float64(r.Y)) > 1 || absF(float64(bottom)-float64(r.Y+r.H)) > 1 {
			t.Errorf("第 %d 帧，收起=%v，选中底色 [%d, %d)，按钮 [%.1f, %.1f)", frame, a.sidebarCollapsed, top, bottom, r.Y, r.Y+r.H)
		}
	}
	check(0)
	// 完整收放一次，再在收起途中反向展开。
	for _, frames := range []int{24, 24, 7, 24} {
		tt.Key(ui.Cmd, ui.KeyBackslash)
		for frame := 1; frame <= frames; frame++ {
			check(frame)
			tt.Frame()
		}
	}
}
