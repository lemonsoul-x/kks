package deck

import (
	"image/color"
	"kks/internal/ui/kit"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestSelectionBackgroundStays 右键打开菜单期间所在行未被菜单遮挡的部分
// 保持高亮；选中后鼠标移走，行背景保持选中色。
func TestSelectionBackgroundStays(t *testing.T) {
	a := newApp()
	a.ensurePods(nil)
	a.client = &testMetricsClient{ClusterClient: a.client}
	a.openPage("/pods")
	tt := ui.NewTester(a.view, 1440, 900)
	tt.SetScale(1)
	tt.SetDark(false)
	tt.Frame()
	pod := &a.Pods[0]
	name, _ := tt.Find(pod.Name)
	// 取行内上方留白带（行高 46pt，居中文字上方仍有约 18pt 纯背景），避免跨平台字体宽度差异撞到列文字。
	y := int(name.Y+name.H/2) - 18

	// 右键打开菜单：行应保持 hover 高亮（菜单拿走了指针 hover）。
	if err := tt.RightClick(pod.Name + " " + pod.Namespace); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	want := kit.LightPal.Hover
	for _, x := range []int{230, 240} {
		if got := tt.Image().RGBAAt(x, y); got != (color.RGBA{want.R, want.G, want.B, want.A}) {
			t.Fatalf("菜单开着时 x=%d 应保持高亮：%v，期望 %v", x, got, want)
		}
	}

	// 点「选中 Pod」后鼠标移走：行背景保持选中色。
	if err := tt.Click("选中 Pod"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	head, _ := tt.Find("Pod")
	tt.Move(head.X, head.Y-30)
	tt.Frame()
	want = kit.LightPal.Selected
	for _, x := range []int{230, 700, 1200, 1400} {
		if got := tt.Image().RGBAAt(x, y); got != (color.RGBA{want.R, want.G, want.B, want.A}) {
			t.Fatalf("选中后 x=%d 行背景不是选中色：%v，期望 %v", x, got, want)
		}
	}

	// 取消选择后行恢复普通底色。
	if err := tt.Click("取消选择"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	plain := kit.LightPal.Card
	if got := tt.Image().RGBAAt(1200, y); got != (color.RGBA{plain.R, plain.G, plain.B, plain.A}) {
		t.Fatalf("取消选择后行应回到普通底色：%v，期望 %v", got, plain)
	}
}
