package main

import (
	"cmp"
	"math/big"
	"regexp"
	"slices"
	"strings"

	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
)

type catalogOrder = quotaclient.CatalogOrder

const (
	orderNewest    = quotaclient.CatalogNewest
	orderPriceAsc  = quotaclient.CatalogPriceAsc
	orderPriceDesc = quotaclient.CatalogPriceDesc
)

type catalogGroup struct {
	rows     []quotaclient.Price
	favorite bool
	input    *big.Int
	version  []string
	family   int
}

// 在搜索之后、分页之前移动整组，组内报价的原币和档位顺序不变。
// 同一排序键保留服务端的首次出现顺序，切换排序不改写同步数据。
func orderedCatalog(items []quotaclient.Price, mode catalogOrder, favorites map[string]bool) []quotaclient.Price {
	byPrice := mode == orderPriceAsc || mode == orderPriceDesc
	var groups []catalogGroup
	for rows := groupPriceModels(items); len(rows) > 0; {
		end := 1
		for end < len(rows) && rows[end].Model == rows[0].Model {
			end++
		}
		group := rows[:end]
		rows = rows[end:]
		if group[0].IsStandard() {
			continue
		}
		name := strings.ToLower(group[0].Model)
		g := catalogGroup{rows: group, favorite: favorites[name]}
		if byPrice {
			g.input = quotaclient.LowestInputMicroCNY(group)
		} else {
			g.version, g.family = catalogVersion(name)
		}
		groups = append(groups, g)
	}
	slices.SortStableFunc(groups, func(a, b catalogGroup) int {
		if a.favorite != b.favorite {
			if a.favorite {
				return -1
			}
			return 1
		}
		if byPrice {
			// 未知价格不是免费项，升降序都放在已知价格之后。
			switch {
			case a.input == nil && b.input == nil:
				return 0
			case a.input == nil:
				return 1
			case b.input == nil:
				return -1
			case mode == orderPriceDesc:
				return b.input.Cmp(a.input)
			default:
				return a.input.Cmp(b.input)
			}
		}
		return cmp.Or(slices.CompareFunc(b.version, a.version, compareVersionPart), cmp.Compare(b.family, a.family))
	})
	display := make([]quotaclient.Price, 0, len(items))
	for _, group := range groups {
		display = append(display, group.rows...)
	}
	return display
}

var (
	versionToken = regexp.MustCompile(`(?:^|[^\pL\pN.])(?:gpt|o|v)?([0-9]+(?:\.[0-9]+)*)(?:$|[^\pL\pN])`)
	familyToken  = regexp.MustCompile(`(?:^|[^\pL\pN])(astra|sol|terra|luna)(?:$|[^\pL\pN])`)
	familyRank   = map[string]int{"astra": 4, "sol": 3, "terra": 2, "luna": 1}
)

// 只识别第一个版本号和它之后的完整系列名，避免把日期或 astra-max 的附加词当版本。
func catalogVersion(lowerName string) ([]string, int) {
	match := versionToken.FindStringSubmatchIndex(lowerName)
	if match == nil {
		return nil, 0
	}
	parts := strings.Split(lowerName[match[2]:match[3]], ".")
	if len(parts[0]) >= 4 { // 日期（2026-12-01、20261201 等）不是模型代际。
		return nil, 0
	}
	for i := range parts {
		parts[i] = strings.TrimLeft(parts[i], "0")
	}
	for len(parts) > 1 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	if family := familyToken.FindStringSubmatch(lowerName[match[3]:]); family != nil {
		return parts, familyRank[family[1]]
	}
	return parts, 0
}

// 去掉前导零后先比较位数，同位数再按字典序；6.10 新于 6.3，且长版本号不会溢出。
func compareVersionPart(a, b string) int {
	return cmp.Or(cmp.Compare(len(a), len(b)), strings.Compare(a, b))
}
