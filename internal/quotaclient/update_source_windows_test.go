package quotaclient

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUpdateSourcePreference(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "CPAQuotaPanel")
	store := settingsStore{path: filepath.Join(dir, "settings.dpapi"), mkdir: func(d string) error { return os.MkdirAll(d, 0700) }}
	if store.loadUpdateSource() != "github" {
		t.Fatal("missing selection must default to GitHub")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("reads must not create a directory")
	}
	if err := store.saveQuotaDisplayAmounts(true); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.path, []byte("unchanged"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"gitee", "github", "gitee"} {
		if err := store.saveUpdateSource(value); err != nil || store.loadUpdateSource() != value {
			t.Fatalf("selection not restored: %s: %v", value, err)
		}
	}
	path := filepath.Join(dir, updateSourceFile)
	if store.saveUpdateSource("arbitrary") == nil || store.loadUpdateSource() != "gitee" {
		t.Fatal("invalid selection overwrote stored value")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "gitee" {
		t.Fatal("unexpected data stored")
	}
	if err := os.WriteFile(path, []byte("gitee\nnot-a-source"), 0600); err != nil || store.loadUpdateSource() != "" {
		t.Fatal("corrupted preferences must not cause fallback")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil || store.saveUpdateSource("github") == nil || store.loadUpdateSource() != "" {
		t.Fatal("invalid preference path not rejected")
	}
	if data, err := os.ReadFile(store.path); err != nil || string(data) != "unchanged" || !store.loadQuotaDisplayAmounts() {
		t.Fatal("unrelated settings modified")
	}
}
