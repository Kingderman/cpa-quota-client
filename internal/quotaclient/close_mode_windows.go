package quotaclient

import (
	"errors"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// 关闭方式与地址、密钥分开保存。即使没有配置 CPA，也可以独立设置或恢复询问。
type CloseMode string

const (
	AskOnClose    CloseMode = "ask"
	HideOnClose   CloseMode = "tray"
	ExitOnClose   CloseMode = "exit"
	closeModeFile           = "close-mode"
)

var errCloseModeWrite = errors.New("无法保存默认退出方式，请稍后重试。")

func LoadCloseMode() CloseMode {
	store, err := localStore()
	if err != nil {
		return AskOnClose
	}
	return store.loadCloseMode()
}

func SaveCloseMode(mode CloseMode) error {
	store, err := localStore()
	if err != nil {
		return errCloseModeWrite
	}
	return store.saveCloseMode(mode)
}

func (store settingsStore) loadCloseMode() CloseMode {
	dir := filepath.Dir(store.path)
	// 读取不创建目录，忽略无效文件、旧版缺省及重解析点。
	for _, path := range []string{dir, filepath.Join(dir, closeModeFile)} {
		p, err := windows.UTF16PtrFromString(path)
		if err != nil {
			return AskOnClose
		}
		attrs, err := windows.GetFileAttributes(p)
		if err != nil || attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return AskOnClose
		}
	}
	f, err := os.Open(filepath.Join(dir, closeModeFile))
	if err != nil {
		return AskOnClose
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 5))
	if err == nil {
		if mode := CloseMode(data); mode == HideOnClose || mode == ExitOnClose {
			return mode
		}
	}
	return AskOnClose
}

func (store settingsStore) saveCloseMode(mode CloseMode) error {
	if mode != AskOnClose && mode != HideOnClose && mode != ExitOnClose {
		return errCloseModeWrite
	}
	dir := filepath.Dir(store.path)
	if err := store.mkdir(dir); err != nil {
		return errCloseModeWrite
	}
	f, err := os.CreateTemp(dir, "close-*.tmp")
	if err != nil {
		return errCloseModeWrite
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(string(mode))
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil || closeErr != nil || os.Rename(f.Name(), filepath.Join(dir, closeModeFile)) != nil {
		return errCloseModeWrite
	}
	return nil
}
