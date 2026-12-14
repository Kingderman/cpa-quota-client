package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestCatalogPreferencesRestart(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "panel")
	path := filepath.Join(dir, "catalog-preferences.json")
	p, err := readCatalogPreferences(path)
	if err != nil || p.Sort != orderNewest || len(p.Favorites) != 0 {
		t.Fatalf("初次启动应默认按新旧排序，无收藏：%+v, %v", p, err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("启动时不应创建或改写文件")
	}

	p.toggleFavorite("GPT-6.1-Luna")
	p.toggleFavorite("组织/Task-fast:v1")
	for _, order := range []catalogOrder{orderPriceAsc, orderPriceDesc, orderNewest} {
		p.Sort = order
		if err := saveCatalogPreferences(path, p); err != nil {
			t.Fatal(err)
		}
		p, err = readCatalogPreferences(path)
		if err != nil || p.Sort != order || !p.isFavorite("gpt-6.1-LUNA") || !p.isFavorite("组织/task-fast:v1") || len(p.Favorites) != 2 {
			t.Fatalf("重启后未恢复排序和收藏：%+v, %v", p, err)
		}
	}
	p.toggleFavorite("GPT-6.1-LUNA")
	if err := saveCatalogPreferences(path, p); err != nil {
		t.Fatal(err)
	}
	if got, err := readCatalogPreferences(path); err != nil || got.isFavorite("gpt-6.1-luna") || len(got.Favorites) != 1 {
		t.Fatal("取消收藏后重启不应恢复已取消的模型")
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 || files[0].Name() != filepath.Base(path) {
		t.Fatal("只应生成一个独立偏好文件")
	}
}

func TestCatalogPreferencesIsolatedFields(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "catalog-preferences.json")
	const seed = `{"sort":"future","favorites":{"GPT-6.3-ASTRA":true,"gpt-6.3-astra":true,"other":false,"standard":true,"cum-test":true},"api_key":"fixture"}`
	if err := os.WriteFile(path, []byte(seed), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := readCatalogPreferences(path)
	if err != nil || p.Sort != orderNewest || len(p.Favorites) != 1 || !p.isFavorite("gpt-6.3-astra") {
		t.Fatalf("未知排序应回退且仅保留有效星标：%+v, %v", p, err)
	}
	p.Sort = "unexpected"
	p.Favorites["org/sk-test"] = true
	if err := saveCatalogPreferences(path, p); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	var fields map[string]json.RawMessage
	if err != nil || json.Unmarshal(b, &fields) != nil || len(fields) != 2 || string(fields["sort"]) != `"newest"` ||
		string(fields["favorites"]) != `{"gpt-6.3-astra":true}` {
		t.Fatalf("磁盘只能含已知排序和有效收藏：%s, %v", b, err)
	}
	for _, name := range []string{"settings.dpapi", "close-mode", "float-window.json"} {
		other := filepath.Join(dir, name)
		if err := os.WriteFile(other, []byte("untouched"), 0600); err != nil {
			t.Fatal(err)
		}
		if saveCatalogPreferences(other, p) == nil || saveCatalogPreferences(path, p) != nil {
			t.Fatal("只能写入独立价目表偏好文件")
		}
		if got, err := os.ReadFile(other); err != nil || string(got) != "untouched" {
			t.Fatalf("不应改写 %s", name)
		}
	}
}

func TestCatalogPreferencesInvalidFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "catalog-preferences.json")
	for _, data := range []string{"", "{", "null", `{"favorites":["x"]}`, strings.Repeat(" ", 3<<20) + "{}"} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		p, err := readCatalogPreferences(path)
		if err == nil || p.Sort != orderNewest || len(p.Favorites) != 0 {
			t.Fatal("异常偏好文件不能阻止默认排序")
		}
	}
	blocked := filepath.Join(t.TempDir(), "catalog-preferences.json")
	if err := os.Mkdir(blocked, 0700); err != nil {
		t.Fatal(err)
	}
	if saveCatalogPreferences(blocked, catalogPreferences{}) == nil {
		t.Fatal("写入被阻止时应通知调用方")
	}
}

func TestCatalogPreferencesFailedReplacement(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "catalog-preferences.json")
	p := catalogPreferences{Sort: orderPriceAsc}
	p.toggleFavorite("gpt-6.2-sol")
	if err := saveCatalogPreferences(path, p); err != nil {
		t.Fatal(err)
	}
	// 模拟文件被占用：允许读取、不允许替换，确保已写好的临时文件不会损坏旧偏好。
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	if saveCatalogPreferences(path, catalogPreferences{Sort: orderPriceDesc}) == nil {
		t.Fatal("无法替换时必须报告失败")
	}
	got, err := readCatalogPreferences(path)
	if err != nil || got.Sort != orderPriceAsc || !got.isFavorite("GPT-6.2-SOL") {
		t.Fatal("原文件应保持完整")
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Fatal("写入失败不应残留临时文件")
	}
}
