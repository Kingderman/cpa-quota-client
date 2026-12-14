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
				if i > 0 && (img.RGBAAt(c.x(65), 0).R != 255 || img.RGBAAt(c.x(295), 0).R != 255 || img.RGBAAt(c.x(490), 0).R == 255) {
					t.Fatal("组内分隔线应避开模型和折扣两列")
				}
				hasTitle := false
				for y := 0; y < img.Rect.Dy() && !hasTitle; y++ {
					for x := c.x(46); x < c.x(185); x++ {
						if px := img.RGBAAt(x, y); px.G < 80 && px.B < 80 {
							hasTitle = true
							break
						}
					}
				}
				if hasTitle {
					titles++
				}
			}
			if titles != 1 {
				t.Fatalf("%d DPI，%d 档时模型名出现 %d 次", dpi, n, titles)
			}
		}
		a.freeFonts()
	}
}
