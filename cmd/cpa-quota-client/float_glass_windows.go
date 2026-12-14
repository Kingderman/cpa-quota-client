package main

import (
	"math"
	"unsafe"
)

// 只处理悬浮窗自己的 DIB。依靠分层窗口的逐像素透明度透出桌面，
// 不采集屏幕，也不依赖特定 Windows 版本的背景模糊接口。
func (c *canvas) floatGlass(corner, margin int) {
	c.finishGraphics()
	floatFlush.Call()
	pixels := unsafe.Slice((*byte)(c.pixels), c.width*c.height*4)
	scale := float64(c.dpi) / 96
	radius := float64(c.px(2*corner)) / 2
	inset := float64(c.px(margin))
	cx, cy := float64(c.width)/2, float64(c.height)/2
	disc := c.width == c.height
	// 125% 时外框 88 px、盘面 75 px；多出来的半像素左右对分。
	if disc {
		inset = cx - radius
	}
	rx, ry := cx-inset, cy-inset
	spread := float64(margin) * scale
	for y := 0; y < c.height; y++ {
		py := float64(y) + .5 - cy
		dy := max(0., math.Abs(py)-ry+radius)
		shadowY := max(0., math.Abs(py-.22*spread)-ry+radius)
		for x := 0; x < c.width; x++ {
			px := float64(x) + .5 - cx
			dx := max(0., math.Abs(px)-rx+radius)
			inside := radius - math.Sqrt(dx*dx+dy*dy)
			face := min(1., max(0., inside+.5))
			shadow := 0.
			if face < 1 {
				distance := math.Sqrt(dx*dx+shadowY*shadowY) - radius
				falloff := max(0., 1.-max(0., distance)/(.78*spread))
				shadow = (1 - face) * .16 * falloff * falloff
			}
			offset := (y*c.width + x) * 4
			p := pixels[offset : offset+4]
			var base glassColor
			if face > 0 {
				base = glassTint(px/rx, py/ry, inside/scale, disc)
			}
			base.paint(p, face, shadow)
		}
	}
}

type glassColor struct{ r, g, b, a float64 }

// 留出一条细边来区分浅色桌面，提示窗的多行文字需要更实的白底。
func glassTint(u, v, depth float64, disc bool) glassColor {
	opacity := .94
	if disc {
		opacity = .91
	}
	shade := 255 - (24+3*(u+v))*min(1., max(0., 1.5-depth))
	return glassColor{shade, shade, shade, opacity}
}

// GDI 文字的 alpha 不可靠。白底像素中最小的 RGB 分量是可替换的
// 公共白量。只把它换成预乘的玻璃底色，保留深色笔画及抗锯齿边缘；
// 不能对整张图统一降低不透明度。输出为 UpdateLayeredWindow 的 BGRA。
func (c glassColor) paint(p []byte, face, shadow float64) {
	paper := float64(min(p[0], p[1], p[2]))
	tint := paper * c.a / 255
	p[0] = byte((float64(p[0])-paper+c.b*tint)*face + .5)
	p[1] = byte((float64(p[1])-paper+c.g*tint)*face + .5)
	p[2] = byte((float64(p[2])-paper+c.r*tint)*face + .5)
	p[3] = byte((255-paper+paper*c.a)*face + 255*shadow + .5)
}
