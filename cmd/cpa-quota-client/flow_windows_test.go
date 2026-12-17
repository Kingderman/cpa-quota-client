//go:build windows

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

// 隐藏窗口只连接回环测试服务器。进程隔离窗口类和 WM_QUIT，不运行 main 或加载用户设置。
func TestHiddenWindowFlow(t *testing.T) {
	if os.Getenv("CPA_CLIENT_SMOKE") != "1" {
		t.Skip("设置 CPA_CLIENT_SMOKE=1 以验证 Windows 原生控件")
	}
	if os.Getenv("CPA_CLIENT_FLOW_CHILD") != "1" {
		ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestHiddenWindowFlow$", "-test.count=1")
		cmd.Env = append(os.Environ(), "CPA_CLIENT_FLOW_CHILD=1")
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("隐藏窗口验证失败：%v\n%s", err, out)
		}
		return
	}

	// 即使直接执行子进程用例，合成会话也只能写入临时目录。
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	const key = "cum-window-only_synthetic"
	const base = "/v0/resource/plugins/cpa-usage-manager/"
	var queries, syncs, performanceQueries atomic.Int32
	releasePerformance := make(chan int, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer "+key {
			t.Error("请求方法或凭据不正确")
		}
		switch r.RequestURI {
		case base + "quota":
			queries.Add(1)
			if r.Header.Get("X-CPA-Include-Quota-Amounts") != "" {
				t.Error("v2 查询不应使用旧版 opt-in 头")
			}
			fmt.Fprint(w, `{"quota_version":2,"limits":[{"period":"daily","limit_usd":"2.90","remaining_usd":"1.234567"}]}`)
		case base + "performance":
			performanceQueries.Add(1)
			// 由窗口测试明确放行，验证额度和按钮无需等待这次请求。
			select {
			case code := <-releasePerformance:
				w.WriteHeader(code)
				if code == http.StatusOK {
					fmt.Fprint(w, `{"latest":{"output_tokens":1280,"generation_ms":12500,"ttft_ms":680}}`)
				}
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
				t.Error("性能测试没有放行")
			}
		case base + "prices":
			if r.Header.Get("X-CPA-Include-Discounts") != "1" || r.Header.Get("X-CPA-Include-Original-Prices") != "1" {
				t.Error("同步价格时应在同一请求获取当前折扣与原价")
			}
			switch syncs.Add(1) {
			case 1:
				w.WriteHeader(http.StatusNotFound)
				return
			case 3:
				fmt.Fprint(w, tierCatalogJSON)
				return
			case 4:
				fmt.Fprint(w, exactCatalogJSON)
				return
			}
			rows := make([]string, priceRows+1)
			for i := range rows {
				rows[i] = fmt.Sprintf(`{"model":"model-%02d","currency":"USD","input_micro":1234567,"output_micro":2000000,"cache_read_micro":1,"cache_creation_micro":0}`, i)
			}
			fmt.Fprintf(w, `{"items":[%s]}`, strings.Join(rows, ","))
		case base + "banked-resets", base + "vouchers":
			w.WriteHeader(http.StatusNotFound)
		default:
			t.Error("意外请求")
		}
	}))
	defer server.Close()

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, ok := startGraphics()
	if !ok {
		t.Fatal("图形组件初始化失败")
	}
	defer stopGraphics.Call(token)
	app = newDesktop(96)
	defer app.freeFonts()
	if !app.create() {
		t.Fatal("无法创建隐藏窗口")
	}
	defer destroyWindow.Call(app.hwnd)
	app.cfg = quotaclient.Settings{ServerURL: server.URL, APIKey: key}
	app.changePage(overview, "")
	click := func(id int) { sendMessage.Call(app.hwnd, wmCommand, uintptr(id), app.handles[id]) }
	deliver := func(switchBeforeDispatch bool) {
		t.Helper()
		select {
		case result := <-app.answers:
			if switchBeforeDispatch {
				if result.err != nil || len(result.items) == 0 {
					t.Fatal("切页前应收到一份可用的新价格")
				}
				click(idHome)
			}
			app.answers <- result
			sendMessage.Call(app.hwnd, wmAppResult, 0, 0)
		case <-time.After(5 * time.Second):
			t.Fatal("没有收到请求结果")
		}
	}
	if visible, _, _ := isWindowVisible.Call(app.hwnd); visible != 0 || app.reader != nil ||
		app.request.cancel != nil || queries.Load()+syncs.Load()+performanceQueries.Load() != 0 {
		t.Fatal("初始化不应显示窗口、读取会话或发起请求")
	}
	exerciseWindowSessions(t, home, click, func() {
		click(idQuery)
		click(idQuery)         // 忙碌时忽略重复点击。
		click(idSessionExpand) // 展开时查询可以完成，额度暂不显示。
		deliver(false)
		if queries.Load() != 1 || app.request.cancel != nil || len(app.reading.rows) != 1 ||
			app.reading.rows[0].Value != "42.5%" || !app.fullList() || app.shown(idQuery) ||
			readText(app.handles[idQuota], 256) != "" {
			t.Fatal("展开时应仅保存一次额度回包，隐藏按钮和原生额度读数")
		}
		click(idSessionExpand)
		if app.expanded || !app.shown(idQuery) || !app.enabled(idQuery) || app.performanceRequest.cancel == nil ||
			!strings.Contains(readText(app.handles[idQuota], 256), "42.5%。此 Key 最近一次请求，正在查询…") {
			t.Fatal("收起后应恢复原额度和查询按钮")
		}
		releasePerformance <- http.StatusOK
		deliver(false)
	})
	const performance = "此 Key 最近一次请求，输出 1,280 Token，速度 102.4 TPS，生成耗时 12.5 s，首字延迟 680 ms。"
	var savedModes []bool
	app.saveQuotaAmounts = func(v bool) error { savedModes = append(savedModes, v); return nil }
	click(idQuotaAmount)
	if !app.quotaAmounts || readText(app.handles[idQuota], 256) != "今日剩余 $1.234567。"+performance ||
		!strings.Contains(readText(app.handles[idQuotaAmount], 256), "已选中") {
		t.Fatal("金额应在同一回包中即时切换，并更新原生读数")
	}
	click(idQuotaPercent)
	if app.quotaAmounts || readText(app.handles[idQuota], 256) != "今日剩余 42.5%。"+performance ||
		queries.Load() != 1 || performanceQueries.Load() != 1 || len(savedModes) != 2 || !savedModes[0] || savedModes[1] {
		t.Fatal("切换显示不应重新查询，且应保存用户选择")
	}
	click(idPrices)
	if app.page != prices || syncs.Load() != 0 || app.request.cancel != nil {
		t.Fatal("进入价目表不应自动同步")
	}
	click(idSync)
	deliver(false)
	if !app.catalog.unavailable || app.catalog.status != quotaclient.ErrPricesUnavailable.Error() || len(app.catalog.items) != 0 {
		t.Fatal("404 应提示未开通，不显示价格")
	}
	click(idSync)
	deliver(false)
	row := readText(app.handles[idPriceRow], 512)
	if app.catalog.pages() != 2 || app.catalog.status != "" || !strings.Contains(row, "未提供") || strings.Contains(row, "1.234567") ||
		!strings.Contains(row, "费用倍率 —") || !strings.Contains(row, "输出价格 2.00 USD / 百万 Token") {
		t.Fatalf("旧版服务缺少折扣和基准时也应显示输出价，不在列表中显示输入价：%s", row)
	}
	click(idPriceRow)
	if !strings.Contains(readText(app.handles[idPriceInfo], 512), "1.234567") {
		t.Fatal("旧版服务的单价未进入详情控件")
	}
	click(idPriceBack)
	assertCleared := func(start int) {
		t.Helper()
		for id := start; id < idEnd; id++ {
			if readText(app.handles[id], 512) != "" {
				t.Fatalf("控件 %d 仍保留上一份读数的辅助功能名称", id)
			}
		}
	}
	if readText(app.handles[idPriceRow+1], 512) == "" {
		t.Fatal("首页应有多条可读报价")
	}
	click(idNext)
	if app.catalog.index != 1 {
		t.Fatal("价格翻页失败")
	}
	assertCleared(idPriceRow + 1)
	setText(app.handles[idFilter], "no-match")
	assertCleared(idPriceRow)
	setText(app.handles[idFilter], "MODEL-01")
	if len(app.catalog.visible) != 1 || app.catalog.index != 0 || app.catalog.visible[0].Model != "model-01" || syncs.Load() != 2 {
		t.Fatal("搜索应在本机过滤，并返回第一页")
	}
	setText(app.handles[idFilter], "")
	click(idSync)
	deliver(false)
	exerciseTierPrices(t)
	exerciseCatalogControls(t)
	if syncs.Load() != 3 || queries.Load() != 1 {
		t.Fatal("切换价档或查看详情不应发起网络请求")
	}
	setText(app.handles[idFilter], "model-01")
	click(idSync)
	deliver(false)
	row = readText(app.handles[idPriceRow], 512)
	if len(app.catalog.visible) != 1 || !strings.Contains(row, "model-01") || !strings.Contains(row, "费用倍率 —") ||
		!strings.Contains(row, "输出价格 0.05 USD / 百万 Token") {
		t.Fatalf("新报价缺少基准时应保留搜索词并清除旧倍率：%s", row)
	}
	exerciseExactPriceDetails(t)
	if syncs.Load() != 4 || queries.Load() != 1 {
		t.Fatal("展示原价或切换币种不能额外查询")
	}
	click(idSync)
	deliver(true) // 等服务器已成功返回，再切页，模拟价格消息迟到。
	if app.page != overview || app.request.cancel != nil || len(app.reading.rows) != 1 || app.reading.rows[0].Value != "42.5%" || queries.Load() != 1 {
		t.Fatal("迟到的价格结果不能污染额度")
	}
	assertCleared(idPriceRow)
	if !strings.Contains(readText(app.handles[idQuota], 256), "42.5%。"+performance) || performanceQueries.Load() != 1 {
		t.Fatal("回到概览后应重新显示同一密钥的读数")
	}

	// 旧回复已经到达，但尚未分发。重试和换 Key 都必须作废它。
	delayedResult := func() reply {
		t.Helper()
		click(idQuery)
		deliver(false)
		releasePerformance <- http.StatusOK
		select {
		case r := <-app.answers:
			if r.performance == nil || r.performance.description() != performance {
				t.Fatal("未收到完整性能回复")
			}
			return r
		case <-time.After(5 * time.Second):
			t.Fatal("未收到性能回复")
			return reply{}
		}
	}
	stale := delayedResult()
	click(idQuery)
	deliver(false)
	app.answers <- stale
	sendMessage.Call(app.hwnd, wmAppResult, 0, 0)
	if app.performanceRequest.cancel == nil || !strings.Contains(readText(app.handles[idQuota], 256), "正在查询…") {
		t.Fatal("上次查询的性能回复影响了新查询")
	}
	releasePerformance <- http.StatusNotFound
	deliver(false)
	if readText(app.handles[idQuota], 256) != "今日剩余 42.5%。此 Key 最近一次请求，服务器未开通性能查询。" {
		t.Fatal("旧插件应保留额度且不复用过期速度")
	}
	stale = delayedResult()
	app.cfg.APIKey = "invalid"
	app.clearRemote()
	app.answers <- stale
	sendMessage.Call(app.hwnd, wmAppResult, 0, 0)
	assertCleared(idQuota)
	click(idQuery)
	deliver(false)
	if app.reading.status == "" || app.reading.performance != (performanceReading{}) ||
		app.performanceRequest.cancel != nil || queries.Load() != 4 || performanceQueries.Load() != 4 {
		t.Fatal("失败的额度查询不应发起性能查询或保留其他 Key 的读数")
	}
	app.cfg.APIKey = key
	app.clearRemote()

	exerciseCloseSettings(t)
}
