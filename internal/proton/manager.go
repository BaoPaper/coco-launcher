package proton

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// VariantKind identifies a supported downloadable Proton distribution.
type VariantKind string

const (
	VariantDW VariantKind = "dw"
	VariantGE VariantKind = "ge"
)

// VariantSpec defines upstream release endpoints and naming conventions for a Proton distribution.
type VariantSpec struct {
	Kind          VariantKind
	Label         string
	LatestDirName string
	LatestAPI     string
	ReleasesAPI   string
	TagPrefix     string
	ArchiveExts   []string
	MinMajor      int
	MinMinor      int
}

// Variants lists the supported Proton distributions in UI display order.
var Variants = []VariantSpec{
	{
		Kind:          VariantDW,
		Label:         "DW-Proton",
		LatestDirName: "DW-Proton Latest",
		LatestAPI:     "https://dawn.wine/api/v1/repos/dawn-winery/dwproton/releases/latest",
		ReleasesAPI:   "https://dawn.wine/api/v1/repos/dawn-winery/dwproton/releases",
		TagPrefix:     "dwproton-",
		ArchiveExts:   dwArchiveExts(),
	},
	{
		Kind:          VariantGE,
		Label:         "GE-Proton",
		LatestDirName: "GE-Proton Latest",
		LatestAPI:     "https://api.github.com/repos/GloriousEggroll/proton-ge-custom/releases/latest",
		ReleasesAPI:   "https://api.github.com/repos/GloriousEggroll/proton-ge-custom/releases",
		TagPrefix:     "GE-Proton",
		ArchiveExts:   []string{".tar.gz", ".tar.xz"},
		MinMajor:      9,
		MinMinor:      1,
	},
}

func dwArchiveExts() []string {
	if runtime.GOARCH == "arm64" {
		return []string{"aarch64.tar.xz", "arm64.tar.xz", ".tar.xz"}
	}
	return []string{"x86_64.tar.xz"}
}

// SpecForKind returns the variant configuration for kind.
func SpecForKind(kind VariantKind) (VariantSpec, bool) {
	for _, v := range Variants {
		if v.Kind == kind {
			return v, true
		}
	}
	return VariantSpec{}, false
}

// LatestKindForPath reports which managed Latest variant protonPath points to, if any.
func LatestKindForPath(managedDir, protonPath string) (VariantKind, bool) {
	if strings.TrimSpace(managedDir) == "" || strings.TrimSpace(protonPath) == "" {
		return "", false
	}
	cleanTarget := filepath.Clean(protonPath)
	for _, v := range Variants {
		if filepath.Clean(filepath.Join(managedDir, v.LatestDirName)) == cleanTarget {
			return v.Kind, true
		}
	}
	return "", false
}

// Release describes an upstream Proton release and its selected downloadable archive.
type Release struct {
	Kind        VariantKind
	TagName     string
	DisplayName string
	PublishedAt time.Time
	AssetName   string
	DownloadURL string
	AssetSize   int64
}

// LatestStatus captures the local vs upstream state of a rolling Latest track.
type LatestStatus struct {
	Kind             VariantKind
	LatestDir        string
	Installed        bool
	InstalledVersion string
	Latest           *Release
	NeedsUpdate      bool
	CheckedAt        time.Time
	Err              error
}

// RateLimitError indicates an exhausted GitHub API quota.
type RateLimitError struct {
	ResetAt  time.Time
	HasToken bool
}

func (e *RateLimitError) Error() string {
	var msg strings.Builder
	msg.WriteString("GitHub API 请求频率已达上限")
	if !e.ResetAt.IsZero() {
		msg.WriteString("（将于 " + e.ResetAt.Local().Format("15:04") + " 重置）")
	}
	if !e.HasToken {
		msg.WriteString("，可设置环境变量 GITHUB_TOKEN 提升限额")
	}
	return msg.String()
}

// GitHubToken returns the GitHub API token from GITHUB_TOKEN (or GH_TOKEN fallback).
func GitHubToken() string {
	if tok := strings.TrimSpace(os.Getenv("GITHUB_TOKEN")); tok != "" {
		return tok
	}
	return strings.TrimSpace(os.Getenv("GH_TOKEN"))
}

// HasGitHubToken reports whether a GitHub API token environment variable is configured.
func HasGitHubToken() bool {
	return GitHubToken() != ""
}

const userAgent = "coco-launcher"

func applyAPIHeaders(req *http.Request) {
	req.Header.Set("User-Agent", userAgent)
	if req.URL != nil && strings.EqualFold(req.URL.Hostname(), "api.github.com") {
		if tok := GitHubToken(); tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
	}
}

type apiAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
}

type apiRelease struct {
	TagName     string     `json:"tag_name"`
	PublishedAt time.Time  `json:"published_at"`
	CreatedAt   time.Time  `json:"created_at"`
	Draft       bool       `json:"draft"`
	Prerelease  bool       `json:"prerelease"`
	Assets      []apiAsset `json:"assets"`
}

var (
	apiClient      = &http.Client{Timeout: 30 * time.Second}
	downloadClient = newDownloadClient()
)

func newDownloadClient() *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.ResponseHeaderTimeout = 30 * time.Second
	return &http.Client{Transport: tr}
}

func checkAPIResponse(resp *http.Response) error {
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	if (resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests) &&
		resp.Header.Get("X-RateLimit-Remaining") == "0" {
		var resetAt time.Time
		if raw := strings.TrimSpace(resp.Header.Get("X-RateLimit-Reset")); raw != "" {
			if sec, err := strconv.ParseInt(raw, 10, 64); err == nil && sec > 0 {
				resetAt = time.Unix(sec, 0)
			}
		}
		return &RateLimitError{
			ResetAt:  resetAt,
			HasToken: HasGitHubToken(),
		}
	}
	return fmt.Errorf("HTTP %d", resp.StatusCode)
}

func selectAsset(assets []apiAsset, archiveExts []string) (apiAsset, bool) {
	var foreignTokens []string
	switch runtime.GOARCH {
	case "amd64":
		foreignTokens = []string{"aarch64", "arm64"}
	case "arm64":
		foreignTokens = []string{"x86_64", "amd64"}
	}

	for _, ext := range archiveExts {
		for _, a := range assets {
			if !strings.HasSuffix(a.Name, ext) {
				continue
			}
			foreign := false
			for _, tok := range foreignTokens {
				if strings.Contains(a.Name, tok) {
					foreign = true
					break
				}
			}
			if !foreign && strings.TrimSpace(a.BrowserDownloadURL) != "" {
				return a, true
			}
		}
	}
	return apiAsset{}, false
}

func displayNameForTag(spec VariantSpec, tag string) string {
	switch spec.Kind {
	case VariantDW:
		return "DW-Proton-" + strings.TrimPrefix(tag, spec.TagPrefix)
	default:
		return tag
	}
}

func releaseFromAPI(spec VariantSpec, raw apiRelease) (Release, bool) {
	if raw.Draft {
		return Release{}, false
	}
	tag := strings.TrimSpace(raw.TagName)
	if tag == "" || (spec.TagPrefix != "" && !strings.HasPrefix(tag, spec.TagPrefix)) {
		return Release{}, false
	}
	if spec.MinMajor > 0 {
		major, minor, ok := parseMajorMinor(strings.TrimPrefix(tag, spec.TagPrefix))
		if !ok || major < spec.MinMajor || (major == spec.MinMajor && minor < spec.MinMinor) {
			return Release{}, false
		}
	}
	asset, ok := selectAsset(raw.Assets, spec.ArchiveExts)
	if !ok {
		return Release{}, false
	}
	pub := raw.PublishedAt
	if pub.IsZero() {
		pub = raw.CreatedAt
	}
	return Release{
		Kind:        spec.Kind,
		TagName:     tag,
		DisplayName: displayNameForTag(spec, tag),
		PublishedAt: pub,
		AssetName:   asset.Name,
		DownloadURL: asset.BrowserDownloadURL,
		AssetSize:   asset.Size,
	}, true
}

func parseMajorMinor(ver string) (int, int, bool) {
	parts := strings.SplitN(ver, "-", 3)
	if len(parts) < 2 {
		return 0, 0, false
	}
	major, err1 := strconv.Atoi(parts[0])
	minor, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	return major, minor, true
}

var nextLinkRe = regexp.MustCompile(`<([^>]+)>;\s*rel="next"`)

func parseNextLink(header string) string {
	m := nextLinkRe.FindStringSubmatch(header)
	if len(m) < 2 {
		return ""
	}
	return m[1]
}

// FetchLatestRelease queries the latest upstream release metadata for kind.
func FetchLatestRelease(ctx context.Context, kind VariantKind) (Release, error) {
	spec, ok := SpecForKind(kind)
	if !ok {
		return Release{}, fmt.Errorf("unknown proton variant %q", kind)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, spec.LatestAPI, nil)
	if err != nil {
		return Release{}, err
	}
	applyAPIHeaders(req)

	resp, err := apiClient.Do(req)
	if err != nil {
		return Release{}, err
	}
	defer resp.Body.Close()

	if err := checkAPIResponse(resp); err != nil {
		return Release{}, err
	}

	var raw apiRelease
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return Release{}, fmt.Errorf("解析版本信息失败: %w", err)
	}
	asset, ok := selectAsset(raw.Assets, spec.ArchiveExts)
	if !ok {
		return Release{}, fmt.Errorf("最新版本没有匹配的压缩包")
	}
	pub := raw.PublishedAt
	if pub.IsZero() {
		pub = raw.CreatedAt
	}
	return Release{
		Kind:        spec.Kind,
		TagName:     raw.TagName,
		DisplayName: displayNameForTag(spec, raw.TagName),
		PublishedAt: pub,
		AssetName:   asset.Name,
		DownloadURL: asset.BrowserDownloadURL,
		AssetSize:   asset.Size,
	}, nil
}

// FetchReleases lists available upstream releases for kind, following pagination links.
func FetchReleases(ctx context.Context, kind VariantKind) ([]Release, error) {
	spec, ok := SpecForKind(kind)
	if !ok {
		return nil, fmt.Errorf("unknown proton variant %q", kind)
	}

	u, err := url.Parse(spec.ReleasesAPI)
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("per_page", "100")
	u.RawQuery = q.Encode()
	nextURL := u.String()

	const maxPages = 5
	seen := make(map[string]struct{})
	var releases []Release

	for page := 0; page < maxPages && nextURL != ""; page++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, nextURL, nil)
		if err != nil {
			return nil, err
		}
		applyAPIHeaders(req)

		resp, err := apiClient.Do(req)
		if err != nil {
			return nil, err
		}

		apiErr := checkAPIResponse(resp)
		if apiErr != nil {
			resp.Body.Close()
			return nil, apiErr
		}

		var rawList []apiRelease
		decErr := json.NewDecoder(resp.Body).Decode(&rawList)
		linkHeader := resp.Header.Get("Link")
		resp.Body.Close()
		if decErr != nil {
			return nil, fmt.Errorf("解析发布列表失败: %w", decErr)
		}

		hitOlderThanMin := false
		for _, raw := range rawList {
			if _, dup := seen[raw.TagName]; dup {
				continue
			}
			seen[raw.TagName] = struct{}{}
			if spec.MinMajor > 0 && strings.HasPrefix(raw.TagName, spec.TagPrefix) {
				if major, minor, ok := parseMajorMinor(strings.TrimPrefix(raw.TagName, spec.TagPrefix)); ok {
					if major < spec.MinMajor || (major == spec.MinMajor && minor < spec.MinMinor) {
						hitOlderThanMin = true
					}
				}
			}
			if rel, ok := releaseFromAPI(spec, raw); ok {
				releases = append(releases, rel)
			}
		}

		if hitOlderThanMin {
			break
		}
		nextURL = parseNextLink(linkHeader)
	}

	return releases, nil
}

// InstalledVersion reads the upstream version tag recorded in <protonDir>/version.
func InstalledVersion(protonDir string) string {
	data, err := os.ReadFile(filepath.Join(protonDir, "version"))
	if err != nil {
		return ""
	}
	fields := strings.Fields(string(data))
	if len(fields) < 2 {
		return ""
	}
	return fields[1]
}

// NormalizeVersion normalizes release tags and `version` file strings for comparison.
func NormalizeVersion(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	v = strings.TrimPrefix(v, "v")
	for _, tok := range []string{"GE-Proton", "dwproton-", "DW-Proton-"} {
		v = strings.ReplaceAll(v, tok, "")
	}
	v = strings.TrimRight(v, "+")
	return strings.Trim(v, "-")
}

// RewriteCompatibilityToolVDF writes a Valve compatibilitytool.vdf declaring displayName.
func RewriteCompatibilityToolVDF(protonDir, displayName string) error {
	content := fmt.Sprintf(`"compatibilitytools"
{
  "compat_tools"
  {
    %q
    {
      "install_path" "."
      "display_name" %q
      "from_oslist"  "windows"
      "to_oslist"    "linux"
    }
  }
}
`, displayName, displayName)
	return os.WriteFile(filepath.Join(protonDir, "compatibilitytool.vdf"), []byte(content), 0o644)
}

// FindInstalledPath locates an installed non-Latest directory matching rel across searchDirs.
func FindInstalledPath(searchDirs []string, rel Release) string {
	isLatestName := func(name string) bool {
		for _, v := range Variants {
			if strings.EqualFold(name, v.LatestDirName) {
				return true
			}
		}
		return false
	}

	for _, dir := range searchDirs {
		for _, candidate := range []string{rel.TagName, rel.DisplayName} {
			if candidate == "" {
				continue
			}
			p := filepath.Join(dir, candidate)
			if Validate(p) == nil {
				return p
			}
		}
	}

	tagLower := strings.ToLower(rel.TagName)
	dispLower := strings.ToLower(rel.DisplayName)
	targetNorm := NormalizeVersion(rel.TagName)
	for _, dir := range searchDirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() && entry.Type()&os.ModeSymlink == 0 {
				continue
			}
			if isLatestName(entry.Name()) {
				continue
			}
			full := filepath.Join(dir, entry.Name())
			nameLower := strings.ToLower(entry.Name())
			if matchVersionBoundary(nameLower, tagLower) || matchVersionBoundary(nameLower, dispLower) {
				if Validate(full) == nil {
					return full
				}
				continue
			}
			if targetNorm != "" && Validate(full) == nil {
				if iv := InstalledVersion(full); matchesVariantVersion(rel.Kind, iv) && NormalizeVersion(iv) == targetNorm {
					return full
				}
			}
		}
	}
	return ""
}

func matchesVariantVersion(kind VariantKind, ver string) bool {
	lower := strings.ToLower(strings.TrimSpace(ver))
	for _, v := range Variants {
		if v.Kind == kind {
			continue
		}
		if v.TagPrefix != "" && strings.Contains(lower, strings.ToLower(v.TagPrefix)) {
			return false
		}
		if strings.Contains(lower, strings.ToLower(v.Label)) {
			return false
		}
	}
	return true
}

func matchVersionBoundary(haystack, needle string) bool {
	if needle == "" {
		return false
	}
	idx := strings.Index(haystack, needle)
	if idx < 0 {
		return false
	}
	end := idx + len(needle)
	if end < len(haystack) && haystack[end] >= '0' && haystack[end] <= '9' {
		return false
	}
	return true
}

// CheckLatestUpdate compares the local rolling Latest directory against upstream.
func CheckLatestUpdate(ctx context.Context, managedDir string, kind VariantKind) LatestStatus {
	spec, ok := SpecForKind(kind)
	if !ok {
		return LatestStatus{Kind: kind, Err: fmt.Errorf("unknown proton variant %q", kind), CheckedAt: time.Now()}
	}
	latestDir := filepath.Join(managedDir, spec.LatestDirName)
	installed := Validate(latestDir) == nil
	installedVer := ""
	if installed {
		installedVer = InstalledVersion(latestDir)
	}

	rel, err := FetchLatestRelease(ctx, kind)
	if err != nil {
		return LatestStatus{
			Kind:             kind,
			LatestDir:        latestDir,
			Installed:        installed,
			InstalledVersion: installedVer,
			CheckedAt:        time.Now(),
			Err:              err,
		}
	}

	needsUpdate := !installed || NormalizeVersion(installedVer) == "" ||
		NormalizeVersion(installedVer) != NormalizeVersion(rel.TagName)

	return LatestStatus{
		Kind:             kind,
		LatestDir:        latestDir,
		Installed:        installed,
		InstalledVersion: installedVer,
		Latest:           &rel,
		NeedsUpdate:      needsUpdate,
		CheckedAt:        time.Now(),
	}
}

// EnsureLatest ensures the rolling Latest directory for kind is installed and up to date.
// Returns (protonDir, updated, release, err).
func EnsureLatest(ctx context.Context, managedDir string, kind VariantKind, progress func(downloaded, total int64)) (string, bool, Release, error) {
	spec, ok := SpecForKind(kind)
	if !ok {
		return "", false, Release{}, fmt.Errorf("unknown proton variant %q", kind)
	}
	if err := os.MkdirAll(managedDir, 0o755); err != nil {
		return "", false, Release{}, fmt.Errorf("创建 Proton 目录失败: %w", err)
	}

	protonDir := filepath.Join(managedDir, spec.LatestDirName)
	rel, err := FetchLatestRelease(ctx, kind)
	if err != nil {
		return protonDir, false, Release{}, err
	}

	if Validate(protonDir) == nil {
		installed := InstalledVersion(protonDir)
		if installed != "" && NormalizeVersion(installed) == NormalizeVersion(rel.TagName) {
			return protonDir, false, rel, nil
		}
	}

	dest, err := InstallRelease(ctx, managedDir, rel, spec.LatestDirName, true, progress)
	if err != nil {
		return protonDir, false, rel, err
	}
	return dest, true, rel, nil
}

// InstallRelease downloads rel and extracts it into <managedDir>/<destName>.
// If destName is empty, rel.DisplayName is used.
func InstallRelease(
	ctx context.Context,
	managedDir string,
	rel Release,
	destName string,
	rewriteVDF bool,
	progress func(downloaded, total int64),
) (string, error) {
	if strings.TrimSpace(managedDir) == "" {
		return "", fmt.Errorf("managed proton directory is empty")
	}
	if err := os.MkdirAll(managedDir, 0o755); err != nil {
		return "", fmt.Errorf("创建目录 %s 失败: %w", managedDir, err)
	}
	if strings.TrimSpace(destName) == "" {
		destName = rel.DisplayName
	}
	if strings.TrimSpace(destName) == "" {
		destName = rel.TagName
	}
	destName = filepath.Base(destName)
	destPath := filepath.Join(managedDir, destName)

	tmpDir, err := os.MkdirTemp(managedDir, ".proton-tmp-*")
	if err != nil {
		return "", fmt.Errorf("创建临时目录失败: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rel.DownloadURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", userAgent)

	resp, err := downloadClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("下载失败: HTTP %d", resp.StatusCode)
	}

	total := resp.ContentLength
	if total <= 0 && rel.AssetSize > 0 {
		total = rel.AssetSize
	}

	reader := &progressReader{
		r:        resp.Body,
		total:    total,
		progress: progress,
	}

	if err := extractTarArchive(ctx, reader, rel.AssetName, tmpDir); err != nil {
		return "", err
	}

	extractedRoot, err := singleRootDir(tmpDir)
	if err != nil {
		return "", err
	}
	if err := Validate(extractedRoot); err != nil {
		return "", fmt.Errorf("解压内容缺少 proton 可执行文件: %w", err)
	}

	if err := replaceDirAtomic(extractedRoot, destPath); err != nil {
		return "", err
	}
	if rewriteVDF {
		if err := RewriteCompatibilityToolVDF(destPath, destName); err != nil {
			return "", fmt.Errorf("写入 compatibilitytool.vdf 失败: %w", err)
		}
	}
	return destPath, nil
}

// RemoveManaged removes a Proton installation strictly inside managedDir.
func RemoveManaged(managedDir, targetDir string) error {
	if !IsManagedPath(managedDir, targetDir) {
		return fmt.Errorf("只能删除位于 %s 内的 Proton 版本", managedDir)
	}
	return os.RemoveAll(filepath.Clean(targetDir))
}

type progressReader struct {
	r          io.Reader
	total      int64
	downloaded int64
	lastReport time.Time
	progress   func(downloaded, total int64)
}

func (p *progressReader) Read(buf []byte) (int, error) {
	n, err := p.r.Read(buf)
	if n > 0 {
		p.downloaded += int64(n)
		if p.progress != nil {
			now := time.Now()
			if err == io.EOF || now.Sub(p.lastReport) >= 120*time.Millisecond {
				p.lastReport = now
				p.progress(p.downloaded, p.total)
			}
		}
	}
	return n, err
}

func extractTarArchive(ctx context.Context, r io.Reader, assetName, destDir string) error {
	subCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	lower := strings.ToLower(assetName)
	var tarStream io.Reader
	var cleanup func() error

	switch {
	case strings.HasSuffix(lower, ".tar.gz"), strings.HasSuffix(lower, ".tgz"):
		gz, err := gzip.NewReader(r)
		if err != nil {
			return fmt.Errorf("解压 gzip 失败: %w", err)
		}
		tarStream = gz
		cleanup = gz.Close
	case strings.HasSuffix(lower, ".tar.xz"), strings.HasSuffix(lower, ".txz"):
		cmd := exec.CommandContext(subCtx, "xz", "-dc")
		cmd.Stdin = r
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			return fmt.Errorf("创建 xz 输出管道失败: %w", err)
		}
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Start(); err != nil {
			return fmt.Errorf("启动 xz 解压失败（请确认系统已安装 xz）: %w", err)
		}
		tarStream = stdout
		cleanup = func() error {
			if err := cmd.Wait(); err != nil {
				msg := strings.TrimSpace(stderr.String())
				if msg != "" {
					return fmt.Errorf("xz 解压失败: %s (%w)", msg, err)
				}
				return fmt.Errorf("xz 解压失败: %w", err)
			}
			return nil
		}
	default:
		return fmt.Errorf("不支持的归档格式: %s", assetName)
	}

	extractErr := extractTarStream(subCtx, tarStream, destDir)
	if extractErr != nil {
		cancel()
	}
	if cleanup != nil {
		cleanupErr := cleanup()
		if extractErr == nil && cleanupErr != nil {
			return cleanupErr
		}
	}
	return extractErr
}

func extractTarStream(ctx context.Context, r io.Reader, destDir string) error {
	tr := tar.NewReader(r)
	cleanBase := filepath.Clean(destDir)
	prefixWithSep := cleanBase + string(filepath.Separator)
	resolvedBase, err := filepath.EvalSymlinks(cleanBase)
	if err != nil {
		resolvedBase = cleanBase
	}

	type pendingLink struct {
		target string
		link   string
	}
	var hardlinks []pendingLink

	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("读取压缩包失败: %w", err)
		}

		name := filepath.Clean(hdr.Name)
		if name == "." || name == "" {
			continue
		}
		if filepath.IsAbs(name) || name == ".." || strings.HasPrefix(name, ".."+string(filepath.Separator)) {
			return fmt.Errorf("压缩包包含非法路径: %q", hdr.Name)
		}
		target := filepath.Join(cleanBase, name)
		if target != cleanBase && !strings.HasPrefix(target, prefixWithSep) {
			return fmt.Errorf("压缩包路径越界: %q", hdr.Name)
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := ensureSafeExtractParent(resolvedBase, cleanBase, target); err != nil {
				return err
			}
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := ensureSafeExtractParent(resolvedBase, cleanBase, filepath.Dir(target)); err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			_ = os.Remove(target)
			mode := os.FileMode(hdr.Mode) & 0o777
			if mode == 0 {
				mode = 0o644
			}
			f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(f, tr)
			closeErr := f.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
		case tar.TypeSymlink:
			if err := ensureSafeExtractParent(resolvedBase, cleanBase, filepath.Dir(target)); err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			_ = os.Remove(target)
			if err := os.Symlink(hdr.Linkname, target); err != nil {
				return err
			}
		case tar.TypeLink:
			linkName := filepath.Clean(hdr.Linkname)
			if filepath.IsAbs(linkName) || linkName == ".." || strings.HasPrefix(linkName, ".."+string(filepath.Separator)) {
				return fmt.Errorf("压缩包包含非法硬链接: %q", hdr.Linkname)
			}
			linkSrc := filepath.Join(cleanBase, linkName)
			if linkSrc != cleanBase && !strings.HasPrefix(linkSrc, prefixWithSep) {
				return fmt.Errorf("压缩包硬链接越界: %q", hdr.Linkname)
			}
			hardlinks = append(hardlinks, pendingLink{target: linkSrc, link: target})
		}
	}

	for _, hl := range hardlinks {
		if err := ensureSafeExtractParent(resolvedBase, cleanBase, filepath.Dir(hl.link)); err != nil {
			return err
		}
		if err := ensureSafeExtractParent(resolvedBase, cleanBase, hl.target); err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(hl.link), 0o755); err != nil {
			return err
		}
		_ = os.Remove(hl.link)
		if err := os.Link(hl.target, hl.link); err != nil {
			return err
		}
	}
	return nil
}

func ensureSafeExtractParent(resolvedBase, cleanBase, target string) error {
	cur := filepath.Clean(target)
	for {
		if _, err := os.Lstat(cur); err == nil {
			resolved, err := filepath.EvalSymlinks(cur)
			if err != nil {
				return fmt.Errorf("解析解压路径失败: %w", err)
			}
			if resolved != resolvedBase && !strings.HasPrefix(resolved, resolvedBase+string(filepath.Separator)) {
				return fmt.Errorf("压缩包符号链接越界: %q", target)
			}
			return nil
		}
		if cur == cleanBase {
			return nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return fmt.Errorf("压缩包路径越界: %q", target)
		}
		cur = parent
	}
}

func singleRootDir(tmpDir string) (string, error) {
	entries, err := os.ReadDir(tmpDir)
	if err != nil {
		return "", err
	}
	var dirs []string
	for _, e := range entries {
		if e.IsDir() {
			dirs = append(dirs, filepath.Join(tmpDir, e.Name()))
		}
	}
	if len(dirs) == 1 && len(entries) == 1 {
		return dirs[0], nil
	}
	return tmpDir, nil
}

func replaceDirAtomic(srcDir, destDir string) error {
	var backup string
	if _, err := os.Stat(destDir); err == nil {
		backup = destDir + ".old-" + strconv.FormatInt(time.Now().UnixNano(), 10)
		if err := os.Rename(destDir, backup); err != nil {
			return fmt.Errorf("备份旧版本失败: %w", err)
		}
	}
	if err := os.Rename(srcDir, destDir); err != nil {
		if backup != "" {
			_ = os.Rename(backup, destDir)
		}
		return fmt.Errorf("写入目标目录 %s 失败: %w", destDir, err)
	}
	if backup != "" {
		_ = os.RemoveAll(backup)
	}
	return nil
}
