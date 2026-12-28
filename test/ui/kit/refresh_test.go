package kit_test

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"kks/internal/ui/kit"
)

func TestRefreshMotionFastSingleTurnAndPulse(t *testing.T) {
	state := kit.RefreshState{Active: false, Seq: 0}
	var got kit.RefreshMotion
	tt := ui.NewTester(func(c *ui.Context) {
		box := ui.Box(c).Fill()
		got = kit.StepRefresh(c, box, state)
	}, 200, 100)

	// 初始空闲态不应起转。
	tt.Frame()
	if got.Active || got.Angle != 0 || got.Pulse != 0 {
		t.Fatalf("初始态应静止，实际 %+v", got)
	}

	// 模拟极快集群：Seq 递增但请求在一帧内已结束（Active 仍为 false）。
	state.Seq = 1
	tt.Frame()
	if !got.Active {
		t.Fatalf("快刷新应触发至少一圈动效，实际 %+v", got)
	}

	// 半程应处于明显旋转态（快速起手 + 柔和收尾曲线，50% 时已转过约 75% 行程）。
	tt.Advance(360 * time.Millisecond)
	tt.Frame()
	if !got.Active || got.Angle <= 120 || got.Angle >= 340 {
		t.Fatalf("单圈中段应处于明显旋转态，实际 %+v", got)
	}

	// 单圈结束后归零并进入完成微脉冲。
	tt.Advance(400 * time.Millisecond)
	tt.Frame()
	if got.Active || got.Angle != 0 || got.Pulse <= 0 {
		t.Fatalf("单圈落定后应归零并触发完成脉冲，实际 %+v", got)
	}

	// 脉冲结束后彻底回到静止。
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	if got.Active || got.Angle != 0 || got.Pulse != 0 {
		t.Fatalf("脉冲结束后应彻底静止，实际 %+v", got)
	}
}

func TestRefreshMotionLongCruiseAndSmoothBrake(t *testing.T) {
	state := kit.RefreshState{Active: false, Seq: 0}
	var got kit.RefreshMotion
	tt := ui.NewTester(func(c *ui.Context) {
		box := ui.Box(c).Fill()
		got = kit.StepRefresh(c, box, state)
	}, 200, 100)
	tt.Frame()

	// 慢集群开始刷新：持续旋转。
	state.Seq = 1
	state.Active = true
	tt.Frame()
	var prev float32
	for range 6 {
		tt.Advance(60 * time.Millisecond)
		tt.Frame()
		if !got.Active {
			t.Fatalf("刷新期间应保持旋转，实际 %+v", got)
		}
		prev = got.Angle
	}
	if prev == 0 {
		t.Fatal("巡航阶段角度应持续推进")
	}

	// 请求完成：不应立即跳回 0°，而应平滑减速转完剩余角度。
	state.Active = false
	tt.Advance(40 * time.Millisecond)
	tt.Frame()
	if !got.Active || got.Angle == 0 {
		t.Fatalf("请求刚结束时应处于减速收尾阶段，实际 %+v", got)
	}

	// 等待减速完成并进入脉冲。
	tt.Advance(1000 * time.Millisecond)
	tt.Frame()
	if got.Active || got.Angle != 0 {
		t.Fatalf("减速收尾后应归零停正，实际 %+v", got)
	}
}

func TestRefreshMotionReduceMotion(t *testing.T) {
	state := kit.RefreshState{Active: true, Seq: 1}
	var got kit.RefreshMotion
	tt := ui.NewTester(func(c *ui.Context) {
		box := ui.Box(c).Fill()
		got = kit.StepRefresh(c, box, state)
	}, 200, 100)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if !got.Active || got.Angle != 0 {
		t.Fatalf("减弱动态效果下不应旋转，实际 %+v", got)
	}
}
