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
	floatMuted     color = body
	floatAccent    color = blue
	floatQuiet     color = subtle
	floatTrack     color = border
	floatDivider   color = pale
)

type floatView struct {
	fast                bool
	snapshot            codexstats.Snapshot
	completed           string
	project, id, status string
	index, count        int
	speed               metric
	cache, context      string
	amount, percent     string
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
		task += "，已发送 Fast 请求"
	}
	return fmt.Sprintf("%s，%s，%s。%s %s，剩余额度 %s %s，缓存命中率 %s，上下文占用 %s。", title, task, v.status, v.speed.title, v.speed.display(), v.percent, v.amount, v.cache, v.context)
}

func (a *desktop) floatReading() floatView {
	var s codexstats.Session
	v := floatView{count: len(a.sessions), fast: a.fast.dial}
	// 额度属于当前 Key，切换本机会话只改变速度和缓存读数。
	v.amount, v.percent = a.reading.displayTotalBalance()
	if v.percent == "" {
		v.percent = "—"
	}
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
	v.speed = m[1]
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

// 本机的上下文和缓存分段独立于服务端余额。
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

// 圆心直接对原始读数取整。提示和辅助名称保留原精度，不能先按一位小数舍入。
func (v floatView) centerTPS() string {
	s := v.snapshot
	if !s.HasTPS || !validTPS(s.TPS) {
		return "—"
	}
	return strconv.Itoa(int(math.Round(s.TPS)))
}

func (c *canvas) drawFloat(v floatView) {
	c.box(rect{0, 0, floatWidth, floatHeight}, 0, white)
	ink, unit := floatInk, floatMuted
	if v.count == 0 {
		ink = floatMuted
	}
	value := v.centerTPS()
	size := c.fitNumber(value, -22, 35)
	if v.fast {
		unit = fastBlue
		c.fastDial()
	}
	if v.percent == "—" || v.percent == "" {
		for i := 0; i < 12; i++ {
			c.arc(floatCenter, floatCenter, floatArcRadius, float64(155+i*20), 10, 2, floatQuiet)
		}
	} else {
		c.arc(floatCenter, floatCenter, floatArcRadius, 150, 240, 3, floatTrack)
		if v.percent == smallBalancePct {
			// 金额非零但比例已截断，只标出起点，不人为增加弧长。
			const angle = 150 * math.Pi / 180
			c.dot(floatCenter+int(math.Round(floatArcRadius*math.Cos(angle))), floatCenter+int(math.Round(floatArcRadius*math.Sin(angle))), 1, floatAccent)
		} else if sweep := 240 * barPercent(v.percent) / 100; sweep > 0 {
			c.arc(floatCenter, floatCenter, floatArcRadius, 150, sweep, 3, floatAccent)
		}
	}
	c.number(rect{21, 46, 28, 14}, "TPS", -10, unit, center)
	// 圆心只显示整数。保持标识和小数留在悬停面板。
	c.number(rect{16, 17, 38, 30}, value, size, ink, center)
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
	if v.fast {
		c.icon("priorityBolt", 26, 33, fastBlue)
	} else {
		c.dot(28, 33, 3, rightColor)
	}
	c.text(rect{38, 19, nameW, 28}, v.project, -14, floatInk, left)
	if v.id != "" {
		c.number(rect{44 + nameW, 19, 76, 28}, "#"+v.id, 12, floatMuted, left)
	}
	c.text(rect{240, 19, 49, 28}, status, 12, rightColor, right)
	c.box(rect{26, 49, 262, 1}, 0, floatDivider)
	s := v.snapshot
	cache, counts := "—", "等待输入记录"
	if s.HasCache && s.Input > 0 {
		cache = ratioText(100*float64(s.Cached)/float64(s.Input)) + "%"
		counts = tokens(s.Cached) + " / " + tokens(s.Input)
	}
	c.text(rect{26, 54, 64, 25}, "本地速度", 13, floatMuted, left)
	value := v.speed.value + v.speed.unit
	c.number(rect{86, 54, 75, 25}, value, c.fitNumber(value, -14, 73), floatInk, right)
	c.text(rect{164, 54, 125, 25}, v.speed.caption, 12, floatMuted, right)
	c.text(rect{26, 80, 64, 25}, "剩余额度", 13, floatMuted, left)
	c.number(rect{86, 80, 75, 25}, v.percent, c.fitNumber(v.percent, -14, 73), balanceLabelColor(v.percent), right)
	c.number(rect{164, 80, 125, 25}, v.amount, c.fitNumber(v.amount, -12, 123), floatMuted, right)
	c.text(rect{26, 106, 64, 25}, "缓存命中", 13, floatMuted, left)
	c.number(rect{86, 106, 75, 25}, cache, -14, floatInk, right)
	c.text(rect{164, 106, 125, 25}, counts, 12, floatMuted, right)
	if _, quarters := v.gauge(); quarters[0] >= 0 {
		c.bar(rect{26, 132, 262, 4}, 25*(quarters[0]+quarters[1]+quarters[2]+quarters[3]), blue)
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
	c.floatGlass(cardRadius, hintInset)
}
