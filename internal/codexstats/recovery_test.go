package codexstats

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

const recoveryHeader = `{"type":"session_meta","payload":{"id":"parent","source":"vscode"}}` + "\n"

func TestDamagedToolRecordScope(t *testing.T) {
	for _, tc := range []struct {
		name, line string
		want       float64
	}{
		{"child", `{"timestamp":"invalid","type":"response_item","payload":{"thread_id":"child","type":"function_call"}}`, 100},
		{"root thread", `{"thread_id":"child","timestamp":"invalid","type":"response_item","payload":{"type":"custom_tool_call"}}`, 100},
		{"stale turn", `{"timestamp":"invalid","type":"response_item","payload":{"turn_id":"older","type":"local_shell_call"}}`, 100},
		{"nested type", `{"timestamp":"invalid","type":"response_item","payload":{"type":"message","content":[{"type":"function_call"}]}}`, 100},
		{"current", `{"timestamp":"invalid","type":"response_item","payload":{"type":"function_call","turn_id":"one"}}`, 0},
		{"nested scope", `{"timestamp":"invalid","type":"response_item","payload":{"type":"function_call","arguments":{"thread_id":"child","turn_id":"older"}}}`, 0},
		{"quoted scope", `{"timestamp":"invalid","type":"response_item","payload":{"type":"function_call","arguments":"{\"thread_id\":\"child\"}"}}`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if !json.Valid([]byte(tc.line)) {
				t.Fatal("测试输入应仅损坏时间戳，JSON 结构须完整")
			}
			h := &historyTracker{threadHash: sha256.Sum256([]byte("parent"))}
			log := currentHeader + measured(testNow, 100, 1000) + tc.line + "\n" + lifecycle(testNow, "task_complete", "one")
			for line := range strings.Lines(log) {
				h.observe([]byte(line), testNow)
			}
			if h.tps.sample.TPS != tc.want {
				t.Fatalf("损坏记录的归属判断错误，实际 %.1f，期望 %.1f", h.tps.sample.TPS, tc.want)
			}
		})
	}
}

func TestOversizedForeignRecords(t *testing.T) {
	r := fakeHome(t)
	at := testNow.Add(-3 * time.Second)
	file := put(t, r, "2026/12/13/rollout-large-scope.jsonl", recoveryHeader+
		lifecycle(at.Add(-time.Second), "task_started", "one")+timedItem("Reasoning", at, 1000), testNow)
	onlyTask(t, r, testNow)
	// 归属字段在大字符串之后，正文内包含转义引号、括号和伪造的会话字段。
	large := strings.Repeat("x", maxTail+10) + `\"thread_id\":\"parent\"}]}`
	foreign := `{"type":"response_item","payload":{"type":"function_call_output","output":"` + large + `"},"thread_id":"other"}` + "\n"
	stale := `{"type":"response_item","payload":{"type":"function_call","arguments":"` + large + `","turn_id":"old"}}` + "\n"
	if !json.Valid([]byte(foreign)) || !json.Valid([]byte(stale)) {
		t.Fatal("超长行测试必须使用完整的 JSON")
	}
	appendData(t, file, foreign+responseEvent("function_call", testNow)+official(testNow, 400)+stale+
		lifecycle(testNow, "task_complete", "one"))
	for _, reader := range []*Reader{r, New()} {
		reader.readActive(testNow)
		if s, ok := reader.LastFinished(); !ok || s.TPS != 100 || len(s.SpeedHistory) != 1 {
			t.Fatal("其他线程的工具结果不能清除计时锚点，旧轮的调用不能污染本轮")
		}
	}
}

func TestTruncatedCarrierBaseline(t *testing.T) {
	for _, carrier := range []string{"structured", "legacy"} {
		t.Run(carrier, func(t *testing.T) {
			r := fakeHome(t)
			const name = "2026/12/13/rollout-long-carrier.jsonl"
			tick := func(n int) time.Time { return testNow.Add(time.Duration(n) * time.Second) }
			usage := func(out int, id, pad string) string {
				if carrier == "structured" {
					return fmt.Sprintf(`{"type":"token_usage_record","payload":{"padding":"%s","thread_id":%q,"thread_token_usage":{"output_tokens":%d}}}`, pad, id, out) + "\n"
				}
				return fmt.Sprintf(`{"type":"event_msg","payload":{"type":"token_count","padding":"%s","thread_id":%q,"info":{"total_token_usage":{"output_tokens":%d}}}}`, pad, id, out) + "\n"
			}
			file := put(t, r, name, recoveryHeader+lifecycle(tick(-10), "task_started", "A")+
				usage(10000, "parent", strings.Repeat("x", maxLine+19))+lifecycle(tick(-8), "task_complete", "A"), testNow)
			r.readActive(testNow)
			gap := func(size int64) {
				t.Helper()
				info, err := os.Stat(file)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Truncate(file, info.Size()+size); err != nil {
					t.Fatal(err)
				}
				appendData(t, file, "\n")
			}
			gap(5 << 20)
			appendData(t, file, usage(10, "child", "")+lifecycle(tick(-4), "task_started", "B")+
				timedItem("Reasoning", tick(-3), 1000)+usage(10100, "parent", ""))
			if s := onlyTask(t, r, testNow); s.TPS != 100 {
				t.Fatalf("首个增量应为 100，实际 %.3f", s.TPS)
			}
			gap(detailTail + 1<<20)
			appendData(t, file, timedItem("AgentMessage", testNow, 1000)+usage(10200, "parent", "")+
				lifecycle(testNow, "task_complete", "B"))
			for _, reader := range []*Reader{r, New()} {
				reader.readActive(testNow)
				s, ok := reader.LastFinished()
				if !ok || s.TPS != 100 || len(s.History) != 2 || len(s.SpeedHistory) != 1 || s.SpeedHistory[0].TPS != 100 {
					t.Fatalf("冷热重放均应为 (10200 - 10000) / 2，实际 %+v", s)
				}
			}
		})
	}
}

func TestDuplicateStartedAcrossDetailWindow(t *testing.T) {
	r := fakeHome(t)
	start := testNow.Add(-10 * time.Second)
	file := put(t, r, "2026/12/13/rollout-duplicate-long.jsonl", recoveryHeader+
		lifecycle(start, "task_started", "B")+measured(start.Add(time.Second), 100, 1000), testNow)
	onlyTask(t, r, testNow)
	if err := os.Truncate(file, detailTail+1<<20); err != nil {
		t.Fatal(err)
	}
	appendData(t, file, "\n"+lifecycle(testNow.Add(-3*time.Second), "task_complete", "older")+
		lifecycle(testNow.Add(-2*time.Second), "task_started", "B")+measured(testNow, 300, 1000))
	for _, reader := range []*Reader{r, New()} {
		s := onlyTask(t, reader, testNow)
		if !s.StartedAt.Equal(start) || s.TPS != 135 || len(s.History) != 2 {
			t.Fatalf("其他轮次的迟到终点不能遮住详情窗口前的真实起点，实际 %+v", s)
		}
	}
}

func TestDuplicateStartedAndReusedTurn(t *testing.T) {
	r := fakeHome(t)
	start := testNow.Add(-10 * time.Second)
	file := put(t, r, "2026/12/13/rollout-duplicate.jsonl", recoveryHeader+
		lifecycle(start, "task_started", "B")+measured(start.Add(time.Second), 100, 1000), testNow)
	onlyTask(t, r, testNow)
	appendData(t, file, lifecycle(testNow.Add(-3*time.Second), "task_complete", "older")+
		lifecycle(testNow.Add(-2*time.Second), "task_started", "B")+measured(testNow, 300, 1000))
	for _, reader := range []*Reader{r, New()} {
		s := onlyTask(t, reader, testNow)
		if !s.StartedAt.Equal(start) || s.TPS != 135 || len(s.History) != 2 {
			t.Fatalf("同 ID 的重复 started 不能清空前半轮，实际 %+v", s)
		}
	}
	appendData(t, file, lifecycle(testNow, "task_complete", "B")+lifecycle(testNow, "task_started", "B")+measured(testNow, 70, 1000))
	for _, reader := range []*Reader{r, New()} {
		s := onlyTask(t, reader, testNow)
		if !s.StartedAt.Equal(testNow) || s.TPS != 70 || len(s.SpeedHistory) != 2 || s.SpeedHistory[0].TPS != 200 {
			t.Fatalf("已完成后合法复用相同 ID 必须重新起算，实际 %+v", s)
		}
	}
}
