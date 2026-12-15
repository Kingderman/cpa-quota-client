package main

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/Kingderman/cpa-quota-client/internal/codexstats"
)

func metricFixture(now time.Time) codexstats.Session {
	item := exampleSessions(now, 1)[0]
	item.StartedAt = now.Add(-7 * time.Minute)
	item.Breakdown = codexstats.ContextBreakdown{MCP: 856, Skills: 1540, Conversation: 56348, Tools: 35690, Instructions: 10580, Other: 12472, SkillsReported: true}
	for i := 0; i < 60; i++ {
		at := now.Add(time.Duration((i-60)*16) * time.Second)
		x := float64(i)
		speed := 68 + 13*math.Sin(x*0.39) + 7*math.Cos(x*0.88) + 4*math.Sin(2*x)
		item.SpeedHistory = append(item.SpeedHistory, codexstats.SpeedSample{At: at, TPS: speed})
		input := int64(90154 + 409*i)
		percent := 0.82 + 0.12*math.Sin(x*0.34) + 0.03*math.Cos(2*x)
		item.CacheHistory = append(item.CacheHistory, codexstats.CacheSample{At: at.Add(4 * time.Second), Input: input, Cached: int64(float64(input) * percent)})
	}
	item.SpeedHistory[59] = codexstats.SpeedSample{At: item.SpeedAt, TPS: item.TPS}
	item.CacheHistory[59] = codexstats.CacheSample{At: item.UsageAt, Cached: item.Cached, Input: item.Input}
	return item
}

func (a *desktop) previewMetrics(t *testing.T, dir string, now time.Time) {
	item := metricFixture(now)
	a.setSessions([]codexstats.Session{item}, "运行中", nil)
	a.command(idStats, 0)
	a.preview(t, dir, "context")
	a.command(idSpeedTab, 0)
	a.inspect.cursor, a.inspect.locked = 32, true
	a.preview(t, dir, "speed")
	a.command(idCacheTab, 0)
	a.command(idRange20, 0)
	a.inspect.cursor = 10
	a.preview(t, dir, "cache")
	a.command(idMetricBack, 0)

	upper := item
	upper.TPS, upper.TPSHeld = codexstats.MaxTPS, true
	upper.SpeedHistory = []codexstats.SpeedSample{{At: upper.SpeedAt, TPS: upper.TPS}}
	a.setSessions([]codexstats.Session{upper}, "运行中", nil)
	a.command(idSpeed, 0)
	a.preview(t, dir, "speed-limit")
	a.command(idMetricBack, 0)

	exact := item
	exact.ContextUsed, exact.ContextWindow, exact.Cached, exact.Input = 616496, 828400, 616064, 616330
	exact.CacheHistory = append([]codexstats.CacheSample(nil), item.CacheHistory...)
	for i := range exact.CacheHistory {
		exact.CacheHistory[i].Input = 616330
		exact.CacheHistory[i].Cached = 616330 - int64(190+170*math.Sin(0.7*float64(i)))
	}
	exact.CacheHistory[59].Cached = 616064
	exact.Breakdown = codexstats.ContextBreakdown{MCP: 45, Skills: 1268, Conversation: 106782, Tools: 397128, Instructions: 13215, Other: 98058, Compacted: true, Partial: true}
	a.setSessions([]codexstats.Session{exact}, "运行中", nil)
	a.preview(t, dir, "near-full")
	a.command(idCache, 0)
	a.preview(t, dir, "cache-zoom")
	a.command(idContextTab, 0)
	a.preview(t, dir, "context-partial")
	a.command(idMetricBack, 0)
	a.setSessions(nil, "暂无运行中的任务", nil)
	a.command(idSpeed, 0)
	a.preview(t, dir, "speed-empty")
	a.command(idContextTab, 0)
	a.preview(t, dir, "context-empty")
	a.command(idMetricBack, 0)
}

func TestMetricControlsAndSnapshot(t *testing.T) {
	now := time.Now()
	all := exampleSessions(now, 3)
	item := metricFixture(now)
	all[1] = item
	all[1].ID = "0000beef"
	a := newDesktop(96)
	a.page = overview
	a.setSessions(all, "运行中", nil)
	a.openSession(1)
	a.command(idStats, 0)
	if !a.shown(idBreakdown) || a.shown(idQuery) || a.shown(idStats) || a.inspect.task.ID != "0000beef" {
		t.Fatal("卡片未进入当前会话的独立上下文详情")
	}
	for _, term := range []string{"MCP", "Skills", "已上报", "对话", "未归类", "估算"} {
		if !strings.Contains(a.label(idBreakdown), term) {
			t.Fatalf("分类缺少 %s", term)
		}
	}
	var sum int64
	for _, r := range a.inspect.categories() {
		sum += r.count
	}
	if sum != item.ContextUsed {
		t.Fatal("各分项及未归类之和必须等于本机已用量")
	}
	a.command(idSpeedTab, 0)
	a.setSessions(all[1:], "运行中", nil)
	if a.inspect.status != "运行中" || a.inspect.task.ID != "0000beef" {
		t.Fatal("刷新后读数身份改变")
	}
	next := all[1]
	next.StartedAt = now
	a.setSessions([]codexstats.Session{next}, "运行中", nil)
	if a.inspect.status != "上次记录" || a.inspect.task.StartedAt.Equal(now) {
		t.Fatal("同一会话下一轮不能顶替详情快照")
	}
	a.command(2, 0)
	if a.inspect != nil || !a.shown(idStats) {
		t.Fatal("Esc 应返回当前会话视图")
	}
}

func TestTrendSamplesAndPin(t *testing.T) {
	now := time.Now()
	item := metricFixture(now)
	v := metricView{tab: idSpeedTab, task: item, cursor: 17, locked: true}
	at := v.point(17).at
	next := item
	next.SpeedHistory = append(append([]codexstats.SpeedSample{}, item.SpeedHistory[1:]...), codexstats.SpeedSample{At: now, TPS: 24})
	v.follow([]codexstats.Session{next}, nil)
	if !v.locked || v.cursor != 16 || !v.point(v.selected()).at.Equal(at) {
		t.Fatal("新样本到达后应锁定原来的点")
	}
	v.cursor = 0
	next.SpeedHistory = next.SpeedHistory[1:]
	v.follow([]codexstats.Session{next}, nil)
	if v.locked || v.selected() != v.count()-1 {
		t.Fatal("锁定点离开窗口后需指向最新读数")
	}
	v.task = item
	v.short = true
	_, values := v.summary()
	short := item
	short.SpeedHistory = short.SpeedHistory[40:]
	avg, peak, low := short.SpeedStats()
	if v.count() != 20 || values != [3]string{tpsText(avg), tpsText(peak), tpsText(low)} {
		t.Fatal("短范围图表与统计不一致")
	}
	v.tab = idCacheTab
	v.task.CacheHistory = []codexstats.CacheSample{{At: now, Input: 100, Cached: 100}, {At: now.Add(time.Second), Input: 900, Cached: 0}}
	_, values = v.summary()
	if values != [3]string{"10.00", "100.00", "0.00"} {
		t.Fatalf("加权缓存率与极值不正确 %v", values)
	}
	if ratioText(100.0*616064/616330) != "99.96" || ratioText(99.99999) != ">99.99" || ratioText(0.003) != "<0.01" {
		t.Fatal("边界百分比不应舍入至满额或零")
	}
	if m := metrics(codexstats.Snapshot{HasCache: true, Input: 616330, Cached: 616064}); m[2].value != ">99.9" {
		t.Fatal("概览缓存命中率舍入误导")
	}
}

func TestHistoryScaleAndPointMapping(t *testing.T) {
	for _, value := range []float64{0.001, 3001, 99877.22, 99999.99, codexstats.MaxTPS} {
		v := metricView{tab: idSpeedTab, task: codexstats.Session{SpeedHistory: []codexstats.SpeedSample{{TPS: value}}}}
		low, high := v.axis()
		_, values := v.summary()
		if low < 0 || high > codexstats.MaxTPS || low >= high || low > value || high < value ||
			values != [3]string{tpsText(value), tpsText(value), tpsText(value)} {
			t.Fatalf("本地速度 %v 超出纵轴或统计值，纵轴 [%v,%v]，摘要 %v", value, low, high, values)
		}
	}
	for _, ratio := range []int64{0, 50000, 99985, 100000} {
		v := metricView{tab: idCacheTab, task: codexstats.Session{CacheHistory: []codexstats.CacheSample{{Cached: ratio, Input: 100000}}}}
		minV, maxV := v.axis()
		if minV < 0 || maxV > 100 || minV >= maxV || v.point(0).value < minV || v.point(0).value > maxV {
			t.Fatalf("常量坐标出错 %v %v", minV, maxV)
		}
	}
	for _, dpi := range []int{96, 120, 144, 192} {
		a := newDesktop(dpi)
		a.page = overview
		a.inspect = &metricView{tab: idSpeedTab, task: metricFixture(time.Now())}
		for i := 0; i < 60; i++ {
			x := a.px(pointX(i, 60)) - a.px(controls[idTrend].bounds.x)
			a.chartPointer(uintptr(x), false)
			if a.inspect.cursor != i {
				t.Fatalf("%d DPI 第 %d 个点映射为 %d", dpi, i, a.inspect.cursor)
			}
		}
	}
}

func TestLocalSpeedSurfaces(t *testing.T) {
	a := newDesktop(96)
	a.page = overview
	now := time.Now()
	task := metricFixture(now)
	task.TPSHeld = true
	a.setSessions([]codexstats.Session{task}, "运行中", nil)
	a.fast.card, a.fast.dial = true, true
	v := a.floatReading()
	if v.centerTPS() != "72" {
		t.Fatal("悬浮窗圆心只能显示整数")
	}
	for _, text := range []string{a.label(idSpeed), v.label()} {
		if !strings.Contains(text, "~72.4 TPS") || !strings.Contains(text, "保持上次值") ||
			!strings.Contains(text, "已发送 Fast 请求") || strings.Contains(text, "FAST") {
			t.Fatalf("加速与本地保持状态没有独立显示 %q", text)
		}
	}

	// 新一轮仍有可供回看的旧历史，不能将上一轮末值显示为本轮速度。
	task.StartedAt = now
	task.Snapshot = codexstats.Snapshot{Status: "运行中"}
	a.setSessions([]codexstats.Session{task}, "运行中", nil)
	if text := a.label(idSpeed); !strings.Contains(text, "—，等待本轮计时和用量") || strings.Contains(text, "72.4") || a.floatReading().centerTPS() != "—" {
		t.Fatalf("未收到本轮有效记录时不应显示历史速度 %q", text)
	}
	a.openMetric(idSpeedTab)
	if text := a.inspect.sampleInfo(); !strings.Contains(text, "历史读数") || !strings.Contains(text, "72.4 TPS") {
		t.Fatalf("前轮结果只能作为历史读数 %q", text)
	}
	task.Status = "最近完成"
	if m := speedMetric(task.Snapshot); m.value != "—" || !strings.Contains(m.caption, "不足") {
		t.Fatalf("缺少可信计时的已完成轮次不能借用历史速度 %+v", m)
	}
}

func exerciseMetricWindow(t *testing.T, click func(int)) {
	t.Helper()
	// 通过原生按钮触发点击并接收 BN_CLICKED，测试主窗口始终隐藏。
	button := func(id int) { sendMessage.Call(app.handles[id], 0x00f5, 0, 0) } // BM_CLICK
	click(idSessionRow + 1)
	button(idStats)
	if !app.shown(idBreakdown) || app.shown(idQuery) || !strings.Contains(readText(app.handles[idBreakdown], 1024), "#00000002") {
		t.Fatal("上下文按钮未打开该任务的分类页")
	}
	click(idSpeedTab)
	text := func() string { return readText(app.handles[idTrend], 1024) }
	if !strings.Contains(text(), "平均速度 93.6 TPS") || !strings.Contains(text(), "峰值速度 109.0 TPS") || !strings.Contains(text(), "谷值速度 78.2 TPS") || !strings.Contains(text(), "本轮生成中") {
		t.Fatalf("速度摘要应含上一轮终值与当前轮的一条实时读数，实际为 %q", text())
	}
	if readText(app.handles[idBreakdown], 1024) != "" {
		t.Fatal("隐藏的分类控件仍然含有读数")
	}
	pointer := func(i int, m uint32) {
		x := app.px(pointX(i, 2)) - app.px(controls[idTrend].bounds.x)
		app.intercept(winMsg{Window: app.handles[idTrend], Message: m, LParam: uintptr(x)})
	}
	pointer(0, wmMouseMove)
	if !strings.Contains(text(), "第 1 / 2 轮") || !strings.Contains(text(), "历史读数") || !strings.Contains(text(), "109.0 TPS") {
		t.Fatal("悬停没有显示首个样本")
	}
	pointer(0, wmLButtonDown)
	button(idTrend)
	pointer(1, wmMouseMove)
	if !app.inspect.locked || app.inspect.cursor != 0 {
		t.Fatal("点击锁定的点不应随移动而切换")
	}
	pointer(0, wmLButtonDown)
	button(idTrend)
	if app.inspect.locked {
		t.Fatal("再次点击同一位置应解除锁定")
	}
	if !app.intercept(winMsg{Window: app.handles[idTrend], Message: wmKeyDown, WParam: 39}) || app.inspect.cursor != 1 {
		t.Fatal("右方向键未切换样本")
	}
	click(idRange20)
	if !app.inspect.short || app.inspect.locked {
		t.Fatal("切换范围应解除原来的锁定")
	}
	button(idRange60)
	if app.inspect.short {
		t.Fatal("不能重新切换为最近 60 次")
	}
	click(idMetricBack)
	button(idCache)
	if !strings.Contains(text(), "96.00%") || !strings.Contains(text(), "192 / 200") {
		t.Fatal("缓存详情缺少命中数和输入总量")
	}
	pointer(0, wmMouseMove)
	if !strings.Contains(text(), "63.50%") || !strings.Contains(text(), "127 / 200") {
		t.Fatal("缓存趋势悬停无法读取先前的请求")
	}
	click(idContextTab)
	app.intercept(winMsg{Window: app.handles[idTrend], Message: wmMouseLeave})
	if text() != "" {
		t.Fatal("迟到的鼠标离开事件填回了隐藏历史数据")
	}
	click(idMetricBack)
	button(idSpeed)
	if !app.shown(idTrend) || !strings.Contains(text(), "78.2 TPS") {
		t.Fatal("直接点击速度按钮未显示历史曲线")
	}
	app.intercept(winMsg{Window: app.handles[idTrend], Message: wmKeyDown, WParam: 27})
	if app.inspect != nil || text() != "" || !app.shown(idStats) {
		t.Fatal("退出指标后应返回原会话并清理隐藏控件")
	}
	click(idSessionBack)
	if !app.fullList() || app.sessionPage != 0 {
		t.Fatal("指标展开过程改变了原分页")
	}
}
