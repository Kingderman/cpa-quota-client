package quotaclient

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCloseModeStorage(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "panel")
	store := settingsStore{path: filepath.Join(dir, "settings.dpapi"), mkdir: privateDir}
	if store.loadCloseMode() != AskOnClose {
		t.Fatal("首次默认应询问")
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("读取偏好时不应创建目录")
	}
	if err := store.saveCloseMode(HideOnClose); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(store.path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("首次写入偏好不应创建连接文件")
	}
	const fixture = "synthetic-only"
	if err := os.WriteFile(store.path, []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []CloseMode{HideOnClose, ExitOnClose, AskOnClose, HideOnClose} {
		if err := store.saveCloseMode(mode); err != nil {
			t.Fatal(err)
		}
		if got := store.loadCloseMode(); got != mode {
			t.Fatalf("重载失败，实际为 %q", got)
		}
	}
	if data, err := os.ReadFile(store.path); err != nil || string(data) != fixture {
		t.Fatal("连接设置受到了影响")
	}
	if err := store.saveCloseMode("bad"); err == nil || store.loadCloseMode() != HideOnClose {
		t.Fatal("不可存储未知方式")
	}
	path := filepath.Join(dir, closeModeFile)
	for _, data := range []string{"", "invalid", "exit\n", "tray\x00", strings.Repeat("exit", 500)} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if store.loadCloseMode() != AskOnClose {
			t.Fatal("异常偏好应回退到询问")
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if store.saveCloseMode(ExitOnClose) == nil || store.loadCloseMode() != AskOnClose {
		t.Fatal("保存失败时应安全回退")
	}
	if tmp, err := filepath.Glob(filepath.Join(dir, "close-*.tmp")); err != nil || len(tmp) != 0 {
		t.Fatal("失败后遗留了临时文件")
	}
}
