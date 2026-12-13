//go:build !windows

package quotaclient

import "errors"

var errUnsupportedSettings = errors.New("只有 Windows 客户端支持使用当前用户的 DPAPI 存取本机设置")

func LoadSettings() (Settings, error) { return Settings{}, errUnsupportedSettings }
func SaveSettings(Settings) error     { return errUnsupportedSettings }
