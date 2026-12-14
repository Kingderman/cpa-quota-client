package main

import (
	"math"
	"strings"
	"testing"

	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
)

const tierCatalogJSON = `{"items":[
{"model":"example-mini","currency":"USD","input_micro":400000,"output_micro":1600000,"cache_read_micro":40000,"cache_creation_micro":0,"discount":{"global_bps":8000,"model_bps":9000},"original":{"input_micro":555555,"output_micro":2222222,"cache_read_micro":55555,"cache_creation_micro":0}},
{"model":"sTANDARD","currency":"USD","input_micro":800000,"output_micro":4000000,"cache_read_micro":80000,"cache_creation_micro":0,"discount":{"global_bps":8000,"model_bps":10000},"context_mode":"whole","context_tiers":[
{"threshold":128000,"input_milli":2000,"output_milli":1250,"cache_read_milli":1000,"cache_creation_milli":1000}]},
{"model":"example-large","currency":"USD","input_micro":5000000,"output_micro":12000000,"cache_read_micro":200000,"cache_creation_micro":2500000,"context_mode":"progressive","context_tiers":[
{"threshold":200000,"input_milli":1500,"output_milli":1250,"cache_read_milli":1500,"cache_creation_milli":1000},
{"threshold":500000,"input_milli":2000,"output_milli":1500,"cache_read_milli":1800,"cache_creation_milli":1200}]},
{"model":"example-max","currency":"CNY","input_micro":18000000,"output_micro":76000000,"cache_read_micro":1400000,"cache_creation_micro":6000000,"context_mode":"whole","context_tiers":[
{"threshold":128000,"input_milli":1200,"output_milli":1250,"cache_read_milli":1250,"cache_creation_milli":1000},
{"threshold":256000,"input_milli":1500,"output_milli":1250,"cache_read_milli":1500,"cache_creation_milli":1750}]}
]}`

// 在隔离原生窗口中从模拟的同步响应进入详情，覆盖筛选、跨页和最后一档。
func exerciseTierPrices(t *testing.T) {
	t.Helper()
	click := func(id int) { sendMessage.Call(app.handles[id], 0xf5, 0, 0) }
	check := func(id int, fields ...string) {
		t.Helper()
		text := readText(app.handles[id], 1024)
		for _, field := range fields {
			if !strings.Contains(text, field) {
				t.Fatalf("控件 %d 缺少 %q，实际为 %q", id, field, text)
			}
		}
	}
	if app.catalog.pages() != 2 || len(app.catalog.items) != 7 {
		t.Fatal("多档报价的行数或分页错误")
	}
	check(idPriceRow, "统一计价", "全部长度", "7.2 折", "费用倍率 x0.5（按本档折后输入价）", "输出价格 1.60 USD / 百万 Token")
	check(idPriceRow+1, "分段计价", "≤ 200,000", "费用倍率 x6.25", "输出价格 12.00 USD / 百万 Token")
	check(idPriceRow+2, "200,001 – 500,000", "未提供", "费用倍率 x9.38", "输出价格 15.00 USD / 百万 Token")
	if app.shown(idPriceCurrency) || strings.Contains(readText(app.handles[idPriceRow], 512), "0.40") ||
		strings.Contains(readText(app.handles[idPriceRow+2], 512), "×") {
		t.Fatal("一级列表不应挤入换算按钮、输入价或详情中的原始阶梯倍数")
	}
	check(idPriceRow+3, "≥ 500,001", "费用倍率 x12.5", "输出价格 18.00 USD / 百万 Token")
	check(idPriceRow+4, "整笔计价", "≤ 128,000", "费用倍率 x3.21", "输出价格 76.00 CNY / 百万 Token")
	check(idPriceRow+5, "128,001 – 256,000", "费用倍率 x3.86", "输出价格 95.00 CNY / 百万 Token")
	setText(app.handles[idFilter], "standard")
	if app.catalog.pages() != 0 || app.shown(idPriceRow) || readText(app.handles[idPriceRow], 512) != "" {
		t.Fatal("基准模型的任何档位都不能通过搜索进入列表")
	}
	setText(app.handles[idFilter], "LARGE")
	if len(app.catalog.visible) != 3 {
		t.Fatal("模型过滤应完整保留所有档位")
	}
	check(idPriceRow+1, "费用倍率 x9.38", "输出价格 15.00 USD / 百万 Token")
	click(idPriceRow + 1)
	if !app.shown(idPriceInfo) || app.shown(idSync) || app.shown(idFilter) {
		t.Fatal("未显示独立的价格详情")
	}
	check(idPriceInfo, "example-large", "分段计价", "200,001 – 500,000", "基础价 5.00", "倍率 1.5×", "本档单价 7.50", "加权")
	click(idTierPrev)
	check(idPriceInfo, "≤ 200,000", "本档单价 5.00")
	if app.enabled(idTierPrev) {
		t.Fatal("首档不应可继续向前翻")
	}
	click(idPriceBack)
	if app.catalog.detail != 0 || len(app.catalog.visible) != 3 || readText(app.handles[idFilter], 32) != "LARGE" || readText(app.handles[idPriceInfo], 512) != "" {
		t.Fatal("详情返回未保留过滤结果或未清除详情读数")
	}
	setText(app.handles[idFilter], "")
	click(idPriceRow + 5)
	click(idTierNext)
	check(idPriceInfo, "整笔计价", "≥ 256,001", "本档单价 27.00", "10.50")
	if app.enabled(idTierNext) {
		t.Fatal("末档不应继续翻页")
	}
	app.command(2, 0)
	if app.catalog.index != 1 || !app.shown(idPriceRow) {
		t.Fatal("跨页翻档后应定位到末档所在页")
	}
	check(idPriceRow, "≥ 256,001", "费用倍率 x4.82", "输出价格 95.00 CNY / 百万 Token")
	click(idPrev)
	click(idPriceRow)
	check(idPriceInfo, "统一计价", "7.2 折", "本档原价 0.555555，现价 0.40", "本档原价 2.222222，现价 1.60")
	if app.shown(idTierNext) || app.shown(idTierPrev) {
		t.Fatal("统一计价不应显示切换档位按钮")
	}
	click(idPrices)

	// 换算只影响显示，保留筛选、当前档位、翻档范围和同步原值。
	original := append([]quotaclient.Price(nil), app.catalog.items...)
	setText(app.handles[idFilter], "large")
	click(idPriceRow + 1)
	check(idPriceCurrency, "切换人民币")
	click(idPriceCurrency)
	check(idPriceCurrency, "显示原币种")
	check(idPriceInfo, "CNY", "固定汇率 ×7", "基础价 35.00", "倍率 1.5×", "本档单价 52.50")
	click(idPriceBack)
	check(idPriceRow, "费用倍率 x6.25", "输出价格 84.00 CNY* / 百万 Token")
	check(idPriceRow+1, "费用倍率 x9.38", "输出价格 105.00 CNY* / 百万 Token", "固定汇率 1 USD = 7 CNY")
	check(idPriceRow+2, "费用倍率 x12.5", "输出价格 126.00 CNY* / 百万 Token")
	click(idPriceRow + 1)
	check(idPriceInfo, "200,001 – 500,000", "本档单价 52.50")
	click(idPriceCurrency)
	check(idPriceInfo, "USD", "200,001 – 500,000", "本档单价 7.50")
	click(idTierNext)
	check(idPriceInfo, "≥ 500,001", "本档单价 10.00")
	click(idPriceBack)
	check(idPriceRow+1, "费用倍率 x9.38", "输出价格 15.00 USD / 百万 Token")
	if readText(app.handles[idFilter], 32) != "large" || len(app.catalog.visible) != 3 {
		t.Fatal("换算不应清除筛选")
	}
	setText(app.handles[idFilter], "")
	click(idPriceRow + 4)
	click(idPriceCurrency)
	check(idPriceInfo, "CNY", "本档单价 18.00")
	if cny := readText(app.handles[idPriceInfo], 1024); strings.Contains(cny, "固定汇率") {
		t.Fatal("不应对原始人民币报价再次换算")
	}
	click(idPriceBack)
	check(idPriceRow+4, "费用倍率 x3.21", "输出价格 76.00 CNY / 百万 Token")
	check(idPriceRow+5, "费用倍率 x3.86", "输出价格 95.00 CNY / 百万 Token")
	click(idPriceRow + 4)
	click(idPriceCurrency)
	click(idPriceBack)
	for i, got := range app.catalog.items {
		if got != original[i] {
			t.Fatal("换算不应改写原始报价")
		}
	}
}

func (a *desktop) previewPriceTiers(t *testing.T, dir string) {
	prices := []quotaclient.Price{
		{Model: "example-mini", Currency: "USD", InputMicro: 400000, OutputMicro: 1600000, CacheReadMicro: 40000},
	}
	for i, model := range []string{"example-large", "example-max"} {
		p := quotaclient.Price{Model: model, Currency: "USD", InputMicro: 5000000, OutputMicro: 12000000, CacheReadMicro: 200000, CacheCreationMicro: 2500000, ContextMode: "progressive"}
		t1, t2 := int64(200000), int64(500000)
		if i == 1 {
			p.Currency, p.ContextMode = "CNY", "whole"
			p.InputMicro, p.OutputMicro, p.CacheReadMicro, p.CacheCreationMicro = 18000000, 76000000, 1400000, 6000000
			t1, t2 = 128000, 256000
		}
		p.MaxContextTokens = t1
		p.InputMilli, p.OutputMilli, p.CacheReadMilli, p.CacheCreationMilli = 1000, 1000, 1000, 1000
		prices = append(prices, p)
		p.MinContextTokens, p.MaxContextTokens = t1+1, t2
		p.InputMilli, p.OutputMilli, p.CacheReadMilli, p.CacheCreationMilli = 1500, 1250, 1500, 1000
		if i == 1 {
			p.InputMilli, p.CacheReadMilli = 1200, 1250
		}
		prices = append(prices, p)
		p.MinContextTokens, p.MaxContextTokens = t2+1, 0
		p.InputMilli, p.OutputMilli, p.CacheReadMilli, p.CacheCreationMilli = 2000, 1500, 1800, 1200
		if i == 1 {
			p.InputMilli, p.OutputMilli, p.CacheReadMilli, p.CacheCreationMilli = 1500, 1250, 1500, 1750
		}
		prices = append(prices, p)
	}
	a.catalog.items = prices
	a.catalog.filter("")
	a.preview(t, dir, "catalog-tiers")
	a.showRMB = true
	a.catalog.detail = 3
	a.preview(t, dir, "tier-details-rmb")
	a.showRMB = false
	for _, test := range []struct {
		detail int
		name   string
	}{{3, "tier-details"}, {7, "tier-whole"}, {1, "tier-uniform"}} {
		a.catalog.detail = test.detail
		a.preview(t, dir, test.name)
	}
	p := quotaclient.Price{Model: strings.Repeat("长", 128), Currency: "CNY", InputMicro: math.MaxInt64, OutputMicro: 1, CacheReadMicro: math.MaxInt64, CacheCreationMicro: 0, ContextMode: "progressive",
		MinContextTokens: 9007199254740990, MaxContextTokens: 9007199254740991, InputMilli: 999999, OutputMilli: 1, CacheReadMilli: 1_000_000, CacheCreationMilli: 1500}
	a.catalog.detail = 0
	a.catalog.items[0] = p
	a.catalog.filter("")
	a.preview(t, dir, "tier-extreme-list")
	a.catalog.detail = 1
	a.preview(t, dir, "tier-extreme")
	a.catalog.detail = 0
}
