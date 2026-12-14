package quotaclient

import (
	"errors"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

const quotaDisplayFile = "quota-display-mode"

var errQuotaDisplay = errors.New("无法保存额度显示偏好")

// The display preference is independent of the credentials and holds no quota data.
func LoadQuotaDisplayAmounts() bool {
	store, err := localStore()
	return err == nil && store.loadQuotaDisplayAmounts()
}

func SaveQuotaDisplayAmounts(amounts bool) error {
	store, err := localStore()
	if err != nil {
		return errQuotaDisplay
	}
	return store.saveQuotaDisplayAmounts(amounts)
}

func quotaDisplayPathOK(dir, path string) bool {
	for _, f := range []string{dir, path} {
		p, err := windows.UTF16PtrFromString(f)
		if err != nil {
			return false
		}
		attrs, err := windows.GetFileAttributes(p)
		if f == path && errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 ||
			(attrs&windows.FILE_ATTRIBUTE_DIRECTORY != 0) != (f == dir) {
			return false
		}
	}
	return true
}

func (s settingsStore) loadQuotaDisplayAmounts() bool {
	dir := filepath.Dir(s.path)
	path := filepath.Join(dir, quotaDisplayFile)
	if !quotaDisplayPathOK(dir, path) {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 8))
	return err == nil && string(b) == "amount"
}

func (s settingsStore) saveQuotaDisplayAmounts(amounts bool) error {
	dir := filepath.Dir(s.path)
	path := filepath.Join(dir, quotaDisplayFile)
	if s.mkdir(dir) != nil || !quotaDisplayPathOK(dir, path) {
		return errQuotaDisplay
	}
	f, err := os.CreateTemp(dir, "quota-display-*.tmp")
	if err != nil {
		return errQuotaDisplay
	}
	defer os.Remove(f.Name())
	mode := "percent"
	if amounts {
		mode = "amount"
	}
	_, err = f.WriteString(mode)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil || closeErr != nil || os.Rename(f.Name(), path) != nil {
		return errQuotaDisplay
	}
	return nil
}
