package codexstats

import (
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func usageRecord(at time.Time, id string) string {
	return fmt.Sprintf(`{"timestamp":%q,"type":"token_usage_record","payload":{"response_id":%q,"usage":{"input_tokens":100,"cached_input_tokens":50}}}`, at.Format(time.RFC3339Nano), id) + "\n"
}

func TestSessionHistoryAcrossTurnsAndRestart(t *testing.T) {
	r := fakeHome(t)
	first := testNow.Add(-time.Second)
	file := put(t, r, "2026/12/13/rollout-a.jsonl", currentHeader+
		measured(first, 40, 1000)+token(first, 1000, 120, 100, 50)+
		lifecycle(testNow, "task_complete", "one")+lifecycle(testNow, "task_started", "two"), testNow)
	s := onlyTask(t, r, testNow)
	if s.HasTPS || s.HasCache || s.HasContext || len(s.History) > 0 || len(s.SpeedHistory) != 1 || len(s.CacheHistory) != 1 {
		t.Fatal("详情应可回看上一轮，当前轮摘要应无读数")
	}
	next := testNow.Add(time.Second)
	appendData(t, file, measured(next, 80, 1000)+token(next, 1000, 320, 300, 0))
	s = onlyTask(t, r, next)
	if len(s.SpeedHistory) != 2 || len(s.CacheHistory) != 2 || len(s.History) != 1 || s.TPS != 80 || s.Input != 300 || s.Cached != 0 {
		t.Fatal("跨轮信息和本轮摘要必须独立，真实 0% 应保留")
	}
	avg, peak, low := s.SpeedStats()
	if avg != 60 || peak != 80 || low != 40 || s.CacheHitRate() != .125 || !s.SpeedHistory[0].At.Equal(testNow) || !s.CacheHistory[1].At.Equal(next) {
		t.Fatal("速度应取样本均值，缓存应按输入量加权")
	}
	recent := s
	recent.SpeedHistory = recent.SpeedHistory[1:]
	recent.CacheHistory = recent.CacheHistory[1:]
	if a, b, c := recent.SpeedStats(); a != 80 || b != 80 || c != 80 || recent.CacheHitRate() != 0 {
		t.Fatal("选定区间的统计不得使用区间外样本")
	}
	if cold := onlyTask(t, New(), next); !reflect.DeepEqual(cold.SpeedHistory, s.SpeedHistory) || !reflect.DeepEqual(cold.CacheHistory, s.CacheHistory) {
		t.Fatal("重开客户端应能从本机会话记录恢复历史")
	}
	before := s.Breakdown
	appendData(t, file, lifecycle(next, "task_complete", "two")+token(next.Add(time.Second), 1000, 999, 900, 888)+measured(next.Add(time.Second), 45, 1000))
	if tasks, _ := r.readActive(next.Add(time.Second)); len(tasks) != 0 {
		t.Fatal("尾随事件不能复活任务")
	}
	got, ok := r.LastFinished()
	if !ok || !reflect.DeepEqual(got.SpeedHistory, s.SpeedHistory) || !reflect.DeepEqual(got.CacheHistory, s.CacheHistory) || got.Breakdown != before {
		t.Fatal("最近完成应保留本轮收尾时的详情")
	}
}

func TestCacheHistoryDistinctRequestsAndReplays(t *testing.T) {
	r := fakeHome(t)
	tick := func(n int) time.Time { return testNow.Add(time.Duration(n) * time.Second) }
	sample := func(n int) string { return token(tick(n), 1000, 120, 100, 50) }
	line := func(n int) string { return strings.Replace(sample(n), `"info":`, `"rate_limits":{},"info":`, 1) }
	log := currentHeader + usageRecord(tick(1), "a") + sample(1) + line(2) +
		usageRecord(tick(3), "a") + sample(3) + usageRecord(tick(4), "b") + sample(4) +
		strings.Replace(sample(5), "999999", "1000119", 1) +
		strings.ReplaceAll(sample(6), `"total_token_usage":{"total_tokens":999999},`, "") +
		strings.ReplaceAll(sample(7), `"total_token_usage":{"total_tokens":999999},`, "") +
		token(tick(8), 1000, 120, 100, 101)
	put(t, r, "2026/12/13/rollout-a.jsonl", log, testNow)
	s := onlyTask(t, r, tick(8))
	if len(s.CacheHistory) != 5 {
		t.Fatalf("重复回放应合并，同计数新请求应保留，实际 %d", len(s.CacheHistory))
	}
	for i, n := range []int{1, 4, 5, 6, 7} {
		if !s.CacheHistory[i].At.Equal(tick(n)) {
			t.Fatal("请求指纹、累计计数和限流去重顺序不符")
		}
	}
	if s.HasCache || s.CacheHitRate() != .5 {
		t.Fatal("无效最新数据不应作为有效测量")
	}
}

func TestHistoryBoundIsolationAndIncrementalRead(t *testing.T) {
	r := fakeHome(t)
	const name = "2026/12/13/rollout-a.jsonl"
	var data strings.Builder
	data.WriteString(currentHeader)
	for i := 1; i <= maxSamples+3; i++ {
		at := testNow.Add(time.Duration(i) * time.Second)
		data.WriteString(token(at, 1000, int64(100+i), 100, int64(i)))
		data.WriteString(measured(at, int64(i), 1000))
		data.WriteString(lifecycle(at, "task_complete", "one"))
		data.WriteString(lifecycle(at, "task_started", "one"))
	}
	now := testNow.Add(time.Duration(maxSamples+4) * time.Second)
	file := put(t, r, name, data.String(), testNow)
	s := onlyTask(t, r, now)
	if len(s.SpeedHistory) != maxSamples || len(s.CacheHistory) != maxSamples || s.SpeedHistory[0].TPS != 4 || s.CacheHistory[0].Cached != 4 {
		t.Fatal("各保留最近 60 个有效样本")
	}
	h := r.files[name].details
	s.CacheHistory[1].Cached = 999
	s.SpeedHistory[1].TPS = 999
	if again := onlyTask(t, r, now); r.files[name].details != h || again.CacheHistory[1].Cached != 5 || again.SpeedHistory[1].TPS != 5 {
		t.Fatal("界面不能改动历史缓存，未改变文件应复用读取状态")
	}
	appendData(t, file, message(now, 0, 1000))
	onlyTask(t, r, now)
	line := official(now, 72)
	offset := h.offset
	appendData(t, file, line[:len(line)-1])
	onlyTask(t, r, now)
	if h.offset != offset {
		t.Fatal("未完成行不能推进详情游标")
	}
	appendData(t, file, "\n")
	if again := onlyTask(t, r, now); r.files[name].details != h || again.SpeedHistory[maxSamples-1].TPS != 72 || again.SpeedHistory[0].TPS != 5 || s.SpeedHistory[0].TPS != 4 {
		t.Fatal("增量采样、历史截断或旧快照隔离失效")
	}
	put(t, r, name, currentHeader+measured(now, 30, 1000), now)
	if again := onlyTask(t, r, now); len(again.SpeedHistory) != 1 || len(again.CacheHistory) != 0 {
		t.Fatal("文件重写后必须清空旧历史")
	}
}

func TestHistoryReleasesIdleSessions(t *testing.T) {
	r := fakeHome(t)
	const name = "2026/12/13/rollout-a.jsonl"
	put(t, r, name, currentHeader+measured(testNow, 44, 1000)+lifecycle(testNow, "task_complete", "one"), testNow)
	b := put(t, r, "2026/12/13/rollout-b.jsonl", currentHeader+measured(testNow, 52, 1000), testNow)
	if active := onlyTask(t, r, testNow); len(active.SpeedHistory) != 1 || active.SpeedHistory[0].TPS != 52 {
		t.Fatal("活动会话不应与其他历史混合")
	}
	if s, ok := r.LastFinished(); !ok || len(s.SpeedHistory) != 1 || s.SpeedHistory[0].TPS != 44 {
		t.Fatal("仍有活动任务时也应可读最近完成")
	}
	if r.files[name].details == nil {
		t.Fatal("未缓存最近完成的详情")
	}
	end := testNow.Add(time.Second)
	appendData(t, b, lifecycle(end, "task_complete", "one"))
	r.readActive(end)
	if r.files[name].details != nil {
		t.Fatal("不再展示的详情应释放")
	}
}

func TestHistoryColdWindowStartsInsideTask(t *testing.T) {
	r := fakeHome(t)
	const name = "2026/12/13/rollout-a.jsonl"
	file := put(t, r, name, currentHeader+measured(testNow.Add(-time.Second), 50, 1000), testNow)
	// 保持单测进程内存有界，以稀疏文件模拟尾窗之前的大量无关内容。
	if err := os.Truncate(file, detailTail+1<<20); err != nil {
		t.Fatal(err)
	}
	appendData(t, file, "\n"+measured(testNow, 80, 1000)+token(testNow, 1000, 150, 120, 100))
	s := onlyTask(t, r, testNow)
	if len(s.SpeedHistory) != 1 || s.SpeedHistory[0].TPS != 55.25 || len(s.CacheHistory) != 1 || !s.Breakdown.Partial {
		t.Fatal("整轮计时应包含详情窗口前的模型输出，窗口内的上下文仍标明不完整")
	}
}

func TestHistoryColdWindowStartsAfterCompletion(t *testing.T) {
	r := fakeHome(t)
	file := put(t, r, "2026/12/13/rollout-a.jsonl", currentHeader+
		measured(testNow, 48, 1000)+token(testNow, 1000, 150, 120, 100)+
		lifecycle(testNow, "task_complete", "one"), testNow)
	if err := os.Truncate(file, detailTail+1<<20); err != nil {
		t.Fatal(err)
	}
	// 收尾之后的时间戳可能与最后一条请求相同，应按实际文件边界排除。
	appendData(t, file, "\n"+measured(testNow, 90, 1000)+token(testNow, 1000, 200, 170, 140))
	if tasks, _ := r.readActive(testNow); len(tasks) != 0 {
		t.Fatal("尾窗中没有结束事件也不能误报运行中")
	}
	s, ok := r.LastFinished()
	if !ok || len(s.SpeedHistory) != 1 || s.SpeedHistory[0].TPS != 48 ||
		len(s.CacheHistory) != 1 || s.CacheHistory[0].Cached != 100 {
		t.Fatal("收尾事件已在窗口之外，应保留可核实的末轮样本")
	}
}

func TestFinishedForConcurrentCompletions(t *testing.T) {
	r := fakeHome(t)
	const name = "2026/12/13/rollout-a.jsonl"
	a := put(t, r, name, currentHeader+measured(testNow, 45, 1000), testNow)
	b := put(t, r, "2026/12/13/rollout-b.jsonl", currentHeader, testNow)
	c := put(t, r, "2026/12/13/rollout-c.jsonl", currentHeader, testNow)
	r.readActive(testNow)
	selected := r.files[name]
	h := selected.details
	if _, ok := r.FinishedFor(selected.ID, selected.StartedAt); ok {
		t.Fatal("运行中不能当作已完成")
	}
	end := testNow.Add(time.Second)
	later := end.Add(time.Second)
	appendData(t, a, measured(end, 93, 1000)+token(end, 1000, 200, 170, 150)+lifecycle(end, "task_complete", "one"))
	appendData(t, b, measured(later, 81, 1000)+lifecycle(later, "task_complete", "one"))
	appendData(t, c, lifecycle(later, "turn_aborted", "one"))
	if tasks, _ := r.readActive(later); len(tasks) != 0 {
		t.Fatal("均已终止")
	}
	got, ok := r.FinishedFor(selected.ID, selected.StartedAt)
	if !ok || got.TPS != 69 || got.Cached != 150 || len(got.SpeedHistory) != 1 || len(got.CacheHistory) != 1 || selected.details != h {
		t.Fatal("所选任务应保留游标并补齐完整收尾数据")
	}
	if recent, ok := r.LastFinished(); !ok || recent.TPS != 81 {
		t.Fatal("看板仍应显示另一任务的最新完成")
	}
	if _, ok := r.FinishedFor(selected.ID, selected.StartedAt.Add(time.Second)); ok {
		t.Fatal("同会话错误轮次不能匹配")
	}
	r.readActive(later)
	if _, ok := r.FinishedFor(selected.ID, selected.StartedAt); !ok || selected.details != h {
		t.Fatal("重复查看不应再次加载历史")
	}
	aborted := r.files["2026/12/13/rollout-c.jsonl"]
	if _, ok := r.FinishedFor(aborted.ID, aborted.StartedAt); ok {
		t.Fatal("中止不得作为正常完成")
	}
	r.readActive(later)
	if selected.details != nil {
		t.Fatal("切换详情后应释放旧任务的历史")
	}
	got, ok = r.FinishedFor(selected.ID, selected.StartedAt)
	if !ok || got.TPS != 69 || len(got.SpeedHistory) != 1 {
		t.Fatal("两个刷新间才打开的详情应能按需取回所选任务")
	}
}
