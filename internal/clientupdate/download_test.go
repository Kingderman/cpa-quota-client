package clientupdate

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"debug/pe"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Synthetic PE headers only: tests never execute a program.
func testGUI(t *testing.T) []byte {
	t.Helper()
	var data bytes.Buffer
	data.WriteString("MZ")
	data.Write(make([]byte, 58))
	b := binary.LittleEndian
	put := func(v any) {
		if err := binary.Write(&data, b, v); err != nil {
			t.Fatal(err)
		}
	}
	put(uint32(64))
	data.WriteString("PE\x00\x00")
	opt := pe.OptionalHeader64{Magic: 0x20b, Subsystem: pe.IMAGE_SUBSYSTEM_WINDOWS_GUI, AddressOfEntryPoint: 4096}
	put(pe.FileHeader{Machine: pe.IMAGE_FILE_MACHINE_AMD64, NumberOfSections: 1,
		Characteristics: pe.IMAGE_FILE_EXECUTABLE_IMAGE, SizeOfOptionalHeader: uint16(binary.Size(opt))})
	put(opt)
	put(pe.SectionHeader32{VirtualAddress: 4096, PointerToRawData: 512, SizeOfRawData: 512, Characteristics: pe.IMAGE_SCN_MEM_EXECUTE})
	data.Write(make([]byte, 1024-data.Len()))
	return data.Bytes()
}

type testEntry struct {
	name string
	data []byte
	mode os.FileMode
}

func testZIP(t *testing.T, entries ...testEntry) []byte {
	t.Helper()
	var data bytes.Buffer
	w := zip.NewWriter(&data)
	for _, entry := range entries {
		h := zip.FileHeader{Name: entry.name, Method: zip.Deflate}
		h.SetMode(entry.mode)
		f, err := w.CreateHeader(&h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write(entry.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func TestCheckDownloadAndExclusiveStaging(t *testing.T) {
	exe := testGUI(t)
	archive := testZIP(t,
		testEntry{clientEXE, exe, 0755}, testEntry{"LICENSE", []byte("license"), 0644},
		testEntry{"licenses/go/LICENSE", []byte("Go"), 0644},
		testEntry{"licenses/golang.org/x/sys/LICENSE", []byte("x/sys"), 0644},
		testEntry{"docs/client-prices.md", []byte("prices"), 0644},
		testEntry{"docs/client-quota.md", []byte("quota"), 0644})
	exerciseStaging(t, exe, archive, "v0.1.2", "0.1.1")
}

// Opt-in, offline package smoke test: point at a local build directory containing
// both the release ZIP and its original executable. Neither file is executed.
func TestLocalReleasePackage(t *testing.T) {
	dir := os.Getenv("CPA_TEST_CLIENT_RELEASE_DIR")
	if dir == "" {
		t.Skip("no local release fixture supplied")
	}
	read := func(name string) []byte {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	tag, current := os.Getenv("CPA_TEST_CLIENT_RELEASE_TAG"), os.Getenv("CPA_TEST_CLIENT_PREVIOUS")
	if tag == "" {
		tag = "v0.1.2"
	}
	if current == "" {
		current = "0.1.1"
	}
	exerciseStaging(t, read(clientEXE), read(assetName), tag, current)
	exerciseGitee(t, read(clientEXE), read(assetName), string(read(checksumName)), tag, current)
}

func exerciseStaging(t *testing.T, exe, archive []byte, tag, current string) {
	t.Helper()
	metadata := fixtureJSON(tag, archive)
	asset := assetURL(tag)
	const cdn = "https://release-assets.githubusercontent.com/asset?signature=PRIVATE"
	calls := 0
	g := releaseClient{transport: mockTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		switch req.URL.String() {
		case latestAPI:
			assertRequest(t, req, latestAPI, 15*time.Second)
			return reply(200, metadata), nil
		case asset:
			assertRequest(t, req, asset, 2*time.Minute)
			resp := reply(302, "")
			resp.Header.Set("Location", cdn)
			return resp, nil
		case cdn:
			assertRequest(t, req, cdn, 2*time.Minute)
			return reply(200, string(archive)), nil
		default:
			t.Fatal("unexpected updater URL")
			return nil, nil
		}
	})}
	r, err := g.check(t.Context(), current, GitHub)
	if err != nil || r == nil || r.Tag != tag {
		t.Fatalf("check: %v", err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "new.exe")
	hash, err := g.download(t.Context(), r, path)
	if err != nil || hash != sha256.Sum256(exe) || calls != 3 {
		t.Fatalf("stage: %x %v", hash, err)
	}
	t.Logf("verified ZIP %x, staged EXE %x", sha256.Sum256(archive), hash)
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Fatal("unexpected extracted files")
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, exe) {
		t.Fatal("staged executable mismatch")
	}
	if err := os.WriteFile(path, []byte("untouched"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := g.download(t.Context(), r, path); err == nil {
		t.Fatal("overwrote an existing file")
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "untouched" {
		t.Fatal("existing file changed")
	}
}

func TestInvalidDownloadDoesNotStage(t *testing.T) {
	archive := testZIP(t, testEntry{clientEXE, testGUI(t), 0755})
	valid := Release{source: GitHub, Tag: "v0.2", url: assetURL("v0.2"), size: int64(len(archive)), digest: sha256.Sum256(archive)}
	for _, variant := range []string{"digest", "short body", "long body", "tag changed", "size", "not ZIP", "offline", "cancelled"} {
		t.Run(variant, func(t *testing.T) {
			r := valid
			body := archive
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			switch variant {
			case "digest":
				r.digest[0] ^= 0x80
			case "short body":
				body = archive[:len(archive)-1]
			case "long body":
				body = append(bytes.Clone(archive), 0)
			case "tag changed":
				r.Tag = "v0.1"
			case "size":
				r.size++
			case "not ZIP":
				body = []byte("not a ZIP")
				r.size, r.digest = int64(len(body)), sha256.Sum256(body)
			case "cancelled":
				cancel()
			}
			g := releaseClient{transport: mockTransport(func(req *http.Request) (*http.Response, error) {
				if variant == "tag changed" {
					t.Fatal("retrieved a modified release")
				}
				if variant == "offline" {
					return nil, io.ErrUnexpectedEOF
				}
				resp := reply(200, string(body))
				if variant != "size" {
					resp.ContentLength = -1
				}
				return resp, nil
			})}
			path := filepath.Join(t.TempDir(), "new.exe")
			if hash, err := g.download(ctx, &r, path); err == nil || hash != ([32]byte{}) {
				t.Fatalf("accepted %s", variant)
			}
			if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("invalid download left a staged file")
			}
		})
	}
}

func TestRejectUnexpectedArchive(t *testing.T) {
	good := testEntry{clientEXE, testGUI(t), 0755}
	for _, extra := range []testEntry{
		good, {strings.ToUpper(clientEXE), good.data, 0755},
		{"../" + clientEXE, good.data, 0755}, {"docs/" + clientEXE, good.data, 0755},
		{"docs\\client-prices.md", nil, 0644}, {"LICENSE:stream", nil, 0644},
		{"/LICENSE", nil, 0644}, {"LICENSE", []byte("target"), os.ModeSymlink | 0777},
		{"docs/client-quota.md", make([]byte, 256<<10), 0644},
		{"docs/client-prices.md", make([]byte, maxDocument+1), 0644},
	} {
		if _, err := unpack(t.Context(), testZIP(t, good, extra)); err == nil {
			t.Errorf("accepted %q", extra.name)
		}
	}
	data := testZIP(t, good)
	cd := bytes.LastIndex(data, []byte("PK\x01\x02"))
	for _, corrupt := range []func([]byte){
		func(b []byte) { b[cd+8] |= 1 },  // encrypted
		func(b []byte) { b[cd+16] ^= 1 }, // incorrect CRC
		func(b []byte) { binary.LittleEndian.PutUint32(b[cd+24:], maxExe+1) },
		func(b []byte) { binary.LittleEndian.PutUint32(b[cd+24:], 1) },
		func(b []byte) { b[len(b)-12] = 12 },
	} {
		b := bytes.Clone(data)
		corrupt(b)
		if _, err := unpack(t.Context(), b); err == nil {
			t.Error("accepted malformed ZIP")
		}
	}
	if _, err := unpack(t.Context(), testZIP(t, testEntry{"LICENSE", nil, 0644})); err == nil {
		t.Error("missing root executable")
	}
}

func TestRejectWrongExecutable(t *testing.T) {
	exe := testGUI(t)
	const coff, optional = 68, 88
	for _, corrupt := range []func([]byte){
		func(b []byte) { b[0] = 0 },
		func(b []byte) { binary.LittleEndian.PutUint32(b[60:], 0xffffffff) },
		func(b []byte) { binary.LittleEndian.PutUint16(b[coff:], pe.IMAGE_FILE_MACHINE_I386) },
		func(b []byte) {
			binary.LittleEndian.PutUint16(b[coff+18:], pe.IMAGE_FILE_DLL|pe.IMAGE_FILE_EXECUTABLE_IMAGE)
		},
		func(b []byte) { binary.LittleEndian.PutUint16(b[optional:], 0x10b) },
		func(b []byte) { binary.LittleEndian.PutUint16(b[optional+68:], pe.IMAGE_SUBSYSTEM_WINDOWS_CUI) },
		func(b []byte) { binary.LittleEndian.PutUint32(b[optional+16:], 8192) },
	} {
		b := bytes.Clone(exe)
		corrupt(b)
		if _, err := unpack(t.Context(), testZIP(t, testEntry{clientEXE, b, 0755})); err == nil {
			t.Fatal("accepted non-client PE")
		}
	}
}
