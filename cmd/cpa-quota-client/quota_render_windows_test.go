package main

import (
	"image"
	"runtime"
	"testing"

	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
)

func TestQuotaSwitchOnlyChangesValuePixels(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, ok := startGraphics()
	if !ok {
		t.Fatal("无法初始化 GDI+")
	}
	defer stopGraphics.Call(token)
	limits := []quotaclient.Limit{
		{Period: "daily", RemainingPercent: "100.0", RemainingUSD: "20.00"},
		{Period: "weekly", RemainingPercent: "99.9", RemainingUSD: "9223372036854.775806"},
		{Period: "monthly", RemainingPercent: "0.0", RemainingUSD: "0.000001"},
		{Period: "total", RemainingPercent: "0.0", RemainingUSD: "0.00"},
	}
	for _, dpi := range []int{96, 120, 144, 192} {
		a := newDesktop(dpi)
		a.cfg = quotaclient.Settings{ServerURL: "https://cpa.example.com", APIKey: "synthetic"}
		for _, n := range []int{1, 3, 4} {
			a.reading = quotaResultReading(quotaclient.Result{QuotaVersion: 2, Limits: limits[:n]}, nil)
			a.reading.performance = newPerformanceReading(&quotaclient.Performance{
				OutputTokens: new(int64(1280)), GenerationMS: new(int64(12500)), TTFTMS: new(int64(680)),
			}, nil)
			render := func(amounts bool) (*image.RGBA, []image.Rectangle) {
				a.quotaAmounts = amounts
				c := a.newCanvas(controls[idQuota].bounds)
				if c == nil {
					t.Fatal("无法创建离屏额度位图")
				}
				defer c.close()
				c.drawControl(idQuota, false, false)
				boxes := make([]image.Rectangle, n)
				for i, row := range a.reading.amountRows {
					// In the one-row view, both the amount and percentage stay at the far right.
					box := rect{640, 383, 151, 56}
					if n > 1 {
						_, _, box = quotaRowBoxes(i, n, c.widthOf(row.Value, -17, true)+2)
					}
					boxes[i] = image.Rect(c.x(box.x), c.y(box.y), c.x(box.x+box.w), c.y(box.y+box.h))
				}
				return previewImage(c), boxes
			}
			pct, values := render(false)
			usd, _ := render(true)
			changed := make([]bool, n)
			for y := 0; y < pct.Bounds().Dy(); y++ {
				for x := 0; x < pct.Bounds().Dx(); x++ {
					if pct.RGBAAt(x, y) == usd.RGBAAt(x, y) {
						continue
					}
					inValue := false
					for i, box := range values {
						if image.Pt(x, y).In(box) {
							inValue, changed[i] = true, true
							break
						}
					}
					if !inValue {
						t.Fatalf("%d DPI / %d 档：切换改动了数值区域外的像素 (%d,%d)", dpi, n, x, y)
					}
				}
			}
			for i, ok := range changed {
				if !ok {
					t.Fatalf("%d DPI / %d 档：第 %d 档读数未改变", dpi, n, i+1)
				}
			}
		}
		a.freeFonts()
	}
}
