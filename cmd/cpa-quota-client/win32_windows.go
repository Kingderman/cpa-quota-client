package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// 只使用 Windows 系统 DLL；所有携带 Go 缓冲区地址的调用均为同步 Win32 调用。
var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	getModuleHandle     = kernel32.NewProc("GetModuleHandleW")
	registerClass       = user32.NewProc("RegisterClassExW")
	createWindow        = user32.NewProc("CreateWindowExW")
	defWindowProc       = user32.NewProc("DefWindowProcW")
	destroyWindow       = user32.NewProc("DestroyWindow")
	showWindow          = user32.NewProc("ShowWindow")
	setWindowPos        = user32.NewProc("SetWindowPos")
	adjustWindowRect    = user32.NewProc("AdjustWindowRectEx")
	isWindowVisible     = user32.NewProc("IsWindowVisible")
	invalidateRect      = user32.NewProc("InvalidateRect")
	beginPaint          = user32.NewProc("BeginPaint")
	endPaint            = user32.NewProc("EndPaint")
	getFocus            = user32.NewProc("GetFocus")
	getKeyState         = user32.NewProc("GetKeyState")
	setCursor           = user32.NewProc("SetCursor")
	trackMouseEvent     = user32.NewProc("TrackMouseEvent")
	monitorFromWindow   = user32.NewProc("MonitorFromWindow")
	getMonitorInfo      = user32.NewProc("GetMonitorInfoW")
	isIconic            = user32.NewProc("IsIconic")
	setFocus            = user32.NewProc("SetFocus")
	enableWindow        = user32.NewProc("EnableWindow")
	setWindowText       = user32.NewProc("SetWindowTextW")
	getWindowText       = user32.NewProc("GetWindowTextW")
	loadCursor          = user32.NewProc("LoadCursorW")
	loadIcon            = user32.NewProc("LoadIconW")
	setTimer            = user32.NewProc("SetTimer")
	killTimer           = user32.NewProc("KillTimer")
	sendMessage         = user32.NewProc("SendMessageW")
	postMessage         = user32.NewProc("PostMessageW")
	postQuitMessage     = user32.NewProc("PostQuitMessage")
	getMessage          = user32.NewProc("GetMessageW")
	isDialogMessage     = user32.NewProc("IsDialogMessageW")
	translateMessage    = user32.NewProc("TranslateMessage")
	dispatchMessage     = user32.NewProc("DispatchMessageW")
	findWindow          = user32.NewProc("FindWindowW")
	setForegroundWindow = user32.NewProc("SetForegroundWindow")
	messageBox          = user32.NewProc("MessageBoxW")
	setProcessDPIAware  = user32.NewProc("SetProcessDPIAware")
	getDC               = user32.NewProc("GetDC")
	releaseDC           = user32.NewProc("ReleaseDC")
	getDeviceCaps       = gdi32.NewProc("GetDeviceCaps")
	createFont          = gdi32.NewProc("CreateFontW")
	deleteObject        = gdi32.NewProc("DeleteObject")
	getStockObject      = gdi32.NewProc("GetStockObject")
)

const (
	wsCaption     = 0x00c00000
	wsSysMenu     = 0x00080000
	wsMinimizeBox = 0x00020000
	wsChild       = 0x40000000
	wsTabStop     = 0x00010000
	wsGroup       = 0x00020000

	exControlParent   = 0x00010000
	dialogStyle       = wsCaption | wsSysMenu | wsMinimizeBox | 0x02000000 // WS_CLIPCHILDREN
	cwUseDefault      = 0x80000000
	swHide            = 0
	swShow            = 5
	swShowNoActivate  = 4
	swRestore         = 9
	wmClose           = 0x0010
	wmQueryEndSession = 0x0011
	wmEndSession      = 0x0016
	wmDestroy         = 0x0002
	wmSize            = 0x0005
	wmCommand         = 0x0111
	wmTimer           = 0x0113
	wmSetFont         = 0x0030
	wmPaint           = 0x000f
	wmEraseBkgnd      = 0x0014
	wmDrawItem        = 0x002b
	wmCtlColorEdit    = 0x0133
	wmSetCursor       = 0x0020
	wmMouseMove       = 0x0200
	wmMouseLeave      = 0x02a3
	wmMouseWheel      = 0x020a
	wmKeyDown         = 0x0100
	wmLButtonDown     = 0x0201
	wmAppStats        = 0x8000 + 3
	wmAppResult       = 0x8000 + 1
	wmAppReveal       = 0x8000 + 2
	wmTray            = 0x8000 + 4
	enSetFocus        = 0x0100
	enKillFocus       = 0x0200
	emLimitText       = 0x00c5
	enChange          = 0x0300
	bsOwnerDraw       = 0x000b
	ssOwnerDraw       = 0x000d
	esPassword        = 0x0020
	esAutoHScroll     = 0x0080
)

type windowClass struct {
	Size, Style                        uint32
	WndProc                            uintptr
	ClassExtra, WindowExtra            int32
	Instance, Icon, Cursor, Background uintptr
	MenuName, ClassName                *uint16
	SmallIcon                          uintptr
}

type winMsg struct {
	Window         uintptr
	Message        uint32
	WParam, LParam uintptr
	Time           uint32
	X, Y           int32
	Private        uint32
}

type monitorInfo struct {
	size          uint32
	monitor, work windows.Rect
	flags         uint32
}

// 调用者只传无 NUL 的常量 / 本机控件输入 / 经过协议验证的数据；
// 对不合规范的外来错误字符串也不把后续字节意外展示出来。
func wide(s string) *uint16 {
	p, err := windows.UTF16PtrFromString(s)
	if err != nil {
		return windows.StringToUTF16Ptr("")
	}
	return p
}

func setText(hwnd uintptr, value string) {
	setWindowText.Call(hwnd, uintptr(unsafe.Pointer(wide(value))))
}

func readText(hwnd uintptr, max int) string {
	buf := make([]uint16, max+1)
	n, _, _ := getWindowText.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return windows.UTF16ToString(buf[:int(n)])
}

func boolParam(on bool) uintptr {
	if on {
		return 1
	}
	return 0
}

func setEnabled(hwnd uintptr, on bool) { enableWindow.Call(hwnd, boolParam(on)) }
func popup(reason string) {
	messageBox.Call(0, uintptr(unsafe.Pointer(wide(reason))), uintptr(unsafe.Pointer(wide(title))), 0x10)
}

func desktopDPI() int {
	// 系统 DPI 感知：按主屏缩放布置，跨到不同 DPI 的显示器由 Windows 再缩放。
	setProcessDPIAware.Call()
	dc, _, _ := getDC.Call(0)
	if dc == 0 {
		return 96
	}
	defer releaseDC.Call(0, dc)
	dpi, _, _ := getDeviceCaps.Call(dc, 90) // LOGPIXELSY
	if dpi < 72 || dpi > 768 {
		return 96
	}
	return int(dpi)
}

func (a *desktop) px(n int) int { return (n*a.dpi + 48) / 96 }

func invalidate(h uintptr) {
	if h != 0 {
		invalidateRect.Call(h, 0, 0)
	}
}

type paintStruct struct {
	DC                 uintptr
	Erase              int32
	Paint              windows.Rect
	Restore, IncUpdate int32
	Reserved           [32]byte
}

type drawItem struct {
	Kind, ID, Index, Action, State uint32
	Hwnd, DC                       uintptr
	Rect                           windows.Rect
	Data                           uintptr
}

type mouseTrack struct {
	Size, Flags uint32
	Window      uintptr
	Time        uint32
}

func (a *desktop) create() bool {
	a.instance, _, _ = getModuleHandle.Call(0)
	cursor, _, _ := loadCursor.Call(0, 32512)
	icon, _, _ := loadIcon.Call(a.instance, 1)
	if icon == 0 {
		icon, _, _ = loadIcon.Call(0, 32512)
	}
	a.tray.icon = icon // LoadIcon 提供共享句柄，生命周期由系统管理。
	wc := windowClass{WndProc: windows.NewCallback(windowProc), Instance: a.instance, Cursor: cursor, Icon: icon, SmallIcon: icon, ClassName: wide(className)}
	wc.Size = uint32(unsafe.Sizeof(wc))
	if ok, _, _ := registerClass.Call(uintptr(unsafe.Pointer(&wc))); ok == 0 {
		return false
	}
	a.hwnd, _, _ = createWindow.Call(exControlParent, uintptr(unsafe.Pointer(wc.ClassName)), uintptr(unsafe.Pointer(wide(title))), dialogStyle, cwUseDefault, cwUseDefault, uintptr(a.px(pageWidth)), uintptr(a.px(pageHeight)), 0, 0, a.instance, 0)
	if a.hwnd == 0 {
		return false
	}
	a.positionWindow()
	for id := idHome; id < idEnd; id++ {
		spec := controls[id]
		class, style := "BUTTON", wsChild|bsOwnerDraw|wsTabStop
		switch spec.kind {
		case edit:
			class, style = "EDIT", wsChild|esAutoHScroll|wsTabStop
			if id == idKey {
				style |= esPassword
			}
		case readout:
			class, style = "STATIC", wsChild|ssOwnerDraw
		}
		b := spec.bounds
		x, y := a.px(b.x), a.px(b.y)
		h, _, _ := createWindow.Call(0, uintptr(unsafe.Pointer(wide(class))), uintptr(unsafe.Pointer(wide(spec.label))), uintptr(style), uintptr(x), uintptr(y), uintptr(a.px(b.x+b.w)-x), uintptr(a.px(b.y+b.h)-y), a.hwnd, uintptr(id), a.instance, 0)
		if h == 0 {
			destroyWindow.Call(a.hwnd)
			return false
		}
		a.handles[id] = h
		if spec.kind == edit {
			sendMessage.Call(h, wmSetFont, a.font(fontKey{15, 400, false}), 0)
			limit := map[int]uintptr{idURL: maxURL, idKey: maxKey, idFilter: 256}[id]
			sendMessage.Call(h, emLimitText, limit, 0)
		}
	}
	return true
}

func (a *desktop) positionWindow() {
	var frame windows.Rect
	adjustWindowRect.Call(uintptr(unsafe.Pointer(&frame)), dialogStyle, 0, exControlParent)
	fw, fh := int(frame.Right-frame.Left), int(frame.Bottom-frame.Top)
	monitor, _, _ := monitorFromWindow.Call(a.hwnd, 2)
	info := monitorInfo{size: uint32(unsafe.Sizeof(monitorInfo{}))}
	if ok, _, _ := getMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&info))); ok == 0 {
		setWindowPos.Call(a.hwnd, 0, 0, 0, uintptr(a.px(pageWidth)+fw), uintptr(a.px(pageHeight)+fh), 0x16)
		return
	}
	w, h := int(info.work.Right-info.work.Left), int(info.work.Bottom-info.work.Top)
	a.dpi = fitDPI(a.dpi, w-fw, h-fh)
	width, height := a.px(pageWidth)+fw, a.px(pageHeight)+fh
	x, y := int(info.work.Left)+(w-width)/2, int(info.work.Top)+(h-height)/2
	setWindowPos.Call(a.hwnd, 0, uintptr(x), uintptr(y), uintptr(width), uintptr(height), 0x14)
}
