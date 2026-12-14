package clientupdate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

// Source selects one of two trusted repositories. Neither settings nor CPA
// responses can supply a URL. An unknown value never makes a request.
type Source string

const (
	GitHub Source = "github"
	Gitee  Source = "gitee"
)

func (s Source) Label() string {
	switch s {
	case GitHub:
		return "GitHub"
	case Gitee:
		return "Gitee（国内）"
	}
	return ""
}

const (
	repository  = "Kingderman/cpa-quota-client"
	releases    = "https://github.com/" + repository + "/releases"
	ReleasePage = releases + "/latest"
	latestAPI   = "https://api.github.com/repos/" + repository + "/releases/latest"
	assetName   = "cpa-quota-client-windows-amd64.zip"
	maxMetadata = 1 << 20
	maxArchive  = 32 << 20
)

var (
	ErrRateLimited = errors.New("更新请求过于频繁，请稍后重试")
	errRequest     = errors.New("无法获取更新")
	errRelease     = errors.New("未找到可验证的正式版更新包")
	errArchive     = errors.New("更新包校验失败")
)

// Release records the specific asset selected by Check, not a mutable latest URL.
// Only the tag is exposed for display; callers cannot supply a download target.
type Release struct {
	Tag    string
	source Source
	url    string
	size   int64 // Gitee does not report sizes; zero requests a bounded read.
	digest [sha256.Size]byte
}

type releaseClient struct {
	transport http.RoundTripper
}

// Honor HTTPS_PROXY and NO_PROXY for public release requests, independently of
// the quota transport; never copy its configuration, cookies or credentials.
var publicReleases = releaseClient{transport: &http.Transport{
	Proxy:                  http.ProxyFromEnvironment,
	DialContext:            (&net.Dialer{Timeout: 8 * time.Second}).DialContext,
	TLSHandshakeTimeout:    8 * time.Second,
	ResponseHeaderTimeout:  12 * time.Second,
	MaxResponseHeaderBytes: 64 << 10,
	IdleConnTimeout:        30 * time.Second,
	DisableCompression:     true,
}}

func assetURL(tag string) string {
	return releases + "/download/" + tag + "/" + assetName
}

// Check returns nil, nil for the same or an older stable version. Never retry
// on a different source: choosing Gitee must not require any GitHub request.
func Check(ctx context.Context, current string, source Source) (*Release, error) {
	return publicReleases.check(ctx, current, source)
}

type releaseAsset struct {
	Name   string `json:"name"`
	State  string `json:"state"`
	URL    string `json:"browser_download_url"`
	Size   int64  `json:"size"`
	Digest string `json:"digest"`
}

func (g releaseClient) check(ctx context.Context, current string, source Source) (*Release, error) {
	local, err := ParseVersion(current)
	if err != nil {
		return nil, err
	}
	var target string
	switch source {
	case GitHub:
		target = latestAPI
	case Gitee:
		target = giteeLatestAPI
	default:
		return nil, errRelease
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	data, err := g.fetch(ctx, source, target, "", 0)
	if err != nil {
		return nil, err
	}
	var release struct {
		ID         int64           `json:"id"`
		Tag        string          `json:"tag_name"`
		Draft      json.RawMessage `json:"draft"`
		Prerelease *bool           `json:"prerelease"`
		Assets     []releaseAsset  `json:"assets"`
	}
	// Gitee's public v5 API normally omits draft. Never accept an explicit
	// draft or an unknown prerelease status, even at the latest endpoint.
	if json.Unmarshal(data, &release) != nil ||
		(release.Draft != nil && string(release.Draft) != "false") ||
		(source == GitHub && release.Draft == nil) || (source == Gitee && release.ID <= 0) ||
		release.Prerelease == nil || *release.Prerelease {
		return nil, errRelease
	}
	remote, err := ParseVersion(release.Tag)
	if err != nil || !strings.HasPrefix(release.Tag, "v") {
		return nil, errRelease
	}
	if remote.Compare(local) <= 0 {
		return nil, nil
	}
	if source == Gitee {
		return g.checkGiteeAssets(ctx, release.Tag, release.Assets)
	}
	var found *Release
	for _, a := range release.Assets {
		if !strings.EqualFold(a.Name, assetName) {
			continue
		}
		hash, ok := strings.CutPrefix(a.Digest, "sha256:")
		if found != nil || a.Name != assetName || a.State != "uploaded" || a.URL != assetURL(release.Tag) ||
			a.Size <= 0 || a.Size > maxArchive || !ok || len(hash) != 2*sha256.Size {
			return nil, errRelease
		}
		found = &Release{Tag: release.Tag, source: GitHub, url: a.URL, size: a.Size}
		if _, err := hex.Decode(found.digest[:], []byte(hash)); err != nil {
			return nil, errRelease
		}
	}
	if found == nil {
		return nil, errRelease
	}
	return found, nil
}

func releaseRedirect(req *http.Request, via []*http.Request) error {
	u := req.URL
	if len(via) == 0 || len(via) > 3 || via[0].URL.Host != "github.com" ||
		u.Scheme != "https" || u.User != nil || u.Fragment != "" {
		return errRequest
	}
	// Only the fixed browser_download_url may redirect to GitHub's asset CDN.
	// Compare the entire host, not a suffix; never forward a signed URL as Referer.
	switch u.Host {
	case "release-assets.githubusercontent.com", "objects.githubusercontent.com", "github-releases.githubusercontent.com":
		req.Header.Del("Referer")
		return nil
	}
	return errRequest
}

// An empty name denotes the latest JSON response. Other requests have
// independent limits even when Content-Length or the release size is missing.
// Never return response bodies, headers or signed URLs in errors.
func (g releaseClient) fetch(ctx context.Context, source Source, target, name string, size int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, errRequest
	}
	req.Header.Set("User-Agent", "CPA-Quota-Client-Updater")
	req.Header.Set("Cache-Control", "no-cache")
	limit := int64(maxMetadata)
	switch name {
	case "":
		req.Header.Set("Accept", "application/json")
		if source == GitHub {
			req.Header.Set("Accept", "application/vnd.github+json")
		}
	case checksumName:
		limit = maxChecksum
		req.Header.Set("Accept", "*/*")
	case assetName:
		limit = maxArchive
		req.Header.Set("Accept", "application/octet-stream")
	default:
		return nil, errRequest
	}
	if size < 0 || size > limit {
		return nil, errRelease
	}
	client := http.Client{Transport: g.transport, CheckRedirect: releaseRedirect}
	if source == Gitee {
		client.CheckRedirect = giteeRedirect(name)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, requestError(ctx, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests || (resp.StatusCode == http.StatusForbidden &&
		(resp.Header.Get("X-RateLimit-Remaining") == "0" || resp.Header.Get("Retry-After") != "")) {
		return nil, ErrRateLimited
	}
	if resp.StatusCode != http.StatusOK {
		return nil, errRequest
	}
	if resp.ContentLength > limit {
		return nil, errRelease
	}
	if size > 0 {
		if resp.ContentLength >= 0 && resp.ContentLength != size {
			return nil, errArchive
		}
		data, err := readExact(resp.Body, size)
		if err != nil {
			return nil, requestError(ctx, err)
		}
		return data, nil
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, requestError(ctx, err)
	}
	if int64(len(data)) > limit || (resp.ContentLength >= 0 && resp.ContentLength != int64(len(data))) {
		return nil, errRelease
	}
	return data, nil
}

func requestError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return context.DeadlineExceeded
	}
	return errRequest
}
