package main

import (
	"bytes"
	"fmt"
	"image"
	imgcolor "image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/Kingderman/cpa-quota-client/internal/codexstats"
	"golang.org/x/sys/windows"
)

func floatFixtures() []codexstats.Session {
	now := time.Date(2026, 12, 13, 12, 30, 0, 0, time.UTC)
	return []codexstats.Session{
		{Project: "Quota Studio", ID: "d81c2e4f", StartedAt: now, Snapshot: codexstats.Snapshot{
			TPS: 72.4, Input: 116870, Cached: 104448, ContextUsed: 117486, ContextWindow: 272000,
			HasTPS: true, HasContext: true, HasCache: true}},
		{Project: "桌面客户端", ID: "f28d79db", StartedAt: now.Add(time.Minute), Snapshot: codexstats.Snapshot{
			TPS: 36.6, Input: 616330, Cached: 616064, ContextUsed: 616496, ContextWindow: 828400,
			HasTPS: true, HasContext: true, HasCache: true}},
		{Project: "超长项目名称演示文本-12345", ID: "88888888", StartedAt: now.Add(2 * time.Minute), Snapshot: codexstats.Snapshot{
			TPS: codexstats.MaxTPS, Input: 12345, Cached: 12345, ContextUsed: 828400, ContextWindow: 828400,
			HasTPS: true, HasContext: true, HasCache: true}},
	}
}

func TestFloatTaskSelection(t *testing.T) {
	a := newDesktop(96)
	if v := a.floatReading(); v.speed.value != "—" || v.cache != "—" || v.context != "—" || v.status != "等待会话" {
		t.Fatalf("无任务时显示了旧指标：%+v", v)
	}
	tasks := floatFixtures()
	a.sessions = tasks
	if s := a.floatReading(); s.index != 0 || s.count != 3 || !strings.Contains(s.label(), "72.4 TPS") {
		t.Fatal(s)
	}
	a.nextFloatSession()
	v := a.floatReading()
	if v.index != 1 || v.speed.value != "36.6" || v.cache != ">99.9%" || v.context != "74.4%" || a.selectedID != "" {
		t.Fatal(v)
	}
	a.sessions = tasks[1:]
	if s := a.floatReading(); s.index != 0 || s.id != v.id {
		t.Fatal("别的任务退出不能切换选中的任务")
	}
	a.floatSelect(tasks[2])
	if s := a.floatReading(); s.speed.value != "100000" || s.cache != "100.0%" || s.context != "100.0%" {
		t.Fatal(s)
	}
	a.nextFloatSession()
	if s := a.floatReading(); s.id != tasks[1].ID {
		t.Fatal("最后一项应该循环至第一项")
	}
	a.sessions = tasks[2:]
	if s := a.floatReading(); s.id != tasks[2].ID {
		t.Fatal("已结束的任务仍在窗口内")
	}
	a.sessions = nil
	a.recent = &tasks[0]
	if s := a.floatReading(); s.status != "最近完成" || s.id != tasks[0].ID || s.count != 0 {
		t.Fatal(s)
	}
	a.recent = nil
	if s := a.floatReading(); s.id != "" || s.speed.value != "—" {
		t.Fatal("最近完成失效后应清除读数")
	}
}

func TestFloatBoundsAndHits(t *testing.T) {
	for _, tc := range []struct{ dpi, face, window int }{{96, 60, 70}, {120, 75, 88}, {144, 90, 105}, {192, 120, 140}} {
		a := newDesktop(tc.dpi)
		w, h := int32(a.px(floatWidth)), int32(a.px(floatHeight))
		if a.px(2*floatRadius) != tc.face || int(w) != tc.window || int(h) != tc.window {
			t.Fatalf("%d DPI 圆面和外框的尺寸不匹配", tc.dpi)
		}
		t.Logf("%d DPI 圆面 %d px，外框 %d px", tc.dpi, tc.face, tc.window)
		work := windows.Rect{Left: -1920, Top: -80, Right: 0, Bottom: 1000}
		for _, p := range [][2]int32{{-3000, -600}, {-999, 72}, {150, 1000}} {
			r := floatClamp(windows.Rect{Left: p[0], Top: p[1], Right: p[0] + w, Bottom: p[1] + h}, work)
			if r.Left < work.Left || r.Top < work.Top || r.Right > work.Right || r.Bottom > work.Bottom || r.Right-r.Left != w || r.Bottom-r.Top != h {
				t.Fatalf("副显示器越界：%+v", r)
			}
		}
		if a.floatHit(0, 0) != ^uintptr(0) || a.floatHit(a.px(35), a.px(35)) != floatCaption {
			t.Fatal("透明边缘或单会话拖动区错误")
		}
		a.sessions = floatFixtures()
		if a.floatHit(a.px(35), a.px(35)) != floatClient || a.floatHit(a.px(35), a.px(12)) != floatCaption {
			t.Fatal("多会话切换及拖动命中区域错误")
		}
	}
}

func TestFloatCenterTPS(t *testing.T) {
	for _, tc := range []struct {
		value float64
		want  string
	}{
		{0.1, "0"}, {7.49, "7"}, {36.5, "37"}, {99.49, "99"}, {108.5, "109"}, {999.9, "1000"}, {3000, "3000"},
		{3001, "3001"}, {100000, "100000"}, {0, "—"}, {-1, "—"}, {100001, "—"}, {math.NaN(), "—"}, {math.Inf(1), "—"},
	} {
		v := floatView{snapshot: codexstats.Snapshot{HasTPS: true, TPS: tc.value}}
		if got := v.centerTPS(); got != tc.want {
			t.Fatalf("原始值 %v 的圆心应为 %s，实际为 %s", tc.value, tc.want, got)
		}
	}
	a := newDesktop(96)
	task := floatFixtures()[0]
	task.Status = "最近完成"
	a.recent = &task
	if v := a.floatReading(); v.centerTPS() != "72" || v.speed.value != "72.4" || !strings.Contains(v.label(), "72.4 TPS") || !strings.Contains(v.label(), "本轮最终值") {
		t.Fatal("已结束任务的圆心应取整，提示与辅助名称仍需保留单位和小数")
	}
	task.HasTPS = false
	if a.floatReading().centerTPS() != "—" {
		t.Fatal("缺少有效样本时应仅显示破折号")
	}
}

func TestFloatGauge(t *testing.T) {
	for _, tc := range []struct {
		used, cached int64
		sweep        float64
		dots         [4]float64
	}{
		{0, 0, 0, [4]float64{}},
		{15, 125, 36, [4]float64{.5}},
		{55, 625, 132, [4]float64{1, 1, .5}},
		{90, 875, 216, [4]float64{1, 1, 1, .5}},
		{110, 1000, 240, [4]float64{1, 1, 1, 1}},
	} {
		v := floatView{snapshot: codexstats.Snapshot{HasContext: true, HasCache: true, ContextUsed: tc.used, ContextWindow: 100, Input: 1000, Cached: tc.cached}}
		sweep, dots := v.gauge()
		if sweep != tc.sweep || dots != tc.dots {
			t.Fatalf("仪表比例错误：弧长 %f，圆点 %v", sweep, dots)
		}
	}
	if sweep, dots := (floatView{}).gauge(); sweep != -1 || dots != [4]float64{-1, -1, -1, -1} {
		t.Fatal("未知数据不能当成 0% 绘制")
	}
}

func TestFloatQuotaArc(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, ok := startGraphics()
	if !ok {
		t.Fatal("无法启动 GDI+")
	}
	defer stopGraphics.Call(token)
	a := metricPreviewDesktop(144)
	defer a.freeFonts()
	dial := func() *image.RGBA { return a.floatImage(t, a.floatReading(), false) }
	// 预览初始只有周期额度。总额未知、用尽、满额要能在真实仪表上区分。
	unknown := dial()
	setAccount(a, 0)
	empty := dial()
	tiny := accountResult(0)
	tiny.Limits[0].RemainingUSD = "0.000001"
	a.reading = quotaResultReading(tiny, nil)
	if bytes.Equal(empty.Pix, dial().Pix) {
		t.Fatal("极小的正余额与零余额应能区分")
	}
	setAccount(a, 5000)
	full := dial()
	if bytes.Equal(unknown.Pix, empty.Pix) || bytes.Equal(empty.Pix, full.Pix) {
		t.Fatal("缺少总额度、零余额和满额必须分开显示")
	}
	setAccount(a, 3680)
	withCache := dial()
	a.sessions[0].HasCache = false
	if !bytes.Equal(withCache.Pix, dial().Pix) {
		t.Fatal("缓存变化干扰了剩余额度弧")
	}
	a.sessions = floatFixtures()
	a.nextFloatSession()
	v := a.floatReading()
	if v.centerTPS() != "37" || v.percent != "73.6%" || v.amount != "$36.80" || !strings.Contains(v.label(), "剩余额度 73.6%") {
		t.Fatalf("切换会话应该只切换本地读数，实际 %s", v.label())
	}
}

func TestFloatHintEdges(t *testing.T) {
	work := windows.Rect{Left: -1920, Right: 0, Top: 80, Bottom: 1080}
	for _, gauge := range []windows.Rect{
		{Left: -1920, Top: 80, Right: -1850, Bottom: 150},
		{Left: -70, Top: 1010, Right: 0, Bottom: 1080},
	} {
		hint := floatHintRect(gauge, work, hintWidth, hintHeight)
		if hint.Right-hint.Left != 316 || hint.Bottom-hint.Top != 188 {
			t.Fatal("详细提示应保留原有尺寸")
		}
		if hint.Top < work.Top || hint.Bottom > work.Bottom || hint.Left < work.Left || hint.Right > work.Right ||
			(hint.Left < gauge.Right && hint.Right > gauge.Left) {
			t.Fatalf("提示越界或覆盖仪表：%+v", hint)
		}
	}
}

// 使用实际笔色检查黑、白桌面上的合成结果。不要让玻璃效果洗掉读数、
// 将深色进度弧和浅色轨道混为一色，或把缺失的 GDI alpha 当作透明笔画。
func TestFloatGlassContrast(t *testing.T) {
	linear := func(channel int) float64 {
		x := float64(channel) / 255
		if x <= .04045 {
			return x / 12.92
		}
		return math.Pow((x+.055)/1.055, 2.4)
	}
	for _, desktop := range []int{0, 255} {
		for i := 0; i <= 24; i++ {
			angle := float64(150+10*i) * math.Pi / 180
			r := float64(floatArcRadius) / floatRadius
			lens := glassTint(r*math.Cos(angle), r*math.Sin(angle), floatRadius-floatArcRadius, true)
			luminance := func(ink color) float64 {
				p := []byte{byte(ink), byte(ink >> 8), byte(ink >> 16), 0}
				lens.paint(p, 1, 0)
				if max(p[0], p[1], p[2]) > p[3] {
					t.Fatalf("未预乘的 BGRA: %v", p)
				}
				through := desktop * (255 - int(p[3])) / 255
				return .2126*linear(int(p[2])+through) + .7152*linear(int(p[1])+through) + .0722*linear(int(p[0])+through)
			}
			if contrast := (luminance(floatTrack) + .05) / (luminance(floatAccent) + .05); contrast < 3 {
				t.Fatalf("进度弧与轨道对比度不足: %.2f", contrast)
			}
			for _, ink := range []color{floatInk, floatMuted} {
				if contrast := (luminance(white) + .05) / (luminance(ink) + .05); contrast < 4.5 {
					t.Fatalf("读数与衬底对比度不足: %.2f", contrast)
				}
			}
		}
	}
}

// 离屏验证使用原生 DIB 和与悬浮窗一致的预乘 alpha，无窗口、无网络和外部设置。
func TestFloatPreviews(t *testing.T) {
	dir := os.Getenv("CPA_UI_PREVIEW_DIR")
	if dir == "" {
		t.Skip("未指定预览目录")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, ok := startGraphics()
	if !ok {
		t.Fatal("无法启动 GDI+")
	}
	defer stopGraphics.Call(token)
	for _, dpi := range []int{96, 120, 144, 192} {
		a := newDesktop(dpi)
		tasks := floatFixtures()
		tasks[0].ContextUsed, tasks[0].ContextWindow = 55000, 100000
		tasks[0].Input, tasks[0].Cached = 52000, 32500
		for i := range tasks {
			tasks[i].UpdatedAt = tasks[i].StartedAt
			tasks[i].SpeedAt = tasks[i].StartedAt
		}
		a.sessions = tasks
		setAccount(a, 3680)
		v := a.floatReading()
		primary := a.floatImage(t, v, false)
		if primary.Rect.Dx() != a.px(70) || primary.Rect.Dy() != a.px(70) {
			t.Fatal("透明预览外框尺寸有误")
		}
		diameter := 0
		for x := 0; x < primary.Rect.Dx(); x++ {
			if primary.RGBAAt(x, primary.Rect.Dy()/2).A >= 128 {
				diameter++
			}
		}
		if diameter < a.px(60)-1 || diameter > a.px(60)+1 {
			t.Fatalf("%d DPI 圆面实际直径 %d px，期望 %d px", dpi, diameter, a.px(60))
		}
		saveFloatPNG(t, dir, "float", dpi, primary)
		hint := a.floatImage(t, v, true)
		composite := image.NewRGBA(image.Rect(0, 0, hint.Rect.Dx()+primary.Rect.Dx(), hint.Rect.Dy()))
		draw.Draw(composite, hint.Rect, hint, image.Point{}, draw.Over)
		draw.Draw(composite, primary.Rect.Add(image.Pt(hint.Rect.Dx(), (hint.Rect.Dy()-primary.Rect.Dy())/2)), primary, image.Point{}, draw.Over)
		saveFloatPNG(t, dir, "float-hover", dpi, composite)
		strip := image.NewRGBA(image.Rect(0, 0, 3*primary.Rect.Dx(), primary.Rect.Dy()))
		for i, z := range []struct {
			used, cached int64
			speed        float64
		}{{15, 125, 28.6}, {55, 625, 72.4}, {90, 920, 108.5}} {
			s := tasks[0]
			s.TPS, s.ContextUsed, s.ContextWindow, s.Input, s.Cached = z.speed, z.used, 100, 1000, z.cached
			a.sessions = []codexstats.Session{s}
			setAccount(a, int(z.used)*50)
			sample := a.floatImage(t, a.floatReading(), false)
			saveFloatPNG(t, dir, fmt.Sprintf("float-%d", z.used), dpi, sample)
			draw.Draw(strip, sample.Rect.Add(image.Pt(sample.Rect.Dx()*i, 0)), sample, image.Point{}, draw.Over)
		}
		saveFloatPNG(t, dir, "float-trio", dpi, strip)
		gallery := image.NewRGBA(image.Rect(0, 0, strip.Rect.Dx()+a.px(24), 2*strip.Rect.Dy()+a.px(32)))
		for i, tone := range []imgcolor.RGBA{{226, 231, 237, 255}, {35, 41, 50, 255}} {
			y := i * gallery.Rect.Dy() / 2
			draw.Draw(gallery, image.Rect(0, y, gallery.Rect.Dx(), y+gallery.Rect.Dy()/2), image.NewUniform(tone), image.Point{}, draw.Src)
			draw.Draw(gallery, strip.Rect.Add(image.Pt(a.px(12), y+a.px(8))), strip, image.Point{}, draw.Over)
		}
		saveFloatPNG(t, dir, "float-gallery", dpi, gallery)
		a.sessions = tasks
		a.floatSelect(tasks[1])
		saveFloatPNG(t, dir, "float-multi", dpi, a.floatImage(t, a.floatReading(), false))
		a.sessions = make([]codexstats.Session, 12)
		tasks[2].TPSHeld = true
		a.sessions[9] = tasks[2]
		a.floatSelect(tasks[2])
		v = a.floatReading()
		saveFloatPNG(t, dir, "float-extreme", dpi, a.floatImage(t, v, false))
		saveFloatPNG(t, dir, "float-hint-long", dpi, a.floatImage(t, v, true))
		v.snapshot.TPS = 999.9
		saveFloatPNG(t, dir, "float-wide", dpi, a.floatImage(t, v, false))
		v.snapshot.TPS = 7.49
		saveFloatPNG(t, dir, "float-single", dpi, a.floatImage(t, v, false))
		a.sessions = nil
		a.recent = &tasks[0]
		saveFloatPNG(t, dir, "float-finished", dpi, a.floatImage(t, a.floatReading(), false))
		a.recent = nil
		saveFloatPNG(t, dir, "float-idle", dpi, a.floatImage(t, a.floatReading(), false))
		a.freeFonts()
	}
}

func (a *desktop) floatImage(t *testing.T, v floatView, hint bool) *image.RGBA {
	t.Helper()
	bounds := rect{0, 0, floatWidth, floatHeight}
	if hint {
		bounds = rect{0, 0, hintWidth, hintHeight}
	}
	c := a.newCanvas(bounds)
	if c == nil {
		t.Fatal("无法创建悬浮窗 DIB")
	}
	defer c.close()
	if hint {
		c.drawFloatHint(v)
	} else {
		c.drawFloat(v)
	}
	raw := unsafe.Slice((*byte)(c.pixels), c.width*c.height*4)
	img := image.NewRGBA(image.Rect(0, 0, c.width, c.height))
	for i := 0; i < len(raw); i += 4 {
		if max(raw[i], raw[i+1], raw[i+2]) > raw[i+3] {
			t.Fatal("图层颜色未正确预乘 alpha")
		}
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = raw[i+2], raw[i+1], raw[i], raw[i+3]
	}
	if img.RGBAAt(0, 0).A != 0 || img.RGBAAt(c.width/2, c.height/2).A < 176 {
		t.Fatal("透明边角或读数衬底处理失败")
	}
	// 采样没有文字和笔画的区域。玻璃应透出桌面底色，但不能将读数一同淡化。
	x, y := 35, 19
	if hint {
		x, y = 158, 46
	}
	if a := img.RGBAAt(c.px(x), c.px(y)).A; a < 170 || a > 241 {
		t.Fatalf("%d DPI 玻璃底色不在半透明范围内，alpha=%d", c.dpi, a)
	}
	return img
}

func saveFloatPNG(t *testing.T, dir, name string, dpi int, img image.Image) {
	t.Helper()
	f, err := os.Create(filepath.Join(dir, fmt.Sprintf("%s-%d.png", name, dpi)))
	if err != nil {
		t.Fatal(err)
	}
	if err = png.Encode(f, img); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
}
