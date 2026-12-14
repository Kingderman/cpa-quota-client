package quotaclient

import (
	"os"
	"path/filepath"
	"testing"
)

func TestQuotaDisplayModePersistence(t *testing.T) {
	dir := t.TempDir()
	store := settingsStore{path: filepath.Join(dir, "key-private"), mkdir: func(d string) error { return os.MkdirAll(d, 0700) }}
	if store.loadQuotaDisplayAmounts() {
		t.Fatal("默认应显示百分比")
	}
	if err := store.saveQuotaDisplayAmounts(true); err != nil || !store.loadQuotaDisplayAmounts() {
		t.Fatalf("未恢复金额偏好: %v", err)
	}
	if err := store.saveQuotaDisplayAmounts(false); err != nil || store.loadQuotaDisplayAmounts() {
		t.Fatalf("未保存百分比偏好: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, quotaDisplayFile), []byte("amount-not-valid"), 0600); err != nil {
		t.Fatal(err)
	}
	if store.loadQuotaDisplayAmounts() {
		t.Fatal("非法内容不应生效")
	}
	if _, err := os.Stat(store.path); !os.IsNotExist(err) {
		t.Fatal("额度偏好不应写入凭据文件")
	}
}
