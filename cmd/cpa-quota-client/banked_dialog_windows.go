package main

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	bankedDialogWidth     = 448
	bankedDialogHeight    = 306
	bankedDialogFooter    = 244
	bankedDialogCountSize = -25
	bankedDialogSummary   = 40
	bankedConfirm         = 41
	bankedCancel          = 2 // IDCANCEL

	bankedDialogTitle     = "重置额度？"
	bankedDialogDetail    = "恢复当前 Key 的各周期额度和总额度。"
	bankedDialogRetention = "历史账单保留，在途请求仍会计入额度。"
	bankedDialogCost      = "本次消耗 1 次"
	bankedDialogUser      = 2 * unsafe.Sizeof(uintptr(0)) // DWLP_USER
)

var (
	bankedCancelBounds       = rect{202, 256, 94, 38}
	bankedConfirmBounds      = rect{306, 256, 118, 38}
	bankedDialogCurrentCount = rect{52, 136, 144, 34}
	bankedDialogNextCount    = rect{252, 136, 144, 34}

	bankedDialogCallback = windows.NewCallback(bankedDialogProc)
	bankedDialogGetValue = user32.NewProc("GetWindowLongPtrW")
	bankedDialogSetValue = user32.NewProc("SetWindowLongPtrW")
	bankedDialogCursor   = user32.NewProc("GetCursorPos")
	bankedDialogControls = windows.NewLazySystemDLL("comctl32.dll")
	bankedButtonSubclass = bankedDialogControls.NewProc("SetWindowSubclass")
	bankedButtonRemove   = bankedDialogControls.NewProc("RemoveWindowSubclass")
	bankedButtonDefault  = bankedDialogControls.NewProc("DefSubclassProc")
	bankedButtonCallback uintptr
)

func init() {
	bankedButtonCallback = windows.NewCallback(bankedButtonProc)
}

func (a *desktop) bankedResetDialog(remaining int) bool {
	if remaining < 1 || a.hwnd == 0 {
		return false
	}
	form := closeTemplate{style: closeStyle}
	result, _, _ := showCloseDialog.Call(a.instance, uintptr(unsafe.Pointer(&form)), a.hwnd,
		bankedDialogCallback, uintptr(remaining))
	return result == bankedConfirm
}

func (a *desktop) initBankedDialog(h uintptr, remaining int) bool {
	bankedDialogSetValue.Call(h, bankedDialogUser, uintptr(remaining))
	setText(h, "重置额度")
	frame := windows.Rect{Right: int32(a.px(bankedDialogWidth)), Bottom: int32(a.px(bankedDialogHeight))}
	if ok, _, _ := adjustWindowRect.Call(uintptr(unsafe.Pointer(&frame)), closeStyle, 0, 1); ok == 0 {
		return false
	}
	var anchor windows.Rect
	if ok, _, _ := closeGetRect.Call(a.hwnd, uintptr(unsafe.Pointer(&anchor))); ok == 0 {
		return false
	}
	width, height := frame.Right-frame.Left, frame.Bottom-frame.Top
	x, y := (anchor.Left+anchor.Right-width)/2, (anchor.Top+anchor.Bottom-height)/2
	monitor, _, _ := monitorFromWindow.Call(a.hwnd, 2)
	info := monitorInfo{size: uint32(unsafe.Sizeof(monitorInfo{}))}
	if ok, _, _ := getMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&info))); ok != 0 {
		x = max(info.work.Left, min(x, info.work.Right-width))
		y = max(info.work.Top, min(y, info.work.Bottom-height))
	}
	if ok, _, _ := setWindowPos.Call(h, 0, uintptr(x), uintptr(y), uintptr(width), uintptr(height), 0x14); ok == 0 {
		return false
	}
	create := func(class, label string, style uintptr, id uintptr, bounds rect) uintptr {
		x, y := a.px(bounds.x), a.px(bounds.y)
		child, _, _ := createWindow.Call(0, uintptr(unsafe.Pointer(wide(class))), uintptr(unsafe.Pointer(wide(label))),
			wsChild|0x10000000|style, uintptr(x), uintptr(y), uintptr(a.px(bounds.x+bounds.w)-x), uintptr(a.px(bounds.y+bounds.h)-y),
			h, id, a.instance, 0)
		return child
	}
	summary := fmt.Sprintf("%s %s %s。当前剩余 %s 次，重置后剩余 %s 次。%s",
		bankedDialogTitle, bankedDialogDetail, bankedDialogCost, bankedDialogCount(remaining),
		bankedDialogCount(remaining-1), bankedDialogRetention)
	if child := create("STATIC", summary, ssOwnerDraw, bankedDialogSummary, rect{0, 0, bankedDialogWidth, bankedDialogFooter}); child == 0 {
		return false
	}
	cancel := create("BUTTON", "取消", bsOwnerDraw|wsTabStop, bankedCancel, bankedCancelBounds)
	confirm := create("BUTTON", "确认重置", bsOwnerDraw|wsTabStop, bankedConfirm, bankedConfirmBounds)
	if cancel == 0 || confirm == 0 {
		return false
	}
	for _, child := range []uintptr{cancel, confirm} {
		if ok, _, _ := bankedButtonSubclass.Call(child, bankedButtonCallback, 1, 0); ok == 0 {
			return false
		}
	}
	sendMessage.Call(h, 0x0401, bankedCancel, 0) // DM_SETDEFID
	setFocus.Call(cancel)
	return true
}

func bankedDialogProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	a := app
	switch msg {
	case 0x0110: // WM_INITDIALOG
		if a == nil || !a.initBankedDialog(h, int(l)) {
			endCloseDialog.Call(h, bankedCancel)
			return 1
		}
		return 0 // 已将焦点放到取消按钮。
	case wmCommand:
		if w>>16 == 0 {
			switch w & 0xffff {
			case 1, bankedCancel: // IDOK 的回退路径也取消，确认必须来自确认按钮。
				endCloseDialog.Call(h, bankedCancel)
			case bankedConfirm:
				button, _, _ := closeGetItem.Call(h, bankedConfirm)
				if button != 0 && l == button {
					endCloseDialog.Call(h, bankedConfirm)
				}
			}
		}
		return 1
	case wmClose:
		endCloseDialog.Call(h, bankedCancel)
		return 1
	case wmEraseBkgnd:
		return 1
	case wmPaint:
		var p paintStruct
		dc, _, _ := beginPaint.Call(h, uintptr(unsafe.Pointer(&p)))
		c := a.newCanvas(rect{0, 0, bankedDialogWidth, bankedDialogHeight})
		if c != nil {
			c.drawBankedDialogFooter()
			c.commit(dc)
		}
		endPaint.Call(h, uintptr(unsafe.Pointer(&p)))
		if c == nil {
			endCloseDialog.Call(h, bankedCancel)
		}
		return 1
	case wmDrawItem:
		if l == 0 {
			return 0
		}
		item := *(**drawItem)(unsafe.Pointer(&l))
		if item.ID == bankedDialogSummary {
			if c := a.newCanvas(rect{0, 0, bankedDialogWidth, bankedDialogFooter}); c != nil {
				remaining, _, _ := bankedDialogGetValue.Call(h, bankedDialogUser)
				c.drawBankedDialog(int(remaining))
				c.commit(item.DC)
			} else {
				endCloseDialog.Call(h, bankedCancel)
			}
			return 1
		}
		if item.ID != bankedCancel && item.ID != bankedConfirm {
			return 0
		}
		bounds := bankedCancelBounds
		if item.ID == bankedConfirm {
			bounds = bankedConfirmBounds
		}
		if c := a.newCanvas(bounds); c != nil {
			var r windows.Rect
			var pt struct{ x, y int32 }
			closeGetRect.Call(item.Hwnd, uintptr(unsafe.Pointer(&r)))
			bankedDialogCursor.Call(uintptr(unsafe.Pointer(&pt)))
			hot := pt.x >= r.Left && pt.x < r.Right && pt.y >= r.Top && pt.y < r.Bottom
			c.drawBankedDialogButton(uintptr(item.ID), item.State&1 != 0, item.State&0x10 != 0, hot)
			c.commit(item.DC)
		} else {
			endCloseDialog.Call(h, bankedCancel)
		}
		return 1
	}
	return 0
}

func bankedButtonProc(h uintptr, msg uint32, w, l, id, _ uintptr) uintptr {
	switch msg {
	case 0x0082: // WM_NCDESTROY
		bankedButtonRemove.Call(h, bankedButtonCallback, id)
	case 0x0087: // WM_GETDLGCODE
		if w == 13 && l != 0 { // VK_RETURN
			flags, _, _ := bankedButtonDefault.Call(h, uintptr(msg), w, l)
			return flags | 4 // DLGC_WANTMESSAGE，Enter 作用于当前显式聚焦的按钮。
		}
	case wmKeyDown:
		if w == 13 {
			sendMessage.Call(h, 0x00f5, 0, 0) // BM_CLICK
			return 0
		}
	case wmMouseMove:
		tracking := mouseTrack{Flags: 2, Window: h} // TME_LEAVE
		tracking.Size = uint32(unsafe.Sizeof(tracking))
		trackMouseEvent.Call(uintptr(unsafe.Pointer(&tracking)))
		invalidate(h)
	case wmMouseLeave:
		invalidate(h)
	}
	result, _, _ := bankedButtonDefault.Call(h, uintptr(msg), w, l)
	return result
}

func bankedDialogCount(remaining int) string {
	switch {
	case remaining >= 1_000_000:
		return fmt.Sprintf("%d,%03d,%03d", remaining/1_000_000, remaining/1_000%1_000, remaining%1_000)
	case remaining >= 1_000:
		return fmt.Sprintf("%d,%03d", remaining/1_000, remaining%1_000)
	default:
		return fmt.Sprint(remaining)
	}
}

func (c *canvas) drawBankedDialog(remaining int) {
	c.box(rect{0, 0, bankedDialogWidth, bankedDialogFooter}, 0, white)
	c.drawBankedDialogFooter()
	c.box(rect{24, 23, 44, 44}, 13, selectedFill)
	c.icon("refresh", 46, 45, blueText)
	c.text(rect{84, 20, 340, 30}, bankedDialogTitle, -21, ink, left)
	c.text(rect{84, 52, 340, 18}, bankedDialogDetail, 13, subtle, left)

	c.frame(rect{24, 89, 400, 101}, 14, border, backdrop)
	c.text(rect{52, 114, 144, 19}, "当前剩余", -13, body, center)
	c.text(rect{252, 114, 144, 19}, "重置后剩余", -13, body, center)
	c.number(bankedDialogCurrentCount, bankedDialogCount(remaining), bankedDialogCountSize, ink, center)
	c.number(bankedDialogNextCount, bankedDialogCount(max(0, remaining-1)), bankedDialogCountSize, blueText, center)
	c.shape(subtle, 1.6, 213, 145, 235, 145)
	c.shape(subtle, 1.6, 229, 139, 235, 145, 229, 151)

	c.box(rect{24, 204, 105, 26}, 8, selectedFill)
	c.text(rect{24, 204, 105, 26}, bankedDialogCost, -12, blueText, center)
	c.text(rect{141, 204, 283, 26}, bankedDialogRetention, 12, subtle, left)
}

func (c *canvas) drawBankedDialogFooter() {
	c.box(rect{0, bankedDialogFooter, bankedDialogWidth, bankedDialogHeight - bankedDialogFooter}, 0, backdrop)
	c.box(rect{0, bankedDialogFooter, bankedDialogWidth, 1}, 0, border)
}

func (c *canvas) drawBankedDialogButton(id uintptr, pressed, focused, hot bool) {
	if id == bankedConfirm {
		bounds := bankedConfirmBounds
		c.box(bounds, 0, backdrop)
		fill := ink
		if pressed {
			fill = 0x090909
		} else if hot {
			fill = 0x383838
		}
		c.box(bounds.inset(1), controlRadius, fill)
		c.text(bounds, "确认重置", -14, white, center)
		if focused {
			c.box(rect{bounds.x + 16, bounds.y + bounds.h - 5, bounds.w - 32, 2}, 1, white)
		}
		return
	}
	bounds := bankedCancelBounds
	c.box(bounds, 0, backdrop)
	line, fill := border, white
	if focused {
		line = blue
	}
	if pressed {
		fill = selectedFill
	} else if hot {
		fill = pale
	}
	c.frame(bounds.inset(1), controlRadius, line, fill)
	c.text(bounds, "取消", -14, body, center)
}
