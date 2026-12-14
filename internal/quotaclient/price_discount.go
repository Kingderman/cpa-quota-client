package quotaclient

import (
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"strings"
)

const (
	fullBPS       = 10_000
	discountScale = fullBPS * fullBPS
)

// PriceDiscount 的两个基点值均为应付比例，不是减免比例。同一模型的各档共用。
type PriceDiscount struct {
	GlobalBPS, ModelBPS int64
}

func readPriceDiscount(d *json.Decoder) (*PriceDiscount, error) {
	if !expectPriceToken(d, json.Delim('{')) {
		return nil, errPricesReply
	}
	// 0 为有效折扣，不能把 null 或缺字段解作 0。
	rate := &PriceDiscount{GlobalBPS: -1, ModelBPS: -1}
	fields := map[string]*int64{"global_bps": &rate.GlobalBPS, "model_bps": &rate.ModelBPS}
	for d.More() {
		k, err := d.Token()
		name, _ := k.(string)
		dst := fields[name]
		if err != nil || dst == nil || d.Decode(dst) != nil {
			return nil, errPricesReply
		}
		delete(fields, name)
	}
	if len(fields) != 0 || !expectPriceToken(d, json.Delim('}')) || rate.product() < 0 {
		return nil, errPricesReply
	}
	return rate, nil
}

func (d *PriceDiscount) product() int64 {
	if d == nil || min(d.GlobalBPS, d.ModelBPS) < 0 || max(d.GlobalBPS, d.ModelBPS) > fullBPS {
		return -1
	}
	return d.GlobalBPS * d.ModelBPS
}

// DiscountLabel 展示全局和模型折扣叠加后的折数，未知时留空。
func (p Price) DiscountLabel() string {
	paid := p.Discount.product()
	switch paid {
	case -1:
		return ""
	case 0, discountScale:
		if max(p.InputMicro, p.OutputMicro, p.CacheReadMicro, p.CacheCreationMicro) == 0 {
			return "免费"
		}
		if paid == 0 {
			return "" // 非零现价与全免矛盾，不宣称免费。
		}
		return "原价"
	}
	const unit = discountScale / 10
	s := fmt.Sprintf("%d.%07d", paid/unit, paid%unit)
	return strings.TrimRight(strings.TrimRight(s, "0"), ".") + " 折"
}

// DisplayPrices 返回同一档位和币种下的原价与现价。现价直接取自服务端，不再打折。
// 仅当原价有足够依据且确有降价时显示；近似值始终带 ≈。
func (p Price) DisplayPrices(micro, milli int64, cny bool) (original, current string) {
	format := FormatTierPrice
	if cny && p.Currency == "USD" {
		format = FormatUSDPriceInCNY
	}
	current = format(micro, milli)
	base, approximate := priceBeforeDiscount(micro, p.Discount.product())
	if base == 0 {
		return "", current
	}
	original = format(base, milli)
	if approximate {
		original = "≈" + original
	}
	return original, current
}

// 服务端只提供 c = ceil(原价 × paid / discountScale)。先按原币种微单位反推
// 原价区间 ((c-1) × scale / paid, c × scale / paid]，再应用阶梯倍率和展示汇率。
// 返回 0 表示不显示划线价，不能据此推断该项免费。
func priceBeforeDiscount(c, paid int64) (int64, bool) {
	if c <= 0 || paid <= 0 || paid >= discountScale {
		return 0, false
	}
	floor := func(n int64) *big.Int {
		x := new(big.Int).Mul(big.NewInt(n), big.NewInt(discountScale))
		return x.Quo(x, big.NewInt(paid))
	}
	lower := floor(c - 1)
	lower.Add(lower, big.NewInt(1))
	if !lower.IsInt64() || lower.Int64() <= c {
		return 0, false
	}
	lo, hi := lower.Int64(), int64(math.MaxInt64)
	if upper := floor(c); upper.IsInt64() {
		hi = upper.Int64()
	}
	// 区间过宽（超过下界的千分之一）时，不把不可靠的估计当作参考价。
	width := hi - lo
	if width < 0 || width > lo/1000 {
		return 0, false
	}
	return hi - width/2, width != 0 // 单一解精确；否则取中点，半微单位向上取整。
}
