package main

import (
	"fmt"
	"math"
)

func (v *metricView) accent() (color, color) {
	switch v.tab {
	case idSpeedTab:
		return blue, 0xeaf2ff
	case idCacheTab:
		return purple, 0xf2edff
	}
	return green, sea
}

func (c *canvas) metricButton(id int, b rect, hot bool) {
	v := c.inspect
	accent, tint := v.accent()
	selected := id == v.tab || id == idRange20 && v.short || id == idRange60 && !v.short
	bg, fg := backdrop, body
	if id >= idRange20 {
		bg = white
	}
	c.box(b, 0, bg)
	if id == idMetricBack {
		c.box(b, 9, border)
		fill := white
		if hot {
			fill = sea
		}
		c.box(b.inset(1), 8, fill)
		c.shape(green, 1.8, b.x+22, b.y+12, b.x+17, b.y+17, b.x+22, b.y+22)
		c.text(rect{b.x + 26, b.y, b.w - 31, b.h}, "返回", -14, body, center)
		return
	}
	if selected {
		bg, fg = tint, accent
	} else if hot {
		bg = pale
	}
	if id >= idRange20 {
		if !selected {
			bg = backdrop
		}
		if hot {
			bg = pale
		}
		if selected {
			bg, fg = accent, white
		}
		c.box(b, 8, bg)
		c.text(b, c.label(id), -13, fg, center)
		return
	}
	if selected || hot {
		c.box(b, 10, fg)
		c.box(b.inset(1), 9, bg)
	}
	c.text(b, c.label(id), -14, fg, center)
}

func (c *canvas) drawMetricPage() {
	v := c.inspect
	label := v.task.Project
	if label == "" {
		label = "本机 Codex"
	}
	width := min(147, c.widthOf(label, -15, false)+4)
	c.text(rect{121, 84, width, 35}, label, -15, ink, left)
	if v.task.ID != "" {
		c.number(rect{129 + width, 84, 85, 35}, "#"+v.task.ID, 14, subtle, left)
	}
	statusCol, fill := body, border
	if v.status == "运行中" {
		statusCol, fill = green, sea
	}
	statusX := 225 + width
	c.box(rect{statusX, 88, 81, 26}, 8, fill)
	c.text(rect{statusX, 88, 81, 26}, v.status, -13, statusCol, center)
	if v.tab == idContextTab {
		c.drawContextFoot()
		return
	}
	speed := v.tab == idSpeedTab
	accent, tint := v.accent()
	names, values := v.summary()
	for i := range names {
		x := 26 + 269*i
		card := rect{x, 134, 254, 86}
		label, value := body, ink
		if i == 0 {
			bg := color(0x174fae)
			if !speed {
				bg = 0x603eb4
			}
			c.box(card, 14, bg)
			label, value = tint, white
		} else {
			c.card(card)
		}
		if i == 0 {
			if speed {
				c.icon("bolt", x+26, 157, label)
			} else {
				c.icon("cache", x+26, 157, label)
			}
		} else {
			d := 1
			if i == 2 {
				d = -1
			}
			c.shape(accent, 2, x+26, 157+d*6, x+26, 157-d*6)
			c.shape(accent, 2, x+21, 157-d, x+26, 157-d*6, x+31, 157-d)
		}
		c.text(rect{x + 42, 143, 185, 28}, names[i], -14, label, left)
		c.number(rect{x + 18, 168, 180, 42}, values[i], -30, value, left)
		if values[i] != "—" {
			unit := "%"
			if speed {
				unit = "TPS"
			}
			c.number(rect{x + 24 + c.widthOf(values[i], -30, true), 174, 58, 36}, unit, -16, label, left)
		}
	}

	c.card(rect{26, 234, 792, 288})
	title, unit := "输出速度历史", "TPS"
	if !speed {
		title, unit = "缓存命中率历史", "%"
	}
	c.text(rect{47, 242, 166, 39}, title, -17, ink, left)
	c.text(rect{215, 245, 395, 34}, fmt.Sprintf("本会话共显示 %d 条样本  ·  单位 %s", v.count(), unit), 13, subtle, left)
	c.box(rect{48, 281, 746, 1}, 0, pale)
	c.text(rect{26, 528, 552, 32}, "按采样顺序排列  ·  悬停查看，点击锁定或解锁，← → 切换样本", 13, subtle, left)
	c.rightCaption("shield", 544, "会话统计仅在本机处理")
}

// 围绕样本选择纵轴范围。接近 100% 时保留细分刻度，上下界与中间刻度均实际标注。
func (v *metricView) axis() (float64, float64) {
	low, high := v.point(0).value, v.point(0).value
	for i := 1; i < v.count(); i++ {
		x := v.point(i).value
		low, high = min(low, x), max(high, x)
	}
	minSpan := 1.0
	if v.tab == idCacheTab {
		minSpan = 0.08
	}
	span := max(minSpan, high-low)
	step := math.Pow(10, math.Floor(math.Log10(span/4)))
	tick := math.Ceil(span/4/step) * step
	bottom := max(0, math.Floor((low-span*0.06)/tick)*tick)
	top := math.Ceil((high+span*0.06)/tick) * tick
	if v.tab == idCacheTab {
		top = min(100, top)
	} else {
		top = min(3000, top)
	}
	if top-bottom < minSpan {
		if (v.tab == idCacheTab && top+minSpan > 100) || (v.tab == idSpeedTab && top+minSpan > 3000) {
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
	accent, tint := v.accent()
	if n == 0 {
		heading, caption := "等待首条输出速度记录", "回复完成并写入计时数据后，这里将显示速度趋势。"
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
	c.box(rect{48, 290, 63, 25}, 8, tint)
	c.text(rect{48, 290, 63, 25}, state, -13, accent, center)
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
		c.shape(tint, 0, append(pts, p.x+p.w, p.y+p.h, p.x, p.y+p.h)...)
		c.shape(accent, 2.3, pts...)
	}
	for i := 0; i < n; i++ {
		x, y := pts[2*i], pts[2*i+1]
		if i != selected && n <= 20 {
			c.dot(x, y, 4, accent)
			c.dot(x, y, 2, white)
		}
	}
	x, y := pts[2*selected], pts[2*selected+1]
	for yy := p.y; yy < p.y+p.h; yy += 6 {
		c.box(rect{x, yy, 1, 3}, 0, accent)
	}
	c.dot(x, y, 7, white)
	c.dot(x, y, 5, accent)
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
