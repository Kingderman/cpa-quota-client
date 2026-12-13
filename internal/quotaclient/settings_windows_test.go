//go:build windows

package quotaclient

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// 只在测试临时目录使用合成密钥；不打开运行测试者的真实配置。
func TestUserDPAPIRoundTripAndForget(t *testing.T) {
	store := settingsStore{path: filepath.Join(t.TempDir(), "panel", "settings.dpapi"), protect: protectData, unprotect: unprotectData, mkdir: privateDir}
	s := Settings{ServerURL: "https://fixture.invalid", APIKey: testKey}
	if err := store.save(s); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(store.path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b, []byte(testKey)) || bytes.Contains(b, []byte(s.ServerURL)) {
		t.Fatal("Windows 设置含明文")
	}
	if v, err := store.load(); err != nil || v != s {
		t.Fatal("同用户 DPAPI 恢复失败")
	}
	b[len(b)/2] ^= 1
	if err := os.WriteFile(store.path, b, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.load(); err == nil {
		t.Fatal("拒绝篡改的 DPAPI 文件")
	}
	s.APIKey = ""
	if err := store.save(s); err != nil {
		t.Fatal(err)
	}
	if v, err := store.load(); err != nil || v != s {
		t.Fatal("忘记后不能再使用原密钥")
	}
	if err := store.save(Settings{}); err != nil {
		t.Fatal(err)
	}
}
