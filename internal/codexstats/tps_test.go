package codexstats

import (
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"
)

func timedItem(kind string, end time.Time, ms int64) string {
	return strings.Replace(message(end, 0, ms), "AgentMessage", kind, 1)
}

func responseEvent(kind string, at time.Time) string {
	return fmt.Sprintf(`{"type":"response_item","timestamp":%q,"payload":{"type":%q}}`, at.Format(time.RFC3339Nano), kind) + "\n"
}

func replay(data string) *historyTracker {
	h := &historyTracker{}
	for line := range strings.Lines(data) {
		h.observe([]byte(line), testNow)
	}
	return h
}

// 对应 CodexStatusbar v6 RunTpsAccuracyRegressions 的双载体、fork 基线和去重用例。
func TestV6OfficialOutput(t *testing.T) {
	const request = `{"input_tokens":100,"cached_input_tokens":60,"output_tokens":75,"total_tokens":175}`
	const thread = `{"input_tokens":500,"output_tokens":1000,"total_tokens":1500}`
	const copied = `{"input_tokens":500,"output_tokens":1000,"reasoning_output_tokens":900,"total_tokens":1500}`
	record := func(fields string) string {
		return `{"type":"token_usage_record","payload":{` + fields + `}}` + "\n"
	}
	legacy := func(fields string) string {
		return `{"type":"event_msg","payload":{"type":"token_count","info":{` + fields + `}}}` + "\n"
	}
	total := func(n int) string {
		return legacy(fmt.Sprintf(`"total_token_usage":{"input_tokens":200,"output_tokens":%d}`, n))
	}
	structured := func(n int) string {
		return record(fmt.Sprintf(`"thread_token_usage":{"input_tokens":100,"output_tokens":%d}`, n))
	}
	response := record(`"response_id":"a","usage":` + request)
	duplicate := legacy(`"last_token_usage":` + request)
	newID := strings.Replace(response, `"a"`, `"b"`, 1)
	verified := record(`"thread_token_usage":` + thread + `,"turn_token_usage":{"output_tokens":40},"usage":` + request)
	for _, tc := range []struct {
		name, before, events string
		want                 int64
	}{
		{"verified turn wins", total(10), verified + total(810) + duplicate, 40},
		{"turn usage monotonic", "", verified + strings.Replace(verified, ":40", ":20", 1), 40},
		{"copied thread is not a turn", "", record(`"thread_token_usage":`+thread+`,"turn_token_usage":`+copied) + response, 75},
		{"unverifiable turn", "", record(`"turn_token_usage":{"output_tokens":222}`) + response, 75},
		{"fork carrier baselines", structured(1800) + total(800), structured(1900) + total(900), 100},
		{"legacy only", total(0), total(200), 200},
		{"first cumulative is baseline", "", structured(8000) + total(300), 0},
		{"counter rollback", total(8000), total(100), 0},
		{"duplicates across carriers", "", response + duplicate + newID + duplicate, 75},
		{"same output distinct request counts", "", response + strings.Replace(duplicate, ":60", ":50", 1), 150},
		{"cumulative covers equal responses", structured(10), response + newID + structured(160), 150},
		{"legacy response only", "", duplicate, 75},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := replay(tc.before + currentHeader + timedItem("Reasoning", testNow, 1000) + tc.events +
				lifecycle(testNow, "task_complete", "one"))
			if h.tps.output() != tc.want || h.tps.sample.TPS != float64(tc.want) || (len(h.speeds) == 1) != (tc.want > 0) {
				t.Fatalf("本轮输出 %d，速度 %.3f，期望 %d", h.tps.output(), h.tps.sample.TPS, tc.want)
			}
		})
	}
}

func TestV6IntervalsAndLimits(t *testing.T) {
	tick := func(n int) time.Time { return testNow.Add(time.Duration(n-20) * time.Second) }
	h := replay(currentHeader + timedItem("reasoning", tick(10), 6000) +
		timedItem("AgentMessage", tick(5), 5000) + timedItem("Reasoning", tick(5), 5000) +
		timedItem("agentmessage", tick(8), 2000) + timedItem("Reasoning", tick(11), 1000) +
		timedItem("FileChange", tick(18), 7000) + timedItem("McpToolCall", tick(19), 8000) +
		timedItem("AgentMessage", tick(20), 1000) + official(tick(20), 1200))
	if h.tps.elapsed != 12000 || h.tps.sample.TPS != 100 || len(h.tps.windows) != 2 {
		t.Fatalf("仅合并推理和模型回复的时间段，实际 %d ms，%.3f TPS", h.tps.elapsed, h.tps.sample.TPS)
	}
	for _, tc := range []struct {
		ms, out int64
		want    float64
	}{
		{0, 100, 0}, {-1, 100, 0}, {600001, 100, 0}, {600000, 600, 1},
		{1000, 0, 0}, {1000, -20, 0}, {1000, MaxTPS, MaxTPS}, {1000, MaxTPS + 1, 0},
	} {
		h := replay(currentHeader + measured(testNow, tc.out, tc.ms) + lifecycle(testNow, "task_complete", "one"))
		if h.tps.sample.TPS != tc.want {
			t.Errorf("%d tokens / %d ms = %.3f，期望 %.3f", tc.out, tc.ms, h.tps.sample.TPS, tc.want)
		}
	}
	if h := replay(measured(testNow, 100, 1000) + lifecycle(testNow, "task_complete", "one")); len(h.speeds) != 0 {
		t.Fatal("缺少有效起点不得结算")
	}
}

func TestV6LiveOrderAndFinalRatio(t *testing.T) {
	for _, usageFirst := range []bool{false, true} {
		t.Run(fmt.Sprintf("usageFirst=%t", usageFirst), func(t *testing.T) {
			r := fakeHome(t)
			tick := func(n int) time.Time { return testNow.Add(time.Duration(n) * time.Second) }
			file := put(t, r, "2026/12/13/rollout-live.jsonl", currentHeader+measured(tick(0), 100, 1000), testNow)
			check := func(at time.Time, want float64, held bool, points int) {
				t.Helper()
				s := onlyTask(t, r, at)
				if !s.HasTPS || s.TPSHeld != held || s.TPS != want || len(s.History) != points ||
					len(s.SpeedHistory) != 1 || s.SpeedHistory[0].TPS != want {
					t.Fatalf("平滑速度 %.4f，保持 %t，趋势 %v，跨轮历史 %v", s.TPS, s.TPSHeld, s.History, s.SpeedHistory)
				}
				if cold := onlyTask(t, New(), at); !reflect.DeepEqual(cold, s) {
					t.Fatal("冷启动与增量读取不一致")
				}
			}
			check(tick(0), 100, false, 1)
			first, second := timedItem("Reasoning", tick(3), 1000), official(tick(3), 300)
			if usageFirst {
				first, second = second, first
			}
			appendData(t, file, first)
			check(tick(3), 100, true, 1)
			appendData(t, file, second+second)
			// 当前整轮为 400 / 2 = 200 TPS，实时读数 100 * .65 + 200 * .35。
			check(tick(3), 135, false, 2)
			appendData(t, file, timedItem("CommandExecution", tick(8), 5000))
			check(tick(8), 135, true, 2)
			appendData(t, file, official(tick(9), 50))
			check(tick(9), 135, true, 2)
			appendData(t, file, lifecycle(tick(10), "task_complete", "one"))
			for _, reader := range []*Reader{r, New()} {
				reader.readActive(tick(10))
				s, ok := reader.LastFinished()
				if !ok || !s.IsFinished() || !s.HasTPS || s.TPSHeld || s.TPS != 225 || len(s.SpeedHistory) != 1 ||
					s.SpeedHistory[0].TPS != 225 || !s.SpeedAt.Equal(tick(10)) || s.History[len(s.History)-1] != 225 {
					t.Fatalf("收尾应重新结算为 450 / 2 = 225 TPS，实际 %+v", s)
				}
			}
		})
	}
}

func TestV6ToolArgumentsAndExecution(t *testing.T) {
	start := testNow.Add(-20 * time.Second)
	tick := func(n int) time.Time { return start.Add(time.Duration(n) * time.Second) }
	for _, kind := range []string{"function_call", "custom_tool_call", "local_shell_call"} {
		h := replay(currentHeader + timedItem("Reasoning", tick(1), 1000) +
			responseEvent(kind, tick(3)) + responseEvent(kind, tick(5)) + official(tick(5), 250) +
			timedItem("CommandExecution", tick(20), 15000) + lifecycle(tick(20), "task_complete", "one"))
		if h.tps.elapsed != 5000 || h.tps.sample.TPS != 50 || h.tps.held() {
			t.Fatalf("%s 应包含生成参数的 4 秒，排除工具执行的 15 秒", kind)
		}
	}
	for _, boundary := range []string{
		official(tick(1), 10),
		`{"type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"output_tokens":10}}}}` + "\n",
		responseEvent("function_call_output", tick(1)), responseEvent("custom_tool_call_output", tick(1)),
	} {
		h := replay(currentHeader + timedItem("Reasoning", tick(1), 1000) + boundary +
			responseEvent("custom_tool_call", tick(5)) + official(tick(5), 250) + lifecycle(tick(20), "task_complete", "one"))
		if h.tps.sample.TPS != 0 || len(h.speeds) != 0 || !h.tps.incomplete {
			t.Fatal("工具生成不能借用上一个响应的锚点")
		}
	}
}

func TestV6MissingToolTimeHeldThenUnavailable(t *testing.T) {
	r := fakeHome(t)
	file := put(t, r, "2026/12/13/rollout-tool.jsonl", currentHeader+measured(testNow, 100, 1000), testNow)
	onlyTask(t, r, testNow)
	at := testNow.Add(time.Second)
	appendData(t, file, responseEvent("function_call", at)+measured(at, 300, 1000))
	if s := onlyTask(t, r, at); s.TPS != 100 || !s.TPSHeld || len(s.SpeedHistory) != 1 {
		t.Fatal("缺少同响应计时后只能保持上次测量")
	}
	appendData(t, file, lifecycle(at, "task_complete", "one"))
	for _, reader := range []*Reader{r, New()} {
		reader.readActive(at)
		if s, ok := reader.LastFinished(); !ok || s.HasTPS || s.TPSHeld || len(s.History) != 0 || len(s.SpeedHistory) != 0 {
			t.Fatal("缺少工具计时的轮次不能留下临时速度或历史点")
		}
	}
	appendData(t, file, lifecycle(at, "task_started", "two")+measured(at, 80, 1000)+
		lifecycle(at, "turn_aborted", "two")+lifecycle(at, "task_started", "three")+measured(at, 30, 1000))
	if s := onlyTask(t, r, at); s.TPS != 30 || s.TPSHeld || len(s.SpeedHistory) != 1 {
		t.Fatal("新轮应清空旧平滑值，中断轮不得加入历史")
	}
}

func TestV6InvalidToolTimesAndCounters(t *testing.T) {
	start := testNow.Add(-20 * time.Minute)
	for _, call := range []string{
		responseEvent("function_call", start),
		responseEvent("function_call", start.Add(time.Millisecond*600001)),
		`{"type":"response_item","payload":{"type":"custom_tool_call"}}` + "\n",
		`{"type":"response_item","timestamp":"invalid","payload":{"type":"custom_tool_call"}}` + "\n",
		`{"type":"response_item","payload":{"type":"custom_tool_call","completed_at_ms":1797160801000}}` + "\n",
	} {
		h := replay(lifecycle(start.Add(-time.Second), "task_started", "one") +
			timedItem("Reasoning", start, 1000) + call + official(testNow, 100) + lifecycle(testNow, "task_complete", "one"))
		if !h.tps.incomplete || h.tps.sample.TPS != 0 {
			t.Fatal("缺少、非正或超过十分钟的工具参数时间不能用于结算")
		}
	}
	h := replay(currentHeader + measured(testNow, math.MaxInt64, 1000) + official(testNow, 1) + lifecycle(testNow, "task_complete", "one"))
	if h.tps.sample.TPS != 0 || h.tps.responses < 0 {
		t.Fatal("计数溢出不得生成读数")
	}
}

func TestV6ThreadAndReceiptIsolation(t *testing.T) {
	r := fakeHome(t)
	const header = `{"type":"session_meta","payload":{"id":"main","source":"vscode"}}` + "\n"
	const child = `"thread_id":"child",`
	thread := func(line string) string { return strings.Replace(line, "{", "{"+child, 1) }
	file := put(t, r, "2026/12/13/rollout-threads.jsonl", header+
		lifecycle(testNow.Add(-time.Minute), "task_started", "one")+
		thread(lifecycle(testNow, "task_started", "child-turn"))+
		thread(timedItem("Reasoning", testNow, 10000))+
		thread(responseEvent("function_call", testNow))+
		strings.Replace(official(testNow, 800), `"usage":`, child+`"usage":`, 1)+
		strings.Replace(token(testNow, 1000, 500, 450, 200), `"info":`, child+`"info":`, 1)+
		thread(lifecycle(testNow, "task_complete", "one"))+
		measured(testNow, 50, 1000), testNow)
	s := onlyTask(t, r, testNow)
	if s.TPS != 50 || s.HasCache || s.HasContext || s.ResponseHash != "" || len(s.SpeedHistory) != 1 {
		t.Fatal("不能混入子线程时间、用量或上下文，无回执时仍可本地测量")
	}
	appendData(t, file, lifecycle(testNow, "task_complete", "one")+lifecycle(testNow, "task_started", "two")+
		usageRecord(testNow, "synthetic-response"))
	if next := onlyTask(t, r, testNow); next.HasTPS || next.ResponseHash == "" || len(next.SpeedHistory) != 1 {
		t.Fatal("只有可匹配的回执信息时也不能伪造本轮速度")
	}
}

func TestV6LargeTurnAndDroppedModelRecord(t *testing.T) {
	r := fakeHome(t)
	const name = "2026/12/13/rollout-large-model.jsonl"
	file := put(t, r, name, currentHeader+measured(testNow, 50, 1000), testNow)
	onlyTask(t, r, testNow)
	large := strings.Repeat("x", maxTail+100)
	next := testNow.Add(time.Second)
	appendData(t, file, `{"type":"response_item","payload":{"type":"function_call_output","output":"`+large+`"}}`+"\n"+
		timedItem("Reasoning", next, 1000)+official(next, 150))
	for _, reader := range []*Reader{r, New()} {
		if s := onlyTask(t, reader, next); !s.HasTPS || s.TPSHeld || s.TPS != 67.5 || len(s.History) != 2 {
			t.Fatal("大于 4 MiB 的工具输出应保留前后完整模型区间")
		}
	}
	end := next.Add(time.Second)
	appendData(t, file, strings.Replace(timedItem("Reasoning", end, 1000), "ignored", large, 1)+
		official(end, 500)+lifecycle(end, "task_complete", "one"))
	for _, reader := range []*Reader{r, New()} {
		reader.readActive(end)
		if s, ok := reader.LastFinished(); !ok || s.HasTPS || len(s.SpeedHistory) != 0 {
			t.Fatal("模型计时本身因单行超限缺失时，不能用部分区间计算最终速度")
		}
	}
}
