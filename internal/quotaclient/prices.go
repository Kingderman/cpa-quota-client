package quotaclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"

	"github.com/Kingderman/cpa-quota-client/internal/money"
)

const (
	pricesPath     = "/v0/resource/plugins/cpa-usage-manager/prices"
	maxPricesReply = 1 << 20
	maxPrices      = 4096
)

var (
	// ErrPricesUnavailable 表示服务器尚未开通价目表。已开通但没有报价时，Fetch 返回空切片和 nil。
	ErrPricesUnavailable = errors.New("服务器尚未开通价目表接口")
	errPricesReply       = errors.New("服务器返回的价目表格式不正确或超出大小限制")
	priceModel           = regexp.MustCompile(`^[\pL\pN._/+:@()~ -]{1,128}$`)
	// 只在模型名或分段开头识别凭据前缀，避免把 task-fast 中的 sk- 当成密钥。
	priceCredential = regexp.MustCompile(`(?:^|[^\pL\pN])(?:sk-|cum-|bearer +|(?:authorization|x-api-key|api[_-]key) *:)`)
)

// Price 对应价目表的一行。四类基础单价均为每百万 Token 的原币种微单位，已含服务端折扣。
// 统一报价的 ContextMode 为空，区间、倍率取零值。阶梯报价包含基础档，
// 每档上下界都包含在内，MaxContextTokens 为零表示无上限。
type Price struct {
	Model, Currency                    string
	InputMicro, OutputMicro            int64
	CacheReadMicro, CacheCreationMicro int64
	Original                           *OriginalPrice // 服务端未返回原价时只展示现价。
	Discount                           *PriceDiscount // 旧版接口不提供折扣信息，不能当作无折扣。
	ContextMode                        string
	MinContextTokens, MaxContextTokens int64
	InputMilli, OutputMilli            int64
	CacheReadMilli, CacheCreationMilli int64
}

// FormatPrice 按原币种保留 2 至 6 位小数。仅复用整数微单位的格式化，不做汇率换算。
func FormatPrice(micro int64) string {
	s := money.Micro(micro).USDString()
	return s[:len(s)-4] + strings.TrimRight(s[len(s)-4:], "0")
}

// PriceProvider 在用户手动同步时提供当前 Key 的价目表。
type PriceProvider interface {
	Fetch(ctx context.Context, serverURL, apiKey string) ([]Price, error)
}

// HTTPPriceProvider 只访问额度服务器的固定资源路径。接口契约见 docs/client-prices.md。
type HTTPPriceProvider struct{}

func (HTTPPriceProvider) Fetch(ctx context.Context, serverURL, apiKey string) ([]Price, error) {
	resp, err := getResource(ctx, serverURL, apiKey, pricesPath)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotFound, http.StatusNotImplemented:
		return nil, ErrPricesUnavailable
	case http.StatusOK:
	default:
		return nil, fmt.Errorf("同步价目表失败（HTTP %d）", resp.StatusCode)
	}
	if resp.ContentLength > maxPricesReply {
		return nil, errPricesReply
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxPricesReply+1))
	if err != nil {
		return nil, safeNetworkError(err)
	}
	if len(data) > maxPricesReply {
		return nil, errPricesReply
	}
	return decodePrices(data, apiKey)
}

func expectPriceToken(d *json.Decoder, want json.Token) bool {
	got, err := d.Token()
	return err == nil && got == want
}

func decodePrices(data []byte, apiKey string) ([]Price, error) {
	d := json.NewDecoder(bytes.NewReader(data))
	if !expectPriceToken(d, json.Delim('{')) || !expectPriceToken(d, "items") || !expectPriceToken(d, json.Delim('[')) {
		return nil, errPricesReply
	}
	prices := make([]Price, 0)
	seen := make(map[[2]string]bool)
	key := strings.ToLower(apiKey)
	for d.More() {
		if len(prices) >= maxPrices {
			return nil, errPricesReply
		}
		rows, err := readPrice(d)
		if err != nil || len(rows) > maxPrices-len(prices) {
			return nil, errPricesReply
		}
		p := rows[0] // 同一模型的各档在一项内展开，唯一性按模型和币种检查一次。
		model := strings.ToLower(p.Model)
		id := [2]string{model, p.Currency}
		if seen[id] || priceCredential.MatchString(model) || issuedKeyInURL.MatchString(model) ||
			(key != "" && strings.Contains(model, key)) {
			return nil, errPricesReply
		}
		seen[id] = true
		prices = append(prices, rows...)
	}
	if !expectPriceToken(d, json.Delim(']')) || !expectPriceToken(d, json.Delim('}')) {
		return nil, errPricesReply
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, errPricesReply
	}
	return prices, nil
}

func readPrice(d *json.Decoder) ([]Price, error) {
	if !expectPriceToken(d, json.Delim('{')) {
		return nil, errPricesReply
	}
	// JSON null 不会改写 int64。用负数哨兵保留“缺价”语义，只有显式的 0 才代表免费。
	p := Price{InputMicro: -1, OutputMicro: -1, CacheReadMicro: -1, CacheCreationMicro: -1}
	var mode *string
	var tiers []priceTier
	var originalSeen bool
	fields := map[string]any{
		"model": &p.Model, "currency": &p.Currency,
		"input_micro": &p.InputMicro, "output_micro": &p.OutputMicro,
		"cache_read_micro": &p.CacheReadMicro, "cache_creation_micro": &p.CacheCreationMicro,
	}
	for d.More() {
		k, err := d.Token()
		name, _ := k.(string)
		if err != nil {
			return nil, errPricesReply
		}
		switch name {
		case "original":
			if originalSeen { // null 也算已出现，不能被同名字段覆盖。
				return nil, errPricesReply
			}
			originalSeen = true
			p.Original, err = readOriginalPrice(d)
			if err != nil {
				return nil, err
			}
		case "discount":
			if p.Discount != nil {
				return nil, errPricesReply
			}
			p.Discount, err = readPriceDiscount(d)
			if err != nil {
				return nil, err
			}
		case "context_mode":
			if mode != nil || d.Decode(&mode) != nil || mode == nil {
				return nil, errPricesReply
			}
			p.ContextMode = *mode
		case "context_tiers":
			if tiers != nil {
				return nil, errPricesReply
			}
			tiers, err = readPriceTiers(d)
			if err != nil {
				return nil, err
			}
		default:
			dst := fields[name]
			if dst == nil || d.Decode(dst) != nil {
				return nil, errPricesReply
			}
			delete(fields, name) // 同名字段不能覆盖前一个价格。
		}
	}
	if len(fields) != 0 || !expectPriceToken(d, json.Delim('}')) ||
		!priceModel.MatchString(p.Model) || strings.TrimSpace(p.Model) != p.Model ||
		(p.Currency != "USD" && p.Currency != "CNY") ||
		min(p.InputMicro, p.OutputMicro, p.CacheReadMicro, p.CacheCreationMicro) < 0 {
		return nil, errPricesReply
	}
	return expandPrice(p, tiers)
}
