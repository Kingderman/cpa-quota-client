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
	"os"
	"time"
)

const (
	clientEXE   = "cpa-quota-client.exe"
	maxExe      = 64 << 20
	maxDocument = 1 << 20
	maxRatio    = 200
)

var errStage = errors.New("无法写入更新文件，旧版未修改")

// Download creates dest exclusively, only after checking the archive against the
// pinned release and validating its Windows executable. Returns the EXE digest.
func Download(ctx context.Context, release *Release, dest string) ([32]byte, error) {
	return publicReleases.download(ctx, release, dest)
}

func (g releaseClient) download(ctx context.Context, release *Release, dest string) ([32]byte, error) {
	var empty [32]byte
	if release == nil || release.size < 0 || release.size > maxArchive {
		return empty, errRelease
	}
	switch release.source {
	case GitHub:
		if release.size == 0 || release.url != assetURL(release.Tag) {
			return empty, errRelease
		}
	case Gitee:
		if release.url != giteeAssetURL(release.Tag, assetName) {
			return empty, errRelease
		}
	default:
		return empty, errRelease
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	data, err := g.fetch(ctx, release.source, release.url, assetName, release.size)
	if err != nil {
		return empty, err
	}
	if sha256.Sum256(data) != release.digest {
		return empty, errArchive
	}
	exe, err := unpack(ctx, data)
	if err != nil {
		return empty, err
	}
	digest := sha256.Sum256(exe)
	if ctx.Err() != nil {
		return empty, ctx.Err()
	}

	f, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return empty, errStage
	}
	if _, err = f.Write(exe); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err != nil || closeErr != nil || ctx.Err() != nil {
		_ = os.Remove(dest)
		if ctx.Err() != nil {
			return empty, ctx.Err()
		}
		return empty, errStage
	}
	return digest, nil
}

// Read one more byte after the expected content to catch both extra bytes and
// deferred errors, including the ZIP checksum error at EOF.
func readExact(r io.Reader, size int64) ([]byte, error) {
	data := make([]byte, size)
	if _, err := io.ReadFull(r, data); err != nil {
		return nil, err
	}
	var extra [1]byte
	if _, err := io.ReadFull(r, extra[:]); err != io.EOF {
		if err != nil {
			return nil, err
		}
		return nil, errArchive
	}
	return data, nil
}

func unpack(ctx context.Context, data []byte) ([]byte, error) {
	// The build script emits a small, single-disk ZIP with no comment or ZIP64.
	// Bound the directory before archive/zip allocates an entry for each record.
	if len(data) < 22 || len(data) > maxArchive {
		return nil, errArchive
	}
	end := data[len(data)-22:]
	le := binary.LittleEndian
	count := int(le.Uint16(end[10:]))
	if string(end[:4]) != "PK\x05\x06" || le.Uint32(end[4:]) != 0 || le.Uint16(end[20:]) != 0 ||
		count < 1 || count > 6 || int(le.Uint16(end[8:])) != count || le.Uint32(end[12:]) > 64<<10 ||
		uint64(le.Uint32(end[12:]))+uint64(le.Uint32(end[16:])) != uint64(len(data)-22) {
		return nil, errArchive
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(z.File) != count {
		return nil, errArchive
	}
	var exe []byte
	seen := make(map[string]bool, count)
	for _, f := range z.File {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		// Only the exact build manifest is allowed: no paths supplied by the ZIP
		// ever reach the filesystem, including Windows path aliases and ADS names.
		limit := uint64(maxDocument)
		switch f.Name {
		case clientEXE:
			limit = maxExe
		case "LICENSE", "licenses/go/LICENSE", "licenses/golang.org/x/sys/LICENSE",
			"docs/client-quota.md", "docs/client-prices.md":
		default:
			return nil, errArchive
		}
		if seen[f.Name] || !f.Mode().IsRegular() || f.Flags&1 != 0 ||
			(f.Method != zip.Store && f.Method != zip.Deflate) ||
			f.CompressedSize64 > uint64(len(data)) || f.UncompressedSize64 > limit ||
			f.UncompressedSize64 > maxRatio*f.CompressedSize64 {
			return nil, errArchive
		}
		seen[f.Name] = true
		r, err := f.Open()
		if err != nil {
			return nil, errArchive
		}
		content, err := readExact(r, int64(f.UncompressedSize64))
		if closeErr := r.Close(); err != nil || closeErr != nil {
			return nil, errArchive
		}
		if f.Name == clientEXE {
			exe = content
		}
	}
	if !isWindowsGUI64(exe) {
		return nil, errArchive
	}
	return exe, nil
}

// Only read fixed-size headers; do not follow arbitrary PE symbol or relocation
// tables. Windows additionally checks the staged file version before replacing.
func isWindowsGUI64(data []byte) bool {
	le := binary.LittleEndian
	if len(data) < 64 || string(data[:2]) != "MZ" {
		return false
	}
	at := int(le.Uint32(data[60:]))
	if at < 64 || at > len(data)-4 || string(data[at:at+4]) != "PE\x00\x00" {
		return false
	}
	r := bytes.NewReader(data[at+4:])
	var h pe.FileHeader
	var opt pe.OptionalHeader64
	if binary.Read(r, le, &h) != nil || h.Machine != pe.IMAGE_FILE_MACHINE_AMD64 ||
		h.Characteristics&(pe.IMAGE_FILE_DLL|pe.IMAGE_FILE_EXECUTABLE_IMAGE) != pe.IMAGE_FILE_EXECUTABLE_IMAGE ||
		h.NumberOfSections == 0 || h.NumberOfSections > 96 || int(h.SizeOfOptionalHeader) != binary.Size(opt) ||
		binary.Read(r, le, &opt) != nil || opt.Magic != 0x20b || opt.Subsystem != pe.IMAGE_SUBSYSTEM_WINDOWS_GUI ||
		opt.AddressOfEntryPoint == 0 {
		return false
	}
	hasEntry := false
	for range h.NumberOfSections {
		var s pe.SectionHeader32
		if binary.Read(r, le, &s) != nil || uint64(s.PointerToRawData)+uint64(s.SizeOfRawData) > uint64(len(data)) {
			return false
		}
		if s.Characteristics&pe.IMAGE_SCN_MEM_EXECUTE != 0 && opt.AddressOfEntryPoint >= s.VirtualAddress &&
			opt.AddressOfEntryPoint-s.VirtualAddress < s.SizeOfRawData {
			hasEntry = true
		}
	}
	return hasEntry
}
