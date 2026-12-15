package main

import (
	"math"
	"unsafe"
)

const (
	fastInk   color = 0x09479e
	fastBlue  color = 0x0866e4
	fastPaper color = 0xf0f7ff
)

// 所有轨迹固定相位和种子，速度按远近分层。每四秒恰好走完整数次，
// 越过视口后才重生，所以掉帧、重复绘制和循环预览不会闪跳。
type fastRay struct {
	phase, cycles float64
	source, slope float64
	depth         float64
	tint          color
}

var fastRays = func() (rays [43]fastRay) {
	hues := [...]color{0x317eff, 0x079de9, 0x7256fa, 0x0f59ff, 0x20beda}
	for i := range rays {
		// 三组低差异序列避免小面积内的粒子成团或同时消失。
		n := float64(i)
		depth := math.Mod(n*.41421356237+.43, 1)
		y := math.Mod(n*.754877666+.16, 1)
		rays[i] = fastRay{
			phase:  math.Mod(n*.618033989+.07, 1),
			cycles: 3 + math.Floor(8*depth),
			source: .44 + .44*math.Mod(n*.302775638, 1),
			slope:  1.06*y - .71,
			depth:  depth,
			tint:   hues[i%len(hues)],
		}
	}
	return
}()

// 直接在本控件的 32 位 DIB 上混合短尾光轨。每条线只访问周围几行像素，
// 不分配每粒子的画笔或额外位图，也不采集桌面。背景在数字区域前渐隐。
func (c *canvas) fastField(b rect, count int, strength float64, protect rect) {
	if !c.fast.running {
		return
	}
	p := c.pixelBounds(b)
	if p.w < 2 || p.h < 2 || p.x < 0 || p.y < 0 || p.x+p.w > c.width || p.y+p.h > c.height {
		return
	}
	c.finishGraphics()
	floatFlush.Call()
	guard := c.pixelBounds(protect)
	pixels := unsafe.Slice((*uint32)(c.pixels), c.width*c.height)
	w, h := float64(p.w), float64(p.h)
	scale := float64(c.dpi) / 96
	for _, ray := range fastRays[:count] {
		phase := math.Mod(ray.phase+c.fast.seconds*ray.cycles/4, 1)
		// 越接近观察者，速度越快、余辉越长。
		x1 := w * (.36*phase + 1.12*phase*phase)
		length := w * (.06 + .37*phase*ray.depth)
		x0 := x1 - length
		radius := (.62 + .86*ray.depth*phase) * scale
		halo := 3.5 * radius
		gain := strength * (.37 + .65*ray.depth)
		for x := max(0, int(x0)); x < min(p.w, int(x1+halo+1)); x++ {
			dx := float64(x) + .5
			y1 := (ray.source + ray.slope*dx/w) * h
			a := max(0., min(1., (dx-x0)/length))
			// 光尾、边缘羽化。面向移动方向的亮点先于渐隐尾迹。
			edge := min(1., dx/(.32*w), (w-dx)/(.14*w), y1/(.09*h), (h-y1)/(.09*h))
			if edge <= 0 {
				continue
			}
			head := max(0., dx-x1)
			shine := gain * a * a * edge
			for y := max(0, int(y1-halo)); y < min(p.h, int(y1+halo+1)); y++ {
				dy := float64(y) + .5 - y1
				distance := (dy*dy + head*head) / (radius * radius)
				opacity := max(0., 1-distance)*.8 + .21*max(0., 1-distance/12.25)
				// 头部有更亮的粒子核心，尾部则逐渐变细。
				dxHead := dx - x1
				opacity += .42 * max(0., 1-(dy*dy+dxHead*dxHead)/(2.5*radius*radius))
				// 数字和采样时间附近保留一圈柔和的净空。
				if guard.w > 0 {
					ix, iy := p.x+x-guard.x, p.y+y-guard.y
					gap := max(-ix, ix-guard.w, -iy, iy-guard.h)
					opacity *= min(1., float64(gap)/(scale*5))
				}
				if opacity <= 0 {
					continue
				}
				k := (p.y+y)*c.width + p.x + x
				pixels[k] = fastBlend(pixels[k], uint32(ray.tint), uint32(min(255., 255*shine*opacity)))
			}
		}
	}
}

// DIB 的内存字节序为 BGRA，GDI+ 完成后在不透明底色上按通道插值。
func fastBlend(dst, src, a uint32) uint32 {
	const rb = 0xff00ff
	const g = 0xff00
	mixRB := ((src&rb)*a + (dst&rb)*(256-a)) >> 8 & rb
	mixG := ((src&g)*a + (dst&g)*(256-a)) >> 8 & g
	return 0xff000000 | mixRB | mixG
}

func (c *canvas) drawFastSummary(name, value string) {
	b := fastSummaryBounds
	c.frame(b, cardRadius, 0xb5d7ff, fastPaper)
	unitX := b.x + 24 + c.widthOf(value, -30, true)
	start := max(b.x+136, unitX+c.widthOf("TPS", -16, true)+5)
	c.fastField(rect{start, b.y + 7, b.x + 245 - start, 72}, 32, 1.08, rect{})
	c.icon("priorityBolt", b.x+26, 157, fastBlue)
	c.text(rect{b.x + 42, 143, 185, 28}, name, -14, ink, left)
	c.number(rect{b.x + 18, 168, 180, 42}, value, -30, ink, left)
	if value != "—" {
		c.number(rect{unitX, 174, 58, 36}, "TPS", -16, body, left)
	}
}
