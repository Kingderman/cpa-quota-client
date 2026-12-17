package main

import (
	"math"
	"strconv"
	"strings"
	"unsafe"
)

// 只在初始化时采样各位的变化顺序，播放时按连续角度取字。
const reelStops = 16

type resetReel struct {
	from, to string
	reverse  bool
	frames   [reelStops + 1]string
	times    [reelStops + 1]float64
	wheels   []reelWheel
	glyph    [128]reelGlyph
	height   int
}

// 复用重置卡的同一条时间线。额度提升后即便百分比保持 100%，
// 金额仍独立滚动。按量计费的字轮反向播放，可跨越整数位数减少的边界。
func (a *desktop) newVoucherCelebration(before panelReading) *metricMotion {
	if !a.shown(idBankedStatus) {
		return nil
	}
	amount, pct := before.totalBalance()
	next, ratio := a.reading.totalBalance()
	r := &resetEffect{from: barPercent(pct), to: barPercent(ratio), showTotal: a.reading.tiered()}
	r.sweep = pct != "" && r.to > r.from
	if before.metered() && a.reading.metered() {
		amount, next = before.rows[0].Value, a.reading.rows[0].Value
		r.lightOnly, r.sweep, r.to = true, true, 100
	} else if ratio == "" || next == "" {
		return nil
	}
	m := a.newCreditMotion(r)
	if m == nil {
		return nil
	}
	m.duration = resetPlayback
	if r.lightOnly {
		if reel := m.detail.newReel(next, amount, -52, 610, 71); reel != nil {
			reel.from, reel.to, reel.reverse = amount, next, true
			r.amount = reel
		}
	} else {
		r.amount = m.detail.newReel(amount, next, -52, 610, 71)
		r.percent = m.detail.newReel(pct, ratio, -22, 155, 40)
	}
	return m
}

type reelWheel struct {
	start, steps float64
	onset, stop  float64
}

type reelGlyph struct {
	w    int
	mask []byte
}

// 数字动效只使用可比较的前后读数。中间帧不写回查询结果和控件可访问名称。
func (a *desktop) newResetCelebration(before panelReading) *metricMotion {
	m := a.newResetMotion(before)
	if m == nil {
		return nil
	}
	m.duration = resetPlayback
	if !m.reset.sweep {
		return m
	}
	amount, pct := before.totalBalance()
	next, ratio := a.reading.totalBalance()
	if next != "" {
		m.reset.amount = m.detail.newReel(amount, next, -52, 610, 71)
		m.reset.percent = m.detail.newReel(pct, ratio, -22, 155, 40)
	} else {
		m.reset.percent = m.detail.newReel(pct, ratio, -52, 610, 71)
	}
	return m
}

func reelParts(s string) (string, string) {
	n := strings.TrimSuffix(strings.TrimPrefix(s, "$"), "%")
	w, f, _ := strings.Cut(n, ".")
	return w, f
}

func (r *resetReel) prepare() bool {
	w0, f0 := reelParts(r.from)
	w1, f1 := reelParts(r.to)
	places := max(len(f0), len(f1))
	if w0 == "" || w1 == "" || places > 6 {
		return false
	}
	start, e0 := strconv.ParseUint(w0+f0+strings.Repeat("0", places-len(f0)), 10, 64)
	end, e1 := strconv.ParseUint(w1+f1+strings.Repeat("0", places-len(f1)), 10, 64)
	if e0 != nil || e1 != nil || start >= end {
		return false
	}
	// 金额只用整数插值。先拆商和余数，最大微美元金额也不会乘法溢出。
	const scale = 1_000_000
	delta := end - start
	// 最终位数以服务端的新读数为准，防止六位小数在星芒升起时挤占留白。
	divisor := uint64(1)
	for i := len(f1); i < places; i++ {
		divisor *= 10
	}
	for i := range r.frames {
		u := float64(i) / reelStops
		run := (1 + 2*u*(1.35-.35*u)) / 3
		r.times[i] = run
		q := uint64(math.Round(resetTravel(run) * scale))
		v := start + delta/scale*q + delta%scale*q/scale
		digits := strconv.FormatUint(v/divisor, 10)
		if len(digits) <= len(f1) {
			digits = strings.Repeat("0", 1+len(f1)-len(digits)) + digits
		}
		if len(f1) > 0 {
			cut := len(digits) - len(f1)
			digits = digits[:cut] + "." + digits[cut:]
		}
		r.frames[i] = digits
	}
	// 只用第一次变化的先后错开起转，高位不必等待进位。
	old, next := r.frames[0], r.frames[reelStops]
	added := len(next) - len(old)
	full := added > 0 && strings.HasSuffix(r.to, "%") && w1 == "100"
	r.wheels = make([]reelWheel, len(next))
	for i := range next {
		if next[i] == '.' {
			continue
		}
		start := 0
		if i >= added {
			start = int(old[i-added] - '0')
		}
		onset := .24
		for k, v := range r.frames {
			j := i + len(v) - len(next)
			if j >= 0 && (i < added || int(v[j]-'0') != start) {
				onset = .11 + .13*r.times[k]
				break
			}
		}
		end := int(next[i] - '0')
		lane := float64(i) / float64(max(1, len(next)-1))
		w := reelWheel{
			start: float64(start), steps: float64(20 + (end-start+10)%10),
			onset: onset, stop: .90 + .135*lane,
		}
		// 满额时百位由空白滑入，其余各位同时收拢，避免提前出现超过 100% 的读数。
		if full {
			w.stop = .982 + .025*(1-lane)
			if i == 0 {
				w = reelWheel{steps: 1, onset: .864, stop: 1.014}
			}
		}
		r.wheels[i] = w
	}
	return true
}

// 一次栅格化原生字体，逐帧只采样字形蒙版，避免反复创建字体和整页截图。
func (c *canvas) newReel(from, to string, size, width, height int) *resetReel {
	r := &resetReel{from: from, to: to, height: height}
	if !r.prepare() {
		return nil
	}
	sample := "$" + r.frames[reelStops]
	if strings.HasSuffix(to, "%") {
		sample = r.frames[reelStops] + "%"
	}
	size = c.fitNumber(sample, size, width)
	const symbols = "0123456789.$%"
	cell := -size + 10
	atlas := c.newCanvas(rect{0, 0, cell * len(symbols), height})
	if atlas == nil {
		return nil
	}
	defer atlas.close()
	atlas.box(rect{0, 0, cell * len(symbols), height}, 0, white)
	for i, ch := range symbols {
		atlas.number(rect{i * cell, 0, cell, height}, string(ch), size, 0, left)
		r.glyph[ch].w = atlas.textPixels(string(ch), size, true)
	}
	floatFlush.Call()
	pixels := unsafe.Slice((*uint32)(atlas.pixels), atlas.width*atlas.height)
	for i, ch := range symbols {
		g := &r.glyph[ch]
		x := atlas.px(i * cell)
		if g.w <= 0 || x+g.w > atlas.width {
			return nil
		}
		g.mask = make([]byte, g.w*atlas.height)
		for j := range g.mask {
			g.mask[j] = 255 - byte(pixels[(j/g.w)*atlas.width+x+j%g.w]>>8)
		}
	}
	return r
}

func (c *canvas) quotaNumber(b rect, text string, size int, tone color, align int) {
	if m := c.motion; m != nil && m.reset != nil {
		r := m.reset.amount
		if strings.HasSuffix(text, "%") {
			r = m.reset.percent
			if r != nil && align == right && m.reset.from <= 10 {
				tone = trackTint(red, tone, resetEase((m.progress-.18)/.24))
			}
		}
		if r != nil && r.to == text {
			run := m.progress * float64(resetDuration) / float64(resetContact)
			if run <= .12 {
				c.number(b, r.from, c.fitNumber(r.from, size, b.w-2), tone, align)
				return
			}
			if run < 1.16 {
				if r.reverse {
					run = 1.16 - run
				}
				r.draw(c, b, tone, run, align)
				return
			}
		}
	}
	c.number(b, text, size, tone, align)
}

// 每列只启动、刹车各一次。对平滑速度曲线积分，数字经过正中时不减速。
func reelMotion(t float64) (distance, speed float64) {
	const up, down = .36, .44
	const norm = 1 - (up+down)*.5
	t = min(1., max(0., t))
	if t < up {
		u := t / up
		return up * u * u * u * (1 - .5*u) / norm, resetEase(u) / norm
	}
	if t > 1-down {
		u := (1 - t) / down
		return 1 - down*u*u*u*(1-.5*u)/norm, resetEase(u) / norm
	}
	return (t - up*.5) / norm, 1 / norm
}

// 位数较多的金额同样在短时间内依次停稳。只把落点当读数，旋转经过的字形不作金额解释。
func (w reelWheel) at(run float64) (position, speed, bounce float64) {
	dist, speed := reelMotion((run - w.onset) / (w.stop - w.onset))
	if run > w.stop {
		age := (run - w.stop) / .108
		if age < 1 {
			bounce = .066 * math.Sin(age*math.Pi*2) * math.Exp(-3.7*age) * (1 - age)
		}
	}
	// 曝光随实际转速变化，只有一格行程的百位仍能看清。
	return w.start + w.steps*dist, min(1., speed*w.steps/(56*(w.stop-w.onset))), bounce
}

func (r *resetReel) draw(c *canvas, b rect, tone color, run float64, align int) {
	old, next := r.frames[0], r.frames[reelStops]
	added := len(next) - len(old)
	box := c.pixelBounds(b)
	c.finishGraphics()
	floatFlush.Call()
	dst := unsafe.Slice((*uint32)(c.pixels), c.width*c.height)
	height := len(r.glyph['0'].mask) / r.glyph['0'].w
	large := r.height == 71
	step := float64(height) * .70
	if !large {
		step = float64(height) * .52
	}
	// 字轮在两侧向内弯曲。在物理像素之间插值，末帧恢复原尺寸和基线。
	clip := box.x
	paint := func(ch byte, x int, offset, alpha, speed float64) {
		g := r.glyph[ch]
		if alpha <= 0 || x+g.w <= clip || x+g.w > box.x+box.w {
			return
		}
		rotation := min(1., math.Abs(offset)/step)
		alpha *= (1 - resetEase((rotation-.57)/.4)) * (1 - .23*speed)
		if alpha <= 0 {
			return
		}
		cy := float64(height) * .54
		radius := step * .64
		bend := max(.94*speed, resetEase(rotation/.38))
		blur := .045 * step * speed
		for y := 0; y < box.h; y++ {
			dy := float64(y) - cy
			sy := float64(y) - offset
			a := alpha
			if bend > 0 {
				q := dy / radius
				if math.Abs(q) >= 1 {
					continue
				}
				sy += bend * (radius*math.Asin(q) - dy)
				a *= 1 - resetEase((math.Abs(q)-.70)/.3)*min(1., bend*4)
			}
			if sy < 0 || sy >= float64(height-1) || a <= 0 {
				continue
			}
			row := int(sy)
			mix := sy - float64(row)
			// 曝光两端也用亚像素采样，减速时笔画的边缘不会逐像素跳变。
			blend := blur > 0 && sy >= blur && sy+blur < float64(height-1)
			top, bottom := int(sy-blur), int(sy+blur)
			t0, t1 := sy-blur-float64(top), sy+blur-float64(bottom)
			dstIdx := (box.y+y)*c.width + x
			for col := max(0, clip-x); col < g.w; col++ {
				idx := row*g.w + col
				lo, hi := g.mask[idx], g.mask[idx+g.w]
				mask := float64(lo)*(1-mix) + float64(hi)*mix
				if blend {
					i, j := top*g.w+col, bottom*g.w+col
					head := float64(g.mask[i])*(1-t0) + float64(g.mask[i+g.w])*t0
					tail := float64(g.mask[j])*(1-t1) + float64(g.mask[j+g.w])*t1
					mask = .5*mask + .25*(head+tail)
				}
				if mask > 0 {
					dst[dstIdx+col] = uint32(trackTint(white, tone, a*mask/255).argb())
				}
			}
		}
	}
	w := r.glyph['0'].w
	x := box.x
	if strings.HasPrefix(r.to, "$") {
		paint('$', x, 0, 1, 0)
		x += r.glyph['$'].w
	} else if align == right {
		x += box.w - r.glyph['%'].w
		paint('%', x, 0, 1, 0)
		for i := range next {
			x -= r.glyph[next[i]].w
		}
	}
	clip = max(x, box.x)
	// 新增的高位仅展开一次，转动期间小数点和货币符号保持稳定。
	open := resetEase((run - .19) / .12)
	if align == left {
		x -= int(math.Round(float64(added*w) * (1 - open)))
	}
	for i := range next {
		ch := next[i]
		if ch == '.' {
			paint(ch, x, 0, 1, 0)
		} else {
			pos, speed, bounce := r.wheels[i].at(run)
			whole := int(pos)
			f := pos - float64(whole)
			a := 1.
			if i < added {
				a = open * min(1., pos)
			}
			// 新槽位从空白开始，避免展开时出现半个前导零。
			if i >= added || whole > 0 {
				paint(byte('0'+whole%10), x, -step*(f+bounce), a, speed)
			}
			paint(byte('0'+(whole+1)%10), x, step*(1-f-bounce), a, speed)
		}
		x += r.glyph[ch].w
	}
	if align == left && strings.HasSuffix(r.to, "%") {
		paint('%', x, 0, 1, 0)
	}
}
