package quotaclient

import "errors"

const quotaDisplayFile = "quota-display-mode"

var errQuotaDisplay = errors.New("无法保存额度显示偏好")

// The display preference is independent of the credentials and holds no quota data.
func LoadQuotaDisplayAmounts() bool {
	store, err := localStore()
	return err == nil && store.loadQuotaDisplayAmounts()
}

func SaveQuotaDisplayAmounts(amounts bool) error {
	store, err := localStore()
	if err != nil {
		return errQuotaDisplay
	}
	return store.saveQuotaDisplayAmounts(amounts)
}

func (s settingsStore) loadQuotaDisplayAmounts() bool {
	return s.loadPreference(quotaDisplayFile, "percent") == "amount"
}

func (s settingsStore) saveQuotaDisplayAmounts(amounts bool) error {
	mode := "percent"
	if amounts {
		mode = "amount"
	}
	return s.savePreference(quotaDisplayFile, mode, errQuotaDisplay)
}
