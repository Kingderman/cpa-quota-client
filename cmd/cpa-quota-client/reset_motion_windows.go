package main

import (
	"math"
	"time"
)

// 动效只消费已经确认的两份读数，不参与兑换、刷新或次数计算。
type resetEffect struct {
	track       rect
	from, to    float64
	sweep, tiny bool
}

func (a *desktop) celebrateReset(before panelReading) {
	if !a.shown(idBankedStatus) || !a.panelVisible() || a.tray.hidden || a.tray.disposed || !a.animateUI() {
		return
	}
	a.stopMetricMotion()
	a.stopUI()
	if m := a.newResetMotion(before); m != nil {
		a.playOverview(m)
	}
}

func (a *desktop) newResetMotion(before panelReading) *metricMotion {
	if !a.shown(idBankedStatus) {
		return nil
	}
	_, old := before.totalBalance()
	_, next := a.reading.totalBalance()
	if !a.reading.totalOnly() || next == "" {
		return nil
	}
	bar := balanceTrack(a.controlBounds(idQuota))
	r := &resetEffect{track: bar, from: barPercent(old), to: barPercent(next)}
	r.sweep = before.totalOnly() && old != "" && r.to > r.from
	// 只给轨道本身分配缓冲。上下各 5 个逻辑像素供蓄力、微震与回弹使用。
	area := rect{bar.x, bar.y - 5, bar.w, bar.h + 10}
	m := &metricMotion{entrance: area, frame: a.newCanvas(area), detail: a.newCanvas(area), duration: 2400 * time.Millisecond, reset: r}
	if m.frame == nil || m.detail == nil {
		m.close()
		return nil
	}
	r.tiny = r.to == 0 && m.detail.quotaPercentColor(0, 0) != red
	m.detail.box(area, 0, white)
	m.detail.drawBalanceTrack(bar, trackState{pct: r.to, tiny: r.tiny})
	if !m.render(0) {
		m.close()
		return nil
	}
	return m
}

func resetEase(p float64) float64 {
	p = min(1., max(0., p))
	return p * p * (3 - 2*p)
}

func (r *resetEffect) render(c, base *canvas, area rect, p float64) bool {
	if p >= 1 {
		return c.metricLayer(base, area, 0, 0, 1)
	}
	s := trackState{pct: r.to, tiny: r.tiny, phase: p}
	// 起势只缩放厚度。两次短震后向前加速，沿填充方向反射一道余波。
	pull := math.Sin(math.Pi * min(1., p/.21))
	travel := resetEase((p - .16) / .44)
	hit := max(0., (p-.60)/.40)
	if r.sweep {
		s.pct = r.from + (r.to-r.from)*travel
		// 蓄力时由原色过渡到新星色，避免跨越百分比阈值时整个条带跳色。
		start, end := trackState{pct: r.from}.field(), trackState{pct: r.to, tiny: r.tiny}.field()
		field := start.transition(end, resetEase((p-.04)/.45))
		s.appearance = &field
	}
	s.lift = -2.2*pull + 1.8*math.Sin(math.Pi*travel) + 2.4*math.Sin(4*math.Pi*hit)*math.Exp(-4.5*hit)
	s.shake = 1.35*pull*math.Sin(4*math.Pi*p/.21) + 1.5*math.Sin(5*math.Pi*hit)*math.Exp(-5*hit)
	s.light = 1 - resetEase(hit)
	if !r.sweep {
		s.light *= travel
	}
	s.power = resetEase(p/.16) * (1 - resetEase(hit))
	s.ripple = 2.2 * s.power
	s.impact = hit
	c.box(area, 0, white)
	c.drawBalanceTrack(r.track, s)
	return true
}
