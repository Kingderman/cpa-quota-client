package quotaclient

import "strings"

// CatalogSettings 只存用户选中的排序和模型标识，不含服务器、价格、Key 或账户信息。
type CatalogSettings struct {
	Sort      CatalogOrder    `json:"sort"`
	Favorites map[string]bool `json:"favorites"`
}

// CatalogFavoriteID 与报价去重使用同一完整名称，不按版本、币种或阶梯拆分收藏。
func CatalogFavoriteID(model string) string {
	if !priceModel.MatchString(model) || strings.TrimSpace(model) != model || strings.Contains(model, "://") {
		return ""
	}
	id := strings.ToLower(model)
	if id == "standard" || priceCredential.MatchString(id) || issuedKeyInURL.MatchString(id) {
		return ""
	}
	return id
}

func (s CatalogSettings) normalized() CatalogSettings {
	if s.Sort != CatalogPriceAsc && s.Sort != CatalogPriceDesc {
		s.Sort = CatalogNewest
	}
	favorites := make(map[string]bool)
	for name, starred := range s.Favorites {
		if id := CatalogFavoriteID(name); starred && id != "" {
			favorites[id] = true
		}
	}
	s.Favorites = favorites
	return s
}
