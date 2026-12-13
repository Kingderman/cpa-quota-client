package main

import (
	"fmt"

	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
)

var priceHead = [...]string{"模型 / 计价", "上下文长度 (Token)", "币种", "输入", "输出", "缓存读取", "缓存写入"}
var priceCells = [...]rect{
	{46, 0, 143, 0}, {193, 0, 144, 0}, {341, 0, 55, 0}, {398, 0, 88, 0}, {490, 0, 88, 0}, {582, 0, 90, 0}, {676, 0, 90, 0},
}

func (c *canvas) drawPrices() {
	cat := c.catalog
	if p, ok := cat.selectedPrice(); ok {
		c.text(rect{149, 84, 161, 39}, "价格详情", -19, ink, left)
		c.text(rect{445, 87, 167, 34}, displayPriceCurrency(p, c.showRMB)+"  /  每百万 Token", 14, subtle, right)
		return
	}
	c.text(rect{26, 84, 287, 33}, "模型价目表", -20, ink, left)
	note := "每百万 Token 单价，分段按长度加权。"
	if c.showRMB {
		note = "每百万 Token 单价 · * 1 USD = 7 CNY"
	}
	c.text(rect{26, 116, 289, 25}, note, 13, subtle, left)
	if c.shown(idFilter) {
		c.field(idFilter, rect{450, 96, 224, 38})
		c.icon("search", 469, 115, subtle)
	}
	c.card(rect{26, 157, 792, 373})
	for i, b := range priceCells {
		b.y, b.h = 157, 41
		align := right
		if i == 0 {
			align = left
		} else if i == 1 || i == 2 {
			align = center
		}
		c.text(b, priceHead[i], -13, subtle, align)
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
		c.empty(340, "等待服务器提供价格", "服务端开通价目表后，点击「同步价格」获取报价。", false)
	case len(cat.items) == 0:
		c.empty(340, "暂无模型价格", "本次同步成功，服务器尚未发布报价。", false)
	case len(cat.visible) == 0:
		c.empty(340, "未找到匹配的模型", "请更换关键词或清空搜索框。", false)
	default:
		c.box(rect{48, 475, 748, 1}, 0, pale)
		count := fmt.Sprintf("共 %d 条报价    /    第 %d 页，共 %d 页", len(cat.visible), cat.index+1, cat.pages())
		c.text(rect{50, 481, 540, 42}, count, 13, body, left)
	}
	if !cat.updated.IsZero() && c.request.cancel == nil {
		c.text(rect{28, 533, 346, 30}, "同步于  "+sampleTime(cat.updated), 13, subtle, left)
	}
	if len(cat.items) > 0 {
		c.text(rect{381, 533, 435, 30}, "Ctrl + F 搜索模型，点击报价查看基础价与倍率", 13, subtle, right)
	}
}

func (c *canvas) drawPriceRow(row int, b rect, hot bool) {
	p, ok := c.catalog.at(row)
	if !ok {
		return
	}
	g := c.catalog.modelSpan(row)
	c.box(b, 0, white)
	if hot {
		highlight := b
		if g.first != g.last {
			highlight.x = priceCells[1].x
			highlight.w = b.x + b.w - highlight.x
		}
		c.box(highlight, 0, 0xf0f8f6)
	}
	if row != 0 {
		x := 49
		if row > g.first {
			x = priceCells[1].x
		}
		c.box(rect{x, b.y, 795 - x, 1}, 0, pale)
	}
	c.drawModelCell(row, b, p, g)
	r := priceCells[1]
	interval := contextRange(p)
	if p.ContextMode == "" {
		c.text(rect{r.x, b.y, r.w, b.h}, interval, 13, subtle, center)
	} else if p.MinContextTokens > 0 && p.MaxContextTokens > 0 && c.widthOf(interval, 13, true) > r.w-4 {
		c.number(rect{r.x, b.y + 2, r.w, 21}, "≥ "+exactTokens(p.MinContextTokens), 11, body, center)
		c.number(rect{r.x, b.y + 22, r.w, 21}, "≤ "+exactTokens(p.MaxContextTokens), 11, body, center)
	} else {
		size := 13
		if c.widthOf(interval, size, true) > r.w-4 {
			size = 11
		}
		c.number(rect{r.x, b.y, r.w, b.h}, interval, size, body, center)
	}
	r = priceCells[2]
	c.box(rect{r.x + 5, b.y + 11, r.w - 10, 24}, 7, pale)
	c.number(rect{r.x, b.y, r.w, b.h}, displayPriceCurrency(p, c.showRMB), -13, body, center)
	for i, item := range priceItems(p, c.showRMB) {
		r := priceCells[i+3]
		r.y, r.h = b.y, b.h
		size := 15
		for size > 11 && c.widthOf(item.unit, size, true) > r.w-5 {
			size--
		}
		if c.widthOf(item.unit, size, true) > r.w-5 {
			// 不截断或舍入超宽单价，详情页留有完整数字的位置。
			c.text(r, "查看单价", 12, green, right)
		} else {
			c.number(r, item.unit, size, body, right)
		}
	}
	c.shape(subtle, 1.5, 781, b.y+19, 785, b.y+23, 781, b.y+27)
}

func priceTone(p quotaclient.Price) color {
	switch p.ContextMode {
	case "progressive":
		return green
	case "whole":
		return blue
	}
	return subtle
}

func (c *canvas) drawPriceInfo() {
	p, ok := c.catalog.selectedPrice()
	if !ok {
		return
	}
	b := controls[idPriceInfo].bounds
	c.box(b, 0, backdrop)
	c.box(rect{26, 136, 792, 97}, 15, ocean)
	// 极长且没有空格的名称不能依靠 Windows 的分词换行，最多 128 个字符。
	name := []rune(p.Model)
	if c.widthOf(p.Model, -17, false) <= 740 {
		c.text(rect{48, 146, 745, 35}, p.Model, -17, white, left)
	} else {
		for i := 0; len(name) > 0; i++ {
			n := min(44, len(name))
			c.text(rect{48, 141 + i*16, 745, 16}, string(name[:n]), 12, white, left)
			name = name[n:]
		}
	}
	c.box(rect{48, 192, 86, 27}, 7, mint)
	c.text(rect{48, 192, 86, 27}, priceMode(p), -13, ocean, center)
	unit := " Token"
	if p.ContextMode == "" {
		unit = ""
	}
	c.text(rect{148, 188, 650, 35}, "上下文  "+contextRange(p)+unit, 15, white, left)
	c.card(rect{26, 244, 792, 219})
	columns := [...]rect{{48, 250, 115, 32}, {170, 250, 210, 32}, {390, 250, 116, 32}, {516, 250, 275, 32}}
	for i, heading := range []string{"计费类别", "基础单价", "倍率", "本档单价"} {
		align := right
		if i == 0 {
			align = left
		}
		c.text(columns[i], heading, -14, subtle, align)
	}
	for i, item := range priceItems(p, c.showRMB) {
		y := 284 + i*42
		c.box(rect{48, y, 743, 1}, 0, pale)
		c.text(rect{48, y, 115, 42}, item.label, -15, body, left)
		c.number(rect{170, y, 210, 42}, item.base, 15, body, right)
		c.number(rect{390, y, 116, 42}, item.rate, 15, body, right)
		c.number(rect{516, y, 275, 42}, item.unit, -16, green, right)
	}
	c.text(rect{28, 473, 505, 31}, priceBasis(p), -14, ink, left)
	if convertPriceToRMB(p, c.showRMB) {
		c.text(rect{542, 473, 273, 31}, "* 固定换算：1 USD = 7 CNY", 13, subtle, right)
	}
	if p.ContextMode != "" {
		c.text(rect{28, 504, 789, 32}, "判档长度为单次请求的非缓存输入、缓存读取和缓存写入之和，不含输出或推理。", 13, subtle, left)
	}
}

func (c *canvas) field(id int, b rect) {
	frame := border
	focus, _, _ := getFocus.Call()
	if focus != 0 && focus == c.handles[id] {
		frame = green
	}
	c.box(b, 9, frame)
	c.box(b.inset(1), 8, white)
}

func (c *canvas) drawSettings() {
	c.card(rect{26, 95, 792, 418})
	c.icon("shield", 60, 133, green)
	c.text(rect{79, 114, 302, 38}, "服务连接", -18, ink, left)
	c.icon("sliders", 469, 133, green)
	c.text(rect{490, 114, 292, 38}, "应用偏好", -18, ink, left)
	c.box(rect{425, 119, 1, 276}, 0, pale)
	c.text(rect{52, 168, 348, 28}, "CPA 服务器地址", -14, body, left)
	c.field(idURL, rect{52, 202, 348, 43})
	c.text(rect{52, 247, 351, 32}, "例如 https://cpa.example.com，仅本机可用 HTTP。", 13, subtle, left)
	c.text(rect{52, 282, 348, 28}, "插件 Key", -14, body, left)
	c.field(idKey, rect{52, 316, 348, 43})
	c.text(rect{52, 361, 351, 32}, "使用 cum- 开头的 Key。修改地址后需重新填写。", 13, subtle, left)
	c.box(rect{459, 324, 334, 1}, 0, pale)
	c.text(rect{460, 328, 333, 28}, "默认退出方式", -14, ink, left)
	c.box(rect{52, 414, 742, 1}, 0, pale)
	msg, fg := c.hint, body
	if msg == "" {
		msg = "保存设置不会自动查询额度或同步价格。"
	} else {
		fg = 0x99530b
	}
	c.write(rect{52, 451, 500, 53}, msg, 14, fg, left, false, true)
	c.text(rect{28, 526, 786, 33}, "跟随模式下，窗口随 ChatGPT 进程显示或隐藏。双击本程序可恢复独立窗口。", 13, subtle, left)
}

func (c *canvas) drawToggle(id int, b rect, hot bool) {
	index := id - idRemember
	on := c.checks[index]
	bg, fg, track := white, ink, color(0xcbd7da)
	if hot && c.enabled(id) {
		bg = backdrop
	}
	if on {
		track = green
	}
	if !c.enabled(id) {
		fg = subtle
		track = pale
	}
	c.box(b, 0, white)
	c.box(b.inset(1), 10, bg)
	if index > 0 {
		c.box(rect{b.x + 11, b.y, b.w - 23, 1}, 0, pale)
	}
	detail := [3]string{"仅保存到当前 Windows 账户，加密存储。", "仅本次运行，随桌面版显示和隐藏。", "下次登录 Windows 时启动跟随模式。"}[index]
	c.text(rect{b.x + 12, b.y + 5, b.w - 80, 23}, controls[id].label, -14, fg, left)
	c.text(rect{b.x + 12, b.y + 27, b.w - 62, 23}, detail, 13, subtle, left)
	c.box(rect{b.x + b.w - 55, b.y + 16, 42, 23}, 12, track)
	x := b.x + b.w - 43
	if on {
		x += 18
	}
	c.dot(x, b.y+28, 9, white)
}
