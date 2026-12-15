package codexstats

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

var testNow = time.Date(2026, 12, 13, 11, 20, 0, 0, time.UTC)

func token(at time.Time, window, used, input, cached int64) string {
	return fmt.Sprintf(`{"timestamp":%q,"type":"event_msg","payload":{"type":"token_count","info":{"model_context_window":%d,"total_token_usage":{"total_tokens":999999},"last_token_usage":{"input_tokens":%d,"cached_input_tokens":%d,"total_tokens":%d}}}}`,
		at.Format(time.RFC3339Nano), window, input, cached, used) + "\n"
}

func message(at time.Time, tokens, ms int64) string {
	return fmt.Sprintf(`{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"AgentMessage","text":"ignored"},"started_at_ms":%d,"completed_at_ms":%d,"content_token_count":%d}}`,
		at.UnixMilli()-ms, at.UnixMilli(), tokens) + "\n"
}

func official(at time.Time, output int64) string {
	return fmt.Sprintf(`{"timestamp":%q,"type":"token_usage_record","payload":{"usage":{"output_tokens":%d}}}`,
		at.Format(time.RFC3339Nano), output) + "\n"
}

func measured(at time.Time, output, ms int64) string {
	return message(at, 7, ms) + official(at, output)
}

func TestLatestUsageAndSpeed(t *testing.T) {
	r := fakeHome(t)
	put(t, r, "2026/12/13/rollout-client.jsonl", currentHeader+
		`{"type":"turn_context","payload":{"model":"gpt-5.4"}}`+"\n"+
		token(testNow, 828400, 15127, 14967, 6016)+measured(testNow.Add(-time.Second), 695, 10232)+
		// 限流事件可能复用 token_count 类型，但没有实际的用量。
		`{"type":"event_msg","payload":{"type":"token_count","info":null}}`+"\n"+
		token(testNow.Add(-time.Second), 1, 1, 1, 1), testNow)
	s := onlyTask(t, r, testNow)
	if s.Model != "gpt-5.4" || !s.HasContext || s.ContextUsed != 15127 || s.ContextWindow != 828400 ||
		!s.HasCache || s.Cached != 6016 || s.Input != 14967 || !s.UsageAt.Equal(testNow) {
		t.Fatalf("上下文和缓存仅应取最近一次调用：%+v", s)
	}
	if !s.HasTPS || s.TPS < 67.92 || s.TPS > 67.93 || !s.SpeedAt.Equal(testNow.Add(-time.Second)) {
		t.Fatalf("正式输出量与模型时间独立于上下文：%+v", s)
	}
}

func TestMissingCountersAndZeroCache(t *testing.T) {
	s := session{}
	s.Status = running
	s.observe([]byte(token(testNow, 0, 125, 100, 0)), testNow)
	if s.HasContext || !s.HasCache || s.Cached != 0 {
		t.Fatal("缺少窗口上限，真实缓存命中率为零")
	}
	s.observe([]byte(`{"timestamp":"2026-12-13T11:20:00Z","type":"event_msg","payload":{"type":"task_started","model_context_window":1000}}`), testNow)
	s.observe([]byte(`{"timestamp":"2026-12-13T11:20:00Z","type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":100,"output_tokens":20,"reasoning_output_tokens":10}}}}`), testNow)
	if !s.HasContext || s.ContextUsed != 120 || s.ContextWindow != 1000 || s.HasCache {
		t.Fatalf("缺少总数时不重复累加推理，缺失缓存不得按零显示：%+v", s)
	}
	s.observe([]byte(`{"timestamp":"2026-12-13T11:20:00Z","type":"event_msg","payload":{"type":"task_started","model_context_window":2000}}`), testNow)
	if s.HasContext || s.ContextWindow != 2000 {
		t.Fatal("新窗口不能沿用旧窗口的上下文用量")
	}
	for _, line := range []string{token(testNow, 10, 1, 0, 0), token(testNow, 10, 10, 9, -1), token(testNow, 10, 10, 9, 11)} {
		s.observe([]byte(line), testNow)
		if s.HasCache {
			t.Fatal("拒绝不可能的缓存计数")
		}
	}
}

func TestContentCountsCannotMeasureOutput(t *testing.T) {
	r := fakeHome(t)
	valid := message(testNow, 100, 1000)
	items := []string{
		valid, strings.Replace(valid, "AgentMessage", "Reasoning", 1),
		strings.Replace(valid, "event_msg", "response_item", 1),
		strings.Replace(valid, "item_completed", "item_started", 1),
		message(testNow, 100, 0), message(testNow, 100, -1),
		message(testNow.Add(time.Hour), 100, 1000),
		`{"type":"event_msg","payload":{"type":"agent_message","text":"AgentMessage"}}` + "\n",
		`{"type":"event_msg","payload":{"type":"token_count","info":` + "\n",
	}
	put(t, r, "2026/12/13/rollout-client.jsonl", currentHeader+strings.Join(items, ""), testNow)
	if s := onlyTask(t, r, testNow); s.HasTPS || len(s.History) != 0 || len(s.SpeedHistory) != 0 {
		t.Fatal("没有正式输出用量，不得按可见消息、文本或损坏行估算速度")
	}
}

func TestTurnTrendIsBoundedAndIsolated(t *testing.T) {
	r := fakeHome(t)
	var log strings.Builder
	log.WriteString(currentHeader)
	for n := 1; n <= maxHistory+4; n++ {
		// 输出量递增使每次响应四元组不同，每次累计均速递增。
		log.WriteString(measured(testNow.Add(time.Duration(n)*time.Second), int64(n), 1000))
	}
	at := testNow.Add(time.Duration(maxHistory+4) * time.Second)
	file := put(t, r, "2026/12/13/rollout-client.jsonl", log.String()+measured(at, 24, 1000), at)
	s := onlyTask(t, r, at)
	if len(s.History) != maxHistory || s.History[0] <= 1 || s.History[maxHistory-1] != s.TPS ||
		len(s.SpeedHistory) != 1 || s.SpeedHistory[0].TPS != s.TPS {
		t.Fatalf("本轮保留最近 20 个平滑点，跨轮详情只留一个当前值：%v", s.History)
	}
	old := s.History[1]
	s.History[1] = -1
	appendData(t, file, measured(at.Add(time.Second), 25, 1000))
	if next := onlyTask(t, r, at.Add(time.Second)); next.History[0] != old || len(next.SpeedHistory) != 1 {
		t.Fatal("趋势切片不能与界面共享，实时点不得重复加入历史")
	}
}

func TestOnlyExplicitModelMetadata(t *testing.T) {
	s := session{}
	s.Status = running
	s.observe([]byte(`{"type":"token_usage_record","payload":{"model":"openai/gpt-5.4","usage":{"total_tokens":100}}}`), testNow)
	s.observe([]byte(`{"type":"response_item","payload":{"type":"message","model":"other","text":"token_count"}}`), testNow)
	if s.Model != "openai/gpt-5.4" || s.HasContext {
		t.Fatalf("只取模型元数据，不能从消息或重复计数推断上下文：%+v", s)
	}
	if displayModel("渠道/task-fast") != "渠道/task-fast" {
		t.Fatal("合法渠道名或模型名被误删")
	}
	for _, name := range []string{"a\nb", "C:\\dir", "/dir", "C:/dir", "cum-example-invalid", "provider/sk-example", strings.Repeat("a", 97)} {
		if displayModel(name) != "" {
			t.Fatal("不应显示异常的模型名")
		}
	}
}
