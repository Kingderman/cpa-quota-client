package main

import (
	"os"
	"runtime"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func (c *canvas) drawUpdateDialog(current, tag, source string) {
	c.drawNoticePreview(updateNotice(current, tag, source))
}

// 离屏绘制复用 WM_PAINT / WM_DRAWITEM，只有原生只读 EDIT 需要模拟排版。
func (c *canvas) drawNoticePreview(d noticeDialog) {
	d.background(c, false)
	for _, p := range d.parts {
		if p.id == noticeDetails {
			c.write(p.bounds, p.label, 13, ink, left, false, true)
		} else {
			d.draw(c, p, false, p.id == noticeDismiss)
		}
	}
}

func TestNoticeContent(t *testing.T) {
	for name, n := range noticeSamples() {
		d := n.dialog()
		if n.heading == "" || n.message == "" || d.update || !strings.Contains(d.fallback, n.message) || !strings.Contains(d.parts[0].label, n.heading) {
			t.Errorf("通知或原生兜底丢失信息 %s", name)
		}
		if n.details != "" && (len(d.parts) != 3 || d.parts[2].id != noticeDetails || d.parts[2].label != strings.ReplaceAll(n.details, "\n", "\r\n") || !strings.Contains(d.fallback, n.details) || !strings.Contains(d.fallback, n.label)) {
			t.Errorf("恢复详情丢失 %s", name)
		}
	}
}

func TestNoticeNativeDialog(t *testing.T) {
	if os.Getenv("CPA_CLIENT_SMOKE") != "1" {
		t.Skip("设置 CPA_CLIENT_SMOKE=1 验证原生模态框")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, ok := startGraphics()
	if !ok {
		t.Fatal("无法启动图形组件")
	}
	defer stopGraphics.Call(token)
	previous, original := app, noticeCallback
	defer func() { app, noticeCallback = previous, original }()
	app = nil
	a := newDesktop(120)
	defer a.freeFonts()
	a.instance, _, _ = getModuleHandle.Call(0)
	const tag = "v1.2.3"
	path := "C:\\" + strings.Repeat("备份目录\\", 70) + "cpa-quota-client.exe"
	mode := ""
	// 在 WM_INITDIALOG 中验证实际控件并结束模态循环，整个过程不显示窗口、不下载或重启。
	noticeCallback = windows.NewCallback(func(h uintptr, m uint32, w, l uintptr) uintptr {
		result := noticeProc(h, m, w, l)
		if m != 0x0110 {
			return result
		}
		summary, _, _ := closeGetItem.Call(h, noticeSummary)
		dismiss, _, _ := closeGetItem.Call(h, noticeDismiss)
		install, _, _ := closeGetItem.Call(h, noticeInstall)
		focus, _, _ := getFocus.Call()
		if summary == 0 || dismiss == 0 || focus != dismiss || readText(h, 100) != title || activeNotice.tray.prompt != h || !activeNotice.tray.asking {
			t.Errorf("%s 控件、焦点或模态状态错误", mode)
		}
		if mode == "standalone" {
			detail, _, _ := closeGetItem.Call(h, noticeDetails)
			if app != nil || install != 0 || detail == 0 || readText(detail, 2000) != path {
				t.Error("更新助手的独立通知没有保留完整路径")
			}
			sendMessage.Call(detail, 0x00b1, 0, ^uintptr(0))          // EM_SETSEL
			selection, _, _ := sendMessage.Call(detail, 0x00b0, 0, 0) // EM_GETSEL
			sendMessage.Call(detail, 0x0102, 'x', 0)                  // WM_CHAR 不可覆写选中文本
			if int(selection>>16) != len([]rune(path)) || readText(detail, 2000) != path {
				t.Error("恢复路径必须可选中且只读")
			}
			sendMessage.Call(h, wmCommand, noticeDismiss, 0)
			return result
		}
		text := readText(summary, 400)
		if install == 0 || readText(dismiss, 50) != "暂不更新" || readText(install, 50) != "更新并重启" ||
			!strings.Contains(text, tag) || !strings.Contains(text, a.updateSource.Label()) || !strings.Contains(text, versionLabel(currentBuildVersion)) {
			t.Error("更新提示缺少版本、来源或操作")
		}
		if a.askStartupUpdate(tag) {
			t.Error("禁止嵌套更新确认")
		}
		switch mode {
		case "close":
			sendMessage.Call(h, wmClose, 0, 0)
		case "enter":
			sendMessage.Call(h, wmCommand, 1, 0)
		case "later":
			sendMessage.Call(dismiss, 0xf5, 0, 0)
		case "spoof":
			sendMessage.Call(h, wmCommand, noticeInstall, dismiss)
			sendMessage.Call(h, wmCommand, noticeDismiss, 0)
		case "confirm":
			sendMessage.Call(install, 0xf5, 0, 0)
		case "keyboard":
			setFocus.Call(install)
			sendMessage.Call(h, wmCommand, 1, 0)
		case "shutdown":
			a.disposeTray()
		}
		return result
	})
	mode = "standalone"
	popup(backupNotice(path))
	if activeNotice != nil || app != nil {
		t.Fatal("更新助手遗留了窗口状态")
	}
	app = a
	for _, m := range []string{"close", "enter", "later", "spoof", "confirm", "keyboard", "shutdown"} {
		mode = m
		accepted := a.askStartupUpdate(tag)
		if accepted != (mode == "confirm" || mode == "keyboard") || activeNotice != nil || a.tray.prompt != 0 || a.tray.asking {
			t.Errorf("%s 结果错误或遗留模态状态，接受=%v", mode, accepted)
		}
	}
}
