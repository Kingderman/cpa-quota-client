package main

import (
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// 只标记正在展示的区域。列表、主卡片、历史页和悬浮窗可能各自指向不同的会话。
type fastTargets struct {
	card, detail, dial bool
	rows               [expandedRows]bool
}

type fastMotion struct {
	fastTargets
	running bool
	start   time.Time
	seconds float64
}

func (a *desktop) fastSurfaces(now time.Time, panel, dial bool) (out fastTargets) {
	if a.isFast == nil || a.tray.disposed {
		return
	}
	if dial && len(a.sessions) > 0 {
		out.dial = a.isFast(a.sessions[a.floatIndex()], now)
	} else if dial && a.recent != nil {
		out.dial = a.isFast(*a.recent, now)
	}
	if !panel || a.page != overview {
		return
	}
	switch {
	case a.inspect != nil:
		if v := a.inspect; v.tab == idSpeedTab && (v.status == "运行中" || v.status == "已完成") {
			out.detail = a.isFast(v.task, now)
		}
	case a.listing() && !a.mini():
		for i := range out.rows {
			s, ok := a.sessionAt(i)
			if !ok {
				break
			}
			out.rows[i] = a.isFast(s, now)
		}
	default:
		if s, ok := a.currentTask(); ok {
			out.card = a.isFast(s, now)
		}
	}
	return
}

func (a *desktop) stopFastMotion() {
	if a.fast.running {
		killTimer.Call(a.hwnd, fastTimer)
	}
	a.fast = fastMotion{}
}

// 只有可见且已获确认的目标需要定时器。停止动画时仍保留静态 Fast 标记。
func (a *desktop) syncFastMotion(now time.Time) {
	if a.hwnd != 0 {
		a.animateFast(now, a.panelVisible(), false)
	}
}

func (a *desktop) animateFast(now time.Time, panel, tick bool) {
	old := a.fast
	next := a.fastSurfaces(now, panel, a.floatVisible())
	switch {
	case next == (fastTargets{}):
		a.stopFastMotion()
	case !tick && !a.animateUI():
		a.stopFastMotion()
		a.fast.fastTargets = next
	default:
		a.fast.fastTargets = next
		if !a.fast.running {
			timer, _, _ := setTimer.Call(a.hwnd, fastTimer, 32, 0)
			a.fast.running = timer != 0
			a.fast.start = now
		}
		// 用单调时钟定位轨迹。UI 忙时直接跳到当前相位，不积压动画帧。
		a.fast.seconds = now.Sub(a.fast.start).Seconds()
	}
	if !tick && old.fastTargets == next && old.running == a.fast.running {
		return
	}
	if panel && (a.motion == nil || a.motion.reset != nil) {
		// 帧更新不刷新窗口布局、交互图表、额度或辅助功能名称。
		dirty := func(id int, before, after bool) {
			if !(before || after) || !a.shown(id) {
				return
			}
			if before != after {
				a.updateControl(id)
			} else {
				invalidate(a.handles[id])
			}
		}
		dirty(idSpeed, old.card, next.card)
		for i := range next.rows {
			dirty(idSessionRow+i, old.rows[i], next.rows[i])
		}
		if next.detail || old.detail {
			r := a.fastSummaryArea()
			invalidateRect.Call(a.hwnd, uintptr(unsafe.Pointer(&r)), 0)
		}
	}
	if (old.dial || next.dial) && a.floatVisible() {
		if old.dial != next.dial {
			a.refreshFloat()
		} else {
			a.drawDialFrame(false)
		}
	}
}

var fastSummaryBounds = rect{26, 134, 254, 86}

func (a *desktop) fastSummaryArea() windows.Rect {
	b := fastSummaryBounds
	return windows.Rect{Left: int32(a.px(b.x)), Top: int32(a.px(b.y)), Right: int32(a.px(b.x + b.w)), Bottom: int32(a.px(b.y + b.h))}
}

// 速度详情的摘要卡在父窗口上。只重画该卡片，避免持续分配整个窗口大小的位图。
func (a *desktop) paintFastSummary(dc uintptr, dirty windows.Rect) bool {
	if !a.fast.detail || a.page != overview || a.inspect == nil || a.inspect.tab != idSpeedTab || dirty != a.fastSummaryArea() {
		return false
	}
	c := a.newCanvas(fastSummaryBounds)
	if c == nil {
		return false
	}
	defer c.close()
	c.box(fastSummaryBounds, 0, white)
	names, values := a.inspect.summary()
	c.drawFastSummary(names[0], values[0])
	c.finishGraphics()
	ok, _, _ := bitBlt.Call(dc, uintptr(dirty.Left), uintptr(dirty.Top), uintptr(c.width), uintptr(c.height), c.dc, 0, 0, 0x00cc0020)
	return ok != 0
}
