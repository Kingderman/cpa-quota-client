package codexstats

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func TestNewTurnClearsSamplesAndIgnoresLateEvents(t *testing.T) {
	r := fakeHome(t)
	const first = `{"type":"session_meta","payload":{"id":"12345678-1234-1234-1234-1234ABCDEF01","cwd":"C:\\folder\\Project 1","source":"vscode"}}` + "\n"
	const ctx = `{"type":"turn_context","payload":{"model":"gpt-5.4","cwd":"D:\\changed\\项目二","turn_id":"a"}}` + "\n"
	file := put(t, r, "2026/12/13/rollout-one.jsonl", first+lifecycle(testNow, "task_started", "a")+
		ctx+measured(testNow, 37, 1000)+token(testNow, 300, 200, 100, 60), testNow)
	a := onlyTask(t, r, testNow)
	if a.ID != "abcdef01" || a.Project != "项目二" || a.TPS != 37 || a.Cached != 60 || a.Model != "gpt-5.4" {
		t.Fatalf("未按当前任务读取：%+v", a)
	}
	bAt := testNow.Add(time.Second)
	late := strings.Replace(message(bAt, 52, 1000), `"type":"item_completed"`, `"type":"item_completed","turn_id":"a"`, 1)
	appendData(t, file, lifecycle(testNow, "task_complete", "a")+lifecycle(bAt, "task_started", "b")+
		late+lifecycle(bAt, "turn_aborted", "a"))
	b := onlyTask(t, r, bAt)
	if b.ID != a.ID || b.StartedAt.Equal(a.StartedAt) || b.Project != "Project 1" || b.HasContext ||
		b.HasTPS || b.HasCache || len(b.History) != 0 || b.Model != "" {
		t.Fatalf("第二轮不能继承旧指标：%+v", b)
	}
	if cold := onlyTask(t, New(), bAt); cold.StartedAt != b.StartedAt || cold.HasTPS || cold.Project != b.Project {
		t.Fatalf("冷启动和增量读取不一致：%+v", cold)
	}
	appendData(t, file, lifecycle(bAt, "turn_aborted", "b")+measured(bAt, 42, 1000)+token(bAt, 800, 400, 380, 340))
	if rows, status := r.readActive(bAt); len(rows) != 0 || status != idle {
		t.Fatalf("终局后尾随的普通事件不应复活任务：%+v", rows)
	}
	if _, ok := r.LastFinished(); ok {
		t.Fatal("中断任务不作为最近完成")
	}
}

func TestTimeoutAndRevival(t *testing.T) {
	r := fakeHome(t)
	old := testNow.Add(-10 * time.Hour)
	file := put(t, r, "2026/12/13/rollout-one.jsonl", mainHeader+lifecycle(old, "task_started", "t")+
		lifecycle(testNow, "exec_command_begin", "t"), old)
	s := onlyTask(t, r, testNow.Add(idleTimeout-time.Second))
	if s.HasTPS || !s.StartedAt.Equal(old) || !s.UpdatedAt.Equal(testNow) {
		t.Fatal("工具事件可续期，不伪造速度")
	}
	if tasks, _ := r.readActive(testNow.Add(idleTimeout)); len(tasks) != 0 {
		t.Fatal("超时无事件的异常退出应隐藏")
	}
	at := testNow.Add(idleTimeout + time.Second)
	appendData(t, file, token(at, 1000, 300, 240, 200))
	if s := onlyTask(t, r, at); s.Cached != 200 {
		t.Fatal("新事件可恢复超时任务")
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if rows, status := r.readActive(at); len(rows) != 0 || status != missing {
		t.Fatal("移除会话文件应移除读数")
	}
}

func TestLastFinishedEligibilityAndExpiry(t *testing.T) {
	r := fakeHome(t)
	at := testNow.Add(-time.Hour)
	complete := func(t0 time.Time, speed int64) string {
		return mainHeader + lifecycle(t0.Add(-time.Minute), "task_started", "a") + measured(t0, speed, 1000) +
			lifecycle(t0, "task_complete", "a")
	}
	// 更早完成的文件 mtime 更新，未完整的孤儿事件、错误与中断均不能顶替正常完成任务。
	put(t, r, "2026/12/11/rollout-older.jsonl", complete(at.Add(-time.Hour), 50), testNow)
	put(t, r, "2026/12/13/rollout-ok.jsonl", complete(at, 63), at)
	put(t, r, "2026/12/13/rollout-err.jsonl", strings.Replace(complete(testNow, 71),
		`"type":"task_complete"`, `"type":"task_complete","error":{"message":"private"}`, 1), testNow)
	put(t, r, "2026/12/13/rollout-stop.jsonl", strings.Replace(complete(testNow, 75), "task_complete", "turn_aborted", 1), testNow)
	put(t, r, "2026/12/13/rollout-orphan.jsonl", mainHeader+lifecycle(at.Add(time.Minute), "task_complete", "a"), testNow)
	if rows, status := r.readActive(testNow); len(rows) != 0 || status != idle {
		t.Fatal("无活动任务时保留完成快照")
	}
	s, ok := r.LastFinished()
	if !ok || s.Status != finished || s.TPS != 63 || !s.UpdatedAt.Equal(at) {
		t.Fatalf("应选实际最近完成的末轮：%+v", s)
	}
	r.readActive(at.Add(recentLimit - time.Second))
	if _, ok = r.LastFinished(); !ok {
		t.Fatal("未满 24 小时仍应保留")
	}
	r.readActive(at.Add(recentLimit))
	if _, ok = r.LastFinished(); ok {
		t.Fatal("超出 24 小时不能继续回落")
	}
}

func TestShortTaskWithinPollAndPartialFinish(t *testing.T) {
	r := fakeHome(t)
	file := put(t, r, "2026/12/13/rollout-a.jsonl", mainHeader, testNow)
	r.readActive(testNow)
	end := lifecycle(testNow, "task_complete", "a")
	appendData(t, file, lifecycle(testNow.Add(-time.Second), "task_started", "a")+
		measured(testNow, 52, 1000)+end[:len(end)-1])
	onlyTask(t, r, testNow)
	appendData(t, file, "\n")
	r.readActive(testNow)
	if s, ok := r.LastFinished(); !ok || s.TPS != 52 {
		t.Fatalf("半行补齐后应完成：%+v", s)
	}
	appendData(t, file, lifecycle(testNow, "task_started", "b")+measured(testNow, 81, 1000)+
		lifecycle(testNow, "task_complete", "b"))
	if tasks, _ := r.readActive(testNow); len(tasks) != 0 {
		t.Fatal("短任务明明已完成")
	}
	if s, ok := r.LastFinished(); !ok || s.TPS != 81 || len(s.History) != 1 {
		t.Fatalf("轮询间短任务丢失：%+v", s)
	}
}

func TestLargeLogColdAndIncremental(t *testing.T) {
	r := fakeHome(t)
	file := put(t, r, "2026/12/13/rollout-a.jsonl", currentHeader+measured(testNow, 40, 1000), testNow)
	onlyTask(t, r, testNow)
	large := strings.Repeat("x", maxTail+100) + "\n"
	const model = `{"type":"turn_context","payload":{"model":"gpt-5.4","cwd":"D:\\work\\New","turn_id":"t"}}` + "\n"
	appendData(t, file, lifecycle(testNow, "task_complete", "one")+lifecycle(testNow, "task_started", "t")+
		model+large+token(testNow, 100, 80, 50, 30))
	for _, reader := range []*Reader{r, New()} {
		s := onlyTask(t, reader, testNow)
		if s.Model != "gpt-5.4" || s.Project != "New" || s.HasTPS || s.Cached != 30 {
			t.Fatalf("长任务的模型和任务边界应与尾部指标匹配：%+v", s)
		}
	}
	appendData(t, file, measured(testNow, 63, 1000)+lifecycle(testNow, "task_complete", "t")+large)
	for _, reader := range []*Reader{r, New()} {
		if rows, _ := reader.readActive(testNow); len(rows) != 0 {
			t.Fatal("长尾部不能遮住终止事件")
		}
		if s, ok := reader.LastFinished(); !ok || s.TPS != 63 {
			t.Fatalf("长尾部不能吞掉最终指标：%+v", s)
		}
	}
}

func TestReverseBlockBoundary(t *testing.T) {
	r := fakeHome(t)
	start := lifecycle(testNow, "task_started", "a")
	usage := token(testNow, 100, 80, 60, 20)
	padding := strings.Repeat("x", maxLine-len(usage)-len(start)/2) + "\n"
	put(t, r, "2026/12/13/rollout-a.jsonl", mainHeader+start+padding+usage, testNow)
	if s := onlyTask(t, r, testNow); s.Cached != 20 {
		t.Fatalf("跨片启动行必须保留：%+v", s)
	}
}

func TestOversizedCompletion(t *testing.T) {
	r := fakeHome(t)
	terminal := fmt.Sprintf(`{"timestamp":%q,"type":"event_msg","payload":{"type":"task_complete","turn_id":"one","last_agent_message":"%s"}}`, testNow.Format(time.RFC3339Nano), strings.Repeat("x", maxLine+1))
	file := put(t, r, "2026/12/13/rollout-a.jsonl", currentHeader+measured(testNow, 48, 1000)+terminal, testNow)
	onlyTask(t, r, testNow)
	appendData(t, file, "\n")
	for _, reader := range []*Reader{r, New()} {
		if rows, _ := reader.readActive(testNow); len(rows) != 0 {
			t.Fatal("超长末条消息也应确认终止")
		}
		if s, ok := reader.LastFinished(); !ok || s.TPS != 48 {
			t.Fatal("超长末条消息不能清空指标")
		}
	}
}

func TestOversizedCompletionBeforeLargeToolOutput(t *testing.T) {
	r := fakeHome(t)
	const context = `{"type":"turn_context","payload":{"model":"gpt-5.4","turn_id":"one"}}` + "\n"
	file := put(t, r, "2026/12/13/rollout-a.jsonl", currentHeader+context+token(testNow, 200, 50, 45, 25)+measured(testNow, 48, 1000), testNow)
	onlyTask(t, r, testNow)
	terminal := fmt.Sprintf(`{"timestamp":%q,"type":"event_msg","payload":{"type":"task_complete","turn_id":"one","last_agent_message":"%s"}}`, testNow.Format(time.RFC3339Nano), strings.Repeat("x", 300<<10))
	tool := fmt.Sprintf(`{"timestamp":%q,"type":"response_item","payload":{"type":"function_call_output","output":"%s"}}`, testNow.Format(time.RFC3339Nano), strings.Repeat("a", 5<<20))
	appendData(t, file, terminal+"\n"+tool+"\n")
	for _, reader := range []*Reader{r, New()} {
		if rows, _ := reader.readActive(testNow); len(rows) != 0 {
			t.Fatal("超长结束消息被工具输出移出尾窗后仍应终止")
		}
		if s, ok := reader.LastFinished(); !ok || s.TPS != 48 || s.Model != "gpt-5.4" || s.Cached != 25 {
			t.Fatalf("应保留长消息前的指标：%+v", s)
		}
	}
}

func TestLongVisibleMessageAndAbort(t *testing.T) {
	r := fakeHome(t)
	large := strings.Repeat("a", 300<<10)
	messageLine := strings.Replace(message(testNow, 1200, 20000), "ignored", large, 1)
	file := put(t, r, "2026/12/13/rollout-long.jsonl", currentHeader+messageLine[:len(messageLine)-1], testNow)
	if onlyTask(t, r, testNow).HasTPS {
		t.Fatal("部分消息不能产生速度")
	}
	appendData(t, file, "\n"+official(testNow, 1200))
	for _, reader := range []*Reader{r, New()} {
		if s := onlyTask(t, reader, testNow); s.TPS != 60 || len(s.History) != 1 {
			t.Fatal("超长可见回复的计时应有效")
		}
	}
	abort := strings.Replace(lifecycle(testNow, "turn_aborted", "one"), `"turn_id"`, `"reason":"`+large+`","turn_id"`, 1)
	appendData(t, file, abort+strings.Repeat("x", maxTail+10)+"\n")
	for _, reader := range []*Reader{r, New()} {
		if rows, _ := reader.readActive(testNow); len(rows) != 0 {
			t.Fatal("超长中断消息不应保留活动任务")
		}
		if _, ok := reader.LastFinished(); ok {
			t.Fatal("中断任务不应作为正常完成")
		}
	}
}

func TestSafeLabels(t *testing.T) {
	for _, p := range []string{"", `D:\`, "/", `/foo/..`, `/tmp/abc@user.com`, `/tmp/proj_sk-123`,
		`/tmp/prefixCUM-secret`, `/tmp/bearer token`, `/tmp/key=private`, "/tmp/a\nb", strings.Repeat("p", 65)} {
		if displayProject(p) != "本地会话" {
			t.Fatal("不安全目录名不应进入读数")
		}
	}
	if displayProject(`D:\secret\task-fast\`) != "task-fast" || displayProject("/work/项目 B") != "项目 B" {
		t.Fatal("应只显示合法的末级目录")
	}
	if id := shortID("sk-sensitive", "one"); len(id) != 8 || id != shortID("invalid", "one") || id == shortID("invalid", "two") {
		t.Fatal("异常会话 ID 应回落为稳定摘要")
	}
}
