package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
)

func TestPriceCatalogReferenceIsNeverAnOffer(t *testing.T) {
	base := quotaclient.Price{Model: "Standard", Currency: "USD", InputMicro: 2_000_000}
	other := quotaclient.Price{Model: "standard-plus", Currency: "USD", InputMicro: 1_000_000}
	raw := []quotaclient.Price{base, other}
	for range priceRows - 1 {
		raw = append(raw, quotaclient.Price{Model: "another", Currency: "CNY", InputMicro: 14_000_000})
	}
	c := newCatalog(raw, time.Now())
	c.filter("")
	if raw[0] != base || len(c.items) != priceRows || c.pages() != 1 || c.ratioText(c.visible[1]) != "x1" {
		t.Fatal("基准档不能改动原始报价或挤占分页")
	}
	c.filter("Standard")
	c.detail = 1
	if p, ok := c.selectedPrice(); !ok || p != other || len(c.visible) != 1 || !strings.Contains(c.priceSummary(p, false), "费用倍率 x0.5") {
		t.Fatal("搜索应保留可点击的近似名称及其相对倍率")
	}
	c = newCatalog(raw[:1], time.Now())
	c.filter("")
	if len(c.items) != 0 || c.pages() != 0 {
		t.Fatal("仅收到基准时应显示空列表")
	}
	raw[0].InputMicro = 0
	c = newCatalog(raw, time.Now())
	c.filter("plus")
	if p, ok := c.at(0); !ok || p != other || c.ratioText(p) != "—" {
		t.Fatal("基准价为零时应保留报价但不显示虚假倍率")
	}
}

func TestCatalogTierRatioAndOutputPrice(t *testing.T) {
	base := quotaclient.Price{
		Model: "Large", Currency: "USD", ContextMode: "progressive", MaxContextTokens: 200000,
		InputMicro: 5_000_000, OutputMicro: 12_000_000, InputMilli: 1000, OutputMilli: 1000,
		Original: &quotaclient.OriginalPrice{InputMicro: 10_000_000, OutputMicro: 24_000_000},
		Discount: &quotaclient.PriceDiscount{GlobalBPS: 10000, ModelBPS: 5000},
	}
	mid, high := base, base
	mid.MinContextTokens, mid.MaxContextTokens, mid.InputMilli, mid.OutputMilli = 200001, 500000, 1500, 1250
	high.MinContextTokens, high.MaxContextTokens, high.InputMilli, high.OutputMilli = 500001, 0, 2000, 1250
	standard := quotaclient.Price{Model: "standard", Currency: "USD", InputMicro: 800000}
	cheap := quotaclient.Price{Model: "mini", Currency: "USD", InputMicro: 1}
	c := newCatalog([]quotaclient.Price{cheap, standard, base, mid, high}, time.Time{})
	prefs := catalogPreferences{Sort: orderPriceAsc, Favorites: map[string]bool{"large": true}}
	c.filterOrdered("", prefs)
	if !slices.Equal(c.visible, []quotaclient.Price{base, mid, high, cheap}) {
		t.Fatal("收藏模型的所有档位应整组置顶，基准不应出现")
	}
	for i, tc := range []struct{ ratio, usd, cny string }{
		{"x6.25", "12.00", "84.00"}, {"x9.38", "15.00", "105.00"}, {"x12.5", "15.00", "105.00"},
	} {
		p, _ := c.at(i)
		for _, rmb := range []bool{false, true} {
			price, currency := tc.usd, "USD"
			if rmb {
				price, currency = tc.cny, "CNY*"
			}
			summary := c.priceSummary(p, rmb)
			if !strings.Contains(summary, "上下文长度 "+contextRange(p)+"，费用倍率 "+tc.ratio+"（按本档折后输入价）") ||
				!strings.Contains(summary, "输出价格 "+price+" "+currency+" / 百万 Token") ||
				strings.Contains(summary, "固定汇率 1 USD = 7 CNY") != rmb || priceItems(p, rmb)[1].unit != price {
				t.Errorf("第 %d 行摘要、详情或币种错误：%s", i+1, summary)
			}
		}
	}
	// 排序仍按基础输入价，取消收藏也不能改变档位或报价。
	prefs.toggleFavorite("Large")
	c.filterOrdered("", prefs)
	if !slices.Equal(c.visible, []quotaclient.Price{cheap, base, mid, high}) {
		t.Fatal("展示倍率和换算不应改变原报价或排序")
	}
}

func TestCatalogOutputWithoutBenchmark(t *testing.T) {
	p := quotaclient.Price{Model: "m", Currency: "CNY", ContextMode: "whole", OutputMicro: 1, OutputMilli: 1}
	c := newCatalog([]quotaclient.Price{p}, time.Time{})
	for _, rmb := range []bool{false, true} {
		if summary := c.priceSummary(p, rmb); !strings.Contains(summary, "费用倍率 —") ||
			!strings.Contains(summary, "输出价格 0.000000001 CNY / 百万 Token") || strings.Contains(summary, "固定汇率") {
			t.Errorf("缺少基准时应保留精确输出报价，人民币不重复换算：%s", summary)
		}
	}
}

func TestPriceModelGroups(t *testing.T) {
	rows := []quotaclient.Price{
		{Model: "Aurora", Currency: "USD", ContextMode: "progressive", MaxContextTokens: 20, InputMicro: 1},
		{Model: "Aurora", Currency: "USD", ContextMode: "progressive", MinContextTokens: 21, InputMicro: 2},
		{Model: "aurora", Currency: "CNY", InputMicro: 3},
		{Model: "other", Currency: "USD", InputMicro: 4},
		{Model: "Aurora", Currency: "CNY", ContextMode: "whole", MaxContextTokens: 50, InputMicro: 5},
		{Model: "Aurora", Currency: "CNY", ContextMode: "whole", MinContextTokens: 51, InputMicro: 6},
	}
	c := catalog{items: slices.Clone(rows)}
	c.filter("")
	if !slices.Equal(c.items, rows) || !slices.Equal(c.visible, []quotaclient.Price{rows[0], rows[1], rows[4], rows[5], rows[2], rows[3]}) {
		t.Fatal("显示分组不应更改源数据、丢失档位或打乱模型内的原始顺序")
	}
	for i := range 4 {
		if g := c.modelSpan(i); g != (modelSpan{first: 0, last: 3, mixedModes: true}) {
			t.Fatalf("混合计价行 %d: %+v", i, g)
		}
		c.detail = i + 1
		if c.canStep(-1) != (i%2 == 1) || c.canStep(1) != (i%2 == 0) {
			t.Fatalf("第 %d 档的翻档跨越原币或丢失", i+1)
		}
	}
	c.filter("AURORA")
	if g := c.modelSpan(4); g != (modelSpan{first: 4, last: 4}) || len(c.visible) != 5 || c.detail != 0 {
		t.Fatalf("搜索不区分大小写，但合并必须区分模型原名：%+v", g)
	}
	c.filter("empty")
	if g := c.modelSpan(0); g.first != -1 || len(c.visible) != 0 {
		t.Fatal("空搜索残留分组")
	}
}

func TestPriceModelSpanRestartsPerPage(t *testing.T) {
	c := catalog{items: []quotaclient.Price{{Model: "Solo", Currency: "USD"}}}
	for i := range priceRows + 1 {
		c.items = append(c.items, quotaclient.Price{Model: "Many", Currency: "USD", ContextMode: "whole", InputMicro: int64(i + 1)})
	}
	c.filter("")
	if g := c.modelSpan(priceRows - 1); g != (modelSpan{first: 1, last: priceRows - 1}) {
		t.Fatal(g)
	}
	c.index++
	if g := c.modelSpan(0); g != (modelSpan{first: 0, last: 1}) {
		t.Fatal(g)
	}
	c.filter("many")
	if g := c.modelSpan(0); g != (modelSpan{first: 0, last: priceRows - 1}) || c.index != 0 {
		t.Fatal(g)
	}
	c.index++
	if g := c.modelSpan(0); g != (modelSpan{first: 0, last: 0}) {
		t.Fatal(g)
	}
}
