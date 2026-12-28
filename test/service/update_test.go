package service_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"kks/internal/service"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func newMockHTTPClient(handler http.HandlerFunc) *http.Client {
	return &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			rec := httptest.NewRecorder()
			handler(rec, r)
			return rec.Result(), nil
		}),
	}
}

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"v0.1", "0.1.0", 0},
		{"1.0.0-12", "1.0.0-2a", -1},
		{"1.0.0-alpha.1", "1.0.0-alpha.2", -1},
		{"vdev", "vbeta", 1},
		{"0.1.1", "v0.1", 1},
		{"v0.2", "0.1.9", 1},
		{"v0.1.1", "v0.1.2", -1},
		{"v1.2.3", "V1.2.3", 0},
		{"1.0.0-beta.2", "1.0.0-beta.10", -1},
		{"1.0.0-beta.10", "1.0.0-beta.2", 1},
		{"1.0.0-rc.1", "1.0.0", -1},
		{"1.0.0", "1.0.0-rc.1", 1},
		{"1.0.0-alpha", "1.0.0-alpha.1", -1},
		{"1.0.0+build.1", "1.0.0+build.2", 0},
	}
	for _, tc := range cases {
		if got := service.CompareVersions(tc.a, tc.b); got != tc.want {
			t.Errorf("CompareVersions(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestSelectAsset(t *testing.T) {
	assets := []service.ReleaseAsset{
		{Name: "SHA256SUMS.txt", DownloadURL: "https://example.com/SHA256SUMS.txt", Size: 512},
		{Name: "kks-0.2.0-arm64.dmg", DownloadURL: "https://example.com/kks-0.2.0-arm64.dmg", Size: 20 << 20},
		{Name: "kks-0.2.0-amd64.dmg", DownloadURL: "https://example.com/kks-0.2.0-amd64.dmg", Size: 21 << 20},
		{Name: "kks-setup-0.2.0-amd64.exe", DownloadURL: "https://example.com/kks-setup-0.2.0-amd64.exe", Size: 18 << 20},
		{Name: "kks-setup-0.2.0-arm64.exe", DownloadURL: "https://example.com/kks-setup-0.2.0-arm64.exe", Size: 17 << 20},
		{Name: "kks-0.2.0-linux-amd64.tar.gz", DownloadURL: "https://example.com/kks-0.2.0-linux-amd64.tar.gz", Size: 15 << 20},
		{Name: "kks_0.2.0_amd64.deb", DownloadURL: "https://example.com/kks_0.2.0_amd64.deb", Size: 16 << 20},
	}

	cases := []struct {
		goos, goarch string
		wantName     string
	}{
		{"darwin", "arm64", "kks-0.2.0-arm64.dmg"},
		{"darwin", "amd64", "kks-0.2.0-amd64.dmg"},
		{"windows", "amd64", "kks-setup-0.2.0-amd64.exe"},
		{"windows", "arm64", "kks-setup-0.2.0-arm64.exe"},
		{"linux", "amd64", "kks-0.2.0-linux-amd64.tar.gz"},
		{"linux", "arm64", ""},
	}
	for _, tc := range cases {
		got := service.SelectAsset(assets, tc.goos, tc.goarch)
		if tc.wantName == "" {
			if got != nil {
				t.Errorf("SelectAsset(%s/%s) = %q, want nil", tc.goos, tc.goarch, got.Name)
			}
			continue
		}
		if got == nil || got.Name != tc.wantName {
			name := "<nil>"
			if got != nil {
				name = got.Name
			}
			t.Errorf("SelectAsset(%s/%s) = %s, want %s", tc.goos, tc.goarch, name, tc.wantName)
		}
	}

	universal := []service.ReleaseAsset{
		{Name: "kks-0.2.0-universal.dmg", DownloadURL: "https://example.com/universal.dmg", Size: 30 << 20},
	}
	if got := service.SelectAsset(universal, "darwin", "arm64"); got == nil || got.Name != "kks-0.2.0-universal.dmg" {
		t.Fatalf("macOS 应支持 universal 安装包回退，实际: %+v", got)
	}
}

func TestUpdateCheckerLatest(t *testing.T) {
	var gotPath, gotAccept, gotUA string
	client := newMockHTTPClient(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAccept = r.Header.Get("Accept")
		gotUA = r.Header.Get("User-Agent")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tag_name":     "v0.2.0",
			"name":         "KKS v0.2.0",
			"body":         "### 新特性\n- 支持检查更新",
			"html_url":     "https://github.com/lemonsoul-x/kks/releases/tag/v0.2.0",
			"published_at": "2026-12-27T10:00:00Z",
			"draft":        false,
			"prerelease":   false,
			"assets": []map[string]any{
				{"name": "kks-0.2.0-arm64.dmg", "browser_download_url": "https://github.com/lemonsoul-x/kks/releases/download/v0.2.0/kks-0.2.0-arm64.dmg", "size": 19_400_000},
				{"name": "unsafe.dmg", "browser_download_url": "javascript:alert(1)", "size": 100},
			},
		})
	})

	checker := &service.UpdateChecker{
		Repo:       "lemonsoul-x/kks",
		APIBase:    "https://api.github.com",
		HTTPClient: client,
		GOOS:       "darwin",
		GOARCH:     "arm64",
	}

	res, err := checker.Check(context.Background(), "0.1.1", false)
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if gotPath != "/repos/lemonsoul-x/kks/releases/latest" {
		t.Errorf("unexpected path %q", gotPath)
	}
	if gotAccept != "application/vnd.github+json" || !strings.HasPrefix(gotUA, "kks/0.1.1") {
		t.Errorf("unexpected headers: Accept=%q UA=%q", gotAccept, gotUA)
	}
	if !res.HasUpdate || res.Latest == nil || res.Latest.Version != "0.2.0" {
		t.Fatalf("unexpected update result: %+v", res)
	}
	if len(res.Latest.Assets) != 1 || res.RecommendedAsset == nil || res.RecommendedAsset.Name != "kks-0.2.0-arm64.dmg" {
		t.Fatalf("unexpected assets: %+v recommended=%+v", res.Latest.Assets, res.RecommendedAsset)
	}

	// 已是最新版本
	upToDate, err := checker.Check(context.Background(), "v0.2.0", false)
	if err != nil {
		t.Fatalf("Check up-to-date failed: %v", err)
	}
	if upToDate.HasUpdate {
		t.Fatalf("expected HasUpdate=false for same version")
	}
}

func TestUpdateChecker404AndRateLimit(t *testing.T) {
	status := http.StatusNotFound
	rateLimitZero := false
	client := newMockHTTPClient(func(w http.ResponseWriter, r *http.Request) {
		if rateLimitZero {
			w.Header().Set("X-RateLimit-Remaining", "0")
		}
		w.WriteHeader(status)
	})

	checker := &service.UpdateChecker{Repo: "lemonsoul-x/kks", APIBase: "https://api.github.com", HTTPClient: client}

	res, err := checker.Check(context.Background(), "0.1.1", false)
	if err != nil || res.HasUpdate || res.Latest != nil {
		t.Fatalf("404 应视作暂无发布而非报错: res=%+v err=%v", res, err)
	}

	status = http.StatusForbidden
	rateLimitZero = true
	_, err = checker.Check(context.Background(), "0.1.1", false)
	if err == nil || !strings.Contains(err.Error(), "频率") {
		t.Fatalf("期望返回限流提示，实际: %v", err)
	}
}

func TestUpdateCheckerPrereleases(t *testing.T) {
	client := newMockHTTPClient(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/lemonsoul-x/kks/releases" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"tag_name": "v9.9.9", "draft": true, "prerelease": false},
			{"tag_name": "v0.1.1", "draft": false, "prerelease": false},
			{"tag_name": "v0.2.0-beta.2", "draft": false, "prerelease": true},
			{"tag_name": "v0.2.0-beta.10", "draft": false, "prerelease": true, "html_url": "https://github.com/lemonsoul-x/kks/releases/tag/v0.2.0-beta.10"},
		})
	})

	checker := &service.UpdateChecker{Repo: "lemonsoul-x/kks", APIBase: "https://api.github.com", HTTPClient: client}
	res, err := checker.Check(context.Background(), "0.1.1", true)
	if err != nil {
		t.Fatalf("Check prerelease failed: %v", err)
	}
	if !res.HasUpdate || res.Latest == nil || res.Latest.TagName != "v0.2.0-beta.10" || !res.Latest.Prerelease {
		t.Fatalf("期望选中最高预发布版本 v0.2.0-beta.10，实际: %+v", res.Latest)
	}
}

func TestParseReleaseNotes(t *testing.T) {
	md := strings.Join([]string{
		"### ✨ 新特性",
		"",
		"- **检查更新**：通过 [GitHub Release](https://github.com/lemonsoul-x/kks/releases) 检查新版本（`v0.2.0`）。",
		"> 提示：macOS 首次打开请允许运行。",
		"| 平台 | 安装包 |",
		"| --- | --- |",
		"| **macOS** | `kks-0.2.0-arm64.dmg` |",
	}, "\n")

	blocks := service.ParseReleaseNotes(md)
	if len(blocks) != 5 {
		t.Fatalf("期望 5 条解析结果，实际 %d: %+v", len(blocks), blocks)
	}
	if blocks[0].Kind != service.NoteHeading || blocks[0].Text != "✨ 新特性" {
		t.Errorf("heading mismatch: %+v", blocks[0])
	}
	if blocks[1].Kind != service.NoteBullet || !strings.Contains(blocks[1].Text, "检查更新：通过 GitHub Release 检查新版本（v0.2.0）。") {
		t.Errorf("bullet mismatch: %+v", blocks[1])
	}
	if blocks[2].Kind != service.NoteQuote || !strings.Contains(blocks[2].Text, "提示") {
		t.Errorf("quote mismatch: %+v", blocks[2])
	}
	if blocks[4].Text != "macOS · kks-0.2.0-arm64.dmg" {
		t.Errorf("table row mismatch: %+v", blocks[4])
	}
}
