package quotaclient

import "math/big"

// CatalogOrder 是本地价目表排序偏好，不影响向服务端发出的请求。
type CatalogOrder string

const (
	CatalogNewest    CatalogOrder = "newest"
	CatalogPriceAsc  CatalogOrder = "price_asc"
	CatalogPriceDesc CatalogOrder = "price_desc"
)

// LowestInputMicroCNY 返回同一模型各原币报价中最低的折后基础输入价（人民币微单位）。
// 仅用起点为零的档位，不套用阶梯倍率、不重复打折。缺少有效基础价时返回 nil。
func LowestInputMicroCNY(rows []Price) *big.Int {
	var lowest *big.Int
	for _, p := range rows {
		if p.MinContextTokens != 0 || p.InputMicro < 0 || (p.Currency != "USD" && p.Currency != "CNY") {
			continue
		}
		price := big.NewInt(p.InputMicro)
		if p.Currency == "USD" {
			price.Mul(price, big.NewInt(cnyPerUSD))
		}
		if lowest == nil || price.Cmp(lowest) < 0 {
			lowest = price
		}
	}
	return lowest
}
