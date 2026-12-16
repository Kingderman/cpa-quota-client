package main

import (
	"math"
	"time"
)

const (
	resetDuration = 3200 * time.Millisecond
	resetContact  = 2100 * time.Millisecond
	resetBurst    = 700 * time.Millisecond
)

// 动效只消费已经确认的两份读数，不参与兑换、刷新或次数计算。
type resetEffect struct {
	track           rect
	from, to        float64
	sweep, tiny     bool
	amount, percent *resetReel
}

func (a *desktop) celebrateReset(before panelReading) {
	if !a.shown(idBankedStatus) || !a.panelVisible() || a.tray.hidden || a.tray.disposed || !a.animateUI() {
		return
	}
	a.stopMetricMotion()
	a.stopUI()
	if m := a.newResetCelebration(before); m != nil {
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
	// 轨道位图只留回弹余量。爆发时额外的星光直接叠在额度控件的留白上。
	area := rect{bar.x, bar.y - 5, bar.w, bar.h + 10}
	m := &metricMotion{entrance: area, frame: a.newCanvas(area), detail: a.newCanvas(area), duration: resetDuration, reset: r}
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

func resetTravel(run float64) float64 {
	return math.Pow(max(0., (run-1./3)*1.5), 2.45)
}

// 前段保留蓄力时间，冲刺一直加速到接触点。只有撞击后的回波减速。
func (r *resetEffect) state(p float64) trackState {
	s := trackState{pct: r.to, tiny: r.tiny, phase: p}
	elapsed := p * float64(resetDuration)
	run := min(1., elapsed/float64(resetContact))
	travel := resetTravel(run)
	hit := max(0., (elapsed-float64(resetContact))/float64(resetDuration-resetContact))
	pull := math.Sin(math.Pi * min(1., run*1.55))
	beat := 2 * math.Pi * (run + 4*run*run)
	// 碰撞前把星光压成一线，在终点停约 30 毫秒，给随后张开的光波留出反差。
	compress := resetEase((run-.944)/.056) * (1 - resetEase((hit-.027)/.05))
	kick := max(0., hit-.027)
	recoil := resetEase(kick/.064) * math.Exp(-5*kick)
	if r.sweep {
		s.pct = r.from + (r.to-r.from)*travel
		// 蓄力时由原色过渡到新星色，避免跨越百分比阈值时整个条带跳色。
		start, end := trackState{pct: r.from}.field(), trackState{pct: r.to, tiny: r.tiny}.field()
		field := start.transition(end, resetEase((run-.13)/.66))
		field.start = trackTint(field.start, 0x050e3b, .85*compress)
		field.end = trackTint(field.end, 0x192572, .8*compress)
		s.appearance = &field
	}
	s.lift = -2.6*pull + 1.6*travel*(1-resetEase(hit/.1)) - 8.6*compress + 3.2*recoil*math.Cos(7*math.Pi*(kick-.065))
	s.shake = (1-travel)*run*1.6*math.Sin(beat*1.8) + 2.7*recoil*math.Sin(10*math.Pi*(kick-.065))
	s.light = 1 - resetEase(hit)
	if !r.sweep {
		s.light *= travel
	}
	s.power = resetEase(run/.86) * (.88 + .12*math.Cos(beat)) * (1 - resetEase(hit))
	s.power *= 1 - .85*compress
	s.ripple = 1.85 * s.power
	s.impact = kick
	return s
}

func (r *resetEffect) render(c, base *canvas, area rect, p float64) bool {
	if p >= 1 {
		return c.metricLayer(base, area, 0, 0, 1)
	}
	s := r.state(p)
	c.box(area, 0, white)
	c.drawBalanceTrack(r.track, s)
	if charge := p * float64(resetDuration) / float64(resetContact); r.to > 0 && charge > 0 && charge < 1 {
		c.resetLights(r.track, 0).gather(s, charge)
	}
	return true
}
