package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
)

func TestBankedResetFlow(t *testing.T) {
	if os.Getenv("CPA_CLIENT_SMOKE") != "1" {
		t.Skip("设置 CPA_CLIENT_SMOKE=1 以验证 Windows 原生控件")
	}
	if os.Getenv("CPA_BANKED_FLOW_CHILD") != "1" {
		ctx, cancel := context.WithTimeout(t.Context(), 28*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestBankedResetFlow$", "-test.count=1")
		cmd.Env = append(os.Environ(), "CPA_BANKED_FLOW_CHILD=1")
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("Banked Reset 窗口验证失败：%v\n%s", err, out)
		}
		return
	}

	t.Setenv("CODEX_HOME", t.TempDir())
	const revisionA = "60a47de31c221603d99feaa1e084bcaf"
	const revisionB = "709c6deb61ec47b6b961fb42f6286c7b"
	const base = "/v0/resource/plugins/cpa-usage-manager/"
	const key = "cum-banked-test-key"
	const newKey = "cum-other-test-key"
	var mode, quotas, queries, redeems atomic.Int32
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if auth != "Bearer "+key && auth != "Bearer "+newKey || r.Method != http.MethodGet || r.URL.RawQuery != "" {
			t.Error("认证或资源请求不正确")
			http.Error(w, "fixture rejected request", http.StatusBadRequest)
			return
		}
		switch r.URL.Path {
		case base + "quota":
			quotas.Add(1)
			usd := "1.00"
			if m := mode.Load(); m == 1 || m == 3 {
				usd = "2.00"
			}
			fmt.Fprintf(w, `{"quota_version":2,"limits":[{"period":"daily","limit_usd":"2.00","remaining_usd":"%s"}]}`, usd)
		case base + "performance":
			fmt.Fprint(w, `{"latest":null}`)
		case base + "vouchers":
			http.NotFound(w, r)
		case base + "banked-resets":
			queries.Add(1)
			if auth == "Bearer "+newKey {
				http.NotFound(w, r)
				return
			}
			switch mode.Load() {
			case 1:
				fmt.Fprintf(w, `{"remaining":2,"eligible":true,"has_usage":false,"revision":"%s"}`, revisionB)
			case 3:
				fmt.Fprintf(w, `{"remaining":0,"eligible":true,"has_usage":true,"revision":"%s"}`, revisionA)
			case 4:
				fmt.Fprintf(w, `{"remaining":4,"eligible":false,"has_usage":true,"revision":"%s"}`, revisionA)
			default:
				fmt.Fprintf(w, `{"remaining":3,"eligible":true,"has_usage":true,"revision":"%s"}`, revisionA)
			}
		case base + "banked-resets/redeem":
			if auth != "Bearer "+key || r.Header.Get("X-CPA-Reset-Action") != "redeem" ||
				r.Header.Get("X-CPA-Reset-Revision") != revisionA {
				t.Error("兑换连接或版本不正确")
			}
			redeems.Add(1)
			switch mode.Load() {
			case 0:
				select {
				case <-release:
				case <-r.Context().Done():
					return
				}
				mode.Store(1)
				fmt.Fprintf(w, `{"remaining":2,"eligible":true,"has_usage":false,"revision":"%s"}`, revisionB)
			case 2:
				mode.Store(3)
				w.WriteHeader(http.StatusConflict)
				fmt.Fprint(w, `{"error":"stale_revision"}`)
			default:
				t.Error("意外兑换")
				http.Error(w, "fixture rejected redeem", http.StatusBadRequest)
			}
		default:
			t.Errorf("意外请求 %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	graphics, ok := startGraphics()
	if !ok {
		t.Fatal("无法初始化图形组件")
	}
	defer stopGraphics.Call(graphics)
	app = newDesktop(96)
	defer app.freeFonts()
	if !app.create() {
		t.Fatal("无法创建隐藏窗口")
	}
	defer destroyWindow.Call(app.hwnd)
	app.cfg = quotaclient.Settings{ServerURL: server.URL, APIKey: key}
	app.changePage(overview, "")
	click := func(id int) { sendMessage.Call(app.hwnd, wmCommand, uintptr(id), app.handles[id]) }
	wait := func(check func() bool) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			sendMessage.Call(app.hwnd, wmAppResult, 0, 0)
			sendMessage.Call(app.hwnd, wmAppBankedReset, 0, 0)
			if check() {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatal("未收到预期的额度或重置状态")
	}
	readout := func() string { return readText(app.handles[idBankedStatus], 256) }
	confirmations := 0
	app.banked.confirm = func() bool {
		confirmations++
		return confirmations > 1
	}
	if app.enabled(idBankedRedeem) || redeems.Load() != 0 {
		t.Fatal("初次查询之前应禁用兑换")
	}
	click(idQuery)
	wait(func() bool { return app.enabled(idBankedRedeem) })
	if queries.Load() != 1 || !strings.Contains(readout(), "可用重置次数 3") {
		t.Fatalf("原生读数没有展示 3 次：%s", readout())
	}
	click(idBankedRedeem)
	if confirmations != 1 || redeems.Load() != 0 {
		t.Fatal("取消确认不应发出兑换")
	}
	click(idBankedRedeem)
	wait(func() bool { return redeems.Load() == 1 })
	if app.enabled(idBankedRedeem) || app.enabled(idQuery) {
		t.Fatal("兑换过程中应禁用兑换和额度查询")
	}
	click(idBankedRedeem)
	click(idQuery)
	if confirmations != 2 {
		t.Fatal("忙碌时忽略重复确认")
	}
	close(release)
	wait(func() bool { return app.banked.phase == bankedIdle && quotas.Load() == 2 })
	rows, _ := app.reading.displayed(false)
	if len(rows) != 1 || rows[0].Value != "100.0%" || app.enabled(idBankedRedeem) ||
		redeems.Load() != 1 || !strings.Contains(readout(), "可用重置次数 2。已重置额度") {
		t.Fatalf("成功后应采用服务器剩余次数并刷新额度，得到 %v / %s", rows, readout())
	}

	mode.Store(2)
	click(idQuery)
	wait(func() bool { return app.enabled(idBankedRedeem) })
	click(idBankedRedeem)
	wait(func() bool { return app.banked.phase == bankedIdle && queries.Load() == 3 && quotas.Load() == 4 })
	if app.enabled(idBankedRedeem) || redeems.Load() != 2 || confirmations != 3 ||
		!strings.Contains(readout(), "可用重置次数 0。重置状态已变化") {
		t.Fatalf("冲突后应查询额度和次数，不自动兑换：%s", readout())
	}

	mode.Store(4)
	click(idQuery)
	wait(func() bool { return strings.Contains(readout(), "可用重置次数 4。共享额度无法重置") })
	if app.enabled(idBankedRedeem) {
		t.Fatal("共享 Key 应禁用兑换")
	}
	click(idQuery)
	wait(func() bool { return strings.Contains(readout(), "可用重置次数 4") })
	app.fetchBankedReset()
	staleID := app.banked.gate.id
	var stale bankedResetReply
	select {
	case stale = <-app.banked.answers:
	case <-time.After(3 * time.Second):
		t.Fatal("未取得准备迟发的旧回应")
	}
	if stale.id != staleID || stale.err != nil {
		t.Fatal("未取得旧连接的有效回应")
	}
	app.clearRemote()
	app.cfg.APIKey = newKey
	app.banked.answers <- stale
	click(idQuery)
	wait(func() bool { return strings.Contains(readout(), "服务器未开通") })
	if app.enabled(idBankedRedeem) || strings.Contains(readout(), "可用重置次数") || redeems.Load() != 2 {
		t.Fatalf("旧服务器的 404 不能携带另一把 Key 的次数：%s", readout())
	}
}
