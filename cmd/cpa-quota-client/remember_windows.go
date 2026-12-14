package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

const wmPrintClient = 0x0318

var (
	controlsDLL      = windows.NewLazySystemDLL("comctl32.dll")
	setSubclass      = controlsDLL.NewProc("SetWindowSubclass")
	removeSubclass   = controlsDLL.NewProc("RemoveWindowSubclass")
	defaultSubclass  = controlsDLL.NewProc("DefSubclassProc")
	rememberCallback = windows.NewCallback(rememberProc)
)

// 保留原生 BS_AUTOCHECKBOX 的键盘、鼠标、辅助功能和 BM_GETCHECK 状态。
// 仅接管绘制，系统不提供子类化接口时仍可操作原生控件。
func styleRememberBox(h uintptr) {
	if setSubclass.Find() == nil && removeSubclass.Find() == nil && defaultSubclass.Find() == nil {
		setSubclass.Call(h, rememberCallback, 1, rememberCallback)
	}
}

func rememberProc(h uintptr, message uint32, w, l, id, callback uintptr) uintptr {
	switch message {
	case wmEraseBkgnd:
		return 1
	case wmPaint, wmPrintClient:
		var ps paintStruct
		dc := w
		if message == wmPaint {
			dc, _, _ = beginPaint.Call(h, uintptr(unsafe.Pointer(&ps)))
			defer endPaint.Call(h, uintptr(unsafe.Pointer(&ps)))
		}
		if dc != 0 {
			if c := app.newCanvas(rememberBounds); c != nil {
				checked, _, _ := sendMessage.Call(h, 0xf0, 0, 0)
				focus, _, _ := getFocus.Call()
				c.drawCloseRemember(checked == 1, focus == h)
				c.commit(dc)
			}
		}
		return 0
	case 0x0082: // WM_NCDESTROY
		removeSubclass.Call(h, callback, id)
	}
	v, _, _ := defaultSubclass.Call(h, uintptr(message), w, l)
	switch message {
	case 0x0007, 0x0008, 0x00f1, 0x00f3: // WM_SETFOCUS / WM_KILLFOCUS / BM_SETCHECK / BM_SETSTATE
		invalidate(h)
	}
	return v
}

// 原生复选框的旧色名仍被像素检查引用，选中态跟随统一强调色。
const green = blue

func (c *canvas) drawCloseRemember(checked, focused bool) {
	b := rememberBounds
	c.box(b, 0, backdrop)
	tile := rect{b.x + 1, b.y + 7, 18, 18}
	line, label := disabledInk, body
	if checked || focused {
		line, label = blue, ink
	}
	c.frame(tile, 5, line, white)
	if checked {
		c.box(tile.inset(3), 3, green)
	}
	c.text(rect{b.x + 27, b.y, b.w - 27, b.h}, rememberLabel, 14, label, left)
	if focused {
		c.box(rect{b.x + 27, b.y + b.h - 5, 84, 2}, 1, blue)
	}
}
