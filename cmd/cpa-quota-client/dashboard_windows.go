package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/Kingderman/cpa-quota-client/internal/codexstats"
)

const (
	cardRadius    = 16
	controlRadius = 10

	backdrop     color = 0xf9f9f9
	white        color = 0xffffff
	ink          color = 0x1a1c1f
	body         color = 0x5d5d5d
	subtle       color = 0x707070
	border       color = 0xe3e4e4
	pale         color = 0xededed
	selectedFill color = 0xe5f3ff
	disabledInk  color = 0x8f8f8f
	blue         color = 0x0169cc
	blueText     color = 0x004f99
	red          color = 0xba2623
)

func (c *canvas) card(b rect) {
	c.frame(b, cardRadius, border, white)
}

// 相邻的原生按钮各自裁剪同一条底轨，避免分段之间出现接缝。
func (c *canvas) segment(b rect, start, end int, selected, hot bool) color {
	first, last := controls[start].bounds, controls[end].bounds
	c.box(rect{first.x, first.y, last.x + last.w - first.x, first.h}, 10, pale)
	if selected {
		c.frame(b.inset(2), 8, border, white)
		return ink
	}
	if hot {
		c.box(b.inset(3), 7, backdrop)
	}
	return body
}

func (c *canvas) drawPage() {
	c.box(rect{0, 0, pageWidth, pageHeight}, 0, backdrop)
	c.box(rect{0, 0, pageWidth, 68}, 0, white)
	c.box(rect{0, 68, pageWidth, 1}, 0, border)
	c.box(rect{26, 19, 30, 30}, 8, ink)
	c.shape(white, 2, 31, 35, 35, 35, 39, 27, 44, 41, 47, 33, 51, 33)
	c.dot(48, 26, 2, white)
	c.text(rect{67, 13, 200, 42}, "CPA 额度助手", -17, ink, left)
	c.box(rect{517, 23, 1, 22}, 0, border)
	switch c.page {
	case overview:
		if c.inspect != nil {
			c.drawMetricPage()
			return
		}
		c.drawSessionHeader()
		if !c.fullList() {
			c.card(rect{26, 290, 792, 232})
			c.icon("wallet", 60, 323, body)
			if c.shown(idBankedStatus) {
				c.text(rect{81, 302, 124, 28}, "可用额度", -18, ink, left)
				if !c.reading.updated.IsZero() && c.request.cancel == nil {
					c.text(rect{81, 331, 124, 15}, sampleTime(c.reading.updated), 12, subtle, left)
				}
			} else {
				c.text(rect{81, 303, 94, 39}, "可用额度", -18, ink, left)
			}
			if !c.shown(idBankedStatus) && !c.reading.updated.IsZero() && c.request.cancel == nil {
				c.text(rect{176, 305, 297, 37}, "查询于  "+sampleTime(c.reading.updated), 13, subtle, left)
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
			marker = blue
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
	case id == idUpdateGitHub || id == idUpdateGitee:
		c.box(b, 0, backdrop)
		selected := c.updateSource == updateSources[id-idUpdateGitHub]
		fg := c.segment(b, idUpdateGitHub, idUpdateGitee, selected, !c.updateBusy() && (hot || pressed))
		if c.updateBusy() {
			fg = disabledInk
		}
		c.text(b, controls[id].label, -13, fg, center)
	case id == idQuota:
		c.drawQuota()
	case id == idBankedStatus:
		c.drawBankedResetStatus(b)
	case id == idBankedRedeem:
		c.drawBankedResetButton(b, hot, pressed)
	case id == idQuotaPercent || id == idQuotaAmount:
		c.box(b, 0, white)
		selected := (id == idQuotaAmount) == c.quotaAmounts
		fg := c.segment(b, idQuotaPercent, idQuotaAmount, selected, hot || pressed)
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
			bg, fg = selectedFill, blueText
		}
		if hot || pressed {
			bg, fg = border, ink
		}
		c.frame(b, controlRadius, border, bg)
		x, y := b.x+20, b.y+b.h/2
		c.box(rect{x - 9, y - 7, 18, 14}, 4, fg)
		c.box(rect{x - 7, y - 5, 14, 10}, 2, bg)
		c.box(rect{x - 3, y - 1, 13, 9}, 3, bg)
		c.box(rect{x - 1, y + 1, 11, 7}, 2, fg)
		c.text(rect{b.x + 35, b.y, b.w - 40, b.h}, c.label(id), 14, fg, left)
	case id >= idHome && id <= idSettings:
		c.box(b, 0, white)
		bg, fg := white, body
		if hot {
			bg = backdrop
		}
		if c.page == page(id-idHome) || pressed {
			bg, fg = selectedFill, blueText
		}
		c.box(b, controlRadius, bg)
		c.icon([3]string{"grid", "tag", "sliders"}[id-idHome], b.x+22, b.y+18, fg)
		c.text(rect{b.x + 39, b.y, b.w - 42, b.h}, controls[id].label, 14, fg, left)
	default:
		bg := white
		if id == idCheckUpdate || id == idSync || id == idPriceCurrency || id == idPriceBack || id == idTierPrev || id == idTierNext {
			bg = backdrop
		}
		c.box(b, 0, bg)
		fg := ink
		if id == idQuery || id == idSync || id == idSave {
			fill := ink
			if hot {
				fill = 0x383838
			}
			if pressed {
				fill = 0x090909
			}
			if !c.enabled(id) {
				fill = disabledInk
			}
			c.box(b, b.h/2, fill)
			fg = white
		} else {
			fill := white
			if hot && c.enabled(id) {
				fill = backdrop
			}
			if pressed {
				fill = pale
			}
			c.frame(b, controlRadius, border, fill)
			if !c.enabled(id) {
				fg = disabledInk
			}
		}
		if id == idQuery || id == idSync {
			c.icon("refresh", b.x+25, b.y+b.h/2, white)
			c.text(rect{b.x + 36, b.y, b.w - 49, b.h}, c.label(id), -14, fg, center)
		} else {
			c.text(b, c.label(id), -14, fg, center)
		}
	}
	if focused {
		accent := blue
		if id == idSave || id == idQuery || id == idSync {
			accent = white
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
	case "bolt", "priorityBolt":
		points := [...]int{x + 2, y - 9, x - 7, y + 1, x - 1, y + 1, x - 2, y + 9, x + 7, y - 2, x + 1, y - 2, x + 2, y - 9}
		if name == "priorityBolt" {
			col = fastBlue
			c.shape(col, 0, points[:]...)
		}
		c.shape(col, 1.5, points[:]...)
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

// 本地速度只读取本轮测量。跨轮历史和服务端回执都不能代填当前读数。
func speedMetric(s codexstats.Snapshot) metric {
	m := metric{title: "本地输出速度", value: "—", caption: "等待本轮计时和用量"}
	if !s.HasTPS || !validTPS(s.TPS) {
		if s.IsFinished() {
			m.caption = "本轮计时或用量不足"
		}
		return m
	}
	m.value, m.unit = tpsText(s.TPS), " TPS"
	switch {
	case s.IsFinished():
		m.caption = "本轮最终值"
	case s.TPSHeld:
		m.value = "~" + m.value
		m.caption = "保持上次值"
	default:
		m.caption = "本轮生成中"
	}
	if !s.SpeedAt.IsZero() {
		m.caption += "  " + s.SpeedAt.Local().Format("15:04:05")
	}
	return m
}

func metrics(s codexstats.Snapshot) [3]metric {
	m := [3]metric{
		{title: "上下文占用", value: "—", caption: "等待上下文记录"},
		speedMetric(s),
		{title: "缓存命中率", value: "—", caption: "等待输入缓存记录"},
	}
	if s.HasContext && s.ContextWindow > 0 {
		m[0].value, m[0].percent = metricPercent(s.ContextUsed, s.ContextWindow)
		m[0].unit = "%"
		m[0].caption = tokens(s.ContextUsed) + " / " + tokens(s.ContextWindow) + " tokens"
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
	arrow := disabledInk
	icon := [3]string{"layers", "bolt", "cache"}[i]
	if id == idSpeed && c.fast.card {
		line := color(0xb5d7ff)
		if hot {
			line = fastBlue
		}
		c.frame(b, cardRadius, line, fastPaper)
		c.fastField(rect{x + 133, b.y + 7, 113, b.h - 14}, len(fastRays), 1.16,
			rect{x + 20, 229, c.widthOf(m.caption, 13, false) + 3, 19})
		icon = "priorityBolt"
	} else if hot {
		c.frame(b, cardRadius, blue, backdrop)
		arrow = blue
	} else {
		c.card(b)
	}
	c.shape(arrow, 1.45, x+226, 143, x+234, 143, x+234, 151)
	c.shape(arrow, 1.45, x+224, 153, x+234, 143)
	c.icon(icon, x+29, 155, body)
	c.text(rect{x + 48, 141, 174, 28}, m.title, 14, body, left)
	size := -33
	if id == idSpeed {
		size = c.fitNumber(m.value, size, 109-c.widthOf(m.unit, 15, true))
	} else if c.widthOf(m.value, size, true) > 89 {
		size = -31
	}
	c.number(rect{x + 19, 169, 119, 51}, m.value, size, ink, left)
	width := c.widthOf(m.value, size, true)
	c.number(rect{x + 21 + width, 183, 48, 31}, m.unit, 15, subtle, left)
	c.text(rect{x + 20, 224, 215, 29}, m.caption, 13, subtle, left)
	switch i {
	case 0:
		c.arc(x+196, 192, 29, 0, 360, 5, pale)
		c.arc(x+196, 192, 29, -90, m.percent*3.6, 5, blue)
	case 1:
		c.sparkline(rect{x + 159, 175, 72, 37}, s.History, c.fast.card)
	case 2:
		for j := 0; j < 10; j++ {
			bar := rect{x + 157 + j*8, 177, 4, 34}
			c.box(bar, 2, pale)
			fill := int(math.Round(min(1, max(0, m.percent/10-float64(j))) * float64(bar.h)))
			if fill > 0 {
				c.box(rect{bar.x, bar.y + bar.h - fill, bar.w, fill}, 2, ink)
			}
		}
	}
}

func (c *canvas) sparkline(b rect, samples []float64, fast bool) {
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
	if fast {
		c.shape(fastPaper, 4, pts...)
		c.shape(fastBlue, 1.9, pts...)
	} else {
		c.shape(pale, 0, append(pts, b.x+b.w, b.y+b.h+5, b.x, b.y+b.h+5)...)
		c.shape(ink, 1.7, pts...)
	}
	c.dot(b.x+b.w, endY, 4, white)
	c.dot(b.x+b.w, endY, 3, blue)
}

func (c *canvas) drawQuota() {
	c.box(controls[idQuota].bounds, 0, white)
	rows, status := c.reading.displayed(c.quotaAmounts)
	if c.request.cancel == nil {
		c.drawPerformance(c.reading.performance)
	}
	switch {
	case c.request.cancel != nil:
		c.empty(432, "正在查询额度", "连接 CPA 服务器，等待最新读数。", false)
	case c.banked.phase == bankedRecheck:
		c.empty(405, "正在刷新额度", "等待服务器确认当前剩余额度。", false)
	case status == panelNoMonetary:
		c.empty(405, panelNoMonetary, "当前 Key 没有金额上限，仍可能受 Token、请求次数或并发限制。", false)
	case status == panelUpgrade:
		c.empty(405, "暂时无法显示额度", status, true)
	case status != "":
		c.empty(432, "暂时无法显示额度", status, true)
	case !c.configured():
		c.empty(432, "连接你的 CPA 服务", "点击「查询额度」，填写服务器地址和插件 Key。", false)
	case len(rows) == 0:
		c.empty(432, "尚未查询额度", "点击「查询额度」，查看当前 Key 的可用额度。", false)
	case c.reading.metered():
		c.text(rect{53, 369, 697, 26}, "当前 Key 未设限额  ·  仅含已结算金额，单位为美元。", 14, subtle, left)
		c.text(rect{53, 402, 121, 52}, "累计花费", -19, body, left)
		c.number(rect{167, 397, 593, 58}, rows[0].Value, -36, ink, left)
	default:
		for i, row := range rows {
			c.drawQuotaRow(i, len(rows), row.Label, row.Value)
		}
	}
}

func (c *canvas) drawPerformance(p performanceReading) {
	if p == (performanceReading{}) {
		return
	}
	c.box(rect{50, 471, 744, 1}, 0, pale)
	c.text(rect{50, 475, 142, 37}, performanceTitle+"请求", 14, body, left)
	c.box(rect{197, 485, 1, 17}, 0, border)
	if p.status != "" {
		c.text(rect{216, 475, 578, 37}, p.status, 14, subtle, left)
		return
	}
	c.number(rect{216, 475, 106, 37}, p.tps+" TPS", -16, blueText, left)
	c.text(rect{330, 475, 35, 37}, "输出", 14, body, left)
	c.performanceValue(rect{367, 475, 129, 37}, p.output+" Token")
	c.text(rect{502, 475, 35, 37}, "生成", 14, body, left)
	c.performanceValue(rect{539, 475, 88, 37}, p.generation)
	c.text(rect{635, 475, 65, 37}, "首字延迟", 14, body, left)
	c.performanceValue(rect{700, 475, 94, 37}, p.ttft)
}

func (c *canvas) performanceValue(b rect, value string) {
	size := 14
	for size > 12 && c.widthOf(value, -size, true) > b.w {
		size--
	}
	// 极长读数优先保留数量级和单位。辅助功能名称始终包含完整原值。
	if c.widthOf(value, -size, true) > b.w {
		number, unit, _ := strings.Cut(value, " ")
		if n, err := strconv.ParseFloat(strings.ReplaceAll(number, ",", ""), 64); err == nil {
			value = fmt.Sprintf("%.3g %s", n, unit)
		}
	}
	c.number(b, value, -size, ink, left)
}

func (c *canvas) drawQuotaRow(i, count int, label, value string) {
	ratio := c.reading.rows[i].Value
	hasRatio := strings.HasSuffix(ratio, "%")
	p, tone := 0.0, ink
	if hasRatio {
		p = barPercent(ratio)
		tone = c.quotaPercentColor(i, p)
		if p <= 30 && c.widthOf(label+" · 偏低", 14, false) <= 115 {
			label += " · 偏低"
		}
	}
	if count == 1 {
		c.text(rect{53, 390, 250, 43}, label, -20, ink, left)
		c.drawQuotaValue(rect{306, 383, 485, 56}, value, 32, -19, tone)
		if hasRatio {
			c.bar(rect{53, 444, 738, 12}, p, tone)
		}
		return
	}

	// Reserve space for the exact balance in both modes so toggling never shifts the progress bar.
	amountWidth := 0
	if i < len(c.reading.amountRows) && strings.HasPrefix(c.reading.amountRows[i].Value, "$") {
		amountWidth = c.widthOf(c.reading.amountRows[i].Value, -17, true) + 2
	}
	labelBox, barBox, valueBox := quotaRowBoxes(i, count, amountWidth)
	c.text(labelBox, label, 14, body, left)
	if hasRatio {
		c.bar(barBox, p, tone)
		if strings.HasSuffix(value, "%") && c.widthOf(value, -17, true) > 75 {
			value = fmt.Sprintf("%.1f%%", p)
		}
	}
	c.drawQuotaValue(valueBox, value, 17, 14, tone)
}

func (c *canvas) drawQuotaValue(b rect, value string, size, fallbackSize int, tone color) {
	if !strings.HasPrefix(value, "$") && !strings.HasSuffix(value, "%") {
		c.text(b, value, fallbackSize, subtle, right)
		return
	}
	for size > 12 && c.widthOf(value, -size, true) > b.w {
		size--
	}
	c.number(b, value, -size, tone, right)
}

func (c *canvas) quotaPercentColor(i int, pct float64) color {
	// A positive v2 balance may truncate to 0.0%; don't color it as exhausted.
	if pct == 0 && c.reading.monetaryPercent && i < len(c.reading.amountRows) {
		value := c.reading.amountRows[i].Value
		if strings.HasPrefix(value, "$") && strings.Trim(value[1:], "0.") != "" {
			return ink
		}
	}
	return quotaColor(pct)
}

func quotaColor(p float64) color {
	if p <= 10 {
		return red
	}
	return ink
}

func (c *canvas) bar(b rect, percent float64, fill color) {
	// 行高和起点可能落在半像素上，轨道厚度只由设计高度决定。
	p := c.pixelBounds(b)
	p.h = c.px(b.h)
	c.fillPixels(p, p.h, pale.argb())
	if percent > 0 {
		p.w = max(1, int(math.Round(float64(p.w)*min(percent, 100)/100)))
		c.fillPixels(p, min(p.w, p.h), fill.argb())
	}
}

func (c *canvas) empty(y int, title, detail string, warning bool) {
	c.dot(250, y, 26, backdrop)
	if warning {
		c.arc(250, y, 12, 0, 360, 1.8, red)
		c.shape(red, 2, 250, y-5, 250, y+1)
		c.dot(250, y+5, 1, red)
	} else {
		c.icon("wallet", 250, y, body)
	}
	c.text(rect{306, y - 30, 473, 28}, title, -17, ink, left)
	c.write(rect{306, y + 6, 474, 50}, detail, 14, subtle, left, false, true)
}
