package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
)

// 与原生分档用例共享隐藏窗口、回环报价和请求计数，不启动真实客户端。
func exerciseCatalogControls(t *testing.T) {
	t.Helper()
	if app.catalogPrefsPath != "" {
		t.Fatal("测试窗口不应自动绑定用户设置")
	}
	path := filepath.Join(t.TempDir(), "catalog-preferences.json")
	app.restoreCatalogPreferences(path)
	click := func(id int) { sendMessage.Call(app.handles[id], 0xf5, 0, 0) } // BM_CLICK
	label := func(id int) string { return readText(app.handles[id], 512) }
	checkStar := func(row int, model string, favorite bool) {
		t.Helper()
		id := idPriceStar + row
		if !app.shown(id) || !strings.Contains(label(id), model) || strings.Contains(label(id), "取消收藏") != favorite || app.catalog.detail != 0 {
			t.Fatalf("星标状态或详情页有误：%d %q", row, label(id))
		}
	}
	checkStar(1, "example-large", false)
	if app.shown(idPriceStar+2) || label(idPriceStar+2) != "" {
		t.Fatal("同一模型在当前页只应出现一颗星")
	}
	click(idNext)
	checkStar(0, "example-max", false)
	click(idPriceStar)
	if app.catalog.index != 0 || app.catalog.visible[0].Model != "example-max" {
		t.Fatal("末页星标未置顶整个模型")
	}
	checkStar(0, "example-max", true)
	click(idOrderPriceAsc)
	checkStar(0, "example-max", true)
	checkStar(3, "example-mini", false)
	click(idOrderPriceDesc)
	checkStar(3, "example-large", false)
	if !strings.Contains(label(idOrderPriceDesc), "输入价降序，已选中") {
		t.Fatal("当前排序不可读")
	}
	restored := newDesktop(96)
	restored.restoreCatalogPreferences(path)
	if !restored.catalogPrefs.isFavorite("example-max") || restored.catalogPrefs.Sort != orderPriceDesc {
		t.Fatal("重新打开时应保留收藏及排序")
	}
	if !app.intercept(winMsg{Window: app.handles[idPriceStar], Message: wmKeyDown, WParam: 13}) {
		t.Fatal("未响应星标回车键")
	}
	checkStar(0, "example-large", false)
	checkStar(3, "example-max", false)
	setText(app.handles[idFilter], "MINI")
	click(idPriceStar)
	click(idOrderNewest)
	checkStar(0, "example-mini", true)
	if len(app.catalog.visible) != 1 || label(idFilter) != "MINI" {
		t.Fatal("排序或收藏丢失过滤条件")
	}
	click(idPriceRow)
	if !app.shown(idPriceInfo) || app.shown(idPriceStar) || app.shown(idOrderNewest) || label(idPriceStar) != "" {
		t.Fatal("星标或排序控件遮挡了详情页")
	}
	click(idPriceBack)
	setText(app.handles[idFilter], "")
	click(idPriceStar)
	checkStar(0, "example-mini", false)
}

func TestCatalogStarPreview(t *testing.T) {
	dir := os.Getenv("CPA_UI_PREVIEW_DIR")
	if dir == "" {
		t.Skip("未启用原生界面预览")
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
	// 合成样例：收藏的旧版双档模型置顶，其他同代模型按系列排序。
	rows := []quotaclient.Price{{Model: "standard", Currency: "USD", InputMicro: 1_000_000}}
	for i, name := range []string{"gpt-6.3-terra", "gpt-6.2-astra", "gpt-6.3-luna", "gpt-6.3-sol", "gpt-6.3-astra", "gpt-6.1-astra"} {
		p := quotaclient.Price{Model: name, Currency: "USD", InputMicro: []int64{500_000, 1_200_000, 250_000, 800_000, 2_000_000, 1_000_000}[i],
			Discount: &quotaclient.PriceDiscount{GlobalBPS: 10000, ModelBPS: []int64{5000, 8000, 5000, 8000, 10000, 8000}[i]}}
		p.OutputMicro = p.InputMicro * 5
		if name == "gpt-6.2-astra" {
			p.ContextMode, p.MaxContextTokens = "progressive", 200000
			rows = append(rows, p)
			p.MinContextTokens, p.MaxContextTokens, p.InputMilli, p.OutputMilli = 200001, 0, 1500, 1250
		}
		rows = append(rows, p)
	}
	for _, dpi := range []int{96, 120, 144, 192} {
		a := newDesktop(dpi)
		a.page = prices
		a.catalogPrefs.toggleFavorite("gpt-6.2-astra")
		a.catalog = newCatalog(rows, time.Date(2026, 12, 14, 12, 0, 0, 0, time.Local))
		a.catalog.filterOrdered("", a.catalogPrefs)
		a.preview(t, dir, "catalog-stars")
		a.showRMB = true
		a.preview(t, dir, "catalog-stars-rmb")
		a.showRMB = false
		for i := range priceRows {
			id := idPriceStar + i
			g := a.catalog.modelSpan(i)
			if a.shown(id) != (g.first == i) {
				t.Fatalf("%d DPI：可见星标数有误", dpi)
			}
			if !a.shown(id) {
				continue
			}
			b := a.controlBounds(id)
			if b.x+b.w/2 != 71 || b.w != 36 || b.h != 38 {
				t.Fatalf("%d DPI：星标未对齐页脚首个数字或点击范围改变：%+v", dpi, b)
			}
			first, last := a.controlBounds(idPriceRow+g.first), a.controlBounds(idPriceRow+g.last)
			if b.x+b.w > first.x || b.y < first.y || b.y+b.h > last.y+last.h || 2*b.y+b.h != first.y+last.y+last.h {
				t.Fatalf("%d DPI：星标未居中或与详情点击区重叠", dpi)
			}
			c := a.newCanvas(b)
			if c == nil {
				t.Fatal("无法创建星标 DIB")
			}
			c.drawControl(id, false, false)
			img := previewImage(c)
			px := img.RGBAAt(img.Rect.Dx()/2, img.Rect.Dy()/2)
			c.close()
			if (px.B < 100) != (i == 0) {
				t.Fatalf("%d DPI：星标填充错误，行 %d %v", dpi, i, px)
			}
		}
		a.freeFonts()
	}
}
