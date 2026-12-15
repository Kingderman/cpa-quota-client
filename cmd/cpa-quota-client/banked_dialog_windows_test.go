package main

import (
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestBankedDialogNative(t *testing.T) {
	if os.Getenv("CPA_CLIENT_SMOKE") != "1" {
		t.Skip("未启用原生窗口测试")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	restore := residentDesktop(t)
	if restore == nil {
		t.Skip("当前环境不支持隔离测试桌面")
	}
	defer restore()
	token, ok := startGraphics()
	if !ok {
		t.Fatal("无法初始化 GDI+")
	}
	defer stopGraphics.Call(token)

	previous := app
	app = newDesktop(96)
	defer func() {
		app.freeFonts()
		app = previous
	}()
	app.instance, _, _ = getModuleHandle.Call(0)
	// 使用独立的原生所有者窗口，不加载客户端设置或触发任何额度请求。
	ownerClass, ownerName := wide("STATIC"), wide("额度重置测试")
	owner, _, _ := createWindow.Call(0, uintptr(unsafe.Pointer(ownerClass)), uintptr(unsafe.Pointer(ownerName)),
		wsCaption|wsSysMenu, 40, 40, 640, 460, 0, 0, app.instance, 0)
	if owner == 0 {
		t.Fatal("无法创建原生测试窗口")
	}
	defer destroyWindow.Call(owner)
	app.hwnd = owner
	app.banked.status.Remaining = 3
	showWindow.Call(owner, swShow)

	const (
		escape           = 27
		enter            = 13
		tab              = 9
		space            = 32
		dialogCancel     = 2
		buttonClick      = 0x00f5 // BM_CLICK
		wmSysCommand     = 0x0112
		systemClose      = 0xf060
		getEnabledPopup  = 6 // GW_ENABLEDPOPUP
		dialogGetDefault = 0x0400
	)
	cases := []struct {
		name string
		act  string
		want bool
	}{
		{"取消按钮", "cancel", false},
		{"关闭按钮", "close", false},
		{"Esc", "escape", false},
		{"默认回车", "enter", false},
		{"确认按钮", "confirm", true},
		{"Tab 后空格", "space", true},
		{"Tab 后回车", "tab-enter", true},
	}
	getOwnedWindow := user32.NewProc("GetWindow")
	isWindowEnabled := user32.NewProc("IsWindowEnabled")
	getStyle := user32.NewProc("GetWindowLongPtrW")
	getClientBounds := user32.NewProc("GetClientRect")
	mapPoints := user32.NewProc("MapWindowPoints")
	var act, failure string
	var step int
	var deadline time.Time
	callback := windows.NewCallback(func(_ uintptr, _ uint32, _ uintptr, _ uint32) uintptr {
		dialog, _, _ := getOwnedWindow.Call(owner, getEnabledPopup)
		if dialog == 0 || dialog == owner {
			return 0
		}
		if time.Now().After(deadline) {
			failure = "窗口没有处理预期的按钮或按键"
			endCloseDialog.Call(dialog, dialogCancel)
			return 0
		}
		cancel, _, _ := closeGetItem.Call(dialog, dialogCancel)
		confirm, _, _ := closeGetItem.Call(dialog, uintptr(bankedConfirm))
		focus, _, _ := getFocus.Call()
		if step == 0 {
			if enabled, _, _ := isWindowEnabled.Call(owner); enabled != 0 {
				failure = "对话框没有禁用所有者窗口"
			}
			if cancel == 0 || confirm == 0 || readText(cancel, 128) != "取消" || readText(confirm, 128) != "确认重置" {
				failure = "对话框的按钮缺少可访问名称"
			}
			summary, _, _ := closeGetItem.Call(dialog, bankedDialogSummary)
			description := readText(summary, 256)
			for _, fragment := range []string{"本次消耗 1 次", "当前剩余 3 次", "重置后剩余 2 次", "历史账单保留"} {
				if !strings.Contains(description, fragment) {
					failure = "对话框的原生摘要遗漏兑换影响"
					break
				}
			}
			var area windows.Rect
			if ok, _, _ := getClientBounds.Call(dialog, uintptr(unsafe.Pointer(&area))); ok == 0 ||
				int(area.Right) != app.px(bankedDialogWidth) || int(area.Bottom) != app.px(bankedDialogHeight) {
				failure = "原生对话框客户区与绘制区域不匹配"
			}
			for _, child := range []struct {
				window uintptr
				bounds rect
			}{
				{summary, rect{0, 0, bankedDialogWidth, bankedDialogFooter}},
				{cancel, bankedCancelBounds},
				{confirm, bankedConfirmBounds},
			} {
				var pos windows.Rect
				if ok, _, _ := closeGetRect.Call(child.window, uintptr(unsafe.Pointer(&pos))); ok == 0 {
					failure = "无法取得原生控件尺寸"
					break
				}
				mapPoints.Call(0, dialog, uintptr(unsafe.Pointer(&pos)), 2)
				b := child.bounds
				if pos.Left != int32(app.px(b.x)) || pos.Top != int32(app.px(b.y)) ||
					pos.Right != int32(app.px(b.x+b.w)) || pos.Bottom != int32(app.px(b.y+b.h)) ||
					pos.Right > area.Right || pos.Bottom > area.Bottom {
					failure = "原生对话框控件超出位置或尺寸"
					break
				}
			}
			for _, button := range []uintptr{cancel, confirm} {
				style, _, _ := getStyle.Call(button, ^uintptr(15)) // GWL_STYLE = -16
				if style&wsTabStop == 0 {
					failure = "对话框的按钮不能通过 Tab 访问"
				}
			}
			defaultID, _, _ := sendMessage.Call(dialog, dialogGetDefault, 0, 0)
			if focus != cancel || defaultID&0xffff != dialogCancel {
				failure = "默认焦点或回车操作没有指向取消"
			}
			if failure != "" {
				endCloseDialog.Call(dialog, dialogCancel)
				return 0
			}
			step++
			switch act {
			case "cancel":
				sendMessage.Call(cancel, buttonClick, 0, 0)
			case "close":
				postMessage.Call(dialog, wmSysCommand, systemClose, 0)
			case "escape":
				postBankedDialogTestKey(cancel, escape)
			case "enter":
				postBankedDialogTestKey(cancel, enter)
			case "confirm":
				sendMessage.Call(confirm, buttonClick, 0, 0)
			default:
				postBankedDialogTestKey(cancel, tab)
			}
		} else if step == 1 && (act == "space" || act == "tab-enter") {
			if focus != confirm {
				failure = "按 Tab 后焦点没有进入确认按钮"
				endCloseDialog.Call(dialog, dialogCancel)
				return 0
			}
			step++
			if act == "space" {
				postBankedDialogTestKey(confirm, space)
			} else {
				postBankedDialogTestKey(confirm, enter)
			}
		}
		return 0
	})
	for _, tc := range cases {
		act, failure, step = tc.act, "", 0
		deadline = time.Now().Add(2 * time.Second)
		timer, _, _ := setTimer.Call(0, 0, 20, callback)
		if timer == 0 {
			t.Fatal("无法启动原生对话框测试定时器")
		}
		confirmed := app.confirmBankedReset()
		killTimer.Call(0, timer)
		if failure != "" || confirmed != tc.want || step == 0 {
			t.Fatalf("%s，确认结果为 %v，期望 %v，输入已处理 %d 步，%s", tc.name, confirmed, tc.want, step, failure)
		}
		if enabled, _, _ := isWindowEnabled.Call(owner); enabled == 0 {
			t.Fatalf("%s，关闭后没有恢复所有者窗口", tc.name)
		}
		t.Logf("已验证%s", tc.name)
	}
}

func postBankedDialogTestKey(target, key uintptr) {
	// 将按下与释放发送给真实模态消息循环，不影响当前输入桌面。
	const keyUp = 0x0101
	postMessage.Call(target, wmKeyDown, key, 1)
	postMessage.Call(target, keyUp, key, 0xc0000001)
}

func TestBankedDialogPreviews(t *testing.T) {
	dir := os.Getenv("CPA_UI_PREVIEW_DIR")
	if dir == "" {
		t.Skip("未启用界面预览导出")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, ok := startGraphics()
	if !ok {
		t.Fatal("无法初始化 GDI+")
	}
	defer stopGraphics.Call(token)

	samples := []struct {
		name          string
		remaining     int
		before, after string
	}{
		{"banked-dialog", 3, "3", "2"},
		{"banked-dialog-last", 1, "1", "0"},
		{"banked-dialog-max", 1000000, "1,000,000", "999,999"},
	}
	for _, dpi := range []int{96, 120, 144, 192} {
		a := newDesktop(dpi)
		for _, sample := range samples {
			if bankedDialogCount(sample.remaining) != sample.before || bankedDialogCount(sample.remaining-1) != sample.after {
				t.Fatalf("剩余 %d 次时的格式或扣减有误", sample.remaining)
			}
			c := a.newCanvas(rect{0, 0, bankedDialogWidth, bankedDialogHeight})
			if c == nil {
				t.Fatal("无法创建设计预览画布")
			}
			for _, value := range []struct {
				label  string
				bounds rect
			}{
				{sample.before, bankedDialogCurrentCount},
				{sample.after, bankedDialogNextCount},
			} {
				width := c.widthOf(value.label, bankedDialogCountSize, true)
				if width > value.bounds.w || value.bounds.x < 0 || value.bounds.x+value.bounds.w > bankedDialogWidth ||
					value.bounds.y < 0 || value.bounds.y+value.bounds.h > bankedDialogHeight {
					c.close()
					t.Fatalf("%d DPI 次数 %s 将被截断，字宽 %d，绘制区域 %v", dpi, value.label, width, value.bounds)
				}
			}
			c.drawBankedDialog(sample.remaining)
			c.drawBankedDialogFooter()
			c.drawBankedDialogButton(2, false, true, false)
			c.drawBankedDialogButton(uintptr(bankedConfirm), false, false, false)
			img := previewImage(c)
			c.close()
			if img.Bounds().Dx() != a.px(bankedDialogWidth) || img.Bounds().Dy() != a.px(bankedDialogHeight) {
				t.Fatalf("%d DPI 的对话框渲染尺寸有误", dpi)
			}
			a.savePreview(t, dir, sample.name, img)
		}
		a.freeFonts()
	}
}
