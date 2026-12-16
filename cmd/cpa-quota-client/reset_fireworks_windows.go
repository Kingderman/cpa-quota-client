package main

import (
	"math"
	"unsafe"
)

// 每次庆祝只铺一次夜空。直接填充新建的离屏 DIB，后续帧只叠加运动的星光和烟花。
func (c *canvas) resetSky() {
	pixels := unsafe.Slice((*uint32)(c.pixels), c.width*c.height)
	for i := range c.height {
		y := float64(i) / float64(c.height)
		for j := range c.width {
			x := float64(j) / float64(c.width)
			a, b := x-.26, y-.56
			k, l := x-.79, y-.36
			left := 1 / (1 + 13*a*a + 18*b*b)
			right := 1 / (1 + 14*k*k + 14*l*l)
			horizon := 1 / (1 + 110*(y-.56)*(y-.56))
			r := uint32(4 + 7*left + 42*right)
			g := uint32(9 + 43*left + 15*right + 14*horizon)
			blue := uint32(29 + 75*left + 83*right + 24*horizon)
			pixels[i*c.width+j] = 0xff000000 | r<<16 | g<<8 | blue
		}
	}
	for i := range 228 {
		x, y := (i*269+17*i*i)%pageWidth, (i*151+7*i*i)%pageHeight
		if x > 266 && x < pageWidth-266 && y > 100 && y < 375 {
			continue
		}
		c.dot(x, y, 1, []color{0x3d5ba0, 0x343e79, 0x677abd, 0x99beff}[i%4])
	}
	c.finishGraphics()
}

func (c *canvas) resetFlare(x, y, r int, col color) {
	if r <= 0 {
		return
	}
	for i := range 10 {
		d := max(1, r*(10-i)/10)
		c.boxARGB(rect{x - d, y - d, d * 2, d * 2}, d, uintptr(7+i*i)<<24|uintptr(col))
	}
}

func (c *canvas) shootingStars(p float64) {
	for i := range 24 {
		t := math.Mod(2*p+float64(i)*.38197, 1)
		x := (i*271)%1100 - 270 + int(300*t)
		y := (i*173)%pageHeight - int(134*t)
		if x > 240 && x < pageWidth-220 && y > 95 && y < 374 {
			continue
		}
		size := math.Sin(math.Pi * t)
		if i%3 == 0 {
			for k := range 4 {
				d := int(float64(4-k) * 15 * size)
				c.shape([]color{0x35478e, 0x426cd2, 0x5cafff, 0xbaecff}[k], 1.4, x-d, y+d*4/9, x, y)
			}
		}
		c.glint(x, y, int(5*size), 0xc4eeff)
	}
}

func (c *canvas) resetFireworks(t float64) {
	// 先从进度条两端发射，随后是高空双响和侧边的最后一轮。错开峰值避免全屏闪白。
	for i, burst := range [...]struct {
		x, y, r int
		delay   float64
		col     color
	}{
		{680, 163, 143, 0, 0xffcd53}, {149, 148, 134, .05, 0x5bdcff},
		{258, 76, 99, .24, 0xf68cff}, {590, 80, 109, .3, 0x52ffd4},
		{100, 331, 126, .43, 0xff8ba4}, {752, 335, 123, .47, 0xb79aff},
		{425, 47, 101, .56, 0xffdd77},
	} {
		f := (t - burst.delay) / .47
		if f < 0 || f > 1 {
			continue
		}
		x, y := burst.x, burst.y
		if f < .15 {
			u := 1 - f/.15
			sx := x + int(44*u)*(1-2*(i%2))
			sy := y + int(192*u*u)
			if sx > 276 && sx < pageWidth-276 && sy > 81 {
				continue
			}
			c.shape(burst.col, 2, sx, sy, sx+int(6*u)*(1-2*(i%2)), sy+int(40*u))
			c.glint(sx, sy, 7, white)
			continue
		}
		u := (f - .15) / .85
		c.resetFlare(x, y, int(54*(1-u)), burst.col)
		c.glint(x, y, int(20*(1-u)*(1-u)), white)
		for j := range 32 {
			angle := 2*math.Pi*float64(j)/32 + .31*float64(i)
			v := float64(burst.r) * (.64 + float64((j*13+j*j)%23)*.019)
			travel := v * (1 - math.Pow(1-u, 3))
			dx, dy := math.Cos(angle), math.Sin(angle)
			tx := x + int(dx*travel)
			ty := y + int(dy*travel+u*u*63)
			if tx > 276 && tx < pageWidth-276 && ty > 112 && ty < 368 {
				continue
			}
			length := v * .28 * math.Sin(math.Pi*math.Sqrt(u))
			c.shape(burst.col, 2.1*(1-u)+.4, tx-int(dx*length), ty-int(dy*length+u*length), tx, ty)
			// 尾焰分裂成较慢的内圈碎星，边缘只保留细亮的焰尖。
			d := travel * (.32 + .18*math.Sin(float64(j)*7))
			c.glint(x+int(dx*d), y+int(dy*d+u*u*42), int((1-u)*float64(2+j%4)), burst.col)
			if u < .8 && j%2 == 0 {
				c.shape(white, 1, tx-int(dx*length*.45), ty-int((dy+u)*length*.45), tx, ty)
			}
			if j%3 == 0 {
				c.glint(tx, ty, int(6*(1-u)), white)
			} else if u < .7 {
				c.dot(tx, ty, 1, 0xfff3da)
			}
		}
	}
}
