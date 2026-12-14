package main

import (
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
)

func TestDiscountPresentation(t *testing.T) {
	p := quotaclient.Price{Model: "example-pro", Currency: "USD", InputMicro: 720000, InputMilli: 1500,
		OutputMicro: 720001, CacheReadMicro: 1, Discount: &quotaclient.PriceDiscount{GlobalBPS: 8000, ModelBPS: 9000}}
	a := newDesktop(96)
	a.page = prices
	q := p
	q.Currency, q.Discount = "CNY", nil
	a.catalog.items = []quotaclient.Price{p, p, q}
	a.catalog.filter("")
	for i, want := range [][2]int{{0, 1}, {0, 1}, {2, 2}} {
		first, last := a.catalog.labelSpan(i, a.catalog.modelSpan(i), discountText)
		if [2]int{first, last} != want {
			t.Fatalf("相同折扣的合并范围有误：第 %d 行为 %d–%d", i, first, last)
		}
	}
	if s := a.label(idPriceRow); !strings.Contains(s, "7.2 折") || strings.Contains(s, "1.08") || strings.Contains(s, "0.72") {
		t.Fatalf("一级列表应提供对应的折扣，不列出金额：%s", s)
	}
	a.catalog.detail = 1
	a.priceMotion = &priceMotion{}
	if s := a.label(idPriceInfo); !strings.Contains(s, "本档原价约 1.50，现价 1.08") || !strings.Contains(s, "本档原价 1.000001，现价 0.720001") {
		t.Fatalf("划线期间仍应能读到原价和完整现价：%s", s)
	}
	items := priceItems(p, true)
	if items[0].original != "≈10.50" || items[0].unit != "7.56" || items[1].original != "7.000007" || items[1].unit != "5.040007" {
		t.Fatalf("原价与现价必须应用相同的档位倍率及汇率：%+v", items)
	}
	if items[2].original != "" || items[3].original != "" || items[3].unit != "0.00" {
		t.Fatal("零价、未实际降价的项目不能绘制虚假原价或省略现价")
	}
}

func TestCatalogMergesDiscountAndRatioIndependently(t *testing.T) {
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
		_, discountEnd := c.labelSpan(0, g, discountText)
		_, ratioEnd := c.labelSpan(0, g, c.ratioText)
		if (ratioEnd == 1) != sameRatio || (discountEnd == 1) == sameRatio {
			t.Fatal("同一模型不同币种的折扣和费用倍率应分别按相同值合并")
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
			InputMicro: 720000, OutputMicro: 1800000, CacheReadMicro: 90000, CacheCreationMicro: 0, Discount: &quotaclient.PriceDiscount{GlobalBPS: 8000, ModelBPS: 9000}}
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
		a.freeFonts()
	}
}
