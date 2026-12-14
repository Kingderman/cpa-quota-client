package main

import (
	"math"
	"slices"
	"testing"

	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
)

func checkCatalogOrdering(t *testing.T, rows []quotaclient.Price, mode catalogOrder, favorites map[string]bool, want ...int) {
	t.Helper()
	before := slices.Clone(rows)
	got := orderedCatalog(rows, mode, favorites)
	if !slices.Equal(before, rows) {
		t.Fatalf("%q 改写了同步数据", mode)
	}
	if len(got) != len(want) {
		t.Fatalf("%q 得到 %d 行，预期 %d 行", mode, len(got), len(want))
	}
	for i, idx := range want {
		if got[i] != rows[idx] {
			t.Fatalf("%q 第 %d 行得到 %+v，预期 %+v", mode, i, got[i], rows[idx])
		}
	}
}

func TestOrderedCatalogNumericVersionsAndFamilies(t *testing.T) {
	var rows []quotaclient.Price
	for _, name := range []string{
		"legacy", "gpt-6.2-astra", "gpt-6.3-luna", "gpt-6.3-astral", "gpt-6.3-terra", // 0–4
		"legacy-2026-12-01", "gpt-6.3-SOL-max", "openai/GPT-6.03.0-ASTRA", "6.1-sol", // 5–8
		"gpt-6.3-astra-2026-11-01", "gpt-6.10-luna", "gpt-6.3", "gpt-6.3.1-luna", // 9–12
		"model-v7", "legacy-20261201-astra", "gpt-6.999999999999999999999-luna", // 13–15
	} {
		rows = append(rows, quotaclient.Price{Model: name, Currency: "USD"})
	}
	// 数字优先；同版本、同系列（含未知系列）稳定。日期不是版本，astral 不是 astra。
	for _, mode := range []catalogOrder{orderNewest, "", "unsupported"} {
		checkCatalogOrdering(t, rows, mode, nil, 13, 15, 10, 12, 7, 9, 6, 4, 2, 3, 11, 1, 8, 0, 5, 14)
	}
}

func TestOrderedCatalogPriceUsesOnlyEffectiveBaseInput(t *testing.T) {
	rows := []quotaclient.Price{
		{Model: "Mixed", Currency: "USD", InputMicro: 2, MaxContextTokens: 30, ContextMode: "whole"},
		{Model: "Mixed", Currency: "USD", MinContextTokens: 31, ContextMode: "whole", InputMilli: 50},
		{Model: "First", Currency: "CNY", InputMicro: 7, OutputMicro: 999, CacheReadMicro: 999},
		{Model: "Free", Currency: "USD", InputMicro: 0, OutputMicro: 9999},
		{Model: "Mixed", Currency: "CNY", InputMicro: 5},
		{Model: "Second", Currency: "USD", InputMicro: 1, Discount: &quotaclient.PriceDiscount{GlobalBPS: 3000, ModelBPS: 10000}},
		{Model: "Missing", Currency: "USD", MinContextTokens: 1},
		{Model: "Max", Currency: "USD", InputMicro: math.MaxInt64},
		{Model: "NearMax", Currency: "USD", InputMicro: math.MaxInt64 - 1},
		{Model: "MaxCNY", Currency: "CNY", InputMicro: math.MaxInt64},
	}
	// Mixed 的排序键为 min(2×7, 5) = 5。First 与 Second 同价，降序也不交换。
	checkCatalogOrdering(t, rows, orderPriceAsc, nil, 3, 0, 1, 4, 2, 5, 9, 8, 7, 6)
	checkCatalogOrdering(t, rows, orderPriceDesc, nil, 7, 8, 9, 2, 5, 0, 1, 4, 3, 6)
	checkCatalogOrdering(t, rows, orderPriceDesc, map[string]bool{"mixed": true}, 0, 1, 4, 7, 8, 9, 2, 5, 3, 6)
}

func TestOrderedCatalogFavoritesBeforePagination(t *testing.T) {
	rows := []quotaclient.Price{
		{Model: "gpt-6.3-luna", Currency: "CNY", InputMicro: 10},
		{Model: "gpt-6.2-astra", Currency: "CNY", InputMicro: 1},
		{Model: "gpt-6.2-sol-mini", Currency: "CNY", InputMicro: 2},
		{Model: "gpt-6.1-astra-20261201", Currency: "CNY", InputMicro: 3},
		{Model: "legacy", Currency: "CNY", InputMicro: 4},
		{Model: "GPT-6.1-ASTRA", Currency: "CNY", InputMicro: 5},
		{Model: "gpt-6.2-sol", Currency: "CNY", InputMicro: 6},
		{Model: "gpt-6.1-astra", Currency: "USD", InputMicro: 1},
		{Model: "sTANDARD", Currency: "USD", InputMicro: 0},
	}
	pins := map[string]bool{"gpt-6.1-astra": true, "gpt-6.2-sol": true, "standard": true}
	// 收藏用完整名称忽略大小写，不匹配前缀；显示组仍区分原拼写。standard 永不可见。
	checkCatalogOrdering(t, rows, orderNewest, pins, 6, 5, 7, 0, 1, 2, 3, 4)
	checkCatalogOrdering(t, rows, orderPriceAsc, pins, 5, 6, 7, 1, 2, 3, 4, 0)
	checkCatalogOrdering(t, rows, orderPriceDesc, pins, 7, 6, 5, 0, 4, 3, 2, 1)
	delete(pins, "gpt-6.2-sol")
	checkCatalogOrdering(t, rows, orderNewest, pins, 5, 7, 0, 1, 2, 6, 3, 4)
	checkCatalogOrdering(t, rows[8:], orderNewest, pins)
	checkCatalogOrdering(t, nil, orderPriceAsc, pins)
}
