package main

import (
	"strings"
	"unsafe"

	"github.com/Kingderman/cpa-quota-client/internal/clientupdate"
	"golang.org/x/sys/windows"
)

const (
	updateDialogHeight = 302
	noticeDismiss      = 2 // IDCANCEL
	noticeInstall      = 51
	noticeSummary      = 52
	noticeDetails      = 53
)

type noticeDialog struct {
	height      int
	update      bool
	fallback    string
	parts       []dialogPart
	drawSummary func(*canvas)
}

func updateNotice(current, tag, source string) noticeDialog {
	summary := updateHeading + "。当前版本 " + versionLabel(current) + "，新版本 " + versionLabel(tag) +
		"，更新源 " + source + "。" + updateInstallHint + updateLaterHint
	return noticeDialog{
		height:   updateDialogHeight,
		update:   true,
		fallback: summary + " 现在更新并重启吗？",
		parts: []dialogPart{
			{noticeSummary, rect{0, 0, dialogWidth, 226}, summary},
			{noticeDismiss, rect{122, 242, 108, 36}, "暂不更新"},
			{noticeInstall, rect{242, 242, 142, 36}, "更新并重启"},
		},
		drawSummary: func(c *canvas) { c.drawUpdateSummary(current, tag, source) },
	}
}

// 说明、警告和可复制内容由调用处明确指定，改文案不会改变提示类型。
type appNotice struct {
	heading, message string
	info             bool
	label, details   string
}

var (
	usageNotice     = appNotice{heading: "启动方式", message: "双击程序可独立运行。跟随模式参数为 --follow-chatgpt。", info: true}
	waitNotice      = appNotice{heading: "正在启动", message: "额度窗口正在启动，请稍后再次双击。", info: true}
	updatingNotice  = appNotice{heading: "正在更新", message: "额度助手将在更新完成后自动重启。", info: true}
	instanceNotice  = appNotice{heading: "启动失败", message: "无法启动额度窗口。请关闭已有实例后重试。"}
	graphicsNotice  = appNotice{heading: "启动失败", message: "无法初始化 Windows 图形组件。"}
	windowNotice    = appNotice{heading: "启动失败", message: "无法创建额度窗口。"}
	floatNotice     = appNotice{heading: "无法显示悬浮窗", message: "请稍后重试，或从托盘菜单重新打开。"}
	trayNotice      = appNotice{heading: "退出提示", message: "暂时无法连接系统托盘，主窗口将继续显示。"}
	rememberNotice  = appNotice{heading: "退出提示", message: "未能记住退出方式，本次仍按所选方式关闭。"}
	runningNotice   = appNotice{heading: "未完成更新", message: "旧版仍在运行，未安装更新。"}
	unchangedNotice = appNotice{heading: "旧版未被替换", message: "请双击 cpa-quota-client.exe 重新打开。"}
	restoredNotice  = appNotice{heading: "已恢复旧版", message: "请双击 cpa-quota-client.exe 重新打开。", info: true}
	downloadNotice  = appNotice{heading: "需要手动恢复", message: "无法验证旧版备份。请勿运行暂存文件，请从 GitHub 或 Gitee 的正式发行版手动下载。", label: "下载地址", details: clientupdate.ReleasePage + "\n" + clientupdate.GiteeReleasePage}
)

func backupNotice(path string) appNotice {
	return appNotice{heading: "需要手动恢复", message: "请退出额度助手，把备份复制回程序目录，并改名为 cpa-quota-client.exe。", label: "备份路径", details: path}
}

func (n appNotice) dialog() noticeDialog {
	height := 184
	summary := n.heading + "。" + n.message
	fallback := n.heading + "\n\n" + n.message
	if n.details != "" {
		height = 324
		summary += n.label + "。"
		fallback += "\n\n" + n.label + "\n" + n.details
	}
	d := noticeDialog{
		height:   height,
		fallback: fallback,
		parts: []dialogPart{
			{noticeSummary, rect{0, 0, dialogWidth, 108}, summary},
			{noticeDismiss, rect{284, height - 60, 100, 36}, "知道了"},
		},
	}
	if n.details != "" {
		// Win32 多行 EDIT 使用 CRLF。独立控件保留换行、选择、复制和原生滚动。
		details := strings.ReplaceAll(n.details, "\n", "\r\n")
		d.parts[0].bounds.h = 142
		d.parts = append(d.parts, dialogPart{noticeDetails, rect{36, 154, 336, 82}, details})
	}
	d.drawSummary = func(c *canvas) {
		c.dialogHeading(n.heading, 310)
		if n.info {
			c.dot(367, 33, 16, selectedFill)
			c.arc(367, 33, 9, 0, 360, 1.7, blueText)
			c.dot(367, 29, 1, blueText)
			c.shape(blueText, 1.7, 367, 33, 367, 37)
		} else {
			c.dot(367, 33, 16, 0xffefee)
			c.icon("warning", 367, 33, red)
		}
		c.write(rect{24, 60, 360, 48}, n.message, 15, body, left, false, true)
		if n.details != "" {
			c.text(rect{24, 110, 112, 26}, n.label, -14, ink, left)
			c.text(rect{136, 110, 248, 26}, "选中文字后按 Ctrl+C 复制", 13, subtle, right)
		}
	}
	return d
}

func (d noticeDialog) background(c *canvas, detailFocus bool) {
	c.box(rect{0, 0, dialogWidth, d.height}, 0, white)
	for _, p := range d.parts {
		if p.id == noticeDetails {
			line := border
			if detailFocus {
				line = blue
			}
			c.frame(p.bounds.inset(-12), controlRadius, line, white)
		}
	}
}

func (d noticeDialog) draw(c *canvas, p dialogPart, pressed, focused bool) {
	if p.id == noticeSummary {
		c.box(p.bounds, 0, white)
		d.drawSummary(c)
		return
	}
	style := primaryButton
	if p.id == noticeDismiss && d.update {
		style = secondaryButton
	}
	c.button(p.bounds, white, style, buttonState{pressed: pressed, focused: focused}, p.label, "")
}

// 早期启动和独立更新助手都没有主窗或主消息循环。只在提示期间持有
// 自己的图形资源，不给全局 app 赋值，也不读取设置或启动后台任务。
func popup(n appNotice) {
	d := n.dialog()
	a := app
	if a == nil || a.tray.disposed {
		dpi := desktopDPI()
		token, ok := startGraphics()
		if !ok {
			nativeNotice(0, d.fallback)
			return
		}
		defer stopGraphics.Call(token)
		a = newDesktop(dpi)
		a.instance, _, _ = getModuleHandle.Call(0)
		defer a.freeFonts()
	}
	a.showNotice(d)
}

func nativeNotice(owner uintptr, reason string) {
	messageBox.Call(owner, uintptr(unsafe.Pointer(wide(reason))), uintptr(unsafe.Pointer(wide(title))), 0x10)
}

type noticeWindow struct {
	*desktop
	noticeDialog
}

// 仅在锁定的 UI 线程上使用，复用一个系统回调，避免每次弹出都分配不可释放的
// windows.NewCallback。对话框活跃时沿用托盘、退出、兑换和更新已有的互斥逻辑。
var (
	noticeCallback = windows.NewCallback(noticeProc)
	activeNotice   *noticeWindow
)

func (a *desktop) showNotice(d noticeDialog) uintptr {
	if activeNotice != nil || a.tray.disposed || a.tray.prompt != 0 {
		return noticeDismiss
	}
	asking := a.tray.asking
	a.tray.asking = true
	activeNotice = &noticeWindow{a, d}
	defer func() {
		activeNotice = nil
		a.tray.asking = asking
	}()
	owner := a.hwnd
	if !a.mainVisible() {
		owner = 0
	}
	form := closeTemplate{style: closeStyle}
	result, _, _ := showCloseDialog.Call(a.instance, uintptr(unsafe.Pointer(&form)), owner, noticeCallback, 0)
	if result == noticeDismiss || result == noticeInstall || a.tray.disposed {
		return result
	}
	// 资源不足时保留原生通知。更新仍须明确同意，默认按钮始终为“否”。
	if d.update {
		const yesNoQuestionDefaultNo = 0x0004 | 0x0020 | 0x0100
		text := wide(d.fallback)
		id, _, _ := messageBox.Call(owner, uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(wide(title))), yesNoQuestionDefaultNo)
		if id == 6 {
			return noticeInstall
		}
	} else {
		nativeNotice(owner, d.fallback)
	}
	return noticeDismiss
}

func (a *noticeWindow) initNotice(h uintptr) bool {
	a.tray.prompt = h
	setText(h, title)
	a.positionDialog(h, dialogWidth, a.height)
	for _, p := range a.parts {
		class, style := "BUTTON", wsTabStop|bsOwnerDraw
		switch p.id {
		case noticeSummary:
			class, style = "STATIC", ssOwnerDraw
		case noticeDetails:
			class, style = "EDIT", wsTabStop|0x0004|0x0040|0x0800|0x00200000 // MULTILINE | AUTOVSCROLL | READONLY | WS_VSCROLL
		}
		r := p.bounds
		x, y := a.px(r.x), a.px(r.y)
		child, _, _ := createWindow.Call(0, uintptr(unsafe.Pointer(wide(class))), uintptr(unsafe.Pointer(wide(p.label))),
			uintptr(wsChild|0x10000000|style), uintptr(x), uintptr(y), uintptr(a.px(r.x+r.w)-x), uintptr(a.px(r.y+r.h)-y), h, p.id, a.instance, 0)
		if child == 0 {
			return false
		}
		if p.id == noticeDetails {
			sendMessage.Call(child, wmSetFont, a.font(fontKey{13, 400, false}), 0)
		}
		if p.id == noticeDismiss {
			setFocus.Call(child)
		}
	}
	return true
}

func noticeProc(h uintptr, m uint32, w, l uintptr) uintptr {
	d := activeNotice
	if d == nil {
		return 0
	}
	switch m {
	case 0x0110: // WM_INITDIALOG
		if !d.initNotice(h) {
			endCloseDialog.Call(h, 0)
			return 1
		}
		return 0
	case wmCommand:
		switch w {
		case 1, noticeInstall: // IDOK 或 BN_CLICKED
			install, _, _ := closeGetItem.Call(h, noticeInstall)
			focus, _, _ := getFocus.Call()
			if install != 0 && (w == 1 && focus == install || w == noticeInstall && l == install) {
				endCloseDialog.Call(h, noticeInstall)
			} else if w == 1 {
				endCloseDialog.Call(h, noticeDismiss)
			}
		case noticeDismiss:
			endCloseDialog.Call(h, noticeDismiss)
		case noticeDetails | enSetFocus<<16, noticeDetails | enKillFocus<<16:
			invalidate(h)
		}
		return 1
	case wmClose:
		endCloseDialog.Call(h, noticeDismiss)
		return 1
	case wmDestroy:
		if d.tray.prompt == h {
			d.tray.prompt = 0
		}
	case 0x0138: // WM_CTLCOLORSTATIC，含只读 EDIT
		setTextColor.Call(w, ink.bgr())
		setBkColor.Call(w, white.bgr())
		brush, _, _ := getStockObject.Call(0) // WHITE_BRUSH
		return brush
	case wmEraseBkgnd:
		return 1
	case wmPaint:
		var ps paintStruct
		dc, _, _ := beginPaint.Call(h, uintptr(unsafe.Pointer(&ps)))
		if c := d.newCanvas(rect{0, 0, dialogWidth, d.height}); c != nil {
			detail, _, _ := closeGetItem.Call(h, noticeDetails)
			focus, _, _ := getFocus.Call()
			d.background(c, detail != 0 && focus == detail)
			c.commit(dc)
		} else {
			endCloseDialog.Call(h, 0)
		}
		endPaint.Call(h, uintptr(unsafe.Pointer(&ps)))
		return 1
	case wmDrawItem:
		if l == 0 {
			return 0
		}
		item := *(**drawItem)(unsafe.Pointer(&l))
		for _, p := range d.parts {
			if uintptr(item.ID) != p.id || p.id == noticeDetails {
				continue
			}
			if c := d.newCanvas(p.bounds); c != nil {
				d.draw(c, p, item.State&1 != 0, item.State&0x10 != 0)
				c.commit(item.DC)
			} else {
				endCloseDialog.Call(h, 0)
			}
			return 1
		}
	}
	return 0
}
