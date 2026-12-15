package codexstats

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	mainHeader = "{\"type\":\"session_meta\",\"payload\":{\"source\":\"vscode\"}}\n"
	subHeader  = "{\"type\":\"session_meta\",\"payload\":{\"source\":{\"subagent\":{\"thread_spawn\":{}}}}}\n"
)

func lifecycle(at time.Time, kind, turn string) string {
	return fmt.Sprintf(`{"timestamp":%q,"type":"event_msg","payload":{"type":%q,"turn_id":%q}}`,
		at.Format(time.RFC3339Nano), kind, turn) + "\n"
}

var currentHeader = mainHeader + lifecycle(testNow.Add(-time.Minute), "task_started", "one")

func onlyTask(t *testing.T, r *Reader, now time.Time) Session {
	t.Helper()
	tasks, status := r.readActive(now)
	if len(tasks) != 1 || status != running {
		t.Fatalf("应有一个运行中任务，实际为 %d %s", len(tasks), status)
	}
	return tasks[0]
}

func fakeHome(t *testing.T) *Reader {
	t.Helper()
	t.Setenv("CODEX_HOME", t.TempDir())
	return New()
}

func TestLocalHome(t *testing.T) {
	profile := t.TempDir()
	t.Setenv("CODEX_HOME", "")
	t.Setenv("HOME", profile)
	t.Setenv("USERPROFILE", profile)
	if New().dir != filepath.Join(profile, ".codex", "sessions") {
		t.Fatal("默认目录应来自当前用户")
	}
	for _, value := range []string{"relative", "//host/share"} {
		t.Setenv("CODEX_HOME", value)
		if New().dir != "" {
			t.Fatal("不读取相对路径或网络共享")
		}
	}
}

func put(t *testing.T, r *Reader, name, data string, modified time.Time) string {
	t.Helper()
	file := filepath.Join(r.dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(file, modified, modified); err != nil {
		t.Fatal(err)
	}
	return file
}

func appendData(t *testing.T, file, data string) {
	t.Helper()
	f, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(data); err != nil {
		t.Fatal(err)
	}
}

func TestNoSessionOrOnlyChildren(t *testing.T) {
	r := fakeHome(t)
	if got, status := r.ReadActive(); len(got) != 0 || status != missing {
		t.Fatal(status)
	}
	const day = "2026/12/13/"
	fake := currentHeader + measured(testNow, 80, 1000)
	put(t, r, day+"auth.json", fake, testNow)
	put(t, r, "unrelated/rollout-x.jsonl", fake, testNow)
	for i := range 12 {
		put(t, r, fmt.Sprintf("%srollout-child-%d.jsonl", day, i), subHeader+lifecycle(testNow, "task_started", "child")+measured(testNow, 90, 1000), testNow)
	}
	if s, status := r.readActive(testNow); len(s) != 0 || status != missing {
		t.Fatalf("没有主会话：%+v", s)
	}
	put(t, r, day+"rollout-main.jsonl", fake, testNow.Add(-time.Minute))
	if s := onlyTask(t, r, testNow); !s.HasTPS || s.TPS != 80 || len(s.History) != 1 {
		t.Fatalf("子代理不能遮挡主会话：%+v", s)
	}
}

func TestIncrementalAndPartialLine(t *testing.T) {
	r := fakeHome(t)
	line := token(testNow, 2000, 900, 800, 0)
	file := put(t, r, "2026/12/13/rollout-main.jsonl", currentHeader+measured(testNow, 50, 500)+line[:23], testNow)
	s := onlyTask(t, r, testNow)
	if s.HasContext || !s.HasTPS || s.TPS != 100 {
		t.Fatalf("仅处理完整行：%+v", s)
	}
	offset := r.files["2026/12/13/rollout-main.jsonl"].offset
	if again := onlyTask(t, r, testNow); r.files["2026/12/13/rollout-main.jsonl"].offset != offset || len(again.History) != 1 {
		t.Fatal("无新增数据时不可重复记样本")
	}
	appendData(t, file, line[23:]+measured(testNow.Add(time.Second), 55, 1000))
	got := onlyTask(t, r, testNow.Add(time.Second))
	if !got.HasContext || got.ContextUsed != 900 || !got.HasCache || got.Cached != 0 ||
		len(got.History) != 2 || got.History[0] != 100 || got.TPS != 89.5 || r.files["2026/12/13/rollout-main.jsonl"].offset != r.files["2026/12/13/rollout-main.jsonl"].info.Size() {
		t.Fatalf("补齐半行后应顺序读取：%+v", got)
	}
}

func TestConcurrentTasksAndResume(t *testing.T) {
	r := fakeHome(t)
	old := "2026/10/01/rollout-older.jsonl"
	put(t, r, old, mainHeader+lifecycle(testNow.Add(-time.Hour), "task_started", "t0")+
		measured(testNow.Add(-time.Hour), 30, 1000), testNow.Add(-time.Hour))
	a := put(t, r, "2026/12/13/rollout-one.jsonl", currentHeader+token(testNow, 1000, 370, 300, 100), testNow.Add(-time.Hour))
	if s := onlyTask(t, r, testNow); !s.HasCache || s.HasTPS {
		t.Fatalf("应以实际事件时间判活，不能按 mtime 丢弃：%+v", s)
	}
	b := put(t, r, "2026/12/13/rollout-two.jsonl", mainHeader+lifecycle(testNow, "task_started", "b")+
		measured(testNow, 70, 1000), testNow)
	tasks, _ := r.readActive(testNow)
	if len(tasks) != 2 || tasks[0].HasTPS || tasks[0].Cached != 100 || tasks[1].HasCache || tasks[1].TPS != 70 {
		t.Fatalf("并发会话读数相互独立：%+v", tasks)
	}
	appendData(t, a, measured(testNow.Add(time.Second), 88, 1000))
	tasks, _ = r.readActive(testNow.Add(time.Second))
	if len(tasks) != 2 || tasks[0].TPS != 88 || tasks[1].TPS != 70 {
		t.Fatalf("新写入不重排，也不覆盖其他任务：%+v", tasks)
	}
	appendData(t, b, lifecycle(testNow.Add(2*time.Second), "turn_aborted", "b"))
	appendData(t, a, lifecycle(testNow.Add(2*time.Second), "task_complete", "one"))
	put(t, r, old, mainHeader+lifecycle(testNow, "task_started", "old")+measured(testNow.Add(2*time.Second), 43, 1000), testNow.Add(-time.Hour))
	if s := onlyTask(t, r, testNow.Add(historyScan)); s.TPS != 43 || len(s.History) != 1 {
		t.Fatalf("跨日会话恢复后应能被发现：%+v", s)
	}
	if s, ok := r.LastFinished(); !ok || s.TPS != 88 || !s.HasCache {
		t.Fatalf("保留正常完成任务的指标：%+v", s)
	}
}

func TestTruncateAndRewrite(t *testing.T) {
	r := fakeHome(t)
	const name = "2026/12/13/rollout-main.jsonl"
	put(t, r, name, currentHeader+measured(testNow, 60, 1000), testNow)
	if !onlyTask(t, r, testNow).HasTPS {
		t.Fatal("缺少基准样本")
	}
	put(t, r, name, currentHeader+token(testNow, 1000, 500, 450, 200)+strings.Repeat("\n", 1024), testNow)
	if s := onlyTask(t, r, testNow); s.HasTPS || len(s.History) != 0 || !s.HasContext {
		t.Fatalf("同一文件截断后写得更长，仍应从头开始：%+v", s)
	}
	put(t, r, name, currentHeader, testNow)
	if s := onlyTask(t, r, testNow); s.HasContext || s.HasCache || s.HasTPS || s.Status != running {
		t.Fatalf("截断后应清空已过期的样本：%+v", s)
	}
}

func TestBoundedTailAndOversizedLine(t *testing.T) {
	r := fakeHome(t)
	data := currentHeader + measured(testNow.Add(-time.Second), 4, 1000) +
		strings.Repeat("x", maxTail+1) + "\n" +
		"not json\n" + strings.Repeat(" ", maxLine+10) + message(testNow, 12, 1000) +
		token(testNow, 1000, 400, 340, 120)
	file := put(t, r, "2026/12/13/rollout-large.jsonl", data, testNow)
	if s := onlyTask(t, r, testNow); s.TPS != 4 || !s.HasCache || s.Cached != 120 {
		t.Fatalf("摘要窗口外的完整计时仍应有效，截断行及超长行应跳过：%+v", s)
	}
	appendData(t, file, strings.Repeat(" ", maxLine+10))
	onlyTask(t, r, testNow)
	appendData(t, file, message(testNow, 88, 1000)+measured(testNow.Add(time.Second), 71, 1000))
	if s := onlyTask(t, r, testNow); s.TPS != 15.725 || len(s.History) != 2 {
		t.Fatalf("跨刷新周期的超长行不能在中途重新解析：%+v", s)
	}
}

func TestReplaceWithSameStamp(t *testing.T) {
	r := fakeHome(t)
	const name = "2026/12/13/rollout-main.jsonl"
	original := put(t, r, name, currentHeader+measured(testNow, 60, 1000), testNow)
	if s := onlyTask(t, r, testNow); s.TPS != 60 {
		t.Fatal("初始文件读取失败")
	}
	if err := os.Rename(original, original+".bak"); err != nil {
		t.Fatal(err)
	}
	put(t, r, name, currentHeader+measured(testNow, 42, 1000), testNow)
	if s := onlyTask(t, r, testNow); s.TPS != 42 || len(s.History) != 1 {
		t.Fatalf("同名同大小、同修改时刻的新文件仍应重读：%+v", s)
	}
}

// 默认测试只操作合成会话。显式开启时可在实际 Codex 机器上核验字段，仅输出匿名计数。
func TestLocalStats(t *testing.T) {
	if os.Getenv("CPA_CODEXSTATS_SMOKE") != "1" {
		t.Skip("未启用本地统计实测")
	}
	r := New()
	start := time.Now()
	tasks, _ := r.ReadActive()
	recent, hasFinished := r.LastFinished()
	cold := time.Since(start)
	start = time.Now()
	r.ReadActive()
	warm := time.Since(start)
	active := len(tasks)
	if hasFinished {
		tasks = append(tasks, recent)
	}
	var models, context, cache, tps, partial int
	var speedSessions, cacheSessions, speeds, caches int
	var category [6]int
	for _, s := range tasks {
		if s.Model != "" {
			models++
		}
		if s.HasContext {
			context++
			d := s.Breakdown
			if d.Partial {
				partial++
			}
			remaining := s.ContextUsed
			for i, n := range [...]int64{d.MCP, d.Skills, d.Conversation, d.Tools, d.Instructions, d.Other} {
				if n < 0 || n > remaining {
					t.Fatal("上下文分项越界")
				}
				remaining -= n
				if n > 0 {
					category[i]++
				}
			}
			if remaining != 0 {
				t.Fatal("上下文分项之和与已用不符")
			}
		}
		if s.HasCache {
			cache++
		}
		if s.HasTPS {
			tps++
		}
		if len(s.SpeedHistory) > 0 {
			speedSessions++
		}
		if len(s.CacheHistory) > 0 {
			cacheSessions++
		}
		speeds += len(s.SpeedHistory)
		caches += len(s.CacheHistory)
		if len(s.SpeedHistory) > maxSamples || len(s.CacheHistory) > maxSamples {
			t.Fatal("历史样本超限")
		}
		for i, p := range s.SpeedHistory {
			if p.TPS <= 0 || p.TPS > MaxTPS || p.At.IsZero() || (i > 0 && p.At.Before(s.SpeedHistory[i-1].At)) {
				t.Fatal("速度样本无效或时间顺序异常")
			}
		}
		for i, p := range s.CacheHistory {
			if p.Input <= 0 || p.Cached < 0 || p.Cached > p.Input || p.At.IsZero() || (i > 0 && p.At.Before(s.CacheHistory[i-1].At)) {
				t.Fatal("缓存样本无效或时间顺序异常")
			}
		}
	}
	t.Logf("active=%d finished=%t models=%d context=%d cache=%d tps=%d cold=%s repeat=%s",
		active, hasFinished, models, context, cache, tps, cold, warm)
	t.Logf("speed_sessions=%d samples=%d cache_sessions=%d samples=%d mcp=%d skills=%d conversation=%d tools=%d instructions=%d other=%d partial=%d",
		speedSessions, speeds, cacheSessions, caches, category[0], category[1], category[2], category[3], category[4], category[5], partial)
	if len(tasks) == 0 {
		t.Fatal("本机没有可核验的活动或近期已完成任务")
	}
}
