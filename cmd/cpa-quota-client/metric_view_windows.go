package main

import (
	"fmt"
	"math"
	"time"

	"github.com/Kingderman/cpa-quota-client/internal/codexstats"
)

// 详情页绑定打开时的那一轮。后台照常刷新列表，其他任务的开始/结束不会切换详情。
type metricView struct {
	tab             int
	task            codexstats.Session
	status          string
	short           bool
	cursor, pressed int
	locked          bool
}

func (a *desktop) openMetric(tab int) {
	opening := a.inspect == nil
	if opening {
		item, _ := a.currentTask()
		if a.mini() && len(a.sessions) > 1 {
			a.selectedID, a.selectedAt = item.ID, item.StartedAt
			a.sessionPage = a.selectedIndex() / a.perPage()
		}
		a.inspect = &metricView{task: item}
		a.inspect.follow(a.sessions, a.recent)
	}
	a.inspect.tab = tab
	a.inspect.resetCursor()
	a.hover = 0
	if opening {
		a.startMetricMotion(a.inspect, false)
	} else {
		a.stopMetricMotion()
	}
	if a.hwnd != 0 {
		a.refresh()
	}
	id := tab
	if a.shown(idTrend) && a.enabled(idTrend) {
		id = idTrend
	}
	a.focus(id)
}

func (a *desktop) closeMetric() {
	v := a.inspect
	a.inspect = nil
	a.hover = 0
	// 从单任务详情返回时，若已经出现第二个任务，返回所选会话卡片。
	if a.listing() {
		for i, s := range a.sessions {
			if v.sameTask(s) {
				a.selectedID, a.selectedAt = s.ID, s.StartedAt
				a.sessionPage = i / a.perPage()
				break
			}
		}
	}
	a.startMetricMotion(v, true)
	if a.hwnd != 0 {
		a.refresh()
	}
	if a.mini() && v.tab == idContextTab {
		a.focus(idMode)
	} else if !a.mini() && a.listing() {
		a.focus(idSessionRow)
	} else {
		a.focus(idStats + v.tab - idContextTab)
	}
}

func (v *metricView) sameTask(s codexstats.Session) bool {
	return s.ID == v.task.ID && s.StartedAt.Equal(v.task.StartedAt)
}

func (v *metricView) follow(items []codexstats.Session, recent *codexstats.Session) {
	var lockedSample chartSample
	if v.locked && v.cursor >= 0 && v.cursor < v.count() {
		lockedSample = v.point(v.cursor)
	}
	var selected *codexstats.Session
	v.status = "上次记录"
	for i, s := range items {
		if v.sameTask(s) || (v.task.ID == "" && len(items) == 1) {
			selected = &items[i]
			v.status = "运行中"
			break
		}
	}
	if selected == nil && recent != nil && (v.sameTask(*recent) || (v.task.ID == "" && len(items) == 0)) {
		selected = recent
		v.status = "已完成"
	}
	if selected == nil {
		if v.task.ID == "" {
			v.status = "等待会话"
		}
		return
	}
	v.task = *selected
	if !v.locked {
		return
	}
	// 以实际采样时间和读数识别锁定点。滑出最近 N 条后恢复跟随最新样本。
	for i := 0; i < v.count(); i++ {
		if v.point(i) == lockedSample {
			v.cursor = i
			return
		}
	}
	v.resetCursor()
}

func (v *metricView) resetCursor() { v.cursor, v.pressed, v.locked = -1, -1, false }

func (v *metricView) scope() codexstats.Session {
	item := v.task
	n := 60
	if v.short {
		n = 20
	}
	item.SpeedHistory = item.SpeedHistory[max(0, len(item.SpeedHistory)-n):]
	item.CacheHistory = item.CacheHistory[max(0, len(item.CacheHistory)-n):]
	return item
}
func (v *metricView) count() int {
	switch v.tab {
	case idSpeedTab:
		return len(v.scope().SpeedHistory)
	case idCacheTab:
		return len(v.scope().CacheHistory)
	}
	return 0
}

type chartSample struct {
	at            time.Time
	value         float64
	cached, input int64
}

func (v *metricView) point(i int) chartSample {
	s := v.scope()
	if v.tab == idSpeedTab {
		x := s.SpeedHistory[i]
		return chartSample{at: x.At, value: x.TPS}
	}
	x := s.CacheHistory[i]
	return chartSample{at: x.At, value: 100 * float64(x.Cached) / float64(x.Input), cached: x.Cached, input: x.Input}
}
func (v *metricView) selected() int {
	if v.cursor >= 0 && v.cursor < v.count() {
		return v.cursor
	}
	return v.count() - 1
}

func (v *metricView) summary() (names, values [3]string) {
	speed := v.tab == idSpeedTab
	names = [3]string{"加权命中率", "最高命中率", "最低命中率"}
	if speed {
		names = [3]string{"平均速度", "峰值速度", "谷值速度"}
	}
	if v.count() == 0 {
		return names, [3]string{"—", "—", "—"}
	}
	s := v.scope()
	if speed {
		avg, peak, low := s.SpeedStats()
		return names, [3]string{tpsText(avg), tpsText(peak), tpsText(low)}
	}
	high, low := 0.0, 100.0
	for i := range s.CacheHistory {
		ratio := v.point(i).value
		high, low = max(high, ratio), min(low, ratio)
	}
	return names, [3]string{ratioText(100 * s.CacheHitRate()), ratioText(high), ratioText(low)}
}

// 对近乎满命中或近乎零的样本，避免把舍入后的边界当成精确值。
func ratioText(p float64) string {
	switch {
	case p > 99.99 && p < 100:
		return ">99.99"
	case p > 0 && p < 0.01:
		return "<0.01"
	default:
		return fmt.Sprintf("%.2f", p)
	}
}

func (v *metricView) description() string {
	if v == nil {
		return ""
	}
	title := controls[v.tab].label + "，" + v.task.Project + " #" + v.task.ID + "，" + v.status + "。"
	if v.tab == idContextTab {
		return title + v.contextText()
	}
	if v.count() == 0 {
		return title + "暂无历史样本"
	}
	names, values := v.summary()
	unit := " TPS"
	if v.tab == idCacheTab {
		unit = "%"
	}
	text := title
	for i, n := range names {
		text += n + " " + values[i] + unit + "。"
	}
	return text + v.sampleInfo()
}

func (v *metricView) sampleInfo() string {
	i := v.selected()
	if i < 0 {
		return ""
	}
	p := v.point(i)
	if v.tab == idSpeedTab {
		label := fmt.Sprintf("第 %d / %d 轮    ", i+1, v.count())
		// 新轮测量尚未就绪时，趋势末点仍可能属于之前的轮次。
		if i == v.count()-1 && v.task.HasTPS && p.at.Equal(v.task.SpeedAt) && v.status != "上次记录" {
			m := speedMetric(v.task.Snapshot)
			return label + m.caption + "    " + m.value + m.unit
		}
		return label + "历史读数    " + sampleTime(p.at) + "    " + tpsText(p.value) + " TPS"
	}
	value := ratioText(p.value) + "%    命中 " + tokens(p.cached) + " / " + tokens(p.input)
	return fmt.Sprintf("第 %d / %d 次    %s    %s", i+1, v.count(), sampleTime(p.at), value)
}

// 折线按真实样本次序等距排布，横轴的抽样时间标签用于核对采样时刻。
var trendPlot = rect{112, 329, 653, 136}

func pointX(i, n int) int {
	if n <= 1 {
		return trendPlot.x + trendPlot.w/2
	}
	return trendPlot.x + int(math.Round(float64(i*trendPlot.w)/float64(n-1)))
}

func (a *desktop) chartPointer(lParam uintptr, down bool) {
	v := a.inspect
	n := v.count()
	if n == 0 || (v.locked && !down) {
		return
	}
	x := int(int16(lParam)) + a.px(controls[idTrend].bounds.x)
	rate := float64(x-a.px(trendPlot.x)) / float64(max(1, a.px(trendPlot.x+trendPlot.w)-a.px(trendPlot.x)))
	index := min(n-1, max(0, int(math.Round(rate*float64(n-1)))))
	if down {
		v.pressed = index
		return
	}
	if v.cursor != index {
		v.cursor = index
		if a.hwnd != 0 {
			a.updateControl(idTrend)
		}
	}
}
func (a *desktop) togglePoint() {
	v := a.inspect
	target := v.pressed
	if a.keyboard || target < 0 || target >= v.count() {
		target = v.selected()
	}
	v.pressed = -1
	if v.locked && v.cursor == target {
		v.resetCursor()
		if !a.keyboard {
			v.cursor = target
		}
	} else {
		v.cursor = target
		v.locked = true
	}
	a.updateControl(idTrend)
}

func (a *desktop) moveCursor(key uintptr) bool {
	v := a.inspect
	if v.count() == 0 {
		return false
	}
	i := v.selected()
	switch key {
	case 37:
		i = max(0, i-1)
	case 39:
		i = min(v.count()-1, i+1)
	case 36:
		i = 0
	case 35:
		i = v.count() - 1
	default:
		return false
	}
	v.cursor, v.locked = i, true
	a.focus(idTrend)
	a.updateControl(idTrend)
	return true
}
