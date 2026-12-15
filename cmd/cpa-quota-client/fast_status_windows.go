package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"time"

	"github.com/Kingderman/cpa-quota-client/internal/codexstats"
	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
)

const (
	wmAppFastStatus = 0x8000 + 41
	fastTimeout     = 2 * time.Second
	fastRetry       = 2 * time.Second
	fastUnsupported = 5 * time.Minute
	// 采样由窗口已有的 3 秒定时器触发。预留计时器抖动及一次查询超时。
	fastActivePoll    = 2800 * time.Millisecond
	fastActiveTimeout = 6 * time.Second
)

// 仅 UI 线程拥有状态。每次请求使用独立的回传通道，取消后不再接收旧消息。
type fastStatus struct {
	fetch          func(context.Context, string, string) (quotaclient.FastReceipts, error)
	notify         func()
	targets        map[fastTarget]*fastCheck
	seen           map[string]time.Time
	running        map[fastRunningTarget]time.Time // 值为已确认状态的截止时间。
	activePollAt   time.Time
	activeDue      bool
	legacyUntil    time.Time
	results        chan fastResult
	stop           context.CancelFunc
	wake           *time.Timer
	blocked, since time.Time
	scope          [sha256.Size]byte
	paused         bool
}

type fastTarget struct {
	id, hash  string
	start, at time.Time
}

type fastCheck struct {
	deadline, retryAt, confirmed time.Time
	attempts                     int
	pending                      bool
}

type fastRunningTarget struct {
	hash  string
	start time.Time
}

type fastResult struct {
	start    time.Time
	receipts map[string]time.Duration
	active   map[string]struct{}
	legacy   bool
	err      error
}

func targetOf(s codexstats.Session) fastTarget {
	return fastTarget{s.ID, s.ResponseHash, s.StartedAt, s.ResponseAt}
}

func runningTargetOf(s codexstats.Session) fastRunningTarget {
	return fastRunningTarget{s.FastTurnHash, s.StartedAt}
}

func (a *desktop) initFastStatus() {
	hwnd := a.hwnd
	a.fastStatus.fetch = quotaclient.FetchFastReceipts
	a.fastStatus.notify = func() { postMessage.Call(hwnd, wmAppFastStatus, 0, 0) }
	a.isFast = a.fastStatus.active
}

func (f *fastStatus) active(s codexstats.Session, now time.Time) bool {
	if f.paused {
		return false
	}
	if s.FastTurnHash != "" && now.Before(f.running[runningTargetOf(s)]) {
		return true
	}
	c := f.targets[targetOf(s)]
	return c != nil && now.Before(c.confirmed) && now.Before(c.deadline)
}

func (f *fastStatus) cancelFastRequest() {
	if f.stop != nil {
		f.stop()
		f.stop = nil
	}
	f.results = nil
	if f.wake != nil {
		f.wake.Stop()
		f.wake = nil
	}
}

func (f *fastStatus) pause() {
	f.cancelFastRequest()
	f.paused = true
	f.running = nil
	f.activePollAt = time.Time{}
	f.activeDue = false
	for _, c := range f.targets {
		c.pending = false
	}
}

func (a *desktop) pauseFastStatus() {
	if a.fastStatus.fetch == nil {
		return
	}
	a.fastStatus.pause()
	a.syncFastMotion(time.Now())
}

func (a *desktop) clearFastStatus() {
	a.pauseFastStatus()
	f := &a.fastStatus
	f.blocked = time.Time{}
	f.seen = nil
	f.targets = nil
	f.legacyUntil = time.Time{}
	f.scope = [sha256.Size]byte{}
	// 不允许用新地址或新 Key 验证配置更改之前的历史记录。
	f.since = time.Now()
}

func fastScope(cfg quotaclient.Settings) [sha256.Size]byte {
	return sha256.Sum256([]byte(cfg.ServerURL + "\x00" + cfg.APIKey))
}

func (a *desktop) observeFastStatus(s sessionSample) {
	f := &a.fastStatus
	if f.fetch == nil || !a.configured() || !a.shouldSample() {
		return
	}
	scope := fastScope(a.cfg)
	if f.scope != ([sha256.Size]byte{}) && scope != f.scope {
		a.clearFastStatus()
	}
	f.scope = scope
	now := time.Now()
	wasPaused := f.paused
	f.observe(s, now)
	f.schedule(a.cfg, now)
	if wasPaused {
		a.syncFastMotion(now)
	}
}

func (a *desktop) collectFastStatus() {
	f := &a.fastStatus
	if f.fetch == nil || f.paused || !a.shouldSample() {
		return
	}
	if f.scope == ([sha256.Size]byte{}) {
		return
	}
	if !a.configured() || f.scope != fastScope(a.cfg) {
		a.clearFastStatus()
		return
	}
	now := time.Now()
	select {
	case result := <-f.results:
		f.cancelFastRequest()
		f.accept(result, now)
	default:
	}
	a.syncFastMotion(now)
	f.schedule(a.cfg, now)
}

// 仅保留当前响应，任务消失、切换轮次或新消息到达后旧回执立即失效。
func (f *fastStatus) observe(s sessionSample, now time.Time) {
	f.paused = false
	nextRunning := make(map[fastRunningTarget]time.Time)
	pollReady := f.activeDue || !now.Before(f.activePollAt.Add(fastActivePoll))
	if !now.Before(f.legacyUntil) && !now.Before(f.blocked) {
		for _, item := range s.items {
			ref := runningTargetOf(item)
			if ref.hash != "" && !ref.start.IsZero() && ref.start.After(f.since) && !ref.start.After(now) {
				confirmed, known := f.running[ref]
				nextRunning[ref] = confirmed
				pollReady = pollReady || !known
			}
		}
	}
	f.running = nextRunning
	f.activeDue = len(f.running) != 0 && pollReady
	if f.seen == nil {
		f.seen = make(map[string]time.Time)
	}
	for hash, until := range f.seen {
		if !now.Before(until) {
			delete(f.seen, hash)
		}
	}
	next := make(map[fastTarget]*fastCheck)
	include := func(item codexstats.Session) {
		ref := targetOf(item)
		deadline := ref.at.Add(quotaclient.FastReceiptTTL)
		if ref.hash == "" || !ref.at.After(f.since) || ref.at.Before(ref.start) || ref.at.After(now) || !now.Before(deadline) || now.Before(f.blocked) {
			return
		}
		if c := f.targets[ref]; c != nil {
			next[ref] = c
		} else if _, seen := f.seen[ref.hash]; !seen {
			next[ref] = &fastCheck{deadline: deadline}
			f.seen[ref.hash] = deadline
		}
	}
	for _, item := range s.items {
		include(item)
	}
	if len(s.items) == 0 && s.recent != nil {
		include(*s.recent)
	}
	if s.finished != nil {
		include(*s.finished)
	}
	f.targets = next
	if len(f.running) != 0 && f.results != nil {
		return
	}
	for _, c := range next {
		if c.pending {
			return
		}
	}
	f.cancelFastRequest()
}

// 单个在途请求覆盖同一批目标。新会话只入队，不抢占其他任务的补查。
// 查询无匹配时，等待服务器的异步结算落地后最多再查询一次。
func (f *fastStatus) schedule(cfg quotaclient.Settings, now time.Time) {
	if f.paused || (len(f.targets) == 0 && len(f.running) == 0) || now.Before(f.blocked) {
		return
	}
	due := f.results == nil && f.activeDue
	var earliest time.Time
	for _, until := range f.running {
		if now.Before(until) && (earliest.IsZero() || until.Before(earliest)) {
			earliest = until
		}
	}
	for _, c := range f.targets {
		// 关闭系统动画时也要在回执到期时撤下静态标记。
		if now.Before(c.confirmed) && now.Before(c.deadline) {
			until := c.confirmed
			if c.deadline.Before(until) {
				until = c.deadline
			}
			if earliest.IsZero() || until.Before(earliest) {
				earliest = until
			}
		}
		if f.results != nil || !now.Before(c.deadline) || !c.confirmed.IsZero() || c.attempts >= 2 {
			continue
		}
		if c.attempts == 0 || !now.Before(c.retryAt) {
			due = true
			c.pending = true
			c.attempts++
			c.retryAt = now.Add(fastRetry)
		} else if c.retryAt.Before(c.deadline) && (earliest.IsZero() || c.retryAt.Before(earliest)) {
			earliest = c.retryAt
		}
	}
	if f.wake != nil {
		f.wake.Stop()
		f.wake = nil
	}
	if !earliest.IsZero() {
		f.wake = time.AfterFunc(earliest.Sub(now), f.notify)
	}
	if !due {
		return
	}
	if len(f.running) != 0 {
		f.activePollAt = now
		f.activeDue = false
	}
	ctx, cancel := context.WithTimeout(context.Background(), fastTimeout)
	out := make(chan fastResult, 1)
	f.stop, f.results = cancel, out
	fetch, notify := f.fetch, f.notify
	go func() {
		receipts, err := fetch(ctx, cfg.ServerURL, cfg.APIKey)
		if ctx.Err() == context.Canceled {
			return
		}
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		out <- fastResult{start: now, receipts: receipts.Completed, active: receipts.Active, legacy: receipts.Legacy, err: err}
		notify()
	}()
}

func (f *fastStatus) accept(r fastResult, now time.Time) {
	if errors.Is(r.err, quotaclient.ErrFastStatusUnavailable) {
		f.blocked = now.Add(fastUnsupported)
	}
	if r.err == nil && r.legacy {
		f.legacyUntil = now.Add(fastUnsupported)
		f.running = nil
		f.activeDue = false
	}
	for key := range f.running {
		_, matched := r.active[key.hash]
		if r.err == nil && matched && !key.start.After(r.start) {
			f.running[key] = r.start.Add(fastActiveTimeout)
		} else {
			f.running[key] = time.Time{}
		}
	}
	for key, c := range f.targets {
		if !c.pending && c.confirmed.IsZero() {
			continue
		} // 排队或已关闭的窗口不能借用其他响应。
		c.pending = false
		if r.err != nil {
			c.confirmed = time.Time{}
			c.attempts = 2
			continue
		}
		ttl, ok := r.receipts[key.hash]
		if !ok {
			c.confirmed = time.Time{}
			continue
		}
		until := r.start.Add(ttl)
		if !c.confirmed.IsZero() && c.confirmed.Before(until) {
			until = c.confirmed
		}
		c.confirmed = until
		c.attempts = 2
	}
}
