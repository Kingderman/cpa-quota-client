package clientupdate

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	testMirror  = "thomas-zhong/cpa-quota-client"
	testLatest  = "https://gitee.com/api/v5/repos/" + testMirror + "/releases/latest"
	testRelease = "https://gitee.com/" + testMirror + "/releases/download/"
)

// Gitee v5 /releases/latest includes id and prerelease, and generally no
// draft/state/size/digest. Generated source archives are NOT our client ZIP.
func giteeJSON(tag string) string {
	return fmt.Sprintf(`{"id":592001,"tag_name":%q,"prerelease":false,"assets":[
	{"name":%q,"browser_download_url":%q},
	{"name":%q,"browser_download_url":%q},
	{"name":"src.zip","browser_download_url":"https://gitee.com/thomas-zhong/cpa-quota-client/archive/refs/tags/v0.1.5.zip"}]}`,
		tag, checksumName, testRelease+tag+"/"+checksumName, assetName, testRelease+tag+"/"+assetName)
}

func manifest(archive []byte) string {
	return fmt.Sprintf("%x  %s\n", sha256.Sum256(archive), assetName)
}

func TestGiteePublicCheckAndDownload(t *testing.T) {
	exe := testGUI(t)
	archive := testZIP(t, testEntry{clientEXE, exe, 0755})
	exerciseGitee(t, exe, archive, strings.ReplaceAll(manifest(archive), "\n", "\r\n"), "v0.1.5", "0.1.4")
}

func exerciseGitee(t *testing.T, exe, archive []byte, checksum, tag, current string) {
	t.Helper()
	redirect := func(url string) *http.Response {
		resp := reply(302, "")
		resp.Header.Set("Location", url)
		return resp
	}
	const intermediate = "https://gitee.com/" + testMirror + "/attach_files/2645683/download/"
	const cdn = "https://foruda.gitee.com/attach_file/1774778792210455663/"
	steps := []struct {
		url  string
		resp *http.Response
	}{
		{testLatest, reply(200, giteeJSON(tag))},
		{testRelease + tag + "/" + checksumName, redirect(intermediate + checksumName)},
		{intermediate + checksumName, redirect(cdn + "sha256sums.txt?signature=PRIVATE")},
		{cdn + "sha256sums.txt?signature=PRIVATE", reply(200, checksum)},
		{testRelease + tag + "/" + assetName, redirect(intermediate + assetName)},
		{intermediate + assetName, redirect(cdn + assetName + "?signature=PRIVATE")},
		{cdn + assetName + "?signature=PRIVATE", reply(200, string(archive))},
	}
	steps[6].resp.ContentLength = -1
	old := publicReleases
	t.Cleanup(func() { publicReleases = old })
	calls := 0
	publicReleases = releaseClient{transport: mockTransport(func(req *http.Request) (*http.Response, error) {
		if calls >= len(steps) {
			t.Fatal("unexpected retry or cross-source request")
		}
		timeout := 15 * time.Second
		if calls >= 4 {
			timeout = 2 * time.Minute
		}
		step := steps[calls]
		assertRequest(t, req, step.url, timeout)
		if calls == 0 && req.Header.Get("Accept") != "application/json" {
			t.Fatal("unexpected Gitee request headers")
		}
		calls++
		return step.resp, nil
	})}
	r, err := Check(t.Context(), current, Gitee)
	if err != nil || r == nil || r.Tag != tag || r.source != Gitee || calls != 4 {
		t.Fatalf("Gitee check: %v (%d requests)", err, calls)
	}
	path := filepath.Join(t.TempDir(), clientEXE)
	h, err := Download(t.Context(), r, path)
	if err != nil || calls != len(steps) || h != sha256.Sum256(exe) {
		t.Fatalf("Gitee stage: %v (%d requests)", err, calls)
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, exe) {
		t.Fatal("wrong staged executable")
	}
	t.Logf("Gitee: verified ZIP %x and staged EXE %x", sha256.Sum256(archive), h)
}

func TestGiteeStableOnlyAndNoFallback(t *testing.T) {
	calls := 0
	g := releaseClient{transport: mockTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		assertRequest(t, req, testLatest, 15*time.Second)
		return reply(200, giteeJSON("v0.1.4")), nil
	})}
	for _, local := range []string{"0.1.4", "0.1.4.0", "0.1.5", "0.1.10"} {
		if r, err := g.check(t.Context(), local, Gitee); r != nil || err != nil {
			t.Fatalf("should not reinstall or downgrade %s: %v", local, err)
		}
	}
	if r, err := g.check(t.Context(), "dev", Gitee); r != nil || err == nil {
		t.Fatal("development version must not check releases")
	}
	for _, source := range []Source{"", "Gitee", "https://evil.invalid"} {
		if r, err := g.check(t.Context(), "0.1.4", source); r != nil || err == nil {
			t.Fatal("invalid source fallback")
		}
	}
	if calls != 4 {
		t.Fatal("unexpected fallback or download")
	}
}

func TestGiteeRejectBadMetadata(t *testing.T) {
	valid := giteeJSON("v0.1.5")
	zipRecord := strings.Split(valid, "\n")[2]
	for _, bad := range []string{
		"not JSON", strings.Repeat(" ", maxMetadata+1), valid + "{}",
		strings.Replace(valid, `"id":592001`, `"id":0`, 1),
		strings.Replace(valid, `"id":592001`, `"id":1,"draft":true`, 1),
		strings.Replace(valid, `"prerelease":false`, `"prerelease":true`, 1),
		strings.Replace(valid, `"prerelease":false`, `"prerelease":null`, 1),
		strings.Replace(valid, `"prerelease":false,`, "", 1),
		giteeJSON("v0.1.5-rc.1"), giteeJSON("0.1.5"), giteeJSON("v0.1.5/../bad"),
		strings.Replace(valid, zipRecord, zipRecord+zipRecord, 1),
		strings.Replace(valid, "https://gitee.com/", "https://gitee.com.evil.invalid/", 1),
		strings.Replace(valid, "https://gitee.com/", "http://gitee.com/", 1),
		strings.Replace(valid, checksumName, "sha256sums.txt", 1),
		strings.Replace(valid, assetName, "other.zip", 1),
		strings.Replace(valid, `"name":"`+assetName, `"size":33554433,"name":"`+assetName, 1),
		strings.Replace(valid, `"name":"`+checksumName, `"size":513,"name":"`+checksumName, 1),
		strings.Replace(valid, "download/v0.1.5/", "download/v0.1.4/", 1),
		strings.Replace(valid, "download/v0.1.5/"+assetName, "download/latest/"+assetName, 1),
		strings.Replace(valid, "download/v0.1.5/"+assetName, "download/v0.1.5/"+assetName+"?evil", 1),
		strings.Replace(valid, testMirror, "someone-else/cpa-quota-client", 1),
	} {
		calls := 0
		g := releaseClient{transport: mockTransport(func(req *http.Request) (*http.Response, error) {
			calls++
			assertRequest(t, req, testLatest, 15*time.Second)
			return reply(200, bad), nil
		})}
		if r, err := g.check(t.Context(), "0.1.4", Gitee); r != nil || err == nil || calls != 1 {
			t.Fatalf("accepted untrusted release: %.180s", bad)
		}
	}
}

func TestGiteeRejectBadChecksumOrZIP(t *testing.T) {
	archive := testZIP(t, testEntry{clientEXE, testGUI(t), 0755})
	valid := manifest(archive)
	for _, bad := range []string{"", "<body>login</body>", valid + valid, valid + "\n", valid + "\r\n", strings.Repeat(" ", maxChecksum+1),
		"X" + valid[1:], valid[1:], strings.Replace(valid, "  ", " *", 1), strings.Replace(valid, assetName, "../"+assetName, 1),
		strings.Replace(valid, assetName, "wrong.zip", 1)} {
		calls := 0
		g := releaseClient{transport: mockTransport(func(req *http.Request) (*http.Response, error) {
			calls++
			if calls == 1 {
				return reply(200, giteeJSON("v0.1.5")), nil
			}
			assertRequest(t, req, testRelease+"v0.1.5/"+checksumName, 15*time.Second)
			resp := reply(200, bad)
			resp.ContentLength = -1
			return resp, nil
		})}
		if r, err := g.check(t.Context(), "0.1.4", Gitee); r != nil || err == nil || calls != 2 {
			t.Fatal("bad checksum accepted")
		}
	}
	for _, variant := range []string{"hash", "wrong release", "wrong source", "oversized", "bad ZIP", "inconsistent metadata", "broken network", "missing sidecar"} {
		t.Run(variant, func(t *testing.T) {
			calls := 0
			g := releaseClient{transport: mockTransport(func(req *http.Request) (*http.Response, error) {
				calls++
				switch req.URL.String() {
				case testLatest:
					meta := giteeJSON("v0.1.5")
					if variant == "inconsistent metadata" {
						meta = strings.Replace(meta, `"name":"`+assetName, `"digest":"sha256:`+strings.Repeat("0", 64)+`","name":"`+assetName, 1)
					}
					return reply(200, meta), nil
				case testRelease + "v0.1.5/" + checksumName:
					if variant == "missing sidecar" {
						return reply(404, "PRIVATE"), nil
					}
					if variant == "bad ZIP" {
						return reply(200, manifest([]byte("not-a-zip"))), nil
					}
					return reply(200, valid), nil
				case testRelease + "v0.1.5/" + assetName:
					if variant == "broken network" {
						return nil, errors.New("PRIVATE")
					}
					resp := reply(200, "not-a-zip")
					if variant == "oversized" {
						resp.ContentLength = maxArchive + 1
					}
					return resp, nil
				}
				t.Fatal("cross-source or unexpected request")
				return nil, nil
			})}
			r, err := g.check(t.Context(), "0.1.4", Gitee)
			if variant == "missing sidecar" || variant == "inconsistent metadata" {
				if err == nil || calls != 2 || r != nil || strings.Contains(err.Error(), "PRIVATE") {
					t.Fatal("unverifiable manifest accepted")
				}
				return
			}
			if err != nil || r == nil {
				t.Fatal("invalid fixture")
			}
			if variant == "wrong source" {
				r.source = GitHub
			}
			if variant == "wrong release" {
				r.Tag = "v0.1.6"
			}
			path := filepath.Join(t.TempDir(), clientEXE)
			if _, err := g.download(t.Context(), r, path); err == nil || strings.Contains(err.Error(), "PRIVATE") {
				t.Fatal("invalid download succeeded or leaked private data")
			}
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("failed update created a file")
			}
			if (variant == "wrong source" || variant == "wrong release") && calls != 2 {
				t.Fatal("modified release was fetched")
			}
		})
	}
}

func TestGiteeRedirectsAndFailures(t *testing.T) {
	const cdn = "https://foruda.gitee.com/attach_file/123/"
	const attach = "https://gitee.com/" + testMirror + "/attach_files/345/download/"
	for _, location := range []string{
		"https://github.com/" + repository, "https://gitee.com/users/sign_in",
		"https://foruda.gitee.com.evil.invalid/attach_file/123/" + checksumName,
		"http://foruda.gitee.com/attach_file/123/" + checksumName,
		"https://user:pass@foruda.gitee.com/attach_file/123/" + checksumName,
		"https://foruda.gitee.com:8443/attach_file/123/" + checksumName,
		attach + assetName, attach + checksumName + "#fragment", attach + checksumName + "?PRIVATE",
		strings.Replace(attach, testMirror, "unrelated/repo", 1) + checksumName,
		strings.Replace(attach, "/345/", "/id/", 1) + checksumName,
		cdn + "wrong.txt", cdn + "%53HA256SUMS.txt", cdn + checksumName + "#PRIVATE",
	} {
		calls := 0
		g := releaseClient{transport: mockTransport(func(req *http.Request) (*http.Response, error) {
			calls++
			if calls == 1 {
				return reply(200, giteeJSON("v0.1.5")), nil
			}
			resp := reply(302, "")
			resp.Header.Set("Location", location)
			return resp, nil
		})}
		if r, err := g.check(t.Context(), "0.1.4", Gitee); r != nil || err == nil || calls != 2 || strings.Contains(err.Error(), "PRIVATE") {
			t.Fatalf("unexpected redirect accepted: %s", location)
		}
	}
	for _, code := range []int{302, 403, 404, 429, 500} {
		calls := 0
		g := releaseClient{transport: mockTransport(func(req *http.Request) (*http.Response, error) {
			calls++
			resp := reply(code, "PRIVATE")
			resp.Header.Set("Location", attach+assetName)
			resp.Header.Set("Retry-After", "60")
			return resp, nil
		})}
		if r, err := g.check(t.Context(), "0.1.4", Gitee); r != nil || err == nil || calls != 1 || strings.Contains(err.Error(), "PRIVATE") || ((code == 403 || code == 429) && !errors.Is(err, ErrRateLimited)) {
			t.Fatalf("Gitee HTTP %d fallback or redirect", code)
		}
	}
}
