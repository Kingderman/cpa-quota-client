package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"image"
	"net/http"
	"net/http/httptest"
	"runtime"
	"testing"
	"time"
	"unsafe"

	"github.com/Kingderman/cpa-quota-client/internal/codexstats"
	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
)

// 只由独立非交互测试桌面调用。通过真实 WM_APP 消息交付模拟服务的回执，
// 验证采样、请求、动画及正常还原全链路，避免只验证绘图开关。
func exerciseFastDelivery(t *testing.T, task flowTask) {
	t.Helper()
	const responseID = "resp_fast_demo_0001"
	hash := sha256.Sum256([]byte(responseID))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.RequestURI != "/v0/resource/plugins/cpa-usage-manager/fast-status" ||
			r.Header.Get("X-CPA-Fast-Receipt") != "outbound-v1" {
			t.Error("意外请求")
			w.WriteHeader(http.StatusNotFound)
			return
		}
		fmt.Fprintf(w, `{"items":[{"response_hash":"%x","outbound_service_tier":"priority","response_service_tier":"default","remaining_ms":10000}]}`, hash)
	}))
	defer server.Close()
	a := app
	old, cfg := metricMotionEnabled, a.cfg
	enabled := true
	metricMotionEnabled = func() bool { return enabled }
	a.initFastStatus()
	a.cfg = quotaclient.Settings{ServerURL: server.URL, APIKey: "cum-synthetic-only"}
	defer func() {
		a.clearFastStatus()
		a.fastStatus = fastStatus{}
		a.isFast = nil
		a.cfg, metricMotionEnabled = cfg, old
	}()
	// 前面的跟随模式退出已清除了旧 Key，只有之后的新响应才能验收。
	ts := time.Now().UTC()
	task.modelTime(t, "Reasoning", ts.Add(-time.Millisecond), 2*time.Second)
	task.append(t, ts, "token_usage_record", fmt.Sprintf(`{"turn_id":%q,"response_id":%q,"usage":{"input_tokens":201,"output_tokens":131,"total_tokens":332},"turn_token_usage":{"output_tokens":262},"thread_token_usage":{"output_tokens":371}}`, task.turn, responseID))
	a.changePage(overview, "")
	residentDrain(t)
	if len(a.fastStatus.targets) != 1 {
		t.Fatal("新响应未进入待确认集合")
	}
	if a.fast.running || a.fast.card || a.fast.dial {
		t.Fatal("收到匹配的回执前不应启动特效")
	}
	peek := user32.NewProc("PeekMessageW")
	until := time.Now().Add(5 * time.Second)
	for !a.fast.running {
		var m winMsg
		p := uintptr(unsafe.Pointer(&m))
		if ok, _, _ := peek.Call(p, a.hwnd, wmAppFastStatus, wmAppFastStatus, 1); ok != 0 {
			dispatchMessage.Call(p)
		}
		if time.Now().After(until) {
			t.Fatal("回环回执未触发原生 Fast 动效")
		}
		time.Sleep(time.Millisecond)
	}
	if !a.fast.card || !a.fast.dial {
		t.Fatal("主窗和仪表未同时响应确认")
	}
	checkResidentLabel(t, a.handles[idSpeed], "已发送 Fast 请求", "本轮生成中", "65.5 TPS")
	sendMessage.Call(a.hwnd, wmTimer, fastTimer, 0)
	if a.fast.seconds <= 0 {
		t.Fatal("未推进动画相位")
	}
	enabled = false
	sendMessage.Call(a.hwnd, 0x001a, 0, 0)
	a.command(idSpeed, 0)
	if a.fast.running || !a.fast.detail || !a.fast.dial {
		t.Fatal("关闭动画只保留确认样式")
	}
	a.command(idMetricBack, 0)
	enabled = true
	sendMessage.Call(a.hwnd, 0x001a, 0, 0)
	a.changePage(prices, "")
	if !a.fast.running || a.fast.card || a.fast.detail || !a.fast.dial {
		t.Fatal("切页后只应继续绘制可见仪表")
	}
	a.setFloatVisible(false)
	if a.fast != (fastMotion{}) {
		t.Fatal("主卡和仪表都不可见时应关闭动效定时器")
	}
	a.setFloatVisible(true)
	residentDrain(t)
	if !a.fast.dial || !a.fast.running {
		t.Fatal("重新打开仪表应恢复有效回执")
	}
	task.append(t, ts.Add(time.Millisecond), "event_msg", fmt.Sprintf(`{"type":"item_started","turn_id":%q,"item":{"type":"AgentMessage"}}`, task.turn))
	a.sample()
	residentDrain(t)
	if a.fast != (fastMotion{}) {
		t.Fatal("下一次响应开始后必须撤销旧回执")
	}
}

func confirmFastTask(a *desktop, selected codexstats.Session, until time.Time) {
	a.isFast = func(item codexstats.Session, now time.Time) bool {
		return item.ID == selected.ID && item.StartedAt.Equal(selected.StartedAt) && now.Before(until)
	}
}

func TestFastTargetsFollowTask(t *testing.T) {
	now := time.Now()
	a := newDesktop(96)
	a.page = overview
	items := exampleSessions(now, 6)
	a.sessions = items
	none := fastTargets{}
	if a.fastSurfaces(now, true, true) != none {
		t.Fatal("未确认时出现了速度特效")
	}
	confirmFastTask(a, items[1], now.Add(time.Second))
	a.floatSelect(items[1])
	want := fastTargets{dial: true}
	want.rows[1] = true
	if a.fastSurfaces(now, true, true) != want {
		t.Fatal("列表混用了其他任务的状态")
	}
	a.pageBy(1)
	if a.fastSurfaces(now, true, false) != none {
		t.Fatal("翻页后还在绘制第一页面的数据")
	}
	a.pageBy(-1)
	a.openSession(1)
	if a.fastSurfaces(now, true, true) != (fastTargets{card: true, dial: true}) {
		t.Fatal("当前选中任务应展示特效")
	}
	a.openMetric(idSpeedTab)
	a.nextFloatSession()
	if a.fastSurfaces(now, true, true) != (fastTargets{detail: true}) {
		t.Fatal("独立切换悬浮窗后影响了历史页")
	}
	a.openMetric(idCacheTab)
	if a.fastSurfaces(now, true, true) != none {
		t.Fatal("缓存页面不应绘制速度特效")
	}
	a.inspect = nil
	a.sessions = nil
	a.recent = &items[1]
	if a.fastSurfaces(now, true, true) != (fastTargets{card: true, dial: true}) {
		t.Fatal("最近完成的确认在有效时间内应可见")
	}
	if a.fastSurfaces(now.Add(time.Second), true, true) != none {
		t.Fatal("确认过期后仍在显示")
	}
	newTurn := items[1]
	newTurn.StartedAt = now
	a.sessions = []codexstats.Session{newTurn}
	if a.fastSurfaces(now, true, true) != none {
		t.Fatal("同会话不同轮次不可沿用已确认状态")
	}
}

func TestFastClockLifecycle(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	old := metricMotionEnabled
	defer func() { metricMotionEnabled = old }()
	enabled := true
	metricMotionEnabled = func() bool { return enabled }
	a := metricPreviewDesktop(96)
	// 独立隐藏窗口只提供真实 HWND，避免给线程本身注册定时器。
	a.hwnd, _, _ = createWindow.Call(0, uintptr(unsafe.Pointer(wide("STATIC"))), 0, 0x80000000, 0, 0, 1, 1, 0, 0, 0, 0)
	if a.hwnd == 0 {
		t.Fatal("无法创建测试窗口")
	}
	defer destroyWindow.Call(a.hwnd)
	defer a.stopFastMotion()
	now := time.Now()
	confirmFastTask(a, a.sessions[0], now.Add(2*time.Second))
	a.animateFast(now, true, false)
	if !a.fast.running || !a.fast.card {
		t.Fatal("命中后未启动定时器")
	}
	a.animateFast(now.Add(550*time.Millisecond), true, true)
	if a.fast.seconds != .55 {
		t.Fatal("延迟帧未按单调时钟定位")
	}
	enabled = false
	a.animateFast(now.Add(time.Second), true, false)
	if !a.fast.card || a.fast.running {
		t.Fatal("关闭系统动画后只应留静态标记")
	}
	enabled = true
	a.animateFast(now.Add(time.Second), true, false)
	if !a.fast.running {
		t.Fatal("系统动画重新启用后未恢复")
	}
	a.syncFastMotion(now.Add(time.Second))
	if a.fast != (fastMotion{}) {
		t.Fatal("无可见目标时定时器未停止")
	}
	a.animateFast(now.Add(time.Second), true, false)
	a.animateFast(now.Add(2*time.Second), true, true)
	if a.fast != (fastMotion{}) {
		t.Fatal("服务端状态过期后特效未清理")
	}
	confirmFastTask(a, a.sessions[0], now.Add(5*time.Second))
	a.inspect = &metricView{task: a.sessions[0], tab: idSpeedTab, status: "运行中"}
	a.animateFast(now.Add(3*time.Second), true, false)
	if !a.fast.detail || a.fast.running {
		t.Fatal("只有详情页可见时应保留静态闪电并停止定时器")
	}
}

func fastCardImage(t *testing.T, a *desktop) *image.RGBA {
	t.Helper()
	c := a.newCanvas(a.controlBounds(idSpeed))
	if c == nil {
		t.Fatal("创建位图失败")
	}
	defer c.close()
	c.drawControl(idSpeed, false, false)
	return previewImage(c)
}

func TestFastFrames(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, ok := startGraphics()
	if !ok {
		t.Fatal("无法启动 GDI+")
	}
	defer stopGraphics.Call(token)
	for _, dpi := range []int{96, 120, 144} {
		a := metricPreviewDesktop(dpi)
		plain := fastCardImage(t, a)
		a.fast.card = true
		lit := fastCardImage(t, a)
		// 只在原闪电区域取样。原图标中空，确认后内部与轮廓同为亮蓝。
		centerX, centerY := a.px(controls[idSpeed].bounds.x+29)-a.px(controls[idSpeed].bounds.x), a.px(155)-a.px(124)
		filled := 0
		for y := centerY - a.px(10); y <= centerY+a.px(10); y++ {
			for x := centerX - a.px(8); x <= centerX+a.px(8); x++ {
				p, q := plain.RGBAAt(x, y), lit.RGBAAt(x, y)
				if p.R == 255 && p.G == 255 && p.B == 255 && q.R == 8 && q.G == 102 && q.B == 228 {
					filled++
				}
			}
		}
		if filled < 6 {
			t.Fatalf("%d DPI 原位闪电没有实心填充，差异 %d", dpi, filled)
		}
		a.fast.seconds = .25
		if !bytes.Equal(lit.Pix, fastCardImage(t, a).Pix) {
			t.Fatal("静态标记不明确或仍有动画")
		}
		a.fast.running = true
		first := fastCardImage(t, a)
		a.fast.seconds += .16
		second := fastCardImage(t, a)
		if bytes.Equal(first.Pix, second.Pix) {
			t.Fatal("粒子未移动")
		}
		for y := 0; y < first.Rect.Dy(); y++ {
			k := first.Stride * y
			end := k + 4*a.px(105)
			if !bytes.Equal(first.Pix[k:end], second.Pix[k:end]) {
				t.Fatal("前景读数区受到干扰")
			}
		}
		a.stopFastMotion()
		if !bytes.Equal(plain.Pix, fastCardImage(t, a).Pix) {
			t.Fatal("结束后应恢复普通卡片")
		}
		a.freeFonts()
	}
}

func TestFastSessionBand(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, ok := startGraphics()
	if !ok {
		t.Fatal("无法启动 GDI+")
	}
	defer stopGraphics.Call(token)
	for _, dpi := range []int{96, 120, 144, 168, 192} {
		a := metricPreviewDesktop(dpi)
		a.fast.card, a.fast.running, a.fast.seconds = true, true, .35
		frame := fastSessionImage(t, a)
		parent := a.newCanvas(rect{0, 0, pageWidth, pageHeight})
		r := a.fastSessionArea()
		if parent == nil || !a.paintFastSession(parent.dc, r) {
			t.Fatal("概览局部重绘失败")
		}
		base := previewImage(parent)
		parent.close()
		// 顶行没有文字，横跨三个独立控件，应和父窗同一条渐变逐像素一致。
		start := base.PixOffset(int(r.Left), int(r.Top))
		if !bytes.Equal(frame.Pix[:frame.Stride], base.Pix[start:start+frame.Stride]) {
			t.Fatalf("%d DPI 会话背景在控件之间出现接缝", dpi)
		}
		for _, x := range []int{105, 270, 435, 597, 715} {
			p := frame.RGBAAt(a.px(x)-int(r.Left), 0)
			if p.B <= p.R || p.R < 210 {
				t.Fatalf("%d DPI 会话行在 %d 处未使用浅蓝底色", dpi, x)
			}
		}
		a.freeFonts()
	}
}

func TestFastCompactAndDial(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, ok := startGraphics()
	if !ok {
		t.Fatal("无法启动 GDI+")
	}
	defer stopGraphics.Call(token)
	for _, dpi := range []int{96, 120, 144, 168, 192} {
		a := metricPreviewDesktop(dpi)
		a.compact = true
		setAccount(a, 3680)
		a.fast.card, a.fast.dial = true, true
		for _, hover := range []int{0, idSpeed} {
			a.hover = hover
			frame := fastCardImage(t, a)
			w := frame.Rect.Dx()
			for _, side := range []int{0, w - 1} {
				// 取标题上方的空白行，悬停时也要平滑过渡到页面底色。
				edge := frame.RGBAAt(side, 0)
				mid := frame.RGBAAt((side+w/2)/2, 0)
				if edge.R != 255 || edge.G != 255 || edge.B != 255 || edge.R <= mid.R || mid.R <= frame.RGBAAt(w/2, 0).R {
					t.Fatalf("%d DPI 速度栏未向两侧渐隐，悬停控件 %d", dpi, hover)
				}
			}
		}
		a.hover = 0
		dial := func() []byte { return a.floatImage(t, a.floatReading(), false).Pix }
		still := dial()
		a.fast.seconds = .75
		if !bytes.Equal(still, dial()) {
			t.Fatalf("%d DPI 关闭动效后悬浮窗仍在变化", dpi)
		}
		a.fast.running = true
		first := dial()
		a.fast.seconds += .5
		if bytes.Equal(first, dial()) {
			t.Fatalf("%d DPI 悬浮窗没有动效", dpi)
		}
		a.fast.seconds += 3.5
		if !bytes.Equal(first, dial()) {
			t.Fatalf("%d DPI 波纹与流星未在四秒后回到同一相位", dpi)
		}
		for _, history := range [][]float64{nil, {72}, {72, 72}, {10, 100, 10, 72}} {
			a.sessions[0].History = history
			a.fast.seconds = .75
			frame := fastCardImage(t, a)
			a.fast.seconds += 4
			if !bytes.Equal(frame.Pix, fastCardImage(t, a).Pix) {
				t.Fatalf("%d DPI 星空循环不连续，样本数 %d", dpi, len(history))
			}
			a.fast.seconds += .5
			next := fastCardImage(t, a)
			if bytes.Equal(frame.Pix, next.Pix) {
				t.Fatalf("%d DPI 小窗背景没有动效", dpi)
			}
			// 固定采样后，整块折线区域和端点外圈都不应随背景闪动。
			left, right := a.px(188-4)-a.px(miniBounds[idSpeed].x), a.px(320+4)-a.px(miniBounds[idSpeed].x)
			for y := a.px(20 - 4); y < a.px(51+4); y++ {
				i, j := frame.PixOffset(left, y), frame.PixOffset(right, y)
				if !bytes.Equal(frame.Pix[i:j], next.Pix[i:j]) {
					t.Fatalf("%d DPI 折线区域有动画，样本数 %d", dpi, len(history))
				}
			}
			for _, x := range []int{5, miniBounds[idSpeed].w - 5} {
				p := frame.RGBAAt(a.px(x), frame.Rect.Dy()/2)
				if p.B <= p.R {
					t.Fatalf("%d DPI 蓝色背景未覆盖速度栏两端", dpi)
				}
			}
		}
		a.freeFonts()
	}
}
