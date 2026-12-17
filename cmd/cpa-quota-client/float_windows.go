package main

import (
	"time"
	"unsafe"

	"github.com/Kingderman/cpa-quota-client/internal/codexstats"
	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
	"golang.org/x/sys/windows"
)

// 独立的无激活工具窗不以主窗为 owner，以便主窗最小化后继续显示。
// 主窗仍独占消息循环、指标读取器和退出流程。
const (
	floatClass   = "CPAQuotaFloat.v1"
	floatStyle   = 0x08000000 | 0x00080000 | 0x80 | 0x08 // NOACTIVATE | LAYERED | TOOLWINDOW | TOPMOST
	floatHitTest = 0x0084
	floatMove    = 0x0216
	floatCaption = 2
	floatClient  = 1
)

var (
	floatLayer   = user32.NewProc("UpdateLayeredWindow")
	floatBounds  = user32.NewProc("GetWindowRect")
	floatMonitor = user32.NewProc("MonitorFromRect")
	floatFlush   = gdi32.NewProc("GdiFlush")
	floatProc    uintptr
)

type floatWindow struct {
	hwnd                      uintptr
	shown                     bool
	hint                      uintptr
	hintShown, moving, skipUp bool
	pressedID                 string
	currentID                 string
	started                   time.Time
	saved                     quotaclient.FloatSettings
	persist                   func(quotaclient.FloatSettings) error
}

func (a *desktop) floatVisible() bool { return a.float.hwnd != 0 && a.float.shown }

func (a *desktop) floatSelect(s codexstats.Session) {
	a.float.currentID, a.float.started = s.ID, s.StartedAt
	a.syncFastMotion(time.Now())
	// 小窗未固定会话时跟随浮窗。下一次采样可能完全相同，不能等它触发重绘。
	if a.hwnd != 0 && a.mini() && a.listing() {
		a.updateControl(idSessionPick)
		a.updateControl(idSpeed)
		a.updateControl(idCache)
	}
	a.refreshFloat()
}

// 先匹配同一轮，其次是同一会话的新任务，最后才回到稳定排序的首项。
// 选中任务有新输出不改变其他任务的次序，悬浮窗切换也不改动主窗的详情。
func (a *desktop) floatIndex() int {
	fallback := 0
	for i, s := range a.sessions {
		if a.float.currentID != "" && a.float.currentID == s.ID {
			if a.float.started.Equal(s.StartedAt) {
				return i
			}
			fallback = i
		}
	}
	return fallback
}

func (a *desktop) nextFloatSession() {
	if n := len(a.sessions); n > 1 {
		a.floatSelect(a.sessions[(a.floatIndex()+1)%n])
	}
}

func (a *desktop) createFloat() bool {
	if a.float.hwnd != 0 {
		return true
	}
	// 仅由唯一界面线程注册一次，重建悬浮窗时复用同一回调。
	if floatProc == 0 {
		floatProc = windows.NewCallback(floatWindowProc)
	}
	cursor, _, _ := loadCursor.Call(0, 32512)
	wc := windowClass{Style: 8, WndProc: floatProc, Instance: a.instance, Cursor: cursor, ClassName: wide(floatClass)} // CS_DBLCLKS
	wc.Size = uint32(unsafe.Sizeof(wc))
	if ok, _, err := registerClass.Call(uintptr(unsafe.Pointer(&wc))); ok == 0 && err != windows.ERROR_CLASS_ALREADY_EXISTS {
		return false
	}
	w, h := a.px(floatWidth), a.px(floatHeight)
	hwnd, _, _ := createWindow.Call(floatStyle, uintptr(unsafe.Pointer(wc.ClassName)), uintptr(unsafe.Pointer(wide(title))), 0x80000000, 0, 0, uintptr(w), uintptr(h), 0, 0, a.instance, 0)
	if hwnd == 0 {
		return false
	}
	a.float.hwnd = hwnd
	if s := a.float.saved; s.Window != (windows.Rect{}) {
		// 原屏幕断开时由 Windows 选最近的显示器。
		monitor, _, _ := floatMonitor.Call(uintptr(unsafe.Pointer(&s.Window)), 2)
		if work, ok := floatWork(monitor); ok {
			a.moveFloat(floatPlacement(s, work, int32(w), int32(h)), work)
			return true
		}
	}
	monitor, _, _ := monitorFromWindow.Call(a.hwnd, 2)
	if work, ok := floatWork(monitor); ok {
		gap := int32(a.px(12))
		x, y := work.Right-int32(w)-gap, work.Top+gap
		a.moveFloat(windows.Rect{Left: x, Top: y, Right: x + int32(w), Bottom: y + int32(h)}, work)
	}
	return true
}

func floatWork(monitor uintptr) (windows.Rect, bool) {
	info := monitorInfo{size: uint32(unsafe.Sizeof(monitorInfo{}))}
	ok, _, _ := getMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&info)))
	return info.work, ok != 0
}

func floatClamp(r, work windows.Rect) windows.Rect {
	w, h := r.Right-r.Left, r.Bottom-r.Top
	x := max(work.Left, min(r.Left, work.Right-w))
	y := max(work.Top, min(r.Top, work.Bottom-h))
	return windows.Rect{Left: x, Top: y, Right: x + w, Bottom: y + h}
}

func (a *desktop) moveFloat(r, work windows.Rect) {
	pos := floatClamp(r, work)
	setWindowPos.Call(a.float.hwnd, 0, uintptr(pos.Left), uintptr(pos.Top), 0, 0, 0x15) // NOSIZE | NOACTIVATE | NOZORDER
}

func (a *desktop) fitFloat() {
	var r windows.Rect
	if ok, _, _ := floatBounds.Call(a.float.hwnd, uintptr(unsafe.Pointer(&r))); ok == 0 {
		return
	}
	monitor, _, _ := monitorFromWindow.Call(a.float.hwnd, 2)
	if work, ok := floatWork(monitor); ok {
		a.moveFloat(r, work)
	}
}

func (a *desktop) showFloat() bool {
	if a.floatVisible() {
		return true
	}
	if !a.createFloat() {
		return false
	}
	a.fitFloat()
	if i := a.selectedIndex(); i >= 0 {
		a.floatSelect(a.sessions[i])
	}
	if !a.renderFloat() {
		a.destroyFloat()
		return false
	}
	showWindow.Call(a.float.hwnd, swShowNoActivate)
	visible, _, _ := isWindowVisible.Call(a.float.hwnd)
	a.float.shown = visible != 0
	if a.float.shown {
		a.syncFastMotion(time.Now())
		a.rememberFloat()
	}
	return a.float.shown
}

func (a *desktop) hideFloat() {
	if a.float.hwnd == 0 {
		return
	}
	a.hideFloatHint()
	a.float.shown = false
	if !a.panelVisible() {
		a.pauseFastStatus()
	}
	a.syncFastMotion(time.Now())
	showWindow.Call(a.float.hwnd, swHide)
	setText(a.float.hwnd, title)
	a.rememberFloat()
}

func (a *desktop) destroyFloat() {
	if h := a.float.hwnd; h != 0 {
		destroyWindow.Call(h)
	}
}

func (a *desktop) refreshFloat() {
	if a.floatVisible() {
		a.renderFloat()
		if a.float.hintShown {
			a.renderHint()
		}
	}
}

// GDI 在不透明底色上排字，再一次性设置圆角、阴影和预乘 alpha。
func (a *desktop) renderFloat() bool {
	return a.drawDialFrame(true)
}

func (a *desktop) drawDialFrame(labels bool) bool {
	c := a.newCanvas(rect{0, 0, floatWidth, floatHeight})
	if c == nil {
		return false
	}
	defer c.close()
	view := a.floatReading()
	c.drawFloat(view)
	var label string
	if labels {
		label = view.label()
	}
	return c.applyLayer(a.float.hwnd, label)
}

func (c *canvas) applyLayer(hwnd uintptr, label string) bool {
	src := [2]int32{}
	size := [2]int32{int32(c.width), int32(c.height)}
	blend := [4]byte{0, 0, 255, 1} // AC_SRC_OVER，整体不透明度 255，AC_SRC_ALPHA
	ok, _, _ := floatLayer.Call(hwnd, 0, 0, uintptr(unsafe.Pointer(&size)), c.dc, uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), 2)
	if ok != 0 && label != "" {
		setText(hwnd, label)
	}
	return ok != 0
}

// 优先向屏幕内侧展开。上下边缘独立夹紧，仪表自身位置不变。
func floatHintRect(gauge, work windows.Rect, w, h int32) windows.Rect {
	x := gauge.Right
	if work.Right-gauge.Right < w && gauge.Left-work.Left > work.Right-gauge.Right {
		x = gauge.Left - w
	}
	y := gauge.Top + (gauge.Bottom-gauge.Top-h)/2
	return floatClamp(windows.Rect{Left: x, Top: y, Right: x + w, Bottom: y + h}, work)
}

func (a *desktop) renderHint() bool {
	c := a.newCanvas(rect{0, 0, hintWidth, hintHeight})
	if c == nil {
		return false
	}
	defer c.close()
	view := a.floatReading()
	c.drawFloatHint(view)
	return c.applyLayer(a.float.hint, view.label())
}

func (a *desktop) showFloatHint(nonClient bool) {
	f := &a.float
	if !a.floatVisible() || f.moving || a.tray.asking || a.tray.menu {
		return
	}
	// 客户区和非客户区分别向系统登记离开通知，不能让拖动环成为悬停盲区。
	track := mouseTrack{Window: f.hwnd, Flags: 2}
	if nonClient {
		track.Flags |= 0x10
	}
	track.Size = uint32(unsafe.Sizeof(track))
	if ok, _, _ := trackMouseEvent.Call(uintptr(unsafe.Pointer(&track))); ok == 0 || f.hintShown {
		return
	}
	var r windows.Rect
	if ok, _, _ := floatBounds.Call(f.hwnd, uintptr(unsafe.Pointer(&r))); ok == 0 {
		return
	}
	monitor, _, _ := monitorFromWindow.Call(f.hwnd, 2)
	work, ok := floatWork(monitor)
	if !ok {
		return
	}
	w, h := int32(a.px(hintWidth)), int32(a.px(hintHeight))
	loc := floatHintRect(r, work, w, h)
	if f.hint == 0 {
		// WS_EX_TRANSPARENT 使提示窗鼠标穿透。以仪表为所有者，销毁时一并释放。
		f.hint, _, _ = createWindow.Call(floatStyle|0x20, uintptr(unsafe.Pointer(wide(floatClass))), uintptr(unsafe.Pointer(wide(title))), 0x80000000, uintptr(loc.Left), uintptr(loc.Top), uintptr(w), uintptr(h), f.hwnd, 0, a.instance, 0)
		if f.hint == 0 {
			return
		}
	}
	setWindowPos.Call(f.hint, 0, uintptr(loc.Left), uintptr(loc.Top), 0, 0, 0x15)
	if !a.renderHint() {
		return
	}
	f.hintShown = true
	if visible, _, _ := isWindowVisible.Call(f.hwnd); visible != 0 {
		showWindow.Call(f.hint, swShowNoActivate)
	}
}

func (a *desktop) hideFloatHint() {
	f := &a.float
	if f.hintShown {
		f.hintShown = false
		showWindow.Call(f.hint, swHide)
		setText(f.hint, title)
	}
}

func floatWindowProc(h uintptr, m uint32, w, l uintptr) uintptr {
	a := app
	if a != nil && h == a.float.hwnd {
		switch m {
		case 0x0021:
			return 3 // WM_MOUSEACTIVATE，MA_NOACTIVATE
		case floatHitTest:
			var r windows.Rect
			if ok, _, _ := floatBounds.Call(h, uintptr(unsafe.Pointer(&r))); ok != 0 {
				x, y := int(int16(l))-int(r.Left), int(int16(l>>16))-int(r.Top)
				return a.floatHit(x, y)
			}
		case wmSetCursor:
			cursor := uintptr(32646) // IDC_SIZEALL
			if uint16(l) == floatClient {
				cursor = 32649
			} // IDC_HAND
			hc, _, _ := loadCursor.Call(0, cursor)
			setCursor.Call(hc)
			return 1
		case wmMouseMove, 0x00a0:
			a.showFloatHint(m == 0x00a0)
			return 0
		case wmMouseLeave, 0x02a2:
			a.hideFloatHint()
			return 0
		case 0x0231, 0x0232: // WM_ENTERSIZEMOVE / WM_EXITSIZEMOVE
			a.float.moving = m == 0x0231
			a.hideFloatHint()
			if !a.float.moving && a.floatVisible() {
				a.rememberFloat()
			}
		case floatMove: // WM_MOVING 地址只在此消息期间有效。
			if l != 0 {
				r := *(**windows.Rect)(unsafe.Pointer(&l))
				mon, _, _ := floatMonitor.Call(l, 2)
				if work, ok := floatWork(mon); ok {
					*r = floatClamp(*r, work)
					return 1
				}
			}
		case 0x007e, 0x001a: // WM_DISPLAYCHANGE / WM_SETTINGCHANGE
			a.hideFloatHint()
			a.fitFloat()
		case wmLButtonDown:
			a.float.pressedID = a.float.currentID
			a.float.skipUp = false
			return 0
		case 0x0202: // WM_LBUTTONUP，只有切换区域会收到客户区点击。
			if !a.float.skipUp {
				a.nextFloatSession()
			}
			a.float.skipUp = false
			return 0
		case 0x00a3, 0x0203: // WM_NCLBUTTONDBLCLK / WM_LBUTTONDBLCLK
			// 双击还原主窗，撤销第一击的切换，不让第二次抬起再换一次。
			if m == 0x0203 {
				a.float.skipUp = true
				for _, s := range a.sessions {
					if s.ID == a.float.pressedID {
						a.floatSelect(s)
						break
					}
				}
			}
			a.hideFloatHint()
			a.revealMain()
			return 0
		case 0x00a5, 0x0205, 0x007b: // 非客户区、客户区右键和 WM_CONTEXTMENU
			a.hideFloatHint()
			a.showTrayMenu()
			return 0
		case wmClose:
			a.setFloatVisible(false)
			return 0
		case wmDestroy:
			// 完全退出或系统销毁窗口并非手动关闭，不更改下次启动的开关。
			a.float = floatWindow{saved: a.float.saved, persist: a.float.persist}
		}
	}
	value, _, _ := defWindowProc.Call(h, uintptr(m), w, l)
	return value
}
