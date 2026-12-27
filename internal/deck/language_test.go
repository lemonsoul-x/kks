package deck

import (
	"github.com/egoist/mygo/ui"
	"kks/internal/i18n"
	"strings"
	"testing"
	"time"
	"unicode"
)

func TestLanguagePicker(t *testing.T) {
	defer i18n.Set(i18n.Default)
	dir := t.TempDir()
	a := newApp()
	a.restoreConfig(dir, nil)
	a.openPage("/settings")
	tt := ui.NewTester(a.view, 1000, 720)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Advance(time.Second)
		tt.Frame()
	}
	click("简体中文")
	click("English")
	if !tt.HasText("Appearance") || !tt.HasText("Overview") || tt.HasText("外观") {
		t.Fatal(tt.Texts())
	}
	i18n.Set(i18n.Default)
	b := newWindowApp()
	b.restoreConfig(dir, nil)
	welcome := ui.NewTester(b.view, 1000, 720)
	welcome.Frame()
	if !welcome.HasText("Connect to your cluster") {
		t.Fatal(welcome.Texts())
	}
	if err := welcome.Click("English"); err != nil {
		t.Fatal(err)
	}
	welcome.Frame()
	if err := welcome.Click("简体中文"); err != nil {
		t.Fatal(err)
	}
	welcome.Frame()
	if !welcome.HasText("连接你的集群") {
		t.Fatal(welcome.Texts())
	}
}

func TestEnglishPages(t *testing.T) {
	defer i18n.Set(i18n.Default)
	a := newApp()
	a.ensurePods(nil)
	i18n.Set("en")
	tt := ui.NewTester(a.view, 1180, 780)
	for _, route := range []string{"/overview", "/settings", "/pods", "/clusters", "/events", "/deployments", "/workloads", "/attention", "/network", "/map", "/forward", "/nodes", "/namespaces", "/pod/default/api-gateway-7d9f8c5b6d-2xq9d", "/deployment/default/api-gateway", "/node/node-01"} {
		a.openPage(route)
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		for _, s := range tt.Texts() {
			if strings.ContainsFunc(s, func(r rune) bool { return unicode.Is(unicode.Han, r) }) || strings.Contains(s, "%!") {
				t.Errorf("%s 未翻译或格式错误 %q", route, s)
			}
		}
	}
}

func TestTolerationLabels(t *testing.T) {
	defer i18n.Set(i18n.Default)
	a := newApp()
	a.ensurePods(nil)
	a.openPage("/pod/kube-system/coredns-7d9f8-abc12")
	tt := ui.NewTester(a.view, 1180, 760)
	for _, tc := range []struct{ code, label, seconds string }{
		{"zh-CN", "节点污点容忍规则", "（容忍 300 秒）"},
		{"en", "Tolerations", " (for 300 s)"},
	} {
		i18n.Set(tc.code)
		tt.Frame()
		if !tt.HasText(tc.label) || !tt.HasText("node.kubernetes.io/not-ready=*:NoExecute"+tc.seconds) {
			t.Fatal(tt.Texts())
		}
	}
}
