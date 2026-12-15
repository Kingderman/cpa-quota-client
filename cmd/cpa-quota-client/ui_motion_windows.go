package main

import (
	"math"
	"time"
)

// 只在有动效时开启定时器。直接从当前显示位置折返，丢帧时按时间取值。
type transition struct {
	start           time.Time
	from, to, value float64
	last            int
}

func (a *desktop) animateUI() bool {
	switch a.motionMode {
	case 1:
		return metricBlend.Find() == nil
	case 2:
		return false
	default:
		return metricMotionEnabled()
	}
}

func (a *desktop) moveThumb(id, last int, from, to float64) {
	if !a.mainVisible() || !a.animateUI() {
		return
	}
	if len(a.transitions) == 0 {
		if timer, _, _ := setTimer.Call(a.hwnd, uiTimer, 15, 0); timer == 0 {
			return
		}
		a.transitions = make(map[int]transition)
	}
	t := transition{start: time.Now(), last: last, from: from, to: to}
	if prev, ok := a.transitions[id]; ok {
		t.from = prev.value
	}
	t.value = t.from
	a.transitions[id] = t
}

func (t transition) at(elapsed time.Duration) float64 {
	if elapsed >= 240*time.Millisecond {
		return t.to
	}
	if elapsed <= 0 {
		return t.from
	}
	// 临界阻尼响应，到终点不越界。
	x := float64(elapsed) / float64(30*time.Millisecond)
	return t.to + (t.from-t.to)*(1+x)*math.Exp(-x)
}

func (a *desktop) tickUI(now time.Time) {
	for id, t := range a.transitions {
		t.value = t.at(now.Sub(t.start))
		if t.value == t.to {
			delete(a.transitions, id)
		} else {
			a.transitions[id] = t
		}
		for n := id; n <= t.last; n++ {
			invalidate(a.handles[n])
		}
	}
	if len(a.transitions) == 0 {
		a.stopUI()
	}
}

func (a *desktop) stopUI() {
	if a.transitions == nil {
		return
	}
	killTimer.Call(a.hwnd, uiTimer)
	for id, t := range a.transitions {
		for n := id; n <= t.last; n++ {
			invalidate(a.handles[n])
		}
	}
	a.transitions = nil
}
