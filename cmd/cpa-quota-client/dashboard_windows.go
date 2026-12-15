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
	if c.page != overview {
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
		if c.listing() {
			c.drawSessionTable()
		} else {
			c.box(rect{32, 225, 780, 1}, 0, pale)
		}
		if !c.fullList() {
			c.box(rect{32, 292, 780, 1}, 0, pale)
			c.balanceRow()
		}
		if c.hint != "" {
			c.text(rect{32, 515, 470, 34}, c.hint, captionSize, blueText, left)
		} else if !c.fullList() && !c.reading.updated.IsZero() {
			c.text(rect{32, 515, 470, 34}, "上次查询  "+sampleTime(c.reading.updated), captionSize, subtle, left)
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
			c.drawQuota()
		}
	case id == idBankedStatus:
		c.drawBankedResetStatus(b)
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
		if id == idSave || id == idQuery && b.w > controlHeight || id == idSync {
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
	item, ok := c.currentTask()
	m := metrics(item.Snapshot)[id-idStats]
	if hot {
		c.box(b, controlRadius, backdrop)
	}
	if id == idCache {
		c.text(rect{32, b.y, 110, b.h}, m.title, 16, body, left)
		if m.unit != "" {
			c.number(rect{148, b.y, 398, b.h}, strings.TrimPrefix(m.caption, "命中 "), labelSize, subtle, left)
		}
		c.number(rect{565, b.y, 198, b.h}, m.value+m.unit, -24, ink, right)
		c.icon("right", 800, b.y+b.h/2, subtle)
		return
	}
	x, y := b.x+16, b.y+30
	if c.fast.card {
		c.icon("priorityBolt", b.x+29, y, fastBlue)
		x += 30
	}
	c.text(rect{x, y - 15, 125, 30}, "输出速度", 16, body, left)
	size := c.fitNumber(m.value, -52, 230)
	w := c.widthOf(m.value, size, true)
	c.number(rect{30, b.y + 38, w + 4, 64}, m.value, size, ink, left)
	c.number(rect{39 + w, b.y + 57, 66, 40}, m.unit, 18, body, left)
	status := m.caption
	if ok && item.Model != "" {
		status = item.Model + "  ·  " + status
	}
	c.text(rect{32, b.y + 104, 322, 26}, status, labelSize, subtle, left)
	if len(item.History) > 0 {
		c.sparkline(rect{368, b.y + 31, 428, 79}, item.History, c.fast.card)
	}
}

func (c *canvas) sparkline(b rect, samples []float64, fast bool) {
	if len(samples) < 2 {
		c.shape(border, 1.5, b.x, b.y+b.h/2, b.x+b.w, b.y+b.h/2)
		if len(samples) == 1 {
			if fast {
				c.fastPulse(b.x+b.w, b.y+b.h/2, 8)
			}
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
	c.shape(blue, 1.7, pts...)
	if fast {
		c.fastPulse(b.x+b.w, endY, 8)
	}
	c.dot(b.x+b.w, endY, 4, white)
	c.dot(b.x+b.w, endY, 3, blue)
}

// 同一行只保留一项余额。旧服务器的分档读数仍在下方独立排列。
func (c *canvas) balanceRow() {
	label, value, pct := c.balanceText()
	c.text(rect{32, 294, 112, 60}, label, 16, body, left)
	if !c.reading.totalOnly() && !c.reading.metered() || value == "" {
		return
	}
	if pct != "" {
		tone := subtle
		if c.quotaPercentColor(0, barPercent(pct)) == red {
			tone = red
		}
		c.number(rect{148, 294, 142, 60}, pct, labelSize, tone, left)
	} else if c.reading.metered() {
		c.text(rect{148, 294, 262, 60}, "按量计费，已结算金额", labelSize, subtle, left)
	}
	c.number(rect{412, 294, 351, 60}, value, c.fitNumber(value, -24, 347), ink, right)
}

func (c *canvas) drawQuota() {
	c.box(controls[idQuota].bounds, 0, white)
	rows, status := c.reading.displayed(c.quotaAmounts)
	if c.request.cancel == nil && c.banked.phase != bankedRecheck && status == "" && (c.reading.totalOnly() || c.reading.metered()) {
		_, value, _ := c.balanceText()
		if value == "" {
			c.text(rect{32, 364, 700, 35}, "暂无可用余额", 16, body, left)
		} else {
			c.requestSummary(c.reading.performance)
		}
		return
	}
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
		c.empty(432, "连接你的 CPA 服务", "点击「连接服务」，填写服务器地址和插件 Key。", false)
	case len(rows) == 0:
		c.empty(432, "尚未查询额度", "点击「查询额度」，查看当前 Key 的可用额度。", false)
	default:
		for i, row := range rows {
			c.drawQuotaRow(i, len(rows), row.Label, row.Value)
		}
	}
}

func (c *canvas) requestSummary(p performanceReading) {
	if p == (performanceReading{}) {
		return
	}
	c.box(rect{32, 356, 780, 1}, 0, pale)
	c.text(rect{32, 371, 477, 34}, "服务端最近请求", -15, ink, left)
	if p.status != "" {
		c.text(rect{32, 414, 740, 36}, p.status, labelSize, body, left)
		return
	}
	for i, item := range []struct{ label, value string }{
		{"输出速度", p.tps + " TPS"}, {"输出量", p.output + " Token"}, {"生成耗时", p.generation}, {"首字延迟", p.ttft},
	} {
		x := 32 + i*200
		c.text(rect{x, 413, 176, 26}, item.label, labelSize, body, left)
		c.number(rect{x, 442, 178, 38}, item.value, c.fitNumber(item.value, -21, 175), ink, left)
	}
}

func (c *canvas) drawPerformance(p performanceReading) {
	if p == (performanceReading{}) {
		return
	}
	c.box(rect{42, 471, 760, 1}, 0, pale)
	c.text(rect{50, 475, 142, 37}, "服务端最近请求", labelSize, body, left)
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
			fill := blue
			if tone == red {
				fill = red
			}
			c.bar(rect{53, 444, 738, 7}, p, fill)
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
