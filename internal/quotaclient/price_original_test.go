package quotaclient

import (
	"strings"
	"testing"
)

const (
	wireOriginal = `{"input_micro":100000,"output_micro":500000,"cache_read_micro":10000,"cache_creation_micro":125000}`
	wireCurrent  = `{"model":"exact","currency":"USD","input_micro":10000,"output_micro":50000,"cache_read_micro":1000,"cache_creation_micro":12500}`
	wireZero     = `{"input_micro":0,"output_micro":0,"cache_read_micro":0,"cache_creation_micro":0}`
)

func decodeOriginalFixture(t *testing.T, item string) []Price {
	t.Helper()
	rows, err := decodePrices([]byte(`{"items":[`+item+`]}`), testKey)
	if err != nil || len(rows) == 0 {
		t.Fatalf("原价响应解码失败：%v", err)
	}
	return rows
}

func TestPriceOriginalFromServer(t *testing.T) {
	// 同一份现价在微单位取整前可能对应多个金额，必须逐项使用服务端实际原价。
	item := `{"discount":{"model_bps":1000,"global_bps":10000},"original":` + wireOriginal + `,` + wireCurrent[1:]
	rows := decodeOriginalFixture(t, withTiers(item, "whole", tierTwo))
	if len(rows) != 2 || rows[0].DiscountLabel() != "1 折" {
		t.Fatal("基础档、后续档及折扣信息均应保留")
	}
	for _, tc := range []struct {
		kind                               PriceKind
		base, current, tierCNY, currentCNY string
	}{
		{PriceInput, "0.10", "0.01", "1.40", "0.14"},
		{PriceOutput, "0.50", "0.05", "4.375", "0.4375"},
		{PriceCacheRead, "0.01", "0.001", "0.105", "0.0105"},
		{PriceCacheCreation, "0.125", "0.0125", "1.53125", "0.153125"},
	} {
		if a, b := rows[0].DisplayPrices(tc.kind, false); a != tc.base || b != tc.current {
			t.Errorf("基础档第 %d 类：原价 %q 现价 %q", tc.kind, a, b)
		}
		if a, b := rows[1].DisplayPrices(tc.kind, true); a != tc.tierCNY || b != tc.currentCNY {
			t.Errorf("阶梯价与人民币汇率应各乘一次，第 %d 类：原价 %q 现价 %q", tc.kind, a, b)
		}
	}
}

func TestPriceOriginalFullyDiscountedAndFixedFree(t *testing.T) {
	free := `{"model":"free","currency":"USD",` + wireZero[1:]
	full := `{"discount":{"global_bps":10000,"model_bps":0},"original":` + wireOriginal + `,` + free[1:]
	fixed := `{"discount":{"global_bps":10000,"model_bps":10000},"original":` + wireZero + `,` + free[1:]
	p, q := decodeOriginalFixture(t, full)[0], decodeOriginalFixture(t, fixed)[0]
	for kind, want := range []string{"0.10", "0.50", "0.01", "0.125"} {
		if a, b := p.DisplayPrices(PriceKind(kind), false); a != want || b != "0.00" {
			t.Errorf("全免时第 %d 类的原价不能丢失或混用：%q / %q", kind, a, b)
		}
		if a, b := q.DisplayPrices(PriceKind(kind), false); a != "" || b != "0.00" {
			t.Errorf("固定免费项不应显示划线价：%q / %q", a, b)
		}
	}
}

func TestPriceOriginalIndependentOfDiscount(t *testing.T) {
	for _, legacy := range []string{priceWithDiscount, `{"original":null,` + priceWithDiscount[1:]} {
		p := decodeOriginalFixture(t, legacy)[0]
		if a, b := p.DisplayPrices(PriceOutput, false); p.Original != nil || a != "" || b != "0.720001" {
			t.Fatalf("没有原价即使能唯一反推也只显示现价：%q / %q", a, b)
		}
	}
	// 两种请求头相互独立。即使没有折扣标签，原价也能按类别单独展示。
	item := `{"original":{"input_micro":10000,"output_micro":49999,"cache_read_micro":9223372036854775807,"cache_creation_micro":12501},` + wireCurrent[1:]
	p := decodeOriginalFixture(t, strings.Replace(item, "USD", "CNY", 1))[0]
	for _, tc := range []struct {
		kind              PriceKind
		original, current string
	}{
		{PriceInput, "", "0.01"},  // 相等。
		{PriceOutput, "", "0.05"}, // 原价更低。
		{PriceCacheRead, "9223372036854.775807", "0.001"},
		{PriceCacheCreation, "0.012501", "0.0125"},
	} {
		if a, b := p.DisplayPrices(tc.kind, true); p.Discount != nil || a != tc.original || b != tc.current {
			t.Errorf("无折扣元数据或原币为人民币时第 %d 类价格错误：%q / %q", tc.kind, a, b)
		}
	}
}

func TestPriceOriginalStrictDecode(t *testing.T) {
	bad := []string{
		`false`, `[]`, `{}`, `"free"`, `0`,
		`null,"original":null`, `null,"original":` + wireOriginal, wireOriginal + `,"original":null`,
		`{"other":0,` + wireOriginal[1:], `{"input_micro":0,` + wireOriginal[1:],
		strings.Replace(wireOriginal, "input_micro", "INPUT_MICRO", 1),
		strings.Replace(wireOriginal, `"output_micro":500000,`, "", 1),
		strings.Replace(wireOriginal, `"cache_read_micro":10000`, `"cache_read_micro":null`, 1),
	}
	for _, value := range []string{"-1", "null", "0.1", "1e3", "true", `"5000"`, "[]", "{}", "9223372036854775808"} {
		bad = append(bad, strings.Replace(wireOriginal, "125000", value, 1))
	}
	for i, invalid := range bad {
		item := `{"original":` + invalid + `,` + wireCurrent[1:]
		if rows, err := decodePrices([]byte(`{"items":[`+samplePrice+`,`+item+`]}`), testKey); rows != nil || err != errPricesReply {
			t.Errorf("错误原价 %d 应导致整表拒绝", i)
		}
	}
}
