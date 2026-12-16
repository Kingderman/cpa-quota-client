package main

import (
	"math"
	"time"
	"unsafe"
)

const balanceDuration = 1700 * time.Millisecond

func balanceTrack(b rect) rect {
	return rect{32, b.y + 82, 780, 14}
}

func (a *desktop) balanceVisible() bool {
	if a.mini() || !a.shown(idQuota) || !a.reading.totalOnly() || a.request.cancel != nil || a.banked.phase == bankedRecheck {
		return false
	}
	_, pct := a.reading.totalBalance()
	return pct != ""
}

// 只有主窗可见且有总额比例时才维持低频波纹。和悬停的短动画分开计时。
func (a *desktop) syncBalance(visible bool) {
	active := visible && a.balanceVisible() && !a.tray.disposed && a.animateUI()
	if active == !a.balanceEpoch.IsZero() {
		return
	}
	if active {
		if id, _, _ := setTimer.Call(a.hwnd, balanceTimer, 40, 0); id != 0 {
			a.balanceEpoch = time.Now()
		}
	} else {
		killTimer.Call(a.hwnd, balanceTimer)
		a.balanceEpoch = time.Time{}
		a.balancePhase = 0
		invalidate(a.handles[idQuota])
	}
}

func (a *desktop) tickBalance(now time.Time) {
	if a.balanceEpoch.IsZero() || a.motion != nil || a.banked.confirming {
		return
	}
	a.balancePhase = math.Mod(now.Sub(a.balanceEpoch).Seconds()/6, 1)
	if _, playing := a.transitions[idQuota]; !playing {
		invalidate(a.handles[idQuota])
	}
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
	p := c.transitions[idQuota].value
	w := int(math.Round(float64(bar.w) * min(pct, 100) / 100))
	c.trackPattern(bar, w, pct, empty)
	if p < .32 && w > 8 {
		u := p / .32
		span := min(w, 54)
		x := bar.x + int(float64(w-span)*u)
		alpha := uintptr(116 * math.Sin(math.Pi*u))
		c.boxARGB(rect{x, bar.y + 2, span, 4}, 2, alpha<<24|uintptr(white))
	}
	// 端点常驻，查询或悬停时才跳跃。边缘内收，避免裁切。
	phase := min(1., max(0., (p-.18)/.68))
	r := 13
	x := bar.x + max(10, min(bar.w-10, w))
	y := bar.y + bar.h/2
	if empty {
		y -= int(math.Round(2 * math.Pow(math.Sin((phase+2*c.balancePhase)*math.Pi), 2)))
	} else if pct <= 30 {
		x += int(math.Round(2 * math.Sin(phase*math.Pi*4) * math.Sin(phase*math.Pi)))
	} else {
		hop := math.Abs(math.Sin(phase*math.Pi*2)) * (1 - phase)
		y -= int(math.Round(8 * hop))
	}
	c.dot(x, y, r+2, white)
	c.dot(x, y, r, tone)
	switch {
	case empty:
		for _, dx := range []int{-4, 4} {
			c.shape(white, 1.6, x+dx-1, y, x+dx+1, y)
		}
		c.dot(x, y+4, 1, white)
		rise := int(math.Round(4 - 4*math.Cos(4*math.Pi*c.balancePhase)))
		c.shape(body, 1.5, x+14, y-5-rise, x+19, y-5-rise, x+14, y-rise, x+19, y-rise)
	case pct <= 10:
		c.shape(white, 1.8, x-7, y-4, x-3, y-2, x-7, y)
		c.shape(white, 1.8, x+7, y-4, x+3, y-2, x+7, y)
		c.arc(x, y+6, 3, 210, 120, 1.6, white)
	case pct <= 30:
		c.dot(x-4, y-2, 1, white)
		c.dot(x+4, y-2, 1, white)
		c.arc(x, y+6, 3, 210, 120, 1.6, white)
	case pct >= 100:
		for _, dx := range []int{-4, 4} {
			c.arc(x+dx, y-1, 2, 195, 150, 1.5, white)
		}
		c.arc(x, y, 5, 40, 100, 1.6, white)
		c.glint(x-19, y-11, 5, blue)
		c.glint(x-29, y-9, 3, blue)
	case pct <= 60:
		c.dot(x-4, y-2, 1, white)
		c.dot(x+4, y-2, 1, white)
		c.shape(white, 1.6, x-3, y+4, x+3, y+4)
	default:
		c.shape(white, 1.8, x-4, y-3, x-4, y-1)
		if p > .47 && p < .63 || c.balancePhase > .72 && c.balancePhase < .75 {
			c.shape(white, 1.6, x+2, y-2, x+5, y-2)
		} else {
			c.shape(white, 1.8, x+4, y-3, x+4, y-1)
		}
		c.arc(x, y, 5, 48, 84, 1.6, white)
	}
}
