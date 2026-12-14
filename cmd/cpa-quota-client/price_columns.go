package main

import "github.com/Kingderman/cpa-quota-client/internal/quotaclient"

var priceHead = [...]string{"模型 / 计价", "当前折扣", "上下文长度 (Token)", "费用倍率", "输出价格"}
var priceCells = [...]rect{
	// 星标、模型和折扣位置不变。最后一列止于 x=774，给 x=781 的详情箭头留白。
	{118, 0, 126, 0}, {250, 0, 120, 0}, {370, 0, 140, 0}, {510, 0, 130, 0}, {640, 0, 134, 0},
}

type tierLabel struct {
	bounds rect
	text   string
	size   int
}

type tierLabels struct {
	context, upper, ratio, output, currency tierLabel
}

// 三列共享同一行的原生点击区域。只根据该档报价排版，不能因数值相同而合并。
// 按实际字体测量；极长区间拆上下界，长金额先把币种换行，再缩小数字，绝不舍入。
func (c catalog) tierLabels(p quotaclient.Price, row rect, rmb bool, width func(string, int, bool) int) tierLabels {
	cell := func(i int) rect { return rect{priceCells[i].x, row.y, priceCells[i].w, row.h} }
	fit := func(b rect, text string, size int) tierLabel {
		for (size < -1 || size > 1) && width(text, size, true) > b.w-4 {
			if size < 0 {
				size++
			} else {
				size--
			}
		}
		return tierLabel{b, text, size}
	}
	var labels tierLabels
	b, interval := cell(2), contextRange(p)
	switch {
	case p.ContextMode == "":
		labels.context = tierLabel{b, interval, 13}
	case p.MinContextTokens > 0 && p.MaxContextTokens > 0 && width(interval, 13, true) > b.w-4:
		labels.context = fit(rect{b.x, b.y + 2, b.w, 20}, "≥ "+exactTokens(p.MinContextTokens), 11)
		labels.upper = fit(rect{b.x, b.y + 22, b.w, 21}, "≤ "+exactTokens(p.MaxContextTokens), 11)
	default:
		labels.context = fit(b, interval, 13)
	}
	labels.ratio = fit(cell(3), c.ratioText(p), -15)
	b = cell(4)
	amount, unit := outputPriceText(p, rmb), displayPriceCurrency(p, rmb)
	w, u := width(amount, -14, true)+4, width(unit, 12, true)+4
	if w+u+2 <= b.w-4 {
		x := b.x + (b.w-w-u-2)/2
		labels.output = tierLabel{rect{x, b.y, w, b.h}, amount, -14}
		labels.currency = tierLabel{rect{x + w + 2, b.y, u, b.h}, unit, 12}
	} else {
		labels.output = fit(rect{b.x, b.y + 3, b.w, 21}, amount, -14)
		labels.currency = tierLabel{rect{b.x, b.y + 24, b.w, 18}, unit, 11}
	}
	return labels
}
