package main

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	resetDialogWidth  = 408
	resetDialogHeight = 282
	resetIntro        = "重置当前额度？"
	resetScope        = "将恢复当前 Key 的所有已设限额度，保留历史账单。"
	resetPending      = "在途请求结算后仍会扣费，余额可能低于上限。"
	resetCancel       = 2 // IDCANCEL
	resetUse          = 41
	resetSummary      = 42
)

type ticketPart struct {
	id     uintptr
	bounds rect
	label  string
}

var (
	resetCallback = windows.NewCallback(resetDialogProc)
	resetParts    = []ticketPart{
		{resetSummary, rect{0, 0, resetDialogWidth, 206}, resetIntro},
		{resetCancel, rect{146, 222, 88, 36}, "取消"},
		{resetUse, rect{246, 222, 138, 36}, "确认使用 1 张"},
	}
)

func (a *desktop) ticketParts() ([]ticketPart, int) {
	if a.vouchers.dialog {
		return voucherParts, voucherDialogHeight
	}
	return resetParts, resetDialogHeight
}

func (a *desktop) showResetDialog() bool {
	form := closeTemplate{style: closeStyle}
	result, _, _ := showCloseDialog.Call(a.instance, uintptr(unsafe.Pointer(&form)), a.hwnd, resetCallback, 0)
	if result == 0 || result == ^uintptr(0) {
		if a.vouchers.dialog {
			a.vouchers.notice, a.vouchers.success = "无法打开确认窗口", false
		} else {
			a.banked.notice = "无法打开确认窗口"
		}
	}
	return result == resetUse
}

func (a *desktop) initResetDialog(h uintptr) bool {
	a.tray.prompt = h
	title := bankedTitle
	if a.vouchers.dialog {
		title = "使用代金券"
	}
	setText(h, title)
	parts, height := a.ticketParts()
	a.positionDialog(h, resetDialogWidth, height)
	for _, part := range parts {
		r := part.bounds
		class, style, name := "BUTTON", wsTabStop|bsOwnerDraw, part.label
		if part.id == resetSummary && a.vouchers.dialog {
			class, style = "STATIC", ssOwnerDraw
		} else if part.id == resetSummary {
			class, style = "STATIC", ssOwnerDraw
			n := a.banked.status.Remaining
			name += fmt.Sprintf("当前有 %d 张重置卡，使用 1 张后剩余 %d 张。", n, n-1) + resetScope + resetPending
		}
		x, y := a.px(r.x), a.px(r.y)
		child, _, _ := createWindow.Call(0, uintptr(unsafe.Pointer(wide(class))), uintptr(unsafe.Pointer(wide(name))),
			uintptr(wsChild|0x10000000|style), uintptr(x), uintptr(y), uintptr(a.px(r.x+r.w)-x), uintptr(a.px(r.y+r.h)-y), h, part.id, a.instance, 0)
		if child == 0 {
			return false
		}
		if part.id == resetCancel {
			setFocus.Call(child)
		}
	}
	if a.vouchers.dialog {
		a.vouchers.refreshDialog(h)
	}
	return true
}

// 始终先聚焦取消。只有实际点击确认，或焦点已移到确认按钮时按 Enter，才返回使用意图。
func resetDialogProc(h uintptr, m uint32, w, l uintptr) uintptr {
	a := app
	switch m {
	case 0x0110: // WM_INITDIALOG
		if !a.initResetDialog(h) {
			endCloseDialog.Call(h, 0)
			return 1
		}
		return 0
	case wmCommand:
		use, _, _ := closeGetItem.Call(h, resetUse)
		switch w {
		case 1: // IDOK
			focus, _, _ := getFocus.Call()
			if use != 0 && focus == use {
				sendMessage.Call(use, 0xf5, 0, 0)
			} else {
				endCloseDialog.Call(h, resetCancel)
			}
		case resetUse:
			if use != 0 && l == use && (!a.vouchers.dialog || a.vouchers.status.CanUse(a.vouchers.index)) {
				endCloseDialog.Call(h, resetUse)
			}
		case voucherPrev, voucherNext:
			button, _, _ := closeGetItem.Call(h, w)
			if button != 0 && button == l && a.vouchers.dialog {
				a.vouchers.step(h, w)
			}
		case resetCancel:
			endCloseDialog.Call(h, resetCancel)
		}
		return 1
	case wmClose:
		endCloseDialog.Call(h, resetCancel)
		return 1
	case wmDestroy:
		if a.tray.prompt == h {
			a.tray.prompt = 0
		}
	case wmEraseBkgnd:
		return 1
	case wmPaint:
		var ps paintStruct
		dc, _, _ := beginPaint.Call(h, uintptr(unsafe.Pointer(&ps)))
		_, height := a.ticketParts()
		b := rect{0, 0, resetDialogWidth, height}
		if c := a.newCanvas(b); c != nil {
			c.box(b, 0, white)
			c.commit(dc)
		}
		endPaint.Call(h, uintptr(unsafe.Pointer(&ps)))
		return 1
	case wmDrawItem:
		if l == 0 {
			return 0
		}
		item := *(**drawItem)(unsafe.Pointer(&l))
		parts, _ := a.ticketParts()
		for i, part := range parts {
			if part.id != uintptr(item.ID) {
				continue
			}
			if c := a.newCanvas(part.bounds); c != nil {
				c.drawResetPart(i, item.State&1 != 0, item.State&0x10 != 0)
				c.commit(item.DC)
			}
			return 1
		}
	}
	return 0
}

func (c *canvas) drawResetPart(index int, pressed, focused bool) {
	parts, _ := c.ticketParts()
	part := parts[index]
	b := part.bounds
	if part.id != resetSummary {
		style, focus := secondaryButton, blue
		if part.id == resetUse {
			style, focus = primaryButton, white
		}
		disabled := c.vouchers.dialog && !c.vouchers.enabled(part.id)
		c.button(b, white, style, buttonState{pressed: pressed, disabled: disabled}, part.label, "")
		if focused {
			c.focusMark(b, focus)
		}
		return
	}
	c.box(b, 0, white)
	if c.vouchers.dialog {
		c.drawVoucherSummary()
		return
	}
	c.text(rect{24, 14, 360, 38}, resetIntro, -21, ink, left)
	c.ticketShape(rect{24, 66, 360, 68}, 153, blue, white, white)
	c.glint(52, 100, 14, white)
	c.glint(63, 90, 5, white)
	c.text(rect{78, 66, 70, 68}, "重置卡", -17, white, left)
	n := c.banked.status.Remaining
	for i, v := range []int{n, n - 1} {
		s := fmt.Sprintf("%d 张", v)
		size := -20
		for size < -12 && c.widthOf(s, size, false) > 86 {
			size++
		}
		c.text(rect{157 + i*132, 66, 90, 68}, s, size, white, center)
	}
	c.shape(white, 2, 258, 100, 278, 100)
	c.shape(white, 2, 271, 93, 278, 100, 271, 107)
	c.text(rect{24, 149, 360, 26}, resetScope, 14, ink, left)
	c.text(rect{24, 175, 360, 26}, resetPending, 14, body, left)
}
