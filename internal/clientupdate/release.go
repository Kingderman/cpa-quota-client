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
	ErrRateLimited = errors.New("GitHub 请求过于频繁，请稍后重试")
	errRequest     = errors.New("无法从 GitHub 获取更新")
	errRelease     = errors.New("未找到可验证的正式版更新包")
	errArchive     = errors.New("更新包校验失败")
)

// Release records the specific asset selected by Check, not a mutable latest URL.
// Only the tag is exposed for display; callers cannot supply a download target.
type Release struct {
	Tag    string
	url    string
	size   int64
	digest [sha256.Size]byte
}

type githubClient struct{ transport http.RoundTripper }

// Honor HTTPS_PROXY and NO_PROXY for public GitHub requests, independently of
// the quota transport; never copy its configuration, cookies or credentials.
var publicGitHub = githubClient{transport: &http.Transport{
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

// Check returns nil, nil for the same or an older stable version.
func Check(ctx context.Context, current string) (*Release, error) {
	return publicGitHub.check(ctx, current)
}

func (g githubClient) check(ctx context.Context, current string) (*Release, error) {
	local, err := ParseVersion(current)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	data, err := g.fetch(ctx, latestAPI, 0)
	if err != nil {
		return nil, err
	}
	var release struct {
		Tag        string `json:"tag_name"`
		Draft      *bool  `json:"draft"`
		Prerelease *bool  `json:"prerelease"`
		Assets     []struct {
			Name   string `json:"name"`
			State  string `json:"state"`
			URL    string `json:"browser_download_url"`
			Size   int64  `json:"size"`
			Digest string `json:"digest"`
		} `json:"assets"`
	}
	if json.Unmarshal(data, &release) != nil ||
		release.Draft == nil || *release.Draft || release.Prerelease == nil || *release.Prerelease {
		return nil, errRelease
	}
	remote, err := ParseVersion(release.Tag)
	if err != nil || !strings.HasPrefix(release.Tag, "v") {
		return nil, errRelease
	}
	if remote.Compare(local) <= 0 {
		return nil, nil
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
		found = &Release{Tag: release.Tag, url: a.URL, size: a.Size}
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

// size == 0 is the bounded releases/latest JSON response; otherwise read exactly
// the size GitHub advertised. Never return response bodies, headers or signed URLs.
func (g githubClient) fetch(ctx context.Context, target string, size int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, errRequest
	}
	req.Header.Set("User-Agent", "CPA-Quota-Client-Updater")
	req.Header.Set("Cache-Control", "no-cache")
	if size == 0 {
		req.Header.Set("Accept", "application/vnd.github+json")
	} else {
		req.Header.Set("Accept", "application/octet-stream")
	}
	client := http.Client{Transport: g.transport, CheckRedirect: releaseRedirect}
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
	if resp.ContentLength > maxMetadata {
		return nil, errRelease
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxMetadata+1))
	if err != nil {
		return nil, requestError(ctx, err)
	}
	if len(data) > maxMetadata {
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
