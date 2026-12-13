package quotaclient

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestFloatSettingsRoundTrip(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "panel")
	store := settingsStore{path: filepath.Join(dir, "settings.dpapi"), mkdir: privateDir}
	if initial := store.loadFloatSettings(); initial != (FloatSettings{}) {
		t.Fatal("旧版无悬浮窗设置时应默认关闭")
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("只读启动不应创建目录")
	}
	s := FloatSettings{
		Visible: true,
		Work:    windows.Rect{Left: -1920, Top: -60, Right: 0, Bottom: 980},
		Window:  windows.Rect{Left: -142, Top: -45, Right: -54, Bottom: 43},
	}
	if err := store.saveFloatSettings(s); err != nil {
		t.Fatal(err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 || files[0].Name() != floatSettingsFile {
		t.Fatal("保存悬浮窗不应创建其他设置")
	}
	if err := os.WriteFile(store.path, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := store.saveCloseMode(HideOnClose); err != nil {
		t.Fatal(err)
	}
	if got := store.loadFloatSettings(); got != s {
		t.Fatalf("未恢复负坐标和开启状态 %+v", got)
	}
	s.Visible = false
	if err := store.saveFloatSettings(s); err != nil || store.loadFloatSettings() != s {
		t.Fatal("关闭后应保留原位置")
	}
	bad := s
	bad.Window.Right = 200
	if err := store.saveFloatSettings(bad); err == nil || store.loadFloatSettings() != s {
		t.Fatal("不能以异常位置覆盖上次有效设置")
	}
	if data, err := os.ReadFile(store.path); err != nil || string(data) != "fixture" || store.loadCloseMode() != HideOnClose {
		t.Fatal("不应修改连接或退出设置")
	}
}

func TestInvalidFloatSettings(t *testing.T) {
	dir := t.TempDir()
	store := settingsStore{path: filepath.Join(dir, "settings.dpapi"), mkdir: privateDir}
	path := filepath.Join(dir, floatSettingsFile)
	for _, data := range []string{
		"", "{", "null", `{"visible":true}`, strings.Repeat("x", 2048),
		`{"visible":true,"window":{"Right":70,"Bottom":70},"work":{"Left":-2147483648,"Right":2147483647,"Bottom":1000}}`,
		`{"visible":true,"window":{"Right":70,"Bottom":70},"work":{"Right":60,"Bottom":1000}}`,
		`{"visible":true,"window":{"Right":70,"Bottom":60},"work":{"Right":1000,"Bottom":1000}}`,
	} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if got := store.loadFloatSettings(); got != (FloatSettings{}) {
			t.Fatalf("异常文件应安全降级 %+v", got)
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	r := windows.Rect{Right: 70, Bottom: 70}
	if err := store.saveFloatSettings(FloatSettings{Window: r, Work: r}); err == nil {
		t.Fatal("目标为目录时应返回错误")
	}
	if tmp, err := filepath.Glob(filepath.Join(dir, "float-*.tmp")); err != nil || len(tmp) != 0 {
		t.Fatal("保存失败留下了临时文件")
	}
}
