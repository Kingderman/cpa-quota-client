package main

import (
	"runtime"
	"testing"
)

// 子窗口的原点会影响 DPI 取整，特别是同一排卡片的左右边缘。
func TestFrameAndDividerPixels(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, ok := startGraphics()
	if !ok {
		t.Fatal("无法初始化 GDI+")
	}
	defer stopGraphics.Call(token)
	for _, dpi := range []int{96, 120, 144, 168, 192} {
		a := newDesktop(dpi)
		for _, id := range []int{idStats, idSpeed, idCache, idFloat, idCloseTray} {
			b := controls[id].bounds
			c := a.newCanvas(b)
			if c == nil {
				t.Fatal("无法创建离屏位图")
			}
			c.box(b, 0, backdrop)
			c.frame(b, controlRadius, border, white)
			c.box(rect{b.x + 12, b.y + 11, b.w - 24, 1}, 0, pale)
			img := previewImage(c)
			c.close()
			check := func(x, y int, want color) {
				t.Helper()
				p := img.RGBAAt(x, y)
				if got := color(p.R)<<16 | color(p.G)<<8 | color(p.B); got != want {
					t.Fatalf("%d DPI 控件 %d 像素 (%d,%d) 为 %06x，期望 %06x", dpi, id, x, y, got, want)
				}
			}
			w, h := img.Rect.Dx(), img.Rect.Dy()
			for i, want := range []color{border, white} {
				check(i, h/2, want)
				check(w-1-i, h/2, want)
				check(w/2, i, want)
				check(w/2, h-1-i, want)
			}
			y := a.px(b.y+11) - a.px(b.y)
			check(w/2, y-1, white)
			check(w/2, y, pale)
			check(w/2, y+1, white)
		}
		a.freeFonts()
	}
}
