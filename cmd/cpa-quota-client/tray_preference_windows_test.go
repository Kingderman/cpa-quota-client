package main

import (
	"errors"
	"runtime"
	"testing"
	"unsafe"
)

// 创建独立、不显示的窗口，验证关闭行为。所有偏好与托盘写入均定向到测试桩。
func TestClosePreferenceActions(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	isWindow := user32.NewProc("IsWindow")
	live := func(h uintptr) bool { v, _, _ := isWindow.Call(h); return v != 0 }
	for _, tc := range []struct {
		name                                 string
		mode, choice                         closeChoice
		remember, explicit, noTray, writeErr bool
		ask, write, hide, exit               bool
	}{
		{name: "取消不记忆", choice: closeCancel, remember: true, ask: true},
		{name: "单次收起", choice: closeToTray, ask: true, hide: true},
		{name: "单次退出", choice: closeExit, ask: true, exit: true},
		{name: "记住收起", choice: closeToTray, remember: true, ask: true, write: true, hide: true},
		{name: "记住退出", choice: closeExit, remember: true, ask: true, write: true, exit: true},
		{name: "默认收起", mode: closeToTray, hide: true},
		{name: "默认退出", mode: closeExit, exit: true},
		{name: "菜单退出跳过每次询问", mode: closeAsk, explicit: true, exit: true},
		{name: "菜单退出跳过默认收起", mode: closeToTray, explicit: true, exit: true},
		{name: "菜单退出不保存关闭偏好", mode: closeExit, explicit: true, exit: true},
		{name: "托盘失效后可退出", mode: closeToTray, noTray: true, choice: closeExit, ask: true, exit: true},
		{name: "托盘失效不记忆", choice: closeToTray, noTray: true, remember: true, ask: true},
		{name: "偏好写入失败", choice: closeToTray, remember: true, writeErr: true, ask: true, write: true, hide: true},
		{name: "无效设置", mode: closeChoice(999), choice: closeCancel, ask: true},
	} {
		a := newDesktop(96)
		a.hwnd, _, _ = createWindow.Call(0, uintptr(unsafe.Pointer(wide("STATIC"))), 0, 0x80000000, 0, 0, 1, 1, 0, 0, 0, 0)
		if a.hwnd == 0 {
			t.Fatal("创建独立隐藏窗口失败")
		}
		a.tray.defaultClose = tc.mode
		a.tray.notify = func(uint32) bool { return !tc.noTray }
		var asked, saved int
		a.tray.ask = func() closeChoice {
			asked++
			a.tray.rememberClose = tc.remember
			return tc.choice
		}
		a.tray.persist = func(v closeChoice) error {
			saved++
			if v != tc.choice {
				t.Errorf("%s 保存了错误选项", tc.name)
			}
			if tc.writeErr {
				return errors.New("测试写入失败")
			}
			return nil
		}
		if tc.explicit {
			a.trayCommand(trayExit)
		} else {
			a.requestClose()
		}
		exited := !live(a.hwnd)
		if !exited {
			destroyWindow.Call(a.hwnd)
		}
		if (asked == 1) != tc.ask || asked > 1 || (saved == 1) != tc.write || saved > 1 ||
			a.tray.hidden != tc.hide || exited != tc.exit || a.tray.rememberClose || a.tray.asking {
			t.Errorf("%s 询问 %d 次，保存 %d 次，收起 %t，退出 %t", tc.name, asked, saved, a.tray.hidden, exited)
		}
		want := tc.mode
		if tc.write && !tc.writeErr {
			want = tc.choice
		}
		if a.tray.defaultClose != want || (tc.writeErr && a.hint == "") {
			t.Errorf("%s 记忆状态或错误提示不正确", tc.name)
		}
	}
}
