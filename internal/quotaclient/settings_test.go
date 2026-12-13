package quotaclient

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 仅在隔离临时目录测试文件事务；真实 Windows DPAPI 的测试另列于 settings_windows_test.go。
func fixtureStore(t *testing.T, base string) settingsStore {
	t.Helper()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		t.Fatal(err)
	}
	return settingsStore{
		path:      filepath.Join(base, "client", "settings.dpapi"),
		protect:   func(p []byte) ([]byte, error) { return aead.Seal(nil, nil, p, nil), nil },
		unprotect: func(p []byte) ([]byte, error) { return aead.Open(nil, nil, p, nil) },
		mkdir:     func(dir string) error { return os.MkdirAll(dir, 0700) },
	}
}

func TestStoreBindsServerAndCredentialAndCanForget(t *testing.T) {
	base := t.TempDir()
	store := fixtureStore(t, base)
	if got, err := store.load(); err != nil || got != (Settings{}) {
		t.Fatal("新安装应无设置")
	}
	s := Settings{ServerURL: "https://cpa.example/team/v1", APIKey: testKey}
	if err := store.save(s); err != nil {
		t.Fatal(err)
	}
	read := func() []byte {
		b, err := os.ReadFile(store.path)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	blob := read()
	if bytes.Contains(blob, []byte(testKey)) || bytes.Contains(blob, []byte(s.ServerURL)) {
		t.Fatal("设置文件存在明文")
	}
	got, err := store.load()
	if err != nil || got != s {
		t.Fatalf("设置未能往返: %v", err)
	}
	different := fixtureStore(t, base)
	if v, err := different.load(); err != errSettingsRead || v != (Settings{}) {
		t.Fatal("其他保护上下文不应恢复已有设置")
	}
	for _, bad := range []Settings{{ServerURL: "http://elsewhere.example"}, {ServerURL: s.ServerURL, APIKey: "admin-provider-credential"}, {APIKey: testKey}} {
		if err := store.save(bad); err == nil || strings.Contains(err.Error(), bad.APIKey) && bad.APIKey != "" {
			t.Fatal("错误设置应拒绝且不回显")
		}
		if !bytes.Equal(blob, read()) {
			t.Fatal("无效输入覆盖了旧设置")
		}
	}
	s.APIKey = ""
	if err := store.save(s); err != nil {
		t.Fatal(err)
	}
	if got, err := store.load(); err != nil || got != s {
		t.Fatal("只保留地址时不应恢复旧密钥")
	}
	if err := store.save(Settings{}); err != nil {
		t.Fatal(err)
	}
	if err := store.save(Settings{}); err != nil {
		t.Fatal("重复清除应成功")
	}
	files, err := os.ReadDir(filepath.Dir(store.path))
	if err != nil || len(files) != 0 {
		t.Fatal("不应有备份或临时文件遗留")
	}
}

func TestStoreRejectsDamageAndDoesNotReplaceOnFailure(t *testing.T) {
	store := fixtureStore(t, t.TempDir())
	s := Settings{ServerURL: "http://127.0.0.1:8317", APIKey: testKey}
	if err := store.save(s); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(store.path)
	if err != nil {
		t.Fatal(err)
	}
	bad := store
	bad.protect = func([]byte) ([]byte, error) { return nil, errors.New("cause with " + testKey) }
	if err := bad.save(s); err != errSettingsProtect {
		t.Fatal("不应把加密失败详情暴露给调用者")
	}
	if got, err := store.load(); err != nil || got != s {
		t.Fatal("加密失败不应覆盖已有文件")
	}
	bad = store
	bad.mkdir = func(string) error { return errors.New("not writable") }
	if err := bad.save(s); err != errSettingsWrite {
		t.Fatal("无法写入时应拒绝")
	}
	if got, err := store.load(); err != nil || got != s {
		t.Fatal("保存失败不应覆盖已有文件")
	}
	for _, data := range [][]byte{nil, bytes.Repeat([]byte("z"), maxSettingsBlob+1), b[:len(b)-1], []byte(testKey)} {
		if err := os.WriteFile(store.path, data, 0600); err != nil {
			t.Fatal(err)
		}
		got, err := store.load()
		if err != errSettingsRead || got != (Settings{}) || strings.Contains(err.Error(), testKey) {
			t.Fatal("破损密文不应恢复地址或凭据")
		}
	}
	if err := store.save(Settings{}); err != nil {
		t.Fatal("应可清除损坏的配置")
	}
}

func TestSettingsNotPrinted(t *testing.T) {
	s := Settings{ServerURL: "https://example.test/", APIKey: testKey}
	j, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{string(j), fmt.Sprint(s), fmt.Sprintf("%+v", s), fmt.Sprintf("%#v", s)} {
		if strings.Contains(text, testKey) {
			t.Fatal("公开设置对象误输出密钥")
		}
	}
}
