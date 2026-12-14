package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
)

func TestCloseChoiceControls(t *testing.T) {
	a := newDesktop(96)
	a.page = settings
	for i, choice := range closeOptions {
		id := idCloseAsk + i
		a.command(id, 0)
		if !a.shown(id) || a.closeDraft != choice || !strings.Contains(a.label(id), "已选中") {
			t.Fatalf("退出方式 %d 无法选中", i)
		}
		if !a.stepCloseChoice(id, 39) || a.closeDraft != closeOptions[(i+1)%len(closeOptions)] {
			t.Fatal("向右切换错误")
		}
		if !a.stepCloseChoice(id, 37) || a.closeDraft != closeOptions[(i+2)%len(closeOptions)] {
			t.Fatal("向左切换错误")
		}
	}
	if a.stepCloseChoice(idURL, 39) || a.stepCloseChoice(idCloseExit, 9) || a.tray.defaultClose != closeAsk {
		t.Fatal("键盘选择不应拦截编辑、Tab 或写入持久设置")
	}
}

// 在 TestHiddenWindowFlow 的独立子进程内通过原生按钮验证。隔离所有持久化与托盘操作。
func exerciseCloseSettings(t *testing.T) {
	t.Helper()
	a := app
	original := a.cfg
	a.remembered = true
	var changedOther bool
	a.settingsIO = settingsIO{
		readStartup:    func() (bool, error) { return true, nil },
		writeStartup:   func(bool) error { changedOther = true; return nil },
		saveConnection: func(quotaclient.Settings) error { changedOther = true; return nil },
	}
	var saved []closeChoice
	var fail bool
	a.tray.persist = func(v closeChoice) error {
		if fail {
			return errors.New("测试写入失败")
		}
		saved = append(saved, v)
		return nil
	}
	a.tray.notify = func(uint32) bool { return true }
	a.tray.ask = func() closeChoice {
		a.tray.rememberClose = true
		return closeToTray
	}
	click := func(id int) { sendMessage.Call(a.handles[id], 0x00f5, 0, 0) } // BM_CLICK
	checkMode := func(id int) {
		t.Helper()
		if a.page != settings || !strings.Contains(readText(a.handles[id], 128), "已选中") {
			t.Fatal("原生设置页没有显示正确的退出方式")
		}
	}
	click(idSettings)
	checkMode(idCloseAsk)
	if readText(a.handles[idKey], maxKey) != original.APIKey {
		t.Fatal("窗口未装入合成密钥")
	}
	setText(a.handles[idURL], original.ServerURL+"/changed")
	if readText(a.handles[idKey], maxKey) != "" || a.cfg.APIKey != original.APIKey {
		t.Fatal("修改地址应只清空未提交的密钥")
	}
	exerciseUpdateFooter(t)
	click(idCloseExit)
	checkMode(idCloseExit)
	setText(a.handles[idKey], "unsaved")
	sendMessage.Call(a.hwnd, wmClose, 0, 0)
	checkMode(idCloseTray)
	if !a.tray.hidden || len(saved) != 1 || saved[0] != closeToTray ||
		readText(a.handles[idURL], maxURL) != original.ServerURL+"/changed" || readText(a.handles[idKey], maxKey) != "unsaved" {
		t.Fatal("记住退出选择时丢失了未保存的设置草稿")
	}
	click(idBack)
	click(idSettings)
	checkMode(idCloseTray)
	click(idCloseExit)
	click(idBack)
	click(idSettings)
	checkMode(idCloseTray)
	if len(saved) != 1 || !a.intercept(winMsg{Window: a.handles[idCloseTray], Message: wmKeyDown, WParam: 39}) {
		t.Fatal("取消设置后写入了退出选择，或方向键未能选择下一项")
	}
	checkMode(idCloseExit)
	fail = true
	click(idSave)
	if a.page != settings || a.hint == "" || a.tray.defaultClose != closeToTray {
		t.Fatal("保存失败应留在设置中，并保留上一个生效值")
	}
	fail = false
	click(idSave)
	if a.page != overview || a.tray.defaultClose != closeExit || a.cfg != original || len(saved) != 2 {
		t.Fatal("退出方式保存后影响连接或返回页面")
	}
	a.cfg, a.remembered = quotaclient.Settings{}, false
	click(idSettings)
	checkMode(idCloseExit)
	click(idCloseAsk)
	click(idSave)
	if changedOther || a.tray.defaultClose != closeAsk || a.page != overview || len(saved) != 3 || saved[2] != closeAsk {
		t.Fatal("未配置 CPA 时应能独立恢复询问，不能修改连接或启动设置")
	}
}

func TestUpdateControlLayout(t *testing.T) {
	a := newDesktop(96)
	for _, id := range []int{idCheckUpdate, idUpdateStatus} {
		for _, page := range []page{overview, prices, settings} {
			a.page = page
			if a.shown(id) != (page == settings) {
				t.Fatalf("更新控件 %d 出现在错误页面", id)
			}
		}
		b := a.controlBounds(id)
		if b.x < 0 || b.y < 516 || b.x+b.w > pageWidth || b.y+b.h > pageHeight {
			t.Fatalf("更新控件超出页脚：%v", b)
		}
		for other := idHome; other < idEnd; other++ {
			if other == id || !a.shown(other) {
				continue
			}
			r := a.controlBounds(other)
			if b.x < r.x+r.w && b.x+b.w > r.x && b.y < r.y+r.h && b.y+b.h > r.y {
				t.Fatalf("更新控件 %d 与 %d 重叠", id, other)
			}
		}
	}
}

// 在隐藏窗口内检查原生按钮及读数。点击只走开发版的本地拒绝路径，
// 其他状态使用合成数据；不读取发布信息，不下载或执行程序。
func exerciseUpdateFooter(t *testing.T) {
	t.Helper()
	a := app
	version, state := currentBuildVersion, a.update
	defer func() {
		currentBuildVersion, a.update = version, state
		a.refresh()
	}()
	currentBuildVersion = "dev"
	a.refresh()
	button, note := a.handles[idCheckUpdate], a.handles[idUpdateStatus]
	before := readText(a.handles[idURL], maxURL)
	if readText(button, 64) != "检查更新" || !strings.Contains(readText(note, 256), "开发版") {
		t.Fatal("缺少更新入口或版本读数")
	}
	sendMessage.Call(button, 0x00f5, 0, 0)
	if a.updateBusy() || a.updateText() == "" || !strings.Contains(readText(note, 256), a.updateText()) ||
		readText(a.handles[idURL], maxURL) != before {
		t.Fatal("检查更新未返回状态或覆盖了未保存的设置")
	}
	currentBuildVersion = "0.1.1"
	for _, test := range []struct {
		busy bool
		text string
	}{
		{true, "正在检查 GitHub 更新…"},
		{true, "正在下载并校验 v0.2…"},
		{false, "当前已是最新版。"},
		{false, "下载或校验失败，旧版未修改。"},
	} {
		a.update.busy, a.update.text = test.busy, test.text
		a.refresh()
		enabled, _, _ := user32.NewProc("IsWindowEnabled").Call(button)
		s := readText(note, 256)
		if (enabled != 0) == test.busy || !strings.Contains(s, "v0.1.1") || !strings.Contains(s, test.text) {
			t.Fatalf("更新按钮或读数未同步：%q", s)
		}
	}
}
