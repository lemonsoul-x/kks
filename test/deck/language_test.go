package deck_test

import (
	"github.com/egoist/mygo/ui"
	"kks/internal/i18n"
	"strings"
	"testing"
	"unicode"

	"kks/internal/deck"
)

func TestLanguagePicker(t *testing.T) {
	defer i18n.Set(i18n.Default)
	dir := t.TempDir()
	a := newApp()
	a.RestoreConfig(dir, nil)
	a.OpenPage("/settings")
	tt := ui.NewTester(a.View, 1000, 720)
	click := func(label string) {
		t.Helper()
		mustClick(t, tt, label)
		settleView(tt)
	}
	click("简体中文")
	click("English")
	if !tt.HasText("Appearance") || !tt.HasText("Overview") || tt.HasText("外观") {
		t.Fatal(tt.Texts())
	}
	i18n.Set(i18n.Default)
	b := deck.NewWindowApp()
	b.RestoreConfig(dir, nil)
	welcome := ui.NewTester(b.View, 1000, 720)
	welcome.Frame()
	if !welcome.HasText("Connect to your cluster") {
		t.Fatal(welcome.Texts())
	}
	mustClick(t, welcome, "English")
	welcome.Frame()
	mustClick(t, welcome, "简体中文")
	welcome.Frame()
	if !welcome.HasText("连接你的集群") {
		t.Fatal(welcome.Texts())
	}
}

func TestEnglishPages(t *testing.T) {
	defer i18n.Set(i18n.Default)
	a := newLoadedApp()
	i18n.Set("en")
	tt := ui.NewTester(a.View, 1180, 780)
	for _, route := range []string{"/overview", "/settings", "/pods", "/clusters", "/events", "/deployments", "/workloads", "/attention", "/network", "/map", "/forward", "/nodes", "/namespaces", "/pod/default/api-gateway-7d9f8c5b6d-2xq9d", "/deployment/default/api-gateway", "/node/node-01"} {
		a.OpenPage(route)
		tt.Frame()
		settleView(tt)
		for _, s := range tt.Texts() {
			if strings.ContainsFunc(s, func(r rune) bool { return unicode.Is(unicode.Han, r) }) || strings.Contains(s, "%!") {
				t.Errorf("%s 未翻译或格式错误 %q", route, s)
			}
		}
	}
}

func TestTolerationLabels(t *testing.T) {
	defer i18n.Set(i18n.Default)
	a := newLoadedApp()
	a.OpenPage("/pod/kube-system/coredns-7d9f8-abc12")
	tt := ui.NewTester(a.View, 1180, 760)
	for _, tc := range []struct{ code, label, seconds string }{
		{"zh-CN", "节点污点容忍规则", "（容忍 300 秒）"},
		{"en", "Tolerations", " (for 300 s)"},
	} {
		i18n.Set(tc.code)
		tt.Frame()
		requireText(t, tt, tc.label, "node.kubernetes.io/not-ready=*:NoExecute"+tc.seconds)
	}
}
