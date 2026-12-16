package main

import (
	"math"
	"unsafe"
)

// 叠加在现有 DIB 上，不建立透明窗口。坐标相对额度条左端的中线，单位为逻辑像素。
type resetLights struct {
	data                 []uint32
	stride, height       int
	x0, y0, scale, width float64
	textEnd              float64
}

func (c *canvas) resetLights(bar rect, textEnd float64) resetLights {
	c.finishGraphics()
	floatFlush.Call()
	b := c.pixelBounds(bar)
	return resetLights{
		data:   unsafe.Slice((*uint32)(c.pixels), c.width*c.height),
		stride: c.width, height: c.height,
		x0: float64(b.x), y0: float64(b.y) + float64(b.h)*.5,
		scale: float64(b.w) / float64(bar.w), width: float64(bar.w), textEnd: textEnd,
	}
}

// 额度数字可能很长。越过轨道上方时只借用两组读数之间的空白，靠近文字前渐隐。
func (l *resetLights) mix(i, j int, x, y, a float64, tint color) {
	if a <= 0 {
		return
	}
	if l.textEnd > 0 {
		a *= resetEase((26-y)/13) * resetEase((78+y)/16)
		if y < -12 {
			free := resetEase((x-l.textEnd)/24) * resetEase((l.width-132-x)/26)
			a *= 1 - (1-free)*resetEase((-12-y)/13)
		}
	} else {
		a *= resetEase((19 - math.Abs(y)) / 5)
	}
	edge := min(x, l.width-x)
	a *= resetEase(edge / (7 + 20*resetEase((math.Abs(y)-8)/12)))
	if a < 1./256 {
		return
	}
	idx := j*l.stride + i
	base := color(l.data[idx] & 0xffffff)
	l.data[idx] = uint32(trackTint(base, tint, a).argb())
}

// 光晕使用渐变衰减，星芒和常驻星空共享曲线采样，边缘随屏幕缩放。
func (l *resetLights) glow(x, y, w, h, a float64, tint color, star bool) {
	if a <= 0 || w <= 0 || h <= 0 {
		return
	}
	cx, cy := l.x0+x*l.scale, l.y0+y*l.scale
	rx, ry := w*l.scale, h*l.scale
	left, right := max(0, int(cx-rx-1)), min(l.stride, int(cx+rx+2))
	for j := max(0, int(cy-ry-1)); j < min(l.height, int(cy+ry+2)); j++ {
		dy := float64(j) + .5 - cy
		for i := left; i < right; i++ {
			dx := float64(i) + .5 - cx
			f := 1 - dx*dx/(rx*rx) - dy*dy/(ry*ry)
			if star {
				if math.Abs(dx)+math.Abs(dy) > rx+1 {
					continue
				}
				f = starAlpha(dx, dy, rx)
			} else {
				if f <= 0 {
					continue
				}
				f = f * f * f
			}
			l.mix(i, j, x+dx/l.scale, y+dy/l.scale, f*a, tint)
		}
	}
}

// 彗尾从星心向后收细，沿法线计算像素覆盖率，避免斜线在低倍缩放时闪烁。
func (l *resetLights) ray(x, y, dx, dy, r, a float64, tint color) {
	length := math.Hypot(dx, dy)
	if length < .5 || a <= 0 {
		return
	}
	cx, cy := l.x0+x*l.scale, l.y0+y*l.scale
	pad := r*l.scale + 1
	left, right := max(0, int(cx+min(0., dx)*l.scale-pad)), min(l.stride, int(cx+max(0., dx)*l.scale+pad)+1)
	top, bottom := max(0, int(cy+min(0., dy)*l.scale-pad)), min(l.height, int(cy+max(0., dy)*l.scale+pad)+1)
	for j := top; j < bottom; j++ {
		v := (float64(j) + .5 - cy) / l.scale
		for i := left; i < right; i++ {
			u := (float64(i) + .5 - cx) / l.scale
			t := (u*dx + v*dy) / (length * length)
			if t < 0 || t > 1 {
				continue
			}
			d := math.Abs(u*dy-v*dx) / length
			f := min(1., .5+(r*(1-t)-d)*l.scale)
			l.mix(i, j, x+u, y+v, f*a*(1-t), tint)
		}
	}
}

func (l resetLights) gather(s trackState, t float64) {
	// 极低或零余额时依旧能看见汇聚的光，底下的轨道保持真实长度。
	fill := s.pct * l.width / 100
	origin := max(14., max(fill/2, fill-19)*s.light)
	energy := resetEase(t / .6)
	clock := .25*t + 2.1*t*t
	intensity := resetEase(t/.23) * (1 - resetEase((t-.79)/.21))
	for i := range 19 {
		k := float64(i)
		seed := k * 2.39996323
		u := math.Mod(.61803399*k+clock*(1+.16*math.Cos(seed)), 1)
		side := 1.
		if i%3 == 0 {
			side = -1
		}
		d := side * (40 + 200*(.5+.5*math.Sin(3.2*seed))) * (1 - u*u)
		x := origin + d
		if x < 0 || x > l.width {
			continue
		}
		y := s.shake + (4+12*(1-u))*math.Sin(2.7*seed+u*2.5)
		a := intensity * math.Sin(math.Pi*u) * (.52 + .48*energy)
		tint := color(0x178bff)
		if i%2 == 0 {
			tint = 0x7976ff
		}
		tint = trackTint(tint, 0xc2faff, resetEase((fill+3-x)/9))
		l.ray(x, y, side*(9+energy*u*64), y*.45, .95, a, tint)
		l.glow(x, y, 6, 4, a*.45, tint, false)
		l.glow(x, y, 2.1+u, 2.1+u, a, tint, true)
	}
	// 心跳先慢后快，在冲刺时收束成一道高光。
	pulse := .5 + .5*math.Cos(2*math.Pi*(t+4*t*t))
	f := resetEase(t/.42) * (1 - resetEase((t-.9)/.1))
	l.glow(origin, s.shake, 46+32*pulse, 20+7*pulse, .44*f, 0x378aff, false)
	l.glow(origin, s.shake, 90+80*energy, 3, .92*f, 0xcdffff, false)
	r := 9 + 4*energy + 3*pulse
	l.glow(origin, s.shake, r, r, f, white, true)
}

// 回波卷起一弧余光，光头沿拱线滑回轨道。两端与条内星光交接时逐渐转白。
func (l *resetLights) arc(origin, crest, t float64) {
	// 先在两组数字之间确定起落点，避免弧线经过文字时断成几截。
	origin = min(origin, l.width-148)
	crest = max(crest, l.textEnd+18)
	span := origin - crest
	if span < 80 || t > .86 {
		return
	}
	a := resetEase((span-80)/170) * resetEase(t/.24) * (1 - resetEase((t-.47)/.39))
	peak := 56 * math.Sin(math.Pi*t)
	head := min(1., t/.81)
	for i := max(0, int(l.x0+crest*l.scale)); i < min(l.stride, int(l.x0+origin*l.scale)); i++ {
		x := (float64(i) + .5 - l.x0) / l.scale
		u := (origin - x) / span
		d := head - u
		if d < 0 {
			continue
		}
		y := -peak * 4 * u * (1 - u)
		fade := a * bell(d/.27) * resetEase(u/.13)
		tint := trackTint(0x178aff, 0x9078ff, resetEase(d/.4))
		tint = trackTint(tint, white, resetEase((y+20)/9))
		cy := l.y0 + y*l.scale
		for j := max(0, int(cy-7*l.scale)); j < min(l.height, int(cy+7*l.scale)+1); j++ {
			v := (float64(j) + .5 - cy) / l.scale
			f := .65*bell(v/.68) + .27*bell(v/2.9)
			l.mix(i, j, x, y+v, fade*f, tint)
		}
	}
	x := origin - head*span
	y := -peak * 4 * head * (1 - head)
	l.glow(x, y, 23, 10, .36*a, 0x64bbff, false)
	l.glow(x, y, 8, 8, a, 0x2586fe, true)
	l.glow(x, y, 4, 4, a, white, true)
}

func (r *resetEffect) burst(c *canvas, p float64) {
	t := (p*float64(resetDuration) - float64(resetContact)) / float64(resetBurst)
	if t <= 0 || t >= 1 || r.to <= 0 {
		return
	}
	_, value, _ := c.balanceText()
	size := c.fitNumber(value, -52, 610)
	l := c.resetLights(r.track, float64(c.widthOf(value, size, true)+12))
	fill := r.to * l.width / 100
	x := max(14., max(fill/2, fill-19))
	flash := resetEase(t/.075) * (1 - resetEase(t/.56))
	spread := 1 - math.Pow(1-t, 3)
	// 先在落点闪出星核，随后一道蓝紫余光沿轨道反向掠过。
	l.glow(x, 0, 104+185*spread, 35, .74*flash, 0x3888ff, false)
	l.glow(x, 0, 205+165*spread, 9, .98*flash, 0xbcfaff, false)
	l.glow(x, 0, 37, 31, .95*flash, 0xf6ffff, false)
	radius := 15 + 13*flash
	l.glow(x, 0, radius, radius, flash, white, true)
	crest := min(x, 14+(x-14)*(1-spread))
	wave := math.Sin(math.Pi * t)
	l.glow(crest, 0, 145, 36, .56*wave, 0x8566ff, false)
	l.glow(crest, 0, 99, 18, .88*wave, 0x85eaff, false)
	l.ray(crest, 0, 220, 0, 2.7, wave, white)
	l.glow(crest, 0, 17, 17, wave, white, true)
	l.arc(x, crest, t)
	// 不同深度的星屑在回波经过时依次抛起，末段受重力下坠。
	for i := range 58 {
		k := float64(i)
		seed := k * 2.39996323
		band := math.Mod(k*.61803399, 1)
		delay := .4 * band
		if i%3 == 0 {
			delay = 0
		}
		age := (t - delay) / (1 - delay)
		if age <= 0 {
			continue
		}
		speed := 1 - (1-age)*(1-age)
		start := 14 + (x-14)*math.Pow(1-delay, 3)
		dx := (52 + 156*math.Cos(seed*2.7)) * speed
		if x > l.width*.8 && delay == 0 {
			dx = -math.Abs(dx)
		}
		dy := -(46+40*math.Sin(seed*3.7))*speed + 36*age*age
		if i%5 == 0 {
			dy = 23*speed + 6*age
		}
		px, py := start+dx, dy
		a := resetEase(age/.12) * (1 - resetEase((age-.23)/.77))
		tint := [...]color{0x278bff, 0x8073ff, 0x40caff, 0x0066df, 0xffbb49}[i%5]
		tint = trackTint(tint, white, resetEase((17-math.Abs(py))/7)*resetEase((fill-px)/7))
		l.ray(px, py, -dx*.38*(1-age), 8*age*age-.39*dy*(1-age), .82, .94*a, tint)
		rad := 1.7 + 1.5*(.5+.5*math.Cos(seed))
		if i%4 == 0 {
			rad += 3
		}
		l.glow(px, py, rad*2.2, rad*2.2, .28*a, tint, false)
		l.glow(px, py, rad, rad, a, tint, true)
	}
}
