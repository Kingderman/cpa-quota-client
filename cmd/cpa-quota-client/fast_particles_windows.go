package main

import "math"

// 两侧逐渐融入白底，中段保持平缓。按整行宽度归一化，窄窗和会话列表共用同一过渡。
func (l starLights) fadeBand(tone color) {
	p := l.clip
	left, right := max(0, p.x), min(l.stride, p.x+p.w)
	top, bottom := max(0, p.y), min(l.height, p.y+p.h)
	if left >= right || top >= bottom {
		return
	}
	row := l.data[top*l.stride+left : top*l.stride+right]
	for i := range row {
		u := 2*float64(i+left-p.x)/float64(max(1, p.w-1)) - 1
		row[i] = uint32(trackTint(white, tone, 1-u*u*u*u).argb())
	}
	for j := top + 1; j < bottom; j++ {
		copy(l.data[j*l.stride+left:j*l.stride+right], row)
	}
}

// 概览的项目、速度、缓存是独立的原生控件，连同父窗口间隙共用整行坐标。
func fastSessionBounds() rect {
	first, last := controls[idSessionPick].bounds, controls[idCache].bounds
	return rect{first.x, first.y, last.x + last.w - first.x, first.h}
}

func overviewTrend() rect {
	b := controls[idSpeed].bounds
	return rect{b.x + 119, b.y + b.h/2 - 9, 58, 18}
}

func (c *canvas) fastBackdrop(b, trend rect, hot bool) {
	depth := .13
	if hot {
		depth = .17
	}
	l := c.starLights(b)
	l.fadeBand(trackTint(white, fastBlue, depth))
	x, y, w, h := float64(b.x), float64(b.y), float64(b.w), float64(b.h)
	phase := 0.
	if c.fast.running {
		phase = math.Mod(c.fast.seconds, 4) / 4
	}
	pulse := func(t float64) float64 {
		return resetEase(1 - math.Abs(2*math.Mod(t, 1)-1))
	}
	// 逐像素淡出，长尾经过折线时也不会盖住采样点。概览单独避让闪电和速度标题。
	quiet := trend.inset(-5)
	single := !c.mini() && !c.listing()
	label := float64(controls[idSpeed].bounds.x)
	l.mask = func(x, y float64) float64 {
		d := max(float64(quiet.x)-x, x-float64(quiet.x+quiet.w), float64(quiet.y)-y, y-float64(quiet.y+quiet.h))
		if single {
			d = min(d, max(label-x, x-label-108))
		}
		return resetEase(d / 10)
	}
	for i := range max(6, b.w*b.h/550) {
		k := float64(i)
		u := .035 + .93*math.Mod(.61803399*k+.23, 1)
		sx := x + w*u + 4*(pulse(phase+.37*k)-.5)
		sy := y + h*(.10+.8*math.Mod(.75487767*k+.16, 1))
		glint := pulse(phase*float64(1+i%3) + .41421356*k)
		star := i%7 == 0
		r := 1. + .8*glint
		if star {
			r = 1.8 + 1.6*glint
		}
		l.glow(sx, sy, r, r, .22+.68*glint, white, star)
	}
	if !c.fast.running {
		return
	}
	// 流星分布在整条会话栏内，靠近文字中线时降低亮度。
	span := w - 20
	for i := range 4 + b.w/200 {
		k := float64(i)
		u := math.Mod(phase*float64(2+i%3)+.381966*k, 1)
		travel := span * u * (.72 + .28*u)
		head := x + 10 + travel
		v := .10 + .80*math.Mod(.618034*k+.06, 1)
		rise := h * (.055 + .075*math.Mod(.414214*k, 1))
		sy := y + h*v + (.5-u)*rise
		length := min(travel, (.24-.057*float64(i%3))*min(330., span))
		a := resetEase(u/.15) * resetEase((1-u)/.2) * (.45 + .55*resetEase(math.Abs(v-.5)/.38))
		r := .65 + .25*math.Mod(k*.72, 1)
		tint := white
		if i%3 == 2 {
			tint = trackTint(white, fastBlue, .40)
		}
		l.ray(head, sy, -length, rise*length/span, r, .68*a, tint)
		l.glow(head, sy, 2.7*r, 2.7*r, .86*a, tint, i%2 == 0)
	}
}

func (c *canvas) fastDial() {
	l := c.starLights(rect{floatInset, floatInset, 2 * floatRadius, 2 * floatRadius})
	phase := 0.
	if c.fast.running {
		phase = math.Mod(c.fast.seconds, 4) * math.Pi / 2
	}
	// 与玻璃盘面共用物理圆心。波纹只在最外侧四个逻辑像素内起伏，和额度弧留出白边。
	for j := range c.height {
		y := (float64(j) + .5 - float64(c.height)/2) / l.scale
		for i := range c.width {
			x := (float64(i) + .5 - float64(c.width)/2) / l.scale
			d2 := x*x + y*y
			if d2 < 25*25 || d2 > 31*31 {
				continue
			}
			angle := math.Atan2(y, x)
			edge := floatRadius - math.Sqrt(d2)
			wave := 3.05 + .66*math.Cos(3*angle-2*phase) + .35*math.Cos(2*angle-3*phase)
			light := .45 + .19*math.Cos(2*angle-2*phase) + .08*math.Cos(angle-phase)
			crest := 1.45 + .78*math.Cos(3*angle-2*phase+.8)
			a := light * resetEase((wave-edge)*l.scale+.5) * (1 - .77*bell((edge-crest)/.56))
			l.mix(i, j, 0, 0, a, fastBlue)
		}
	}
	if !c.fast.running {
		return
	}
	// 每颗流星沿圆内的一条弦加速，尾迹不越过入点。靠近读数的两条轨道降低亮度。
	const dx, dy = .8660254, -.5
	for i, offset := range [...]float64{-18, 11, -4, 18, 4, -11} {
		k := float64(i)
		t := math.Mod(.61803399*k+c.fast.seconds*float64(6+i%3)/4, 1)
		reach := math.Sqrt(27*27 - offset*offset)
		run := 2 * reach * t * (.6 + .4*t)
		x := floatCenter + dx*(run-reach) - dy*offset
		y := floatCenter + dy*(run-reach) + dx*offset
		a := resetEase(t/.12) * resetEase((1-t)/.19) * (.28 + .72*resetEase(math.Abs(offset)/14))
		tail := min(run, 8+12*t)
		l.ray(x, y, -dx*tail, -dy*tail, 1.2, .42*a, fastBlue)
		l.glow(x, y, 3.2, 3.2, .28*a, fastBlue, false)
		l.glow(x, y, 1.8, 1.8, a, white, false)
	}
}
