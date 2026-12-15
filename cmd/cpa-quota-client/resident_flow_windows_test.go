//go:build windows

package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
	"golang.org/x/sys/windows"
)

// 用专属子进程隔离窗口类与 WM_QUIT，避免影响其他测试或运行中的正式程序。
// Shell 注册和退出选择始终由本用例接管，不读写用户配置，仅连接回环测试服务。
func TestResidentFlow(t *testing.T) {
	if os.Getenv("CPA_CLIENT_SMOKE") != "1" {
		t.Skip("设置 CPA_CLIENT_SMOKE=1 以验证托盘和悬浮窗")
	}
	if os.Getenv("CPA_RESIDENT_FLOW_CHILD") != "1" {
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestResidentFlow$", "-test.count=1", "-test.v")
		cmd.Env = append(os.Environ(), "CPA_RESIDENT_FLOW_CHILD=1")
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("驻留窗口回归失败：%v\n%s", err, out)
		}
		t.Logf("%s", out)
		return
	}
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	now := time.Now().UTC()
	dir := filepath.Join(home, "sessions", now.Format("2006/01/02"))
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	first := startFlowTask(t, dir, 0, now.Add(-time.Minute), false)
	second := startFlowTask(t, dir, 1, now.Add(-45*time.Second), false)

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	restore := residentDesktop(t)
	isolated := restore != nil
	if isolated {
		defer restore()
	}
	token, ok := startGraphics()
	if !ok {
		t.Fatal("无法初始化图形组件")
	}
	defer stopGraphics.Call(token)
	app = newDesktop(96)
	defer app.freeFonts()
	choice := closeCancel
	var asks, adds, removes int
	var allow, reenter bool
	app.tray.notify = func(op uint32) bool {
		switch op {
		case trayAdd:
			adds++
			return allow
		case trayRemove:
			removes++
		}
		return true
	}
	app.tray.ask = func() closeChoice {
		asks++
		if reenter {
			reenter = false
			sendMessage.Call(app.hwnd, wmClose, 0, 0)
		}
		return choice
	}
	if !app.create() {
		t.Fatal("无法创建测试主窗")
	}
	h := app.hwnd
	defer func() {
		if !app.tray.disposed {
			destroyWindow.Call(h)
		}
	}()
	app.changePage(overview, "")
	visible := func(hwnd uintptr) bool {
		shown, _, _ := isWindowVisible.Call(hwnd)
		return shown != 0
	}
	if visible(h) || app.shouldSample() || app.ensureTray() || app.tray.ready {
		t.Fatal("未注册图标时不能误判可收起")
	}
	choice = closeToTray
	sendMessage.Call(h, wmClose, 0, 0)
	if app.tray.hidden || app.tray.ready || app.hint == "" || asks != 1 {
		t.Fatal("托盘不可用时不能隐藏窗口或静默忽略失败")
	}
	allow = true
	if !app.ensureTray() || !app.ensureTray() || adds != 3 || !app.tray.ready {
		t.Fatal("图标注册应可重试，已注册后不重复添加")
	}

	// 取消后仍需再次询问，模态选择期间的重复关闭不能产生第二个提示。
	choice, reenter = closeCancel, true
	sendMessage.Call(h, wmClose, 0, 0)
	app.intercept(winMsg{Window: h, Message: wmKeyDown, WParam: 27})
	if asks != 3 || app.tray.hidden || app.tray.disposed {
		t.Fatal("标题栏和 Esc 仍应询问并允许取消")
	}
	if v, _, _ := sendMessage.Call(h, wmQueryEndSession, 0, 0); v == 0 {
		t.Fatal("系统询问结束会话不应被阻止")
	}
	sendMessage.Call(h, wmEndSession, 0, 0)
	if asks != 3 || app.tray.disposed {
		t.Fatal("系统取消关机不应退出或弹窗")
	}
	if isolated {
		app.trayCommand(trayOpen)
		residentDrain(t)
		if !visible(h) || !app.panelVisible() {
			t.Fatal("托盘菜单未恢复主窗")
		}
	}
	choice = closeToTray
	sendMessage.Call(h, 0x0112, 0xf060, 0) // WM_SYSCOMMAND / SC_CLOSE
	if asks != 4 || !app.tray.hidden || visible(h) || app.shouldSample() {
		t.Fatal("关闭选择收起后应常驻且暂停采样")
	}
	if taskbarCreated == 0 {
		t.Fatal("未注册任务栏重建事件")
	}
	sendMessage.Call(h, uintptr(taskbarCreated), 0, 0)
	if !app.tray.ready || adds != 4 || !app.tray.hidden || visible(h) {
		t.Fatal("任务栏重建后应重新注册图标并维持收起状态")
	}

	// 模拟跟随进程的关闭和重开，不访问用户正在使用的应用。
	app.following = true
	app.cfg.APIKey = "test-only"
	ctx, _, _ := app.request.begin()
	app.applyHostState(false)
	app.applyHostState(true)
	if visible(h) || !app.tray.hidden || app.cfg.APIKey != "" || ctx.Err() == nil {
		t.Fatal("跟随退出应清除临时凭据及在途请求，重开不可覆盖用户手动收起")
	}
	if isolated {
		// 在隔离桌面模拟 Shell 重启后暂时不可用，不能让程序失去入口。
		allow = false
		sendMessage.Call(h, uintptr(taskbarCreated), 0, 0)
		residentDrain(t)
		if app.tray.ready || app.tray.hidden || !visible(h) {
			t.Fatal("任务栏重建失败时应恢复主窗口")
		}
		allow = true
		sendMessage.Call(h, wmTimer, statsTimer, 0)
		residentDrain(t)
		if !app.tray.ready {
			t.Fatal("定时重试未能恢复图标")
		}
		sendMessage.Call(h, wmClose, 0, 0)
		if visible(h) {
			t.Fatal("图标恢复后应可以再次收起")
		}
		app.trayCommand(trayToggleFloat)
		if !visible(app.float.hwnd) {
			t.Fatal("托盘菜单未打开悬浮窗")
		}
	} else {
		// 受限环境中保留隐藏窗口，只模拟浮窗处于开启状态。
		if !app.createFloat() {
			t.Fatal("隐藏悬浮窗创建失败")
		}
		app.float.shown = true
		app.refreshFloat()
	}
	f := app.float.hwnd
	if !app.shouldSample() || visible(h) || !app.floatVisible() {
		t.Fatal("仅悬浮窗开启时应保持采样并让主窗隐藏")
	}
	sendMessage.Call(h, wmTimer, statsTimer, 0)
	residentDrain(t)
	if len(app.sessions) != 2 {
		t.Fatal("悬浮窗未独立读到两个活动任务")
	}
	exerciseResidentGauge(t, isolated)
	second.finish(t, now, "task_complete")
	sendMessage.Call(h, wmTimer, statsTimer, 0)
	residentDrain(t)
	if app.float.currentID != "00000001" {
		t.Fatal("所选任务结束后悬浮窗未切换到剩余任务")
	}
	if isolated {
		sendMessage.Call(f, 0x00a0, floatCaption, 0) // WM_NCMOUSEMOVE
		checkResidentLabel(t, app.float.hint, "#00000001", "65.5 TPS", "62.5%", "33.1%")
	}
	sendMessage.Call(h, wmTimer, statsTimer, 0)
	app.trayCommand(trayToggleFloat)
	residentDrain(t)
	sendMessage.Call(h, wmTimer, statsTimer, 0)
	if app.shouldSample() || app.sampling || visible(f) || app.floatVisible() || app.float.hintShown || visible(app.float.hint) || strings.Contains(readText(f, 512), "TPS") {
		t.Fatal("关闭悬浮窗后应暂停采样并清除旧读数")
	}
	if isolated {
		sendMessage.Call(h, wmTray, 0, uintptr(trayID<<16|0x400)) // NIN_SELECT
		residentDrain(t)
		if !visible(h) || app.tray.hidden || !app.following {
			t.Fatal("托盘激活应恢复主窗口并保留跟随设置")
		}
		sendMessage.Call(h, wmCommand, idPrices, app.handles[idPrices])
		sendMessage.Call(app.handles[idFloat], 0x00f5, 0, 0) // BM_CLICK
		residentDrain(t)
		if !visible(app.float.hwnd) || !app.floatVisible() || app.panelVisible() || !app.shouldSample() {
			t.Fatal("主窗的悬浮开关未创建可见悬浮窗")
		}
		sendMessage.Call(app.float.hwnd, wmClose, 0, 0)
		if app.shouldSample() || app.floatVisible() || !visible(h) {
			t.Fatal("只关闭悬浮窗应保留主窗口")
		}
		app.trayCommand(trayToggleFloat)
		residentDrain(t)
		sendMessage.Call(h, wmClose, 0, 0)
		if visible(h) || !visible(app.float.hwnd) || !app.shouldSample() {
			t.Fatal("主窗收起不应中断悬浮窗")
		}
		sendMessage.Call(app.float.hwnd, 0x0203, 0, 0) // WM_LBUTTONDBLCLK
		residentDrain(t)
		if !visible(h) || app.tray.hidden || !app.following {
			t.Fatal("双击应恢复主窗口并保留跟随设置")
		}
		sendMessage.Call(h, wmAppReveal, 0, 0)
		residentDrain(t)
		if app.following || !visible(h) {
			t.Fatal("再次启动应恢复独立窗口")
		}
		exerciseFastDelivery(t, first)
		exerciseFloatRecovery(t)
	}
	choice = closeCancel // 弹窗若意外触发，会取消退出而不是让测试通过。
	before := asks
	ctx, _, _ = app.request.begin()
	f = app.float.hwnd
	hint := app.float.hint
	menus := 0
	app.tray.track = func(uintptr, int32, int32) int {
		menus++
		return trayExit
	}
	sendMessage.Call(f, 0x0205, 0, 0) // WM_RBUTTONUP：通过悬浮窗的实际菜单入口退出。
	if menus != 1 || asks != before || !app.tray.disposed || removes != 1 || app.float.hwnd != 0 || ctx.Err() == nil {
		t.Fatal("悬浮窗菜单直接退出应释放窗口、图标和请求，不应询问")
	}
	for _, hwnd := range []uintptr{h, f, hint} {
		if live, _, _ := user32.NewProc("IsWindow").Call(hwnd); live != 0 {
			t.Fatal("完全退出后仍有窗口未销毁")
		}
	}
	select {
	case <-app.done:
	default:
		t.Fatal("退出后未通知后台采样结束")
	}
}

// 在独立桌面销毁后重建实际分层窗口，验证拖动与显隐均可跨窗口生命周期恢复。
func exerciseFloatRecovery(t *testing.T) {
	t.Helper()
	var saved quotaclient.FloatSettings
	writes := 0
	save := func(s quotaclient.FloatSettings) error {
		writes++
		saved = s
		return nil
	}
	bounds := func() windows.Rect {
		t.Helper()
		var r windows.Rect
		if ok, _, _ := floatBounds.Call(app.float.hwnd, uintptr(unsafe.Pointer(&r))); ok == 0 {
			t.Fatal("无法读取仪表坐标")
		}
		return r
	}
	restart := func() {
		t.Helper()
		app.destroyFloat()
		app.float = floatWindow{}
		app.restoreFloatState(saved, save)
	}
	restart()
	if app.floatVisible() || writes != 0 {
		t.Fatal("首次启动应关闭，不应写偏好")
	}
	app.trayCommand(trayToggleFloat)
	residentDrain(t)
	if !saved.Visible || saved.Window != bounds() || writes != 1 {
		t.Fatal("手动打开后未保存开关或位置")
	}
	// 只在拖动结束落盘，鼠标移动中不反复写入。
	sendMessage.Call(app.float.hwnd, 0x0231, 0, 0)
	x, y := saved.Work.Left+13, saved.Work.Top+21
	setWindowPos.Call(app.float.hwnd, 0, uintptr(x), uintptr(y), 0, 0, 0x15)
	if writes != 1 {
		t.Fatal("拖动过程不应写偏好")
	}
	sendMessage.Call(app.float.hwnd, 0x0232, 0, 0)
	moved := bounds()
	if moved.Left != x || moved.Top != y || saved.Window != moved || writes != 2 {
		t.Fatal("拖动完成未记住坐标")
	}
	restart()
	if !app.floatVisible() || bounds() != moved || writes != 2 || readText(app.handles[idFloat], 64) != "关闭悬浮窗" {
		t.Fatal("已开启的仪表应按上次位置自动恢复，销毁或恢复不应改写设置")
	}
	sendMessage.Call(app.float.hwnd, wmClose, 0, 0)
	if saved.Visible || saved.Window != moved || writes != 3 {
		t.Fatal("手动关闭不应遗忘坐标")
	}
	restart()
	if app.floatVisible() || writes != 3 {
		t.Fatal("上次关闭的仪表不应自动开启")
	}
	app.trayCommand(trayToggleFloat)
	residentDrain(t)
	if !app.floatVisible() || bounds() != moved || writes != 4 {
		t.Fatal("重开后未恢复原坐标")
	}
	// 保留最后的提示窗清理验证，同时禁止完全退出时覆盖用户的开启选择。
	sendMessage.Call(app.float.hwnd, 0x00a0, floatCaption, 0)
	if app.float.hint == 0 {
		t.Fatal("恢复后未能创建详情提示窗")
	}
	app.float.persist = func(quotaclient.FloatSettings) error {
		t.Error("退出程序不应写入关闭状态")
		return nil
	}
}

func checkResidentLabel(t *testing.T, hwnd uintptr, terms ...string) {
	t.Helper()
	label := readText(hwnd, 512)
	for _, term := range terms {
		if !strings.Contains(label, term) {
			t.Fatalf("原生控件缺少该会话的读数 %q：%s", term, label)
		}
	}
}

func exerciseResidentGauge(t *testing.T, isolated bool) {
	t.Helper()
	h := app.float.hwnd
	// 以实际像素位置验证中心、外环和透明区，不能直接调用内部切换函数。
	var bounds windows.Rect
	if ok, _, _ := floatBounds.Call(h, uintptr(unsafe.Pointer(&bounds))); ok == 0 {
		t.Fatal("无法读取悬浮窗位置")
	}
	point := func(x, y int32) uintptr { return uintptr(uint16(x)) | uintptr(uint16(y))<<16 }
	midX, midY := (bounds.Right-bounds.Left)/2, (bounds.Bottom-bounds.Top)/2
	center := point(midX, midY)
	if bounds.Right-bounds.Left != int32(app.px(70)) || bounds.Bottom-bounds.Top != int32(app.px(70)) {
		t.Fatalf("悬浮窗应为含阴影的 70×70 DIP：%+v", bounds)
	}
	edge := point(bounds.Left+midX, bounds.Top+int32(app.px(floatInset+7)))
	for _, test := range []struct{ at, want uintptr }{
		{point(bounds.Left+midX, bounds.Top+midY), floatClient},
		{edge, floatCaption},
		{point(bounds.Left, bounds.Top), ^uintptr(0)},
	} {
		if hit, _, _ := sendMessage.Call(h, floatHitTest, 0, test.at); hit != test.want {
			t.Fatalf("仪表命中应为 %d，实际 %d", test.want, hit)
		}
	}
	if activation, _, _ := sendMessage.Call(h, 0x0021, 0, 0); activation != 3 {
		t.Fatal("悬浮窗不得抢占前台焦点")
	}
	if isolated {
		sendMessage.Call(h, 0x00a0, floatCaption, edge) // WM_NCMOUSEMOVE
		if !app.float.hintShown {
			t.Fatal("悬停在外环时没有显示详细信息")
		}
		sendMessage.Call(h, 0x02a2, 0, 0) // WM_NCMOUSELEAVE
		if app.float.hintShown {
			t.Fatal("离开外环后详细信息未隐藏")
		}
		sendMessage.Call(h, wmMouseMove, 0, center)
		if shown, _, _ := isWindowVisible.Call(app.float.hint); shown == 0 {
			t.Fatal("悬停在中心时未显示信息窗")
		}
		checkResidentLabel(t, app.float.hint, "#00000001", "65.5 TPS", "62.5%", "33.1%")
	}
	sendMessage.Call(h, wmLButtonDown, 1, center)
	sendMessage.Call(h, 0x0202, 0, center) // WM_LBUTTONUP
	if app.float.currentID != "00000002" {
		t.Fatal("点击 TPS 未切换到第二个会话")
	}
	checkResidentLabel(t, h, "#00000002", "66.5 TPS", "63.5%", "33.3%")
	if isolated {
		checkResidentLabel(t, app.float.hint, "#00000002", "66.5 TPS", "63.5%", "33.3%")
		sendMessage.Call(h, wmMouseLeave, 0, 0)
		if shown, _, _ := isWindowVisible.Call(app.float.hint); app.float.hintShown || shown != 0 {
			t.Fatal("离开中心后信息窗口仍可见")
		}
	}
}

// 此线程只能创建窗口，未申请切换用户输入桌面的权限。桌面受限时，
// 退回完全隐藏的原生控件流程，不在当前用户桌面执行显示操作。
func residentDesktop(t *testing.T) func() {
	t.Helper()
	old, _, _ := user32.NewProc("GetThreadDesktop").Call(uintptr(windows.GetCurrentThreadId()))
	if old == 0 {
		t.Log("无法确认初始桌面，使用隐藏模式")
		return nil
	}
	name := wide(fmt.Sprintf("CPAQuota.Test.%d.%d", os.Getpid(), time.Now().UnixNano()))
	const access = 0x0001 | 0x0002 | 0x0004 | 0x0080 // READOBJECTS | CREATEWINDOW | CREATEMENU | WRITEOBJECTS
	desk, _, err := user32.NewProc("CreateDesktopW").Call(uintptr(unsafe.Pointer(name)), 0, 0, 0, access, 0)
	if desk == 0 {
		t.Logf("无法创建隔离测试桌面，使用隐藏模式：%v", err)
		return nil
	}
	set := user32.NewProc("SetThreadDesktop")
	closeDesk := user32.NewProc("CloseDesktop")
	if ok, _, _ := set.Call(desk); ok == 0 {
		closeDesk.Call(desk)
		t.Log("线程不支持隔离测试桌面，使用隐藏模式")
		return nil
	}
	t.Log("使用独立的非交互测试桌面验证窗口显示和恢复")
	return func() {
		set.Call(old)
		closeDesk.Call(desk)
	}
}

// 只分派本进程定向发来的统计消息，避开用户输入和其他进程消息。
func residentDrain(t *testing.T) {
	t.Helper()
	peek := user32.NewProc("PeekMessageW")
	deadline := time.Now().Add(5 * time.Second)
	for app.sampling {
		var m winMsg
		if ok, _, _ := peek.Call(uintptr(unsafe.Pointer(&m)), app.hwnd, wmAppStats, wmAppStats, 1); ok != 0 {
			dispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
			continue
		}
		if time.Now().After(deadline) {
			t.Fatal("等候本地采样消息超时")
		}
		time.Sleep(time.Millisecond)
	}
}
