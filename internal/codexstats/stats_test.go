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

func TestLatestUsageAndSpeed(t *testing.T) {
	s := session{}
	s.Status = running
	s.observe([]byte(`{"type":"turn_context","payload":{"model":"gpt-5.4"}}`), testNow)
	s.observe([]byte(token(testNow, 828400, 15127, 14967, 6016)), testNow)
	s.observe([]byte(message(testNow.Add(-time.Second), 695, 10232)), testNow)
	// 限流事件可能复用 token_count 类型，但没有实际的用量。
	s.observe([]byte(`{"type":"event_msg","payload":{"type":"token_count","info":null}}`), testNow)
	s.observe([]byte(token(testNow.Add(-time.Second), 1, 1, 1, 1)), testNow)
	if s.Model != "gpt-5.4" || !s.HasContext || s.ContextUsed != 15127 || s.ContextWindow != 828400 ||
		!s.HasCache || s.Cached != 6016 || s.Input != 14967 || !s.UsageAt.Equal(testNow) {
		t.Fatalf("上下文和缓存仅应取最近一次调用：%+v", s)
	}
	if !s.HasTPS || s.TPS < 67.92 || s.TPS > 67.93 || !s.SpeedAt.Equal(testNow.Add(-time.Second)) {
		t.Fatalf("可见消息独立计时：%+v", s)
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

func TestOnlyVisibleOutput(t *testing.T) {
	s := session{}
	s.Status = running
	valid := message(testNow, 100, 1000)
	for _, line := range []string{
		strings.Replace(valid, "AgentMessage", "Reasoning", 1),
		strings.Replace(valid, "event_msg", "response_item", 1),
		strings.Replace(valid, "item_completed", "item_started", 1),
		message(testNow, 100, 0), message(testNow, 100, -1),
		message(testNow, 0, 1000), message(testNow, 3001, 1000),
		message(testNow.Add(time.Hour), 100, 1000),
		`{"type":"event_msg","payload":{"type":"agent_message","text":"AgentMessage"}}`,
		`{"type":"event_msg","payload":{"type":"token_count","info":`,
	} {
		s.observe([]byte(line), testNow)
	}
	if s.HasTPS || len(s.History) != 0 {
		t.Fatalf("不应从推理、工具、异常时长或损坏的日志计算速度：%+v", s)
	}
	for n := 1; n <= maxHistory+4; n++ {
		s.observe([]byte(message(testNow.Add(time.Duration(n)*time.Second), int64(n), 1000)), testNow)
	}
	s.observe([]byte(message(s.SpeedAt, 24, 1000)), testNow)
	if len(s.History) != maxHistory || s.History[0] != 5 || s.TPS != 24 || s.History[maxHistory-1] != s.TPS {
		t.Fatalf("只保留最近 20 次，重复数据不入列：%v", s.History)
	}
	prev := s.copy()
	s.observe([]byte(message(s.SpeedAt.Add(time.Second), 25, 1000)), testNow)
	if prev.History[0] != 5 || s.History[0] != 6 {
		t.Fatal("历史切片不能与界面共享")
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
