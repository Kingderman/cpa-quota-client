package main

import (
	"strings"

	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
)

type catalogPreferences quotaclient.CatalogSettings

func (p catalogPreferences) isFavorite(model string) bool {
	return p.Favorites[strings.ToLower(model)]
}

// 返回操作后的星标状态。按完整模型名记录，同一模型的各档共用一颗星。
func (p *catalogPreferences) toggleFavorite(model string) bool {
	id := quotaclient.CatalogFavoriteID(model)
	if id == "" {
		return false
	}
	if p.Favorites[id] {
		delete(p.Favorites, id)
		return false
	}
	if p.Favorites == nil {
		p.Favorites = make(map[string]bool)
	}
	p.Favorites[id] = true
	return true
}
