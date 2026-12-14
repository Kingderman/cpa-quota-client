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
				shadow = (1 - face) * .32 * falloff * falloff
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

// u、v 是相对盘面中心的归一化坐标，depth 是从轮廓向内的 DIP。
// 中央保留浅色衬底，悬浮提示稍厚，以免桌面内容干扰小字。
// 边缘依次收为浅灰色折射带和窄亮边，光源位于左上方。
func glassTint(u, v, depth float64, disc bool) glassColor {
	light := .5 - .22*u - .28*v
	// 弧面的入射光比提示窗更集中；中央留给数字，边缘透出更多底色。
	sky := glassRamp((light - .56 - .065*u*u) * 5)
	c := glassColor{237 + 16*light, 237 + 16*light, 239 + 16*light, .865 + .045*light}
	if disc {
		c = glassColor{230 + 17*sky + 6*light, 230 + 17*sky + 6*light, 232 + 17*sky + 6*light, .79 + .11*sky - .055*(u*u+v*v)}
	}
	if depth >= 4.8 {
		return c
	}
	shoulder := 1 - glassRamp((depth-1.)/3.8)
	c.r -= shoulder * (42 - 16*light)
	c.g -= shoulder * (42 - 16*light)
	c.b -= shoulder * (38 - 16*light)
	c.a -= shoulder * .18
	// 两个方向的高光错开，避免在小尺寸下变成一圈等粗白线。
	gleam := glassRamp((light - .6) * 3)
	flare := glassRamp((.37 - light) * 3.8)
	glint := gleam + .82*flare
	rim := 1 - glassRamp((depth-.36-.58*glint)/1.04)
	if disc {
		// 左上玻璃凸缘较厚，右下沿边缘聚起反光。
		rim = max(rim, .65*gleam*(1-glassRamp((depth-1.6)/1.6)), .67*flare*(1-glassRamp((depth-2.2)/1.2)))
	}
	c.r += (202 + 53*glint - c.r) * rim
	c.g += (202 + 53*glint - c.g) * rim
	c.b += (208 + 47*glint - c.b) * rim
	c.a += (.7 + .3*glint - c.a) * rim
	return c
}

func glassRamp(t float64) float64 {
	t = min(1., max(0., t))
	return t * t * (3 - 2*t)
}

// GDI 文字的 alpha 不可靠。白底像素中最小的 RGB 分量是可替换的
// 公共白量。只把它换成预乘的玻璃底色，保留深色笔画及抗锯齿边缘；
// 不能对整张图统一降低不透明度。输出为 UpdateLayeredWindow 的 BGRA。
func (c glassColor) paint(p []byte, face, shadow float64) {
	paper := float64(min(p[0], p[1], p[2]))
	tint := paper * c.a / 255
	p[0] = byte((float64(p[0])-paper+c.b*tint)*face + 32*shadow + .5)
	p[1] = byte((float64(p[1])-paper+c.g*tint)*face + 21*shadow + .5)
	p[2] = byte((float64(p[2])-paper+c.r*tint)*face + 6*shadow + .5)
	p[3] = byte((255-paper+paper*c.a)*face + 255*shadow + .5)
}
