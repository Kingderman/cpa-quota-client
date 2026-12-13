package quotafollow

import (
	"errors"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows/registry"
)

const (
	runKey  = `Software\Microsoft\Windows\CurrentVersion\Run`
	runName = "CPAQuotaClient.FollowChatGPT"
)

func currentCommand() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(exe) {
		return "", errors.New("无法确定额度客户端的绝对路径")
	}
	return quoteStartupPath(exe)
}

func storedCommand(k registry.Key) (string, bool, error) {
	v, typ, err := k.GetStringValue(runName)
	if errors.Is(err, registry.ErrNotExist) {
		return "", false, nil
	}
	if errors.Is(err, registry.ErrUnexpectedType) || (err == nil && typ != registry.SZ) {
		return "", false, errRunCollision
	}
	if err != nil {
		return "", false, err
	}
	if exe, ok := runExecutable(v); !ok || !filepath.IsAbs(exe) {
		return "", false, errRunCollision
	}
	return v, true, nil
}

// StartupEnabled 仅读取本程序在当前用户下配置的登录启动项，不创建任何键。
// 系统策略或用户在 Windows 启动应用设置中禁用该项时，Windows 仍有最终决定权。
func StartupEnabled() (bool, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer k.Close()
	v, present, err := storedCommand(k)
	if err != nil || !present {
		return false, err
	}
	cmd, err := currentCommand()
	return err == nil && sameRunCommand(v, cmd), err
}

// SetStartup 只应由用户在客户端内明确切换开关时调用。启用/撤销只动 HKCU Run
// 中本程序专属的一个字符串值；不设置服务、不提权、不改系统的启动批准策略。
func SetStartup(enabled bool) error {
	cmd, err := currentCommand()
	if err != nil {
		return err
	}
	if enabled {
		if err := validateRunLength(cmd); err != nil {
			return err
		}
	}
	var k registry.Key
	const rights = registry.QUERY_VALUE | registry.SET_VALUE
	if enabled {
		k, _, err = registry.CreateKey(registry.CURRENT_USER, runKey, rights)
	} else {
		k, err = registry.OpenKey(registry.CURRENT_USER, runKey, rights)
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
	}
	if err != nil {
		return err
	}
	defer k.Close()
	v, present, err := storedCommand(k)
	if err != nil {
		return err
	}
	action, err := plannedRunAction(enabled, present, v, cmd)
	if err != nil {
		return err
	}
	switch action {
	case writeRunValue:
		return k.SetStringValue(runName, cmd)
	case removeRunValue:
		if err := k.DeleteValue(runName); !errors.Is(err, registry.ErrNotExist) {
			return err
		}
	}
	return nil
}
