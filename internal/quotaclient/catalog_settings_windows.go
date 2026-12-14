package quotaclient

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

const (
	catalogFile     = "catalog-preferences.json"
	maxCatalogBytes = 3 << 20 // 容纳 4096 个最长 128 字符的四字节 Unicode 模型名。
)

var (
	errCatalogRead  = errors.New("无法读取价目表偏好，暂按模型新旧排序。")
	errCatalogWrite = errors.New("无法保存价目表偏好，本次更改仅对当前会话有效。")
)

func CatalogSettingsPath() (string, error) {
	store, err := localStore()
	if err != nil {
		return "", errCatalogRead
	}
	return filepath.Join(filepath.Dir(store.path), catalogFile), nil
}

// 与浮窗设置一样，不跟随目录或文件上的重解析点。注入路径也只能指向本偏好文件。
func checkCatalogPath(path string) error {
	if !filepath.IsAbs(path) || filepath.Base(path) != catalogFile {
		return os.ErrInvalid
	}
	dir := filepath.Dir(path)
	for _, entry := range []string{dir, path} {
		p, err := windows.UTF16PtrFromString(entry)
		if err != nil {
			return err
		}
		attrs, err := windows.GetFileAttributes(p)
		if err != nil {
			return err
		}
		if attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 ||
			(attrs&windows.FILE_ATTRIBUTE_DIRECTORY != 0) != (entry == dir) {
			return os.ErrInvalid
		}
	}
	return nil
}

func ReadCatalogSettings(path string) (CatalogSettings, error) {
	fallback := CatalogSettings{Sort: CatalogNewest}
	if err := checkCatalogPath(path); errors.Is(err, os.ErrNotExist) {
		return fallback, nil
	} else if err != nil {
		return fallback, errCatalogRead
	}
	f, err := os.Open(path)
	if err != nil {
		return fallback, errCatalogRead
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxCatalogBytes+1))
	var s *CatalogSettings
	if err != nil || len(data) > maxCatalogBytes || json.Unmarshal(data, &s) != nil || s == nil || len(s.Favorites) > maxPrices {
		return fallback, errCatalogRead
	}
	return s.normalized(), nil
}

func SaveCatalogSettings(path string, s CatalogSettings) error {
	if err := checkCatalogPath(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return errCatalogWrite
	}
	dir := filepath.Dir(path)
	if len(s.Favorites) > maxPrices || privateDir(dir) != nil {
		return errCatalogWrite
	}
	f, err := os.CreateTemp(dir, "catalog-*.tmp")
	if err != nil {
		return errCatalogWrite
	}
	defer os.Remove(f.Name())
	if err = json.NewEncoder(f).Encode(s.normalized()); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil || closeErr != nil || os.Rename(f.Name(), path) != nil {
		return errCatalogWrite
	}
	return nil
}
