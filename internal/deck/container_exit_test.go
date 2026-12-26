package deck

import (
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	corev1 "k8s.io/api/core/v1"
)

func TestContainerExitDisplay(t *testing.T) {
	for _, p := range []*pal{&lightPal, &darkPal} {
		pod := corev1.Pod{Status: corev1.PodStatus{Phase: corev1.PodRunning}}
		term := &corev1.ContainerStateTerminated{Reason: "Completed"}
		cs := corev1.ContainerStatus{Name: "init-config-reloader", Image: "reloader", State: corev1.ContainerState{Terminated: term}}
		version := ui.NewSignal(0)
		tt := ui.NewTester(func() {
			ui.Dynamic(func() {
				version.Get()
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(p.card)).Children(func() { containerRow(p, pod, cs) })
			})
		}, 640, 160)
		if !tt.HasText("已完成") || !tt.HasText("退出码 0") || tt.HasText("未就绪") {
			t.Fatalf("正常退出应显示已完成和退出码：%v", tt.Texts())
		}
		tag, ok := tt.Find("Terminated · Completed")
		if !ok {
			t.Fatal("缺少完成状态")
		}
		pixel := tt.Image().RGBAAt(int(tag.X+5), int(tag.Y+5))
		want := p.card.Mix(p.mute, .12)
		if pixel.R != want.R || pixel.G != want.G || pixel.B != want.B {
			t.Errorf("正常完成的标签应为中性色，实际为 %v", pixel)
		}
		term.Reason, term.ExitCode = "OOMKilled", 137
		version.Set(version.Peek() + 1)
		tt.Frame()
		note, ok := tt.Find("退出码 137")
		if !ok || note.W > 110 || tt.HasText("已完成") {
			t.Errorf("异常退出码应紧贴文字：%v，%v", note, tt.Texts())
		}
		term.Message = strings.Repeat("x", 500)
		version.Set(version.Peek() + 1)
		tt.Frame()
		note, ok = tt.Find(containerNote(cs))
		status, _ := tt.Find("Terminated · OOMKilled")
		if !ok || note.X+note.W > status.X {
			t.Errorf("退出说明与状态重叠：%v，%v", note, status)
		}
	}
}
