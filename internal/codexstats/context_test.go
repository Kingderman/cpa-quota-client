package codexstats

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func captureContext(t *testing.T, c *contextTracker, at time.Time, used int64) ContextBreakdown {
	t.Helper()
	c.observe([]byte(token(at, 9000, used, used-1, 0)))
	got := c.breakdown(used, at)
	left := used
	for _, n := range []int64{got.MCP, got.Skills, got.Conversation, got.Tools, got.Instructions, got.Other} {
		if n < 0 || n > left {
			t.Fatalf("分类超过上下文总量：%+v", got)
		}
		left -= n
	}
	if left != 0 {
		t.Fatalf("分类与已用量不符：%+v", got)
	}
	return got
}

func TestContextByProvenanceAndSkillUpdates(t *testing.T) {
	var c contextTracker
	for _, line := range []string{
		`{"type":"session_meta","payload":{"base_instructions":{"text":"base"}}}`,
		`{"type":"world_state","payload":{"full":true,"state":{"skills":{"usage":{"tokens":40}},"host_skills":{"usage":{"tokens":30}},"cloud_skills":{"usage":{"tokens":10}},"tools":{"mcp__abc":"abc","exec":"abcd"},"top_level_tools":{"mcp__nohash":"1234567812345678123456781234567812345678"}}}}`,
		`{"type":"response_item","payload":{"type":"message","role":"developer","content":[{"text":"<skills_instructions>catalog</skills_instructions>"},{"text":"<tools>\n- mcp__abc\n- shell\n</tools>"}],"internal_chat_message_metadata_passthrough":{"content_item_metadata":[{"provenance":{"type":"skills"}},{"provenance":{"type":"tool"}}]}}}`,
		`{"type":"response_item","payload":{"type":"message","role":"user","content":[{"text":"abcd"},{"text":"abcde"},{"text":"abcdefghi"},{"text":"<skill>text</skill>"}],"internal_chat_message_metadata_passthrough":{"content_item_metadata":[{"provenance":{"type":"harness"}},{"provenance":{"type":"agents_md"}},{"provenance":{"type":"user"}},{"provenance":{"type":"user"}}]}}}`,
		`{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"text":"test"}]}}`,
		`{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"AgentMessage","content":[{"text":"test"}]}}}`,
		`{"type":"world_state","payload":{"full":false,"state":{"host_skills":{"usage":{"tokens":50}}}}}`,
	} {
		c.observe([]byte(line))
	}
	b := captureContext(t, &c, testNow, 500)
	if b.Skills != 60 || !b.SkillsReported || b.MCP != textUnits("- mcp__abc") || b.Tools != 6 ||
		b.Instructions != 4 || b.Conversation != 4+textUnits("<skill>text</skill>") || b.Other <= 0 {
		t.Fatalf("来源拆分、动态目录或重叠处理错误：%+v", b)
	}
	c.observe([]byte(`{"type":"response_item","payload":{"type":"message","role":"user","content":[{"text":"<skill>enabled</skill>"}]}}`))
	b = captureContext(t, &c, testNow.Add(time.Second), 600)
	if b.Skills != 60+textUnits("<skill>enabled</skill>") || b.SkillsReported {
		t.Fatalf("额外激活的技能正文需要估算：%+v", b)
	}
}

func TestContextToolTimingAndReplayedQuota(t *testing.T) {
	r := fakeHome(t)
	const modelCall = `{"type":"response_item","payload":{"type":"function_call","name":"run","namespace":"mcp__test","call_id":"c1","arguments":"{}"}}` + "\n"
	record := fmt.Sprintf(`{"timestamp":%q,"type":"token_usage_record","payload":{"usage":{"total_tokens":150}}}`, testNow.Format(time.RFC3339Nano)) + "\n"
	const result = `{"type":"response_item","payload":{"type":"function_call_output","call_id":"c1","output":[{"type":"input_text","text":"0123456789abcdef"},{"type":"input_image","image_url":"data:image/png;base64,xxxx"}]}}` + "\n"
	file := put(t, r, "2026/12/13/rollout-a.jsonl", currentHeader+modelCall+record+result+token(testNow, 5000, 150, 145, 80), testNow)
	n := textUnits("run") + textUnits("mcp__test") + textUnits("{}")
	first := onlyTask(t, r, testNow)
	if first.Breakdown.MCP != n || first.Breakdown.Other != 150-n {
		t.Fatalf("本次用量错误地包括了下一次工具结果：%+v", first.Breakdown)
	}
	again := testNow.Add(time.Second)
	appendData(t, file, token(again, 5000, 150, 145, 80))
	if b := onlyTask(t, r, again).Breakdown; b != first.Breakdown {
		t.Fatalf("重放通知变更了当前构成：%+v", b)
	}
	next := again.Add(time.Second)
	appendData(t, file, token(next, 5000, 175, 160, 120))
	for _, reader := range []*Reader{r, New()} {
		b := onlyTask(t, reader, next).Breakdown
		if b.MCP != n+4 || b.Other != 175-n-4 {
			t.Fatalf("新请求未包括配对结果：%+v", b)
		}
	}
}

func TestContextCompactionReplacesHistory(t *testing.T) {
	var c contextTracker
	c.observe([]byte(`{"type":"world_state","payload":{"full":true,"state":{"host_skills":{"usage":{"tokens":12}}}}}`))
	c.observe([]byte(`{"type":"response_item","payload":{"type":"message","role":"user","content":[{"text":"old conversation text"}]}}`))
	c.observe([]byte(`{"type":"compacted","payload":{"message":"summary","replacement_history":[{"type":"message","role":"user","content":[{"text":"中文"}]},{"type":"compaction","encrypted_content":"opaque"}]}}`))
	c.observe([]byte(`{"type":"event_msg","payload":{"type":"context_compacted"}}`))
	b := captureContext(t, &c, testNow, 100)
	if !b.Compacted || b.Conversation != 2 || b.Skills != 12 || b.Other != 86 {
		t.Fatalf("压缩后保留了旧内容或丢失替换消息：%+v", b)
	}
	c.skipped([]byte(`{"type":"compacted","payload":`))
	if b = captureContext(t, &c, testNow.Add(time.Second), 99); !b.Partial || !b.Compacted || b.Conversation != 0 {
		t.Fatalf("跳过超长压缩记录后不能保留过期对话：%+v", b)
	}
	c.reset(true)
	if b = captureContext(t, &c, testNow, 98); !b.Partial || b.Other != 98 {
		t.Fatalf("缺失数据应归入未归类：%+v", b)
	}
}

func TestContextToolsAndBoundedEstimates(t *testing.T) {
	var c contextTracker
	for _, line := range []string{
		`{"type":"response_item","payload":{"type":"custom_tool_call","name":"exec","input":"tools.mcp__demo__read({})","call_id":"m"}}`,
		`{"type":"response_item","payload":{"type":"custom_tool_call","name":"exec","input":"print('tools.mcp__text')","call_id":"b"}}`,
		`{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"McpToolCall","server":"ignored","result":"duplicate"}}}`,
		`{"type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"b","output":"abcd"}}`,
		`{"type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"m","output":"12345678"}}`,
		`{"type":"response_item","payload":{"type":"reasoning","encrypted_content":"not visible"}}`,
	} {
		c.observe([]byte(line))
	}
	b := captureContext(t, &c, testNow, 100)
	if b.MCP != 1+textUnits("tools.mcp__demo__read({})")+2 || b.Tools != 1+textUnits("print('tools.mcp__text')")+1 || b.Partial {
		t.Fatalf("工具结果没有按调用匹配：%+v", b)
	}
	c.observe([]byte(`{"type":"world_state","payload":{"full":true,"state":{"host_skills":{"usage":{"tokens":40}}}}}`))
	c.message("user", "user", "", strings.Repeat("a", 1024))
	b = captureContext(t, &c, testNow.Add(time.Second), 50)
	if !b.Partial || b.Skills != 40 || b.Conversation > 10 {
		t.Fatalf("过量估算不能侵占上报数字：%+v", b)
	}
	if missing := c.breakdown(999, testNow); missing.Other != 999 || !missing.Partial {
		t.Fatalf("不应将过期分项给新用量：%+v", missing)
	}
}
