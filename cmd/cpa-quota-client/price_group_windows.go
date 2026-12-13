package main

import "github.com/Kingderman/cpa-quota-client/internal/quotaclient"

// 每行仍是一个独立的 Win32 按钮。共享格不依赖邻行重绘，而是把两行
// 文字分别交给所在行负责；偶数档时，标题在接缝上方，计价方式在下方。
func (c *canvas) drawModelCell(row int, b rect, p quotaclient.Price, g modelSpan) {
	nameRow, modeRow := (g.first+g.last)/2, (g.first+g.last+1)/2
	name := rect{46, b.y + 2, 144, 23}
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
