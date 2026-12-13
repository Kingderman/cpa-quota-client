package quotaclient

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// FloatSettings 只记录开关和上次的屏幕几何信息，不含凭据或会话信息。
// 负坐标可表示位于主显示器左侧、上方的副显示器。
type FloatSettings struct {
	Visible bool         `json:"visible"`
	Window  windows.Rect `json:"window"`
	Work    windows.Rect `json:"work"`
}

const floatSettingsFile = "float-window.json"

var errFloatSettings = errors.New("未能保存悬浮窗状态，下次启动时可能需要重新调整。")

// 拒绝越界和异常矩形，保证后续工作区转换中的差值和乘积不会溢出。
func (s FloatSettings) valid() bool {
	w, r := s.Work, s.Window
	size := int64(r.Right) - int64(r.Left)
	return size > 0 && size <= 4096 && size == int64(r.Bottom)-int64(r.Top) &&
		w.Left <= r.Left && r.Right <= w.Right && w.Top <= r.Top && r.Bottom <= w.Bottom &&
		int64(w.Right)-int64(w.Left) < 1<<31 && int64(w.Bottom)-int64(w.Top) < 1<<31
}

func LoadFloatSettings() FloatSettings {
	store, err := localStore()
	if err != nil {
		return FloatSettings{}
	}
	return store.loadFloatSettings()
}

func SaveFloatSettings(s FloatSettings) error {
	store, err := localStore()
	if err != nil {
		return errFloatSettings
	}
	return store.saveFloatSettings(s)
}

func (store settingsStore) loadFloatSettings() FloatSettings {
	dir := filepath.Dir(store.path)
	path := filepath.Join(dir, floatSettingsFile)
	for _, entry := range []string{dir, path} {
		name, err := windows.UTF16PtrFromString(entry)
		if err != nil {
			return FloatSettings{}
		}
		attrs, err := windows.GetFileAttributes(name)
		if err != nil || attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return FloatSettings{}
		}
	}
	f, err := os.Open(path)
	if err != nil {
		return FloatSettings{}
	}
	defer f.Close()
	const limit = 1024
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	var s FloatSettings
	if err != nil || len(data) > limit || json.Unmarshal(data, &s) != nil || !s.valid() {
		return FloatSettings{}
	}
	return s
}

func (store settingsStore) saveFloatSettings(s FloatSettings) error {
	dir := filepath.Dir(store.path)
	if !s.valid() || store.mkdir(dir) != nil {
		return errFloatSettings
	}
	f, err := os.CreateTemp(dir, "float-*.tmp")
	if err != nil {
		return errFloatSettings
	}
	defer os.Remove(f.Name())
	if err = json.NewEncoder(f).Encode(s); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil || closeErr != nil || os.Rename(f.Name(), filepath.Join(dir, floatSettingsFile)) != nil {
		return errFloatSettings
	}
	return nil
}
