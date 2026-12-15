package main

import (
	"fmt"
	"math"
	"strconv"

	"github.com/Kingderman/cpa-quota-client/internal/codexstats"
)

const (
	floatWidth           = 70
	floatHeight          = floatWidth
	floatInset           = 5
	floatRadius          = floatWidth/2 - floatInset
	floatCenter          = floatWidth / 2
	floatArcRadius       = 23
	hintInset            = 10
	hintWidth            = 316
	hintHeight           = 188
	floatInk       color = ink
	floatMuted     color = 0x4f4f4f
	floatAccent    color = blueText
	floatQuiet     color = subtle
	floatTrack     color = border
	floatDivider   color = pale
)

type floatView struct {
	fast                  bool
	snapshot              codexstats.Snapshot
	completed             string
	project, id, status   string
	index, count          int
	speed, cache, context string
}

func (v floatView) label() string {
	task := v.project
	if v.id != "" {
		task += " #" + v.id
	}
	if v.count > 1 {
		task += fmt.Sprintf(" %d/%d", v.index+1, v.count)
	}
	if v.fast {
		task += "，加速已确认"
	}
	return fmt.Sprintf("%s，%s，%s。输出速度 %s TPS，缓存命中率 %s，上下文占用 %s。", title, task, v.status, v.speed, v.cache, v.context)
}

func (a *desktop) floatReading() floatView {
	var s codexstats.Session
	v := floatView{count: len(a.sessions), fast: a.fast.dial}
	switch {
	case v.count > 0:
		v.index = a.floatIndex()
		s = a.sessions[v.index]
		a.float.currentID, a.float.started = s.ID, s.StartedAt
		v.status = "运行中"
	case a.recent != nil:
		s = *a.recent
		v.completed = sampleTime(s.UpdatedAt)
		v.status = "最近完成"
	default:
		v.status = "等待会话"
		if a.sessionStatus == "无法读取 Codex 会话" {
			v.status = "无法读取"
		}
	}
	v.project, v.id = s.Project, s.ID
	if v.project == "" {
		v.project = "本机 Codex"
	}
	v.snapshot = s.Snapshot
	m := metrics(s.Snapshot)
	v.speed = m[1].value
	v.cache = m[2].value + m[2].unit
	v.context = m[0].value + m[0].unit
	return v
}

func (a *desktop) floatHit(x, y int) uintptr {
	dx, dy := x-a.px(floatWidth/2), y-a.px(floatHeight/2)
	r := a.px(floatRadius)
	if dx*dx+dy*dy > r*r {
		return ^uintptr(0)
	} // HTTRANSPARENT，投影放行
	r = a.px(18)
	if len(a.sessions) > 1 && dx*dx+dy*dy <= r*r {
		return floatClient
	}
	return floatCaption
}

// 开口弧占整圆的 2/3，从左下顺时针填充。底部四点各代表 25%，
// 例如 62.5% 绘制两个实心点、第三个半满和第四个空心点。
func (v floatView) gauge() (sweep float64, dots [4]float64) {
	s := v.snapshot
	sweep = -1
	if s.HasContext && s.ContextWindow > 0 {
		sweep = 240 * max(0., min(1., float64(s.ContextUsed)/float64(s.ContextWindow)))
	}
	for i := range dots {
		dots[i] = -1
		if s.HasCache && s.Input > 0 {
			dots[i] = min(1., max(0., 4*float64(s.Cached)/float64(s.Input)-float64(i)))
		}
	}
	return
}

var (
	floatClip      = gdip.NewProc("GdipSetClipRectI")
	floatClearClip = gdip.NewProc("GdipResetClip")
)

func (c *canvas) cacheDot(x, y int, fraction float64, ink color) {
	if fraction < 0 {
		c.dot(x, y, 2, floatQuiet)
		return
	}
	c.dot(x, y, 3, ink)
	if fraction < 1 {
		c.dot(x, y, 2, white)
		if fraction > 0 {
			fill := int(math.Round(fraction * float64(c.px(4))))
			floatClip.Call(c.g(), uintptr(c.x(x-2)), uintptr(c.y(y-3)), uintptr(fill), uintptr(c.px(6)), 0)
			c.dot(x, y, 2, ink)
			floatClearClip.Call(c.g())
		}
	}
}

// 圆心直接对原始读数取整。提示和辅助名称保留原精度，不能先按一位小数舍入。
func (v floatView) centerTPS() string {
	s := v.snapshot
	if !s.HasTPS || !(s.TPS > 0 && s.TPS <= 3000) {
		return "—"
	}
	return strconv.Itoa(int(math.Round(s.TPS)))
}

func (c *canvas) drawFloat(v floatView) {
	c.box(rect{0, 0, floatWidth, floatHeight}, 0, white)
	ink, mark := floatInk, floatAccent
	if v.count == 0 {
		ink, mark = floatMuted, floatMuted
	}
	value := v.centerTPS()
	size := -22
	for size < -12 && c.widthOf(value, size, true) > 35 {
		size++
	}
	if v.fast {
		c.dot(floatCenter, floatCenter, 19, fastPaper)
		w := c.widthOf(value, size, true) + 2
		c.fastField(rect{17, 16, 36, 34}, 31, .98,
			rect{floatCenter - w/2, floatCenter + size*3/8, w, -size*3/4 + 2})
	}
	sweep, dots := v.gauge()
	if sweep < 0 {
		for i := 0; i < 12; i++ {
			c.arc(floatCenter, floatCenter, floatArcRadius, float64(155+i*20), 10, 2, floatQuiet)
		}
	} else {
		c.arc(floatCenter, floatCenter, floatArcRadius, 150, 240, 3, floatTrack)
		if sweep > 0 {
			c.arc(floatCenter, floatCenter, floatArcRadius, 150, sweep, 3, mark)
		}
	}
	for i, xy := range [][2]int{{23, 54}, {31, 57}, {39, 57}, {47, 54}} {
		c.cacheDot(xy[0], xy[1], dots[i], ink)
	}
	// 单行数字与圆心对齐，按实测字宽为四位数留出圆弧两侧的间距。
	c.number(rect{16, 20, 38, 30}, value, size, ink, center)
	c.floatGlass(floatRadius, floatInset)
}

func (c *canvas) drawFloatHint(v floatView) {
	c.box(rect{0, 0, hintWidth, hintHeight}, 0, white)
	status, rightColor := v.status, floatMuted
	if v.count > 0 {
		rightColor = floatAccent
	}
	if v.count > 1 {
		status = fmt.Sprintf("%d / %d", v.index+1, v.count)
	}
	nameW := min(121, c.widthOf(v.project, -14, false)+4)
	c.dot(28, 33, 3, rightColor)
	c.text(rect{38, 19, nameW, 28}, v.project, -14, floatInk, left)
	if v.id != "" {
		c.number(rect{44 + nameW, 19, 76, 28}, "#"+v.id, 12, floatMuted, left)
	}
	c.text(rect{240, 19, 49, 28}, status, 12, rightColor, right)
	c.box(rect{26, 52, 262, 1}, 0, floatDivider)
	s := v.snapshot
	detail := [3]string{"等待用量记录", "等待回复完成", "等待输入记录"}
	values := [3]string{"—", v.speed, "—"}
	if s.HasContext && s.ContextWindow > 0 {
		values[0] = ratioText(100*float64(s.ContextUsed)/float64(s.ContextWindow)) + "%"
		detail[0] = tokens(s.ContextUsed) + " / " + tokens(s.ContextWindow)
	}
	if s.HasTPS {
		values[1] += " TPS"
		detail[1] = sampleTime(s.SpeedAt)
	}
	if s.HasCache && s.Input > 0 {
		values[2] = ratioText(100*float64(s.Cached)/float64(s.Input)) + "%"
		detail[2] = tokens(s.Cached) + " / " + tokens(s.Input)
	}
	for i, name := range []string{"上下文", "输出速度", "缓存命中"} {
		y := 58 + i*27
		if i == 1 && v.fast {
			c.box(rect{19, y, 278, 26}, 8, fastPaper)
		}
		c.text(rect{26, y, 61, 26}, name, 13, floatMuted, left)
		c.number(rect{86, y, 75, 26}, values[i], -14, floatInk, right)
		c.text(rect{164, y, 125, 26}, detail[i], 12, floatMuted, right)
	}
	note := "拖动圆环移动  ·  双击打开主窗口"
	if v.count > 1 {
		note = "点击数字切换会话  ·  双击打开主窗口"
	}
	if v.id != "" && v.count == 0 {
		note = "最近完成  ·  " + v.completed
	}
	c.box(rect{26, 144, 262, 1}, 0, floatDivider)
	c.text(rect{24, 146, 268, 28}, note, 12, floatMuted, center)
	c.floatGlass(16, hintInset)
}
