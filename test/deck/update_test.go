package deck_test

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
	a.RestoreConfig(dir, nil)
	a.Update.CurrentVersionFn = func() string { return "0.1.1" }
	a.Update.OpenURLFn = func(u string) error {
		opened = append(opened, u)
		return nil
	}
	a.Update.Checker = &service.UpdateChecker{
		Repo:       "lemonsoul-x/kks",
		APIBase:    "https://api.github.com",
		HTTPClient: client,
		GOOS:       "darwin",
		GOARCH:     "arm64",
	}
	a.OpenPage("/settings")

	tt := ui.NewTester(a.View, 1200, 1280)
	tt.Frame()
	settleView(tt)

	requireText(t, tt, "软件更新", "检查更新")

	mustClick(t, tt, "检查更新")
	tt.Frame()

	if !a.Update.ModalOpen {
		t.Fatal("手动检查发现新版本后应打开更新弹窗")
	}
	checkText(t, tt, "发现新版本", "v0.1.1 → v0.2.0", "新增 GitHub Release 自动检查更新功能", "kks-0.2.0-arm64.dmg · 18.0 MB", "新版本 v0.2.0")

	mustClick(t, tt, "前往 Release 页面")
	tt.Frame()
	if len(opened) != 1 || opened[0] != "https://github.com/lemonsoul-x/kks/releases/tag/v0.2.0" {
		t.Fatalf("Release 页面链接不符: %v", opened)
	}

	mustClick(t, tt, "下载安装包")
	tt.Frame()
	if len(opened) != 2 || opened[1] != "https://github.com/lemonsoul-x/kks/releases/download/v0.2.0/kks-0.2.0-arm64.dmg" {
		t.Fatalf("下载链接不符: %v", opened)
	}
	if a.Update.ModalOpen {
		t.Fatal("点击下载安装包后应关闭更新弹窗")
	}

	// 从状态栏胶囊重新打开更新弹窗并跳过此版本
	mustClick(t, tt, "新版本 v0.2.0")
	tt.Frame()
	if !a.Update.ModalOpen {
		t.Fatal("点击状态栏胶囊应打开更新弹窗")
	}
	mustClick(t, tt, "跳过此版本")
	tt.Frame()
	if a.Update.ModalOpen || a.HasAvailableUpdate() {
		t.Fatal("跳过此版本后应关闭弹窗并隐藏状态栏提示")
	}

	// 重新启动恢复配置后，静默检查不应再次提示已跳过的版本
	b := newApp()
	b.RestoreConfig(dir, nil)
	if b.Update.SkippedVersion != "v0.2.0" {
		t.Fatalf("跳过版本未持久化，恢复得到 %q", b.Update.SkippedVersion)
	}
	b.Update.CurrentVersionFn = func() string { return "0.1.1" }
	b.Update.Checker = a.Update.Checker
	b.CheckForUpdates(false)
	if b.Update.ModalOpen || b.HasAvailableUpdate() {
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
	a.RestoreConfig(dir, nil)
	a.Update.CurrentVersionFn = func() string { return "0.1.1" }
	a.Update.Checker = &service.UpdateChecker{
		Repo:       "lemonsoul-x/kks",
		APIBase:    "https://api.github.com",
		HTTPClient: client,
	}

	a.CheckForUpdates(true)
	if a.Update.ModalOpen {
		t.Fatal("已是最新版本时不应弹出更新窗口")
	}
	hint, isErr, isAvail := a.UpdateStatusHint()
	if isErr || isAvail || !strings.Contains(hint, "已是最新版本") {
		t.Fatalf("状态文案异常: hint=%q isErr=%v isAvail=%v", hint, isErr, isAvail)
	}

	a.SetAutoUpdate(false)
	a.SetIncludePrerelease(true)

	b := newApp()
	b.RestoreConfig(dir, nil)
	if b.Update.AutoCheck || !b.Update.IncludePrerelease {
		t.Fatalf("更新偏好未正确持久化: autoCheck=%v includePrerelease=%v", b.Update.AutoCheck, b.Update.IncludePrerelease)
	}
}

func TestUpdateModalEnglish(t *testing.T) {
	defer i18n.Set(i18n.Default)
	i18n.Set("en")

	a := newApp()
	a.Update.CurrentVersionFn = func() string { return "0.1.1" }
	a.Update.HasChecked = true
	a.Update.ModalOpen = true
	a.Update.LastResult = service.UpdateResult{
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

	tt := ui.NewTester(a.View, 1180, 780)
	tt.Frame()
	settleView(tt)
	for _, s := range tt.Texts() {
		if strings.ContainsFunc(s, func(r rune) bool { return unicode.Is(unicode.Han, r) }) || strings.Contains(s, "%!") {
			t.Errorf("英文更新弹窗存在未翻译或格式错误文案: %q", s)
		}
	}
}
