package main

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestResetDialog(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, ok := startGraphics()
	if !ok {
		t.Fatal("图形组件初始化失败")
	}
	defer stopGraphics.Call(token)
	dir := os.Getenv("CPA_UI_PREVIEW_DIR")
	if dir != "" {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, dpi := range []int{96, 120, 144, 168, 192} {
		a := metricPreviewDesktop(dpi)
		setAccount(a, 420)
		defer a.freeFonts()
		if a.controlBounds(idBankedStatus) != a.controlBounds(idBankedRedeem) || !strings.Contains(a.label(idBankedRedeem), "可用重置次数 3") {
			t.Fatal("重置卡的操作与库存应在同一个按钮上")
		}
		for _, n := range []int{1, 3, 1000000} {
			a.banked.status.Remaining = n
			b := rect{0, 0, dialogWidth, resetDialogHeight}
			c := a.newCanvas(b)
			if c == nil {
				t.Fatal("无法绘制确认窗")
			}
			c.box(b, 0, white)
			for i, part := range resetParts {
				c.drawResetPart(i, false, part.id == resetCancel)
			}
			if dir != "" {
				a.savePreview(t, dir, fmt.Sprintf("confirm-%d", n), previewImage(c))
			}
			c.close()
		}
	}
	if os.Getenv("CPA_CLIENT_SMOKE") != "1" {
		return
	}
	previous := app
	app = metricPreviewDesktop(120)
	defer func() { app.freeFonts(); app = previous }()
	app.instance, _, _ = getModuleHandle.Call(0)
	setAccount(app, 420)
	form := closeTemplate{style: closeStyle}
	var bad bool
	// 初始化期间直接操作子控件，整个验证过程无可见窗口、无实际兑换。
	cb := windows.NewCallback(func(h uintptr, m uint32, w, l uintptr) uintptr {
		ret := resetDialogProc(h, m, w, l)
		if m != 0x110 {
			return ret
		}
		summary, _, _ := closeGetItem.Call(h, resetSummary)
		cancel, _, _ := closeGetItem.Call(h, resetCancel)
		use, _, _ := closeGetItem.Call(h, resetUse)
		if readText(h, 64) != title || summary == 0 || cancel == 0 || use == 0 || !strings.Contains(readText(summary, 200), "剩余 2 张") {
			bad = true
			endCloseDialog.Call(h, 0)
			return ret
		}
		switch l {
		case 0:
			sendMessage.Call(h, wmClose, 0, 0)
		case 1:
			sendMessage.Call(h, wmCommand, 1, 0)
		case 2:
			sendMessage.Call(cancel, 0xf5, 0, 0)
		case 3:
			sendMessage.Call(h, wmCommand, resetCancel, 0)
		case 4:
			sendMessage.Call(use, 0xf5, 0, 0)
		}
		return ret
	})
	for i := range 5 {
		result, _, _ := showCloseDialog.Call(app.instance, uintptr(unsafe.Pointer(&form)), 0, cb, uintptr(i))
		if bad || app.tray.prompt != 0 || (result == resetUse) != (i == 4) || i != 4 && result != resetCancel {
			t.Fatalf("确认窗口返回错误，操作 %d 返回 %d", i, result)
		}
	}
}
