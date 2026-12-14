package quotaclient

import (
	"encoding/json"
	"fmt"
	"math/big"
	"strings"
)

const (
	maxPriceTiers = 32
	maxThreshold  = 1<<53 - 1
	maxMultiplier = 1_000_000
	baseMilli     = 1000
)

type priceTier struct {
	threshold                     int64
	input, output, read, creation int64
}

// 阶梯与基础报价使用相同的严格解码策略。拒绝重复、未定义、缺失或无效的字段，
// 不允许把损坏的阶梯解释成统一报价。空数组也返回非 nil 切片，便于检测重复键。
func readPriceTiers(d *json.Decoder) ([]priceTier, error) {
	if !expectPriceToken(d, json.Delim('[')) {
		return nil, errPricesReply
	}
	tiers := make([]priceTier, 0)
	var previous int64
	for d.More() {
		if len(tiers) >= maxPriceTiers || !expectPriceToken(d, json.Delim('{')) {
			return nil, errPricesReply
		}
		var t priceTier
		fields := map[string]*int64{
			"threshold":   &t.threshold,
			"input_milli": &t.input, "output_milli": &t.output,
			"cache_read_milli": &t.read, "cache_creation_milli": &t.creation,
		}
		for d.More() {
			k, err := d.Token()
			name, _ := k.(string)
			dst := fields[name]
			if err != nil || dst == nil || d.Decode(dst) != nil || *dst < 1 {
				return nil, errPricesReply
			}
			delete(fields, name)
		}
		if len(fields) != 0 || !expectPriceToken(d, json.Delim('}')) ||
			t.threshold <= previous || t.threshold > maxThreshold ||
			max(t.input, t.output, t.read, t.creation) > maxMultiplier {
			return nil, errPricesReply
		}
		tiers = append(tiers, t)
		previous = t.threshold
	}
	if !expectPriceToken(d, json.Delim(']')) {
		return nil, errPricesReply
	}
	return tiers, nil
}

func expandPrice(base Price, tiers []priceTier) ([]Price, error) {
	if len(tiers) == 0 {
		if base.ContextMode != "" {
			return nil, errPricesReply
		}
		return []Price{base}, nil
	}
	switch base.ContextMode {
	case "":
		base.ContextMode = "whole"
	case "whole", "progressive":
	default:
		return nil, errPricesReply
	}
	base.InputMilli, base.OutputMilli = baseMilli, baseMilli
	base.CacheReadMilli, base.CacheCreationMilli = baseMilli, baseMilli
	rows := make([]Price, 1, len(tiers)+1)
	rows[0] = base
	for i, t := range tiers {
		// 阈值本身仍属上一档。阈值上限比 int64 最大值小，+1 不溢出。
		rows[i].MaxContextTokens = t.threshold
		row := base
		row.MinContextTokens = t.threshold + 1
		row.InputMilli, row.OutputMilli = t.input, t.output
		row.CacheReadMilli, row.CacheCreationMilli = t.read, t.creation
		rows = append(rows, row)
	}
	return rows, nil
}

// FormatTierPrice 显示该档的标称单价。每百万 Token 的原币种单价为
// micro × milli / 10^9，乘积可能超过 int64。分段结算仍由服务端按段长加权。
func FormatTierPrice(micro, milli int64) string {
	if milli == 0 || milli == baseMilli {
		return FormatPrice(micro)
	}
	return formatScaledTierPrice(micro, milli, 1)
}

// FormatUSDPriceInCNY is display-only. Apply the fixed 7:1 conversion to the exact
// micro × milli product, not to an already-rounded decimal or to an int64 amount.
func FormatUSDPriceInCNY(micro, milli int64) string {
	if milli == 0 {
		milli = baseMilli
	}
	return formatScaledTierPrice(micro, milli, cnyPerUSD)
}

func formatScaledTierPrice(micro, milli, scale int64) string {
	product := new(big.Int).Mul(big.NewInt(micro), big.NewInt(milli))
	product.Mul(product, big.NewInt(scale))
	s := fmt.Sprintf("%010d", product)
	point := len(s) - 9
	return s[:point] + "." + s[point:point+2] + strings.TrimRight(s[point+2:], "0")
}

// FormatMultiplier 将整数千分倍率显示为可直接阅读的倍数。
func FormatMultiplier(milli int64) string {
	if milli == 0 {
		milli = baseMilli
	}
	s := fmt.Sprintf("%d.%03d", milli/baseMilli, milli%baseMilli)
	return strings.TrimRight(strings.TrimRight(s, "0"), ".") + "×"
}
