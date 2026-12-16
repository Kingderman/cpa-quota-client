package main

import (
	"math"
	"unsafe"
)

// 直接叠加在控件的 DIB 上。星芒、光晕共用逻辑坐标，裁剪在物理像素上完成。
type starLights struct {
	data           []uint32
	stride, height int
	x0, y0, scale  float64
	clip           rect
	mask           func(x, y float64) float64
	width, textEnd float64
}

func (c *canvas) starLights(clip rect) starLights {
	c.finishGraphics()
	floatFlush.Call()
	return starLights{
		data:   unsafe.Slice((*uint32)(c.pixels), c.width*c.height),
		stride: c.width, height: c.height,
		x0: -float64(c.originX), y0: -float64(c.originY),
		scale: float64(c.dpi) / 96, clip: c.pixelBounds(clip),
	}
}

func (c *canvas) resetLights(bar rect, textEnd float64) starLights {
	l := c.starLights(rect{})
	b := c.pixelBounds(bar)
	l.x0, l.y0 = float64(b.x), float64(b.y)+float64(b.h)*.5
	l.width, l.textEnd = float64(bar.w), textEnd
	l.scale = float64(b.w) / l.width
	return l
}

func (l *starLights) mix(i, j int, x, y, a float64, tint color) {
	if a < 1./256 {
		return
	}
	if l.width > 0 {
		a = l.resetOpacity(x, y, a)
	} else if i < l.clip.x || i >= l.clip.x+l.clip.w || j < l.clip.y || j >= l.clip.y+l.clip.h {
		return
	} else if l.mask != nil {
		a *= l.mask(x, y)
	}
	if a < 1./256 {
		return
	}
	idx := j*l.stride + i
	base := color(l.data[idx] & 0xffffff)
	l.data[idx] = uint32(trackTint(base, tint, a).argb())
}

// 额度数字可能很长。越过轨道上方时只借用两组读数之间的空白，靠近文字前渐隐。
func (l *starLights) resetOpacity(x, y, a float64) float64 {
	// 亮带中部不需要裁剪。只在边缘计算淡出，降低高倍缩放时的合成开销。
	if l.textEnd > 0 {
		if y > 13 {
			a *= resetEase((26 - y) / 13)
		}
		if y < -62 {
			a *= resetEase((78 + y) / 16)
		}
		if y < -12 && (x < l.textEnd+24 || x > l.width-158) {
			free := resetEase((x-l.textEnd)/24) * resetEase((l.width-132-x)/26)
			a *= 1 - (1-free)*resetEase((-12-y)/13)
		}
	} else if math.Abs(y) > 14 {
		a *= resetEase((19 - math.Abs(y)) / 5)
	}
	if edge := min(x, l.width-x); edge < 27 {
		a *= resetEase(edge / (7 + 20*resetEase((math.Abs(y)-8)/12)))
	}
	return a
}

// 光晕使用渐变衰减，星芒和常驻星空共享曲线采样，边缘随屏幕缩放。
func (l *starLights) glow(x, y, w, h, a float64, tint color, star bool) {
	if a <= 0 || w <= 0 || h <= 0 {
		return
	}
	cx, cy := l.x0+x*l.scale, l.y0+y*l.scale
	rx, ry := w*l.scale, h*l.scale
	left, right := max(0, int(cx-rx-1)), min(l.stride, int(cx+rx+2))
	invX, invY := 1/(rx*rx), 1/(ry*ry)
	for j := max(0, int(cy-ry-1)); j < min(l.height, int(cy+ry+2)); j++ {
		dy := float64(j) + .5 - cy
		row := 1 - dy*dy*invY
		for i := left; i < right; i++ {
			dx := float64(i) + .5 - cx
			f := row - dx*dx*invX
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
func (l *starLights) ray(x, y, dx, dy, r, a float64, tint color) {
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
		// 斜长光束只扫描当前行穿过笔锋的区间。
		lo, hi := left, right
		if math.Abs(dy) > 1 {
			center := cx + v*l.scale*dx/dy
			half := pad * length / math.Abs(dy)
			lo = max(lo, int(center-half))
			hi = min(hi, int(center+half)+1)
		}
		for i := lo; i < hi; i++ {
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

func (l starLights) gather(s trackState, t float64, reverse bool) {
	// 极低或零余额时依旧能看见汇聚的光，底下的轨道保持真实长度。
	fill := s.pct * l.width / 100
	origin := max(14., max(fill/2, fill-19)*s.light)
	l.chargeStreams(origin, fill, t, reverse)
	energy := resetEase(t / .6)
	clock := .33*t + 3.45*t*t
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
	pulse := .5 + .5*math.Cos(2*math.Pi*(1.5*t+5.5*t*t))
	f := resetEase(t/.42) * (1 - resetEase((t-.9)/.1))
	l.glow(origin, s.shake, 46+32*pulse, 20+7*pulse, .44*f, 0x378aff, false)
	l.glow(origin, s.shake, 90+80*energy, 3, .92*f, 0xcdffff, false)
	r := 9 + 4*energy + 3*pulse
	l.glow(origin, s.shake, r, r, f, white, true)
}

// 两束光丝加速旋入，落点始终跟随主星。
func (l *starLights) chargeStreams(origin, fill, t float64, reverse bool) {
	strength := resetEase(t/.18) * (1 - resetEase((t-.50)/.27))
	if strength <= 0 {
		return
	}
	angle := 2 * math.Pi * (t + 6*t*t)
	width := min(430., l.width-origin)
	if reverse {
		width = -min(430., origin)
	}
	if math.Abs(width) < 20 {
		return
	}
	for _, sign := range [...]float64{-1, 1} {
		u := math.Mod(.12+1.6*t+4.4*t*t+.135*sign, 1)
		reach := width * (1 - u*u)
		head := origin + reach
		line := func(dx float64) float64 {
			return sign * 13 * math.Sin(angle+dx/64) * resetEase(math.Abs(dx)/65)
		}
		a := strength * math.Sin(math.Pi*u)
		col := color(0x187eff)
		if sign < 0 {
			col = 0x8d64ff
		}
		if width < 0 {
			col = 0xb6edff
		}
		lo := max(0, int(l.x0+(origin+min(0., width))*l.scale))
		hi := min(l.stride, int(l.x0+(origin+max(0., width))*l.scale))
		for i := lo; i < hi; i++ {
			x := (float64(i) + .5 - l.x0) / l.scale
			y := line(x - origin)
			v := (x - head) / width
			f := (.23*strength + .77*a*bell(v/.16)) * resetEase(1-math.Abs((x-origin)/width))
			tint := trackTint(col, white, resetEase((fill-x)/24))
			cy := l.y0 + y*l.scale
			for j := max(0, int(cy-6*l.scale)); j < min(l.height, int(cy+6*l.scale)+1); j++ {
				d := (float64(j) + .5 - cy) / l.scale
				l.mix(i, j, x, y+d, f*(.60*bell(d/.8)+.29*bell(d/3.1)), tint)
			}
		}
		y := line(reach)
		l.glow(head, y, 26, 7, .54*a, col, false)
		l.glow(head, y, 5, 5, a, col, true)
		l.glow(head, y, 2.6, 2.6, a, white, true)
		// 两颗近景星沿椭圆盘旋，最后收进光核。
		radius := (36 + 32*math.Sin(math.Pi*t)) * (1 - resetEase((t-.38)/.27))
		x := origin + sign*radius*math.Cos(angle)
		y = sign * 14 * math.Sin(angle) * min(1., radius/29)
		tint := trackTint(col, white, resetEase((fill-x)/18))
		l.glow(x, y, 10, 6, .52*strength, tint, false)
		l.glow(x, y, 4, 4, strength, tint, true)
	}
}

// 冲击波以额度末端为圆心，放射线偏向已经填充的轨道。
func (l *starLights) nova(x, t float64) {
	if t <= 0 || t >= 1 {
		return
	}
	rise := resetEase(t / .09)
	energy := rise * (1 - resetEase((t-.12)/.66))
	spread := 1 - math.Pow(1-t, 3)
	cy := 0.
	rx, ry := 30+258*spread, 10+39*spread
	// 椭圆冲击波内侧有一条冷白的亮边，外侧为淡蓝衍射光。
	if energy > 0 {
		for i := max(0, int(l.x0+(x-rx-14)*l.scale)); i < min(l.stride, int(l.x0+(x+rx+14)*l.scale)); i++ {
			u := (float64(i) + .5 - l.x0) / l.scale
			dx := (u - x) / rx
			edge := math.Sqrt(max(0., 1-dx*dx)) * ry
			fade := energy * resetEase((1-math.Abs(dx))/.13)
			for _, sign := range [...]float64{-1, 1} {
				y := cy + sign*edge
				if y > 33 {
					continue
				}
				line := l.y0 + y*l.scale
				for j := max(0, int(line-11*l.scale)); j < min(l.height, int(line+11*l.scale)+1); j++ {
					d := (float64(j) + .5 - line) / l.scale
					halo := .46*bell(d/3.7) + .54*bell(d/1.15)
					col := trackTint(0x2b77ff, 0x9e69ff, dx*.5+.5)
					col = trackTint(col, white, .96*bell((d+sign*1.45)/.78))
					l.mix(i, j, u, y+d, fade*halo, col)
				}
			}
		}
		l.glow(x, cy, 179, 39, .92*energy, 0x315aff, false)
		l.glow(x, cy, 75, 44, .94*energy, 0x42dcff, false)
	}
	// 两层放射线从同一星核出发，先拉长再断开为带尾迹的星屑。
	bias := resetEase((x/l.width - .55) / .34)
	count := 46 - int(12*bias)
	for i := range count {
		k := float64(i)
		angle := (k + .5 + .39*math.Sin(3.7*k)) * math.Pi / float64(count)
		angle += bias * (.58*math.Pi - .48*angle)
		seed := k * 2.39996323
		sn, cs := math.Sincos(angle)
		life := max(0., (t-.065*math.Sin(seed)*math.Sin(seed))/.935)
		d := 1 - math.Pow(1-life, 3)
		v := .64 + .36*math.Sin(1.7*seed)
		dx := cs * (158 + 315*v) * d
		dy := -sn*(33+65*v)*d*d + 41*life*life
		// 靠近百分比时先贴着轨道飞行，进入留白再向上散开。
		px := x + dx
		dy *= .15 + .85*resetEase((l.width-98-px)/106)
		py := cy + dy
		a := resetEase(life/.09) * (1 - resetEase((life-.23)/.77))
		col := [...]color{0x1686fc, 0x65cdff, 0x5250e2, 0x009fe8, 0xffab32}[i%5]
		col = trackTint(col, white, resetEase((py+21)/10))
		tail := .93 * (1 - resetEase(life/.68))
		if dx < 0 && py < -15 {
			tail = min(tail, max(0., (l.width-117-px)/-dx))
		}
		l.ray(px, py, -dx*tail, -dy*tail, .71+.55*v, .91*a, col)
		if i%3 == 0 {
			l.ray(px, py, -dx*tail, -dy*tail, .42, .8*a, white)
		}
		r := 1.6 + 1.8*v
		if i%6 == 2 {
			r += 4
		}
		l.glow(px, py, 2.6*r, 2.6*r, .38*a, col, false)
		l.glow(px, py, r, r, a, col, true)
	}
	// 星核在射线之上，收束时留下水平光痕。
	radius := 11 + 19*energy
	l.glow(x, cy, 300, 7, energy, 0xcafaff, false)
	l.glow(x, cy, 94, 2, energy, white, false)
	l.glow(x, cy, radius, radius, energy, white, true)
}

func (r *resetEffect) burst(c *canvas, p float64) {
	t := (p*float64(resetDuration) - float64(resetContact)) / float64(resetBurst)
	t = (t - .043) / .957
	if t <= 0 || t >= 1 || r.to <= 0 {
		return
	}
	_, value, _ := c.balanceText()
	size := c.fitNumber(value, -52, 610)
	l := c.resetLights(r.track, float64(c.widthOf(value, size, true)+12))
	fill := r.to * l.width / 100
	x := max(fill/2, fill-19)
	// 只有真实的余额端点爆发。向左流动的是光带，不再带着第二个星核。
	l.nova(x, t)
	impact := (p*float64(resetDuration)-float64(resetContact))/float64(resetDuration-resetContact) - .027
	crest := x * (1 - resetRefill(impact))
	wave := resetEase(t/.19) * (1 - resetEase((t-.60)/.4))
	l.glow(crest, 0, 96, 32, .24*wave, 0x5389ff, false)
	l.glow(crest, 0, 68, 17, .36*wave, 0x9eeeff, false)
	// 辉光沿来路点亮细星，星屑落在波面之后。
	for i := range 36 {
		k := float64(i)
		seed := k * 2.39996323
		u := math.Mod(k*.61803399, 1)
		px := x * (1 - u)
		d := px - crest
		if d < 0 {
			continue
		}
		a := wave * resetEase(d/24) * bell(d/122)
		dy := math.Sin(seed*1.3) * (5 + 21*resetEase(d/86))
		tint := trackTint(0x359dff, white, resetEase((18-math.Abs(dy))/8))
		l.ray(px, dy, 24+23*math.Sin(seed), -dy*.3, .83, a, tint)
		l.glow(px, dy, 3.5, 3.5, a, tint, true)
	}
}
