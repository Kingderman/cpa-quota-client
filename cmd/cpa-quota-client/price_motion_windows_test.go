package main

import (
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
)

const exactCatalogJSON = `{"items":[
{"model":"model-01","currency":"USD","input_micro":10000,"output_micro":50000,"cache_read_micro":1000,"cache_creation_micro":12500,
 "discount":{"global_bps":10000,"model_bps":1000},"original":{"input_micro":100000,"output_micro":500000,"cache_read_micro":10000,"cache_creation_micro":125000}},
{"model":"legacy","currency":"USD","input_micro":10000,"output_micro":50000,"cache_read_micro":1000,"cache_creation_micro":12500,
 "discount":{"global_bps":10000,"model_bps":1000}}
]}`

func exerciseExactPriceDetails(t *testing.T) {
	t.Helper()
	click := func(id int) { sendMessage.Call(app.handles[id], 0xf5, 0, 0) }
	check := func(want ...string) {
		t.Helper()
		s := readText(app.handles[idPriceInfo], 1024)
		for _, v := range want {
			if !strings.Contains(s, v) || strings.Contains(s, "≈") || strings.Contains(s, "原价约") {
				t.Fatalf("原生价格详情缺少精确值 %q: %s", v, s)
			}
		}
	}
	click(idPriceRow)
	check("USD", "本档原价 0.10，现价 0.01", "本档原价 0.50，现价 0.05", "本档原价 0.01，现价 0.001", "本档原价 0.125，现价 0.0125")
	click(idPriceCurrency)
	check("固定汇率 ×7", "本档原价 0.70，现价 0.07", "本档原价 3.50，现价 0.35", "本档原价 0.07，现价 0.007", "本档原价 0.875，现价 0.0875")
	click(idPriceCurrency)
	click(idPriceBack)
	setText(app.handles[idFilter], "legacy")
	click(idPriceRow)
	check("本档单价 0.01", "本档单价 0.05", "本档单价 0.001", "本档单价 0.0125")
	if strings.Contains(readText(app.handles[idPriceInfo], 1024), "本档原价") {
		t.Fatal("旧服务器仅返回折扣时不能反推原价或沿用上次报价")
	}
	click(idPriceBack)
	setText(app.handles[idFilter], "")
}

func exactSamplePrice() quotaclient.Price {
	return quotaclient.Price{
		Model: "example-mini", Currency: "USD", InputMicro: 10000, OutputMicro: 50000, CacheReadMicro: 1000, CacheCreationMicro: 12500,
		Discount: &quotaclient.PriceDiscount{GlobalBPS: 10000, ModelBPS: 1000},
		Original: &quotaclient.OriginalPrice{InputMicro: 100000, OutputMicro: 500000, CacheReadMicro: 10000, CacheCreationMicro: 125000},
	}
}

func TestExactPricePresentation(t *testing.T) {
	p := exactSamplePrice()
	p.Discount = nil // 两种扩展独立，原价不依赖折扣字段。
	for _, free := range []bool{false, true} {
		if free {
			p.InputMicro, p.OutputMicro, p.CacheReadMicro, p.CacheCreationMicro = 0, 0, 0, 0
			p.Discount = &quotaclient.PriceDiscount{GlobalBPS: 10000, ModelBPS: 0}
		}
		items := priceItems(p, false)
		if _, title := priceColumnTitles(items); title != "本档原价 / 现价" {
			t.Fatal(title)
		}
		for i, want := range []string{"0.10", "0.50", "0.01", "0.125"} {
			if items[i].original != want || (free && items[i].unit != "0.00") {
				t.Fatalf("各类别原价应分开读取（全免 %v）：%+v", free, items)
			}
		}
	}
	p = exactSamplePrice()
	for _, orig := range []*quotaclient.OriginalPrice{nil, {InputMicro: p.InputMicro, OutputMicro: p.OutputMicro, CacheReadMicro: p.CacheReadMicro, CacheCreationMicro: p.CacheCreationMicro}} {
		p.Original = orig
		items := priceItems(p, false)
		if _, title := priceColumnTitles(items); title != "本档现价" {
			t.Fatal(title)
		}
		for i, want := range []string{"0.01", "0.05", "0.001", "0.0125"} {
			if items[i].original != "" || items[i].unit != want {
				t.Fatalf("原价缺失或相等时只能展示现价：%+v", items)
			}
		}
	}
}

func TestDiscountPresentation(t *testing.T) {
	p := quotaclient.Price{Model: "example-pro", Currency: "USD", InputMicro: 720000, InputMilli: 1500,
		OutputMicro: 720001, CacheReadMicro: 1, Discount: &quotaclient.PriceDiscount{GlobalBPS: 8000, ModelBPS: 9000},
		Original: &quotaclient.OriginalPrice{InputMicro: 1000000, OutputMicro: 1000001, CacheReadMicro: 1}}
	a := newDesktop(96)
	a.page = prices
	q := p
	q.Currency, q.Discount = "CNY", nil
	a.catalog.items = []quotaclient.Price{p, p, q}
	a.catalog.filter("")
	for i, want := range [][2]int{{0, 1}, {0, 1}, {2, 2}} {
		first, last := a.catalog.discountSpan(i, a.catalog.modelSpan(i))
		if [2]int{first, last} != want {
			t.Fatalf("相同折扣的合并范围有误：第 %d 行为 %d–%d", i, first, last)
		}
	}
	if s := a.label(idPriceRow); !strings.Contains(s, "7.2 折") || !strings.Contains(s, "输出价格 0.720001 USD / 百万 Token") ||
		strings.Contains(s, "1.08") || strings.Contains(s, "1.000001") {
		t.Fatalf("一级列表应提供对应的折扣和本档输出价，不显示输入价或划线原价：%s", s)
	}
	a.catalog.detail = 1
	a.priceMotion = &priceMotion{}
	if s := a.label(idPriceInfo); !strings.Contains(s, "本档原价 1.50，现价 1.08") || !strings.Contains(s, "本档原价 1.000001，现价 0.720001") {
		t.Fatalf("划线期间仍应能读到原价和完整现价：%s", s)
	}
	items := priceItems(p, true)
	if items[0].original != "10.50" || items[0].unit != "7.56" || items[1].original != "7.000007" || items[1].unit != "5.040007" {
		t.Fatalf("原价与现价必须应用相同的档位倍率及汇率：%+v", items)
	}
	if items[2].original != "" || items[3].original != "" || items[3].unit != "0.00" {
		t.Fatal("零价、未实际降价的项目不能绘制虚假原价或省略现价")
	}
}

func TestCatalogMergesOnlyMatchingDiscounts(t *testing.T) {
	p := quotaclient.Price{Model: "same", Currency: "USD", InputMicro: 1_000_000}
	q := quotaclient.Price{Model: "same", Currency: "CNY", InputMicro: 14_000_000}
	for _, sameRatio := range []bool{true, false} {
		if sameRatio {
			q.InputMicro = 7_000_000
			q.Discount = &quotaclient.PriceDiscount{GlobalBPS: 8000, ModelBPS: 10000}
		} else {
			q.InputMicro, q.Discount = 14_000_000, nil
		}
		c := newCatalog([]quotaclient.Price{p, q, {Model: "standard", Currency: "USD", InputMicro: 1_000_000}}, time.Now())
		c.filter("")
		g := c.modelSpan(0)
		_, discountEnd := c.discountSpan(0, g)
		if (c.ratioText(p) == c.ratioText(q)) != sameRatio || (discountEnd == 1) == sameRatio {
			t.Fatal("同一模型不同币种是否合并折扣不能由费用倍率决定")
		}
	}
}

func TestPriceMotionSequence(t *testing.T) {
	var m *priceMotion
	if line, current := m.frame(); line != 1 || current != 1 {
		t.Fatal("禁用动画时应直接显示划线和现价")
	}
	for _, tc := range []struct {
		elapsed       time.Duration
		line, current float64
	}{
		{0, 0, 0},
		{priceHold + priceSweep/2, .5, 0},
		{priceHold + priceSweep, 1, 0},
		{priceHold + priceSweep + priceFade/2, 1, .5},
		{priceDuration, 1, 1},
	} {
		m = &priceMotion{elapsed: tc.elapsed}
		if line, current := m.frame(); line != tc.line || current != tc.current {
			t.Fatalf("%v 划线/现价进度 = %v/%v", tc.elapsed, line, current)
		}
	}
}

// 只在显式启用预览时运行；通过正式的原生 DIB 绘制各阶段，并在首行检查像素。
func TestDiscountPreviews(t *testing.T) {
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
	for _, dpi := range []int{96, 120, 144, 192} {
		a := newDesktop(dpi)
		a.page = prices
		updated := time.Date(2026, 12, 14, 12, 0, 0, 0, time.Local)
		p := quotaclient.Price{Model: "example-pro", Currency: "USD", ContextMode: "progressive", MaxContextTokens: 200000,
			InputMicro: 720000, OutputMicro: 1800000, CacheReadMicro: 90000, CacheCreationMicro: 0, Discount: &quotaclient.PriceDiscount{GlobalBPS: 8000, ModelBPS: 9000},
			Original: &quotaclient.OriginalPrice{InputMicro: 1000000, OutputMicro: 2500000, CacheReadMicro: 125000}}
		q := p
		q.MinContextTokens, q.MaxContextTokens, q.InputMilli, q.OutputMilli, q.CacheReadMilli = 200001, 0, 1500, 1250, 1500
		a.catalog = newCatalog([]quotaclient.Price{p, q,
			{Model: "example-mini", Currency: "USD", InputMicro: 360000, Discount: &quotaclient.PriceDiscount{GlobalBPS: 8000, ModelBPS: 10000}},
			{Model: "example-max", Currency: "CNY", InputMicro: 18000000, Discount: &quotaclient.PriceDiscount{GlobalBPS: 10000, ModelBPS: 10000}},
			{Model: "example-free", Currency: "USD", Discount: &quotaclient.PriceDiscount{GlobalBPS: 10000, ModelBPS: 0}},
			{Model: "example-legacy", Currency: "CNY", InputMicro: 11000000},
			{Model: "standard", Currency: "USD", InputMicro: 720000},
		}, updated)
		a.catalog.filter("")
		a.preview(t, dir, "discount-list")
		a.catalog.detail = 2
		previous := 0
		for _, frame := range []struct {
			name   string
			motion *priceMotion
		}{
			{"original", &priceMotion{}},
			{"strike", &priceMotion{elapsed: priceHold + priceSweep/2}},
			{"current", nil},
		} {
			a.priceMotion = frame.motion
			a.preview(t, dir, "discount-"+frame.name)
			c := a.newCanvas(a.controlBounds(idPriceInfo))
			if c == nil {
				t.Fatal("无法创建 DIB")
			}
			c.drawControl(idPriceInfo, false, false)
			img := previewImage(c)
			c.close()
			run, longest := 0, 0
			for x := c.x(428); x < c.x(791); x++ {
				pixel := img.RGBAAt(x, c.y(304))
				if pixel.R == 0x70 && pixel.G == 0x70 && pixel.B == 0x70 {
					run++
					longest = max(longest, run)
				} else {
					run = 0
				}
			}
			if frame.name != "original" && longest <= previous {
				t.Fatalf("%d DPI：原价上的灰色划线未随时间延长，%d → %d", dpi, previous, longest)
			}
			previous = longest
		}
		a.showRMB = true
		a.preview(t, dir, "discount-rmb")
		a.showRMB = false
		a.catalog = newCatalog([]quotaclient.Price{exactSamplePrice()}, updated)
		a.catalog.filter("")
		a.catalog.detail = 1
		a.preview(t, dir, "exact-original")
		a.freeFonts()
	}
}
