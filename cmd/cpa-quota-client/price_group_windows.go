package main

import "github.com/Kingderman/cpa-quota-client/internal/quotaclient"

// 每行仍是一个独立的 Win32 按钮。共享格不依赖邻行重绘，而是把两行
// 文字分别交给所在行负责；偶数档时，标题在接缝上方，计价方式在下方。
func (c *canvas) drawModelCell(row int, b rect, p quotaclient.Price, g modelSpan) {
	nameRow, modeRow := (g.first+g.last)/2, (g.first+g.last+1)/2
	name := rect{priceCells[0].x, b.y + 2, priceCells[0].w, 23}
	modeY := b.y + 33
	if g.mixedModes {
		// 各币种的计价方式可能不同；仅合并模型名，逐行注明各自的规则。
		nameRow, modeRow = g.first, row
	} else if nameRow != modeRow {
		name.y, name.h = b.y+b.h/2, 20
		modeY = b.y + 12
	}
	if row == nameRow {
		c.text(name, p.Model, -14, ink, center)
	}
	if row == modeRow {
		// 圆点和计价文字作为一个整体与模型名居中对齐。
		tone, label := priceTone(p), priceMode(p)
		const prefix = 12 // 圆点直径 6，间距 6
		x := name.x + (name.w-prefix-c.widthOf(label, 12, false))/2
		c.dot(x+3, modeY, 3, tone)
		c.text(rect{name.x + prefix, modeY - 12, name.w - prefix, 22}, label, 12, tone, center)
	}
}

// 只合并同一模型下连续且相同的折扣，不跨越不同币种的不同折扣。
func (c catalog) discountSpan(row int, g modelSpan) (first, last int) {
	first, last = row, row
	label := func(i int) string {
		p, _ := c.at(i)
		return discountText(p)
	}
	value := label(row)
	for first > g.first && label(first-1) == value {
		first--
	}
	for last < g.last && label(last+1) == value {
		last++
	}
	return first, last
}

func (c *canvas) drawTierLabels(labels tierLabels, uniform bool) {
	draw := func(label tierLabel, fg color) {
		c.number(label.bounds, label.text, label.size, fg, center)
	}
	if uniform {
		c.text(labels.context.bounds, labels.context.text, labels.context.size, subtle, center)
	} else {
		draw(labels.context, body)
		draw(labels.upper, body)
	}
	if labels.ratio.text == "—" {
		c.number(labels.ratio.bounds, labels.ratio.text, 14, subtle, center)
	} else {
		draw(labels.ratio, ink)
	}
	draw(labels.output, ink)
	draw(labels.currency, subtle)
}

func (c *canvas) drawDiscountBadge(cell rect, p quotaclient.Price) {
	label := discountText(p)
	bg, fg := sea, green
	if label == "未提供" || label == "原价" {
		bg, fg = pale, subtle
	}
	if label == "未提供" && c.catalog.detail != 0 {
		label = "折扣未提供"
	}
	w := max(80, c.widthOf(label, -14, false)+24)
	b := rect{cell.x + (cell.w-w)/2, cell.y + (cell.h-28)/2, w, 28}
	c.box(b, 9, bg)
	c.text(b, label, -14, fg, center)
}
