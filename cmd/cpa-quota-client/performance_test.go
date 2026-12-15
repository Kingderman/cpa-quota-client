package main

import (
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
)

func TestPerformanceTPS(t *testing.T) {
	for _, tc := range []struct {
		tokens, ms int64
		want       string
	}{
		{1280, 12500, "102.4"}, {1, 300, "3.3"}, {2, 300, "6.7"}, {1, 4000, "0.3"},
		{1, 10000, "0.1"}, {1, 10001, "<0.1"}, {0, 42, "—"}, {42, 0, "—"},
		{3, 1, "3000.0"}, {300001, 100000, "—"}, {math.MaxInt64, 1, "—"},
		{math.MaxInt64, math.MaxInt64, "1000.0"}, {math.MaxInt64, math.MaxInt64 / 3, "—"},
		{math.MaxInt64 - 1, math.MaxInt64 / 3, "3000.0"}, {math.MaxInt64, math.MaxInt64/3 + 1, "3000.0"},
	} {
		if got := performanceTPS(&tc.tokens, &tc.ms); got != tc.want {
			t.Errorf("%d tokens / %d ms 得 %q，预期 %q", tc.tokens, tc.ms, got, tc.want)
		}
	}
	if performanceTPS(nil, new(int64(5))) != "—" || performanceTPS(new(int64(1)), nil) != "—" {
		t.Fatal("缺失原始读数时不能估算速度")
	}
}

func TestPerformanceDescription(t *testing.T) {
	if (performanceReading{}).description() != "" {
		t.Fatal("未查询时不能留下旧读数")
	}
	for _, tc := range []struct {
		p    *quotaclient.Performance
		err  error
		want string
	}{
		{nil, nil, "暂无成功请求"},
		{nil, quotaclient.ErrPerformanceUnavailable, "服务器未开通性能查询"},
		{&quotaclient.Performance{OutputTokens: new(int64(42))}, errors.New("cum-test-only_synthetic"), "暂时无法获取性能数据"},
		{&quotaclient.Performance{}, nil, "输出 — Token，速度 — TPS，生成耗时 —，首字延迟 —"},
		{&quotaclient.Performance{OutputTokens: new(int64(0)), GenerationMS: new(int64(0)), TTFTMS: new(int64(0))}, nil,
			"输出 0 Token，速度 — TPS，生成耗时 0 ms，首字延迟 0 ms"},
		{&quotaclient.Performance{OutputTokens: new(int64(1280)), GenerationMS: new(int64(12500)), TTFTMS: new(int64(680))}, nil,
			"输出 1,280 Token，速度 102.4 TPS，生成耗时 12.5 s，首字延迟 680 ms"},
		{&quotaclient.Performance{OutputTokens: new(int64(1280)), GenerationMS: new(int64(1001))}, nil,
			"输出 1,280 Token，速度 1278.7 TPS，生成耗时 1.001 s，首字延迟 —"},
		{&quotaclient.Performance{OutputTokens: new(int64(90)), TTFTMS: new(int64(1000))}, nil,
			"输出 90 Token，速度 — TPS，生成耗时 —，首字延迟 1 s"},
		{&quotaclient.Performance{GenerationMS: new(int64(math.MaxInt64))}, nil,
			"输出 — Token，速度 — TPS，生成耗时 9223372036854775.807 s，首字延迟 —"},
	} {
		got := newPerformanceReading(tc.p, tc.err).description()
		if got != "此 Key 最近一次请求，"+tc.want+"。" || strings.Contains(got, "cum-") {
			t.Errorf("性能读数不正确 %q", got)
		}
	}
}
