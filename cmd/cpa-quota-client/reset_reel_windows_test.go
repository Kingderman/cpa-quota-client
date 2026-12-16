package main

import (
	"bytes"
	"runtime"
	"strings"
	"testing"
	"time"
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

func TestResetReelContinuous(t *testing.T) {
	r := resetReel{from: "$4.20", to: "$50.00"}
	if !r.prepare() {
		t.Fatal("无法准备字轮")
	}
	lastStop := 0.
	for i, w := range r.wheels {
		want := r.frames[reelStops][i]
		if want == '.' {
			continue
		}
		if w.stop <= lastStop {
			t.Fatal("各列应错开停稳")
		}
		lastStop = w.stop
		prev, speed, _ := w.at(0)
		if prev != w.start || speed != 0 {
			t.Fatal("起转前应静止在原位")
		}
		cruise := 0
		for frame := 1; frame <= 240; frame++ {
			pos, v, _ := w.at(float64(frame) / 200)
			if pos < prev || pos-prev >= .5 {
				t.Fatalf("第 %d 列第 %d 帧发生倒转或跳格", i, frame)
			}
			if v > .65 && v == speed {
				cruise++
			}
			prev, speed = pos, v
		}
		if cruise < 20 || prev-w.start < 20 || speed != 0 || byte('0'+int(prev)%10) != want {
			t.Fatalf("第 %d 列未连续转动两周并停在目标值", i)
		}
	}
	pct := resetReel{from: "8.4%", to: "100.0%"}
	if !pct.prepare() {
		t.Fatal("无法准备百分比")
	}
	for i := 0; i <= 240; i++ {
		run := float64(i) / 200
		hundred, _, _ := pct.wheels[0].at(run)
		if hundred < .5 {
			continue
		}
		for _, col := range []int{1, 2, 4} {
			pos, _, _ := pct.wheels[col].at(run)
			if int(pos+.5)%10 != 0 {
				t.Fatal("满额的百位不应提前显示")
			}
		}
	}
}

func TestResetRefillTiming(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, ok := startGraphics()
	if !ok {
		t.Fatal("无法初始化图形组件")
	}
	defer stopGraphics.Call(token)
	a := metricPreviewDesktop(120)
	defer a.freeFonts()
	setAccount(a, 420)
	before := a.reading
	setAccount(a, 3680)
	m := a.newResetCelebration(before)
	if m == nil {
		t.Fatal("未创建完整动效")
	}
	defer m.close()
	m.start = time.Unix(0, 0)
	at := func(ms int) trackState {
		return m.reset.state(m.at(m.start.Add(time.Duration(ms) * time.Millisecond)))
	}
	if m.duration != 5200*time.Millisecond || at(1600).pct != 8.4 || at(1800).pct <= 8.4 || at(3400).pct >= 73.6 {
		t.Fatal("蓄力或冲刺节奏发生变化")
	}
	last := 1.
	for ms := 3420; ms <= 5200; ms += 10 {
		s := at(ms)
		if s.pct != 73.6 || s.light > last || s.light < 0 {
			t.Fatalf("回光越过服务端终点或反向移动 %d ms", ms)
		}
		last = s.light
	}
	if at(3420).light != 1 || at(4100).light <= 0 || at(4100).light >= 1 || last != 0 {
		t.Fatal("辉光没有从新余额扫回左端")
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
