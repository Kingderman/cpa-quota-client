package main

import (
	"bytes"
	"runtime"
	"strings"
	"testing"
)

func TestResetReelValues(t *testing.T) {
	for _, tc := range []struct{ start, end, want string }{
		{"$9.99", "$10.00", "10.00"},
		{"99.9%", "100.0%", "100.0"},
		{"$0.000001", "$50.00", "50.00"},
		{"$0.00", "$9223372036854.775807", "9223372036854.775807"},
		{"$4.20", "$36.80", "36.80"},
	} {
		r := resetReel{from: tc.start, to: tc.end}
		if !r.prepare() || r.frames[reelStops] != tc.want {
			t.Fatalf("末帧精度错误 %s", tc.end)
		}
		for i := 1; i <= reelStops; i++ {
			prev, now := r.frames[i-1], r.frames[i]
			if len(prev) > len(now) || len(prev) == len(now) && prev > now || r.times[i] <= r.times[i-1] {
				t.Fatalf("字轮倒退 %s 到 %s", prev, now)
			}
		}
	}
	for _, old := range []string{"", "$50.00", "$51.00", "$-1.00", "$1.0000001"} {
		if (&resetReel{from: old, to: "$50.00"}).prepare() {
			t.Fatalf("不可比较或未增加时不能滚动 %s", old)
		}
	}
}

func TestResetReelComposite(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, ok := startGraphics()
	if !ok {
		t.Fatal("无法初始化图形组件")
	}
	defer stopGraphics.Call(token)
	for _, dpi := range []int{96, 120, 144, 168, 192} {
		a := metricPreviewDesktop(dpi)
		defer a.freeFonts()
		for _, onlyPercent := range []bool{false, true} {
			setAccount(a, 420)
			if onlyPercent {
				a.reading.amountRows = nil
			}
			before := a.reading
			b := a.controlBounds(idQuota)
			c := a.newCanvas(b)
			if c == nil {
				t.Fatal("额度画布初始化失败")
			}
			defer c.close()
			draw := func() []byte {
				c.drawControl(idQuota, false, false)
				img := previewImage(c)
				return img.Pix[:img.Stride*a.px(69)]
			}
			old := draw()
			setAccount(a, 5000)
			if onlyPercent {
				a.reading.amountRows = nil
			}
			final := draw()
			m := a.newResetCelebration(before)
			if m == nil || m.reset.percent == nil || (m.reset.amount == nil) != onlyPercent {
				t.Fatal("字轮没有匹配可用读数")
			}
			a.motion = m
			if !bytes.Equal(draw(), old) {
				t.Fatalf("首帧应保留原读数 %d DPI", dpi)
			}
			if !m.render(.48) {
				t.Fatal("无法滚动")
			}
			mid := draw()
			if bytes.Equal(mid, old) || bytes.Equal(mid, final) {
				t.Fatal("数字没有跟随进度切换")
			}
			if !onlyPercent && !strings.Contains(a.label(idQuota), "$50.00") {
				t.Fatal("视觉中间帧写入了可访问名称")
			}
			if !m.render(1) || !bytes.Equal(draw(), final) {
				t.Fatalf("末帧没有恢复真实读数 %d DPI", dpi)
			}
			a.motion = nil
			m.close()
		}
	}
}
