package main

import "math"

// Fast 只在标记周围改变透明度，读数、坐标和实际曲线保持静止。
func (c *canvas) fastPulse(x, y, r int) {
	if !c.fast.running {
		return
	}
	alpha := uintptr(34 + 24*math.Sin(c.fast.seconds*math.Pi))
	c.boxARGB(rect{x - r, y - r, 2 * r, 2 * r}, r, alpha<<24|uintptr(blue))
}

func (c *canvas) drawFastSummary(name, value string) {
	b := fastSummaryBounds
	c.fastPulse(b.x+26, 157, 14)
	unitX := b.x + 24 + c.widthOf(value, -30, true)
	c.icon("priorityBolt", b.x+26, 157, fastBlue)
	c.text(rect{b.x + 42, 143, 185, 28}, name, -14, ink, left)
	c.number(rect{b.x + 18, 168, 180, 42}, value, -30, ink, left)
	if value != "—" {
		c.number(rect{unitX, 174, 58, 36}, "TPS", -16, body, left)
	}
}
