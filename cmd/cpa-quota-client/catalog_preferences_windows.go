package main

import "github.com/Kingderman/cpa-quota-client/internal/quotaclient"

func catalogPreferencesPath() (string, error) {
	return quotaclient.CatalogSettingsPath()
}

func readCatalogPreferences(path string) (catalogPreferences, error) {
	s, err := quotaclient.ReadCatalogSettings(path)
	return catalogPreferences(s), err
}

func saveCatalogPreferences(path string, p catalogPreferences) error {
	return quotaclient.SaveCatalogSettings(path, quotaclient.CatalogSettings(p))
}
