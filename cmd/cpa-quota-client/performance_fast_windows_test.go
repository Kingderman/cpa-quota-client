package main

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/Kingderman/cpa-quota-client/internal/codexstats"
	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
)

func TestPerformanceAndFastKeepLocalSpeed(t *testing.T) {
	a := fastTestDesktop(t)
	a.page = overview
	now := time.Now()
	want := metricFixture(now)
	a.sessions = []codexstats.Session{metricFixture(now)}
	hash := fastSample(want.ID, now).ResponseHash
	a.sessions[0].ResponseHash, a.sessions[0].ResponseAt = hash, now
	a.fastStatus.fetch = func(context.Context, string, string) (quotaclient.FastReceipts, error) {
		return quotaclient.FastReceipts{Completed: map[string]time.Duration{hash: 10 * time.Second}}, nil
	}
	deliver := func(p performanceReading) {
		t.Helper()
		_, id, ok := a.performanceRequest.begin()
		if !ok {
			t.Fatal("性能查询被其他请求占用")
		}
		a.answers <- reply{id: id, performance: &p}
		a.collect()
	}
	check := func(p performanceReading, lit bool) {
		t.Helper()
		if a.reading.performance != p {
			t.Fatal("性能行没有保留独立查询结果")
		}
		if targets := a.fastSurfaces(time.Now(), true, true); targets.card != lit || targets.dial != lit {
			t.Fatalf("速度卡与悬浮窗应仅跟随匹配回执，期望点亮 %v", lit)
		}
		s := a.sessions[0]
		if !s.HasTPS || s.TPS != want.TPS || s.SpeedAt != want.SpeedAt ||
			!slices.Equal(s.History, want.History) || !slices.Equal(s.SpeedHistory, want.SpeedHistory) {
			t.Fatal("服务器性能或加速回执改写了本机速度或历史")
		}
	}

	high := fastPreviewPerformance()
	deliver(high)
	check(high, false)
	a.observeFastStatus(sessionSample{items: a.sessions})
	awaitFast(t, a)
	check(high, true)
	empty := newPerformanceReading(nil, nil)
	deliver(empty)
	check(empty, true)
	a.observeFastStatus(sessionSample{})
	check(empty, false)
}
