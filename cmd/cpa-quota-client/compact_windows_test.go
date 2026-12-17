package main

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
	"golang.org/x/sys/windows"
)

// 在单独进程中验证真正的 HWND、尺寸、焦点切换和回退路径。所有写入均由测试接管。
func TestCompactNative(t *testing.T) {
	if os.Getenv("CPA_CLIENT_SMOKE") != "1" {
		t.Skip("未启用原生窗口测试")
	}
	if os.Getenv("CPA_COMPACT_CHILD") != "1" {
		ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCompactNative$", "-test.v")
		cmd.Env = append(os.Environ(), "CPA_COMPACT_CHILD=1")
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v %s", err, out)
		}
		t.Log(string(out))
		return
	}
	t.Setenv("CODEX_HOME", t.TempDir())
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	restore := residentDesktop(t)
	if restore != nil {
		defer restore()
	}
	token, ok := startGraphics()
	if !ok {
		t.Fatal("图形组件初始化失败")
	}
	defer stopGraphics.Call(token)
	app = newDesktop(120)
	defer app.freeFonts()
	app.compact = true
	app.motionMode = 1
	writes := 0
	app.settingsIO.saveCompact = func(mini bool) error { writes++; return nil }
	app.settingsIO.readStartup = func() (bool, error) { return false, nil }
	app.tray.notify = func(uint32) bool { return true }
	if !app.create() {
		t.Fatal("无法创建测试主窗")
	}
	defer destroyWindow.Call(app.hwnd)
	app.changePage(overview, "")
	app.setSessions(exampleSessions(time.Now(), 3), "运行中", nil)
	if restore != nil {
		showWindow.Call(app.hwnd, swShowNoActivate)
	}
	click := func(id int) { sendMessage.Call(app.handles[id], 0xf5, 0, 0) }
	check := func(w, h int) {
		t.Helper()
		var client windows.Rect
		user32.NewProc("GetClientRect").Call(app.hwnd, uintptr(unsafe.Pointer(&client)))
		if client.Right != int32(app.px(w)) || client.Bottom != int32(app.px(h)) {
			t.Fatalf("窗口大小错误 %v", client)
		}
		if app.motion != nil {
			app.tickMetricMotion(app.motion.start.Add(80 * time.Millisecond))
			app.tickMetricMotion(time.Now().Add(time.Second))
		}
		for id := idHome; id < idEnd; id++ {
			if restore != nil {
				vis, _, _ := isWindowVisible.Call(app.handles[id])
				if (vis != 0) != app.shown(id) {
					t.Fatalf("控件 %d 的可见性错误", id)
				}
			}
			if !app.shown(id) {
				continue
			}
			var area windows.Rect
			closeGetRect.Call(app.handles[id], uintptr(unsafe.Pointer(&area)))
			user32.NewProc("MapWindowPoints").Call(0, app.hwnd, uintptr(unsafe.Pointer(&area)), 2)
			r := app.controlBounds(id)
			if area.Left != int32(app.px(r.x)) || area.Top != int32(app.px(r.y)) || area.Right != int32(app.px(r.x+r.w)) || area.Bottom != int32(app.px(r.y+r.h)) {
				t.Fatalf("控件 %d 预期 %v 实际 %v", id, r, area)
			}
		}
	}
	check(miniWidth, miniHeight)
	checkTask := func(index int) {
		t.Helper()
		for _, id := range []int{idSessionPick, idSpeed, idCache} {
			label := readText(app.handles[id], 512)
			if label != app.label(id) || !strings.Contains(label, app.sessions[index].ID) {
				t.Fatalf("小窗控件 %d 未切换至第 %d 个会话：%s", id, index+1, label)
			}
		}
	}
	checkTask(0)
	app.nextFloatSession()
	checkTask(1)
	app.tray.track = func(menu uintptr, x, y int32) int { return 1001 }
	click(idSessionPick)
	if app.selectedID != app.sessions[1].ID {
		t.Fatal("未选中第二个会话")
	}
	app.nextFloatSession()
	checkTask(1) // 小窗已明确固定会话，不再跟随浮窗。
	app.tray.track = func(menu uintptr, x, y int32) int { return idPrices }
	click(idMore)
	check(pageWidth, pageHeight)
	if app.page != prices {
		t.Fatal("菜单未进入价目表")
	}
	click(idHome)
	check(miniWidth, miniHeight)
	click(idCache)
	check(pageWidth, pageHeight)
	click(idMetricBack)
	check(miniWidth, miniHeight)
	if app.selectedID != app.sessions[1].ID {
		t.Fatal("从详情返回后丢失原会话")
	}
	click(idMode)
	check(pageWidth, pageHeight)
	click(idSpeed)
	check(pageWidth, pageHeight)
	click(idMetricBack)
	click(idSettings)
	check(pageWidth, pageHeight)
	click(idMotionOff)
	click(idBack)
	click(idMode)
	check(miniWidth, miniHeight)
	if writes != 2 || app.motionMode != 1 {
		t.Fatal("窗口模式保存或动效取消错误")
	}
}

func TestCompactNavigation(t *testing.T) {
	a := metricPreviewDesktop(120)
	a.compact = true
	tasks := exampleSessions(time.Now(), 6)
	a.setSessions(tasks, "运行中", nil)
	a.float.currentID = tasks[4].ID
	a.float.started = tasks[4].StartedAt
	for _, id := range []int{idSpeed, idCache} {
		if a.shown(idStats) || a.shown(idBankedRedeem) || !a.shown(idQuery) || !a.shown(id) {
			t.Fatal("小窗操作集合不正确")
		}
		a.command(id, 0)
		if a.mini() || a.inspect == nil || a.inspect.task.ID != tasks[4].ID || !a.shown(idTrend) {
			t.Fatal("未进入所选会话的历史")
		}
		a.command(2, 0)
		selected, _ := a.currentTask()
		if !a.mini() || selected.ID != tasks[4].ID || a.inspect != nil {
			t.Fatal("返回后丢失所选会话")
		}
	}
	a.setSessions(tasks[:2], "运行中", nil)
	if s, ok := a.currentTask(); !ok || s.ID != tasks[0].ID {
		t.Fatal("会话结束后保留了旧数据")
	}
	a.motionMode = 2
	if a.animateUI() {
		t.Fatal("关闭动效后仍会播放")
	}
	tr := transition{to: 1}
	mid := tr.at(50 * time.Millisecond)
	back := transition{from: mid}
	if mid <= 0 || mid >= 1 || back.at(0) != mid || back.at(time.Second) != 0 || tr.at(time.Second) != 1 {
		t.Fatal("动效折返或收尾不连续")
	}
}

func TestCompactLayout(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, ok := startGraphics()
	if !ok {
		t.Fatal("无法初始化 GDI+")
	}
	defer stopGraphics.Call(token)
	dir := os.Getenv("CPA_UI_PREVIEW_DIR")
	if dir != "" {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, dpi := range []int{96, 120, 144, 168, 192} {
		a := newDesktop(dpi)
		a.page, a.compact = overview, true
		a.setSessions(nil, "等待 Codex 会话", nil)
		a.previewCompact(t, dir, "mini-first")
		now := time.Date(2026, 12, 13, 16, 20, 32, 0, time.Local)
		a.cfg = quotaclient.Settings{ServerURL: "https://cpa.example.com", APIKey: "synthetic"}
		items := exampleSessions(now, 4)
		items[0] = metricFixture(now)
		a.setSessions(items, "运行中", nil)
		a.reading = panelReading{updated: now, rows: []quotaclient.Row{
			{Label: "5 小时剩余", Value: "73.6%"}, {Label: "今日剩余", Value: "58.2%"}, {Label: "本周剩余", Value: "84.9%"},
			{Label: "本月剩余", Value: "28.5%"}, {Label: "总额度剩余", Value: "42.0%"}, {Label: "并发剩余", Value: "100%"},
		}}
		if got := a.label(idQuota); got != "剩余额度 42.0%" {
			t.Fatal("多档时应只显示总余额", got)
		}
		a.previewCompact(t, dir, "mini-percent")
		a.reading = quotaResultReading(quotaclient.Result{QuotaVersion: 2, Limits: []quotaclient.Limit{{Period: "total", RemainingPercent: "73.6", RemainingUSD: "36.80"}}}, nil)
		a.reading.updated = now
		if a.label(idQuota) != "剩余额度 $36.80 73.6%" || a.shown(idQuotaAmount) {
			t.Fatal("应同时显示总余额与剩余百分比")
		}
		a.previewCompact(t, dir, "mini")
		if dir != "" {
			a.compact = false
			a.reading.performance = fastPreviewPerformance()
			a.banked.status = quotaclient.BankedResetStatus{Remaining: 3, Revision: "00000000000000000000000000000001", Eligible: true, HasUsage: true}
			a.preview(t, dir, "board")
			a.setSessions(a.sessions[:1], "运行中", nil)
			a.preview(t, dir, "single")
			if dpi == 120 {
				a.openMetric(idSpeedTab)
				m := a.newMetricMotion(a.inspect)
				if m == nil {
					t.Fatal("无法渲染速度过渡")
				}
				m.begin(time.Unix(0, 0), false)
				for i := 0; i <= 16; i++ {
					if !m.render(m.at(m.start.Add(m.duration * time.Duration(i) / 16))) {
						t.Fatal("渲染失败")
					}
					a.savePreview(t, dir, fmt.Sprintf("smooth-%02d", i), previewImage(m.frame))
				}
				m.close()
				a.closeMetric()
			}
			a.compact = true
		}
		a.reading = quotaResultReading(quotaclient.Result{QuotaVersion: 2, Limits: []quotaclient.Limit{
			{Period: "daily", RemainingPercent: "99.9", RemainingUSD: "9223372036854.775806"},
			{Period: "weekly", RemainingPercent: "0.0", RemainingUSD: "0.000001"},
		}}, nil)
		a.quotaAmounts = true
		if val, pct := a.reading.totalBalance(); val != "" || pct != "" {
			t.Fatal("不能从周期额度推测余额")
		}
		a.previewCompact(t, dir, "mini-period")
		a.reading = quotaResultReading(quotaclient.Result{QuotaVersion: 2, Limits: []quotaclient.Limit{{Period: "total", RemainingPercent: "99.9", RemainingUSD: "9223372036854.775806"}}}, nil)
		a.reading.updated = now
		a.previewCompact(t, dir, "mini-amount")
		a.reading = panelReading{status: "服务器拒绝了此密钥（HTTP 401），请检查密钥和服务器地址"}
		a.previewCompact(t, dir, "mini-error")
		a.reading = panelReading{status: panelNoMonetary, updated: now}
		a.previewCompact(t, dir, "mini-no-limit")
		a.reading = quotaResultReading(quotaclient.Result{QuotaVersion: 2, Limits: []quotaclient.Limit{
			{Period: "total", LimitUSD: "50.00", RemainingPercent: "0.0", RemainingUSD: "0.000001"},
		}}, nil)
		a.reading.updated = now
		a.reading.performance = fastPreviewPerformance()
		a.hover = idQuery
		a.previewCompact(t, dir, "mini-tiny")
		if dir != "" {
			a.hover, a.compact = 0, false
			a.preview(t, dir, "account-tiny")
		}
		a.freeFonts()
	}
}

func TestSmallBalanceLabels(t *testing.T) {
	a := metricPreviewDesktop(120)
	for value, tone := range map[string]color{"—": subtle, "0.0%": red, "<0.1%": blueText, "10.0%": red, "10.1%": blueText} {
		if balanceLabelColor(value) != tone {
			t.Fatal("总余额警示颜色不一致", value)
		}
	}
	for _, tc := range []struct{ amount, percentage, display string }{
		{"0.000001", "0.0", "<0.1%"},
		{"0.00", "0.0", "0.0%"},
		{"0.05", "0.1", "0.1%"},
	} {
		total := quotaclient.Limit{Period: "total", LimitUSD: "50.00", RemainingUSD: tc.amount, RemainingPercent: json.Number(tc.percentage)}
		a.reading = quotaResultReading(quotaclient.Result{QuotaVersion: 2, Limits: []quotaclient.Limit{total}}, nil)
		if a.reading.smallBalance(-1) || a.reading.smallBalance(1) {
			t.Fatal("越界档位应视为未知")
		}
		for _, compact := range []bool{true, false} {
			a.compact = compact
			if s := a.label(idQuota); !strings.Contains(s, "$"+tc.amount+" "+tc.display) {
				t.Fatalf("小窗和概览读数不一致：%s", s)
			}
		}
		if v := a.floatReading(); v.percent != tc.display || v.amount != "$"+tc.amount {
			t.Fatalf("悬浮窗读数不一致：%s", v.label())
		}
		if _, pct := a.reading.totalBalance(); pct != tc.percentage+"%" {
			t.Fatalf("修正显示值时改变了原始比例：%s", pct)
		}
		daily := total
		daily.Period = "daily"
		a.reading = quotaResultReading(quotaclient.Result{QuotaVersion: 2, Limits: []quotaclient.Limit{daily, total}}, nil)
		if s := a.label(idQuota); strings.Count(s, tc.display) != 2 {
			t.Fatalf("多档读数不一致：%s", s)
		}
	}
}

func (a *desktop) previewCompact(t *testing.T, dir, name string) {
	t.Helper()
	c := a.newCanvas(rect{0, 0, miniWidth, miniHeight})
	if c == nil {
		t.Fatal("无法绘制小窗")
	}
	defer c.close()
	c.drawPage()
	c.finishGraphics()
	var seen []image.Rectangle
	for id := idHome; id < idEnd; id++ {
		if !a.shown(id) {
			continue
		}
		b := a.controlBounds(id)
		r := image.Rect(a.px(b.x), a.px(b.y), a.px(b.x+b.w), a.px(b.y+b.h))
		if !r.In(image.Rect(0, 0, c.width, c.height)) || r.Empty() {
			t.Fatalf("%d DPI 控件 %d 越界", a.dpi, id)
		}
		for _, other := range seen {
			if r.Overlaps(other) {
				t.Fatalf("%d DPI 控件 %d 重叠", a.dpi, id)
			}
		}
		seen = append(seen, r)
		child := a.newCanvas(b)
		if child == nil {
			t.Fatal("无法绘制子控件")
		}
		child.drawControl(id, false, false)
		child.finishGraphics()
		bitBlt.Call(c.dc, uintptr(child.originX), uintptr(child.originY), uintptr(child.width), uintptr(child.height), child.dc, 0, 0, 0x00cc0020)
		child.close()
	}
	if dir != "" {
		a.savePreview(t, dir, name, previewImage(c))
	}
}
