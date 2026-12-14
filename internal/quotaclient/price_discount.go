package quotaclient

import (
	"encoding/json"
	"fmt"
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
