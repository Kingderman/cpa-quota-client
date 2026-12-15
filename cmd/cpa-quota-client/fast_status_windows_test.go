package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Kingderman/cpa-quota-client/internal/codexstats"
	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
)

func fastSample(id string, at time.Time) codexstats.Session {
	return codexstats.Session{ID: id, StartedAt: at.Add(-time.Minute), Snapshot: codexstats.Snapshot{
		ResponseHash: fmt.Sprintf("%x", sha256.Sum256([]byte("resp_"+id))), ResponseAt: at,
		HasTPS: true, TPS: 42.5,
	}}
}

func fastTestDesktop(t *testing.T) *desktop {
	t.Helper()
	a := newDesktop(96)
	a.initFastStatus()
	a.fastStatus.notify = func() {}
	a.cfg = quotaclient.Settings{ServerURL: "https://example.invalid", APIKey: "cum-synthetic-only"}
	a.float = floatWindow{shown: true, hwnd: 1} // 只模拟可见性；主窗为 0，永不重画或发送窗口消息。
	t.Cleanup(a.clearFastStatus)
	return a
}

func awaitFast(t *testing.T, a *desktop) {
	t.Helper()
	select {
	case r := <-a.fastStatus.results:
		a.fastStatus.results <- r
		a.collectFastStatus()
	case <-time.After(5 * time.Second):
		t.Fatal("等待回执超时")
	}
}

func TestFastStatusEndToEnd(t *testing.T) {
	a := fastTestDesktop(t)
	now := time.Now()
	first, second := fastSample("first", now), fastSample("second", now)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v0/resource/plugins/cpa-usage-manager/fast-status" || r.URL.RawQuery != "" ||
			r.Method != "GET" || r.Header.Get("Authorization") != "Bearer cum-synthetic-only" ||
			r.Header.Get("X-CPA-Fast-Receipt") != "outbound-v1" {
			t.Error("回执请求异常")
		}
		switch calls.Add(1) {
		case 1:
			fmt.Fprintf(w, `{"items":[{"response_hash":%q,"outbound_service_tier":"priority","response_service_tier":"default","remaining_ms":9000}]}`, first.ResponseHash)
		case 2:
			fmt.Fprintf(w, `{"items":[{"response_hash":%q,"outbound_service_tier":"priority","response_service_tier":"default","remaining_ms":15000},{"response_hash":%q,"outbound_service_tier":"fast","response_service_tier":null,"remaining_ms":12000}]}`, first.ResponseHash, second.ResponseHash)
		default:
			t.Error("重复查询")
		}
	}))
	defer server.Close()
	a.cfg.ServerURL = server.URL
	s := sessionSample{items: []codexstats.Session{first, second}}
	a.observeFastStatus(s)
	awaitFast(t, a)
	f := &a.fastStatus
	if !a.isFast(first, time.Now()) || a.isFast(second, time.Now()) || calls.Load() != 1 || a.request.cancel != nil {
		t.Fatal("同一批的确认应按响应隔离，不能占用额度请求")
	}
	original := f.targets[targetOf(first)].confirmed
	if original.Sub(now) < 8*time.Second || !f.targets[targetOf(second)].retryAt.Equal(original.Add(-9*time.Second+fastRetry)) {
		t.Fatal("截止时间与补查必须从首次请求开始计算")
	}
	a.observeFastStatus(s)
	if f.results != nil || f.wake == nil {
		t.Fatal("等待补查时不应重复请求")
	}
	f.targets[targetOf(second)].retryAt = time.Now().Add(-time.Second)
	a.collectFastStatus()
	awaitFast(t, a)
	if !a.isFast(second, time.Now()) || !f.targets[targetOf(first)].confirmed.Equal(original) || calls.Load() != 2 {
		t.Fatal("补查只应点亮新目标，不能为已确认项续期")
	}
	a.pauseFastStatus()
	if a.isFast(first, time.Now()) || f.wake != nil {
		t.Fatal("隐藏时仍然激活")
	}
	a.observeFastStatus(s)
	if !a.isFast(first, time.Now()) || f.results != nil || a.isFast(first, original) {
		t.Fatal("恢复应复用未到期的确认，不续期也不重查")
	}
	a.observeFastStatus(sessionSample{recent: &second, finished: &first})
	if !a.isFast(first, time.Now()) || !a.isFast(second, time.Now()) {
		t.Fatal("同轮完成后应保留对应回执")
	}
	same := first
	same.StartedAt = same.StartedAt.Add(time.Second)
	if a.isFast(same, time.Now()) {
		t.Fatal("新一轮继承了前一轮")
	}
	a.observeFastStatus(sessionSample{})
	if a.isFast(first, time.Now()) || a.isFast(second, time.Now()) || f.wake != nil {
		t.Fatal("中断或消失后未清空")
	}
	a.observeFastStatus(s)
	if f.results != nil || a.isFast(first, time.Now()) {
		t.Fatal("延迟重放不应重新确认")
	}
}

func TestFastStatusNoBlindPolling(t *testing.T) {
	a := fastTestDesktop(t)
	now := time.Now()
	first := fastSample("one", now)
	s := sessionSample{recent: &first}
	f := &a.fastStatus
	var calls atomic.Int32
	f.fetch = func(context.Context, string, string) (quotaclient.FastReceipts, error) {
		calls.Add(1)
		return quotaclient.FastReceipts{}, quotaclient.ErrFastStatusUnavailable
	}
	key := a.cfg.APIKey
	a.cfg.APIKey = ""
	a.observeFastStatus(s)
	a.cfg.APIKey = key
	a.float.shown = false
	a.observeFastStatus(s)
	a.float.shown = true
	a.observeFastStatus(sessionSample{items: []codexstats.Session{{}, fastSample("old", now.Add(-16*time.Second)), fastSample("future", now.Add(time.Minute))}})
	if f.results != nil || calls.Load() != 0 {
		t.Fatal("无 Key、不可见、无 ID 或过期时不允许请求")
	}
	a.observeFastStatus(s)
	awaitFast(t, a)
	if f.blocked.Before(now.Add(4*time.Minute)) || a.isFast(first, now) {
		t.Fatal("旧版服务器必须退避")
	}
	a.observeFastStatus(sessionSample{items: []codexstats.Session{fastSample("new", now)}})
	if f.results != nil || calls.Load() != 1 {
		t.Fatal("旧版服务器触发轮询")
	}
	a.clearFastStatus()
	a.cfg.APIKey = "cum-second-synthetic"
	a.observeFastStatus(s)
	if !f.blocked.IsZero() || f.results != nil {
		t.Fatal("新 Key 不能沿用之前的响应和退避")
	}
}

func TestFastStatusLateResultAndBoundedRetries(t *testing.T) {
	a := fastTestDesktop(t)
	now := time.Now()
	first, second := fastSample("first", now), fastSample("second", now)
	f := &a.fastStatus
	var calls atomic.Int32
	f.fetch = func(ctx context.Context, server, key string) (quotaclient.FastReceipts, error) {
		calls.Add(1)
		return quotaclient.FastReceipts{Completed: map[string]time.Duration{first.ResponseHash: time.Second}}, nil
	}
	s := sessionSample{items: []codexstats.Session{first}}
	a.observeFastStatus(s)
	old := f.results
	r := <-old
	old <- r
	a.pauseFastStatus()
	if f.results != nil {
		t.Fatal("隐藏后仍可接收旧批次")
	}
	a.observeFastStatus(s)
	a.collectFastStatus()
	if a.isFast(first, now) || f.results != nil || f.wake == nil {
		t.Fatal("迟到回执不能复活")
	}
	f.targets[targetOf(first)].retryAt = now
	a.collectFastStatus()
	if f.results == nil {
		t.Fatal("取消的首查仍可使用一次补查")
	}
	both := sessionSample{items: []codexstats.Session{first, second}}
	waiting := f.results
	a.observeFastStatus(both)
	if f.results != waiting {
		t.Fatal("其他会话新活动不应抢占原任务补查")
	}
	awaitFast(t, a)
	if !a.isFast(first, time.Now()) || f.results == nil {
		t.Fatal("首个确认或排队的新目标丢失")
	}
	awaitFast(t, a)
	f.targets[targetOf(second)].retryAt = now
	a.collectFastStatus()
	awaitFast(t, a)
	a.observeFastStatus(both)
	if f.results != nil || calls.Load() != 4 || a.isFast(second, time.Now()) {
		t.Fatal("未命中仍反复查询或误激活")
	}
	a.clearFastStatus()
	a.observeFastStatus(s)
	if a.isFast(first, time.Now()) || f.results != nil {
		t.Fatal("配置更新后不得使用之前的确认")
	}
}

func TestFastStatusExpiryAndFailure(t *testing.T) {
	now := time.Now()
	s := fastSample("abc", now)
	f := fastStatus{}
	f.observe(sessionSample{recent: &s}, now)
	c := f.targets[targetOf(s)]
	c.pending = true
	f.accept(fastResult{start: now, receipts: map[string]time.Duration{s.ResponseHash: 800 * time.Millisecond}}, now.Add(time.Second))
	if f.active(s, now.Add(time.Second)) {
		t.Fatal("网络耗时未扣除")
	}
	c.pending = true
	c.confirmed = time.Time{}
	f.accept(fastResult{start: now.Add(10 * time.Second), receipts: map[string]time.Duration{s.ResponseHash: 15 * time.Second}}, now.Add(11*time.Second))
	if !f.active(s, now.Add(14*time.Second)) || f.active(s, now.Add(15*time.Second)) {
		t.Fatal("过期上限必须取本机剩余寿命与服务端期限的较小值")
	}
	f.accept(fastResult{err: context.DeadlineExceeded}, now.Add(12*time.Second))
	if f.active(s, now.Add(13*time.Second)) {
		t.Fatal("错误后不得保留加速")
	}
}

func TestFastStatusChangedConfigAndSupersededResponse(t *testing.T) {
	a := fastTestDesktop(t)
	f := &a.fastStatus
	now := time.Now().Add(-time.Second)
	x := fastSample("one", now)
	s := sessionSample{items: []codexstats.Session{x}}
	f.fetch = func(context.Context, string, string) (quotaclient.FastReceipts, error) {
		return quotaclient.FastReceipts{Completed: map[string]time.Duration{x.ResponseHash: time.Second}}, nil
	}
	a.observeFastStatus(s)
	out := f.results
	select {
	case old := <-out:
		out <- old
	case <-time.After(time.Second):
		t.Fatal("首次确认超时")
	}
	a.cfg.APIKey = "cum-other-key"
	a.collectFastStatus()
	if a.isFast(x, time.Now()) || f.results != nil || len(f.targets) > 0 {
		t.Fatal("换 Key 后接受了错误回执")
	}
	// Windows 时间戳精度可能让配置变动与事件相等，须严格晚于变动。
	x.ResponseAt = f.since
	f.observe(sessionSample{items: []codexstats.Session{x}}, f.since)
	if len(f.targets) != 0 {
		t.Fatal("配置切换瞬间的旧响应不能重用")
	}
	x.ResponseAt = f.since.Add(time.Millisecond)
	f.observe(sessionSample{items: []codexstats.Session{x}}, x.ResponseAt)
	if len(f.targets) != 1 {
		t.Fatal("应可确认新响应")
	}
	next := x
	next.ResponseHash = "another"
	next.ResponseAt = x.ResponseAt.Add(time.Millisecond)
	f.observe(sessionSample{items: []codexstats.Session{next}}, next.ResponseAt)
	f.accept(fastResult{start: x.ResponseAt, receipts: map[string]time.Duration{x.ResponseHash: time.Second}}, next.ResponseAt)
	if f.active(x, next.ResponseAt) || f.active(next, next.ResponseAt) {
		t.Fatal("前一响应命中了后一响应")
	}
}

func TestFastStatusActiveEndToEnd(t *testing.T) {
	a := fastTestDesktop(t)
	now := time.Now()
	first := fastSample("first", now)
	first.ResponseHash, first.ResponseAt = "", time.Time{}
	first.FastTurnHash = fmt.Sprintf("%064x", 1)
	second := first
	second.ID, second.FastTurnHash = "second", fmt.Sprintf("%064x", 2)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.RawQuery != "" || r.ContentLength != 0 ||
			r.Header.Get("X-CPA-Fast-Receipt") != "outbound-v1" ||
			r.Header.Get("Authorization") != "Bearer cum-synthetic-only" {
			t.Error("请求不得上报本机会话信息")
		}
		w.Header().Set("X-CPA-Fast-Receipt", "outbound-v1")
		switch calls.Add(1) {
		case 1, 2:
			fmt.Fprintf(w, `{"items":[],"active":[%q]}`, first.FastTurnHash)
		case 3:
			fmt.Fprint(w, `{"items":[]}`)
		case 4:
			fmt.Fprintf(w, `{"items":[],"active":[%q]}`, second.FastTurnHash)
		case 5:
			w.WriteHeader(http.StatusInternalServerError)
		default:
			t.Error("不应继续请求")
		}
	}))
	defer server.Close()
	a.cfg.ServerURL = server.URL
	f := &a.fastStatus
	s := sessionSample{items: []codexstats.Session{first, second}}
	a.observeFastStatus(s)
	if a.isFast(first, time.Now()) || a.isFast(second, time.Now()) {
		t.Fatal("收到确认前不应显示进行动画")
	}
	awaitFast(t, a)
	if !a.isFast(first, time.Now()) || a.isFast(second, time.Now()) || calls.Load() != 1 || f.wake == nil {
		t.Fatal("首个确认只应点亮匹配的轮次，并设置到期提醒")
	}
	oldUntil := f.running[runningTargetOf(first)]
	a.observeFastStatus(s)
	if f.results != nil {
		t.Fatal("相邻采样不得立即重复请求")
	}
	nextPoll := func() {
		t.Helper()
		now := f.activePollAt.Add(fastActivePoll)
		f.observe(s, now)
		f.schedule(a.cfg, now)
		awaitFast(t, a)
	}
	nextPoll()
	if !f.running[runningTargetOf(first)].After(oldUntil) || a.isFast(first, f.running[runningTargetOf(first)]) {
		t.Fatal("继续生成时应从查询开始续期，到期应立即失效")
	}
	nextPoll()
	if a.isFast(first, time.Now()) || a.isFast(second, time.Now()) {
		t.Fatal("服务器移除回执后必须撤下动画")
	}
	nextPoll()
	if a.isFast(first, time.Now()) || !a.isFast(second, time.Now()) {
		t.Fatal("其他会话的快速请求应独立点亮")
	}
	nextPoll()
	if a.isFast(second, time.Now()) {
		t.Fatal("查询失败后必须撤下动画")
	}
	a.observeFastStatus(sessionSample{finished: &first})
	if len(f.running) != 0 || f.results != nil || calls.Load() != 5 {
		t.Fatal("任务结束后不得继续轮询进行中的回执")
	}
}

func TestFastStatusActiveLifecycle(t *testing.T) {
	now := time.Now()
	first := codexstats.Session{ID: "same", StartedAt: now.Add(-time.Second),
		Snapshot: codexstats.Snapshot{FastTurnHash: fmt.Sprintf("%064x", 1)}}
	second := first
	second.StartedAt = now.Add(time.Millisecond)
	future := first
	future.StartedAt = now.Add(time.Hour)
	active := map[string]struct{}{first.FastTurnHash: {}}
	f := fastStatus{}
	f.observe(sessionSample{items: []codexstats.Session{first, future}}, now)
	if len(f.running) != 1 || !f.activeDue {
		t.Fatal("只应查询已实际开始的轮次")
	}
	f.accept(fastResult{start: now, active: active}, now)
	if !f.active(first, now) {
		t.Fatal("未确认有效轮次")
	}
	f.observe(sessionSample{items: []codexstats.Session{second}}, second.StartedAt)
	f.accept(fastResult{start: now, active: active}, second.StartedAt)
	if f.active(first, second.StartedAt) || f.active(second, second.StartedAt) || !f.activeDue {
		t.Fatal("旧轮匹配不能移交给同一会话的新轮")
	}
	f.accept(fastResult{start: second.StartedAt, active: active}, second.StartedAt)
	f.pause()
	if f.active(second, second.StartedAt) || f.activeDue || len(f.running) != 0 {
		t.Fatal("隐藏窗口应清除尚在生成的确认")
	}
	f.since = second.StartedAt
	f.observe(sessionSample{items: []codexstats.Session{second}}, second.StartedAt)
	if len(f.running) != 0 || f.activeDue {
		t.Fatal("修改配置后不应接受旧轮次")
	}
}
