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
	for i, choice := range closeOptions {
		if choice == v {
			a.slideSegment(idCloseAsk + i)
			break
		}
	}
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
		a.update.text, a.update.failed = "无法保存更新源，未切换。", true
	} else {
		a.slideSegment(id)
		a.cancelStartupUpdate()
		a.updateSource = next
		a.update.text, a.update.failed = "", false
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
	version, status = "当前版本 "+versionLabel(currentBuildVersion), "启动时自动检查更新，也可手动检查。"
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

func (a *desktop) updateStatusColor() color {
	switch {
	case a.update.failed || a.updateSource.Label() == "":
		return red
	case a.updateBusy():
		return blueText
	default:
		return body
	}
}

func (c *canvas) drawUpdateStatus(b rect) {
	version, status := c.updateCaption()
	c.box(b, 0, white)
	w := min(280, c.widthOf(version, -13, false)+24)
	badge := rect{b.x, b.y + 6, w, 28}
	c.badge(badge, version, pale, body)
	note := rect{b.x + w + 14, b.y, b.w - w - 14, b.h}
	c.write(note, status, captionSize, c.updateStatusColor(), left, false, c.widthOf(status, captionSize, false) > note.w)
}
