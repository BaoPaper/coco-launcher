package proton

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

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

func mapAPIAssetToRelease(spec VariantSpec, raw apiRelease, asset apiAsset) Release {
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
	raw.TagName = tag
	return mapAPIAssetToRelease(spec, raw, asset), true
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
	return mapAPIAssetToRelease(spec, raw, asset), nil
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
