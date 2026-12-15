package main

import (
	"fmt"
	"math"

	"github.com/Kingderman/cpa-quota-client/internal/codexstats"
)

func (c *canvas) drawMetricPage() {
	v := c.inspect
	label := v.task.Project
	if label == "" {
		label = "本机 Codex"
	}
	marker := subtle
	if v.status == "运行中" {
		marker = blue
	}
	c.dot(32, 34, 4, marker)
	c.text(rect{45, 14, 221, 40}, label, -15, ink, left)
	identity := v.task.Model
	if v.task.ID != "" {
		identity += "  #" + v.task.ID
	}
	c.text(rect{122, 83, 241, 36}, identity, labelSize, body, left)
	c.badge(rect{374, 88, 81, 26}, v.status, pale, body)
	if v.tab == idContextTab {
		c.drawContextFoot()
		return
	}
	speed := v.tab == idSpeedTab
	names, values := v.summary()
	for i := range names {
		if i == 0 && speed && c.fast.detail {
			c.drawFastSummary(names[0], values[0])
			continue
		}
		x := 26 + 269*i
		if i > 0 {
			c.box(rect{x - 8, 146, 1, 60}, 0, pale)
		}
		if i == 0 {
			if speed {
				c.icon("bolt", x+26, 157, ink)
			} else {
				c.icon("cache", x+26, 157, ink)
			}
		} else {
			icon := "peak"
			if i == 2 {
				icon = "low"
			}
			c.icon(icon, x+26, 157, ink)
		}
		c.text(rect{x + 42, 143, 185, 28}, names[i], -14, body, left)
		c.number(rect{x + 18, 168, 180, 42}, values[i], -30, ink, left)
		if values[i] != "—" {
			unit := "%"
			if speed {
				unit = "TPS"
			}
			c.number(rect{x + 24 + c.widthOf(values[i], -30, true), 174, 58, 36}, unit, -16, body, left)
		}
	}

	c.box(rect{32, 228, 780, 1}, 0, pale)
	title := "输出速度历史"
	caption := fmt.Sprintf("%d 轮  ·  输出 Token（含推理）÷ 生成秒数", v.count())
	if !speed {
		title = "缓存命中率历史"
		caption = fmt.Sprintf("%d 条样本", v.count())
	}
	c.text(rect{47, 239, 166, 39}, title, -17, ink, left)
	c.text(rect{215, 241, 395, 34}, caption, 13, subtle, left)
	c.text(rect{26, 528, 552, 32}, "点击锁定或解锁  ·  ← → 切换样本", 13, subtle, left)
	c.rightCaption("shield", 544, "会话统计仅在本机处理")
}

// 围绕样本选择纵轴范围。接近 100% 时保留细分刻度，上下界与中间刻度均实际标注。
func (v *metricView) axis() (float64, float64) {
	low, high := v.point(0).value, v.point(0).value
	for i := 1; i < v.count(); i++ {
		x := v.point(i).value
		low, high = min(low, x), max(high, x)
	}
	minSpan, limit := 1.0, float64(codexstats.MaxTPS)
	if v.tab == idCacheTab {
		minSpan, limit = 0.08, 100
	}
	span := max(minSpan, high-low)
	step := math.Pow(10, math.Floor(math.Log10(span/4)))
	tick := math.Ceil(span/4/step) * step
	bottom := max(0, math.Floor((low-span*0.06)/tick)*tick)
	top := min(limit, math.Ceil((high+span*0.06)/tick)*tick)
	if top-bottom < minSpan {
		if top+minSpan > limit {
			bottom = max(0, top-minSpan)
		} else {
			top = bottom + minSpan
		}
	}
	return bottom, top
}

func (v *metricView) tickLabel(value, span float64) string {
	digits := 0
	if span < 20 || value != math.Trunc(value) {
		digits = 1
	}
	if span < 1 || math.Abs(value*10-math.Round(value*10)) > 0.00001 {
		digits = 2
	}
	text := fmt.Sprintf("%.*f", digits, value)
	if v.tab == idCacheTab {
		text += "%"
	}
	return text
}

func (c *canvas) drawHistory() {
	v := c.inspect
	c.box(controls[idTrend].bounds, 0, white)
	n := v.count()
	if n == 0 {
		heading, caption := "等待首条输出速度记录", "收到本轮输出用量和模型生成计时后，这里将显示速度。"
		if v.task.IsFinished() {
			heading, caption = "暂无可用的速度记录", "本轮缺少可信的计时或输出用量。"
		}
		if v.tab == idCacheTab {
			heading, caption = "等待首条缓存记录", "收到包含输入量与缓存命中量的记录后，这里将显示趋势。"
		}
		if v.task.ID == "" && len(c.sessions) > 1 {
			heading, caption = "尚未选择会话", "请返回概览并选择一个正在运行的会话。"
		}
		c.text(rect{50, 345, 744, 38}, heading, -18, ink, center)
		c.text(rect{50, 386, 744, 35}, caption, 14, subtle, center)
		return
	}
	state := "最新"
	if v.locked {
		state = "已锁定"
	} else if v.cursor >= 0 {
		state = "查看中"
	}
	c.badge(rect{48, 290, 63, 25}, state, selectedFill, blueText)
	c.text(rect{124, 286, 669, 31}, v.sampleInfo(), -14, body, left)
	p := trendPlot
	bottom, top := v.axis()
	for i := 0; i <= 4; i++ {
		y := p.y + i*p.h/4
		val := top - (top-bottom)*float64(i)/4
		c.number(rect{41, y - 12, p.x - 53, 24}, v.tickLabel(val, top-bottom), 12, subtle, right)
		c.box(rect{p.x, y, p.w, 1}, 0, pale)
	}
	selected := v.selected()
	var pts []int
	for i := 0; i < n; i++ {
		value := v.point(i).value
		x := pointX(i, n)
		y := p.y + int(math.Round((top-value)*float64(p.h)/(top-bottom)))
		pts = append(pts, x, y)
	}
	if n > 1 {
		// 逐点连线，保留峰谷，避免平滑曲线生成未经采样的极值。
		c.shape(blue, 1.9, pts...)
	}
	for i := 0; i < n; i++ {
		x, y := pts[2*i], pts[2*i+1]
		if i != selected && n <= 20 {
			c.dot(x, y, 4, blue)
			c.dot(x, y, 2, white)
		}
	}
	x, y := pts[2*selected], pts[2*selected+1]
	for yy := p.y; yy < p.y+p.h; yy += 6 {
		c.box(rect{x, yy, 1, 3}, 0, blue)
	}
	c.dot(x, y, 9, hoverBorder)
	c.dot(x, y, 7, white)
	c.dot(x, y, 5, blue)
	c.dot(x, y, 2, white)
	ticks := min(n, 6)
	for i := 0; i < ticks; i++ {
		index := int(math.Round(float64(i*(n-1)) / float64(max(1, ticks-1))))
		at := v.point(index).at.Local()
		c.number(rect{pointX(index, n) - 40, 471, 80, 25}, at.Format("15:04:05"), 12, subtle, center)
	}
	if n == 1 {
		c.text(rect{p.x + 16, p.y + 8, 240, 23}, "再有一个样本即可连线", 13, subtle, left)
	}
}
