package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/Kingderman/cpa-quota-client/internal/codexstats"
)

const (
	cardRadius    = 19
	controlRadius = 12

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
	first, last := c.controlBounds(start), c.controlBounds(end)
	track := rect{first.x, first.y, last.x + last.w - first.x, first.h}
	c.box(track, track.h/2, pale)
	if tr, ok := c.transitions[start]; ok {
		p := tr.value
		r := first
		r.x += int(math.Round(float64(last.x-first.x) * p))
		r.w += int(math.Round(float64(last.w-first.w) * p))
		c.frame(r.inset(2), r.h/2, border, white)
	} else if selected {
		c.frame(b.inset(2), b.h/2, border, white)
	} else if hot {
		c.box(b.inset(3), b.h/2, backdrop)
	}
	if selected {
		return ink
	}
	return body
}

func (c *canvas) drawPage() {
	if c.mini() {
		c.miniPage()
		return
	}
	c.box(rect{0, 0, pageWidth, pageHeight}, 0, backdrop)
	c.box(rect{0, 0, pageWidth, 68}, 0, white)
	c.box(rect{0, 68, pageWidth, 1}, 0, pale)
	c.appMark(41, 34)
	c.text(rect{66, 13, 210, 42}, title, -17, ink, left)
	switch c.page {
	case overview:
		if c.inspect != nil {
			c.drawMetricPage()
			return
		}
		c.drawSessionHeader()
		if !c.fullList() {
			c.card(rect{26, 290, 792, 232})
			c.text(rect{49, 300, 139, 28}, "剩余额度", -18, ink, left)
			moment := "手动查询"
			if !c.reading.updated.IsZero() {
				moment = sampleTime(c.reading.updated)
			}
			c.text(rect{50, 327, 138, 19}, moment, 12, subtle, left)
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
	case id == idSessionPick:
		c.taskButton(b, hot || pressed)
	case id == idMore || id == idMode || id == idFloat:
		c.windowButton(id, b, hot || pressed)
	case id >= idMotionAuto && id <= idMotionOff:
		c.box(b, 0, white)
		fg := c.segment(b, idMotionAuto, idMotionOff, c.motionDraft == id-idMotionAuto, hot || pressed)
		c.text(b, controls[id].label, -13, fg, center)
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
		if c.mini() {
			c.miniQuota(b)
		} else {
			c.drawQuota()
		}
	case id == idBankedStatus:
		c.drawBankedResetStatus(b)
	case id == idBankedRedeem:
		c.drawBankedResetButton(b, hot, pressed)
	case id == idQuotaPercent || id == idQuotaAmount:
		c.box(b, 0, white)
		selected := (id == idQuotaAmount) == c.quotaAmounts
		fg := c.segment(b, idQuotaPercent, idQuotaAmount, selected, hot || pressed)
		c.text(b, controls[id].label, -13, fg, center)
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
	case id >= idHome && id <= idSettings:
		c.box(b, 0, white)
		fg, size := body, 14
		if hot || pressed {
			c.box(b, b.h/2, backdrop)
		}
		if c.page == page(id-idHome) {
			fg, size = ink, -14
			c.box(b, b.h/2, pale)
		}
		c.text(b, controls[id].label, size, fg, center)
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
			label := c.label(id)
			x := b.x + (b.w-c.widthOf(label, -14, false)-23)/2
			icon := "refresh"
			if !c.configured() {
				icon = "link"
			}
			c.icon(icon, x+8, b.y+b.h/2, white)
			c.text(rect{x + 22, b.y, b.x + b.w - x - 24, b.h}, label, -14, fg, left)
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
	case "link":
		c.shape(col, 1.7, x-1, y-6, x+6, y-6, x+6, y+1)
		c.shape(col, 1.7, x-6, y+6, x+6, y-6)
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
		c.arc(x, y, 7, 10, 316, 1.7, col)
		c.shape(col, 1.7, x+2, y-3, x+7, y-3, x+7, y-8)
	case "wallet":
		c.box(rect{x - 10, y - 8, 20, 16}, 4, col)
		c.box(rect{x - 8, y - 6, 16, 12}, 2, white)
		c.box(rect{x + 1, y - 3, 10, 7}, 2, col)
		c.dot(x+4, y, 1, white)
	case "shield":
		c.shape(col, 1.45, x, y-7, x+6, y-5, x+5, y+3, x, y+7, x-5, y+3, x-6, y-5, x, y-7)
		c.shape(col, 1.45, x-2, y, x, y+2, x+3, y-2)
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
		c.arc(x, y, 8, 0, 360, 1.6, col)
		c.shape(col, 1.7, x-4, y, x-1, y+3, x+4, y-3)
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

func (c *canvas) appMark(x, y int) {
	c.box(rect{x - 15, y - 15, 30, 30}, 9, ink)
	for i, h := range []int{6, 11, 16} {
		c.shape(white, 3, x-6+i*6, y+7, x-6+i*6, y+7-h)
	}
}

func (c *canvas) windowButton(id int, b rect, hot bool) {
	c.box(b, 0, white)
	x, y := b.x+b.w/2, b.y+b.h/2
	fill, fg := white, ink
	if hot {
		fill = pale
	}
	if id == idFloat && c.floatVisible() {
		fill, fg = selectedFill, blueText
	}
	if id == idMore {
		c.box(b, b.h/2, fill)
		for _, dx := range []int{-6, 0, 6} {
			c.dot(x+dx, y, 2, fg)
		}
		return
	}
	if id == idMode && c.mini() {
		c.box(b, b.h/2, fill)
		c.text(rect{b.x, b.y, b.w - 24, b.h}, "展开详情", -14, ink, right)
		c.shape(ink, 1.6, b.x+b.w-15, y-4, b.x+b.w-11, y, b.x+b.w-15, y+4)
		return
	}
	if c.mini() {
		c.box(b, b.h/2, fill)
	} else {
		c.frame(b, b.h/2, border, fill)
		x = b.x + 22
		label := "悬浮窗"
		if id == idMode {
			label = "小窗"
		}
		c.text(rect{b.x + 39, b.y, b.w - 40, b.h}, label, 14, fg, left)
	}
	// 内外轮廓用同一物理像素宽度内缩，避免分数缩放时左右边厚度不同。
	outer := c.pixelBounds(rect{x - 10, y - 8, 20, 16})
	stroke := max(1, (c.dpi*17+480)/960)
	c.fillPixels(outer, c.px(8), fg.argb())
	c.fillPixels(outer.inset(stroke), c.px(8)-2*stroke, fill.argb())
	if id == idFloat {
		c.box(rect{x, y, 6, 4}, 1, fg)
	} else {
		c.shape(fg, 1.6, x-3, y-6, x-3, y+6)
	}
}

func (c *canvas) drawMetricCard(id int, b rect, hot bool) {
	mini := c.mini()
	bg := backdrop
	if mini {
		bg = white
	}
	c.box(b, 0, bg)
	if id == idStats {
		fill := white
		if hot {
			fill = selectedFill
		}
		c.frame(b, 16, border, fill)
		c.text(rect{b.x + 13, b.y, b.w - 32, b.h}, "会话详情", 14, ink, left)
		c.shape(body, 1.5, b.x+91, b.y+12, b.x+95, b.y+16, b.x+91, b.y+20)
		return
	}
	item, _ := c.currentTask()
	m := metrics(item.Snapshot)[id-idStats]
	speed := id == idSpeed
	fill, outline := white, border
	if mini {
		fill, outline = backdrop, backdrop
	}
	if hot {
		fill, outline = 0xf5faff, 0xcce6ff
	}
	icon := "cache"
	if speed {
		icon = "bolt"
	}
	if speed && c.fast.card {
		fill, outline, icon = fastPaper, 0xcce6ff, "priorityBolt"
	}
	c.frame(b, cardRadius, outline, fill)
	x, y := b.x+21, b.y+31
	if mini {
		x, y = b.x+15, b.y+23
	}
	if speed && c.fast.card {
		c.fastField(rect{b.x + 110, b.y + 7, b.w - 124, b.h - 14}, len(fastRays), 1, rect{x, b.y + 93, b.w - 30, 44})
	}
	c.icon(icon, x+8, y, body)
	label := m.title
	if mini && speed {
		label = "输出速度"
	}
	c.text(rect{x + 24, y - 14, b.w - 70, 28}, label, 14, body, left)
	ax := b.x + b.w - 22
	c.shape(subtle, 1.5, ax-3, y-4, ax+1, y, ax-3, y+4)
	size := -38
	if mini {
		size = -32
	}
	size = c.fitNumber(m.value, size, 154-c.widthOf(m.unit, 15, true))
	w := c.widthOf(m.value, size, true)
	c.number(rect{x - 1, y + 15, w + 3, 47}, m.value, size, ink, left)
	c.number(rect{x + w + 3, y + 27, 46, 32}, m.unit, 15, body, left)
	plot := rect{b.x + 203, b.y + 56, 155, 43}
	if mini {
		plot = rect{x, b.y + 87, b.w - 33, 15}
	} else {
		c.text(rect{x, b.y + 103, b.w - 39, 31}, m.caption, 13, subtle, left)
	}
	if speed {
		c.sparkline(plot, item.History, c.fast.card)
	} else {
		for j := 0; j < 25; j++ {
			col := pale
			if float64(j)*4+2 <= m.percent {
				col = blue
			}
			c.box(rect{plot.x + j*6, plot.y + plot.h/4, 4, max(9, plot.h/2)}, 2, col)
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
		c.shape(selectedFill, 0, append(pts, b.x+b.w, b.y+b.h+5, b.x, b.y+b.h+5)...)
		c.shape(blue, 1.7, pts...)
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
		c.empty(432, "连接你的 CPA 服务", "点击「连接服务」，填写服务器地址和插件 Key。", false)
	case len(rows) == 0:
		c.empty(432, "尚未查询额度", "点击「查询额度」，查看当前 Key 的可用额度。", false)
	case c.reading.totalOnly():
		_, value, pct := c.balanceText()
		if value == "" {
			c.text(rect{53, 378, 735, 54}, "暂无可用余额", 16, body, left)
			return
		}
		c.number(rect{51, 370, 590, 63}, value, c.fitNumber(value, -38, 586), ink, left)
		c.number(rect{646, 379, 145, 55}, pct, -22, blueText, right)
		ratio := c.reading.rows[0].Value
		if strings.HasSuffix(ratio, "%") {
			p := barPercent(ratio)
			fill := blue
			if c.quotaPercentColor(0, p) == red {
				fill = red
			}
			c.bar(rect{53, 440, 738, 7}, p, fill)
		}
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
	c.box(rect{42, 472, 760, 40}, 12, backdrop)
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
		c.arc(250, y, 12, 0, 360, 1.8, red)
		c.shape(red, 2, 250, y-5, 250, y+1)
		c.dot(250, y+5, 1, red)
	} else {
		c.icon("wallet", 250, y, body)
	}
	c.text(rect{306, y - 30, 473, 28}, title, -17, ink, left)
	c.write(rect{306, y + 6, 474, 50}, detail, 14, subtle, left, false, true)
}
