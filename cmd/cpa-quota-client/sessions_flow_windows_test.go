//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Kingderman/cpa-quota-client/internal/codexstats"
)

// 只写入临时 CODEX_HOME。每个任务的上下文、输出速度和缓存命中率各不相同，
// 从日志解析到 Win32 控件名称整条路径均能发现跨会话串用。
type flowTask struct {
	path, turn string
}

func (f flowTask) append(t *testing.T, at time.Time, kind, payload string) {
	t.Helper()
	line := fmt.Sprintf(`{"timestamp":%q,"type":%q,"payload":%s}`+"\n", at.Format(time.RFC3339Nano), kind, payload)
	file, err := os.OpenFile(f.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = file.WriteString(line)
	closeErr := file.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("写入合成会话失败：%v %v", err, closeErr)
	}
}

func (f flowTask) finish(t *testing.T, at time.Time, terminal string) {
	t.Helper()
	f.append(t, at, "event_msg", fmt.Sprintf(`{"type":%q,"turn_id":%q,"completed_at":%d}`, terminal, f.turn, at.Unix()))
	// 终局后仍可能有其他事件，不应将刚结束的任务重新列为运行中。
	f.append(t, at.Add(time.Millisecond), "event_msg", fmt.Sprintf(`{"type":"item_completed","turn_id":%q,"item":{"type":"CommandExecution"}}`, f.turn))
}

func (f flowTask) modelTime(t *testing.T, kind string, end time.Time, duration time.Duration) {
	t.Helper()
	// 可见文本特意只给 1 token，速度必须取自同轮的正式用量。
	f.append(t, end, "event_msg", fmt.Sprintf(`{"type":"item_completed","turn_id":%q,"item":{"type":%q},"started_at_ms":%d,"completed_at_ms":%d,"content_token_count":1}`, f.turn, kind, end.Add(-duration).UnixMilli(), end.UnixMilli()))
}

func (f flowTask) count(t *testing.T, at time.Time, output, cached int) {
	t.Helper()
	f.append(t, at, "event_msg", fmt.Sprintf(`{"type":"token_count","turn_id":%q,"info":{"model_context_window":1000,"last_token_usage":{"input_tokens":200,"cached_input_tokens":%d,"output_tokens":%d,"total_tokens":%d}}}`, f.turn, cached, output, 200+output))
}

func startFlowTask(t *testing.T, dir string, i int, at time.Time, child bool) flowTask {
	t.Helper()
	id := fmt.Sprintf("%08x-0000-7000-8000-%012x", i+1, i+1)
	file := "rollout-" + at.Format("2006-01-02T15-04-05") + "-" + id + ".jsonl"
	f := flowTask{filepath.Join(dir, file), fmt.Sprintf("turn-%02d", i)}
	source := `"vscode"`
	if child {
		source = `{"subagent":{"thread_spawn":{}}}`
	}
	f.append(t, at.Add(-4*time.Second), "session_meta", fmt.Sprintf(`{"source":%s,"id":%q,"cwd":"C:/fixture/project-%02d"}`, source, id, i/2))
	// 先留下完整的上一轮，速度历史应保留 109 TPS，主读数只看新轮。
	previous := flowTask{path: f.path, turn: "previous"}
	previous.append(t, at.Add(-4*time.Second), "event_msg", `{"type":"task_started","turn_id":"previous"}`)
	previous.modelTime(t, "AgentMessage", at.Add(-3*time.Second), time.Second)
	previous.append(t, at.Add(-2*time.Second), "token_usage_record", `{"turn_id":"previous","usage":{"output_tokens":109}}`)
	previous.finish(t, at.Add(-time.Second), "task_complete")
	f.append(t, at, "event_msg", fmt.Sprintf(`{"type":"task_started","turn_id":%q,"started_at":%d,"model_context_window":1000}`, f.turn, at.Unix()))
	f.append(t, at, "turn_context", fmt.Sprintf(`{"turn_id":%q,"model":"fixture-model-%02d"}`, f.turn, i))
	f.modelTime(t, "AgentMessage", at.Add(2*time.Second), 2*time.Second)
	f.count(t, at.Add(2*time.Second+time.Millisecond), 131+2*i, 125+2*i)
	return f
}

func exerciseWindowSessions(t *testing.T, home string, click func(int), query func()) {
	t.Helper()
	now := time.Now().UTC().Truncate(time.Second)
	dir := filepath.Join(home, "sessions", now.Format("2006/01/02"))
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	reader := codexstats.New()
	refresh := func(want int) {
		t.Helper()
		// 隐藏窗口不启动后台轮询。同步调用相同的采样和控件更新逻辑。
		id, started := app.metricTarget()
		s := readSessions(reader, id, started)
		app.acceptSessions(s)
		if len(app.sessions) != want {
			t.Fatalf("期望 %d 个活动主会话，得到 %d，最近完成=%t", want, len(app.sessions), s.recent != nil)
		}
		if s.recent != nil && want > 0 {
			for _, item := range app.sessions {
				if item.ID == s.recent.ID && item.StartedAt.Equal(s.recent.StartedAt) {
					t.Fatal("已完成任务不能进入运行列表")
				}
			}
			if item, ok := app.detail(); ok && item.ID == s.recent.ID && item.StartedAt.Equal(s.recent.StartedAt) {
				t.Fatal("仍有任务运行时不能显示其他任务的历史卡片")
			}
		}
	}
	checkMetrics := func(id, index int) {
		t.Helper()
		label := readText(app.handles[id], 512)
		if id == idStats {
			for _, card := range []int{idSpeed, idCache} {
				if !app.shown(card) {
					t.Fatal("缺少指标按钮")
				}
				label += readText(app.handles[card], 512)
			}
		}
		for _, want := range []string{
			fmt.Sprintf("project-%02d", index/2), fmt.Sprintf("#%08x", index+1),
			fmt.Sprintf("fixture-model-%02d", index), fmt.Sprintf("%.1f%%", float64(331+2*index)/10),
			fmt.Sprintf("%d.5 TPS", 65+index), fmt.Sprintf("%d.5%%", 62+index),
		} {
			if !app.shown(id) || !strings.Contains(label, want) {
				t.Fatalf("会话 %d 原生控件 %d 未展示 %s", index, id, want)
			}
		}
	}
	checkEmptyRows := func(first int) {
		t.Helper()
		for i := first; i < expandedRows; i++ {
			if readText(app.handles[idSessionRow+i], 512) != "" {
				t.Fatalf("隐藏的会话行 %d 未清空辅助功能名称", i)
			}
		}
	}

	startFlowTask(t, dir, 16, now.Add(-5*time.Second), true)
	startFlowTask(t, dir, 17, now.Add(-72*time.Hour), false)
	var tasks [expandedRows + 1]flowTask
	tasks[0] = startFlowTask(t, dir, 0, now.Add(-90*time.Second), false)
	// Windows 上仍有写入句柄的文件可能直到关闭才更新修改时刻。
	old := now.Add(-45 * time.Minute)
	if err := os.Chtimes(tasks[0].path, old, old); err != nil {
		t.Fatal(err)
	}
	refresh(1)
	checkMetrics(idStats, 0)

	for i := 1; i <= sessionRows; i++ {
		tasks[i] = startFlowTask(t, dir, i, now.Add(time.Duration(-90+4*i)*time.Second), false)
	}
	refresh(sessionRows + 1)
	for i := range sessionRows {
		checkMetrics(idSessionRow+i, i)
	}
	query()
	checkMetrics(idSessionRow, 0)
	delta := int16(-120)
	sendMessage.Call(app.hwnd, wmMouseWheel, uintptr(uint16(delta))<<16, 0)
	checkMetrics(idSessionRow, sessionRows)
	checkEmptyRows(1)
	if !app.intercept(winMsg{Window: app.handles[idSessionRow], Message: wmKeyDown, WParam: 33}) {
		t.Fatal("Page Up 没有交给会话列表处理")
	}
	checkMetrics(idSessionRow, 0)
	click(idSessionExpand)
	if !app.fullList() || readText(app.handles[idQuota], 256) != "" {
		t.Fatal("展开时应清除隐藏额度的辅助功能名称")
	}
	for i := 0; i <= sessionRows; i++ {
		checkMetrics(idSessionRow+i, i)
	}
	checkEmptyRows(sessionRows + 1)
	for i := sessionRows + 1; i < len(tasks); i++ {
		tasks[i] = startFlowTask(t, dir, i, now.Add(time.Duration(-90+4*i)*time.Second), false)
	}
	refresh(len(tasks))
	for i := range expandedRows {
		checkMetrics(idSessionRow+i, i)
	}
	// 同目录的第二个任务追加新请求，不得覆盖第一个任务，也不应按写入时间重排行。
	update := now.Add(-47 * time.Second)
	tasks[1].modelTime(t, "Reasoning", update, time.Second)
	refresh(len(tasks))
	checkResidentLabel(t, app.handles[idSessionRow+1], "~66.5 TPS", "保持上次值")
	// 133 + 167 个输出，生成 3 秒。0.65 × 66.5 + 0.35 × 100 = 78.225。
	tasks[1].count(t, update.Add(time.Millisecond), 167, 192)
	refresh(len(tasks))
	checkMetrics(idSessionRow, 0)
	updated := readText(app.handles[idSessionRow+1], 512)
	for _, field := range []string{"#00000002", "fixture-model-01", "36.7%", "78.2 TPS", "本轮生成中", "96.0%"} {
		if !strings.Contains(updated, field) {
			t.Fatalf("增量刷新后第二个任务未展示 %s", field)
		}
	}
	exerciseMetricWindow(t, click)
	click(idSessionNext)
	checkMetrics(idSessionRow, expandedRows)
	checkEmptyRows(1)
	click(idSessionRow)
	checkMetrics(idStats, expandedRows)
	checkEmptyRows(0)
	if !strings.Contains(readText(app.handles[idQuota], 256), "42.5%") {
		t.Fatal("进入详情后应再次显示已有额度")
	}
	click(idSessionBack)
	if !app.fullList() || app.sessionPage != 1 {
		t.Fatal("从详情返回应恢复展开状态和页码")
	}
	checkMetrics(idSessionRow, expandedRows)
	click(idSessionRow)

	// 详情中的任务完成，末页消失，回到第一页。终局不应吞掉其余任务。
	click(idSpeed)
	// 当前查看的任务先完成，另一个稍后结束。轮询前新写入的最后一条速度应保留在原任务。
	lastAt := now.Add(-41 * time.Second)
	tasks[expandedRows].modelTime(t, "AgentMessage", lastAt, time.Second)
	tasks[expandedRows].count(t, lastAt.Add(time.Millisecond), 296, 160) // 最终速度 (151 + 296) / 3 = 149
	for i := sessionRows; i < len(tasks); i++ {
		tasks[i].finish(t, now.Add(time.Duration(-28-i)*time.Second), "task_complete")
	}
	refresh(sessionRows)
	if app.inspect == nil || app.inspect.status != "已完成" || app.inspect.task.ID != "0000000b" {
		t.Fatal("当前任务完成时应保留最后一份详细读数")
	}
	if app.recent == nil || app.recent.ID != "00000005" || app.inspect.task.TPS != 149 || !strings.Contains(readText(app.handles[idTrend], 1024), "149.0 TPS") {
		t.Fatal("同时结束时概览应保留最近完成，详情应保留自己的最后速度")
	}
	checkResidentLabel(t, app.handles[idTrend], "第 2 / 2 轮", "本轮最终值")
	click(idMetricBack)
	if app.sessionPage != 0 || app.selectedID != "" || app.expanded || !app.shown(idQuery) {
		t.Fatal("选中会话结束且任务数回落后应自动收起，返回有效的列表页")
	}
	checkMetrics(idSessionRow, 0)
	checkEmptyRows(sessionRows)

	// 模拟切页前的采样迟到。既不能清空已有会话，也不能在价目表页重启轮询。
	prevEpoch := app.epoch
	app.sampling = true
	select {
	case app.updates <- sessionSample{epoch: prevEpoch, status: "旧采样"}:
	default:
		t.Fatal("隐藏窗口不应积压其他采样")
	}
	click(idPrices)
	sendMessage.Call(app.hwnd, wmAppStats, 0, 0)
	checkEmptyRows(0)
	sendMessage.Call(app.hwnd, wmTimer, statsTimer, 0)
	if app.epoch == prevEpoch || app.reader != nil || app.sampling || len(app.sessions) != sessionRows {
		t.Fatal("切页后应忽略迟到的读数并暂停会话轮询")
	}
	click(idHome)
	checkMetrics(idSessionRow, 0)
	prevEpoch = app.epoch
	sendMessage.Call(app.hwnd, wmSize, 1, 0) // SIZE_MINIMIZED，顶层窗口始终隐藏。
	if visible, _, _ := isWindowVisible.Call(app.hwnd); visible != 0 || app.epoch == prevEpoch {
		t.Fatal("最小化应让旧采样失效，测试窗口必须始终隐藏")
	}

	for i := 1; i < sessionRows; i++ {
		tasks[i].finish(t, now.Add(-20*time.Second), "turn_aborted")
	}
	refresh(1)
	checkMetrics(idStats, 0)
	checkEmptyRows(0)

	// 在两次采样之间启动并完成的短任务也应有读数。之后中止的任务不能覆盖它。
	short := startFlowTask(t, dir, 13, now.Add(-12*time.Second), false)
	short.finish(t, now.Add(-8*time.Second), "task_complete")
	tasks[0].finish(t, now.Add(-4*time.Second), "turn_aborted")
	refresh(0)
	checkMetrics(idStats, 13)
	checkResidentLabel(t, app.handles[idSpeed], "本轮最终值")
	click(idCache)
	if app.inspect == nil || app.inspect.status != "已完成" || !app.shown(idTrend) {
		t.Fatal("最近完成的任务应可查看历史")
	}
	click(idMetricBack)
	if !strings.Contains(readText(app.handles[idStats], 512), "最近完成") ||
		!strings.Contains(readText(app.handles[idQuota], 256), "42.5%") {
		t.Fatal("空闲时应明确标注最近完成，并保留当前密钥的额度")
	}
	refresh(0)
	checkMetrics(idStats, 13)
}
