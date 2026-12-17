package main

import (
	"math"
	"time"
)

const (
	// 轨道、主星和字轮共享相位，组合播放时统一拉长节奏。
	resetPlayback = 5200 * time.Millisecond
	resetDuration = 3200 * time.Millisecond
	resetContact  = 2100 * time.Millisecond
	resetBurst    = 700 * time.Millisecond
)

// 动效只消费已经确认的两份读数，不参与兑换、刷新或次数计算。
type resetEffect struct {
	track           rect
	from, to        float64
	sweep, tiny     bool
	lightOnly       bool // 累计花费没有额度进度，沿空白处播放星光。
	showTotal       bool // 多周期账号用券时短暂显示受影响的总额度。
	amount, percent *resetReel
}

func (a *desktop) celebrateReset(before panelReading) {
	a.celebrateCredit(before, false)
}

func (a *desktop) celebrateVoucher(before panelReading) {
	a.celebrateCredit(before, true)
}

func (a *desktop) celebrateCredit(before panelReading, voucher bool) {
	if !a.shown(idBankedStatus) || !a.panelVisible() || a.tray.hidden || a.tray.disposed || !a.animateUI() {
		return
	}
	a.stopMetricMotion()
	a.stopUI()
	var m *metricMotion
	if voucher {
		m = a.newVoucherCelebration(before)
	} else {
		m = a.newResetCelebration(before)
	}
	if m != nil {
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
	r := &resetEffect{from: barPercent(old), to: barPercent(next)}
	r.sweep = before.totalOnly() && old != "" && r.to > r.from
	return a.newCreditMotion(r)
}

func (a *desktop) newCreditMotion(r *resetEffect) *metricMotion {
	bar := balanceTrack(a.controlBounds(idQuota))
	r.track = bar
	// 轨道位图只留回弹余量。爆发时额外的星光直接叠在额度控件的留白上。
	area := rect{bar.x, bar.y - 5, bar.w, bar.h + 10}
	m := &metricMotion{entrance: area, frame: a.newCanvas(area), detail: a.newCanvas(area), duration: resetDuration, reset: r}
	if m.frame == nil || m.detail == nil {
		m.close()
		return nil
	}
	r.tiny = r.to == 0 && m.detail.totalPercentColor(0) != red
	m.detail.box(area, 0, white)
	if !r.lightOnly {
		m.detail.drawBalanceTrack(bar, trackState{pct: r.to, tiny: r.tiny})
	}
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
	return math.Pow(min(1., max(0., (run-.48)/.52)), 1.93)
}

// 星核先在落点展开，随后光面从新余额处扫回左端，末段减速。
func resetRefill(impact float64) float64 {
	t := min(1., max(0., (impact-.045)/.68))
	return 1 - math.Pow(1-t, 1.48)
}

// 前段保留蓄力时间，冲刺一直加速到接触点。只有撞击后的回波减速。
func (r *resetEffect) state(p float64) trackState {
	s := trackState{pct: r.to, tiny: r.tiny, phase: p}
	elapsed := p * float64(resetDuration)
	run := min(1., elapsed/float64(resetContact))
	travel := resetTravel(run)
	hit := max(0., (elapsed-float64(resetContact))/float64(resetDuration-resetContact))
	pull := math.Sin(math.Pi * min(1., run*1.45))
	beat := 2 * math.Pi * (1.5*run + 5.5*run*run)
	// 碰撞前把星光压成一线，在终点略作停顿，给随后张开的光波留出反差。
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
	s.lift = -(2.5+.9*math.Cos(beat))*pull + 1.6*travel*(1-resetEase(hit/.1)) - 8.6*compress + 3.2*recoil*math.Cos(7*math.Pi*(kick-.065))
	s.shake = (1-travel)*run*1.28*math.Sin(beat*1.25) + 2.7*recoil*math.Sin(10*math.Pi*(kick-.065))
	s.light = 1 - resetRefill(kick)
	if !r.sweep {
		s.light *= travel
	}
	s.power = resetEase(run/.77) * (.83 + .17*math.Cos(beat)) * (1 - resetEase((hit-.36)/.54))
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
	if !r.lightOnly {
		c.drawBalanceTrack(r.track, s)
	} else {
		// 这里只画一束短暂的蓝色光尾，不为无限额账号虚构余额比例。
		l := c.resetLights(r.track, 0)
		x := max(14., s.pct*l.width/100-19)
		l.glow(x, 0, 100, 11, s.power*.88, blue, false)
		l.ray(x, 0, -min(130., x), 0, 2, s.power, blue)
	}
	if charge := p * float64(resetDuration) / float64(resetContact); r.to > 0 && charge > 0 && charge < 1 {
		// 根据起点选择来光方向，主星经过轨道中点时不换向。
		from := r.from
		if !r.sweep {
			from = r.to
		}
		c.resetLights(r.track, 0).gather(s, charge, from > 55)
	}
	return true
}
