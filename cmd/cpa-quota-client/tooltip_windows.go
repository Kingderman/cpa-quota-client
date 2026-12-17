package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// 与主窗口同生命周期的系统提示。只为图标和可展开的控件提供动作说明。
type buttonTips struct {
	hwnd   uintptr
	labels map[int]string
}

type toolInfo struct {
	size, flags     uint32
	parent, control uintptr
	area            windows.Rect
	instance        uintptr
	text            *uint16
	param           uintptr
}

func (a *desktop) updateTip(id int, text string) {
	if a.hwnd == 0 {
		return
	}
	switch id {
	case idMode:
		text += "  (Ctrl+M)"
	case idSessionPick:
		text = "切换会话"
		if len(a.sessions) <= 1 {
			text = "会话菜单"
		}
	case idSpeed, idCache:
		text = "查看" + controls[id].label + "历史"
	case idQuery:
		if !a.quotaLoading() && !a.reading.updated.IsZero() {
			text += "  ·  上次查询 " + sampleTime(a.reading.updated)
		}
	case idFloat, idMore, idSessionPrev, idSessionNext, idVoucher, idBankedRedeem:
	default:
		return
	}
	tips := &a.tips
	if tips.labels == nil {
		tips.labels = make(map[int]string)
		controlsDLL.NewProc("InitCommonControls").Call()
		tips.hwnd, _, _ = createWindow.Call(8, uintptr(unsafe.Pointer(wide("tooltips_class32"))), 0,
			0x80000003, 0, 0, 0, 0, a.hwnd, 0, a.instance, 0) // WS_POPUP、TTS_ALWAYSTIP、TTS_NOPREFIX
	}
	if tips.hwnd == 0 || tips.labels[id] == text {
		return
	}
	info := toolInfo{flags: 0x11, parent: a.hwnd, control: a.handles[id], text: wide(text)} // TTF_IDISHWND、TTF_SUBCLASS
	// 未声明 v6 公共控件的便携版只接受截至 lParam 的 TOOLINFO 消息。
	info.size = uint32(unsafe.Sizeof(info))
	const addTool, updateText = 0x400 + 50, 0x400 + 57
	if tips.labels[id] == "" {
		ok, _, _ := sendMessage.Call(tips.hwnd, addTool, 0, uintptr(unsafe.Pointer(&info)))
		if ok == 0 {
			return
		}
	} else {
		sendMessage.Call(tips.hwnd, updateText, 0, uintptr(unsafe.Pointer(&info)))
	}
	tips.labels[id] = text
}
