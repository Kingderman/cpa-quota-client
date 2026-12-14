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
		a.catalog = newCatalog([]quotaclient.Price{{Model: "standard", Currency: "USD", InputMicro: 1000000}}, time.Date(2026, 12, 13, 10, 0, 0, 0, time.Local))
		c := a.newCanvas(a.controlBounds(idPriceRow))
		if c == nil {
			t.Fatal("DIB 创建失败")
		}
		for i, s := range priceHead {
			if c.widthOf(s, -13, false) > priceCells[i].w {
				t.Errorf("%d DPI：标题 %q 超出列宽", dpi, s)
			}
		}
		checkExtremeTierLabels(t, c.widthOf)
		if c.widthOf("每百万 Token", 11, false) > priceCells[4].w || c.widthOf("9.9980001 折", -14, false)+24 > priceCells[1].w {
			t.Errorf("%d DPI：单位或折扣超出列宽", dpi)
		}
		c.close()
		for n := 1; n <= priceRows; n++ {
			p := quotaclient.Price{Model: "Test-Model", Currency: "USD", ContextMode: "whole", InputMicro: 1000000, OutputMicro: 2000000, MaxContextTokens: int64(n * 100)}
			if n > 1 {
				p.MinContextTokens = int64((n-1)*100 + 1)
			}
			a.catalog.items = append(a.catalog.items, p)
			a.catalog.filter("")
			titles := 0
			for i := range n {
				id := idPriceRow + i
				row := a.catalog.visible[i]
				if !a.shown(id) || !a.enabled(id) || !strings.Contains(a.label(id), p.Model) || !strings.Contains(a.label(id), contextRange(row)) ||
					!strings.Contains(a.label(id), "费用倍率 x1（按本档折后输入价），输出价格 2.00 USD / 百万 Token") {
					t.Fatalf("第 %d 行的原生按钮或报价有误", i)
				}
				c := a.newCanvas(a.controlBounds(id))
				if c == nil {
					t.Fatal("DIB 创建失败")
				}
				c.drawControl(id, false, false)
				img := previewImage(c)
				c.close()
				if i > 0 && (img.RGBAAt(c.x(priceCells[0].x+19), 0).R != 255 || img.RGBAAt(c.x(258), 0).R != 255) {
					t.Fatal("组内分隔线应避开合并的模型和折扣")
				}
				for col := 2; col <= 4; col++ {
					cell := priceCells[col]
					if i > 0 && img.RGBAAt(c.x(cell.x+cell.w/2), 0).R == 255 {
						t.Fatalf("同价档位也应分隔 %s", priceHead[col])
					}
					painted := false
					for y := c.px(7); y < c.px(39) && !painted; y++ {
						for x := c.x(cell.x); x < c.x(cell.x+cell.w); x++ {
							if img.RGBAAt(x, y).G < 130 {
								painted = true
								break
							}
						}
					}
					if !painted {
						t.Fatalf("%d DPI：第 %d 档未独立绘制 %s", dpi, i, priceHead[col])
					}
				}
				// 用实际文字像素验证中点，避免只检查列坐标而遗漏左对齐绘制。
				mid := c.x(181) // 星标单独平移，模型列仍在原来的位置。
				left, right := img.Rect.Dx(), -1
				for y := 0; y < img.Rect.Dy(); y++ {
					for x := 0; x < c.x(priceCells[1].x); x++ {
						if px := img.RGBAAt(x, y); px.G < 80 && px.B < 80 {
							left, right = min(left, x), max(right, x)
						}
					}
				}
				if right >= left {
					titles++
					if offset := (left+right+1)/2 - mid; offset < -2 || offset > 2 {
						t.Fatalf("%d DPI，%d 档：模型名与原列中心相差 %d 像素", dpi, n, offset)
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
