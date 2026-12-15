package main

// 符号以中心点定位。图案按逻辑尺寸绘制，点击区域由外层按钮定义。
func (c *canvas) icon(name string, x, y int, col color) {
	c.symbol(name, x, y, col, white)
}

// 票券、飞出的票根和轨道星屑使用同一轮廓。
func (c *canvas) glint(x, y, r int, col color) {
	if r < 1 {
		return
	}
	d := max(1, r/4)
	c.shape(col, 0, x, y-r, x+d, y-d, x+r, y, x+d, y+d, x, y+r, x-d, y+d, x-r, y, x-d, y-d)
}

func (c *canvas) symbol(name string, x, y int, col, bg color) {
	switch name {
	case "collapse":
		c.shape(col, 1.6, x+2, y-8, x+2, y-2, x+8, y-2)
		c.shape(col, 1.6, x-2, y+8, x-2, y+2, x-8, y+2)
		c.shape(col, 1.6, x+7, y-7, x+2, y-2)
		c.shape(col, 1.6, x-7, y+7, x-2, y+2)
	case "expand":
		c.shape(col, 1.6, x+2, y-7, x+7, y-7, x+7, y-2)
		c.shape(col, 1.6, x-2, y+7, x-7, y+7, x-7, y+2)
		c.shape(col, 1.6, x+7, y-7, x+2, y-2)
		c.shape(col, 1.6, x-7, y+7, x-2, y+2)
	case "more":
		for _, dx := range []int{-6, 0, 6} {
			c.dot(x+dx, y, 2, col)
		}
	case "float", "compact":
		// 空心轮廓适用于按钮的任意底色，四边采用相同线宽。
		stroke := max(1, (c.dpi*17+480)/960)
		r := c.pixelBounds(rect{x - 10, y - 8, 20, 16})
		c.fillPixels(r, c.px(8), col.argb())
		c.fillPixels(r.inset(stroke), c.px(8)-2*stroke, bg.argb())
		if name == "float" {
			c.box(rect{x, y, 6, 4}, 1, col)
		} else {
			c.shape(col, 1.6, x-3, y-6, x-3, y+6)
		}
	case "left", "right":
		d := 1
		if name == "left" {
			d = -1
		}
		c.shape(col, 1.6, x-2*d, y-4, x+2*d, y, x-2*d, y+4)
	case "up", "down":
		d := 1
		if name == "up" {
			d = -1
		}
		c.shape(col, 1.6, x-4, y-2*d, x, y+2*d, x+4, y-2*d)
	case "peak", "low":
		d := 1
		if name == "low" {
			d = -1
		}
		c.shape(col, 1.7, x, y+d*7, x, y-d*7)
		c.shape(col, 1.7, x-5, y-d*2, x, y-d*7, x+5, y-d*2)
	case "tray":
		c.shape(col, 1.7, x, y-9, x, y+2)
		c.shape(col, 1.7, x-5, y-3, x, y+2, x+5, y-3)
		c.shape(col, 1.7, x-8, y+3, x-8, y+7, x+8, y+7, x+8, y+3)
	case "power":
		c.arc(x, y, 8, -52, 284, 1.7, col)
		c.shape(col, 1.7, x, y-9, x, y)
	case "star", "favorite":
		points := []int{x, y - 10, x + 3, y - 4, x + 10, y - 3, x + 5, y + 2, x + 6, y + 9, x, y + 6, x - 6, y + 9, x - 5, y + 2, x - 10, y - 3, x - 3, y - 4, x, y - 10}
		if name == "favorite" {
			c.shape(col, 0, points...)
		}
		c.shape(col, 1.5, points...)
	case "warning":
		c.arc(x, y, 9, 0, 360, 1.7, col)
		c.shape(col, 1.7, x, y-4, x, y)
		c.dot(x, y+4, 1, col)
	case "link":
		c.shape(col, 1.7, x-1, y-6, x+6, y-6, x+6, y+1)
		c.shape(col, 1.7, x-6, y+6, x+6, y-6)
	case "tag":
		c.shape(col, 1.7, x-8, y-8, x, y-8, x+8, y, x, y+8, x-8, y, x-8, y-8)
		c.dot(x-4, y-4, 1, col)
	case "sliders":
		for i, offset := range []int{-3, 3, -2} {
			row := y + 5*i - 5
			c.shape(col, 1.5, x-8, row, x+8, row)
			c.dot(x+offset, row, 2, col)
		}
	case "refresh":
		c.arc(x, y, 7, 10, 316, 1.7, col)
		c.shape(col, 1.7, x+2, y-3, x+7, y-3, x+7, y-8)
	case "wallet":
		c.box(rect{x - 10, y - 8, 20, 16}, 4, col)
		c.box(rect{x - 8, y - 6, 16, 12}, 2, bg)
		c.box(rect{x + 1, y - 3, 10, 7}, 2, col)
		c.dot(x+4, y, 1, bg)
	case "shield":
		c.shape(col, 1.45, x, y-7, x+6, y-5, x+5, y+3, x, y+7, x-5, y+3, x-6, y-5, x, y-7)
		c.shape(col, 1.45, x-2, y, x, y+2, x+3, y-2)
	case "layers":
		c.shape(col, 1.6, x, y-8, x+9, y-3, x, y+2, x-9, y-3, x, y-8)
		c.shape(col, 1.6, x-9, y+2, x, y+7, x+9, y+2)
	case "bolt", "priorityBolt":
		points := [...]int{x + 2, y - 9, x - 7, y + 1, x - 1, y + 1, x - 2, y + 9, x + 7, y - 2, x + 1, y - 2, x + 2, y - 9}
		if name == "priorityBolt" {
			col = fastBlue
			c.shape(col, 0, points[:]...)
		}
		c.shape(col, 1.5, points[:]...)
	case "cache":
		c.arc(x, y, 8, 0, 360, 1.6, col)
		c.shape(col, 1.7, x-4, y, x-1, y+3, x+4, y-3)
	case "search":
		c.arc(x-1, y-1, 6, 0, 360, 1.6, col)
		c.shape(col, 1.8, x+3, y+3, x+8, y+8)
	}
}

func (c *canvas) appMark(x, y int) {
	c.box(rect{x - 15, y - 15, 30, 30}, 9, ink)
	for i, h := range []int{6, 11, 16} {
		c.shape(white, 3, x-6+i*6, y+7, x-6+i*6, y+7-h)
	}
}
