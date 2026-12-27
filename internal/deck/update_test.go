package deck

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/egoist/mygo/ui"

	"kks/internal/i18n"
	"kks/internal/service"
)

type mockRoundTripper func(*http.Request) (*http.Response, error)

func (f mockRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func newMockReleaseClient(payload any) *http.Client {
	return &http.Client{
		Transport: mockRoundTripper(func(r *http.Request) (*http.Response, error) {
			rec := httptest.NewRecorder()
			rec.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(rec).Encode(payload)
			return rec.Result(), nil
		}),
	}
}

func TestUpdateCheckFlowUI(t *testing.T) {
	client := newMockReleaseClient(map[string]any{
		"tag_name":     "v0.2.0",
		"name":         "KKS v0.2.0",
		"body":         "### 新特性\n- 新增 GitHub Release 自动检查更新功能",
		"html_url":     "https://github.com/lemonsoul-x/kks/releases/tag/v0.2.0",
		"published_at": "2026-12-27T10:00:00Z",
		"assets": []map[string]any{
			{
				"name":                 "kks-0.2.0-arm64.dmg",
				"browser_download_url": "https://github.com/lemonsoul-x/kks/releases/download/v0.2.0/kks-0.2.0-arm64.dmg",
				"size":                 18_874_368,
			},
		},
	})

	dir := t.TempDir()
	var opened []string
	a := newApp()
	a.restoreConfig(dir, nil)
	a.update.currentVersionFn = func() string { return "0.1.1" }
	a.update.openURLFn = func(u string) error {
		opened = append(opened, u)
		return nil
	}
	a.update.checker = &service.UpdateChecker{
		Repo:       "lemonsoul-x/kks",
		APIBase:    "https://api.github.com",
		HTTPClient: client,
		GOOS:       "darwin",
		GOARCH:     "arm64",
	}
	a.openPage("/settings")

	tt := ui.NewTester(a.view, 1200, 1280)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()

	if !tt.HasText("软件更新") || !tt.HasText("检查更新") {
		t.Fatalf("设置页未渲染软件更新区块: %v", tt.Texts())
	}

	if err := tt.Click("检查更新"); err != nil {
		t.Fatalf("点击检查更新失败: %v", err)
	}
	tt.Frame()

	if !a.update.modalOpen {
		t.Fatal("手动检查发现新版本后应打开更新弹窗")
	}
	for _, want := range []string{"发现新版本", "v0.1.1 → v0.2.0", "新增 GitHub Release 自动检查更新功能", "kks-0.2.0-arm64.dmg · 18.0 MB", "新版本 v0.2.0"} {
		if !tt.HasText(want) {
			t.Errorf("更新界面缺少预期文案 %q，当前文案: %v", want, tt.Texts())
		}
	}

	if err := tt.Click("前往 Release 页面"); err != nil {
		t.Fatalf("点击前往 Release 页面失败: %v", err)
	}
	tt.Frame()
	if len(opened) != 1 || opened[0] != "https://github.com/lemonsoul-x/kks/releases/tag/v0.2.0" {
		t.Fatalf("Release 页面链接不符: %v", opened)
	}

	if err := tt.Click("下载安装包"); err != nil {
		t.Fatalf("点击下载安装包失败: %v", err)
	}
	tt.Frame()
	if len(opened) != 2 || opened[1] != "https://github.com/lemonsoul-x/kks/releases/download/v0.2.0/kks-0.2.0-arm64.dmg" {
		t.Fatalf("下载链接不符: %v", opened)
	}
	if a.update.modalOpen {
		t.Fatal("点击下载安装包后应关闭更新弹窗")
	}

	// 从状态栏胶囊重新打开更新弹窗并跳过此版本
	if err := tt.Click("新版本 v0.2.0"); err != nil {
		t.Fatalf("点击状态栏新版本胶囊失败: %v", err)
	}
	tt.Frame()
	if !a.update.modalOpen {
		t.Fatal("点击状态栏胶囊应打开更新弹窗")
	}
	if err := tt.Click("跳过此版本"); err != nil {
		t.Fatalf("点击跳过此版本失败: %v", err)
	}
	tt.Frame()
	if a.update.modalOpen || a.hasAvailableUpdate() {
		t.Fatal("跳过此版本后应关闭弹窗并隐藏状态栏提示")
	}

	// 重新启动恢复配置后，静默检查不应再次提示已跳过的版本
	b := newApp()
	b.restoreConfig(dir, nil)
	if b.update.skippedVersion != "v0.2.0" {
		t.Fatalf("跳过版本未持久化，恢复得到 %q", b.update.skippedVersion)
	}
	b.update.currentVersionFn = func() string { return "0.1.1" }
	b.update.checker = a.update.checker
	b.checkForUpdates(false)
	if b.update.modalOpen || b.hasAvailableUpdate() {
		t.Fatal("静默检查不应再次提示已跳过版本")
	}
}

func TestUpdateUpToDateAndPreferences(t *testing.T) {
	client := newMockReleaseClient(map[string]any{
		"tag_name": "v0.1.1",
		"name":     "KKS v0.1.1",
		"html_url": "https://github.com/lemonsoul-x/kks/releases/tag/v0.1.1",
	})

	dir := t.TempDir()
	a := newApp()
	a.restoreConfig(dir, nil)
	a.update.currentVersionFn = func() string { return "0.1.1" }
	a.update.checker = &service.UpdateChecker{
		Repo:       "lemonsoul-x/kks",
		APIBase:    "https://api.github.com",
		HTTPClient: client,
	}

	a.checkForUpdates(true)
	if a.update.modalOpen {
		t.Fatal("已是最新版本时不应弹出更新窗口")
	}
	hint, isErr, isAvail := a.updateStatusHint()
	if isErr || isAvail || !strings.Contains(hint, "已是最新版本") {
		t.Fatalf("状态文案异常: hint=%q isErr=%v isAvail=%v", hint, isErr, isAvail)
	}

	a.setAutoUpdate(false)
	a.setIncludePrerelease(true)

	b := newApp()
	b.restoreConfig(dir, nil)
	if b.update.autoCheck || !b.update.includePrerelease {
		t.Fatalf("更新偏好未正确持久化: autoCheck=%v includePrerelease=%v", b.update.autoCheck, b.update.includePrerelease)
	}
}

func TestUpdateModalEnglish(t *testing.T) {
	defer i18n.Set(i18n.Default)
	i18n.Set("en")

	a := newApp()
	a.update.currentVersionFn = func() string { return "0.1.1" }
	a.update.hasChecked = true
	a.update.modalOpen = true
	a.update.lastResult = service.UpdateResult{
		CurrentVersion: "0.1.1",
		HasUpdate:      true,
		Latest: &service.ReleaseInfo{
			TagName:     "v0.2.0-beta.1",
			Version:     "0.2.0-beta.1",
			Name:        "KKS v0.2.0-beta.1",
			Body:        "### Features\n- Added GitHub Release update checker",
			HTMLURL:     "https://github.com/lemonsoul-x/kks/releases/tag/v0.2.0-beta.1",
			PublishedAt: time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC),
			Prerelease:  true,
		},
		RecommendedAsset: &service.ReleaseAsset{
			Name:        "kks-0.2.0-beta.1-arm64.dmg",
			DownloadURL: "https://github.com/lemonsoul-x/kks/releases/download/v0.2.0-beta.1/kks-0.2.0-beta.1-arm64.dmg",
			Size:        19 << 20,
		},
	}

	tt := ui.NewTester(a.view, 1180, 780)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	for _, s := range tt.Texts() {
		if strings.ContainsFunc(s, func(r rune) bool { return unicode.Is(unicode.Han, r) }) || strings.Contains(s, "%!") {
			t.Errorf("英文更新弹窗存在未翻译或格式错误文案: %q", s)
		}
	}
}
