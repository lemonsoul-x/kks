package kit

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

// RefreshState 描述驱动刷新动效的最小只读快照。
type RefreshState struct {
	Active bool   // 当前是否正在请求集群数据
	Seq    uint64 // 每次发起刷新递增，即使请求在单帧内完成也能触发至少一圈旋转
	Failed bool   // 最近一次刷新是否失败（决定完成脉冲语义色）
}

// RefreshMotion 是当前帧计算出的刷新动效状态。
type RefreshMotion struct {
	Active bool    // 图标/进度条是否仍在动效周期内（含至少转满一圈的收尾期）
	Angle  float32 // 顺时针旋转角度（0–360°，空闲时严格归零）
	Pulse  float32 // 刷新落定瞬间的完成微脉冲强度（0–1，约 420ms 淡出）
	Failed bool    // 最近一次刷新是否失败
}

const (
	refreshSpinSpeed    = 360.0 / 0.72           // 巡航角速度（500°/s，约 720ms/圈）
	refreshSingleTurn   = 720 * time.Millisecond // 单圈完整启停时长（快集群保证确定性反馈）
	refreshPulseDur     = 420 * time.Millisecond // 落定完成微脉冲时长
	refreshBarSweepDur  = 1050 * time.Millisecond
	refreshBarFadeInMs  = 140 * time.Millisecond
	refreshBarFadeOutMs = 240 * time.Millisecond
)

type refreshAnim struct {
	seenSeq    uint64
	lastNow    time.Time
	spinning   bool
	angle      float32
	braking    bool
	brakeStart float32
	target     float32
	brakeAt    time.Time
	brakeDur   time.Duration
	singleTurn bool // true 表示从静止起转单圈（使用缓入缓出）；false 表示巡航减速停正（使用 C1 连续缓出）
	pulseAt    time.Time
	pulseFail  bool
}

// StepRefresh 推进一次刷新旋转与完成脉冲状态机（基于 c.Now 虚拟时钟，完全兼容测试框架与高刷屏）。
func StepRefresh(c *ui.Context, host ui.Element, state RefreshState) RefreshMotion {
	now := c.Now()
	st := ui.Local(host, "刷新动效", func() refreshAnim {
		a := refreshAnim{seenSeq: state.Seq, lastNow: now}
		if state.Active {
			a.spinning = true
		}
		return a
	})

	reduceMotion := c.Preferences().ReduceMotion
	triggered := state.Seq != st.seenSeq
	if triggered {
		st.seenSeq = state.Seq
		st.pulseAt = time.Time{}
		if !reduceMotion {
			st.lastNow = now
			if !st.spinning {
				st.spinning = true
				st.angle = 0
				st.braking = false
			} else if st.braking {
				// 正在收尾时又发起新刷新，无缝衔接继续旋转。
				st.braking = false
			}
		} else if !state.Active {
			// 减弱动态模式下快集群完成直接触发温和脉冲。
			st.pulseAt = now
			st.pulseFail = state.Failed
		}
	}

	if reduceMotion {
		st.spinning = false
		st.braking = false
		st.angle = 0
		if state.Active {
			return RefreshMotion{Active: true, Failed: state.Failed}
		}
		pulse := stepPulse(c, now, st)
		return RefreshMotion{Pulse: pulse, Failed: st.pulseFail}
	}

	if state.Active {
		if !st.spinning {
			st.spinning = true
			st.angle = 0
			st.lastNow = now
		}
		st.braking = false
		st.pulseAt = time.Time{}
		dt := now.Sub(st.lastNow)
		if dt < 0 {
			dt = 0
		} else if dt > 100*time.Millisecond {
			dt = 100 * time.Millisecond
		}
		st.lastNow = now
		st.angle += float32(dt.Seconds() * refreshSpinSpeed)
		c.AnimationFrame()
		return RefreshMotion{
			Active: true,
			Angle:  float32(math.Mod(float64(st.angle), 360)),
			Failed: state.Failed,
		}
	}

	// 请求已结束，若仍在旋转则平滑转完当前整圈并归零停正。
	if st.spinning {
		if !st.braking {
			st.braking = true
			st.brakeAt = now
			st.brakeStart = st.angle
			if st.angle < 1 {
				// 极快刷新在首帧内已完成：优雅走完一整个 360° 缓入缓出周期。
				st.singleTurn = true
				st.target = 360
				st.brakeDur = refreshSingleTurn
			} else {
				// 从巡航速度 C1 连续缓出停正；若距正位不足 60° 则多滑一圈避免急刹。
				st.singleTurn = false
				rem := float32(360 - math.Mod(float64(st.angle), 360))
				if rem < 60 {
					rem += 360
				}
				st.target = st.angle + rem
				dur := time.Duration(float64(2*rem/refreshSpinSpeed) * float64(time.Second))
				if dur < 220*time.Millisecond {
					dur = 220 * time.Millisecond
				} else if dur > 900*time.Millisecond {
					dur = 900 * time.Millisecond
				}
				st.brakeDur = dur
			}
		}
		elapsed := now.Sub(st.brakeAt)
		if elapsed >= st.brakeDur {
			st.spinning = false
			st.braking = false
			st.angle = 0
			st.pulseAt = now
			st.pulseFail = state.Failed
			c.AnimationFrame()
			return RefreshMotion{Pulse: 1, Failed: st.pulseFail}
		}
		t := float32(elapsed) / float32(st.brakeDur)
		if t < 0 {
			t = 0
		}
		var eased float32
		if st.singleTurn {
			// 缓入缓出单圈曲线，起手干脆、落点轻盈。
			eased = ui.CubicBezier(.35, 0, .2, 1)(t)
		} else {
			// 二次缓出：初速度严格匹配巡航角速度，无突变顿挫。
			eased = 1 - (1-t)*(1-t)
		}
		st.angle = st.brakeStart + (st.target-st.brakeStart)*eased
		c.AnimationFrame()
		return RefreshMotion{
			Active: true,
			Angle:  float32(math.Mod(float64(st.angle), 360)),
			Failed: state.Failed,
		}
	}

	pulse := stepPulse(c, now, st)
	return RefreshMotion{Pulse: pulse, Failed: st.pulseFail}
}

func stepPulse(c *ui.Context, now time.Time, st *refreshAnim) float32 {
	if st.pulseAt.IsZero() {
		return 0
	}
	elapsed := now.Sub(st.pulseAt)
	if elapsed < 0 {
		elapsed = 0
	}
	if elapsed >= refreshPulseDur {
		st.pulseAt = time.Time{}
		return 0
	}
	t := float32(elapsed) / float32(refreshPulseDur)
	c.AnimationFrame()
	// 前 20% 迅速点亮，后 80% 柔和淡出。
	return 1 - ui.EaseOut(t)
}

// RefreshIcon 绘制带青柠旋转与完成微脉冲的刷新矢量图标，供主窗口标题栏与菜单栏共用。
func RefreshIcon(c *ui.Context, p *Palette, host ui.Element, size float32, baseCol ui.Color, state RefreshState) RefreshMotion {
	m := StepRefresh(c, host, state)
	col := baseCol
	switch {
	case m.Active:
		col = p.Accent
	case m.Pulse > 0:
		hi := p.Accent
		if m.Failed {
			hi = p.Signal
		}
		col = baseCol.Mix(hi, m.Pulse*.75)
	}
	icon := ui.Icon(c, IconRefresh).Size(size, size).TextColor(col)
	if m.Angle != 0 {
		icon.Rotate(m.Angle)
	}
	if c.Preferences().ReduceMotion && m.Active {
		icon.Opacity(.78)
	}
	return m
}

// RefreshBar 在主工作区顶部边缘绘制 2pt 青柠微光扫描条（零布局占用、事件穿透）。
func RefreshBar(c *ui.Context, p *Palette, state RefreshState) {
	bar := ui.Box(c).Absolute().Top(0).Left(0).Right(0).Height(2).PassThrough()
	m := StepRefresh(c, bar, state)
	target := float32(0)
	dur := refreshBarFadeOutMs
	if m.Active {
		target = 1
		dur = refreshBarFadeInMs
	}
	fade := bar.AnimateTo("扫描显隐", target, ui.Animation{Duration: dur, Ease: ui.EaseInOut, NonMotion: true})
	if fade <= 0.005 {
		return
	}
	accent := p.Accent
	bar.Draw(func(pt *ui.Painter, r ui.Rect) {
		if r.W <= 0 || r.H <= 0 {
			return
		}
		if pt.Preferences().ReduceMotion {
			pt.Fill(r, accent.Alpha(.55*fade), 0)
			return
		}
		// 极淡底轨 + 柔和青柠流光束自左向右循环扫过。
		pt.Fill(r, accent.Alpha(.12*fade), 0)
		period := float64(refreshBarSweepDur)
		phase := float32(math.Mod(float64(pt.Now().UnixNano()), period) / period)
		eased := ui.CubicBezier(.4, 0, .2, 1)(phase)
		beamW := max(110, r.W*.32)
		x := r.X - beamW + (r.W+beamW)*eased
		beam := ui.Rect{X: x, Y: r.Y, W: beamW, H: r.H}
		pt.FillGradient(beam, ui.LinearGradient{
			Angle: 90,
			Stops: []ui.GradientStop{
				{Color: accent.Alpha(0), At: 0},
				{Color: accent.Alpha(.88 * fade), At: 0.5},
				{Color: accent.Alpha(0), At: 1},
			},
		}, 1)
		pt.AnimationFrame()
	})
}

// StatusDot 渲染底部状态栏连接圆点，并在刷新落定时触发一次柔和的扩散微光环。
func StatusDot(c *ui.Context, p *Palette, col ui.Color, state RefreshState) {
	box := ui.Box(c).Size(7, 7).Shrink(0)
	m := StepRefresh(c, box, state)
	if m.Pulse > 0 && !c.Preferences().ReduceMotion {
		ringCol := p.Accent
		if m.Failed {
			ringCol = p.Signal
		}
		pulse := m.Pulse
		box.Draw(func(pt *ui.Painter, r ui.Rect) {
			// pulse 从 1 落到 0：光环半径由 3.5pt 扩散到 9.5pt 同时淡出。
			progress := 1 - pulse
			radius := 3.5 + 6*progress
			halo := ui.Rect{
				X: r.X + r.W/2 - radius,
				Y: r.Y + r.H/2 - radius,
				W: radius * 2,
				H: radius * 2,
			}
			pt.Fill(halo, ringCol.Alpha(.45*pulse), radius)
		})
	}
	box.Children(func() {
		Dot(c, col)
	})
}
