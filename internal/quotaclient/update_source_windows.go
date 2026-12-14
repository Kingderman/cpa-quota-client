package quotaclient

import "errors"

const updateSourceFile = "update-source"

var errUpdateSource = errors.New("无法保存更新源，请重试。")

// Only a missing preference defaults to GitHub. On a corrupt or unreadable
// preference the UI requires a new choice instead of contacting another host.
func LoadUpdateSource() string {
	store, err := localStore()
	if err != nil {
		return ""
	}
	return store.loadUpdateSource()
}

func SaveUpdateSource(source string) error {
	store, err := localStore()
	if err != nil {
		return errUpdateSource
	}
	return store.saveUpdateSource(source)
}

func (s settingsStore) loadUpdateSource() string {
	switch value := s.loadPreference(updateSourceFile, "github"); value {
	case "github", "gitee":
		return value
	}
	return ""
}

func (s settingsStore) saveUpdateSource(value string) error {
	if value != "github" && value != "gitee" {
		return errUpdateSource
	}
	return s.savePreference(updateSourceFile, value, errUpdateSource)
}
