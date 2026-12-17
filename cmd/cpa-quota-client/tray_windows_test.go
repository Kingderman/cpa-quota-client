package main

import (
	"os"
	"runtime"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestTrayABI(t *testing.T) {
	var d notifyIconData
	var f closeTemplate
	if unsafe.Sizeof(f) != 24 || unsafe.Offsetof(f.y) != 12 || unsafe.Offsetof(f.menu) != 18 {
		t.Fatal("内存对话框模板的字段偏移错误")
	}
	if unsafe.Sizeof(uintptr(0)) == 8 && (unsafe.Sizeof(d) != 976 || unsafe.Offsetof(d.Icon) != 32 ||
		unsafe.Offsetof(d.Tip) != 40 || unsafe.Offsetof(d.Version) != 816) {
		t.Fatal("NOTIFYICONDATAW 与 Win64 ABI 不符")
	}
}

// 实测菜单创建、文字、命令分发。仅替代阻塞等待用户选择的系统调用。
func TestTrayMenuDispatch(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	a := newDesktop(96)
	a.hwnd, _, _ = createWindow.Call(0, uintptr(unsafe.Pointer(wide("STATIC"))), 0, 0x80000000, 0, 0, 1, 1, 0, 0, 0, 0)
	if a.hwnd == 0 {
		t.Fatal("无法创建独立测试窗")
	}
	defer destroyWindow.Call(a.hwnd)
	isWindow := user32.NewProc("IsWindow")
	live := func() bool { v, _, _ := isWindow.Call(a.hwnd); return v != 0 }
	a.tray.ready, a.tray.modern = true, true
	menus, asks := 0, 0
	a.tray.ask = func() closeChoice { asks++; return closeCancel }
	getString := user32.NewProc("GetMenuStringW")
	a.tray.track = func(menu uintptr, x, y int32) int {
		menus++
		if a.tray.modern && (x != -46 || y != 52) {
			t.Fatalf("使用了错误的多屏菜单位置 %d, %d", x, y)
		}
		want := "打开悬浮窗"
		if menus == 2 {
			want = "关闭悬浮窗"
		}
		for id, label := range map[uintptr]string{trayOpen: "显示主窗口", trayToggleFloat: want, trayCheckUpdate: "检查更新", trayExit: "退出应用"} {
			var buffer [64]uint16
			n, _, _ := getString.Call(menu, id, uintptr(unsafe.Pointer(&buffer[0])), uintptr(len(buffer)), 0)
			if n == 0 || windows.UTF16ToString(buffer[:]) != label {
				t.Fatalf("托盘菜单项 %d 文字错误", id)
			}
		}
		state, _, _ := user32.NewProc("GetMenuState").Call(menu, trayCheckUpdate, 0)
		if (state&3 != 0) != a.updateBusy() {
			t.Fatal("右键菜单的更新入口未同步忙碌状态")
		}
		if menus == 1 {
			return 0 // 取消弹出菜单不关闭窗口。
		}
		return trayExit
	}
	const pos = uintptr(52<<16 | 0xffd2)
	a.trayEvent(pos, (trayID+1)<<16|0x7b)
	a.trayEvent(pos, trayID<<16|0x205)
	a.trayEvent(pos, trayID<<16|0x7b)
	if menus != 1 || asks != 0 || !live() || a.tray.menu || a.tray.asking {
		t.Fatal("V4 事件分发或取消恢复错误")
	}
	a.float = floatWindow{hwnd: 1, shown: true} // 只影响标签，不向此句柄发送消息。
	a.tray.modern = false
	a.update.busy = true // 更新期间禁用重复检查，不影响显式退出。
	a.trayEvent(trayID, 0x7b)
	a.trayEvent(trayID, 0x205)
	if menus != 2 || asks != 0 || live() || a.tray.menu || a.tray.asking {
		t.Fatal("右键菜单退出应直接销毁窗口、不触发询问")
	}
}

// 用与正式客户端无关的隐藏窗口和共享系统图标，验证当前登录会话的 Shell。
// 不创建应用单例、不读取用户设置，返回前总是删除刚注册的测试图标。
func TestNativeTraySmoke(t *testing.T) {
	if os.Getenv("CPA_TRAY_SHELL_SMOKE") != "1" {
		t.Skip("未启用系统通知区域实测")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	a := newDesktop(96)
	a.hwnd, _, _ = createWindow.Call(0, uintptr(unsafe.Pointer(wide("STATIC"))), 0, 0x80000000, 0, 0, 1, 1, 0, 0, 0, 0)
	if a.hwnd == 0 {
		t.Fatal("无法创建独立测试窗")
	}
	defer destroyWindow.Call(a.hwnd)
	a.tray.icon, _, _ = loadIcon.Call(0, 32512)
	if a.tray.icon == 0 {
		t.Fatal("系统图标不可用")
	}
	defer a.disposeTray()
	if !a.ensureTray() {
		t.Fatal("Shell_NotifyIcon 添加失败")
	}
	if !a.tray.modern {
		t.Fatal("Shell_NotifyIcon V4 协商失败")
	}
	if !a.notifyTray(trayRemove) {
		t.Fatal("测试图标删除失败")
	}
	a.tray.ready = false
}

// 在 WM_INITDIALOG 内通过真实子按钮发送 BM_CLICK。EndDialog 在创建完成前
// 即结束模态窗口，整个用例不用屏幕、键盘、托盘或真实设置。
func TestHiddenCloseDialog(t *testing.T) {
	if os.Getenv("CPA_CLIENT_SMOKE") != "1" {
		t.Skip("未启用隐藏窗口测试")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, ok := startGraphics()
	if !ok {
		t.Fatal("无法启动 GDI+")
	}
	defer stopGraphics.Call(token)
	previous := app
	app = newDesktop(96)
	defer func() { app.freeFonts(); app = previous }()
	app.instance, _, _ = getModuleHandle.Call(0)
	form := closeTemplate{style: closeStyle}
	var cmd, visible, badCheck bool
	var clicks int
	callback := windows.NewCallback(func(h uintptr, m uint32, w, l uintptr) uintptr {
		ret := closeProc(h, m, w, l)
		if m == wmCommand {
			cmd = true
		}
		if m == 0x0110 {
			if v, _, _ := isWindowVisible.Call(h); v != 0 {
				visible = true
			}
			box, _, _ := closeGetItem.Call(h, uintptr(closeRemember))
			state, _, _ := sendMessage.Call(box, 0xf0, 0, 0)
			if readText(h, 64) != title || box == 0 || state != 0 || readText(box, 64) != rememberLabel {
				badCheck = true
			}
			for i := 0; i < clicks; i++ {
				sendMessage.Call(box, 0xf5, 0, 0)
				state, _, _ = sendMessage.Call(box, 0xf0, 0, 0)
				if state != uintptr((i+1)%2) {
					badCheck = true
				}
			}
			// 验证实际子窗口的绘制路径。选中时中心为整块填色，未选中为白色。
			if c := app.newCanvas(rememberBounds); c != nil {
				sendMessage.Call(box, wmPrintClient, c.dc, 4)
				want := white
				if state == 1 {
					want = green
				}
				getPixel := gdi32.NewProc("GetPixel")
				for x := 6; x <= 12; x++ {
					pixel, _, _ := getPixel.Call(c.dc, uintptr(x), 16)
					if pixel != want.bgr() {
						badCheck = true
					}
				}
				c.close()
			} else {
				badCheck = true
			}
			cmd = false
			if l == 0 {
				sendMessage.Call(h, wmClose, 0, 0)
			} else if child, _, _ := closeGetItem.Call(h, l); child != 0 {
				for _, btn := range closeButtons {
					if uintptr(btn.id) == l && strings.Contains(readText(child, 128), btn.label) {
						sendMessage.Call(child, 0x00f5, 0, 0)
					}
				}
			}
			if l != 0 && !cmd {
				endCloseDialog.Call(h, 0)
			}
		}
		return ret
	})
	for clicks = 0; clicks <= 2; clicks++ {
		for _, choice := range []closeChoice{closeToTray, closeExit, closeCancel, 0} {
			cmd = false
			result, _, _ := showCloseDialog.Call(app.instance, uintptr(unsafe.Pointer(&form)), 0, callback, uintptr(choice))
			want := choice
			if want == 0 {
				want = closeCancel
			}
			if visible || closeChoice(result) != want || app.tray.prompt != 0 || badCheck ||
				app.tray.rememberClose != (clicks == 1 && want != closeCancel) {
				t.Fatalf("选项 %d 返回 %d，可见=%v，弹窗残留=%v", choice, result, visible, app.tray.prompt != 0)
			}
		}
	}
}
