package main

import (
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
	"unsafe"

	"github.com/Kingderman/cpa-quota-client/internal/codexstats"
	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
)

// CPA_UI_PREVIEW_DIR 显式启用。只使用合成数据和正式绘图路径，不创建窗口、读取设置或发请求。
func TestDesktopPreviews(t *testing.T) {
	dir := os.Getenv("CPA_UI_PREVIEW_DIR")
	if dir == "" {
		t.Skip("未指定预览目录")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, ok := startGraphics()
	if !ok {
		t.Fatal("无法初始化 GDI+")
	}
	defer stopGraphics.Call(token)
	for _, dpi := range []int{96, 120, 144, 168, 192} {
		a := newDesktop(dpi)
		a.page = overview
		a.setSessions(nil, "未找到 Codex 会话", nil)
		a.preview(t, dir, "first")
		now := time.Date(2026, 12, 13, 16, 20, 32, 0, time.Local)
		a.cfg = quotaclient.Settings{ServerURL: "https://cpa.example.com", APIKey: "synthetic"}
		list := exampleSessions(now, 11)
		a.setSessions(list[:1], "运行中", nil)
		a.reading = panelReading{rows: []quotaclient.Row{
			{Label: "5 小时剩余", Value: "73.6%"}, {Label: "今日剩余", Value: "58.2%"}, {Label: "本周剩余", Value: "84.9%"}, {Label: "本月剩余", Value: "28.5%"}, {Label: "总额度剩余", Value: "42.0%"}, {Label: "并发剩余", Value: "100%"},
		}, updated: now}
		a.reading.performance = newPerformanceReading(&quotaclient.Performance{
			OutputTokens: new(int64(1280)), GenerationMS: new(int64(12500)), TTFTMS: new(int64(680)),
		}, nil)
		a.banked.status = quotaclient.BankedResetStatus{
			Remaining: 3, Revision: "60a47de31c221603d99feaa1e084bcaf", Eligible: true, HasUsage: true,
		}
		a.preview(t, dir, "overview")
		a.banked.status.Remaining = 1000000
		banked := a.newCanvas(controls[idBankedStatus].bounds)
		if banked == nil {
			t.Fatal("无法绘制重置次数预览")
		}
		titleWidth := banked.widthOf(bankedTitle, bankedTextSize, true)
		countWidth := banked.widthOf("1000000", bankedTextSize, true)
		banked.close()
		if titleWidth > bankedTitleWidth || countWidth > bankedCountWidth {
			t.Fatalf("%d DPI 的重置标题或次数会截断：%d / %d", dpi, titleWidth, countWidth)
		}
		a.preview(t, dir, "banked-maximum")
		a.banked.status.Remaining = 3
		a.float = floatWindow{hwnd: 1, shown: true} // 仅合成开关外观，不创建任何窗口。
		a.preview(t, dir, "float-on")
		a.float = floatWindow{}
		a.previewClose(t, dir)
		a.previewMetrics(t, dir, now)
		a.setSessions(list[:1], "运行中", nil)
		a.setSessions(list[:2], "运行中", nil)
		a.preview(t, dir, "pair")
		a.setSessions(list[:4], "运行中", nil)
		a.preview(t, dir, "four")
		a.setSessions(list, "运行中", nil)
		a.preview(t, dir, "multiple")
		a.toggleExpanded()
		a.preview(t, dir, "expanded")
		a.openSession(1)
		a.preview(t, dir, "detail")
		a.backToSessions()
		a.pageBy(1)
		a.preview(t, dir, "last")
		completed := list[0]
		completed.Status, completed.SpeedAt = "最近完成", completed.UpdatedAt
		a.setSessions(nil, "暂无运行中的任务", &completed)
		a.preview(t, dir, "finished")
		completed.HasTPS, completed.History = false, nil
		a.setSessions(nil, "暂无运行中的任务", &completed)
		a.preview(t, dir, "no-timing")
		a.setSessions(list[:1], "运行中", nil)
		a.reading.rows = a.reading.rows[:2]
		a.preview(t, dir, "two")
		a.reading.rows = a.reading.rows[:1]
		a.preview(t, dir, "one")
		a.reading.rows = []quotaclient.Row{{Label: "累计花费", Value: "$9223372036854.775807"}}
		extreme := list[0]
		extreme.TPS, extreme.TPSHeld = codexstats.MaxTPS, true
		extreme.History = []float64{2500, codexstats.MaxTPS}
		extreme.ContextWindow = extreme.ContextUsed
		extreme.Input = extreme.Cached
		a.setSessions([]codexstats.Session{extreme}, "运行中", nil)
		a.reading.performance = newPerformanceReading(&quotaclient.Performance{
			OutputTokens: new(int64(math.MaxInt64)), GenerationMS: new(int64(math.MaxInt64)), TTFTMS: new(int64(math.MaxInt64)),
		}, nil)
		a.preview(t, dir, "extreme")
		a.reading = panelReading{status: panelNoMonetary, updated: now, performance: newPerformanceReading(nil, nil)}
		a.preview(t, dir, "no-history")
		a.reading.performance = newPerformanceReading(&quotaclient.Performance{OutputTokens: new(int64(240))}, nil)
		a.preview(t, dir, "partial")
		a.reading = panelReading{status: "服务器拒绝了此密钥（HTTP 401），请检查密钥和服务器地址"}
		a.banked.status = quotaclient.BankedResetStatus{}
		a.banked.message = "请检查插件 Key"
		a.preview(t, dir, "error")
		a.page = prices
		a.preview(t, dir, "waiting")
		a.request.begin()
		a.preview(t, dir, "catalog-loading")
		a.request.invalidate()
		a.catalog.status = "连接服务器超时，请稍后重试。"
		a.preview(t, dir, "catalog-error")
		a.catalog.status, a.catalog.unavailable = "", true
		a.preview(t, dir, "catalog-unavailable")
		a.catalog.unavailable = false
		a.catalog.updated = now
		a.preview(t, dir, "catalog-empty")
		for i, m := range []string{"example-large", "example-mini", "example-max", "example-fast", "example-reasoning", "example-vision", "example-text"} {
			p := quotaclient.Price{Model: m, Currency: "USD", InputMicro: 2_000_000, OutputMicro: 12_000_000, CacheReadMicro: 200_000, CacheCreationMicro: 2_500_000}
			if i == 2 || i == 4 {
				p.Currency = "CNY"
				p.InputMicro = 18_000_000
				p.CacheReadMicro = 1_400_000
				p.OutputMicro = 76_000_000
				p.CacheCreationMicro = 20_000_000
			}
			a.catalog.items = append(a.catalog.items, p)
		}
		a.catalog.filter("offline-demo")
		a.preview(t, dir, "catalog-no-match")
		a.catalog.filter("")
		a.preview(t, dir, "catalog")
		a.catalog.items[0] = quotaclient.Price{Model: "very-long-model-name-with-channel-and-suffix-that-needs-a-second-view", Currency: "USD", InputMicro: 9223372036854775807, OutputMicro: 9223372036854775807, CacheReadMicro: 9223372036854775807, CacheCreationMicro: 9223372036854775807}
		a.catalog.filter("")
		a.preview(t, dir, "long")
		a.previewPriceTiers(t, dir)
		a.page = settings
		a.checks = [3]bool{true, false, false}
		a.startupKnown = true
		a.preview(t, dir, "settings")
		a.closeDraft = closeToTray
		a.preview(t, dir, "settings-tray")
		a.closeDraft = closeExit
		a.preview(t, dir, "settings-exit")
		a.freeFonts()
	}
}

func (a *desktop) preview(t *testing.T, dir, name string) {
	t.Helper()
	c := a.newCanvas(rect{0, 0, pageWidth, pageHeight})
	if c == nil {
		t.Fatal("无法创建离屏位图")
	}
	defer c.close()
	c.drawPage()
	for id := idHome; id < idEnd; id++ {
		if !a.shown(id) {
			continue
		}
		if controls[id].kind == edit {
			// 真机上这些区域由原生 EDIT 绘制。示例仅放置假地址和掩码，不读取用户输入。
			switch id {
			case idURL:
				c.text(controls[id].bounds, "https://cpa.example.com", 15, ink, left)
			case idKey:
				c.text(controls[id].bounds, "•••••••••••••••••••", 15, ink, left)
			case idFilter:
				if name == "catalog-no-match" {
					c.text(controls[id].bounds, "offline-demo", 14, ink, left)
				}
			}
			continue
		}
		// 每个原生按钮、读数都采用自己的 DIB，按实际像素位置合成。
		c.finishGraphics()
		child := a.newCanvas(a.controlBounds(id))
		if child == nil {
			t.Fatal("无法创建子控件位图")
		}
		child.drawControl(id, false, false)
		child.finishGraphics()
		bitBlt.Call(c.dc, uintptr(child.originX), uintptr(child.originY), uintptr(child.width), uintptr(child.height), child.dc, 0, 0, 0x00cc0020)
		child.close()
	}
	img := previewImage(c)
	for _, id := range []int{idHome, idFloat, idQuery, idSync, idStats, idSpeed, idCache, idTrend, idBreakdown, idQuota, idBankedStatus, idBankedRedeem, idRemember, idPriceRow, idSessionRow, idSessionExpand, idSessionBack} {
		if !a.shown(id) {
			continue
		}
		x, y := c.x(controls[id].bounds.x), c.y(controls[id].bounds.y)
		px := img.RGBAAt(x, y)
		if px.R < 210 || px.G < 210 || px.B < 210 {
			t.Fatalf("%s %d DPI 控件 %d 顶角出现暗边 %v", name, a.dpi, id, px)
		}
	}
	a.savePreview(t, dir, name, img)
}

func previewImage(c *canvas) *image.RGBA {
	c.finishGraphics()
	gdi32.NewProc("GdiFlush").Call()
	raw := unsafe.Slice((*byte)(c.pixels), c.width*c.height*4)
	img := image.NewRGBA(image.Rect(0, 0, c.width, c.height))
	for i := 0; i < len(raw); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = raw[i+2], raw[i+1], raw[i], 255
	}
	return img
}

func (a *desktop) savePreview(t *testing.T, dir, name string, img image.Image) {
	t.Helper()
	savePreviewFile(t, filepath.Join(dir, fmt.Sprintf("%s-%d.png", name, a.dpi)), img)
}

func savePreviewFile(t *testing.T, path string, img image.Image) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err = png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func (a *desktop) previewClose(t *testing.T, dir string) {
	t.Helper()
	c := a.newCanvas(rect{0, 0, dialogWidth, closeHeight})
	if c == nil {
		t.Fatal("无法生成退出弹窗预览")
	}
	defer c.close()
	c.drawCloseBackground()
	for i := range closeButtons {
		c.drawCloseButton(i, false, i == 0)
	}
	c.drawCloseRemember(false, false)
	a.savePreview(t, dir, "close", previewImage(c))
	c.drawCloseRemember(true, false)
	a.savePreview(t, dir, "close-remember", previewImage(c))
}
