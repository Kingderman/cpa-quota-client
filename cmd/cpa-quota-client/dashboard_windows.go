package main

import (
	"fmt"
	"math"
	"strings"

	"github.com/Kingderman/cpa-quota-client/internal/codexstats"
)

const (
	backdrop color = 0xf3f7f8
	white    color = 0xffffff
	ink      color = 0x132c37
	body     color = 0x36515c
	subtle   color = 0x5e737c
	border   color = 0xdfe8eb
	pale     color = 0xeaf1f2
	green    color = 0x087e71
	mint     color = 0x88f2cb
	sea      color = 0xe2f5ef
	ocean    color = 0x103f40
	blue     color = 0x3171e3
	purple   color = 0x7d5ed8
	amber    color = 0xa95d05
	red      color = 0xc44545
)

func (c *canvas) card(b rect) {
	c.box(rect{b.x, b.y + 3, b.w, b.h}, 16, 0xeaf0f2)
	c.box(b, 16, border)
	c.box(b.inset(1), 15, white)
}

func (c *canvas) drawPage() {
	c.box(rect{0, 0, pageWidth, pageHeight}, 0, backdrop)
	c.box(rect{0, 0, pageWidth, 68}, 0, white)
	c.box(rect{0, 68, pageWidth, 1}, 0, border)
	c.box(rect{26, 16, 36, 36}, 10, green)
	c.shape(white, 2.6, 32, 35, 37, 35, 41, 26, 47, 42, 51, 33, 56, 33)
	c.dot(52, 25, 2, mint)
	c.number(rect{74, 12, 51, 43}, "CPA", -23, ink, left)
	c.text(rect{124, 13, 145, 42}, "额度助手", -18, ink, left)
	switch c.page {
	case overview:
		if c.inspect != nil {
			c.drawMetricPage()
			return
		}
		c.drawSessionHeader()
		if !c.fullList() {
			c.card(rect{26, 290, 792, 232})
			c.icon("wallet", 60, 323, green)
			c.text(rect{81, 303, 94, 39}, "可用额度", -18, ink, left)
			if !c.reading.updated.IsZero() && c.request.cancel == nil {
				caption := "查询于  " + sampleTime(c.reading.updated)
				if c.reading.monetaryPercent && len(c.reading.rows) > 0 && !c.reading.metered() {
					caption += "  ·  金额额度"
				}
				c.text(rect{176, 305, 297, 37}, caption, 13, subtle, left)
			}
			c.box(rect{50, 353, 744, 1}, 0, pale)
		}
		status := c.sessionStatus
		if len(c.sessions) > 0 {
			status = fmt.Sprintf("本机 Codex  ·  %d 个任务运行中", len(c.sessions))
		}
		if status == "" {
			status = "正在读取本机会话"
		}
		if c.hint != "" {
			status = c.hint
		} else {
			status += "  ·  每 3 秒更新"
		}
		marker := subtle
		if len(c.sessions) > 0 && c.hint == "" {
			marker = green
		}
		c.dot(32, 544, 3, marker)
		c.text(rect{43, 529, 482, 30}, status, 13, subtle, left)
		c.rightCaption("shield", 544, "会话统计仅在本机处理")
	case prices:
		c.drawPrices()
	case settings:
		c.drawSettings()
	}
}

func (c *canvas) rightCaption(icon string, y int, s string) {
	w := c.widthOf(s, 13, false)
	c.icon(icon, 818-w-15, y, subtle)
	c.text(rect{818 - w - 4, y - 16, w + 4, 32}, s, 13, subtle, right)
}

func (c *canvas) drawControl(id int, pressed, focused bool) {
	b := c.controlBounds(id)
	hot := c.hover == id
	switch {
	case id >= idStats && id <= idCache:
		c.drawMetricCard(id, b, hot || pressed)
	case id >= idMetricBack && id <= idBreakdown:
		if c.inspect == nil {
			return
		}
		switch id {
		case idTrend:
			c.drawHistory()
		case idBreakdown:
			c.drawBreakdown()
		default:
			c.metricButton(id, b, hot || pressed)
		}
	case isSessionRow(id):
		c.drawSessionRow(id-idSessionRow, b, hot || pressed)
	case id == idSessionPrev || id == idSessionNext || id == idSessionBack || id == idSessionExpand:
		c.drawSessionNav(id, b, hot || pressed)
	case id == idUpdateStatus:
		c.drawUpdateStatus(b)
	case id == idQuota:
		c.drawQuota()
	case id == idQuotaPercent || id == idQuotaAmount:
		c.box(b, 0, white)
		bg, fg := backdrop, body
		if hot || pressed {
			bg = pale
		}
		if (id == idQuotaAmount) == c.quotaAmounts {
			bg, fg = sea, green
		}
		c.box(b.inset(1), 9, bg)
		c.text(b, controls[id].label, -14, fg, center)
	case id == idPriceInfo:
		c.drawPriceInfo()
	case isCatalogOrder(id):
		c.drawCatalogOrder(id, b, hot || pressed)
	case isPriceStar(id):
		c.drawPriceStar(id-idPriceStar, b, hot || pressed)
	case id >= idPriceRow:
		c.drawPriceRow(id-idPriceRow, b, hot || pressed)
	case id >= idRemember && id <= idStartup:
		c.drawToggle(id, b, hot || pressed)
	case id >= idCloseAsk && id <= idCloseExit:
		c.drawCloseOption(id, b, hot || pressed)
	case id == idFloat:
		c.box(b, 0, white)
		bg, fg := backdrop, body
		if c.floatVisible() {
			bg, fg = sea, green
		}
		if hot || pressed {
			bg, fg = green, white
		}
		c.box(b, 10, bg)
		x, y := b.x+20, b.y+b.h/2
		c.box(rect{x - 9, y - 7, 18, 14}, 4, fg)
		c.box(rect{x - 7, y - 5, 14, 10}, 2, bg)
		c.box(rect{x - 3, y - 1, 13, 9}, 3, bg)
		c.box(rect{x - 1, y + 1, 11, 7}, 2, fg)
		c.text(rect{b.x + 35, b.y, b.w - 40, b.h}, c.label(id), -14, fg, left)
	case id >= idHome && id <= idSettings:
		c.box(b, 0, white)
		bg, fg := white, body
		if hot {
			bg = backdrop
		}
		if c.page == page(id-idHome) || pressed {
			bg, fg = sea, green
		}
		c.box(b, 10, bg)
		c.icon([3]string{"grid", "tag", "sliders"}[id-idHome], b.x+22, b.y+18, fg)
		c.text(rect{b.x + 39, b.y, b.w - 42, b.h}, controls[id].label, -14, fg, left)
	default:
		bg := white
		if id == idCheckUpdate || id == idSync || id == idPriceCurrency || id == idPriceBack || id == idTierPrev || id == idTierNext {
			bg = backdrop
		}
		c.box(b, 0, bg)
		fg := ink
		if id == idQuery || id == idSync || id == idSave {
			fill := green
			if hot {
				fill = 0x066e62
			}
			if pressed {
				fill = 0x07554e
			}
			if !c.enabled(id) {
				fill = 0x638e8b
			}
			c.box(b, 10, fill)
			fg = white
		} else {
			c.box(b, 9, border)
			fill := white
			if hot && c.enabled(id) {
				fill = backdrop
			}
			if pressed {
				fill = pale
			}
			c.box(b.inset(1), 8, fill)
			if !c.enabled(id) {
				fg = 0x95a7ac
			}
		}
		if id == idQuery || id == idSync {
			c.icon("refresh", b.x+25, b.y+b.h/2, white)
			c.text(rect{b.x + 36, b.y, b.w - 49, b.h}, c.label(id), -15, fg, center)
		} else {
			c.text(b, c.label(id), -14, fg, center)
		}
	}
	if focused {
		accent := green
		if id == idSave || id == idQuery || id == idSync || id == idStats {
			accent = mint
		}
		c.box(rect{b.x + 10, b.y + b.h - 4, b.w - 20, 2}, 1, accent)
	}
}

func (c *canvas) icon(name string, x, y int, col color) {
	switch name {
	case "grid":
		for _, dx := range []int{-8, 1} {
			for _, dy := range []int{-8, 1} {
				c.box(rect{x + dx, y + dy, 7, 7}, 2, col)
			}
		}
	case "tag":
		c.shape(col, 1.7, x-8, y-8, x, y-8, x+8, y, x, y+8, x-8, y, x-8, y-8)
		c.dot(x-4, y-4, 1, col)
	case "sliders":
		for i, offset := range []int{-3, 3, -2} {
			row := y + 5*i - 5
			c.shape(col, 1.5, x-8, row, x+8, row)
			c.dot(x+offset, row, 2, col)
		}
	case "refresh":
		c.arc(x, y, 7, -22, 281, 1.8, col)
		c.shape(col, 1.8, x-3, y-10, x, y-7, x-3, y-4)
	case "wallet":
		c.box(rect{x - 10, y - 8, 20, 16}, 4, col)
		c.box(rect{x - 8, y - 6, 16, 12}, 2, white)
		c.box(rect{x + 1, y - 3, 10, 7}, 2, col)
		c.dot(x+4, y, 1, white)
	case "shield":
		c.shape(col, 1.45, x, y-7, x+6, y-5, x+5, y+3, x, y+7, x-5, y+3, x-6, y-5, x, y-7)
		c.shape(col, 1.45, x-2, y, x, y+2, x+3, y-2)
	case "time":
		c.arc(x, y, 7, 0, 360, 1.4, col)
		c.shape(col, 1.5, x, y-4, x, y, x+3, y+1)
	case "layers":
		c.shape(col, 1.6, x, y-8, x+9, y-3, x, y+2, x-9, y-3, x, y-8)
		c.shape(col, 1.6, x-9, y+2, x, y+7, x+9, y+2)
	case "bolt":
		c.shape(col, 0, x+2, y-10, x-8, y+2, x-1, y+2, x-3, y+10, x+8, y-3, x+1, y-3)
	case "cache":
		c.arc(x, y, 8, -58, 313, 1.8, col)
		c.shape(col, 1.8, x-3, y, x-1, y+3, x+5, y-4)
	case "search":
		c.arc(x-1, y-1, 6, 0, 360, 1.6, col)
		c.shape(col, 1.8, x+3, y+3, x+8, y+8)
	}
}

type metric struct {
	title, value, unit, caption string
	percent                     float64
}

func (m metric) display() string {
	return m.value + m.unit + "，" + m.caption
}

func metrics(s codexstats.Snapshot) [3]metric {
	m := [3]metric{
		{title: "上下文占用", value: "—", caption: "等待上下文记录"},
		{title: "输出速度", value: "—", caption: "等待回复完成"},
		{title: "缓存命中率", value: "—", caption: "等待输入缓存记录"},
	}
	if s.HasContext && s.ContextWindow > 0 {
		m[0].value, m[0].percent = metricPercent(s.ContextUsed, s.ContextWindow)
		m[0].unit = "%"
		m[0].caption = tokens(s.ContextUsed) + " / " + tokens(s.ContextWindow) + " tokens"
	}
	if s.HasTPS && tpsText(s.TPS) != "—" {
		m[1].value, m[1].unit = tpsText(s.TPS), " TPS"
		m[1].caption = "最近回复  " + sampleTime(s.SpeedAt)
	}
	if s.HasCache && s.Input > 0 {
		m[2].value, m[2].percent = metricPercent(s.Cached, s.Input)
		if s.Cached < s.Input && m[2].value == "100.0" {
			m[2].value = ">99.9"
		}
		if s.Cached > 0 && m[2].value == "0.0" {
			m[2].value = "<0.1"
		}
		m[2].unit = "%"
		m[2].caption = "命中 " + tokens(s.Cached) + " / " + tokens(s.Input)
	}
	return m
}

func (c *canvas) drawMetricCard(id int, area rect, hot bool) {
	c.box(area, 0, backdrop)
	item, _ := c.detail()
	s := item.Snapshot
	i := id - idStats
	m := metrics(s)[i]
	x := area.x
	b := rect{x, 124, 254, 146}
	fg, label, caption := ink, body, subtle
	if i == 0 {
		fill := ocean
		if hot {
			fill = 0x155452
		}
		c.box(b, 16, fill)
		fg, label, caption = white, 0xd4f6eb, 0xb1d9d4
	} else {
		c.card(b)
		if hot {
			c.box(b, 16, []color{green, blue, purple}[i])
			c.box(b.inset(2), 14, white)
		}
	}
	arrow := caption
	if hot {
		arrow = label
	}
	c.shape(arrow, 1.8, x+226, 143, x+234, 143, x+234, 151)
	c.shape(arrow, 1.8, x+224, 153, x+234, 143)
	c.icon([3]string{"layers", "bolt", "cache"}[i], x+29, 155, [3]color{mint, blue, purple}[i])
	c.text(rect{x + 48, 141, 174, 28}, m.title, -15, label, left)
	size := -36
	if c.widthOf(m.value, size, true) > 89 {
		size = -31
	}
	c.number(rect{x + 19, 169, 119, 51}, m.value, size, fg, left)
	width := c.widthOf(m.value, size, true)
	c.number(rect{x + 21 + width, 183, 48, 31}, m.unit, -17, label, left)
	c.text(rect{x + 20, 224, 215, 29}, m.caption, 13, caption, left)
	switch i {
	case 0:
		c.arc(x+196, 192, 32, 0, 360, 7, 0x315e5e)
		c.arc(x+196, 192, 32, -90, m.percent*3.6, 7, mint)
	case 1:
		c.sparkline(rect{x + 159, 175, 72, 37}, s.History)
	case 2:
		for j := 0; j < 10; j++ {
			bar := rect{x + 157 + j*8, 175, 5, 38}
			c.box(bar, 2, 0xeae6f8)
			fill := int(math.Round(min(1, max(0, m.percent/10-float64(j))) * float64(bar.h)))
			if fill > 0 {
				c.box(rect{bar.x, bar.y + bar.h - fill, bar.w, fill}, 2, purple)
			}
		}
	}
}

func (c *canvas) sparkline(b rect, samples []float64) {
	if len(samples) < 2 {
		c.shape(border, 1.5, b.x, b.y+b.h/2, b.x+b.w, b.y+b.h/2)
		if len(samples) == 1 {
			c.dot(b.x+b.w, b.y+b.h/2, 3, blue)
		}
		return
	}
	low, high := samples[0], samples[0]
	for _, v := range samples {
		low = min(low, v)
		high = max(high, v)
	}
	if low == high {
		low--
		high++
	}
	pts := make([]int, 0, len(samples)*2+4)
	for i, v := range samples {
		x := b.x + i*b.w/(len(samples)-1)
		y := b.y + int(math.Round((high-v)/(high-low)*float64(b.h)))
		pts = append(pts, x, y)
	}
	endY := pts[len(pts)-1]
	c.shape(0xe9f2ff, 0, append(pts, b.x+b.w, b.y+b.h+5, b.x, b.y+b.h+5)...)
	c.shape(blue, 2, pts...)
	c.dot(b.x+b.w, endY, 4, white)
	c.dot(b.x+b.w, endY, 3, blue)
}

func (c *canvas) drawQuota() {
	c.box(controls[idQuota].bounds, 0, white)
	rows, status := c.reading.displayed(c.quotaAmounts)
	switch {
	case c.request.cancel != nil:
		c.empty(432, "正在查询额度", "连接 CPA 服务器，等待最新读数。", false)
	case status == panelNoMonetary:
		c.empty(432, panelNoMonetary, "当前 Key 没有金额上限，仍可能受 Token、请求次数或并发限制。", false)
	case status != "":
		c.empty(432, "暂时无法显示额度", status, true)
	case !c.configured():
		c.empty(432, "连接你的 CPA 服务", "点击「查询额度」，填写服务器地址和插件 Key。", false)
	case len(rows) == 0:
		c.empty(432, "尚未查询额度", "点击「查询额度」，查看当前 Key 的可用额度。", false)
	case c.quotaAmounts && !c.reading.metered():
		for i, row := range rows {
			b := quotaCell(i, len(rows))
			y := b.y + b.h/2
			if len(rows) == 1 {
				c.text(rect{b.x + 3, y - 26, 240, 42}, row.Label, -20, ink, left)
				c.quotaAmount(rect{b.x + 235, y - 36, b.w - 241, 58}, row.Value, 32)
				c.text(rect{b.x + 3, y + 24, b.w - 6, 24}, "仅显示金额额度，其他限制仍可能生效。", 13, subtle, left)
			} else {
				c.text(rect{b.x + 3, y - 17, 132, 34}, row.Label, 14, body, left)
				c.quotaAmount(rect{b.x + 135, y - 18, b.w - 141, 36}, row.Value, 19)
			}
		}
	case len(rows) == 1:
		row := rows[0]
		if c.reading.metered() {
			c.text(rect{53, 379, 680, 26}, "当前 Key 未设限额", 15, subtle, left)
			c.text(rect{53, 413, 121, 52}, "累计花费", -19, body, left)
			c.number(rect{167, 408, 593, 58}, row.Value, -36, ink, left)
			c.text(rect{53, 469, 697, 23}, "仅含已结算金额，单位为美元。", 13, subtle, left)
			return
		}
		c.text(rect{53, 390, 250, 43}, row.Label, -20, ink, left)
		if !strings.HasSuffix(row.Value, "%") {
			c.text(rect{306, 383, 485, 56}, row.Value, -19, subtle, right)
			c.text(rect{53, 453, 738, 28}, "服务端未提供此档上限，可切换到金额查看余额。", 13, subtle, left)
			return
		}
		p := barPercent(row.Value)
		c.number(rect{306, 383, 485, 56}, row.Value, -32, c.quotaPercentColor(0, p), right)
		c.bar(rect{53, 453, 738, 12}, p)
	default:
		for i, row := range rows {
			b := quotaCell(i, len(rows))
			p := barPercent(row.Value)
			y := b.y + b.h/2
			c.text(rect{b.x, y - 17, 117, 34}, row.Label, 14, body, left)
			if !strings.HasSuffix(row.Value, "%") {
				c.text(rect{b.x + 120, y - 18, b.w - 120, 36}, row.Value, 14, subtle, right)
				continue
			}
			c.bar(rect{b.x + 120, y - 4, b.w - 200, 8}, p)
			label := row.Value
			if c.widthOf(label, -17, true) > 75 {
				label = fmt.Sprintf("%.1f%%", p)
			}
			c.number(rect{b.x + b.w - 76, y - 18, 76, 36}, label, -17, c.quotaPercentColor(i, p), right)
		}
	}
}

func (c *canvas) quotaAmount(b rect, value string, size int) {
	if !strings.HasPrefix(value, "$") {
		c.text(b, value, 14, subtle, right)
		return
	}
	for size > 12 && c.widthOf(value, -size, true) > b.w {
		size--
	}
	c.number(b, value, -size, ink, right)
}

func (c *canvas) quotaPercentColor(i int, pct float64) color {
	// A positive v2 balance may truncate to 0.0%; don't color it as exhausted.
	if pct == 0 && c.reading.monetaryPercent && i < len(c.reading.amountRows) {
		value := c.reading.amountRows[i].Value
		if strings.HasPrefix(value, "$") && strings.Trim(value[1:], "0.") != "" {
			return amber
		}
	}
	return quotaColor(pct)
}

func quotaColor(p float64) color {
	if p <= 10 {
		return red
	}
	if p <= 30 {
		return amber
	}
	return green
}

func (c *canvas) bar(b rect, p float64) {
	c.box(b, b.h/2, pale)
	if p <= 0 {
		return
	}
	b.w = max(1, int(math.Round(float64(b.w)*p/100)))
	fill := quotaColor(p)
	if fill == amber {
		fill = 0xcf780d
	}
	c.box(b, b.h/2, fill)
}

func (c *canvas) empty(y int, title, detail string, warning bool) {
	bg, accent := sea, green
	if warning {
		bg, accent = 0xffebe8, red
	}
	c.dot(250, y, 34, bg)
	if warning {
		c.arc(250, y, 16, 0, 360, 2.3, accent)
		c.shape(accent, 2.8, 250, y-7, 250, y+1)
		c.dot(250, y+8, 2, accent)
	} else {
		c.box(rect{231, y - 15, 32, 24}, 5, 0x8ad6bf)
		c.box(rect{237, y - 9, 32, 24}, 5, accent)
		c.shape(white, 2, 244, y-2, 260, y-2)
		c.shape(white, 2, 244, y+6, 251, y+6)
		c.dot(274, y-17, 3, accent)
		c.dot(218, y+19, 2, accent)
	}
	c.text(rect{306, y - 30, 473, 28}, title, -17, ink, left)
	c.write(rect{306, y + 6, 474, 50}, detail, 14, subtle, left, false, true)
}
