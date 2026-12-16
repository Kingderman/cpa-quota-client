package main

import (
	"math"
	"time"
	"unsafe"
)

const balanceDuration = 1200 * time.Millisecond

func balanceTrack(b rect) rect {
	return rect{32, b.y + 75, 780, 28}
}

func (a *desktop) balanceVisible() bool {
	if a.mini() || !a.shown(idQuota) || !a.reading.totalOnly() || a.request.cancel != nil || a.banked.phase == bankedRecheck {
		return false
	}
	_, pct := a.reading.totalBalance()
	return barPercent(pct) > 0
}

// 只有主窗可见且有总额比例时才更新星光，悬停的短动画单独计时。
func (a *desktop) syncBalance(visible bool) {
	active := visible && a.balanceVisible() && !a.tray.disposed && a.animateUI()
	if active == !a.balanceEpoch.IsZero() {
		return
	}
	if active {
		if id, _, _ := setTimer.Call(a.hwnd, balanceTimer, 33, 0); id != 0 {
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

// 进度只取服务端读数。悬停时高光沿已填充部分移动，不改变长度。
func (c *canvas) balanceBar(b rect, pct float64, tone color) {
	if m := c.motion; m != nil && m.reset != nil {
		if c.metricLayer(m.frame, m.entrance, 0, 0, 1) {
			m.reset.burst(c, m.progress)
			return
		}
	}
	bar := balanceTrack(b)
	state := trackState{pct: pct, tiny: pct == 0 && tone != red, phase: c.balancePhase}
	if t, ok := c.transitions[idQuota]; ok {
		state.light = t.value
		state.power = .42 * math.Pow(math.Sin(math.Pi*t.value), 2)
	}
	c.drawBalanceTrack(bar, state)
}
