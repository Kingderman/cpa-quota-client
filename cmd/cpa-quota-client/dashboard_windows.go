package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/Kingderman/cpa-quota-client/internal/codexstats"
)

func (c *canvas) drawPage() {
	if c.mini() {
		c.miniPage()
		return
	}
	c.box(rect{0, 0, pageWidth, pageHeight}, 0, white)
	if c.page != overview || c.inspect == nil {
		c.appMark(41, 34)
		c.text(rect{66, 13, 210, 42}, title, -titleSize, ink, left)
	}
	c.box(rect{0, 68, pageWidth, 1}, 0, pale)
	switch c.page {
	case overview:
		if c.inspect != nil {
			c.drawMetricPage()
			return
		}
		if !c.fullList() {
			c.drawAccount()
		}
		if c.listing() {
			if c.tableTop() > 69 {
				c.box(rect{32, c.tableTop(), 780, 1}, 0, pale)
			}
			c.drawSessionTable()
		} else {
			c.box(rect{32, 394, 780, 1}, 0, pale)
			c.text(rect{32, 404, 215, 36}, "本机会话", -15, ink, left)
			if c.fast.card {
				c.fastBackdrop(fastSessionBounds(), overviewTrend(), false)
			}
		}
		if c.hint != "" {
			c.text(rect{32, 548, 780, 18}, c.hint, captionSize, blueText, left)
		}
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
	state := buttonState{hot: hot, pressed: pressed, disabled: !c.enabled(id)}
	g := c.segments(id)
	switch {
	case g.first != 0:
		c.drawSegment(g, id, b, state)
	case id == idSessionPick:
		c.taskButton(b, hot || pressed)
	case id == idSpeed || id == idCache:
		c.drawMetricCard(id, b, hot || pressed)
	case id == idTrend:
		c.drawHistory()
	case id == idBreakdown:
		c.drawBreakdown()
	case isSessionRow(id):
		c.drawSessionRow(id-idSessionRow, b, hot || pressed)
	case id == idUpdateStatus:
		c.drawUpdateStatus(b)
	case id == idQuota:
		if c.mini() {
			c.miniQuota(b)
		} else {
			c.drawQuota(b)
		}
	case id == idBankedRedeem:
		c.drawResetButton(b, state)
	case id == idVoucher:
		c.drawVoucherButton(b, state)
	case id == idPriceInfo:
		c.drawPriceInfo()
	case isPriceStar(id):
		c.drawPriceStar(id-idPriceStar, b, hot || pressed)
	case id >= idPriceRow:
		c.drawPriceRow(id-idPriceRow, b, hot || pressed)
	case id >= idRemember && id <= idStartup:
		c.drawToggle(id, b, hot || pressed)
	default:
		c.actionButton(id, b, state)
	}
	if focused {
		accent := blue
		if id == idSave || id == idQuery && b.w > controlHeight || id == idSync || id == idBankedRedeem {
			accent = white
		}
		c.focusMark(b, accent)
	}
}

func (c *canvas) actionButton(id int, b rect, state buttonState) {
	style := secondaryButton
	label, symbol := c.label(id), ""
	switch id {
	case idQuery, idSync:
		style, symbol = primaryButton, "refresh"
		if !c.configured() {
			symbol = "link"
		}
		if id == idQuery && b.w == controlHeight {
			style, label = quietButton, ""
		}
	case idSave:
		style = primaryButton
	case idMore:
		style, label, symbol = quietButton, "", "more"
	case idMode:
		style, label, symbol = quietButton, "", "collapse"
		if c.mini() {
			style, label, symbol = quietButton, "", "expand"
		}
	case idFloat:
		style, label, symbol = quietButton, "", "float"
		if c.floatVisible() {
			style = activeButton
		}
	case idStats:
		style, label = quietButton, "会话详情"
	case idMetricBack, idPriceBack:
		symbol = "left"
	case idSessionBack:
		style = quietButton
	case idSessionPrev, idSessionNext:
		style, label, symbol = quietButton, "", "left"
		if id == idSessionNext {
			symbol = "right"
		}
	case idSessionExpand:
		style, symbol = quietButton, "down"
		if c.fullList() {
			symbol = "up"
		}
	}
	c.button(b, white, style, state, label, symbol)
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

func (c *canvas) drawMetricCard(id int, b rect, hot bool) {
	if c.mini() {
		c.miniMetric(id, b, hot)
		return
	}
	c.box(b, 0, white)
	item, _ := c.currentTask()
	m := metrics(item.Snapshot)[id-idStats]
	arrow := subtle
	if c.fast.card {
		c.fastBackdrop(fastSessionBounds(), overviewTrend(), false)
		if hot {
			arrow = blue
		}
	} else if hot {
		c.starLights(b).fadeBand(backdrop)
	}
	y := b.y + b.h/2
	if id == idCache {
		c.text(rect{b.x + 14, b.y, 96, b.h}, m.title, labelSize, body, left)
		c.number(rect{b.x + 106, b.y, 74, b.h}, m.value+m.unit, -16, ink, right)
	} else {
		x := b.x + 14
		if c.fast.card {
			c.icon("priorityBolt", b.x+29, y, fastBlue)
			x += 29
		}
		c.text(rect{x, b.y, 69, b.h}, "输出速度", labelSize, body, left)
		if len(item.History) > 0 {
			c.sparkline(overviewTrend(), item.History)
		}
		v := m.value + m.unit
		c.number(rect{b.x + 186, b.y, 88, b.h}, v, c.fitNumber(v, -16, 87), ink, right)
	}
	c.icon("right", b.x+b.w-23, y, arrow)
}

func (c *canvas) sparkline(b rect, samples []float64) {
	if len(samples) < 2 {
		x, y := b.x+b.w, b.y+b.h/2
		c.shape(border, 1.5, b.x, y, x, y)
		if len(samples) == 1 {
			c.dot(x, y, 3, blue)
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
	c.shape(blue, 1.7, pts...)
	c.dot(b.x+b.w, endY, 4, white)
	c.dot(b.x+b.w, endY, 3, blue)
}

// 标题、刷新和重置都属于当前 Key，切换本地项目不会改变它们的含义。
func (c *canvas) drawAccount() {
	query := c.controlBounds(idQuery)
	label, _, _ := c.balanceText()
	c.text(rect{32, query.y, 140, query.h}, label, -16, ink, left)
	if msg, tone := c.voucherMessage(); msg != "" {
		c.text(rect{359, query.y, 313, query.h}, msg, captionSize, tone, right)
	} else if !c.reading.updated.IsZero() && !c.quotaLoading() && c.banked.phase != bankedRecheck {
		if c.shown(idVoucher) && !c.enabled(idBankedRedeem) && !c.banked.confirming {
			c.text(rect{360, query.y, 133, query.h}, c.bankedDetail(), 12, subtle, right)
		}
		c.text(rect{500, query.y, 172, query.h}, "上次查询  "+sampleTime(c.reading.updated), captionSize, subtle, right)
	}
	if !c.configured() && c.listing() {
		c.box(rect{32, 290, 780, 1}, 0, pale)
		return
	}
	y := c.controlBounds(idBankedStatus).y
	if !c.quotaLoading() && c.banked.phase != bankedRecheck {
		if c.reading.totalLimit != "" {
			x := 32
			for _, pair := range [][2]string{{"总额度", c.reading.totalLimit}, {"已占用", c.reading.occupied}} {
				c.text(rect{x, y, 49, 36}, pair[0], labelSize, body, left)
				size := c.fitNumber(pair[1], -16, 144)
				c.number(rect{x + 54, y, 146, 36}, pair[1], size, ink, left)
				x += 54 + c.widthOf(pair[1], size, true) + 26
			}
		} else if c.reading.metered() {
			c.text(rect{32, y, 440, 36}, "按量计费，显示已结算金额", labelSize, body, left)
		}
	}
	if !c.shown(idVoucher) && c.shown(idBankedRedeem) && (c.banked.notice != "" || !c.enabled(idBankedRedeem)) && !c.banked.confirming {
		tone := subtle
		if c.banked.notice != "" && c.banked.notice != "已重置额度" {
			tone = red
		}
		c.text(rect{484, y, 126, controlHeight}, c.bankedDetail(), 12, tone, right)
	}
	c.requestSummary(y+46, c.reading.performance)
}

func (c *canvas) drawQuota(b rect) {
	c.box(b, 0, white)
	rows, status := c.reading.displayed(c.quotaAmounts)
	switch {
	case c.quotaLoading():
		c.accountMessage(b, "正在查询…", "", false)
	case c.banked.phase == bankedRecheck:
		c.accountMessage(b, "正在刷新…", "等待服务器确认剩余额度", false)
	case status == panelNoMonetary:
		c.accountMessage(b, panelNoMonetary, "当前 Key 仍可能受 Token、请求次数或并发限制", false)
	case status != "":
		c.accountMessage(b, "查询失败", status, true)
	case !c.configured():
		c.accountMessage(b, "尚未连接服务", "填写 CPA 服务器地址和插件 Key 后即可查询额度", false)
	case len(rows) == 0:
		c.accountMessage(b, "尚未查询", "点击「查询额度」获取当前 Key 的余额和最近请求", false)
	case c.reading.tiered() && !(c.motion != nil && c.motion.reset != nil && c.motion.reset.showTotal):
		for i, row := range rows {
			c.drawQuotaRow(i, len(rows), row.Label, row.Value, b.y-controls[idQuota].bounds.y)
		}
	default:
		_, value, pct := c.balanceText()
		if value == "" {
			c.accountMessage(b, "余额暂不可用", "服务器没有返回可用的金额或比例", false)
			return
		}
		// 百分比单独返回时用作主读数，不能据此倒算美元。
		if strings.HasSuffix(value, "%") {
			pct = value
		}
		size := c.fitNumber(value, -52, 610)
		c.quotaNumber(rect{30, b.y, 618, 71}, value, size, ink, left)
		if pct != "" {
			ratio := barPercent(pct)
			tone := blue
			if c.totalPercentColor(ratio) == red {
				tone = red
			}
			if value != pct {
				if ratio == 0 && tone != red {
					pct = "<0.1%"
				}
				c.quotaNumber(rect{655, b.y + 20, 157, 40}, pct, c.fitNumber(pct, -22, 155), tone, right)
			}
			c.balanceBar(b, ratio, tone)
		} else if c.motion != nil && c.motion.reset != nil && c.motion.reset.lightOnly {
			c.balanceBar(b, 0, blue)
		}
	}
}

func (c *canvas) accountMessage(b rect, title, detail string, warning bool) {
	col := ink
	if warning {
		col = red
	}
	c.text(rect{32, b.y + 2, 745, 42}, title, -23, col, left)
	c.write(rect{32, b.y + 44, 750, b.h - 44}, detail, labelSize, body, left, false, true)
}

func (c *canvas) requestSummary(top int, p performanceReading) {
	c.box(rect{32, top, 780, 1}, 0, pale)
	compact := c.listing()
	y := top + 6
	if compact {
		y = top + 2
	}
	c.text(rect{32, y, 350, 29}, "服务端最近请求", -15, ink, left)
	if c.quotaLoading() || c.banked.phase == bankedRecheck {
		p = performanceReading{status: "等待额度更新…"}
	} else if p == (performanceReading{}) {
		p.status = "查询额度后显示最近一次成功请求的统计"
	}
	if p.status != "" {
		c.text(rect{32, y + 31, 760, 28}, p.status, labelSize, subtle, left)
		return
	}
	for i, item := range []struct{ label, value string }{
		{"输出量", p.output + " Token"}, {"首字延迟", p.ttft}, {"生成耗时", p.generation}, {"输出速度", p.tps + " TPS"},
	} {
		x := 32 + i*200
		if compact {
			c.text(rect{x, y + 29, 62, 28}, item.label, captionSize, body, left)
			c.performanceValue(rect{x + 62, y + 29, 122, 28}, item.value)
		} else {
			c.text(rect{x, y + 32, 180, 23}, item.label, labelSize, body, left)
			c.number(rect{x, y + 54, 180, 35}, item.value, c.fitNumber(item.value, -22, 178), ink, left)
		}
	}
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

func (c *canvas) drawQuotaRow(i, count int, label, value string, dy int) {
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
		c.text(rect{53, 390 + dy, 250, 43}, label, -20, ink, left)
		c.drawQuotaValue(rect{306, 383 + dy, 485, 56}, value, 32, -19, tone)
		if hasRatio {
			fill := blue
			if tone == red {
				fill = red
			}
			c.bar(rect{53, 444 + dy, 738, 7}, p, fill)
		}
		return
	}

	// 为精确金额预留空间，切换单位时进度条位置保持不变。
	amountWidth := 0
	if i < len(c.reading.amountRows) && strings.HasPrefix(c.reading.amountRows[i].Value, "$") {
		amountWidth = c.widthOf(c.reading.amountRows[i].Value, -17, true) + 2
	}
	labelBox, barBox, valueBox := quotaRowBoxes(i, count, amountWidth)
	labelBox.y += dy
	barBox.y += dy
	valueBox.y += dy
	c.text(labelBox, label, 14, body, left)
	if hasRatio {
		if tone == ink {
			c.bar(barBox, p, blue)
		} else {
			c.bar(barBox, p, tone)
		}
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

func (c *canvas) totalPercentColor(pct float64) color {
	for i, row := range c.reading.rows {
		if row.Label == "总额度剩余" {
			return c.quotaPercentColor(i, pct)
		}
	}
	return quotaColor(pct)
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
		c.icon("warning", 250, y, red)
	} else {
		c.symbol("wallet", 250, y, body, backdrop)
	}
	c.text(rect{306, y - 30, 473, 28}, title, -17, ink, left)
	c.write(rect{306, y + 6, 474, 50}, detail, 14, subtle, left, false, true)
}
