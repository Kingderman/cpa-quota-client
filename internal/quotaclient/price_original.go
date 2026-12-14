package quotaclient

import "encoding/json"

// OriginalPrice 是服务端给出的四项折前基础单价，和现价共用原币种、微单位、阶梯。
type OriginalPrice struct {
	InputMicro, OutputMicro            int64
	CacheReadMicro, CacheCreationMicro int64
}

func readOriginalPrice(d *json.Decoder) (*OriginalPrice, error) {
	start, err := d.Token()
	if err != nil {
		return nil, errPricesReply
	}
	if start == nil {
		return nil, nil // 整个 original 为 null 与未提供相同。
	}
	if start != json.Delim('{') {
		return nil, errPricesReply
	}
	// 与现价相同，零必须显式提供；null 不会改写负数哨兵。
	p := &OriginalPrice{InputMicro: -1, OutputMicro: -1, CacheReadMicro: -1, CacheCreationMicro: -1}
	fields := map[string]*int64{
		"input_micro": &p.InputMicro, "output_micro": &p.OutputMicro,
		"cache_read_micro": &p.CacheReadMicro, "cache_creation_micro": &p.CacheCreationMicro,
	}
	for d.More() {
		k, err := d.Token()
		name, _ := k.(string)
		dst := fields[name]
		if err != nil || dst == nil || d.Decode(dst) != nil || *dst < 0 {
			return nil, errPricesReply
		}
		delete(fields, name)
	}
	if len(fields) != 0 || !expectPriceToken(d, json.Delim('}')) {
		return nil, errPricesReply
	}
	return p, nil
}

// PriceKind 区分四类报价。不同类别的现价可能相等（例如全免），原价不一定相同。
type PriceKind uint8

const (
	PriceInput PriceKind = iota
	PriceOutput
	PriceCacheRead
	PriceCacheCreation
)

// DisplayPrices 用同一档位和币种展示服务端原价及现价。没有真实降价时不展示划线价。
// 原价和折扣是独立的可选字段，不能从折扣推算任何价格。
func (p Price) DisplayPrices(kind PriceKind, cny bool) (original, current string) {
	var base OriginalPrice
	if p.Original != nil {
		base = *p.Original
	}
	var before, now, milli int64
	switch kind {
	case PriceInput:
		before, now, milli = base.InputMicro, p.InputMicro, p.InputMilli
	case PriceOutput:
		before, now, milli = base.OutputMicro, p.OutputMicro, p.OutputMilli
	case PriceCacheRead:
		before, now, milli = base.CacheReadMicro, p.CacheReadMicro, p.CacheReadMilli
	case PriceCacheCreation:
		before, now, milli = base.CacheCreationMicro, p.CacheCreationMicro, p.CacheCreationMilli
	default:
		return "", ""
	}
	format := FormatTierPrice
	if cny && p.Currency == "USD" {
		format = FormatUSDPriceInCNY
	}
	if before > now {
		original = format(before, milli)
	}
	return original, format(now, milli)
}
