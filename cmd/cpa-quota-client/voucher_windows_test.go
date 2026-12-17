package main

import (
	"bytes"
	"fmt"
	"image"
	imgcolor "image/color"
	"image/draw"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/Kingderman/cpa-quota-client/internal/money"
	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
	"golang.org/x/sys/windows"
)

func voucherSample(metered bool) quotaclient.Vouchers {
	quota := money.Micro(50_000_000)
	v := quotaclient.Vouchers{Revision: strings.Repeat("a", 32), Eligible: true, Mode: quotaclient.VoucherIncrease,
		Quota: &quota, Spent: 13_200_000,
		Items: []quotaclient.Voucher{
			{ID: strings.Repeat("c", 32), Amount: 20_000_000, IssuedAt: 1797408000000},
			{ID: strings.Repeat("d", 32), Amount: 2_500_000, IssuedAt: 1797422400000},
		},
	}
	if metered {
		v.Mode, v.Quota = quotaclient.VoucherReduce, nil
	}
	return v
}

func TestVoucherDialogAndAnimation(t *testing.T) {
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
	for _, dpi := range []int{96, 120, 144, 192} {
		a := metricPreviewDesktop(dpi)
		defer a.freeFonts()
		for _, name := range []string{"increase", "cumulative", "full", "tiered"} {
			metered := name == "cumulative"
			setAccount(a, 3680)
			a.vouchers.clear()
			a.vouchers.setStatus(voucherSample(metered), nil)
			quota := func(amount, pct string, periods bool) panelReading {
				limits := []quotaclient.Limit{{Period: "total", RemainingPercent: "", LimitUSD: "70.00", RemainingUSD: amount}}
				if periods {
					limits = append([]quotaclient.Limit{{Period: "daily", RemainingPercent: "50.0", LimitUSD: "1.00", RemainingUSD: "0.50"}}, limits...)
				}
				p := quotaResultReading(quotaclient.Result{QuotaVersion: 2, Limits: limits}, nil)
				p.rows[len(p.rows)-1].Value = pct
				p.performance = fastPreviewPerformance()
				return p
			}
			if metered {
				a.reading = quotaResultReading(quotaclient.Result{QuotaVersion: 2, SpentUSD: "13.20", Limits: []quotaclient.Limit{}}, nil)
			}
			if name == "full" {
				setAccount(a, 5000)
			}
			if name == "tiered" {
				a.reading = quota("36.80", "73.6%", true)
			}
			if !a.shown(idVoucher) || !a.enabled(idVoucher) {
				t.Fatal("原生用券入口不可用")
			}
			if dir != "" && name == "increase" {
				a.preview(t, dir, "voucher-overview")
			}
			var animation *fastGIF
			if dir != "" && dpi == 96 && (metered || name == "increase") {
				animation = voucherAnimation()
				animation.addFrame(voucherFrame(t, a))
				animation.Delay[0] = 95
			}
			if metered || name == "increase" {
				a.checkVoucherDialog(t, dir, name)
			}
			if metered && !strings.Contains(a.vouchers.ticket().detail, "$6.80") {
				t.Fatal("没有保留未抵扣部分")
			}
			before := a.reading
			a.reading = quota("56.80", "81.1%", name == "tiered")
			if metered {
				a.reading = quotaResultReading(quotaclient.Result{QuotaVersion: 2, SpentUSD: "0.00", Limits: []quotaclient.Limit{}}, nil)
			}
			if name == "full" {
				a.reading = quota("70.00", "100.0%", false)
			}
			status := voucherSample(metered)
			if metered {
				status.Items[0].Amount = 6_800_000
				status.Spent = 0
				a.banked.status.HasUsage = false
			} else {
				status.Items = status.Items[1:]
				*status.Quota = 70_000_000
			}
			a.vouchers.redeemNotice(status, nil)
			a.vouchers.setStatus(status, nil)
			a.reading.updated = before.updated.Add(5 * time.Second)
			a.reading.performance = fastPreviewPerformance()
			m := a.newVoucherCelebration(before)
			if m == nil || m.duration != resetPlayback || m.reset.amount == nil || m.reset.amount.reverse != metered || m.reset.lightOnly != metered || m.reset.showTotal != (name == "tiered") {
				t.Fatalf("缺少用券动画 %s", name)
			}
			if name == "full" && m.reset.percent != nil {
				t.Fatal("百分比没有变化，不应滚动比例")
			}
			b := a.controlBounds(idQuota)
			c := a.newCanvas(b)
			draw := func() []byte { c.drawControl(idQuota, false, false); return previewImage(c).Pix }
			final := draw()
			a.motion = m
			if animation != nil {
				for i := range 156 {
					if !m.render(float64(i) / 156) {
						t.Fatal("动效合成失败")
					}
					animation.addFrame(voucherFrame(t, a))
				}
			}
			if !m.render(.48) || bytes.Equal(draw(), final) {
				t.Fatal("没有产生字轮动画")
			}
			if !m.render(.73) {
				t.Fatal("没有产生爆发动画")
			}
			if dir != "" && (metered || name == "increase") {
				a.preview(t, dir, "voucher-effect-"+name)
			}
			if !m.render(1) {
				t.Fatal("无法生成末帧")
			}
			if name != "tiered" && !bytes.Equal(draw(), final) {
				t.Fatalf("末帧未还原真实读数 %s", name)
			}
			c.close()
			a.motion = nil
			m.close()
			if animation != nil {
				animation.addFrame(voucherFrame(t, a))
				animation.Delay[len(animation.Delay)-1] = 160
				animation.save(t, dir, "voucher-"+name)
			}
		}
	}
}

// 只绘制真实的额度区域和子控件。沿用 Fast 的 GIF 编码器和固定色板策略。
func (a *desktop) checkVoucherDialog(t *testing.T, dir, name string) {
	t.Helper()
	a.vouchers.dialog = true
	defer func() { a.vouchers.dialog = false }()
	b := rect{0, 0, dialogWidth, voucherDialogHeight}
	c := a.newCanvas(b)
	if c == nil {
		t.Fatal("未能绘制确认框")
	}
	defer c.close()
	c.box(b, 0, white)
	for i, part := range voucherParts {
		c.drawResetPart(i, false, part.id == resetCancel)
	}
	s := a.vouchers.ticket()
	if c.widthOf(s.index, 14, false) > 140 || c.widthOf(s.detail, -12, false) > 356 ||
		c.widthOf(s.before, 14, false) > 288 || c.widthOf(s.after, 14, false) > 288 ||
		c.widthOf(s.note, 14, false) > 356 {
		t.Fatalf("%s 在 %d DPI 下存在截断风险：%+v", name, a.dpi, s)
	}
	if dir != "" {
		a.savePreview(t, dir, "voucher-confirm-"+name, previewImage(c))
	}
}

func TestVoucherDialogExtremes(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, ok := startGraphics()
	if !ok {
		t.Fatal("无法初始化图形组件")
	}
	defer stopGraphics.Call(token)
	dir := os.Getenv("CPA_UI_PREVIEW_DIR")
	if dir != "" {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, dpi := range []int{96, 120, 144, 168, 192} {
		a := metricPreviewDesktop(dpi)
		defer a.freeFonts()
		for _, name := range []string{"large-quota", "large-spent", "remainder", "readonly", "overflow", "zero"} {
			s := voucherSample(name == "large-spent" || name == "remainder" || name == "zero")
			for len(s.Items) < 100 {
				s.Items = append(s.Items, s.Items[0])
			}
			s.Items[99].Amount = 999_999_999_999
			switch name {
			case "large-quota":
				*s.Quota = math.MaxInt64 - s.Items[99].Amount
			case "large-spent":
				s.Spent = math.MaxInt64
			case "remainder":
				s.Spent = 444_444_444_444
			case "readonly":
				s.Eligible = false
			case "overflow":
				*s.Quota = math.MaxInt64
			case "zero":
				s.Spent = 0
			}
			a.vouchers.status, a.vouchers.index = s, 99
			a.checkVoucherDialog(t, dir, name)
		}
	}
}

func voucherAnimation() *fastGIF {
	g := &fastGIF{cache: make(map[imgcolor.RGBA]uint8)}
	for _, pair := range [][2]color{
		{white, ink}, {white, blueText}, {white, blue}, {white, 0x9eeeff},
		{white, 0xffab32}, {0x081d5d, 0x086ef0}, {0x056ed6, 0x9eeeff}, {white, 0x5389ff},
	} {
		for i := range 32 {
			v := trackTint(pair[0], pair[1], float64(i)/31)
			g.palette = append(g.palette, imgcolor.RGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255})
		}
	}
	return g
}

func voucherFrame(t *testing.T, a *desktop) *image.RGBA {
	b := rect{0, 69, pageWidth, 216}
	c := a.newCanvas(b)
	if c == nil {
		t.Fatal("无法绘制用券动效")
	}
	defer c.close()
	c.box(b, 0, white)
	c.drawAccount()
	img := previewImage(c)
	for _, id := range []int{idQuota, idQuery, idVoucher, idBankedRedeem} {
		part := a.newCanvas(a.controlBounds(id))
		if part == nil {
			t.Fatal("无法绘制用券控件")
		}
		part.drawControl(id, false, false)
		layer := previewImage(part)
		offset := image.Pt(part.originX-c.originX, part.originY-c.originY)
		draw.Draw(img, layer.Rect.Add(offset), layer, image.Point{}, draw.Src)
		part.close()
	}
	return img
}

func TestVoucherFlow(t *testing.T) {
	const base = "/v0/resource/plugins/cpa-usage-manager/"
	for _, mode := range []string{"success", "conflict", "malformed", "refreshFailed"} {
		t.Run(mode, func(t *testing.T) {
			var writes, checks, reads atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case base + "vouchers/redeem":
					writes.Add(1)
					if r.Header.Get("X-CPA-Voucher-ID") != strings.Repeat("c", 32) {
						t.Error("提交了错误的券")
					}
					if mode == "conflict" {
						w.WriteHeader(409)
						return
					}
					if mode == "malformed" {
						fmt.Fprint(w, "{}")
						return
					}
					fmt.Fprint(w, `{"mode":"reduce_spent","revision":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","spent_micro_usd":0,"eligible":true,"quota_micro_usd":null,"items":[{"id":"cccccccccccccccccccccccccccccccc","amount_micro_usd":6800000,"issued_at":1797408000000}]}`)
				case base + "vouchers":
					checks.Add(1)
					fmt.Fprint(w, `{"mode":"reduce_spent","revision":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","spent_micro_usd":0,"eligible":true,"quota_micro_usd":null,"items":[]}`)
				case base + "quota":
					reads.Add(1)
					if mode == "refreshFailed" {
						w.WriteHeader(503)
						return
					}
					fmt.Fprint(w, `{"quota_version":2,"spent_usd":"0.00","limits":[]}`)
				case base + "banked-resets":
					fmt.Fprint(w, `{"remaining":3,"eligible":true,"has_usage":false,"revision":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}`)
				default:
					t.Error("不应触发其他请求")
				}
			}))
			defer server.Close()
			a := newDesktop(96)
			defer close(a.done)
			a.cfg = quotaclient.Settings{ServerURL: server.URL, APIKey: "cum-test-synthetic"}
			a.page = overview
			a.vouchers.setStatus(voucherSample(true), nil)
			a.banked.confirm = func() bool { return false }
			a.redeemVoucher()
			if a.banked.pending() {
				t.Fatal("取消仍写入")
			}
			a.banked.confirm = func() bool { return true }
			a.redeemVoucher()
			a.redeemVoucher()
			if a.enabled(idVoucher) || a.enabled(idQuery) || a.enabled(idBankedRedeem) {
				t.Fatal("用券期间未锁定")
			}
			deadline := time.Now().Add(3 * time.Second)
			for a.banked.pending() && time.Now().Before(deadline) {
				a.collectBankedReset()
				time.Sleep(time.Millisecond)
			}
			if a.banked.pending() || reads.Load() != 1 || writes.Load() != 1 || a.banked.status.HasUsage {
				t.Fatal("写入重复或未刷新")
			}
			v := &a.vouchers
			switch mode {
			case "success":
				if !v.success || v.status.CanUse(0) || !strings.Contains(v.notice, "$13.20") || !strings.Contains(v.notice, "$6.80") || !a.reading.metered() {
					t.Fatalf("部分抵扣异常 %q", v.notice)
				}
				a.redeemVoucher()
				if a.banked.pending() {
					t.Fatal("已用为零不应再次抵扣")
				}
			case "refreshFailed":
				if v.success || !strings.Contains(v.notice, "刷新失败") {
					t.Fatal("应区分已兑换与刷新失败")
				}
			default:
				if checks.Load() != 1 || v.success || v.notice == "" || len(v.status.Items) != 0 {
					t.Fatal("冲突或通信异常后必须只读核对")
				}
			}
			a.clearRemote()
			if a.shown(idVoucher) || v.notice != "" || len(v.status.Items) > 0 {
				t.Fatal("切换连接后仍保留旧券")
			}
		})
	}
}

func TestVoucherNativeConfirm(t *testing.T) {
	if os.Getenv("CPA_CLIENT_SMOKE") != "1" {
		t.Skip("需启用 Windows 隐藏控件测试")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, ok := startGraphics()
	if !ok {
		t.Fatal("无法初始化图形组件")
	}
	defer stopGraphics.Call(token)
	prev := app
	app = metricPreviewDesktop(120)
	defer func() { app.freeFonts(); app = prev }()
	app.instance, _, _ = getModuleHandle.Call(0)
	app.vouchers.dialog = true
	form := closeTemplate{style: closeStyle}
	bad := false
	callback := windows.NewCallback(func(h uintptr, m uint32, w, l uintptr) uintptr {
		ret := resetDialogProc(h, m, w, l)
		if m != 0x110 {
			return ret
		}
		next, _, _ := closeGetItem.Call(h, voucherNext)
		use, _, _ := closeGetItem.Call(h, resetUse)
		summary, _, _ := closeGetItem.Call(h, resetSummary)
		if readText(h, 64) != title || use == 0 || next == 0 || summary == 0 || !strings.Contains(readText(summary, 200), "$20.00") {
			bad = true
			endCloseDialog.Call(h, 0)
			return ret
		}
		if l == 0 {
			sendMessage.Call(h, wmCommand, 1, 0)
			return ret
		}
		if l == 3 {
			setFocus.Call(next)
			sendMessage.Call(h, wmCommand, 1, 0)
			cancel, _, _ := closeGetItem.Call(h, resetCancel)
			focus, _, _ := getFocus.Call()
			if focus != cancel {
				bad = true
			}
		} else {
			sendMessage.Call(next, 0xf5, 0, 0)
		}
		if app.vouchers.index != 1 || !strings.Contains(readText(summary, 200), "$2.50") {
			bad = true
		}
		if l == 3 {
			prev, _, _ := closeGetItem.Call(h, voucherPrev)
			setFocus.Call(prev)
			sendMessage.Call(h, wmCommand, 1, 0)
			if app.vouchers.index != 0 || !strings.Contains(readText(summary, 200), "$20.00") {
				bad = true
			}
			sendMessage.Call(h, wmClose, 0, 0)
			return ret
		}
		sendMessage.Call(use, 0xf5, 0, 0)
		if l == 2 {
			sendMessage.Call(h, wmClose, 0, 0)
		}
		return ret
	})
	for i := range 4 {
		app.vouchers.setStatus(voucherSample(true), nil)
		if i == 2 {
			app.vouchers.status.Spent = 0
		}
		result, _, _ := showCloseDialog.Call(app.instance, uintptr(unsafe.Pointer(&form)), 0, callback, uintptr(i))
		if bad || app.tray.prompt != 0 || (result == resetUse) != (i == 1) || i != 1 && result != resetCancel {
			t.Fatalf("原生代金券确认异常 %d/%d", i, result)
		}
	}
}

func TestVoucherResumeOnlyReads(t *testing.T) {
	var count atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-CPA-Voucher-Action") != "" || strings.HasSuffix(r.URL.Path, "/redeem") {
			t.Error("恢复时禁止重发兑换")
		}
		count.Add(1)
		if strings.HasSuffix(r.URL.Path, "/quota") {
			fmt.Fprint(w, `{"quota_version":2,"spent_usd":"1.20","limits":[]}`)
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	a := newDesktop(96)
	defer close(a.done)
	a.page = overview
	a.cfg = quotaclient.Settings{ServerURL: server.URL, APIKey: "cum-test-synthetic"}
	a.remembered = true
	a.banked.phase = voucherRedeem
	a.applyHostState(false)
	if !a.recheckOnResume || a.banked.pending() {
		t.Fatal("隐藏时应只保留待核对标记")
	}
	a.recheckAfterHost()
	a.recheckAfterHost()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		a.collect()
		a.collectBankedReset()
		if !a.quotaLoading() && !a.banked.pending() && a.vouchers.read.cancel == nil && a.performanceRequest.cancel == nil {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if count.Load() != 4 || !a.reading.metered() || a.vouchers.success || a.vouchers.notice == "" {
		t.Fatalf("应只读刷新，保留未确认提示，收到 %d 次", count.Load())
	}
}
