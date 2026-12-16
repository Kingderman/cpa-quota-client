package main

import (
	"math"
	"time"
)

// 动效只消费已经确认的两份读数，不参与兑换、刷新或次数计算。
type resetEffect struct {
	track, ticket  rect
	from, to       float64
	sweep          bool
	value, percent string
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
	amount, next := a.reading.totalBalance()
	r := &resetEffect{track: balanceTrack(a.controlBounds(idQuota)), ticket: a.controlBounds(idBankedStatus),
		from: barPercent(old), to: barPercent(next)}
	// 旧版分档、在途请求或缺少比例的回执不应被强行画成满格。
	r.sweep = before.totalOnly() && a.reading.totalOnly() && old != "" && next != "" && r.to > r.from
	area := rect{0, 0, pageWidth, pageHeight}
	m := &metricMotion{entrance: area, frame: a.newCanvas(area), home: a.newCanvas(area), detail: a.metricSnapshot(nil), duration: 4 * time.Second, reset: r}
	if m.frame == nil || m.detail == nil || m.home == nil {
		m.close()
		return nil
	}
	m.home.resetSky()
	if a.reading.totalOnly() {
		r.value, r.percent = amount, next
		if r.to == 0 && next != "" && m.frame.quotaPercentColor(0, 0) != red {
			r.percent = "<0.1%"
		}
		if amount == "" {
			r.value, r.percent = next, ""
		}
	}
	if !m.render(0) {
		m.close()
		return nil
	}
	return m
}

func resetEase(p float64) float64 {
	p = min(1., max(0., p))
	return p * p * (3 - 2*p)
}

func (r *resetEffect) render(c, base, sky *canvas, p float64) bool {
	area := rect{0, 0, pageWidth, pageHeight}
	if p >= 1 {
		return c.metricLayer(base, area, 0, 0, 1)
	}
	ok, _, _ := bitBlt.Call(c.dc, 0, 0, uintptr(c.width), uintptr(c.height), sky.dc, 0, 0, 0x00cc0020)
	if ok == 0 {
		return false
	}
	// 先淡出概览，再展开夜空轨道，避免转场时两套金额和进度条叠印。
	if p < .09 && !c.metricLayer(base, area, 0, 0, .98*(1-resetEase(p/.09))) {
		return false
	}
	b := r.track
	b.x += 78
	b.w = pageWidth - 2*b.x
	b.y += 96
	y := b.y + b.h/2
	c.shootingStars(p)
	if p >= .45 {
		t := (p - .45) / .55
		c.resetFireworks(t)
		c.resetConfetti(396, t)
	}

	x := pageWidth / 2
	if r.sweep && p >= .09 {
		u := resetEase((p - .21) / .28)
		pct := r.from + (r.to-r.from)*u
		w := int(math.Round(float64(b.w) * pct / 100))
		x = b.x + w
		c.box(b, b.h/2, 0x354477)
		if w > 0 {
			for i := range 5 {
				ex := 2 + i*3
				c.boxARGB(rect{b.x - ex, b.y - ex, w + 2*ex, b.h + 2*ex}, b.h/2+ex, uintptr(42-i*8)<<24|0x177aff)
			}
			c.box(rect{b.x, b.y, w, b.h}, b.h/2, 0x287bff)
			c.wave(b, w, p*4, 0x68e9ff, 2.6)
		}
		if p > .21 && u < 1 {
			c.resetComet(b, x, y, u)
		}
		for i := range 60 {
			k := (float64(i) + .5) / 60
			t := (p - .21 - .28*k) / .2
			if t <= 0 || t >= 1 {
				continue
			}
			q := r.from + (r.to-r.from)*resetEase(k)
			sx := b.x + int(float64(b.w)*q/100)
			dy := (22 + i*37%92) * (1 - 2*(i%2))
			if sx > 255 && sx < pageWidth-255 {
				dy /= 4
			}
			c.glint(sx+int(14*t), y+int(float64(dy)*t), int(math.Round(float64(2+i%5)*math.Sin(math.Pi*t))), festive[i%len(festive)])
		}
		if p > .49 && p < .65 {
			t := (p - .49) / .16
			c.resetFlare(x, y, int(74*(1-t)), 0x8bf8ff)
			for i := range 18 {
				d := int((1-math.Sin(t*math.Pi*.5))*float64(w)) + i*7
				if d >= w {
					break
				}
				alpha := uintptr(236 * (1 - t) * (1 - float64(i)/18))
				c.boxARGB(rect{b.x + d, y - 4, min(7, w-d), 8}, 0, alpha<<24|uintptr(white))
			}
		}
	}
	if p >= .09 && p < .15 && !c.metricLayer(sky, rect{0, y - 32, pageWidth, 64}, 0, 0, 1-resetEase((p-.09)/.06)) {
		return false
	}
	if p < .21 {
		r.launch(c, x, y, p/.21)
	} else if p < .31 {
		origin := pageWidth / 2
		if r.sweep {
			origin = b.x + int(math.Round(float64(b.w)*r.from/100))
		}
		c.resetFlare(origin, y, int(66*(.31-p)/.10), 0x7beaff)
	}
	if p >= .22 {
		r.receipt(c, p)
		if p < .28 && !c.metricLayer(sky, rect{72, 94, pageWidth - 144, 190}, 0, 0, 1-resetEase((p-.22)/.06)) {
			return false
		}
	}
	if p > .85 && !c.metricLayer(sky, area, 0, 0, resetEase((p-.85)/.08)) {
		return false
	}
	return p <= .93 || c.metricLayer(base, area, 0, 0, resetEase((p-.93)/.07))
}

func (r *resetEffect) receipt(c *canvas, p float64) {
	x := pageWidth / 2
	dy := int(15 * (1 - resetEase((p-.22)/.1)))
	if p > .47 {
		k := (p - .47) * 15
		dy -= int(14 * math.Exp(-k) * math.Sin(k*4))
	}
	y := 188 + dy
	if p < .47 {
		c.glint(x, y-53, 20, 0x74eaff)
		c.glint(x+19, y-68, 7, white)
	} else {
		c.resetFlare(x, y-53, 49, 0x47baff)
		c.dot(x, y-53, 24, 0x237aff)
		c.arc(x, y-53, 24, 0, 360, 2, 0x95edff)
		c.shape(white, 3.5, x-10, y-53, x-3, y-46, x+11, y-60)
	}
	if r.value == "" {
		c.text(rect{0, y - 6, pageWidth, 66}, "额度已重置", -36, white, center)
		return
	}
	c.text(rect{0, y - 21, pageWidth, 34}, "重置成功", -19, 0xd5f4ff, center)
	c.number(rect{80, y + 12, pageWidth - 160, 78}, r.value, c.fitNumber(r.value, -56, pageWidth-164), white, center)
	s := "剩余额度"
	if r.percent != "" {
		s += "  " + r.percent
	}
	c.text(rect{50, 333, pageWidth - 100, 40}, s, -17, 0xc2e8ff, center)
}

// 票根从卡片升起，沿抛物线落在原余额端点。
func (r *resetEffect) launch(c *canvas, x, y int, t float64) {
	sx, sy := r.ticket.x+r.ticket.w/2, r.ticket.y+r.ticket.h/2
	for i := 20; i >= 0; i-- {
		u := t - float64(i)*.011
		if u < 0 {
			continue
		}
		// 途经舞台中央，再加速落向原余额端点。
		f := resetEase(u * 2)
		g := resetEase((u - .5) * 2)
		px := sx + int(float64(pageWidth/2-sx)*f+float64(x-pageWidth/2)*g)
		py := sy + int(float64(y-sy)*u-138*math.Sin(math.Pi*u))
		if i > 0 {
			c.glint(px, py, 11-i/2, festive[i%3])
			continue
		}
		size := int(24 + 44*math.Pow(math.Sin(math.Pi*u), 2))
		c.resetFlare(px, py, size+26, 0x3796ff)
		c.box(rect{px - size - 2, py - size/2 - 2, 2*size + 4, size + 4}, 10, 0x90efff)
		c.ticketShape(rect{px - size, py - size/2, 2 * size, size}, px+size/2, fastBlue, white, 0x233b82)
		c.glint(px-size/4, py, size/3, white)
		c.glint(px+size/20, py-size/4, size/9, white)
	}
}

var festive = [...]color{0x6cbcff, 0xbb8bff, 0x59ebff, 0xffd566, 0xff81b5, 0x52ffcd}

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
	c.resetFlare(x, y, 54, 0x2f96ff)
	c.glint(x, y, 31+int(5*math.Sin(6*math.Pi*u)), festive[3])
	c.glint(x, y, 23, white)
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
		if x < 0 || x > pageWidth || py < 0 || py > pageHeight || (x > 250 && x < pageWidth-250 && py < 375 && py > 100) {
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
