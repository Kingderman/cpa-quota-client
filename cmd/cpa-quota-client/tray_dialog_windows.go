package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// 保留标准模态消息循环、Tab / Enter / Esc 和原生辅助功能名称。
// 只在内存中建立空白 DLGTEMPLATE，按钮按与主窗相同的 DPI 逻辑创建。
type closeTemplate struct {
	style, extended     uint32
	count               uint16
	x, y, width, height int16
	menu, class, title  uint16
}

type closeChoice int

const (
	closeAsk      closeChoice = 0
	closeCancel   closeChoice = 2 // IDCANCEL
	closeToTray   closeChoice = 31
	closeExit     closeChoice = 32
	closeRemember closeChoice = 33
	rememberLabel             = "记住我的选择"

	closeHeight = 284
	closeStyle  = 0x80000000 | wsCaption | wsSysMenu | 0x02000000 | 0x80 // POPUP | CLIPCHILDREN | DS_MODALFRAME
)

var (
	showCloseDialog = user32.NewProc("DialogBoxIndirectParamW")
	endCloseDialog  = user32.NewProc("EndDialog")
	closeGetItem    = user32.NewProc("GetDlgItem")
	closeGetRect    = user32.NewProc("GetWindowRect")
	closeCallback   = windows.NewCallback(closeProc)
	closeBrushColor = gdi32.NewProc("SetDCBrushColor")
	rememberBounds  = rect{24, 224, 120, controlHeight}
	closeButtons    = [...]struct {
		id            closeChoice
		bounds        rect
		label, detail string
	}{
		{closeToTray, rect{24, 62, 360, 68}, "最小化到托盘", "继续在后台运行，单击托盘图标可恢复。"},
		{closeExit, rect{24, 140, 360, 68}, "完全退出", "关闭主窗口和悬浮窗，停止后台运行。"},
		{closeRemember, rememberBounds, rememberLabel, ""},
		{closeCancel, rect{296, 224, 88, controlHeight}, "取消", ""},
	}
)

func (a *desktop) closeDialog() closeChoice {
	form := closeTemplate{style: closeStyle}
	// 收起和最小化的主窗口不能连带隐藏从托盘发起的确认对话框。
	owner := a.hwnd
	visible, _, _ := isWindowVisible.Call(owner)
	iconic, _, _ := isIconic.Call(owner)
	if visible == 0 || iconic != 0 {
		owner = 0
	}
	result, _, _ := showCloseDialog.Call(a.instance, uintptr(unsafe.Pointer(&form)), owner, closeCallback, 0)
	switch closeChoice(result) {
	case closeToTray, closeExit, closeCancel:
		return closeChoice(result)
	}
	// 资源不足或系统拒绝创建对话框时仍然允许用户取消和退出。
	if !a.tray.disposed {
		msg := wide("如何关闭额度助手？\n\n是　　最小化到托盘\n否　　完全退出\n取消　保持现状")
		id, _, _ := messageBox.Call(owner, uintptr(unsafe.Pointer(msg)), uintptr(unsafe.Pointer(wide(title))), 0x23)
		switch id {
		case 6:
			return closeToTray
		case 7:
			return closeExit
		}
	}
	return closeCancel
}

func (a *desktop) positionDialog(h uintptr, width, height int) {
	var frame windows.Rect
	frame.Right, frame.Bottom = int32(a.px(width)), int32(a.px(height))
	adjustWindowRect.Call(uintptr(unsafe.Pointer(&frame)), closeStyle, 0, 1)
	w, ht := frame.Right-frame.Left, frame.Bottom-frame.Top
	monitor, _, _ := monitorFromWindow.Call(a.hwnd, 2)
	info := monitorInfo{size: uint32(unsafe.Sizeof(monitorInfo{}))}
	getMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&info)))
	anchor := info.work
	visible, _, _ := isWindowVisible.Call(a.hwnd)
	iconic, _, _ := isIconic.Call(a.hwnd)
	if visible != 0 && iconic == 0 {
		closeGetRect.Call(a.hwnd, uintptr(unsafe.Pointer(&anchor)))
	}
	x := max(info.work.Left, min((anchor.Left+anchor.Right-w)/2, info.work.Right-w))
	y := max(info.work.Top, min((anchor.Top+anchor.Bottom-ht)/2, info.work.Bottom-ht))
	setWindowPos.Call(h, 0, uintptr(x), uintptr(y), uintptr(w), uintptr(ht), 0x14)
}

func (a *desktop) initCloseDialog(h uintptr) bool {
	a.tray.prompt = h
	setText(h, title)
	a.positionDialog(h, dialogWidth, closeHeight)
	for _, btn := range closeButtons {
		r := btn.bounds
		x, y := a.px(r.x), a.px(r.y)
		name := btn.label
		if btn.detail != "" {
			name += "，" + btn.detail
		}
		style := uintptr(bsOwnerDraw)
		if btn.id == closeRemember {
			style = 3 // BS_AUTOCHECKBOX，使用原生勾选状态、空格键及辅助功能。
		}
		child, _, _ := createWindow.Call(0, uintptr(unsafe.Pointer(wide("BUTTON"))), uintptr(unsafe.Pointer(wide(name))),
			wsChild|0x10000000|wsTabStop|style, uintptr(x), uintptr(y), uintptr(a.px(r.x+r.w)-x), uintptr(a.px(r.y+r.h)-y),
			h, uintptr(btn.id), a.instance, 0)
		if child == 0 {
			return false
		}
		if btn.id == closeRemember {
			sendMessage.Call(child, wmSetFont, a.font(fontKey{14, 400, false}), 0)
			styleRememberBox(child)
		}
	}
	return true
}

func closeProc(h uintptr, m uint32, w, l uintptr) uintptr {
	a := app
	switch m {
	case 0x0110: // WM_INITDIALOG
		a.tray.rememberClose = false
		if !a.initCloseDialog(h) {
			endCloseDialog.Call(h, 0)
			return 1
		}
		first, _, _ := closeGetItem.Call(h, uintptr(closeToTray))
		setFocus.Call(first)
		return 0 // 子控件在初始化时创建，需要自行指定默认焦点。
	case 0x0018: // WM_SHOWWINDOW
		if w != 0 {
			setForegroundWindow.Call(h)
		}
	case wmCommand:
		switch id := closeChoice(w & 0xffff); id {
		case 1: // IDOK，键盘确认仅作用于当前焦点按钮。
			clickDialogFocus(h, uintptr(closeToTray), uintptr(closeExit), uintptr(closeRemember), uintptr(closeCancel))
		case closeToTray, closeExit, closeCancel:
			if w>>16 == 0 {
				if id != closeCancel {
					check, _, _ := closeGetItem.Call(h, uintptr(closeRemember))
					checked, _, _ := sendMessage.Call(check, 0xf0, 0, 0) // BM_GETCHECK
					a.tray.rememberClose = checked == 1
				}
				endCloseDialog.Call(h, uintptr(id))
			}
		}
		return 1
	case 0x0138, 0x0135: // WM_CTLCOLORSTATIC / WM_CTLCOLORBTN
		setTextColor.Call(w, body.bgr())
		setBkColor.Call(w, white.bgr())
		closeBrushColor.Call(w, white.bgr())
		brush, _, _ := getStockObject.Call(18) // DC_BRUSH
		return brush
	case wmClose:
		endCloseDialog.Call(h, uintptr(closeCancel))
		return 1
	case wmDestroy:
		a.tray.prompt = 0
	case wmEraseBkgnd:
		return 1
	case wmPaint:
		var p paintStruct
		dc, _, _ := beginPaint.Call(h, uintptr(unsafe.Pointer(&p)))
		if c := a.newCanvas(rect{0, 0, dialogWidth, closeHeight}); c != nil {
			c.drawCloseBackground()
			c.commit(dc)
		}
		endPaint.Call(h, uintptr(unsafe.Pointer(&p)))
		return 1
	case wmDrawItem:
		if l == 0 {
			return 0
		}
		item := *(**drawItem)(unsafe.Pointer(&l))
		for i, btn := range closeButtons {
			if btn.id != closeChoice(item.ID) {
				continue
			}
			if c := a.newCanvas(btn.bounds); c != nil {
				c.drawCloseButton(i, item.State&1 != 0, item.State&0x10 != 0)
				c.commit(item.DC)
			}
			return 1
		}
	}
	return 0
}

// 仅转发给当前对话框中明确允许的按钮，避免焦点切换时误触其他窗口。
func clickDialogFocus(h uintptr, ids ...uintptr) bool {
	focus, _, _ := getFocus.Call()
	if focus != 0 {
		for _, id := range ids {
			if item, _, _ := closeGetItem.Call(h, id); item == focus {
				sendMessage.Call(item, 0x00f5, 0, 0) // BM_CLICK
				return true
			}
		}
	}
	return false
}

func (c *canvas) drawCloseBackground() {
	c.box(rect{0, 0, dialogWidth, closeHeight}, 0, white)
	c.dialogHeading("如何关闭额度助手？", 360)
}

func (c *canvas) drawCloseButton(index int, pressed, focused bool) {
	btn := closeButtons[index]
	if btn.id == closeRemember {
		return
	} // 原生复选框使用独立绘制过程。
	r := btn.bounds
	if btn.id == closeCancel {
		c.button(r, white, secondaryButton, buttonState{pressed: pressed, focused: focused}, btn.label, "")
		return
	}
	c.box(r, 0, white)
	line, bg := border, white
	if focused {
		line = blue
	}
	if pressed {
		bg = selectedFill
	}
	c.frame(r, controlRadius, line, bg)
	x, y := r.x+32, r.y+r.h/2
	if btn.id == closeToTray {
		c.dot(x, y, 17, selectedFill)
		c.icon("tray", x, y, blueText)
	} else {
		c.dot(x, y, 17, pale)
		c.icon("power", x, y, ink)
	}
	c.text(rect{r.x + 62, r.y + 9, r.w - 76, 26}, btn.label, -15, ink, left)
	c.text(rect{r.x + 62, r.y + 34, r.w - 76, 24}, btn.detail, captionSize, body, left)
}
