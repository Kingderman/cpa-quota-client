package main

import (
	"math"
	"strconv"
	"strings"
	"unsafe"
)

// 每个停靠点都是同一进度下的读数。大跨度时跳过中间号码，避免低位每帧闪烁。
const reelStops = 16

type resetReel struct {
	from, to string
	frames   [reelStops + 1]string
	times    [reelStops + 1]float64
	glyph    [128]reelGlyph
	height   int
}

type reelGlyph struct {
	w    int
	mask []byte
}

// 数字动效只使用可比较的前后读数。中间帧不写回查询结果和控件可访问名称。
func (a *desktop) newResetCelebration(before panelReading) *metricMotion {
	m := a.newResetMotion(before)
	if m == nil || !m.reset.sweep {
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
	return true
}

// 一次栅格化原生字体，逐帧只移动字形蒙版；不缩放文字，也不保留整页截图。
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
			if r != nil && align == right && m.reset.state(m.progress).pct <= 10 {
				tone = red
			}
		}
		if r != nil && r.to == text {
			run := m.progress * float64(resetDuration) / float64(resetContact)
			if run <= r.times[0] {
				c.number(b, r.from, c.fitNumber(r.from, size, b.w-2), tone, align)
				return
			}
			if run < 1.16 {
				r.draw(c, b, tone, run, align)
				return
			}
		}
	}
	c.number(b, text, size, tone, align)
}

func (r *resetReel) draw(c *canvas, b rect, tone color, run float64, align int) {
	n := 1
	for n < reelStops && r.times[n] < run {
		n++
	}
	t := min(1., (run-r.times[n-1])/(r.times[n]-r.times[n-1]))
	old, next := r.frames[n-1], r.frames[n]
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
	paint := func(ch byte, x int, offset, alpha float64) {
		g := r.glyph[ch]
		if alpha <= 0 || x+g.w <= clip || x+g.w > box.x+box.w {
			return
		}
		rotation := min(1., math.Abs(offset)/step)
		alpha *= 1 - resetEase((rotation-.58)/.40)
		if alpha <= 0 {
			return
		}
		cy := float64(height) * .54
		radius := step * .64
		bend := resetEase(rotation / .32)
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
			dstIdx := (box.y+y)*c.width + x
			for col := max(0, clip-x); col < g.w; col++ {
				idx := row*g.w + col
				lo, hi := g.mask[idx], g.mask[idx+g.w]
				if lo|hi != 0 {
					mask := float64(lo)*(1-mix) + float64(hi)*mix
					dst[dstIdx+col] = uint32(trackTint(white, tone, a*mask/255).argb())
				}
			}
		}
	}
	w := r.glyph['0'].w
	x := box.x
	if strings.HasPrefix(r.to, "$") {
		paint('$', x, 0, 1)
		x += r.glyph['$'].w
	} else if align == right {
		x += box.w - r.glyph['%'].w
		paint('%', x, 0, 1)
		for i := range next {
			x -= r.glyph[next[i]].w
		}
	}
	clip = max(x, box.x)
	if align == left {
		x -= int(math.Round(float64(added*w) * (1 - resetEase(t))))
	}
	bounce := 0.
	if run >= 1 {
		age := (run - 1) * resetContact.Seconds()
		bounce = -step * .115 * math.Sin(30*age) * math.Exp(-10*age) * (1 - resetEase((age-.18)/.15))
	}
	for i := range next {
		ch := next[i]
		if ch == '.' {
			paint(ch, x, 0, 1)
		} else {
			spin := resetEase((t - .14*float64(i)/float64(len(next))) / .86)
			if i < added {
				paint(ch, x, step*(1-spin)+bounce, spin)
			} else if old[i-added] == ch {
				paint(ch, x, bounce, 1)
			} else {
				paint(old[i-added], x, -step*spin, 1)
				paint(ch, x, step*(1-spin)+bounce, 1)
			}
		}
		x += r.glyph[ch].w
	}
	if align == left && strings.HasSuffix(r.to, "%") {
		paint('%', x, 0, 1)
	}
}
