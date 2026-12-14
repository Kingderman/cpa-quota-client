package main

import (
	"math"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
)

// 非 Windows 平台也能检查分列、跨行和极端数字，实际字体测量由 Win32 预览测试复用。
func TestTierLabelColumns(t *testing.T) {
	if priceHead != [...]string{"模型 / 计价", "当前折扣", "上下文长度 (Token)", "费用倍率", "输出价格"} ||
		priceCells[0].x+priceCells[0].w/2 != 181 || priceCells[1].x+priceCells[1].w/2 != 310 {
		t.Fatal("列顺序或模型、折扣位置有误")
	}
	for i, b := range priceCells {
		if i > 0 && priceCells[i-1].x+priceCells[i-1].w > b.x || b.x+b.w >= 781 {
			t.Fatalf("第 %d 列与邻列或详情箭头重叠", i)
		}
	}
	width := func(s string, size int, latin bool) int {
		return utf8.RuneCountInString(s) * max(size, -size) * 3 / 5
	}
	checkExtremeTierLabels(t, width)
	p := quotaclient.Price{Model: "multi", Currency: "USD", ContextMode: "whole", MaxContextTokens: 200000,
		InputMicro: 5000000, OutputMicro: 12000000, InputMilli: 1500, OutputMilli: 1250}
	q := p
	q.MinContextTokens, q.MaxContextTokens = 200001, 0
	c := newCatalog([]quotaclient.Price{p, q, {Model: "standard", Currency: "USD", InputMicro: 800000}}, time.Now())
	c.filter("")
	for i, quote := range c.visible {
		row := rect{89, 199 + 46*i, 725, 46}
		us := c.tierLabels(quote, row, false, width)
		cn := c.tierLabels(quote, row, true, width)
		if us.context.text != []string{"≤ 200,000", "≥ 200,001"}[i] || us.ratio.text != "x9.38" || us.output.text != "15.00" || us.currency.text != "USD" ||
			cn.context != us.context || cn.ratio != us.ratio || cn.output.text != "105.00" || cn.currency.text != "CNY*" {
			t.Fatalf("第 %d 档的倍率、币种或输出价错误：%+v → %+v", i, us, cn)
		}
		for _, labels := range []tierLabels{us, cn} {
			if labels.context.bounds.y != row.y || labels.ratio.bounds.y != row.y || labels.output.bounds.y != row.y ||
				labels.output.bounds.x+labels.output.bounds.w >= labels.currency.bounds.x {
				t.Fatalf("同价的第 %d 档须独立显示，金额和币种不能重叠：%+v", i, labels)
			}
		}
	}
}

func checkExtremeTierLabels(t *testing.T, width func(string, int, bool) int) {
	t.Helper()
	p := quotaclient.Price{Model: "max", Currency: "USD", ContextMode: "progressive",
		MinContextTokens: 9007199254740990, MaxContextTokens: 9007199254740991,
		InputMicro: math.MaxInt64, OutputMicro: math.MaxInt64, InputMilli: 999999, OutputMilli: 999999}
	c := newCatalog([]quotaclient.Price{p, {Model: "standard", Currency: "CNY", InputMicro: 1}}, time.Now())
	row := rect{89, 245, 725, 46}
	l := c.tierLabels(p, row, true, width)
	if l.context.text != "≥ 9,007,199,254,740,990" || l.upper.text != "≤ 9,007,199,254,740,991" ||
		l.ratio.text != "x64563539694379172665569.35" || l.output.text != "64563539694379172.665569351" || l.currency.text != "CNY*" {
		t.Fatalf("极值应保留完整上下界、倍率、价格和币种：%+v", l)
	}
	for i, label := range []tierLabel{l.context, l.upper, l.ratio, l.output, l.currency} {
		b, col := label.bounds, priceCells[[...]int{2, 2, 3, 4, 4}[i]]
		if b.x < col.x || b.x+b.w > col.x+col.w || b.y < row.y || b.y+b.h > row.y+row.h || width(label.text, label.size, true) > b.w-2 {
			t.Fatalf("极值在当前档位越界或会被省略：%+v", label)
		}
	}
	if l.context.bounds.y+l.context.bounds.h > l.upper.bounds.y || l.output.bounds.y+l.output.bounds.h > l.currency.bounds.y {
		t.Fatal("长区间的上下界、长金额和币种须分别换行，不得重叠")
	}
}
