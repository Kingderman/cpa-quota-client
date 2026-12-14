package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Kingderman/cpa-quota-client/internal/clientupdate"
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
	exerciseUpdateSource(t)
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
	for _, id := range []int{idUpdateGitHub, idUpdateGitee, idCheckUpdate, idUpdateStatus} {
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

func TestUpdateSourceControls(t *testing.T) {
	a := newDesktop(96)
	a.page = settings
	var saved []string
	a.settingsIO.saveUpdateSource = func(value string) error {
		saved = append(saved, value)
		return nil
	}
	if controls[idUpdateGitHub].label != "GitHub" || controls[idUpdateGitee].label != "Gitee（国内）" ||
		a.updateSource != clientupdate.GitHub || !strings.Contains(a.label(idUpdateGitHub), "已选中") {
		t.Fatal("更新源名称或默认值不正确")
	}
	a.command(idUpdateGitee, 0)
	a.command(idUpdateGitee, 0)
	if !strings.Contains(a.label(idUpdateGitee), "已选中") || len(saved) != 1 || saved[0] != "gitee" {
		t.Fatal("点选 Gitee 时应立即且仅写入一次偏好")
	}
	a.update.busy = true
	a.command(idUpdateGitHub, 0)
	if a.stepUpdateSource(idUpdateGitee, 37) || a.enabled(idUpdateGitHub) || a.enabled(idUpdateGitee) || len(saved) != 1 {
		t.Fatal("更新中不应修改来源")
	}
	a.update.busy = false
	if !a.stepUpdateSource(idUpdateGitee, 37) || a.updateSource != clientupdate.GitHub || len(saved) != 2 || saved[1] != "github" {
		t.Fatal("未通过方向键切换更新源")
	}
	a.settingsIO.saveUpdateSource = func(string) error { return errors.New("PRIVATE") }
	a.command(idUpdateGitee, 0)
	if a.updateSource != clientupdate.GitHub || !strings.Contains(a.update.text, "未切换") || strings.Contains(a.update.text, "PRIVATE") {
		t.Fatal("保存失败不应切换或暴露错误详情")
	}
}

// Exercise the native source buttons and check action without contacting a host,
// staging an executable, showing the window or touching real user preferences.
func exerciseUpdateSource(t *testing.T) {
	t.Helper()
	a := app
	source, version, state, check, save := a.updateSource, currentBuildVersion, a.update, a.checkRelease, a.settingsIO.saveUpdateSource
	defer func() {
		a.cancelUpdate()
		a.updateSource, currentBuildVersion, a.update, a.checkRelease, a.settingsIO.saveUpdateSource = source, version, state, check, save
		a.refresh()
	}()
	currentBuildVersion = "0.1.4"
	type request struct {
		current string
		source  clientupdate.Source
	}
	seen := make(chan request, 3)
	a.checkRelease = func(ctx context.Context, v string, s clientupdate.Source) (*clientupdate.Release, error) {
		seen <- request{v, s}
		return nil, nil
	}
	var stored string
	a.settingsIO.saveUpdateSource = func(s string) error { stored = s; return nil }
	click := func(id int) { sendMessage.Call(a.handles[id], 0x00f5, 0, 0) }
	for _, id := range []int{idUpdateGitee, idUpdateGitHub} {
		want := updateSources[id-idUpdateGitHub]
		click(id)
		if stored != string(want) || !strings.Contains(readText(a.handles[id], 128), "已选中") {
			t.Fatal("原生按钮未即时选中并保存更新源")
		}
		click(idCheckUpdate)
		if !a.updateBusy() || !strings.Contains(readText(a.handles[idUpdateStatus], 256), want.Label()) {
			t.Fatalf("未检查选定更新源 %s: %s", want, a.update.text)
		}
		for _, busyID := range []int{idUpdateGitHub, idUpdateGitee, idCheckUpdate} {
			if ok, _, _ := user32.NewProc("IsWindowEnabled").Call(a.handles[busyID]); ok != 0 {
				t.Fatal("更新时来源按钮未禁用")
			}
		}
		select {
		case got := <-seen:
			if got != (request{"0.1.4", want}) {
				t.Fatalf("更新源不符：%v", got)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("未收到更新请求")
		}
		for end := time.Now().Add(2 * time.Second); a.updateBusy() && time.Now().Before(end); {
			time.Sleep(time.Millisecond)
			a.collectUpdate()
		}
		if a.updateBusy() || a.update.text != "当前已是最新版。" || len(seen) != 0 {
			t.Fatal("检查未完成或重复发出请求")
		}
	}
}
