package main

import (
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
)

// 使用正式的逐行 DIB 绘制路径验证合并区域的分隔线和文字，
// 每档的可访问名称与原生点击区域必须仍包含相应的区间。
func TestPriceModelCellRendering(t *testing.T) {
	if os.Getenv("CPA_UI_PREVIEW_DIR") == "" {
		t.Skip("未启用原生界面预览")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, ok := startGraphics()
	if !ok {
		t.Fatal("GDI+ 初始化失败")
	}
	defer stopGraphics.Call(token)
	for _, dpi := range []int{96, 120, 144, 192} {
		a := newDesktop(dpi)
		a.page = prices
		a.catalog.updated = time.Date(2026, 12, 13, 10, 0, 0, 0, time.Local)
		c := a.newCanvas(a.controlBounds(idPriceRow))
		if c == nil {
			t.Fatal("DIB 创建失败")
		}
		for i, s := range priceHead {
			if c.widthOf(s, -13, false) > priceCells[i].w {
				t.Errorf("%d DPI：标题 %q 超出列宽", dpi, s)
			}
		}
		// 64 位微单位换算后最多 20 位整数，或 19 位整数加两位小数。
		if c.widthOf("x9223372036854775807.99", -10, true) > priceCells[2].w-4 ||
			c.widthOf("9.9980001 折", -14, false)+24 > priceCells[1].w {
			t.Errorf("%d DPI：极端倍率或折扣超出列宽", dpi)
		}
		c.close()
		for n := 1; n <= priceRows; n++ {
			p := quotaclient.Price{Model: "Test-Model", Currency: "USD", ContextMode: "whole", InputMicro: 1000000, MaxContextTokens: int64(n * 100)}
			if n > 1 {
				p.MinContextTokens = int64((n-1)*100 + 1)
			}
			a.catalog.items = append(a.catalog.items, p)
			a.catalog.filter("")
			titles := 0
			for i := range n {
				id := idPriceRow + i
				row := a.catalog.visible[i]
				if !a.shown(id) || !a.enabled(id) || !strings.Contains(a.label(id), p.Model) || !strings.Contains(a.label(id), contextRange(row)) {
					t.Fatalf("第 %d 行的原生按钮或报价有误", i)
				}
				c := a.newCanvas(a.controlBounds(id))
				if c == nil {
					t.Fatal("DIB 创建失败")
				}
				c.drawControl(id, false, false)
				img := previewImage(c)
				c.close()
				if i > 0 && (img.RGBAAt(c.x(priceCells[0].x+19), 0).R != 255 || img.RGBAAt(c.x(258), 0).R != 255 ||
					img.RGBAAt(c.x(480), 0).R != 255 || img.RGBAAt(c.x(530), 0).R == 255) {
					t.Fatal("组内分隔线应避开合并的模型、折扣和费用倍率三列")
				}
				// 用实际文字像素验证中点，避免只检查列坐标而遗漏左对齐绘制。
				star, discount := a.controlBounds(idPriceStar), priceCells[1]
				mid := (c.x(star.x+star.w/2) + c.x(discount.x+discount.w/2)) / 2
				left, right := img.Rect.Dx(), -1
				for y := 0; y < img.Rect.Dy(); y++ {
					for x := 0; x < c.x(discount.x); x++ {
						if px := img.RGBAAt(x, y); px.G < 80 && px.B < 80 {
							left, right = min(left, x), max(right, x)
						}
					}
				}
				if right >= left {
					titles++
					if offset := (left+right+1)/2 - mid; offset < -2 || offset > 2 {
						t.Fatalf("%d DPI，%d 档：模型名与星标、折扣的中点相差 %d 像素", dpi, n, offset)
					}
				}
			}
			if titles != 1 {
				t.Fatalf("%d DPI，%d 档时模型名出现 %d 次", dpi, n, titles)
			}
		}
		a.freeFonts()
	}
}
