package main

import (
	"os"
	"runtime"
	"testing"

	"github.com/Kingderman/cpa-quota-client/internal/clientupdate"
)

func TestUpdateDialogLayout(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, ok := startGraphics()
	if !ok {
		t.Fatal("无法启动图形组件")
	}
	defer stopGraphics.Call(token)
	dir := os.Getenv("CPA_UI_PREVIEW_DIR")
	if dir != "" {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	build := currentBuildVersion
	defer func() { currentBuildVersion = build }()
	currentBuildVersion = "0.1.8"
	for _, dpi := range []int{96, 120, 144, 168, 192} {
		a := newDesktop(dpi)
		for _, tc := range []struct {
			name, current, tag string
			source             clientupdate.Source
		}{
			{"update", currentBuildVersion, "v0.1.9", clientupdate.GitHub},
			{"update-domestic", currentBuildVersion, "v0.1.9", clientupdate.Gitee},
			{"update-long", "65535.65535.65535.65534", "v65535.65535.65535.65535", clientupdate.Gitee},
		} {
			c := a.newCanvas(rect{0, 0, dialogWidth, updateDialogHeight})
			if c == nil {
				t.Fatal("无法绘制更新确认窗")
			}
			for _, v := range []string{tc.current, tc.tag} {
				label := versionLabel(v)
				if c.widthOf(label, c.fitNumber(label, -25, 138), true) > 142 {
					t.Errorf("%d DPI 的版本号被截断 %s", dpi, label)
				}
			}
			if c.widthOf(updateHeading, -21, false) > 190 || c.widthOf("更新源  "+tc.source.Label(), captionSize, false) > 170 ||
				c.widthOf(updateInstallHint, labelSize, false) > 360 || c.widthOf(updateLaterHint, labelSize, false) > 360 {
				t.Errorf("%d DPI 的标题、来源或说明超出边界", dpi)
			}
			c.drawUpdateDialog(tc.current, tc.tag, tc.source.Label())
			img := previewImage(c)
			if px := img.RGBAAt(c.x(24), c.y(62)); px.R < 245 || px.G < 245 || px.B < 245 {
				t.Errorf("%d DPI 的版本卡圆角出现暗边 %v", dpi, px)
			}
			if dir != "" {
				a.savePreview(t, dir, tc.name, img)
			}
			c.close()
		}
		for name, n := range noticeSamples() {
			d := n.dialog()
			c := a.newCanvas(rect{0, 0, dialogWidth, d.height})
			if c == nil {
				t.Fatal("无法绘制通知窗")
			}
			for i, part := range d.parts {
				b := part.bounds
				if b.x < 0 || b.y < 0 || b.x+b.w > dialogWidth || b.y+b.h > d.height {
					t.Errorf("%s 的控件 %d 超出弹窗", name, part.id)
				}
				for _, other := range d.parts[:i] {
					q := other.bounds
					if b.x < q.x+q.w && q.x < b.x+b.w && b.y < q.y+q.h && q.y < b.y+b.h {
						t.Errorf("%s 的控件 %d 与 %d 重叠", name, part.id, other.id)
					}
				}
			}
			c.drawNoticePreview(d)
			if dir != "" {
				a.savePreview(t, dir, name, previewImage(c))
			}
			c.close()
		}
		if dir != "" {
			a.page, a.startupKnown = settings, true
			a.preview(t, dir, "settings-stable")
			a.update.busy, a.update.text = true, "正在下载并校验 v0.1.9…"
			a.preview(t, dir, "settings-progress")
			a.update.busy, a.update.failed, a.update.text = false, true, "下载或校验失败，旧版未修改。"
			a.preview(t, dir, "settings-failed")
			a.update = updateUI{}
			a.hint, a.hintFailed = "无法更新 Windows 登录自启设置，请重试。", true
			a.preview(t, dir, "settings-invalid")
		}
		a.freeFonts()
	}
}

func TestUpdateStatusColors(t *testing.T) {
	a := newDesktop(96)
	if a.updateStatusColor() != body || a.hintColor() != body {
		t.Fatal("说明文字颜色不一致")
	}
	a.update.busy = true
	if a.updateStatusColor() != blueText {
		t.Fatal("下载中应使用强调色")
	}
	a.update.busy, a.update.failed, a.hintFailed = false, true, true
	if a.updateStatusColor() != red || a.hintColor() != red {
		t.Fatal("失败状态缺少异常颜色")
	}
	a.settingsIO.saveUpdateSource = func(string) error { return nil }
	a.selectUpdateSource(idUpdateGitee)
	if a.updateStatusColor() != body || a.updateText() != "" {
		t.Fatal("更换更新源后仍保留上次的失败提示")
	}
}

func noticeSamples() map[string]appNotice {
	return map[string]appNotice{
		"notice-usage":     usageNotice,
		"notice-wait":      waitNotice,
		"notice-progress":  updatingNotice,
		"notice-error":     floatNotice,
		"notice-tray":      trayNotice,
		"notice-remember":  rememberNotice,
		"notice-startup":   instanceNotice,
		"notice-graphics":  graphicsNotice,
		"notice-window":    windowNotice,
		"notice-running":   runningNotice,
		"notice-unchanged": unchangedNotice,
		"notice-restored":  restoredNotice,
		"notice-restore":   backupNotice(`C:\Apps\CPA 额度助手\backup\previous\cpa-quota-client.exe`),
		"notice-download":  downloadNotice,
	}
}
