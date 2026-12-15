package main

import (
	"math"
	"time"
)

// 动效只消费已经确认的两份读数，不参与兑换、刷新或次数计算。
type resetEffect struct {
	track, ticket rect
	from, to      float64
	sweep, badge  bool
	amountEdge    int
}

func (a *desktop) celebrateReset(before panelReading) {
	if !a.shown(idBankedStatus) || !a.panelVisible() || a.tray.hidden || a.tray.disposed || !a.animateUI() {
		return
	}
	a.stopMetricMotion()
	a.stopUI()
	if m := a.newResetMotion(before); m != nil {
		a.playOverview(m)
	}
}

func (a *desktop) newResetMotion(before panelReading) *metricMotion {
	if !a.shown(idBankedStatus) {
		return nil
	}
	_, old := before.totalBalance()
	_, next := a.reading.totalBalance()
	r := &resetEffect{track: balanceTrack(a.controlBounds(idQuota)), ticket: a.controlBounds(idBankedStatus),
		from: barPercent(old), to: barPercent(next)}
	// 旧版分档、在途请求或缺少比例的回执不应被强行画成满格。
	r.sweep = before.totalOnly() && a.reading.totalOnly() && old != "" && next != "" && r.to > r.from
	area := rect{0, 0, pageWidth, pageHeight}
	m := &metricMotion{entrance: area, frame: a.newCanvas(area), detail: a.metricSnapshot(nil), duration: 2600 * time.Millisecond, reset: r}
	if m.frame == nil || m.detail == nil {
		m.close()
		return nil
	}
	_, value, _ := a.balanceText()
	r.amountEdge = 38 + min(610, m.frame.widthOf(value, -52, true))
	r.badge = a.reading.totalOnly() && r.amountEdge < 348
	if !m.render(0) {
		m.close()
		return nil
	}
	return m
}

func (r *resetEffect) render(c, base *canvas, p float64) bool {
	ok, _, _ := bitBlt.Call(c.dc, 0, 0, uintptr(c.width), uintptr(c.height), base.dc, 0, 0, 0x00cc0020)
	if ok == 0 || p >= 1 {
		return ok != 0
	}
	b := r.track
	y := b.y + b.h/2
	if r.sweep {
		u := min(1., max(0., (p-.18)/.32))
		pct := r.from + (r.to-r.from)*(.5-.5*math.Cos(math.Pi*u))
		x := b.x + int(math.Round(float64(b.w)*pct/100))
		if u < 1 {
			// 清除目标条的抗锯齿边缘，数字始终保留服务端实际回执。
			c.box(b.inset(-2), 0, white)
			fill := blue
			if pct <= 10 {
				fill = red
			}
			c.bar(b, pct, fill)
			if p < .18 {
				r.launch(c, x, y, p/.18)
			} else {
				c.resetComet(b, x, y, u)
			}
		}
		if u > 0 {
			// 从进度条经过的位置依次升起星屑。
			for i := range 36 {
				k := (float64(i) + .5) / 36
				t := (p - .18 - .32*k) / .22
				if t <= 0 || t >= 1 {
					continue
				}
				q := r.from + (r.to-r.from)*(.5-.5*math.Cos(math.Pi*k))
				sx := b.x + int(float64(b.w)*q/100)
				dy := (10 + i*23%22) * (1 - 2*(i%2))
				c.glint(sx+int(9*t), y+int(float64(dy)*t), int(math.Round(float64(2+i%5)*math.Sin(math.Pi*t))), festive[i%len(festive)])
			}
		}
	} else {
		y = r.ticket.y + r.ticket.h/2
	}
	// 无法比较两份余额时，从票券直接放礼花，保留每一档的原始数值和进度。
	burst := .48
	if !r.sweep {
		burst = .12
	}
	if p >= burst {
		t := (p - burst) / (1 - burst)
		c.resetConfetti(y, t)
		if r.sweep && t < .31 {
			// 触及新值时让亮纹沿已恢复的轨道回弹。
			end := int(math.Round(float64(b.w) * r.to / 100))
			f := t / .31
			for i := range 16 {
				x := int((1-math.Sin(f*math.Pi*.5))*float64(end)) + i*6
				if x >= end {
					break
				}
				alpha := uintptr(185 * (1 - f) * (1 - float64(i)/16))
				c.boxARGB(rect{b.x + x, y - 2, min(6, end-x), 4}, 0, alpha<<24|uintptr(white))
			}
		}
		// 保留彩纸的运动轨迹，让主读数和刷新按钮压在彩纸上方。
		if c.reading.totalOnly() {
			for _, region := range []rect{{24, 130, r.amountEdge - 24, 57}, {654, 142, 164, 40}, {687, 82, 128, 40}} {
				if !c.metricLayer(base, region, 0, 0, .91) {
					return false
				}
			}
		}
		if r.badge {
			lift := int(math.Round(28 * math.Exp(-11*t) * math.Cos(17*t)))
			x, y := pageWidth/2, b.y-52+lift
			c.box(rect{x - 62, y - 19, 124, 38}, 19, ink)
			c.dot(x-39, y, 10, fastBlue)
			c.shape(white, 2.1, x-44, y, x-40, y+4, x-34, y-4)
			c.text(rect{x - 21, y - 19, 76, 38}, "重置成功", -16, white, center)
		}
		if t > .72 {
			fade := (t - .72) / .28
			return c.metricLayer(base, rect{0, 0, pageWidth, pageHeight}, 0, 0, fade*fade*(3-2*fade))
		}
	}
	return true
}

// 票根从卡片升起，沿抛物线落在原余额端点。
func (r *resetEffect) launch(c *canvas, x, y int, t float64) {
	sx, sy := r.ticket.x+r.ticket.w-71, r.ticket.y+r.ticket.h/2
	for i := 12; i >= 0; i-- {
		u := t - float64(i)*.018
		if u < 0 {
			continue
		}
		px := sx + int(math.Round(float64(x-sx)*u*u*(3-2*u)))
		// 票根经过余额和比例下方时贴近进度条，避免遮住数字。
		clearance := min(1., max(0., float64(min(px-r.amountEdge, 652-px))/108))
		py := sy + int(math.Round(float64(y-sy)*u-(23+49*clearance)*4*u*(1-u)))
		if i > 0 {
			c.glint(px, py, 8-i/2, festive[i%3])
			continue
		}
		c.box(rect{px - 21, py - 14, 42, 28}, 7, white)
		c.box(rect{px - 19, py - 12, 38, 24}, 6, fastBlue)
		for _, off := range []int{-12, 12} {
			c.dot(px+8, py+off, 3, white)
		}
		c.glint(px-4, py, 9, white)
	}
}

var festive = [...]color{0x237aff, 0x8254ff, 0x00c8df, 0xffb317, 0xff6584, 0x00c797}

func (c *canvas) resetComet(b rect, x, y int, u float64) {
	span := min(x-b.x, 220)
	for i := range 9 {
		h := 36 - 3*i
		w := span * (11 - i) / 11
		c.boxARGB(rect{x - w, y - h/2, w + 6, h}, h/2, uintptr(4+i*3)<<24|uintptr(festive[i%3]))
	}
	for i := range 2 {
		sign := float64(1 - 2*i)
		pts := make([]int, 0, 50)
		for j := range 25 {
			f := float64(j) / 24
			dy := sign * math.Sin(math.Pi*f) * math.Sin(7*f+10*u) * 12
			pts = append(pts, x-int(f*float64(span)), y+int(math.Round(dy)))
		}
		c.shape(festive[i+1], 1.6, pts...)
	}
	for i := range 3 {
		w := span * (3 - i) / 3
		c.box(rect{x - w, y - 4, w, 8}, 4, festive[(i+1)%3])
	}
	c.box(rect{x - span/2, y - 1, span / 2, 2}, 1, white)
	for i := range 12 {
		r := 36 - 2*i
		c.boxARGB(rect{x - r, y - r, r * 2, r * 2}, r, uintptr(3+i*2)<<24|uintptr(festive[0]))
	}
	c.glint(x, y, 22+int(4*math.Sin(6*math.Pi*u)), festive[3])
	c.glint(x, y, 16, white)
}

func (c *canvas) resetConfetti(y int, t float64) {
	// 每片彩纸的初速度、翻转与延迟均由序号确定。丢帧时沿同一条轨迹继续。
	for i := range 108 {
		side := 1 - 2*(i%2)
		sx := pageWidth/2 - side*(pageWidth/2-35)
		f := t - float64(i*17%23)/150
		if f <= 0 {
			continue
		}
		x := sx + side*int(float64(120+i*107%775)*f+10*math.Sin(15*f+float64(i)))
		py := y + int(f*(820*f-float64(130+i*79%612)))
		if x < 0 || x > pageWidth || py < 68 || py > pageHeight {
			continue
		}
		col := festive[(i+i/6)%len(festive)]
		angle := float64(i) + f*float64(8+i%9)
		if i%4 == 0 {
			c.glint(x, py, 5+int(4*math.Sin(angle)), col)
		} else {
			dx, dy := int(6*math.Cos(angle)), int(6*math.Sin(angle))
			c.shape(col, 2+3*math.Abs(math.Cos(angle*.7)), x-dx, py-dy, x+dx, py+dy)
		}
	}
}
