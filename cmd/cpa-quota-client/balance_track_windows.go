package main

import (
	"math"
	"unsafe"
)

// 蓝色或红色的终点始终是实际余额。未填充的部分只用中性色标记。
func (c *canvas) trackPattern(b rect, w int, pct float64, empty bool) {
	y := b.y + b.h/2
	p := c.balancePhase
	for i := 1; i < 20; i++ {
		d := b.w * i / 20
		if d <= w+20 {
			continue
		}
		h := 2
		if i%5 == 0 {
			h = 4
		}
		c.box(rect{b.x + d - 1, y - h, 2, h * 2}, 1, white)
	}
	if empty {
		for i := range 5 {
			x := b.x + 118 + i*145
			h := 4 + int(2*math.Sin(4*math.Pi*p+float64(i)))
			c.shape(0xa3a8ae, 1.4, x-h, y-3, x+h, y-3, x-h, y+3, x+h, y+3)
		}
		return
	}
	switch {
	case pct >= 100:
		c.wave(b, w, p, 0x2383e8, 2.3)
		for i := range 30 {
			x := b.x + 12 + i*25
			d := float64(i)*2.4 + 4*math.Pi*p
			r := int(math.Round(2 + 1.5*math.Cos(d)))
			if i%3 == 0 {
				c.glint(x, y, r+1, white)
			} else {
				c.dot(x, y+int(3*math.Sin(d)), 1, 0xafe7ff)
			}
		}
	case pct > 60:
		c.wave(b, w, p, 0x2689eb, 2.6)
		c.wave(b, w, .5-p, 0x67c4ff, 1.3)
		for i := range 3 {
			x := int(math.Mod(p+float64(i)/3, 1) * float64(w))
			if x < 8 || x > w-18 {
				continue
			}
			c.glint(b.x+x, y, 4, white)
		}
	case pct > 30:
		for x := 10; x < w-16; x += 22 {
			offset := math.Mod(float64(x)/float64(w)-p+1, 1)
			h := 2 + int(3*math.Pow(math.Cos(math.Pi*offset), 6))
			c.shape(0x8dd8ff, 1.7, b.x+x-2, y-h, b.x+x+2, y, b.x+x-2, y+h)
		}
	case pct > 10:
		for x := 10; x < w-20; x += 20 {
			c.shape(0x7fc5ff, 3, b.x+x-2, y+3, b.x+x+2, y-3)
		}
	default:
		// 低余额的脉冲留在已填充区，不能给极小余额补长度。
		if w >= 48 {
			x := b.x + (w-13)/2
			h := int(3 + 2*math.Pow(math.Sin(6*math.Pi*p), 4))
			c.shape(white, 1.6, b.x+6, y, x-7, y, x-4, y+2, x, y-h, x+4, y+3, x+7, y, b.x+w-15, y)
		}
	}
}

// 只在最终提交路径时换算像素，避免细波纹在低 DPI 上逐像素跳变。
func (c *canvas) wave(b rect, w int, phase float64, col color, thickness float64) {
	if w < 22 {
		return
	}
	scale := float64(c.dpi) / 96
	pts := make([]float32, 0, w/2+2)
	for i := 6; i < w-6; i += 4 {
		x := float64(i)
		y := 2.7*math.Sin(2*math.Pi*(x/108-2*phase)) + .9*math.Sin(2*math.Pi*(x/63+phase))
		pts = append(pts, float32(float64(b.x+i)*scale-float64(c.originX)), float32((float64(b.y+b.h/2)+y)*scale-float64(c.originY)))
	}
	pen := c.pen(col, thickness)
	defer deletePen.Call(pen)
	drawLines.Call(c.g(), pen, uintptr(unsafe.Pointer(&pts[0])), uintptr(len(pts)/2))
}
