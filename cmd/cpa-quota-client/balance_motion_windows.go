package main

import (
	"math"
	"time"
	"unsafe"
)

const balanceDuration = 1700 * time.Millisecond

func balanceTrack(b rect) rect {
	return rect{32, b.y + 85, 780, 8}
}

func (a *desktop) balanceVisible() bool {
	if a.mini() || !a.shown(idQuota) || !a.reading.totalOnly() || a.request.cancel != nil || a.banked.phase == bankedRecheck {
		return false
	}
	_, pct := a.reading.totalBalance()
	return pct != ""
}

func (a *desktop) playBalance() {
	if _, playing := a.transitions[idQuota]; !playing && a.balanceVisible() {
		a.moveThumb(idQuota, idQuota, 0, 1)
	}
}

// 静态读数在不同公共控件版本下可能把鼠标消息透给父窗口。统一换算到客户区像素。
func (a *desktop) balancePointer(h, pos uintptr) {
	if (h != a.hwnd && h != a.handles[idQuota]) || !a.balanceVisible() || a.motion != nil {
		a.overBalance = false
		return
	}
	b := a.controlBounds(idQuota)
	x, y := int(int16(pos)), int(int16(pos>>16))
	if h == a.handles[idQuota] {
		x += a.px(b.x)
		y += a.px(b.y)
	}
	bar := balanceTrack(b)
	inside := x >= a.px(bar.x) && x < a.px(bar.x+bar.w) && y >= a.px(bar.y-8) && y < a.px(bar.y+bar.h+8)
	if inside && !a.overBalance {
		a.playBalance()
		tr := mouseTrack{Window: h, Flags: 2}
		tr.Size = uint32(unsafe.Sizeof(tr))
		trackMouseEvent.Call(uintptr(unsafe.Pointer(&tr)))
	}
	a.overBalance = inside
}

// 蓝色长度始终对应本次查询结果。高光只在有余额的部分移动，不模拟扣费或充值。
func (c *canvas) balanceBar(b rect, pct float64, tone color) {
	bar := balanceTrack(b)
	empty := pct == 0 && tone == red
	if pct == 0 && !empty {
		// 截断为 0.0% 的正数保留一个像素，避免将微额余额画成耗尽。
		pct = 100 / float64(c.px(bar.w))
	}
	c.bar(bar, pct, tone)
	t, ok := c.transitions[idQuota]
	if !ok {
		return
	}
	p := t.value
	w := int(math.Round(float64(bar.w) * min(pct, 100) / 100))
	if p < .32 && w > 8 {
		u := p / .32
		span := min(w, 54)
		x := bar.x + int(float64(w-span)*u)
		alpha := uintptr(116 * math.Sin(math.Pi*u))
		c.boxARGB(rect{x, bar.y + 2, span, 4}, 2, alpha<<24|uintptr(white))
	}
	if p < .21 || p >= 1 {
		return
	}
	// 小表情从端点弹出，在靠近两侧时略微内收，避免越过读数区。
	pop := min(1., (p-.21)/.11, (1-p)/.11)
	r := int(math.Round(11 * (1 - math.Pow(1-pop, 3))))
	if r == 0 {
		return
	}
	x := bar.x + max(9, min(bar.w-9, w))
	y := bar.y + bar.h/2
	phase := min(1., max(0., (p-.26)/.52))
	if empty {
		y -= int(math.Round(2 * math.Pow(math.Sin(phase*math.Pi), 2)))
	} else if pct <= 30 {
		x += int(math.Round(2 * math.Sin(phase*math.Pi*4) * math.Sin(phase*math.Pi)))
	} else {
		hop := math.Abs(math.Sin(phase*math.Pi*2)) * (1 - phase)
		y -= int(math.Round(11 * hop))
	}
	c.dot(x, y, r+1, white)
	c.dot(x, y, r, tone)
	if r < 9 {
		return
	}
	switch {
	case empty:
		for _, dx := range []int{-4, 4} {
			c.shape(white, 1.6, x+dx-1, y, x+dx+1, y)
		}
		c.dot(x, y+4, 1, white)
		rise := int(math.Round(phase * 5))
		c.shape(body, 1.5, x+14, y-5-rise, x+19, y-5-rise, x+14, y-rise, x+19, y-rise)
	case pct <= 30:
		c.dot(x-4, y-2, 1, white)
		c.dot(x+4, y-2, 1, white)
		c.arc(x, y+6, 3, 210, 120, 1.6, white)
	case pct >= 100:
		for _, dx := range []int{-4, 4} {
			c.arc(x+dx, y-1, 2, 195, 150, 1.5, white)
		}
		c.arc(x, y, 5, 40, 100, 1.6, white)
		for i, dx := range []int{-19, -30} {
			d := int(math.Round(4 * math.Pow(math.Sin((phase+float64(i)*.25)*math.Pi), 2)))
			if d < 1 {
				continue
			}
			sx, sy := x+dx, y-9+i*9
			c.shape(blue, 1.5, sx-d, sy, sx+d, sy)
			c.shape(blue, 1.5, sx, sy-d, sx, sy+d)
		}
	default:
		c.shape(white, 1.8, x-4, y-3, x-4, y-1)
		if p > .47 && p < .63 {
			c.shape(white, 1.6, x+2, y-2, x+5, y-2)
		} else {
			c.shape(white, 1.8, x+4, y-3, x+4, y-1)
		}
		c.arc(x, y, 5, 48, 84, 1.6, white)
	}
}
