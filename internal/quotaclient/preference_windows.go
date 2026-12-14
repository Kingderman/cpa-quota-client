package quotaclient

import (
	"errors"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// Short, independent UI preferences. A read never opens the connection file;
// a write replaces only this preference, in the same private directory.
func preferencePathOK(dir, path string) bool {
	for _, f := range []string{dir, path} {
		p, err := windows.UTF16PtrFromString(f)
		if err != nil {
			return false
		}
		attrs, err := windows.GetFileAttributes(p)
		if errors.Is(err, os.ErrNotExist) {
			return true
		}
		if err != nil || attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 ||
			(attrs&windows.FILE_ATTRIBUTE_DIRECTORY != 0) != (f == dir) {
			return false
		}
	}
	return true
}

func (s settingsStore) loadPreference(name, missing string) string {
	dir := filepath.Dir(s.path)
	path := filepath.Join(dir, name)
	if !preferencePathOK(dir, path) {
		return ""
	}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return missing
	}
	if err != nil {
		return ""
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 8))
	if err != nil {
		return ""
	}
	return string(b)
}

func (s settingsStore) savePreference(name, value string, failure error) error {
	dir := filepath.Dir(s.path)
	path := filepath.Join(dir, name)
	if s.mkdir(dir) != nil || !preferencePathOK(dir, path) {
		return failure
	}
	f, err := os.CreateTemp(dir, name+"-*.tmp")
	if err != nil {
		return failure
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(value)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil || closeErr != nil || os.Rename(f.Name(), path) != nil {
		return failure
	}
	return nil
}
