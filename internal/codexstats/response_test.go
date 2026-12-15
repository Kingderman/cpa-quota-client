package codexstats

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestFastStatusResponseIsolation(t *testing.T) {
	r := fakeHome(t)
	const thread = "12345678-1234-1234-1234-1234ABCDEF01"
	const head = `{"type":"session_meta","payload":{"id":"` + thread + `","source":"vscode"}}` + "\n"
	at := func(seconds int) time.Time { return testNow.Add(time.Duration(seconds) * time.Second) }
	record := func(n int, turn, id string) string {
		return fmt.Sprintf(`{"timestamp":%q,"type":"token_usage_record","payload":{"turn_id":%q,"thread_id":%q,"response_id":%q,"usage":{"output_tokens":10}}}`+"\n", at(n).Format(time.RFC3339Nano), turn, thread, id)
	}
	check := func(s Session, id string, n int) {
		t.Helper()
		if id == "" {
			if s.ResponseHash != "" || !s.ResponseAt.IsZero() {
				t.Fatal("新请求或缺少响应 ID 时仍沿用旧回执")
			}
			return
		}
		hash := fmt.Sprintf("%x", sha256.Sum256([]byte(id)))
		if s.ResponseHash != hash || !s.ResponseAt.Equal(at(n)) {
			t.Fatal("响应摘要或时间不匹配")
		}
		raw, err := json.Marshal(s)
		if err != nil || strings.Contains(string(raw), id) || strings.Contains(string(raw), hash) {
			t.Fatal("不应序列化响应明文或摘要")
		}
	}
	file := put(t, r, "2026/12/13/rollout-abc.jsonl", head+lifecycle(at(-5), "task_started", "t")+
		message(at(-1), 60, 1000)+record(0, "t", "resp_synthetic_一")+token(at(1), 200, 120, 100, 50), at(1))
	check(onlyTask(t, r, at(1)), "resp_synthetic_一", 0)
	// 限流通知、重复回放、迟到的上一轮不能使本次响应续期。
	appendData(t, file, token(at(2), 200, 120, 100, 50)+record(2, "other", "resp_test_2")+record(2, "t", "resp_synthetic_一"))
	check(onlyTask(t, r, at(2)), "resp_synthetic_一", 0)
	appendData(t, file, message(at(3), 50, 1000))
	check(onlyTask(t, r, at(3)), "", 0)
	appendData(t, file, record(4, "t", "resp_test_2")+record(5, "t", ""))
	check(onlyTask(t, r, at(5)), "", 0)
	appendData(t, file, record(6, "t", "resp_test_3")+strings.Replace(record(7, "t", "resp_wrong"), thread, "another-thread", 1))
	check(onlyTask(t, r, at(7)), "", 0)
	appendData(t, file, record(8, "t", "resp_test_4")+token(at(8), 200, 140, 125, 50)+token(at(9), 200, 145, 130, 60))
	check(onlyTask(t, r, at(9)), "", 0)
	appendData(t, file, record(10, "t", "resp_test_5")+lifecycle(at(11), "task_complete", "t"))
	for _, reader := range []*Reader{r, New()} {
		reader.readActive(at(11))
		s, ok := reader.LastFinished()
		if !ok {
			t.Fatal("未保留正常完成状态")
		}
		check(s, "resp_test_5", 10)
	}
	appendData(t, file, lifecycle(at(12), "task_started", "next"))
	check(onlyTask(t, r, at(12)), "", 0)
	appendData(t, file, record(13, "next", "resp_test_6")+lifecycle(at(14), "turn_aborted", "next"))
	if items, _ := r.readActive(at(14)); len(items) != 0 {
		t.Fatal("已中断会话不能保持激活")
	}
}

func TestFastStatusInvalidAndMissingID(t *testing.T) {
	var s session
	s.observe([]byte(lifecycle(testNow, "task_started", "current")), testNow)
	for _, id := range []string{"", strings.Repeat("a", 513), " leading", "line\nbreak", "trailing "} {
		s.observe([]byte(usageRecord(testNow, "valid_id")), testNow)
		if s.ResponseHash == "" {
			t.Fatal("基准 ID 未记录")
		}
		s.observe([]byte(usageRecord(testNow, id)), testNow)
		if s.ResponseHash != "" {
			t.Fatal("异常 ID 不应保留确认")
		}
	}
	for _, line := range []string{
		`{"type":"token_usage_record","payload":{"response_id":"unsigned"}}`,
		`{"type":"token_usage_record","payload":{"response_id":123}}`,
		`{"type":"token_usage_record","payload":{"service_tier":"priority"}}`,
		`{"type":"event_msg","payload":{"type":"error"}}`,
		`{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"Reasoning"}}}`,
	} {
		s.observe([]byte(usageRecord(testNow, "valid_id")), testNow)
		s.observe([]byte(line), testNow)
		if s.ResponseHash != "" {
			t.Fatal("无效用量、错误或下一响应未撤销确认")
		}
	}
}

func TestFastStatusTurnHash(t *testing.T) {
	const thread = "12345678-1234-1234-1234ABCDEF01"
	const validThread = "12345678-1234-1234-1234-abcdef123456"
	const turn = "87654321-ABCD-1234-1234-FEDCBA654321"
	const head = `{"type":"session_meta","payload":{"id":%q,"source":"vscode"}}` + "\n"
	want := fmt.Sprintf("%x", sha256.Sum256([]byte(validThread+"\n"+strings.ToLower(turn))))
	begin := func(threadID, turnID string) *session {
		t.Helper()
		s := mainSession([]byte(fmt.Sprintf(head, threadID)), "rollout-test.jsonl")
		s.observe([]byte(lifecycle(testNow, "task_started", turnID)), testNow)
		return s
	}
	s := begin(strings.ToUpper(validThread), turn)
	if s.FastTurnHash != want {
		t.Fatal("匹配摘要应使用完整的小写会话和轮次 UUID")
	}
	raw, err := json.Marshal(s.Session)
	if err != nil || strings.Contains(string(raw), want) || strings.Contains(string(raw), validThread) ||
		strings.Contains(string(raw), turn) {
		t.Fatal("进行中匹配摘要及原始 ID 不能序列化")
	}
	for _, tc := range [][2]string{{thread, turn}, {"", turn}, {validThread, "not-uuid"}, {validThread, ""}} {
		if other := begin(tc[0], tc[1]); other.FastTurnHash != "" {
			t.Fatal("会话和轮次都必须具有合法 UUID")
		}
	}
	for _, end := range []string{"task_complete", "turn_aborted"} {
		s = begin(validThread, turn)
		s.observe([]byte(lifecycle(testNow, end, turn)), testNow)
		if s.FastTurnHash != "" {
			t.Fatal("结束或中断后不能保留进行中摘要")
		}
	}
}
