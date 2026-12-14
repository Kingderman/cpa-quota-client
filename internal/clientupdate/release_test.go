package clientupdate

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestVersion(t *testing.T) {
	for raw, normalized := range map[string]string{
		"v0.1": "0.1", "0.1.0": "0.1", "v0.1.0.0": "0.1", "1.0": "1.0",
		"v1.2.3.0": "1.2.3", "65535.4.0.2": "65535.4.0.2",
	} {
		v, err := ParseVersion(raw)
		if err != nil || v.String() != normalized {
			t.Errorf("%s: %v %v", raw, v, err)
		}
	}
	for _, invalid := range []string{"", "dev", "0.1-dev", "0.1+build", "V1.2", "1", "v1.", "v1.2.3.4.5",
		"v1..2", "1.2-rc", "0.01", " 0.1", "1.2\n", "-1.1", "1.+1", "0.65536", "v0.1/../beta"} {
		if _, err := ParseVersion(invalid); err == nil {
			t.Errorf("accepted %q", invalid)
		}
	}
	for _, pair := range [][2]string{{"0.10", "0.9"}, {"1.0", "0.65535.3"}, {"1.2.3.1", "1.2.3"}} {
		a, _ := ParseVersion(pair[0])
		b, _ := ParseVersion(pair[1])
		if a.Compare(b) <= 0 || b.Compare(a) >= 0 || a.Compare(a) != 0 {
			t.Errorf("version comparison: %v", pair)
		}
	}
}

type mockTransport func(*http.Request) (*http.Response, error)

func (m mockTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return m(r)
}

func reply(status int, text string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), ContentLength: int64(len(text)), Body: io.NopCloser(strings.NewReader(text))}
}

func fixtureJSON(tag string, archive []byte) string {
	return fmt.Sprintf(`{"tag_name":%q,"draft":false,"prerelease":false,"assets":[
	{"name":"checksums.txt"},
	{"state":"uploaded","name":%q,"browser_download_url":%q,"size":%d,"digest":"sha256:%x"}]}`,
		tag, assetName, assetURL(tag), len(archive), sha256.Sum256(archive))
}

func assertRequest(t *testing.T, r *http.Request, url string, limit time.Duration) {
	t.Helper()
	if r.URL.String() != url || r.Method != http.MethodGet || r.Body != nil || r.URL.User != nil {
		t.Fatal("unexpected updater request")
	}
	for h := range r.Header {
		switch h {
		case "User-Agent", "Cache-Control", "Accept":
		default:
			t.Errorf("unexpected header: %s", h)
		}
	}
	if end, ok := r.Context().Deadline(); !ok || time.Until(end) > limit {
		t.Error("request lacks timeout")
	}
}

func TestCheckStableOnly(t *testing.T) {
	var calls int
	g := releaseClient{transport: mockTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		assertRequest(t, r, "https://api.github.com/repos/Kingderman/cpa-quota-client/releases/latest", 15*time.Second)
		return reply(200, fixtureJSON("v0.10", []byte("zip"))), nil
	})}
	if r, err := g.check(t.Context(), "0.1-dev", GitHub); err == nil || calls != 0 || r != nil {
		t.Fatal("development build contacted GitHub")
	}
	for _, current := range []string{"0.10.0", "v0.10", "0.11", "1.0.1"} {
		if r, err := g.check(t.Context(), current, GitHub); err != nil || r != nil {
			t.Fatalf("unexpected downgrade/reinstall for %s", current)
		}
	}
	r, err := g.check(t.Context(), "0.9", GitHub)
	if err != nil || r == nil || r.Tag != "v0.10" || calls != 5 {
		t.Fatal("missed stable upgrade")
	}
}

func TestRejectUntrustedMetadata(t *testing.T) {
	valid := fixtureJSON("v0.2", []byte{1})
	asset := valid[strings.Index(valid, `{"state"`) : len(valid)-2]
	for _, bad := range []string{
		"not JSON", valid + "{}", strings.Repeat(" ", maxMetadata+1),
		strings.Replace(valid, `"draft":false`, `"draft":true`, 1),
		strings.Replace(valid, `"prerelease":false`, `"prerelease":true`, 1),
		strings.Replace(valid, `"draft":false,`, "", 1),
		strings.Replace(valid, `"prerelease":false`, `"prerelease":null`, 1),
		fixtureJSON("v0.9-beta", nil), fixtureJSON("0.9", []byte{1}),
		fixtureJSON("v1.2/../../../bad", []byte{1}), fixtureJSON("v0.3", nil),
		strings.Replace(valid, "uploaded", "open", 1),
		strings.Replace(valid, "https://github.com/", "https://github.com.attacker.invalid/", 1),
		strings.Replace(valid, "download/v0.2/", "download/v0.1/", 1),
		strings.Replace(valid, asset, asset+","+asset, 1),
		strings.Replace(valid, assetName, "other.zip", 1),
		strings.Replace(valid, "sha256:", "md5:", 1),
		strings.Replace(valid, "digest", "omitted", 1),
		strings.Replace(valid, "sha256:4", "sha256:X", 1),
		strings.Replace(valid, `"size":1`, `"size":33554433`, 1),
	} {
		g := releaseClient{transport: mockTransport(func(*http.Request) (*http.Response, error) {
			resp := reply(200, bad)
			resp.ContentLength = -1
			return resp, nil
		})}
		if r, err := g.check(t.Context(), "0.1", GitHub); err == nil || r != nil {
			t.Fatalf("accepted invalid response: %.200s", bad)
		}
	}
}

func TestCheckNoRetryNoRedirect(t *testing.T) {
	for _, code := range []int{301, 302, 400, 403, 404, 429, 500} {
		calls := 0
		g := releaseClient{transport: mockTransport(func(*http.Request) (*http.Response, error) {
			calls++
			resp := reply(code, "PRIVATE")
			resp.Header.Set("Location", "https://release-assets.githubusercontent.com/file?PRIVATE")
			resp.Header.Set("X-RateLimit-Remaining", "0")
			return resp, nil
		})}
		r, err := g.check(t.Context(), "0.1", GitHub)
		if calls != 1 || err == nil || r != nil || strings.Contains(err.Error(), "PRIVATE") ||
			((code == 429 || code == 403) && !errors.Is(err, ErrRateLimited)) {
			t.Fatalf("HTTP %d was not handled safely", code)
		}
	}
	g := releaseClient{transport: mockTransport(func(req *http.Request) (*http.Response, error) {
		<-req.Context().Done()
		return nil, req.Context().Err()
	})}
	ctx, cancel := context.WithTimeout(t.Context(), time.Millisecond)
	defer cancel()
	if _, err := g.check(ctx, "0.1", GitHub); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("unexpected timeout: %v", err)
	}
}

func TestAssetRedirects(t *testing.T) {
	const cdn = "https://release-assets.githubusercontent.com"
	for _, dest := range []string{
		"https://github.com.evil.invalid/a", "https://evil.githubusercontent.com/a",
		"http://release-assets.githubusercontent.com/a", cdn + ":1234/a",
		"https://user:pass@release-assets.githubusercontent.com/a", cdn + "/a#fragment",
	} {
		calls := 0
		g := releaseClient{transport: mockTransport(func(*http.Request) (*http.Response, error) {
			calls++
			resp := reply(302, "")
			resp.Header.Set("Location", dest)
			return resp, nil
		})}
		if _, err := g.fetch(t.Context(), GitHub, assetURL("v1.0"), assetName, 3); calls != 1 || err == nil || strings.Contains(err.Error(), dest) {
			t.Fatalf("unsafe redirect: %s", dest)
		}
	}
	g := releaseClient{transport: mockTransport(func(r *http.Request) (*http.Response, error) {
		resp := reply(302, "")
		resp.Header.Set("Location", cdn+"/next?PRIVATE")
		return resp, nil
	})}
	if out, err := g.fetch(t.Context(), GitHub, assetURL("v1.0"), assetName, 3); err == nil || len(out) != 0 || strings.Contains(err.Error(), "PRIVATE") {
		t.Fatal("redirect loop must fail without leaking the signed URL")
	}
	for _, content := range []string{"AB", "ABC", "ABCD"} {
		g := releaseClient{transport: mockTransport(func(*http.Request) (*http.Response, error) {
			resp := reply(200, content)
			resp.ContentLength = -1
			return resp, nil
		})}
		got, err := g.fetch(t.Context(), GitHub, assetURL("v1.0"), assetName, 3)
		if (err == nil) != (len(content) == 3) || (err == nil && !bytes.Equal(got, []byte(content))) {
			t.Errorf("incorrect size enforcement for %q", content)
		}
	}
}

func TestHTTPSProxyAndOffline(t *testing.T) {
	// Resolve proxies without dialing any network or reading real proxy credentials.
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:8765")
	t.Setenv("NO_PROXY", "github.com")
	transport := publicReleases.transport.(*http.Transport)
	if transport.Proxy == nil {
		t.Fatal("no proxy resolution configured")
	}
	for address, proxy := range map[string]bool{
		"https://release-assets.githubusercontent.com/example": true,
		latestAPI: false,
	} {
		req, _ := http.NewRequest(http.MethodGet, address, nil)
		u, err := transport.Proxy(req)
		if err != nil || (u != nil) != proxy || (proxy && u.Host != "127.0.0.1:8765") {
			t.Fatal("HTTPS_PROXY or NO_PROXY not respected")
		}
	}
	calls := 0
	g := releaseClient{transport: mockTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		return nil, errors.New("offline: PRIVATE")
	})}
	if r, err := g.check(t.Context(), "0.1", GitHub); r != nil || err != errRequest || calls != 1 {
		t.Fatal("offline request retried or exposed private diagnostics")
	}
}
