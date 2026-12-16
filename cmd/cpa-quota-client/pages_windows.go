package main

import "fmt"

func (c *canvas) drawPrices() {
	cat := c.catalog
	if p, ok := cat.selectedPrice(); ok {
		c.text(rect{160, 84, 156, 39}, "价格详情", -titleSize, ink, left)
		c.text(rect{445, 87, 167, 34}, displayPriceCurrency(p, c.showRMB)+"  /  每百万 Token", 14, subtle, right)
		return
	}
	c.icon("tag", 37, 101, ink)
	c.text(rect{57, 84, 179, 33}, "模型价目表", -titleSize, ink, left)
	c.text(rect{26, 116, 207, 25}, "倍率按折后输入价计算", 13, subtle, left)
	if c.shown(idFilter) {
		c.field(idFilter, rect{510, 96, 164, 38})
		c.icon("search", 529, 115, subtle)
	}
	c.box(rect{32, 156, 780, 1}, 0, pale)
	for i, b := range priceCells {
		b.y, b.h = 157, 41
		if i == 4 {
			b.y, b.h = 159, 20
			c.text(rect{b.x, 178, b.w, 18}, "每百万 Token", 11, subtle, center)
		}
		c.text(b, priceHead[i], -13, subtle, center)
	}
	c.box(rect{48, 198, 748, 1}, 0, border)
	switch {
	case c.request.cancel != nil:
		c.empty(340, "正在同步价格", "请稍候，正在向服务器请求最新价目表。", false)
	case cat.unavailable:
		c.empty(340, "服务器尚未开通价目表", "接口开通后，点击「同步价格」即可获取最新报价。", false)
	case cat.status != "":
		c.empty(340, "价格同步失败", cat.status, true)
	case cat.updated.IsZero():
		c.empty(340, "尚未同步价格", "点击「同步价格」查看模型和费用，未连接时会先打开设置。", false)
	case len(cat.items) == 0:
		c.empty(340, "暂无模型价格", "本次同步成功，当前没有可显示的模型报价。", false)
	case len(cat.visible) == 0:
		c.empty(340, "未找到匹配的模型", "请更换关键词或清空搜索框。", false)
	default:
		// 移动星标后，原分隔线的左端位于档位按钮之外，交给父窗口绘制。
		for row := 1; row < priceRows; row++ {
			if cat.modelSpan(row).first == row {
				b := controls[idPriceRow+row].bounds
				c.box(rect{48, b.y, b.x - 48, 1}, 0, pale)
			}
		}
		c.box(rect{48, 475, 748, 1}, 0, pale)
		count := fmt.Sprintf("%d 条报价  ·  %d / %d 页", len(cat.visible), cat.index+1, cat.pages())
		if c.showRMB {
			for row := range priceRows {
				if p, ok := cat.at(row); ok && convertPriceToRMB(p, true) {
					count += "    ·    * 固定换算：1 USD = 7 CNY"
					break
				}
			}
		}
		c.text(rect{50, 481, 540, 42}, count, 13, body, left)
	}
	if !cat.updated.IsZero() && c.request.cancel == nil {
		c.text(rect{28, 533, 346, 30}, "同步于  "+sampleTime(cat.updated), 13, subtle, left)
	}
	if c.catalogPrefsNotice != "" {
		c.text(rect{381, 533, 435, 30}, c.catalogPrefsNotice, 13, red, right)
	} else if len(cat.items) > 0 {
		c.text(rect{381, 533, 435, 30}, "星标置顶  ·  Ctrl + F 搜索", 13, subtle, right)
	}
}

func (c *canvas) drawPriceRow(row int, b rect, hot bool) {
	p, ok := c.catalog.at(row)
	if !ok {
		return
	}
	g := c.catalog.modelSpan(row)
	first, last := c.catalog.discountSpan(row, g)
	c.box(b, 0, white)
	// 各列可以独立跨行：分隔线和鼠标悬停色都不能横穿合并格。
	section := func(x1, x2, first, last int) {
		if hot && first == last {
			c.box(rect{x1, b.y, x2 - x1, b.h}, 0, backdrop)
		}
		if row > 0 && row == first {
			x := max(48, x1)
			c.box(rect{x, b.y, min(796, x2) - x, 1}, 0, pale)
		}
	}
	section(b.x, priceCells[1].x, g.first, g.last)
	section(priceCells[1].x, priceCells[2].x, first, last)
	section(priceCells[2].x, b.x+b.w, row, row)
	c.drawModelCell(row, b, p, g)
	// 合并格可跨两个独立的原生按钮。按整组的绝对坐标绘制，由各自 DIB 裁剪。
	badge := priceCells[1]
	badge.y, badge.h = b.y+(first-row)*b.h, (last-first+1)*b.h
	c.drawDiscountBadge(badge, p)
	c.drawTierLabels(c.catalog.tierLabels(p, b, c.showRMB, c.widthOf), p.ContextMode == "")
	c.icon("right", 783, b.y+23, subtle)
}

func (c *canvas) drawPriceInfo() {
	p, ok := c.catalog.selectedPrice()
	if !ok {
		return
	}
	b := controls[idPriceInfo].bounds
	c.box(b, 0, white)
	// 极长且没有空格的名称不能依靠 Windows 的分词换行，最多 128 个字符。
	name := []rune(p.Model)
	if c.widthOf(p.Model, -17, false) <= 740 {
		c.text(rect{48, 146, 745, 35}, p.Model, -17, ink, left)
	} else {
		for i := 0; len(name) > 0; i++ {
			n := min(44, len(name))
			c.text(rect{48, 141 + i*16, 745, 16}, string(name[:n]), 12, ink, left)
			name = name[n:]
		}
	}
	c.badge(rect{48, 192, 86, 27}, priceMode(p), selectedFill, blueText)
	unit := " Token"
	if p.ContextMode == "" {
		unit = ""
	}
	context := "上下文  " + contextRange(p) + unit
	size := 15
	if c.widthOf(context, size, false) > 495 {
		size = 13
	}
	c.text(rect{148, 188, 497, 35}, context, size, ink, left)
	c.drawDiscountBadge(rect{649, 188, 149, 35}, p)
	c.box(rect{48, 239, 748, 1}, 0, pale)
	items := priceItems(p, c.showRMB)
	base, unitTitle := priceColumnTitles(items)
	columns := [...]rect{{48, 250, 90, 32}, {142, 250, 182, 32}, {336, 250, 80, 32}, {428, 250, 363, 32}}
	for i, heading := range []string{"计费类别", base, "倍率", unitTitle} {
		align := right
		if i == 0 {
			align = left
		}
		c.text(columns[i], heading, -14, subtle, align)
	}
	for i, item := range items {
		y := 284 + i*42
		c.box(rect{48, y, 743, 1}, 0, pale)
		cell := func(i int) rect { return rect{columns[i].x, y, columns[i].w, 42} }
		c.text(cell(0), item.label, -15, body, left)
		size := 15
		for size > 11 && c.widthOf(item.base, size, true) > columns[1].w-4 {
			size--
		}
		c.number(cell(1), item.base, size, body, right)
		c.number(cell(2), item.rate, 15, body, right)
		c.drawPricePair(cell(3), item)
	}
	c.text(rect{28, 473, 505, 31}, priceBasis(p), -14, ink, left)
	if convertPriceToRMB(p, c.showRMB) {
		c.text(rect{542, 473, 273, 31}, "* 固定换算：1 USD = 7 CNY", 13, subtle, right)
	}
	if p.ContextMode != "" {
		c.text(rect{28, 504, 789, 32}, "判档长度为单次请求的非缓存输入、缓存读取和缓存写入之和，不含输出或推理。", 13, subtle, left)
	}
}

func (c *canvas) drawSettings() {
	c.box(rect{430, 104, 1, 296}, 0, pale)
	c.icon("shield", 59, 115, ink)
	c.text(rect{78, 97, 302, 36}, "服务连接", -17, ink, left)
	c.icon("sliders", 469, 115, ink)
	c.text(rect{489, 97, 290, 36}, "应用偏好", -17, ink, left)
	c.text(rect{49, 134, 350, 27}, "CPA 服务器地址", -14, ink, left)
	c.field(idURL, rect{49, 165, 351, 40})
	c.text(rect{49, 206, 354, 23}, "远程地址需使用 HTTPS", captionSize, subtle, left)
	c.text(rect{49, 231, 350, 21}, "插件 Key", -14, ink, left)
	c.field(idKey, rect{49, 254, 351, 40})
	c.text(rect{49, 295, 353, 23}, "以 cum- 开头，更换地址后需重新填写", captionSize, subtle, left)
	c.box(rect{49, 324, 351, 1}, 0, pale)
	c.box(rect{460, 243, 333, 1}, 0, pale)
	c.text(rect{460, 248, 333, 28}, "界面动效", -labelSize, ink, left)
	c.box(rect{460, 324, 333, 1}, 0, pale)
	c.text(rect{460, 328, 333, 28}, "默认退出方式", -14, ink, left)
	c.box(rect{26, 505, 792, 1}, 0, border)
	c.write(rect{30, 448, 530, 50}, c.hint, labelSize, body, left, false, true)
	c.text(rect{414, 523, 46, 36}, "更新源", -13, body, right)
}

func (c *canvas) drawToggle(id int, b rect, hot bool) {
	index := id - idRemember
	bg, fg := white, ink
	if hot && c.enabled(id) {
		bg = backdrop
	}
	if !c.enabled(id) {
		fg = subtle
	}
	c.box(b, 0, white)
	c.box(b.inset(1), 10, bg)
	if id == idStartup {
		c.box(rect{b.x + 12, b.y, b.w - 13, 1}, 0, pale)
	}
	detail := [3]string{"加密保存在当前 Windows 账户", "本次运行随桌面版显示或隐藏", "登录 Windows 后启用跟随模式"}[index]
	c.text(rect{b.x + 12, b.y + 5, b.w - 80, 23}, controls[id].label, -14, fg, left)
	c.text(rect{b.x + 12, b.y + 27, b.w - 62, 23}, detail, 13, subtle, left)
	c.toggle(rect{b.x + b.w - 43, b.y + (b.h-24)/2, 42, 24}, c.checks[index], !c.enabled(id), id)
}
