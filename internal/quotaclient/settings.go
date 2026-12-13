package quotaclient

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type Settings struct {
	ServerURL string `json:"server_url"`
	APIKey    string `json:"-"`
}

// 即使误打印结构体，也不输出已输入的密钥或地址。
func (Settings) String() string     { return "[已隐藏的额度客户端设置]" }
func (s Settings) GoString() string { return s.String() }

var (
	errSettingsRead    = errors.New("无法读取当前用户的额度设置，请重新配置")
	errSettingsWrite   = errors.New("无法保存当前用户的额度设置；原设置未替换")
	errSettingsProtect = errors.New("无法用当前 Windows 用户保护密钥，未保存设置")
)

const maxSettingsBlob = 32 << 10

// 地址和密钥必须一起加密并完整性保护。不能仅加密密钥、把可替换的服务地址存在旁边。
type privateSettings struct {
	Version   int    `json:"version"`
	ServerURL string `json:"server_url"`
	APIKey    string `json:"api_key,omitempty"`
}

type settingsStore struct {
	path               string
	protect, unprotect func([]byte) ([]byte, error)
	mkdir              func(string) error
}

// Validate 校验当前会话的地址与密钥组合，即使用户选择不保存密钥也应先检查。
func (s Settings) Validate() error {
	_, err := s.validated()
	return err
}

func (s Settings) validated() (Settings, error) {
	if s.ServerURL == "" && s.APIKey == "" {
		return Settings{}, nil
	}
	u, err := normalizeBase(s.ServerURL)
	if err != nil {
		return Settings{}, err
	}
	if urlContainsKey(u, s.APIKey) {
		return Settings{}, errURL
	}
	if s.APIKey != "" && !validKey(s.APIKey) {
		return Settings{}, errKey
	}
	s.ServerURL = strings.TrimSpace(s.ServerURL)
	// 保留用户输入：normalizeBase 只在构造实际请求时去掉一次 /v1，反复保存不应改变目的地。
	return s, nil
}

func (store settingsStore) load() (Settings, error) {
	f, err := os.Open(store.path)
	if errors.Is(err, os.ErrNotExist) {
		return Settings{}, nil
	}
	if err != nil {
		return Settings{}, errSettingsRead
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxSettingsBlob+1))
	if err != nil || len(b) == 0 || len(b) > maxSettingsBlob {
		return Settings{}, errSettingsRead
	}
	plain, err := store.unprotect(b)
	if err != nil || len(plain) == 0 || len(plain) > maxSettingsBlob {
		return Settings{}, errSettingsRead
	}
	defer clear(plain)
	var disk privateSettings
	if err := json.Unmarshal(plain, &disk); err != nil || disk.Version != 1 || disk.ServerURL == "" {
		return Settings{}, errSettingsRead
	}
	s, err := (Settings{ServerURL: disk.ServerURL, APIKey: disk.APIKey}).validated()
	if err != nil {
		return Settings{}, errSettingsRead
	}
	return s, nil
}

func (store settingsStore) save(s Settings) error {
	var err error
	s, err = s.validated()
	if err != nil {
		return err
	}
	if s.ServerURL == "" {
		if err := os.Remove(store.path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return errSettingsWrite
		}
		return nil
	}
	plain, err := json.Marshal(privateSettings{Version: 1, ServerURL: s.ServerURL, APIKey: s.APIKey})
	if err != nil {
		return errSettingsWrite
	}
	defer clear(plain)
	sealed, err := store.protect(plain)
	if err != nil || len(sealed) == 0 || len(sealed) > maxSettingsBlob {
		return errSettingsProtect
	}
	dir := filepath.Dir(store.path)
	if err := store.mkdir(dir); err != nil {
		return errSettingsWrite
	}
	// 临时文件也只接收密文；替换整份设置，避免写失败后密钥与目标不配对。
	f, err := os.CreateTemp(dir, "quota-*.tmp")
	if err != nil {
		return errSettingsWrite
	}
	defer os.Remove(f.Name())
	_, err = f.Write(sealed)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil || closeErr != nil || os.Rename(f.Name(), store.path) != nil {
		return errSettingsWrite
	}
	return nil
}
