package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
)

func TestAccountReading(t *testing.T) {
	for _, tc := range []struct{ limit, left, used, pct string }{
		{"50.00", "36.80", "13.20", "73.6%"},
		{"50.00", "0.000001", "49.999999", "0.0%"},
		{"9223372036854.775807", "9223372036854.775806", "0.000001", "99.9%"},
		{"0.00", "0.00", "0.00", "0.0%"},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(w, `{"quota_version":2,"limits":[{"period":"total","limit_usd":"%s","remaining_usd":"%s"}]}`, tc.limit, tc.left)
		}))
		v, err := quotaclient.Query(t.Context(), server.URL, "cum-synthetic-key")
		server.Close()
		if err != nil {
			t.Fatal(err)
		}
		p := quotaResultReading(v, err)
		amount, pct := p.totalBalance()
		if amount != "$"+tc.left || pct != tc.pct || p.totalLimit != "$"+tc.limit || p.occupied != "$"+tc.used {
			t.Fatalf("额度快照失真 %+v", p)
		}
		if bad := quotaResultReading(v, errors.New("查询失败")); bad.totalLimit != "" || bad.occupied != "" || len(bad.rows) != 0 {
			t.Fatal("错误不能保留之前的金额")
		}
	}
	for _, v := range []quotaclient.Result{
		{Limits: []quotaclient.Limit{{Period: "total", RemainingPercent: "74"}}},
		{QuotaVersion: 2, SpentUSD: "13.55"},
		{QuotaVersion: 2, Limits: []quotaclient.Limit{{Period: "daily", LimitUSD: "40.00", RemainingUSD: "15.00", RemainingPercent: "37.5"}}},
	} {
		if p := quotaResultReading(v, nil); p.totalLimit != "" || p.occupied != "" {
			t.Fatal("不能推算总额", p)
		}
	}
}

func accountResult(cents int) quotaclient.Result {
	return quotaclient.Result{QuotaVersion: 2, Limits: []quotaclient.Limit{{Period: "total", LimitUSD: "50.00", RemainingUSD: fmt.Sprintf("%d.%02d", cents/100, cents%100), RemainingPercent: json.Number(fmt.Sprintf("%.1f", float64(cents)/50))}}}
}

func setAccount(a *desktop, cents int) {
	a.reading = quotaResultReading(accountResult(cents), nil)
	a.reading.updated = time.Date(2026, 12, 13, 16, 20, 32, 0, time.Local)
	a.reading.performance = fastPreviewPerformance()
	a.banked.status = quotaclient.BankedResetStatus{Remaining: 3, Revision: "00000000000000000000000000000001", Eligible: true, HasUsage: cents != 5000}
	a.banked.notice = ""
}

func TestAccountOverview(t *testing.T) {
	dir := os.Getenv("CPA_UI_PREVIEW_DIR")
	if dir != "" {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, ok := startGraphics()
	if !ok {
		t.Fatal("无法初始化图形组件")
	}
	defer stopGraphics.Call(token)
	for _, dpi := range []int{96, 120, 144, 168, 192} {
		a := metricPreviewDesktop(dpi)
		defer a.freeFonts()
		before := quotaResultReading(accountResult(420), nil)
		setAccount(a, 3680)
		if !strings.Contains(a.label(idQuota), "总额度 $50.00，已占用 $13.20") || a.shown(idQuotaAmount) || !a.enabled(idBankedRedeem) {
			t.Fatal("主窗的余额、总额、占用或重置卡状态错误")
		}
		for _, name := range []string{"account", "account-board"} {
			if name == "account-board" {
				items := exampleSessions(a.reading.updated, 4)
				items[0] = metricFixture(a.reading.updated)
				a.setSessions(items, "运行中", nil)
			}
			var occupied []image.Rectangle
			for id := idHome; id < idEnd; id++ {
				if !a.shown(id) {
					continue
				}
				b := a.controlBounds(id)
				r := image.Rect(a.px(b.x), a.px(b.y), a.px(b.x+b.w), a.px(b.y+b.h))
				if r.Empty() || !r.In(image.Rect(0, 0, a.px(pageWidth), a.px(pageHeight))) {
					t.Fatal("控件越界", id, b)
				}
				for _, other := range occupied {
					if r.Overlaps(other) {
						t.Fatal("控件重叠", name, id, r, other)
					}
				}
				occupied = append(occupied, r)
			}
			if dir != "" {
				a.preview(t, dir, name)
			}
			m := a.newResetMotion(before)
			if m == nil || !m.reset.sweep || m.reset.from != 8.4 || m.reset.to != 73.6 {
				t.Fatal("应以本次返回的余额为终点")
			}
			checkResetBounds(t, a, m)
			checkResetBurst(t, a, m)
			end := previewImage(m.detail)
			for _, p := range []float64{0, .1, .32, .6, .89, 1} {
				if !m.render(p) || bytes.Equal(previewImage(m.frame).Pix, end.Pix) != (p == 1) {
					t.Fatal("动效中断或末帧发生跳变", dpi, p)
				}
			}
			m.close()
		}
		a.setSessions(a.sessions[:1], "运行中", nil)
		if dir != "" && dpi == 120 {
			setAccount(a, 0)
			a.preview(t, dir, "account-empty")
			a.reading = quotaResultReading(quotaclient.Result{QuotaVersion: 2, Limits: []quotaclient.Limit{{Period: "total", LimitUSD: "50.00", RemainingUSD: "0.000001", RemainingPercent: "0.0"}}}, nil)
			a.preview(t, dir, "account-tiny")
			if os.Getenv("CPA_BALANCE_FRAMES") == "1" {
				a.accountFrames(t, dir)
			}
		}
		a.compact = true
		if a.newResetMotion(before) != nil {
			t.Fatal("小窗不能播放整页庆祝")
		}
	}
}

// 使用与 WM_DRAWITEM 相同的合成路径，逐行核对条带以外的金额和背景。
func checkResetBounds(t *testing.T, a *desktop, m *metricMotion) {
	t.Helper()
	quota := a.controlBounds(idQuota)
	track := balanceTrack(quota)
	if m.home != nil || m.entrance.x != track.x || m.entrance.w != track.w || m.entrance.h > 38 || m.entrance.y < quota.y+70 || m.entrance.y+m.entrance.h > quota.y+quota.h {
		t.Fatalf("重置动画应仅占额度条区域，实际 %v", m.entrance)
	}
	c := a.newCanvas(quota)
	if c == nil {
		t.Fatal("无法绘制额度区")
	}
	defer c.close()
	c.drawControl(idQuota, false, false)
	target := previewImage(c)
	band := c.pixelBounds(m.entrance)
	a.motion = m
	defer func() { a.motion = nil }()
	for _, p := range []float64{0, .1, .38, .63, .89, 1} {
		if !m.render(p) {
			t.Fatal("无法绘制回升动画")
		}
		c.drawControl(idQuota, false, false)
		img := previewImage(c)
		if bytes.Equal(target.Pix, img.Pix) != (p == 1) {
			t.Fatalf("额度条合成错误，进度 %v", p)
		}
		for y := 0; y < c.height; y++ {
			i := y * img.Stride
			row, ref := img.Pix[i:i+img.Stride], target.Pix[i:i+img.Stride]
			if y < band.y || y >= band.y+band.h {
				if !bytes.Equal(row, ref) {
					t.Fatalf("条带外第 %d 行发生变化", y)
				}
			} else if !bytes.Equal(row[:band.x*4], ref[:band.x*4]) || !bytes.Equal(row[(band.x+band.w)*4:], ref[(band.x+band.w)*4:]) {
				t.Fatalf("第 %d 行左右边界发生变化", y)
			}
		}
	}
}

func TestResetAcceleration(t *testing.T) {
	r := resetEffect{from: 8.4, to: 73.6, sweep: true}
	at := func(ms int) float64 {
		return r.state(float64(time.Duration(ms)*time.Millisecond) / float64(resetDuration)).pct
	}
	if at(0) != r.from || at(700) != r.from {
		t.Fatal("蓄力时不能抢先改变进度")
	}
	last := 0.
	for ms := 1050; ms <= 2100; ms += 350 {
		step := at(ms) - at(ms-350)
		if step <= last {
			t.Fatalf("冲刺没有持续加速 %d ms", ms)
		}
		last = step
	}
	for _, ms := range []int{2100, 2320, 2800, 3200} {
		if at(ms) != r.to {
			t.Fatal("星光溢出不应使余额超出真实终点", at(ms))
		}
	}
	r.sweep = false
	if at(1250) != r.to {
		t.Fatal("没有可比较的旧值时不能模拟余额增加")
	}
}

// 星芒可以短暂越过轨道，但不能盖住金额、百分比或相邻控件。
func checkResetBurst(t *testing.T, a *desktop, m *metricMotion) {
	t.Helper()
	c := a.newCanvas(a.controlBounds(idQuota))
	if c == nil {
		t.Fatal("无法绘制星光")
	}
	defer c.close()
	c.drawControl(idQuota, false, false)
	original := previewImage(c)
	a.motion = m
	defer func() { a.motion = nil }()
	band := c.pixelBounds(m.entrance)
	visible := false
	for _, ms := range []int{2130, 2240, 2400, 2520, 2660, 2780} {
		if !m.render(float64(time.Duration(ms)*time.Millisecond) / float64(m.duration)) {
			t.Fatal("爆发帧失败")
		}
		c.drawControl(idQuota, false, false)
		frame := previewImage(c)
		for y := 0; y < c.height; y++ {
			if y >= band.y && y < band.y+band.h {
				continue
			}
			for x := 0; x < c.width; x++ {
				base := original.RGBAAt(x, y)
				if frame.RGBAAt(x, y) == base {
					continue
				}
				if base.R != 255 || base.G != 255 || base.B != 255 || x < band.x || x >= band.x+band.w {
					t.Fatalf("星光覆盖了读数或越过左右边界 %d DPI (%d,%d)", a.dpi, x, y)
				}
				if y < band.y-a.px(14) {
					visible = true
				}
			}
		}
	}
	if !visible {
		t.Fatal("主星抵达后应有可见的星芒越过轨道")
	}
}

// 常驻光带只在有余额的区域内移动，循环结束后不留亮边或残影。
func TestAccountStarlight(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, ok := startGraphics()
	if !ok {
		t.Fatal("无法初始化图形组件")
	}
	defer stopGraphics.Call(token)
	for _, dpi := range []int{96, 120, 144, 168, 192} {
		a := metricPreviewDesktop(dpi)
		bar := balanceTrack(a.controlBounds(idQuota))
		c := a.newCanvas(bar)
		if c == nil {
			t.Fatal("无法分配轨道")
		}
		draw := func(s trackState) *image.RGBA {
			c.box(bar, 0, white)
			c.drawBalanceTrack(bar, s)
			return previewImage(c)
		}
		empty := draw(trackState{})
		tiny := draw(trackState{tiny: true})
		if bytes.Equal(empty.Pix, tiny.Pix) {
			t.Fatal("不能将不足 0.1% 的余额画成空轨道")
		}
		for _, pct := range []float64{0, 8.4, 21, 46, 73.6, 100} {
			start := draw(trackState{pct: pct})
			end := draw(trackState{pct: pct, phase: 1})
			if !bytes.Equal(start.Pix, end.Pix) {
				t.Fatalf("星光循环首尾不一致 %d DPI，%v%%", dpi, pct)
			}
			mid := draw(trackState{pct: pct, phase: .18, light: .52, power: .42})
			if bytes.Equal(start.Pix, mid.Pix) != (pct == 0) {
				t.Fatalf("星光状态错误 %v%%", pct)
			}
			x := int(float64(c.width)*pct/100 + .5)
			for y := 0; y < c.height; y++ {
				i, j := y*start.Stride+x*4, (y+1)*start.Stride
				if !bytes.Equal(start.Pix[i:j], mid.Pix[i:j]) {
					t.Fatalf("星光超出余额 %d DPI，%v%%", dpi, pct)
				}
			}
		}
		c.close()
		a.freeFonts()
	}
}

func (a *desktop) accountFrames(t *testing.T, dir string) {
	setAccount(a, 3680)
	a.openMetric(idSpeedTab)
	slide := a.newMetricMotion(a.inspect)
	if slide == nil {
		t.Fatal("详情动画初始化失败")
	}
	slide.begin(time.Unix(0, 0), false)
	for i := 0; i <= 16; i++ {
		if !slide.render(slide.at(slide.start.Add(slide.duration * time.Duration(i) / 16))) {
			t.Fatal("详情帧失败")
		}
		a.savePreview(t, dir, fmt.Sprintf("account-slide-%02d", i), previewImage(slide.frame))
	}
	slide.close()
	a.closeMetric()
	for k, cents := range []int{5000, 3680, 2300, 1050, 420, 0} {
		setAccount(a, cents)
		c := a.newCanvas(a.controlBounds(idQuota))
		for i := range 180 {
			a.balancePhase = float64(i) / 180
			if i >= 120 && i < 156 {
				a.transitions = map[int]transition{idQuota: {value: float64(i-120) / 36, to: 1, last: idQuota}}
			} else {
				a.transitions = nil
			}
			c.drawControl(idQuota, false, false)
			a.savePreview(t, dir, fmt.Sprintf("balance-%03d", k*180+i), previewImage(c))
		}
		c.close()
		a.balancePhase = 0
		a.transitions = nil
	}
	setAccount(a, 420)
	before := a.reading
	a.preview(t, dir, "reset-before")
	setAccount(a, 5000)
	a.banked.status.Remaining = 2
	a.banked.notice = "已重置额度"
	m := a.newResetCelebration(before)
	if m == nil {
		t.Fatal("重置动画初始化失败")
	}
	defer m.close()
	page := a.metricSnapshot(nil)
	if page == nil {
		t.Fatal("概览预览初始化失败")
	}
	defer page.close()
	// 真实的额度控件还会在空白处叠加星芒，每帧都按原生绘制路径合成。
	quota := a.controlBounds(idQuota)
	layer := a.newCanvas(quota)
	if layer == nil {
		t.Fatal("额度控件预览初始化失败")
	}
	defer layer.close()
	a.motion = m
	defer func() { a.motion = nil }()
	frames := int(m.duration * 60 / time.Second)
	for i := 0; i <= frames; i++ {
		if !m.render(float64(i) / float64(frames)) {
			t.Fatal("重置动画绘制失败")
		}
		layer.drawControl(idQuota, false, false)
		if !page.metricLayer(layer, quota, 0, 0, 1) {
			t.Fatal("无法合成额度条")
		}
		a.savePreview(t, dir, fmt.Sprintf("reset-%03d", i), previewImage(page))
	}
}

// 独立桌面上将合成回执交给实际窗口消息处理函数，不执行真实兑换或读取个人配置。
func TestAccountCelebrationNative(t *testing.T) {
	if os.Getenv("CPA_CLIENT_SMOKE") != "1" {
		t.Skip("未开启原生测试")
	}
	if os.Getenv("CPA_CELEBRATION_CHILD") != "1" {
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestAccountCelebrationNative$", "-test.v")
		cmd.Env = append(os.Environ(), "CPA_CELEBRATION_CHILD=1")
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
	if restore == nil {
		t.Skip("缺少独立测试桌面")
	}
	defer restore()
	token, ok := startGraphics()
	if !ok {
		t.Fatal("图形组件初始化失败")
	}
	defer stopGraphics.Call(token)
	app = metricPreviewDesktop(120)
	defer app.freeFonts()
	app.settingsIO.readStartup = func() (bool, error) { return false, nil }
	app.tray.notify = func(uint32) bool { return true }
	if !app.create() {
		t.Fatal("创建测试窗口失败")
	}
	defer destroyWindow.Call(app.hwnd)
	app.changePage(overview, "")
	showWindow.Call(app.hwnd, swShowNoActivate)
	app.stopMetricMotion()
	for _, tc := range []struct {
		mode                   int
		redeemed, failed, play bool
	}{
		{1, false, false, false}, {1, true, true, false}, {2, true, false, false}, {1, true, false, true},
	} {
		setAccount(app, 420)
		app.motionMode = tc.mode
		app.banked.phase = bankedRecheck
		_, id, ok := app.banked.gate.begin()
		if !ok {
			t.Fatal("无法开始模拟核对")
		}
		reply := bankedResetReply{id: id, redeemed: tc.redeemed, quota: accountResult(4600)}
		if tc.failed {
			reply.quotaErr = errors.New("刷新失败")
		}
		app.banked.answers <- reply
		sendMessage.Call(app.hwnd, wmAppBankedReset, 0, 0)
		if (app.motion != nil) != tc.play {
			t.Fatal("错误的庆祝时机", tc)
		}
		if !tc.play {
			continue
		}
		m := app.motion
		if m.reset == nil || m.reset.to != 92 {
			t.Fatal("错误的回升终点")
		}
		app.tickMetricMotion(m.start.Add(time.Second))
		app.tickMetricMotion(m.start.Add(m.duration))
		if app.motion != nil || !strings.Contains(readText(app.handles[idQuota], 256), "$46.00") {
			t.Fatal("动效结束未恢复原生余额")
		}
		app.celebrateReset(quotaResultReading(accountResult(420), nil))
		if !app.intercept(winMsg{Window: app.hwnd, Message: wmKeyDown, WParam: 27}) || app.motion != nil {
			t.Fatal("Esc 应只跳过这一段庆祝")
		}
		app.celebrateReset(quotaResultReading(accountResult(420), nil))
		if app.intercept(winMsg{Window: app.handles[idQuery], Message: wmLButtonDown}) || app.motion != nil {
			t.Fatal("局部动画不能吞掉主窗按钮点击")
		}
	}
	bar := balanceTrack(app.controlBounds(idQuota))
	pos := uintptr(app.px(bar.x+10)) | uintptr(app.px(bar.y+4))<<16
	app.balancePointer(app.hwnd, pos)
	if _, ok := app.transitions[idQuota]; !ok {
		t.Fatal("移入余额条未触发动画")
	}
	app.tickUI(time.Now().Add(balanceDuration))
	app.balancePointer(app.hwnd, pos)
	if len(app.transitions) != 0 {
		t.Fatal("停在同一位置不应重复播放")
	}
	app.balancePointer(app.hwnd, 0)
	app.balancePointer(app.hwnd, pos)
	if _, ok := app.transitions[idQuota]; !ok {
		t.Fatal("移出再进入应能重播")
	}
	app.stopUI()
	app.syncBalance(true)
	if app.balanceEpoch.IsZero() {
		t.Fatal("可见余额应启动常驻彩蛋")
	}
	app.tickBalance(app.balanceEpoch.Add(1500 * time.Millisecond))
	if app.balancePhase != .25 {
		t.Fatal("余额动画未按单调时钟更新")
	}
	app.motionMode = 2
	app.syncBalance(true)
	if !app.balanceEpoch.IsZero() || app.balancePhase != 0 {
		t.Fatal("关闭动效应停止常驻定时器")
	}
	app.motionMode = 1
	app.syncBalance(true)
	showWindow.Call(app.hwnd, swHide)
	if !app.balanceEpoch.IsZero() {
		t.Fatal("隐藏到托盘后仍在播放余额动画")
	}
}
