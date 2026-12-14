package clientupdate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"regexp"
	"strings"
)

// The mirror is fixed in the binary. No preference, URL or server response
// can point installations to another publisher.
const (
	giteeRepository  = "thomas-zhong/cpa-quota-client"
	giteeReleases    = "https://gitee.com/" + giteeRepository + "/releases"
	GiteeReleasePage = giteeReleases + "/latest"
	giteeLatestAPI   = "https://gitee.com/api/v5/repos/" + giteeRepository + "/releases/latest"
	checksumName     = "SHA256SUMS.txt"
	maxChecksum      = 512
)

var attachmentID = regexp.MustCompile(`^[1-9][0-9]{0,23}$`)

func giteeAssetURL(tag, name string) string {
	return giteeReleases + "/download/" + tag + "/" + name
}

// Gitee v5 assets normally contain only name and browser_download_url. Source
// archives, release notes and links to arbitrary repositories are not assets.
// The checksum must come from this exact tag, not a branch or latest alias.
func (g releaseClient) checkGiteeAssets(ctx context.Context, tag string, assets []releaseAsset) (*Release, error) {
	var archive, checksum releaseAsset
	for _, a := range assets {
		switch {
		case strings.EqualFold(a.Name, assetName):
			if archive.Name != "" || a.Name != assetName || a.Size < 0 || a.Size > maxArchive {
				return nil, errRelease
			}
			archive = a
		case strings.EqualFold(a.Name, checksumName):
			if checksum.Name != "" || a.Name != checksumName || a.Size < 0 || a.Size > maxChecksum {
				return nil, errRelease
			}
			checksum = a
		default:
			continue
		}
		if (a.State != "" && a.State != "uploaded") || a.URL != giteeAssetURL(tag, a.Name) {
			return nil, errRelease
		}
	}
	if archive.Name == "" || checksum.Name == "" {
		return nil, errRelease
	}
	data, err := g.fetch(ctx, Gitee, checksum.URL, checksumName, checksum.Size)
	if err != nil {
		return nil, err
	}
	if !matchesDigest(checksum.Digest, sha256.Sum256(data)) {
		return nil, errRelease
	}
	// Exactly the one-line manifest produced by build-client.ps1. Reject
	// ambiguous duplicate names, paths and additional lines.
	line := string(data)
	if strings.HasSuffix(line, "\r\n") {
		line = strings.TrimSuffix(line, "\r\n")
	} else {
		line = strings.TrimSuffix(line, "\n")
	}
	hash, ok := strings.CutSuffix(line, "  "+assetName)
	if !ok || len(hash) != 2*sha256.Size {
		return nil, errRelease
	}
	r := &Release{Tag: tag, source: Gitee, url: archive.URL, size: archive.Size}
	if _, err := hex.Decode(r.digest[:], []byte(hash)); err != nil || !matchesDigest(archive.Digest, r.digest) {
		return nil, errRelease
	}
	return r, nil
}

func matchesDigest(value string, digest [sha256.Size]byte) bool {
	return value == "" || strings.EqualFold(value, "sha256:"+hex.EncodeToString(digest[:]))
}

// Follow only the Gitee release attachment chain. No redirects for API calls,
// login pages or unrelated paths. A CDN can lowercase the uploaded filename.
func giteeRedirect(name string) func(*http.Request, []*http.Request) error {
	return func(req *http.Request, via []*http.Request) error {
		u := req.URL
		if name == "" || len(via) < 1 || len(via) > 2 || via[len(via)-1].URL.Host != "gitee.com" ||
			u.Scheme != "https" || u.User != nil || u.Fragment != "" || u.RawPath != "" {
			return errRequest
		}
		parts := strings.Split(strings.TrimPrefix(u.Path, "/"), "/")
		switch u.Host {
		case "gitee.com":
			if len(via) != 1 || len(parts) != 6 || parts[0]+"/"+parts[1] != giteeRepository ||
				parts[2] != "attach_files" || !attachmentID.MatchString(parts[3]) ||
				parts[4] != "download" || parts[5] != name || u.RawQuery != "" {
				return errRequest
			}
		case "foruda.gitee.com":
			if len(parts) != 3 || parts[0] != "attach_file" || !attachmentID.MatchString(parts[1]) ||
				(parts[2] != name && parts[2] != strings.ToLower(name)) {
				return errRequest
			}
		default:
			return errRequest
		}
		req.Header.Del("Referer")
		return nil
	}
}
