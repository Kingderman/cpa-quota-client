package quotaclient

import (
	"math"
	"slices"
	"strings"
	"testing"
)

func TestIsStandard(t *testing.T) {
	for _, name := range []string{"standard", "STANDARD", "StaNDard"} {
		if !(Price{Model: name}).IsStandard() {
			t.Errorf("未识别基准 %q", name)
		}
	}
	for _, name := range []string{"", "standard-pro", "foo/standard", "standard-v2", "ſtandard"} {
		if (Price{Model: name}).IsStandard() {
			t.Errorf("不应隐藏 %q", name)
		}
	}
}

func TestPriceBenchmarkDiscountedTiers(t *testing.T) {
	// 基准有折扣和两档报价，始终只用折后基础价 720000。模型各档分别按 1、1.5、2 倍计。
	model := withTiers(strings.Replace(samplePrice, "1234567", "360000", 1), "whole", tierOne+","+tierTwo)
	ref := withTiers(priceWithDiscount, "progressive", tierTwo)
	raw, err := decodePrices([]byte(`{"items":[`+model+","+ref+`]}`), testKey)
	if err != nil || len(raw) != 5 {
		t.Fatalf("阶梯报价解码失败：%v, %v", raw, err)
	}
	want := map[int64]string{0: "x0.5", 200001: "x0.75", 500001: "x1"}
	for range 2 {
		before := slices.Clone(raw)
		b := NewPriceBenchmark(raw)
		for _, p := range raw {
			if p.IsStandard() {
				continue
			}
			if got := b.Label(p); got == "" || got != want[p.MinContextTokens] {
				t.Errorf("本档相对基准倍率错误：%+v 得到 %q", p, got)
			}
		}
		if !slices.Equal(raw, before) {
			t.Fatal("建立基准不应修改原报价")
		}
		slices.Reverse(raw)
	}
}

func TestPriceBenchmarkTierPrecision(t *testing.T) {
	for _, tc := range []struct {
		currency, refCurrency string
		input, milli, ref     int64
		want                  string
	}{
		// 先舍入 1/3、先把本档单价舍入到整数微单位或逐档累乘都会出错。
		{"USD", "USD", 1, 3014, 3, "x1"},
		{"USD", "USD", 1, 3015, 3, "x1.01"},
		{"CNY", "USD", 7, 5, 1, "x0.01"},
		{"USD", "CNY", 1, 5, 7, "x0.01"},
		{"USD", "CNY", math.MaxInt64, maxMultiplier, 1, "x64563604257983430649000"},
		{"CNY", "USD", math.MaxInt64, maxMultiplier, math.MaxInt64, "x142.86"},
		{"USD", "USD", 0, 1500, 1, "x0"},
		{"USD", "USD", 1, -1, 1, ""},
		{"USD", "USD", 1, maxMultiplier + 1, 1, ""},
	} {
		b := NewPriceBenchmark([]Price{{Model: "standard", Currency: tc.refCurrency, InputMicro: tc.ref}})
		p := Price{Model: "m", Currency: tc.currency, InputMicro: tc.input, InputMilli: tc.milli, OutputMilli: 2750}
		if got := b.Label(p); got != tc.want {
			t.Errorf("%+v 得到 %q", tc, got)
		}
	}
}

func TestPriceBenchmarkPrecision(t *testing.T) {
	for _, tc := range []struct {
		input, standard int64
		want            string
	}{
		{0, 70, "x0"}, {1, 2, "x0.5"}, {7, 7, "x1"}, {30, 3, "x10"},
		{1, 201, "x0"}, {1, 200, "x0.01"}, {1, 3, "x0.33"}, {2, 3, "x0.67"},
		{247, 200, "x1.24"}, {399, 200, "x2"},
		// 相邻的两个整数转成 float64 就没有区别，但恰好在 1.005 的两侧。
		{9_044_999_999_999_999_999, 9_000_000_000_000_000_000, "x1"},
		{9_045_000_000_000_000_000, 9_000_000_000_000_000_000, "x1.01"},
		{math.MaxInt64, 1, "x9223372036854775807"},
	} {
		b := NewPriceBenchmark([]Price{{Model: "standard", Currency: "USD", InputMicro: tc.standard}})
		if got := b.Label(Price{Model: "m", Currency: "USD", InputMicro: tc.input}); got != tc.want {
			t.Errorf("%d / %d = %q，期望 %q", tc.input, tc.standard, got, tc.want)
		}
	}
}

func TestPriceBenchmarkCurrency(t *testing.T) {
	usd := Price{Model: "STANDARD", Currency: "USD", InputMicro: 2}
	cny := Price{Model: "standard", Currency: "CNY", InputMicro: 4}
	for _, tc := range []struct {
		refs     []Price
		currency string
		input    int64
		want     string
	}{
		{[]Price{usd, cny}, "USD", 1, "x0.5"},
		{[]Price{usd, cny}, "CNY", 1, "x0.25"},
		{[]Price{usd}, "CNY", 7, "x0.5"},
		{[]Price{cny}, "USD", 1, "x1.75"},
		{[]Price{{Model: "standard", Currency: "CNY", InputMicro: 1}}, "USD", math.MaxInt64, "x64563604257983430649"},
		{[]Price{{Model: "standard", Currency: "USD", InputMicro: math.MaxInt64}}, "CNY", math.MaxInt64, "x0.14"},
	} {
		b := NewPriceBenchmark(tc.refs)
		if got := b.Label(Price{Model: "m", Currency: tc.currency, InputMicro: tc.input}); got != tc.want {
			t.Errorf("%+v 得到 %q", tc, got)
		}
	}
}

func TestPriceBenchmarkUnavailable(t *testing.T) {
	usd := Price{Model: "standard", Currency: "USD", InputMicro: 1}
	cny := Price{Model: "standard", Currency: "CNY", InputMicro: 7}
	model := Price{Model: "standard-pro", Currency: "USD", InputMicro: 2}
	for _, raw := range [][]Price{
		nil, {model}, {{Model: "standard", Currency: "EUR", InputMicro: 1}},
		{cny, {Model: "standard", Currency: "USD", InputMicro: 0}},
		{cny, {Model: "standard", Currency: "USD", InputMicro: -1}},
		{cny, {Model: "standard", Currency: "USD", InputMicro: 2, MinContextTokens: 101}},
		{cny, usd, {Model: "STANDARD", Currency: "USD", InputMicro: 2}},
		{{Model: "standard", Currency: "CNY", InputMicro: 0}},
	} {
		if got := NewPriceBenchmark(raw).Label(model); got != "" {
			t.Errorf("基准缺失或无效时不应显示 %q：%+v", got, raw)
		}
	}
	b := NewPriceBenchmark([]Price{usd})
	if (PriceBenchmark{}).Label(model) != "" || b.Label(Price{Currency: "USD", InputMicro: -1}) != "" ||
		b.Label(Price{Currency: "EUR", InputMicro: 1}) != "" {
		t.Error("空基准、非法现价或未知币种不应产生倍率")
	}
}
