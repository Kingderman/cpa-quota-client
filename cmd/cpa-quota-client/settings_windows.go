package main

import (
	"github.com/Kingderman/cpa-quota-client/internal/clientupdate"
	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
)

// 连接、启动项和更新源各自保存，原生控件测试可替换这些系统边界。
type settingsIO struct {
	readStartup      func() (bool, error)
	writeStartup     func(bool) error
	saveConnection   func(quotaclient.Settings) error
	saveUpdateSource func(string) error
	saveCompact      func(bool) error
	saveMotion       func(int) error
}

var closeOptions = [...]closeChoice{closeAsk, closeToTray, closeExit}

// 关闭对话框可在设置页打开。记住选择后只同步这组三个选项，保留其他编辑草稿。
func (a *desktop) syncCloseDraft() {
	if a.page == settings {
		a.selectCloseChoice(a.tray.defaultClose)
	}
}

func (a *desktop) selectCloseChoice(v closeChoice) {
	a.closeDraft = v
	if a.hwnd != 0 {
		for id := idCloseAsk; id <= idCloseExit; id++ {
			a.updateControl(id)
		}
	}
}

func (a *desktop) stepCloseChoice(id int, key uintptr) bool {
	if id < idCloseAsk || id > idCloseExit {
		return false
	}
	index := id - idCloseAsk
	switch key {
	case 37, 38: // 左、上
		index = (index + len(closeOptions) - 1) % len(closeOptions)
	case 39, 40: // 右、下
		index = (index + 1) % len(closeOptions)
	default:
		return false
	}
	a.selectCloseChoice(closeOptions[index])
	a.focus(idCloseAsk + index)
	return true
}

func (c *canvas) drawCloseOption(id int, b rect, hot bool) {
	selected := c.closeDraft == closeOptions[id-idCloseAsk]
	line, fill, fg := border, white, body
	if hot {
		line, fill = disabledInk, backdrop
	}
	if selected {
		line, fill, fg = blue, selectedFill, blueText
	}
	c.box(b, 0, white)
	c.frame(b, controlRadius, line, fill)
	if selected {
		y := b.y + b.h/2
		c.shape(fg, 1.7, b.x+10, y, b.x+14, y+4, b.x+21, y-4)
		b.x += 16
		b.w -= 16
	}
	c.text(b, controls[id].label, -13, fg, center)
}

var updateSources = [...]clientupdate.Source{clientupdate.GitHub, clientupdate.Gitee}

// 更新源与连接设置分开：点选即保存，之后点「检查更新」不需要先保存 Key。
func (a *desktop) selectUpdateSource(id int) {
	if a.updateBusy() || id < idUpdateGitHub || id > idUpdateGitee {
		return
	}
	next := updateSources[id-idUpdateGitHub]
	if a.updateSource == next {
		return
	}
	if a.settingsIO.saveUpdateSource == nil || a.settingsIO.saveUpdateSource(string(next)) != nil {
		a.update.text = "无法保存更新源，未切换。"
	} else {
		a.updateSource = next
		a.update.text = ""
	}
	if a.hwnd != 0 {
		a.syncControls(idUpdateStatus, idCheckUpdate+1)
	}
}

func (a *desktop) stepUpdateSource(id int, key uintptr) bool {
	if (id != idUpdateGitHub && id != idUpdateGitee) || key < 37 || key > 40 || a.updateBusy() {
		return false
	}
	next := idUpdateGitHub + idUpdateGitee - id
	a.selectUpdateSource(next)
	a.focus(next)
	return true
}

// 版本和检查结果使用独立的原生读数，不占用未保存的设置或连接错误提示。
func (a *desktop) updateCaption() (version, status string) {
	version, status = "当前版本 v"+currentBuildVersion, "有新版时自动下载、校验并重启。"
	if currentBuildVersion == "" || currentBuildVersion == "dev" {
		version, status = "开发版", "开发版不支持在线更新。"
	}
	if a.updateSource.Label() == "" {
		status = "请重新选择更新源。"
	}
	if text := a.updateText(); text != "" {
		status = text
	}
	return version, status
}

func (c *canvas) drawUpdateStatus(b rect) {
	version, status := c.updateCaption()
	c.box(b, 0, backdrop)
	w := min(280, c.widthOf(version, -13, false)+24)
	badge := rect{b.x, b.y + 6, w, 28}
	c.box(badge, 9, pale)
	c.text(badge, version, -13, body, center)
	note := rect{b.x + w + 14, b.y, b.w - w - 14, b.h}
	c.write(note, status, 13, body, left, false, c.widthOf(status, 13, false) > note.w)
}
