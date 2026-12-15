package main

import (
	"fmt"
	"reflect"
	"time"

	"github.com/Kingderman/cpa-quota-client/internal/codexstats"
)

const (
	sessionRows  = 4
	expandedRows = 10
)

type sessionSample struct {
	epoch    uint64
	items    []codexstats.Session
	status   string
	recent   *codexstats.Session
	finished *codexstats.Session
}

// 只将详情所属轮次的标识拷贝至后台，后台读取期间允许用户切换页面。
func (a *desktop) metricTarget() (string, time.Time) {
	if a.inspect == nil {
		return "", time.Time{}
	}
	return a.inspect.task.ID, a.inspect.task.StartedAt
}

// 读取与最近完成快照共享一次扫描，两者不能在不同请求间拼接。
func readSessions(r *codexstats.Reader, id string, started time.Time) sessionSample {
	var s sessionSample
	s.items, s.status = r.ReadActive()
	if item, ok := r.LastFinished(); ok {
		s.recent = &item
	}
	// 同一次轮询可能有多项任务结束。详情与概览各自取回正确的末次读数。
	if id != "" {
		if item, ok := r.FinishedFor(id, started); ok {
			s.finished = &item
		}
	}
	return s
}

func (a *desktop) sample() {
	if a.sampling || !a.shouldSample() {
		return
	}
	if a.reader == nil {
		a.reader = codexstats.New()
	}
	a.sampling = true
	reader, updates, done, hwnd, epoch := a.reader, a.updates, a.done, a.hwnd, a.epoch
	id, started := a.metricTarget()
	go func() {
		s := readSessions(reader, id, started)
		s.epoch = epoch
		select {
		case updates <- s:
			select {
			case <-done:
				return
			default:
				postMessage.Call(hwnd, wmAppStats, 0, 0)
			}
		case <-done:
		}
	}()
}

// 阅读器按开始时间和标识稳定排序。详情按“会话 + 本轮开始时间”跟踪，
// 避免同一会话开启新任务时继承上一轮的选中状态和读数。
type sessionBoard struct {
	sessions      []codexstats.Session
	recent        *codexstats.Session
	sessionStatus string
	sessionPage   int
	expanded      bool
	selectedID    string
	selectedAt    time.Time
}

func (b *sessionBoard) listing() bool { return len(b.sessions) > 1 && b.selectedID == "" }
func (b *sessionBoard) fullList() bool {
	return b.listing() && b.expanded && len(b.sessions) > sessionRows
}
func (b *sessionBoard) perPage() int {
	if b.expanded && len(b.sessions) > sessionRows {
		return expandedRows
	}
	return sessionRows
}
func (b *sessionBoard) sessionPages() int { return (len(b.sessions) + b.perPage() - 1) / b.perPage() }
func (b *sessionBoard) sessionAt(row int) (codexstats.Session, bool) {
	index := b.sessionPage*b.perPage() + row
	if row < 0 || row >= b.perPage() || index < 0 || index >= len(b.sessions) {
		return codexstats.Session{}, false
	}
	return b.sessions[index], true
}
func (b *sessionBoard) selectedIndex() int {
	if b.selectedID != "" {
		for i, s := range b.sessions {
			if s.ID == b.selectedID && s.StartedAt.Equal(b.selectedAt) {
				return i
			}
		}
	}
	return -1
}
func (b *sessionBoard) detail() (codexstats.Session, bool) {
	switch len(b.sessions) {
	case 0:
		if b.recent != nil {
			return *b.recent, true
		}
	case 1:
		return b.sessions[0], true
	default:
		if i := b.selectedIndex(); i >= 0 {
			return b.sessions[i], true
		}
	}
	return codexstats.Session{}, false
}

func (a *desktop) setSessions(items []codexstats.Session, status string, recent *codexstats.Session) {
	a.acceptSessions(sessionSample{items: items, status: status, recent: recent})
}

func (a *desktop) acceptSessions(s sessionSample) {
	a.observeFastStatus(s)
	items, status, recent := s.items, s.status, s.recent
	terminal := recent
	changed := false
	// 忽略用户关闭详情或已切换到另一轮后才送达的终态。
	if v := a.inspect; v != nil && s.finished != nil && v.sameTask(*s.finished) {
		terminal = s.finished
		changed = v.status != "已完成" || !reflect.DeepEqual(v.task, *terminal)
	}
	if !changed && status == a.sessionStatus && reflect.DeepEqual(a.sessions, items) && reflect.DeepEqual(a.recent, recent) {
		return
	}
	a.sessions, a.sessionStatus, a.recent = items, status, recent
	if a.inspect != nil {
		a.inspect.follow(items, terminal)
	}
	if len(items) <= sessionRows {
		a.expanded = false
	}
	if i := a.selectedIndex(); i >= 0 && len(items) > 1 {
		a.sessionPage = i / a.perPage()
	} else {
		a.selectedID, a.selectedAt = "", time.Time{}
		a.sessionPage = max(0, min(a.sessionPage, a.sessionPages()-1))
	}
	a.updateSessions()
	if a.page != overview {
		a.syncFastMotion(time.Now())
	}
	if a.floatVisible() {
		a.refreshFloat()
	}
}

func (a *desktop) updateSessions() {
	if a.hwnd != 0 && a.page == overview && (a.mini() || a.narrow) {
		a.refresh()
		return
	}
	if a.motion != nil && a.motion.reset == nil && a.listing() && a.inspect == nil {
		a.stopMetricMotion()
	}
	if a.hwnd != 0 && a.page == overview {
		a.syncControls(idQuery, idQuota+1)
	}
}

func (a *desktop) openSession(row int) {
	if s, ok := a.sessionAt(row); ok && a.listing() {
		a.selectedID, a.selectedAt = s.ID, s.StartedAt
		a.floatSelect(s)
		a.updateSessions()
		a.focus(idSessionBack)
	}
}

func (a *desktop) backToSessions() {
	index := a.selectedIndex()
	a.selectedID, a.selectedAt = "", time.Time{}
	a.updateSessions()
	if index >= 0 {
		a.focus(idSessionRow + index%a.perPage())
	}
}

// 仅改变布局，不触碰额度或价目表的请求状态。切换后保留当前页首会话。
func (a *desktop) toggleExpanded() {
	if !a.listing() || len(a.sessions) <= sessionRows {
		return
	}
	first := a.sessionPage * a.perPage()
	a.expanded = !a.expanded
	a.sessionPage = first / a.perPage()
	a.updateSessions()
}

func (a *desktop) pageBy(delta int) bool {
	if a.inspect != nil || a.mini() {
		return false
	}
	switch {
	case a.page == prices:
		a.turnPage(a.catalog.index + delta)
	case a.page == overview && a.listing():
		next := a.sessionPage + delta
		if next >= 0 && next < a.sessionPages() {
			a.sessionPage = next
			a.updateSessions()
		}
	default:
		return false
	}
	return true
}

func isSessionRow(id int) bool { return id >= idSessionRow && id < idSessionRow+expandedRows }

// 已连接时把会话表放在服务端数据之后。未连接时留出下方的连接入口。
func (a *desktop) tableTop() int {
	if !a.configured() || a.fullList() {
		return 69
	}
	return 350
}

func (a *desktop) controlBounds(id int) rect {
	if a.mini() {
		if b, ok := miniBounds[id]; ok {
			if !a.configured() {
				switch id {
				case idQuery:
					b.x, b.w = 226, 108
				case idQuota:
					b.w = 216
				}
			}
			return b
		}
	}
	b := controls[id].bounds
	if a.page == overview {
		switch id {
		case idSessionPick:
			if a.listing() {
				b.y, b.h = a.tableTop()+3, 36
			}
		case idSessionPrev, idSessionNext, idSessionExpand:
			b.y = a.tableTop() + 6
		case idQuery:
			if a.listing() && !a.configured() {
				b.y = 306
			}
		case idQuota:
			if !a.listing() || a.configured() {
				b.y, b.h = 122, 116
			}
		}
	}
	if isPriceStar(id) {
		// 一颗星对应当前页内的整个模型，独立于各档详情按钮。
		g := a.catalog.modelSpan(id - idPriceStar)
		b.y += (g.last - g.first) * controls[idPriceRow].bounds.h / 2
	}
	if id == idPriceCurrency && a.catalog.detail != 0 {
		b.y, b.h = 86, 36
	}
	if isSessionRow(id) {
		total, minRows := 124, 2
		if a.fullList() {
			total, minRows = 371, 5
		}
		n := max(minRows, min(a.perPage(), len(a.sessions)-a.sessionPage*a.perPage()))
		i := id - idSessionRow
		top := a.tableTop() + 74
		b.y = top + i*total/n
		b.h = top + (i+1)*total/n - b.y
	}
	return b
}

func sessionIdentity(s codexstats.Session, recent bool) string {
	status := "运行中"
	if recent {
		status = "最近完成"
	}
	return fmt.Sprintf("Codex %s，%s #%s，%s，%s。", status, s.Project, s.ID, s.Model, sampleTime(s.UpdatedAt))
}

func sessionLabel(s codexstats.Session, recent bool) string {
	m := metrics(s.Snapshot)
	return sessionIdentity(s, recent) + fmt.Sprintf("%s %s。%s %s。%s %s。", m[0].title, m[0].display(), m[1].title, m[1].display(), m[2].title, m[2].display())
}
