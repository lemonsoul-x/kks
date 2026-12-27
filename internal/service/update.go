package service

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"kks/internal/i18n"
)

const (
	// DefaultUpdateRepo 是检查更新默认查询的 GitHub 仓库。
	DefaultUpdateRepo = "lemonsoul-x/kks"
	// DefaultGitHubAPI 是 GitHub REST API 基础地址。
	DefaultGitHubAPI = "https://api.github.com"
	// FallbackAppVersion 在非打包运行（如 go run / 单元测试）且未注入构建版本号时兜底。
	FallbackAppVersion = "0.1.1"
)

// ReleaseAsset 描述 GitHub Release 下的单个可下载附件。
type ReleaseAsset struct {
	Name        string
	DownloadURL string `json:"browser_download_url"`
	Size        int64
}

// ReleaseInfo 描述一个已发布的 GitHub Release 信息。
type ReleaseInfo struct {
	TagName     string
	Version     string
	Name        string
	Body        string
	HTMLURL     string
	PublishedAt time.Time
	Prerelease  bool
	Assets      []ReleaseAsset
}

// UpdateResult 是单次检查更新的完整结果。
type UpdateResult struct {
	CurrentVersion   string
	Latest           *ReleaseInfo
	HasUpdate        bool
	RecommendedAsset *ReleaseAsset
	CheckedAt        time.Time
}

// UpdateChecker 通过 GitHub Releases REST API 检查新版本。
type UpdateChecker struct {
	Repo       string
	APIBase    string
	HTTPClient *http.Client
	GOOS       string
	GOARCH     string
}

type githubReleaseDTO struct {
	TagName     string         `json:"tag_name"`
	Name        string         `json:"name"`
	Body        string         `json:"body"`
	HTMLURL     string         `json:"html_url"`
	PublishedAt string         `json:"published_at"`
	Draft       bool           `json:"draft"`
	Prerelease  bool           `json:"prerelease"`
	Assets      []ReleaseAsset `json:"assets"`
}

// NormalizeVersion 去掉首尾空白与前缀 v/V，返回规范化版本号字符串。
func NormalizeVersion(v string) string {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "v")
	v = strings.TrimPrefix(v, "V")
	return strings.TrimSpace(v)
}

// DisplayVersion 返回带 v 前缀的展示版本号；空值回退到 FallbackAppVersion。
func DisplayVersion(v string) string {
	return "v" + cmp.Or(NormalizeVersion(v), FallbackAppVersion)
}

// 允许省略次版本和修订号，忽略构建元数据。
func parseSemver(raw string) (core [3]int, pre []string, ok bool) {
	s, _, _ := strings.Cut(raw, "+")
	main, suffix, _ := strings.Cut(s, "-")
	parts := strings.Split(main, ".")
	if len(parts) > len(core) {
		return
	}
	for i, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return
		}
		core[i] = n
	}
	if suffix != "" {
		pre = strings.Split(suffix, ".")
	}
	return core, pre, true
}

// CompareVersions 按语义化版本比较，非版本标签按原文排序。
func CompareVersions(a, b string) int {
	a, b = NormalizeVersion(a), NormalizeVersion(b)
	va, pa, oka := parseSemver(a)
	vb, pb, okb := parseSemver(b)
	if !oka || !okb {
		return strings.Compare(a, b)
	}
	if n := slices.Compare(va[:], vb[:]); n != 0 {
		return n
	}
	if len(pa) == 0 || len(pb) == 0 {
		return cmp.Compare(len(pb), len(pa))
	}
	return slices.CompareFunc(pa, pb, func(x, y string) int {
		nx, ex := strconv.ParseUint(x, 10, 64)
		ny, ey := strconv.ParseUint(y, 10, 64)
		switch {
		case ex == nil && ey == nil:
			return cmp.Compare(nx, ny)
		case ex == nil:
			return -1
		case ey == nil:
			return 1
		default:
			return strings.Compare(x, y)
		}
	})
}

// IsSafeExternalURL 仅允许打开 https 链接（本地测试环回地址除外）。
func IsSafeExternalURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	if u.Scheme == "http" {
		host := strings.ToLower(u.Hostname())
		if host == "localhost" || strings.HasSuffix(host, ".localhost") {
			return true
		}
		if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
			return true
		}
	}
	return false
}

// Check 向 GitHub Releases API 查询最新版本并与 currentVersion 比较。
func (c *UpdateChecker) Check(ctx context.Context, currentVersion string, includePrerelease bool) (UpdateResult, error) {
	cur := cmp.Or(NormalizeVersion(currentVersion), FallbackAppVersion)
	repo := cmp.Or(strings.TrimSpace(c.Repo), DefaultUpdateRepo)
	base := cmp.Or(strings.TrimRight(strings.TrimSpace(c.APIBase), "/"), DefaultGitHubAPI)
	client := c.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	res := UpdateResult{CurrentVersion: cur, CheckedAt: time.Now()}
	latest, err := fetchRelease(ctx, client, base, repo, cur, includePrerelease)
	if err != nil || latest == nil {
		return res, err
	}
	res.Latest = latest
	res.HasUpdate = CompareVersions(latest.Version, cur) > 0
	res.RecommendedAsset = SelectAsset(latest.Assets, cmp.Or(c.GOOS, runtime.GOOS), cmp.Or(c.GOARCH, runtime.GOARCH))
	return res, nil
}

func doGitHubGet(ctx context.Context, client *http.Client, endpoint, curVersion string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "kks/"+curVersion)

	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("%s: %w", i18n.T("无法连接 GitHub，请检查网络或代理设置"), err)
	}
	return resp, nil
}

func githubStatusError(resp *http.Response) error {
	if (resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests) &&
		resp.Header.Get("X-RateLimit-Remaining") == "0" {
		return errors.New(i18n.T("GitHub API 请求频率已达上限，请稍后再试"))
	}
	return fmt.Errorf(i18n.T("GitHub 返回异常状态：%s"), resp.Status)
}

func fetchRelease(ctx context.Context, client *http.Client, base, repo, curVersion string, includePrerelease bool) (*ReleaseInfo, error) {
	// 正式版接口返回单个对象，预发布接口返回候选列表。
	endpoint := fmt.Sprintf("%s/repos/%s/releases", base, repo)
	var list []githubReleaseDTO
	var latest githubReleaseDTO
	var target any = &latest
	limit := int64(2 << 20)
	if includePrerelease {
		endpoint += "?per_page=20"
		target = &list
		limit = 4 << 20
	} else {
		endpoint += "/latest"
	}
	resp, err := doGitHubGet(ctx, client, endpoint, curVersion)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, githubStatusError(resp)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, limit)).Decode(target); err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T("解析 GitHub Release 数据失败"), err)
	}
	if !includePrerelease {
		list = []githubReleaseDTO{latest}
	}
	var best *ReleaseInfo
	for _, dto := range list {
		if dto.Draft || NormalizeVersion(dto.TagName) == "" {
			continue
		}
		info := convertRelease(dto, repo)
		if best == nil || CompareVersions(info.Version, best.Version) > 0 {
			best = info
		}
	}
	return best, nil
}

func convertRelease(dto githubReleaseDTO, repo string) *ReleaseInfo {
	ver := NormalizeVersion(dto.TagName)
	htmlURL := strings.TrimSpace(dto.HTMLURL)
	if !IsSafeExternalURL(htmlURL) {
		htmlURL = fmt.Sprintf("https://github.com/%s/releases/tag/%s", repo, url.PathEscape(dto.TagName))
	}
	published, _ := time.Parse(time.RFC3339, dto.PublishedAt)
	assets := slices.DeleteFunc(dto.Assets, func(a ReleaseAsset) bool { return !IsSafeExternalURL(a.DownloadURL) })
	return &ReleaseInfo{
		TagName:     dto.TagName,
		Version:     ver,
		Name:        cmp.Or(strings.TrimSpace(dto.Name), dto.TagName),
		Body:        dto.Body,
		HTMLURL:     htmlURL,
		PublishedAt: published,
		Prerelease:  dto.Prerelease,
		Assets:      assets,
	}
}

// SelectAsset 为指定平台与架构挑选最合适的安装包附件；无匹配项时返回 nil。
func SelectAsset(assets []ReleaseAsset, goos, goarch string) *ReleaseAsset {
	bestScore := 0
	bestIdx := -1
	for i, a := range assets {
		if score := scoreAsset(a.Name, goos, goarch); score > bestScore {
			bestScore = score
			bestIdx = i
		}
	}
	if bestIdx < 0 {
		return nil
	}
	matched := assets[bestIdx]
	return &matched
}

func scoreAsset(name, goos, goarch string) int {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" {
		return 0
	}
	// 忽略校验和、签名与清单等非安装包文件。
	for _, skip := range []string{"sha256", "checksum", ".sig", ".asc", ".txt", ".json", ".delta"} {
		if strings.Contains(lower, skip) {
			return 0
		}
	}

	archScore := matchArch(lower, goos, goarch)
	if archScore == 0 {
		return 0
	}

	switch goos {
	case "darwin":
		if strings.Contains(lower, "windows") || strings.Contains(lower, "linux") ||
			strings.HasSuffix(lower, ".exe") || strings.HasSuffix(lower, ".msi") ||
			strings.HasSuffix(lower, ".deb") || strings.HasSuffix(lower, ".rpm") {
			return 0
		}
		switch {
		case strings.HasSuffix(lower, ".dmg"):
			return 100 + archScore
		case strings.HasSuffix(lower, ".pkg"):
			return 80 + archScore
		case (strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".zip")) &&
			(strings.Contains(lower, "darwin") || strings.Contains(lower, "macos")):
			return 60 + archScore
		}
	case "windows":
		if strings.Contains(lower, "darwin") || strings.Contains(lower, "macos") || strings.Contains(lower, "linux") ||
			strings.HasSuffix(lower, ".dmg") || strings.HasSuffix(lower, ".deb") || strings.HasSuffix(lower, ".rpm") {
			return 0
		}
		switch {
		case strings.HasSuffix(lower, ".exe") && strings.Contains(lower, "setup"):
			return 100 + archScore
		case strings.HasSuffix(lower, ".msi"):
			return 90 + archScore
		case strings.HasSuffix(lower, ".exe"):
			return 80 + archScore
		case strings.HasSuffix(lower, ".zip") && (strings.Contains(lower, "windows") || strings.Contains(lower, "win")):
			return 60 + archScore
		}
	case "linux":
		if strings.Contains(lower, "darwin") || strings.Contains(lower, "macos") || strings.Contains(lower, "windows") ||
			strings.HasSuffix(lower, ".dmg") || strings.HasSuffix(lower, ".exe") || strings.HasSuffix(lower, ".msi") {
			return 0
		}
		switch {
		case strings.HasSuffix(lower, ".tar.gz"):
			return 100 + archScore
		case strings.HasSuffix(lower, ".deb"):
			return 90 + archScore
		case strings.HasSuffix(lower, ".rpm"):
			return 85 + archScore
		case strings.HasSuffix(lower, ".appimage"):
			return 80 + archScore
		}
	}
	return 0
}

func matchArch(lower, goos, goarch string) int {
	match := strings.Contains(lower, goarch)
	switch goarch {
	case "amd64":
		match = match || strings.Contains(lower, "x86_64") || strings.Contains(lower, "x64")
	case "arm64":
		match = match || strings.Contains(lower, "aarch64")
	default:
		if !match {
			return 0
		}
	}
	if match {
		return 20
	}
	if goos == "darwin" && strings.Contains(lower, "universal") {
		return 10
	}
	return 0
}

// FormatByteSize 将字节数格式化为易读的文件大小。
func FormatByteSize(size int64) string {
	if size <= 0 {
		return ""
	}
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)
	switch {
	case size >= gb:
		return fmt.Sprintf("%.2f GB", float64(size)/float64(gb))
	case size >= mb:
		return fmt.Sprintf("%.1f MB", float64(size)/float64(mb))
	case size >= kb:
		return fmt.Sprintf("%.0f KB", float64(size)/float64(kb))
	default:
		return fmt.Sprintf("%d B", size)
	}
}

// NoteKind 表示 Release Notes 轻量解析后的段落类型。
type NoteKind int

const (
	NoteParagraph NoteKind = iota
	NoteHeading
	NoteBullet
	NoteQuote
)

// NoteBlock 是供原生更新弹窗渲染的单条发布说明。
type NoteBlock struct {
	Kind NoteKind
	Text string
}

// ParseReleaseNotes 将 GitHub Release 的 Markdown 正文整理为适合原生弹窗阅读的文本块。
func ParseReleaseNotes(body string) []NoteBlock {
	raw := strings.ReplaceAll(body, "\r\n", "\n")
	lines := strings.Split(raw, "\n")
	var out []NoteBlock
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || trimmed == "---" || trimmed == "***" {
			continue
		}
		// 跳过 Markdown 表格分隔行（如 | --- | --- |）。
		if strings.HasPrefix(trimmed, "|") && isTableSeparator(trimmed) {
			continue
		}
		switch {
		case strings.HasPrefix(trimmed, "#"):
			text := strings.TrimSpace(strings.TrimLeft(trimmed, "#"))
			if text != "" {
				out = append(out, NoteBlock{Kind: NoteHeading, Text: stripInlineMarkdown(text)})
			}
		case strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "* "):
			text := strings.TrimSpace(trimmed[2:])
			if text != "" {
				out = append(out, NoteBlock{Kind: NoteBullet, Text: stripInlineMarkdown(text)})
			}
		case strings.HasPrefix(trimmed, "> "):
			text := strings.TrimSpace(trimmed[2:])
			if text != "" {
				out = append(out, NoteBlock{Kind: NoteQuote, Text: stripInlineMarkdown(text)})
			}
		case strings.HasPrefix(trimmed, "|") && strings.HasSuffix(trimmed, "|"):
			cells := strings.Split(strings.Trim(trimmed, "|"), "|")
			parts := make([]string, 0, len(cells))
			for _, cell := range cells {
				if s := stripInlineMarkdown(strings.TrimSpace(cell)); s != "" {
					parts = append(parts, s)
				}
			}
			if len(parts) > 0 {
				out = append(out, NoteBlock{Kind: NoteParagraph, Text: strings.Join(parts, " · ")})
			}
		default:
			if text := stripInlineMarkdown(trimmed); text != "" {
				out = append(out, NoteBlock{Kind: NoteParagraph, Text: text})
			}
		}
	}
	return out
}

func isTableSeparator(line string) bool {
	trimmed := strings.Trim(line, "| ")
	if trimmed == "" {
		return false
	}
	for _, r := range trimmed {
		if r != '-' && r != ':' && r != '|' && r != ' ' {
			return false
		}
	}
	return true
}

func stripInlineMarkdown(s string) string {
	// 将 [文字](链接) 还原为纯文字。
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] == '[' {
			if closeBracket := strings.IndexByte(s[i+1:], ']'); closeBracket >= 0 {
				afterBracket := i + 1 + closeBracket + 1
				if afterBracket < len(s) && s[afterBracket] == '(' {
					if closeParen := strings.IndexByte(s[afterBracket+1:], ')'); closeParen >= 0 {
						b.WriteString(s[i+1 : i+1+closeBracket])
						i = afterBracket + 1 + closeParen + 1
						continue
					}
				}
			}
		}
		b.WriteByte(s[i])
		i++
	}
	out := b.String()
	out = strings.ReplaceAll(out, "**", "")
	out = strings.ReplaceAll(out, "__", "")
	out = strings.ReplaceAll(out, "`", "")
	return strings.TrimSpace(out)
}
