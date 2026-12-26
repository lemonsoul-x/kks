package deck

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestSearchMotion(t *testing.T) {
	for _, width := range []float32{980, 1440} {
		a := newApp()
		tt := ui.NewTester(a.view, width, 720)
		tt.SetVibrancy(true)
		bounds := func(d time.Duration) ui.Rect {
			if d > 0 {
				tt.Advance(d)
			}
			r, ok := tt.Find("搜索资源")
			if !ok {
				t.Fatal("搜索入口和浮层均不可见")
			}
			return r
		}
		start := bounds(time.Second)
		if err := tt.Click("搜索资源"); err != nil {
			t.Fatal(err)
		}
		if r := bounds(0); r != start {
			t.Fatalf("展开起点偏移：%v，期望 %v", r, start)
		}
		opening := bounds(100 * time.Millisecond)
		end := bounds(time.Second)
		if end.X != (width-480)/2 || end.W != 480 || start.W != 290 || start.H != filterHeight {
			t.Fatalf("搜索框位置或尺寸异常：%v → %v", start, end)
		}
		tt.Key(0, ui.KeyEscape)
		bounds(0)
		closing := bounds(100 * time.Millisecond)
		for _, r := range []ui.Rect{opening, closing} {
			if !(end.X < r.X && r.X < start.X && start.Y < r.Y && r.Y < end.Y && start.W < r.W && r.W < end.W && start.H < r.H && r.H < end.H) {
				t.Fatalf("过渡帧不在起点与终点之间：%v，打开 %v，关闭 %v", r, opening, closing)
			}
		}
		if r := bounds(time.Second); r != start {
			t.Fatalf("收回后入口偏移：%v，期望 %v", r, start)
		}
		tt.Key(ui.Cmd, ui.KeyK)
		bounds(60 * time.Millisecond)
		tt.Key(0, ui.KeyEscape)
		bounds(40 * time.Millisecond)
		tt.Key(ui.Cmd, ui.KeyK)
		if r := bounds(time.Second); r != end {
			t.Fatalf("快速重新展开后位置异常：%v", r)
		}
	}
}
