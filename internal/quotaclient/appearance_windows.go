package quotaclient

import "errors"

var motionOptions = [...]string{"auto", "smooth", "off"}
var errAppearance = errors.New("无法保存显示偏好，请重试。")

// 独立于连接配置，未选择时使用小窗并尊重系统的减少动态效果设置。
func LoadAppearance() (bool, int) {
	s, err := localStore()
	if err != nil {
		return true, 0
	}
	compact := s.loadPreference("window-mode", "mini") != "full"
	saved := s.loadPreference("motion", "auto")
	for i, v := range motionOptions {
		if saved == v {
			return compact, i
		}
	}
	return compact, 0
}

func SaveCompact(compact bool) error {
	s, err := localStore()
	if err != nil {
		return errAppearance
	}
	mode := "full"
	if compact {
		mode = "mini"
	}
	return s.savePreference("window-mode", mode, errAppearance)
}

func SaveMotion(mode int) error {
	s, err := localStore()
	if err != nil || mode < 0 || mode >= len(motionOptions) {
		return errAppearance
	}
	return s.savePreference("motion", motionOptions[mode], errAppearance)
}
