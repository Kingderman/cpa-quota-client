package main

import (
	"math"
	"unsafe"
)

// 所有光点与高光都写入轨道本身，透明边缘与不同缩放下的圆角共享同一套裁剪。
type trackState struct {
	pct, phase                  float64
	tiny                        bool
	light, power                float64
	lift, shake, ripple, impact float64
	appearance                  *starField
}

// 一种色系下用星群的密度和亮度表达余量，临界值只沿用原有红色警示。
type starField struct {
	start, end color
	density    float64
	radius     float64
}

func (s trackState) field() starField {
	switch {
	case s.pct >= 100:
		return starField{0x081d5d, 0x086ef0, 76, 10.2}
	case s.pct > 60:
		return starField{0x07265f, 0x056ed6, 48, 9.3}
	case s.pct > 30:
		return starField{0x0d3369, 0x166ac5, 31, 8.2}
	case s.pct > 10 || s.tiny:
		return starField{0x233f68, 0x29659e, 16, 7.2}
	default:
		return starField{0x922c3b, 0xcd4147, 8, 6.4}
	}
}

func trackTint(a, b color, t float64) color {
	if t <= 0 {
		return a
	}
	if t >= 1 {
		return b
	}
	f := uint32(t * 256)
	const rb = 0xff00ff
	const g = 0xff00
	return color((((uint32(a)&rb)*(256-f)+(uint32(b)&rb)*f)>>8)&rb | (((uint32(a)&g)*(256-f)+(uint32(b)&g)*f)>>8)&g)
}

func bell(d float64) float64 {
	return 1 / (1 + d*d)
}

func (s starField) transition(to starField, t float64) starField {
	return starField{
		start: trackTint(s.start, to.start, t), end: trackTint(s.end, to.end, t),
		density: s.density + (to.density-s.density)*t, radius: s.radius + (to.radius-s.radius)*t,
	}
}

// 细光尾沿弧线逐渐收束。两次流星错开经过，靠近端点时提前淡出。
type meteor struct {
	x, y, length, slope, opacity float64
}

func (s trackState) meteor(fill, offset, height, slope float64) meteor {
	t := (s.phase - offset) / .32
	if t <= 0 || t >= 1 || fill < 100 {
		return meteor{}
	}
	return meteor{
		x: 18 + (fill-58)*t, y: height + slope*(t-.5)*9, slope: slope,
		length: min(124., fill*.29), opacity: resetEase(t/.2) * resetEase((1-t)/.26),
	}
}

// 两段弧线采用相同的距离场。圆头和接近平直的边缘都按法向距离抗锯齿。
func capsuleAlpha(edge, y, h, radius, scale float64) float64 {
	d := math.Abs(y) - h
	if edge < radius {
		dy := max(0., d+radius)
		dx := radius - edge
		d = math.Sqrt(dx*dx+dy*dy) - radius
	}
	return min(1., max(0., .5-d*scale))
}

func (s trackState) section(x, glowX, h float64) (float64, float64) {
	if s.ripple == 0 {
		return h + s.lift, s.shake
	}
	wave := (x - glowX) / 68
	delta := s.ripple * bell(wave)
	return h + s.lift + delta, s.shake + .4*delta*math.Sin(2*wave)
}

// 每个物理像素内对星芒的曲线轮廓采样，避免尖角在缓慢移动时逐点跳变。
func starAlpha(x, y, r float64) float64 {
	var hits float64
	for _, dx := range [...]float64{-.375, -.125, .125, .375} {
		u := math.Abs(x + dx)
		for _, dy := range [...]float64{-.375, -.125, .125, .375} {
			v := math.Abs(y + dy)
			if u+v+4*u*v/r < r {
				hits++
			}
		}
	}
	return hits / 16
}

// 先按列计算透光与弹性形变。按物理像素覆盖率合成两段胶囊，避免低 DPI 时跳动。
func (c *canvas) drawBalanceTrack(b rect, s trackState) {
	c.finishGraphics()
	floatFlush.Call() // 直接写入 DIB 前先完成 GDI 的延迟绘制。
	pixels := unsafe.Slice((*uint32)(c.pixels), c.width*c.height)
	box := c.pixelBounds(b)
	scale := float64(box.w) / float64(b.w)
	width := float64(b.w)
	fill := width * min(100., max(0., s.pct)) / 100
	if fill > 0 || s.tiny {
		fill = max(fill, 1/scale)
	}
	gap := min(4., fill, width-fill)
	field := s.field()
	if s.appearance != nil {
		field = *s.appearance
	}
	center := float64(box.y) + float64(box.h)/2
	starX := max(fill/2, fill-19)
	angle := 2 * math.Pi * s.phase
	pulse := math.Sin(angle)
	glowX := starX * s.light
	flare := resetEase(s.impact/.13) * (1 - resetEase(s.impact))
	// 只点亮已经填充的部分。窄亮边先扫过，较宽的蓝白余辉随后消散。
	front := starX * (1 - resetRefill(s.impact))
	flash := resetEase(s.impact/.072) * (1 - resetEase((s.impact-.70)/.27))
	nebula := min(1., (field.density-8)/44)
	comet := s.meteor(fill, .03, -3.5, 1)
	if s.phase >= .5 {
		comet = s.meteor(fill, .51, 3.5, -1)
	}
	comet.opacity *= resetEase((field.density - 16) / 32)
	baseHeight := float64(b.h) / 2
	for i := range box.w {
		x := (float64(i) + .5) / scale
		edge := min(x, fill-x)
		filled := x < fill
		if !filled {
			edge = min(x-fill-gap, width-x)
		}
		if edge < 0 {
			continue
		}
		h, offset := s.section(x, glowX, baseHeight)
		radius := min(h, fill/2)
		if !filled {
			radius = min(h, (width-fill-gap)/2)
		}
		cy := center + offset*scale
		top, bottom := cy-h*scale, cy+h*scale
		col := color(0xe9ecf0)
		var ridge, fold, haze, mist, tailY, tail, beam, core, starGlow, arc, wake, echo, shock, afterglow float64
		if filled {
			col = trackTint(field.start, field.end, x/fill)
			// 将缓慢起伏的远景和近处的细光带分开，余量越少，星云越暗。
			u := x / width
			ridge = 8*math.Sin(10*u-angle) + 4*math.Sin(19*u+angle)
			fold = 9*math.Sin(13*u+angle+2) - 2
			haze = nebula * (.26 + .17*math.Cos(16*u-angle))
			mist = nebula * (.19 + .13*math.Sin(17*u+angle))

			d := x - glowX
			beam = s.power * bell(d/57)
			core = s.power * bell(d/18)
			starGlow = bell((x - starX) / 10)
			if comet.opacity > 0 {
				t := (comet.x - x) / comet.length
				if t > 0 && t < 1 {
					tailY = comet.y - comet.slope*t*(2+5*t)
					tail = comet.opacity * (1 - t) * (1 - t)
				}
			}
			if s.ripple > 0 {
				// 主星后方的两束光交错汇聚。抵达新读数时，回波从星心向左散开。
				arc = 11 * math.Sin(d/62) * math.Cos(d/137+angle)
				wake = s.power * bell(d/166)
				echo = flare * bell((d+92*math.Sin(math.Pi*s.impact))/32)
			}
			if flash > 0 {
				// 光波前方压暗，后方保留亮度，直到整段余额重新点亮后再一起回落。
				afterglow = flash * resetEase((x-front+38)/74)
				col = trackTint(col, 0x061950, .65*(flash-afterglow))
				shock = flash * (.62*bell((x-front)/12) + .38*bell((x-front)/41))
			}
		}
		for j := max(0, int(top)); j < min(c.height, int(math.Ceil(bottom))); j++ {
			y := (float64(j) + .5 - cy) / scale
			coverage := capsuleAlpha(edge, y, h, radius, scale)
			if coverage == 0 {
				continue
			}
			tone := col
			if filled {
				tone = trackTint(tone, 0x7760ff, haze*bell((y-fold)/7))
				tone = trackTint(tone, 0x36dcff, mist*bell((y-ridge)/6))
				if tail > 0 {
					tone = trackTint(tone, 0x9deeff, tail*.64*bell((y-tailY)/2.8))
					tone = trackTint(tone, white, tail*bell((y-tailY)/(.35+.56*tail)))
				}
				if s.power > 0 {
					tone = trackTint(tone, 0x44ceff, .62*beam)
					if wake > 0 {
						tone = trackTint(tone, 0xa180ff, .75*wake*bell((y-arc)/5))
						tone = trackTint(tone, 0xb7fcff, wake*(.37*bell((y+arc)/4)+.60*bell((y+arc)/.8)))
						tone = trackTint(tone, 0xffe0a0, wake*.91*bell((y-arc)/1.12))
						tone = trackTint(tone, 0xb497ff, echo*.77)
					}
					tone = trackTint(tone, white, core*(.54*bell(y/5)+.36*bell(y/1.5)))
				}
				if flash > 0 {
					tone = trackTint(tone, 0x118aff, afterglow*.50)
					tone = trackTint(tone, 0x55e3ff, afterglow*(.18+.48*bell((y-ridge)/7)))
					tone = trackTint(tone, white, shock*(.59+.41*bell(y/7))+afterglow*(.30*bell((y-ridge)/2.2)+.18*bell(y/6)))
				}
				if fill >= 22 {
					tone = trackTint(tone, white, (.34+.08*pulse+.44*flare)*starGlow*bell(y/5)+(.21+.46*flare)*bell((x-starX)/33)*bell(y/1.1))
				}
			}
			pixels[j*c.width+box.x+i] = uint32(trackTint(white, tone, coverage).argb())
		}
	}
	if fill < 22 {
		return
	}
	// 星屑与星芒共用同一裁剪轮廓，在波峰和轨道圆头处平滑隐去。
	star := func(x, y, r, alpha float64, point bool) {
		if x <= 0 || x >= fill || alpha <= 0 {
			return
		}
		_, offset := s.section(x, glowX, baseHeight)
		cx, cy := float64(box.x)+x*scale, center+(y+offset)*scale
		r *= scale
		extent := r*1.8 + 1
		for i := max(box.x, int(cx-extent)); i < min(box.x+box.w, int(cx+extent)+1); i++ {
			colX := (float64(i-box.x) + .5) / scale
			edge := min(colX, fill-colX)
			if edge <= 0 {
				continue
			}
			h, shift := s.section(colX, glowX, baseHeight)
			dx := float64(i) + .5 - cx
			for j := max(0, int(cy-extent)); j < min(c.height, int(cy+extent)+1); j++ {
				dy := float64(j) + .5 - cy
				dist := (dx*dx + dy*dy) / (r * r)
				// 微小星尘用连续衰减的圆形光斑，星芒另叠一层柔和的衍射光。
				a := 1 / (1 + dist*(1+.85*dist))
				if point {
					a *= .23
					if math.Abs(dx)+math.Abs(dy) < r+1 {
						a += starAlpha(dx, dy, r)
					}
				}
				yy := (float64(j)+.5-center)/scale - shift
				clip := capsuleAlpha(edge, yy, h, min(h, fill/2), scale)
				idx := j*c.width + i
				pixels[idx] = uint32(trackTint(color(pixels[idx]&0xffffff), white, alpha*min(1., a)*clip).argb())
			}
		}
	}
	for i := range int(math.Ceil(field.density * 1.7)) {
		// 两层星光以不同速度漂移，同一位置的亮度始终连续。
		seed := float64(i) * 2.39996323
		depth := float64(i % 2)
		theta := (1+depth)*angle + seed
		x := 11 + width*math.Mod(float64(i)*.61803399, 1) + (2+depth*4)*math.Sin(theta)
		a := resetEase((starX-17-x)/12) * min(1., field.density*1.7-float64(i))
		if a <= 0 {
			continue
		}
		y := 10*math.Sin(seed*3.2) + 1.55*math.Cos(theta)
		t := .5 + .5*math.Sin(theta+seed)
		if i%15 == 4 {
			star(x, y*.72, 2.6+1.8*t, (.7+.3*t)*a, true)
		} else {
			star(x, y, .65+.25*depth+.43*t, (.37+depth*.18+.37*t)*a, false)
		}
	}
	star(comet.x, comet.y, 3.9, comet.opacity, true)
	if s.ripple > 0 {
		// 星屑沿不同弧线离开主星，折返时前后两簇交替淡出和淡入。
		fade := resetEase(s.impact / .4)
		for i := range 28 {
			seed := float64(i) * 2.39996323
			t := math.Mod(float64(i)*.61803399+(2.7+.68*math.Sin(seed))*s.phase, 1)
			d := 10 + (141+52*math.Cos(seed*3.7))*t
			y := (3 + 10*t) * math.Sin(seed*2.6+angle+t*2.5)
			a := s.power * math.Sin(math.Pi*t)
			r := 1.65 - .68*t
			if i%5 == 0 {
				r += 2
			}
			star(glowX-d, y, r, a*(1-fade), i%5 == 0)
			star(glowX+d, -y, r, a*fade, i%5 == 0)
		}
	}
	star(starX, 0, field.radius+.6*pulse+4*flare, 1, true)
	star(starX-12, -5, 3.5-.5*pulse, min(1., (field.density-31)/17), true)
	star(starX-20, 4, 3.8+.55*pulse, (field.density-48)/30, true)
}
