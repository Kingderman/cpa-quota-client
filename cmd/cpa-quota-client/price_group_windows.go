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
		c.text(name, p.Model, -14, ink, left)
	}
	if row == modeRow {
		tone := priceTone(p)
		c.dot(50, modeY, 3, tone)
		c.text(rect{59, modeY - 12, 120, 22}, priceMode(p), 12, tone, left)
	}
}

// 同一模型可能有不同原币种的报价。只有连续且展示折扣相同的档位可以共享徽标。
func (c catalog) discountSpan(row int, g modelSpan) (first, last int) {
	first, last = row, row
	label := func(i int) string {
		p, _ := c.at(i)
		return discountText(p)
	}
	discount := label(row)
	for first > g.first && label(first-1) == discount {
		first--
	}
	for last < g.last && label(last+1) == discount {
		last++
	}
	return first, last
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
