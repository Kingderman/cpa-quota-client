package main

import (
	"errors"
	"unsafe"

	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
	"golang.org/x/sys/windows"
)

var (
	trayNotifyIcon  = windows.NewLazySystemDLL("shell32.dll").NewProc("Shell_NotifyIconW")
	trayCreateMenu  = user32.NewProc("CreatePopupMenu")
	trayDestroyMenu = user32.NewProc("DestroyMenu")
	trayAppendMenu  = user32.NewProc("AppendMenuW")
	trayTrackMenu   = user32.NewProc("TrackPopupMenu")
	trayCursor      = user32.NewProc("GetCursorPos")
	taskbarCreated  = func() uint32 {
		id, _, _ := user32.NewProc("RegisterWindowMessageW").Call(uintptr(unsafe.Pointer(wide("TaskbarCreated"))))
		return uint32(id)
	}()
)

const (
	trayID          = 1
	trayAdd         = 0
	trayRemove      = 2
	trayVersion     = 4
	trayOpen        = 401
	trayToggleFloat = 402
	trayExit        = 403
	trayCheckUpdate = 404
)

// 与 NOTIFYICONDATAW 保持同一 ABI。共享应用图标由系统释放。
type notifyIconData struct {
	Size                uint32
	Window              uintptr
	ID, Flags, Callback uint32
	Icon                uintptr
	Tip                 [128]uint16
	State, StateMask    uint32
	Info                [256]uint16
	Version             uint32
	InfoTitle           [64]uint16
	InfoFlags           uint32
	GUID                windows.GUID
	BalloonIcon         uintptr
}

type trayState struct {
	icon, prompt                   uintptr
	ready, wanted, modern          bool
	hidden, asking, menu, disposed bool
	defaultClose                   closeChoice
	rememberClose                  bool // 只在当前关闭询问中有效。
	// 集成测试可注入系统边界，正式运行均为 nil。
	notify  func(uint32) bool
	ask     func() closeChoice
	track   func(menu uintptr, x, y int32) int
	persist func(closeChoice) error
}

var closeModes = map[closeChoice]quotaclient.CloseMode{
	closeAsk:    quotaclient.AskOnClose,
	closeToTray: quotaclient.HideOnClose,
	closeExit:   quotaclient.ExitOnClose,
}

func loadCloseChoice() closeChoice {
	mode := quotaclient.LoadCloseMode()
	for choice, value := range closeModes {
		if mode == value {
			return choice
		}
	}
	return closeAsk
}

func (a *desktop) saveCloseChoice(choice closeChoice) error {
	mode, valid := closeModes[choice]
	if !valid {
		return errors.New("退出方式无效。")
	}
	if choice == a.tray.defaultClose {
		return nil
	}
	var err error
	if save := a.tray.persist; save != nil {
		err = save(choice)
	} else {
		err = quotaclient.SaveCloseMode(mode)
	}
	if err != nil {
		return err
	}
	a.tray.defaultClose = choice
	a.syncCloseDraft()
	return nil
}

func (t *trayState) hasCloseDefault() bool {
	return t.defaultClose == closeToTray || t.defaultClose == closeExit
}

func (a *desktop) notifyTray(op uint32) bool {
	if a.tray.notify != nil {
		return a.tray.notify(op)
	}
	data := notifyIconData{Window: a.hwnd, ID: trayID}
	data.Size = uint32(unsafe.Sizeof(data))
	switch op {
	case trayAdd:
		data.Callback, data.Icon = wmTray, a.tray.icon
		data.Flags = 1 | 2 | 4 | 0x80 // NIF_MESSAGE | NIF_ICON | NIF_TIP | NIF_SHOWTIP
		copy(data.Tip[:], windows.StringToUTF16(title+" · 右键管理悬浮窗"))
	case trayVersion:
		data.Version = 4 // NOTIFYICON_VERSION_4
	}
	ok, _, _ := trayNotifyIcon.Call(uintptr(op), uintptr(unsafe.Pointer(&data)))
	if ok == 0 && op == trayAdd {
		// Explorer 有时因显示配置变化广播 TaskbarCreated，但保留了旧图标。
		ok, _, _ = trayNotifyIcon.Call(1, uintptr(unsafe.Pointer(&data))) // NIM_MODIFY
	}
	return ok != 0
}

func (a *desktop) ensureTray() bool {
	t := &a.tray
	if t.disposed || a.hwnd == 0 {
		return false
	}
	t.wanted = true
	if !t.ready {
		t.ready = a.notifyTray(trayAdd)
		t.modern = t.ready && a.notifyTray(trayVersion)
	}
	return t.ready
}

func (a *desktop) restoreTray() {
	t := &a.tray
	if (!t.wanted && !t.ready) || t.disposed {
		return
	}
	t.ready = false
	if !a.ensureTray() {
		// 任务栏恢复失败时先把窗口放回桌面。定时器继续尝试补注册。
		if visible, _, _ := isWindowVisible.Call(a.hwnd); visible == 0 {
			t.hidden = false
			showWindow.Call(a.hwnd, swShowNoActivate)
			a.sample()
		}
	}
}

func (a *desktop) disposeTray() {
	t := &a.tray
	t.disposed = true
	if t.prompt != 0 {
		endCloseDialog.Call(t.prompt, uintptr(closeCancel))
	}
	a.destroyFloat()
	if t.ready {
		a.notifyTray(trayRemove)
	}
	t.ready, t.wanted, t.modern = false, false, false
}

func (a *desktop) trayEvent(w, l uintptr) {
	t := &a.tray
	if !t.ready || t.disposed || t.menu {
		return
	}
	if t.modern {
		if uint16(l>>16) != trayID {
			return
		}
		switch uint16(l) {
		case 0x400, 0x401, 0x203: // NIN_SELECT、NIN_KEYSELECT、双击
			a.revealMain()
		case 0x7b: // WM_CONTEXTMENU
			x, y := int32(int16(w)), int32(int16(w>>16))
			if x == -1 && y == -1 {
				a.showTrayMenu()
			} else {
				a.trayMenuAt(x, y)
			}
		}
	} else if w == trayID {
		// 兼容未能协商 V4 的 Shell。V4 模式下不能再响应旧右键事件。
		switch l {
		case 0x202:
			a.revealMain() // WM_LBUTTONUP
		case 0x205:
			a.showTrayMenu() // WM_RBUTTONUP
		}
	}
}

func (a *desktop) showTrayMenu() {
	var p [2]int32
	trayCursor.Call(uintptr(unsafe.Pointer(&p)))
	a.trayMenuAt(p[0], p[1])
}

func (a *desktop) trayMenuAt(x, y int32) {
	if a.tray.asking || a.tray.menu || a.tray.disposed || a.update.startup.prompting {
		return
	}
	a.tray.menu = true
	defer func() { a.tray.menu = false }()
	menu, _, _ := trayCreateMenu.Call()
	if menu == 0 {
		a.revealMain()
		return
	}
	defer trayDestroyMenu.Call(menu)
	for _, item := range []struct {
		id    int
		label string
	}{
		{trayOpen, "显示主窗口"},
		{trayToggleFloat, a.label(idFloat)},
		{trayCheckUpdate, controls[idCheckUpdate].label},
		{0, ""},
		{trayExit, "退出应用"},
	} {
		flags := uintptr(0)
		if item.id == 0 {
			flags = 0x800 // MF_SEPARATOR
		} else if item.id == trayCheckUpdate && !a.enabled(idCheckUpdate) {
			flags = 0x01 // MF_GRAYED
		}
		if ok, _, _ := trayAppendMenu.Call(menu, flags, uintptr(item.id), uintptr(unsafe.Pointer(wide(item.label)))); ok == 0 {
			a.revealMain()
			return
		}
	}
	pick := a.tray.track
	if pick == nil {
		pick = a.pickTrayItem
	}
	a.trayCommand(pick(menu, x, y))
}

func (a *desktop) pickTrayItem(menu uintptr, x, y int32) int {
	// 托盘弹出菜单需要前台所有者和收尾 WM_NULL，才能在点击别处时正常消失。
	setForegroundWindow.Call(a.hwnd)
	id, _, _ := trayTrackMenu.Call(menu, 0x182, uintptr(x), uintptr(y), 0, a.hwnd, 0) // RETURNCMD | NONOTIFY | RIGHTBUTTON
	postMessage.Call(a.hwnd, 0, 0, 0)
	return int(id)
}

func (a *desktop) trayCommand(id int) {
	if a.tray.disposed || a.tray.asking || a.banked.confirming || a.update.startup.prompting {
		return
	}
	switch id {
	case trayOpen:
		a.revealMain()
	case trayToggleFloat:
		a.setFloatVisible(!a.floatVisible())
	case trayCheckUpdate:
		if !a.enabled(idCheckUpdate) {
			return
		}
		// 托盘和悬浮窗共用设置页的入口，从而能看到当前版本和检查结果。
		a.changePage(settings, "")
		a.revealMain()
		a.command(idCheckUpdate, 0)
	case trayExit:
		// 悬浮窗和托盘共享菜单。显式退出不使用主窗口的关闭偏好。
		destroyWindow.Call(a.hwnd)
	}
}

func (a *desktop) revealMain() {
	if a.tray.disposed || a.update.startup.prompting {
		return
	}
	if a.tray.asking || a.banked.confirming {
		if a.tray.prompt != 0 {
			setForegroundWindow.Call(a.tray.prompt)
		}
		return
	}
	a.tray.hidden = false
	a.recheckAfterHost()
	a.refresh()
	showWindow.Call(a.hwnd, swRestore)
	setForegroundWindow.Call(a.hwnd)
	a.sample()
}

func (a *desktop) shouldSample() bool {
	return !a.tray.disposed && (a.panelVisible() || a.floatVisible())
}

func (a *desktop) setFloatVisible(on bool) {
	if a.tray.disposed || a.tray.asking || on == a.floatVisible() {
		return
	}
	if on {
		if !a.showFloat() {
			popup("暂时无法打开悬浮窗，请稍后重试。")
			return
		}
		a.sample()
	} else {
		a.hideFloat()
		if !a.panelVisible() {
			a.epoch++
		}
	}
	a.updateControl(idFloat)
}

func (a *desktop) requestClose() {
	a.stopMetricMotion()
	a.stopPriceMotion()
	t := &a.tray
	if t.asking || t.disposed || a.banked.confirming || a.update.startup.prompting {
		return
	}
	t.asking = true
	t.rememberClose = false
	defer func() { t.asking, t.rememberClose = false, false }()
	choice := t.defaultClose
	// 没有有效托盘时仍让用户选择完全退出，不能把窗口藏起来。
	if !t.hasCloseDefault() || (choice == closeToTray && !a.ensureTray()) {
		ask := t.ask
		if ask == nil {
			ask = a.closeDialog
		}
		choice = ask()
	}
	if t.disposed || (choice != closeToTray && choice != closeExit) {
		return
	}
	if choice == closeToTray && !a.ensureTray() {
		const reason = "暂时无法连接系统托盘，主窗口将继续显示。"
		a.note(reason)
		if t.ask == nil {
			popup(reason)
		}
		return
	}
	if t.rememberClose {
		if err := a.saveCloseChoice(choice); err != nil {
			const reason = "未能记住退出方式，本次仍按所选方式关闭。"
			a.note(reason)
			if t.ask == nil {
				popup(reason)
			}
			if t.disposed {
				return
			}
		}
	}
	switch choice {
	case closeToTray:
		t.hidden = true
		a.cancelRequests()
		showWindow.Call(a.hwnd, swHide)
		if !a.floatVisible() {
			a.epoch++
		}
	case closeExit:
		destroyWindow.Call(a.hwnd)
	}
}
