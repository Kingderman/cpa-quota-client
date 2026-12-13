package main

import (
	"math"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	metricBlend    = gdi32.NewProc("GdiAlphaBlend")
	metricSave     = gdi32.NewProc("SaveDC")
	metricRestore  = gdi32.NewProc("RestoreDC")
	metricExclude  = gdi32.NewProc("ExcludeClipRect")
	metricRedraw   = user32.NewProc("RedrawWindow")
	metricSettings = user32.NewProc("SystemParametersInfoW")

	// SPI_GETCLIENTAREAANIMATION：读取失败时也走原有的即时切换。
	metricMotionEnabled = func() bool {
		var enabled int32
		ok, _, _ := metricSettings.Call(0x1042, 0, uintptr(unsafe.Pointer(&enabled)), 0)
		return ok != 0 && enabled != 0 && metricBlend.Find() == nil
	}
)

// 只有这三幅离屏位图参与过渡，没有抓屏、额外窗口或工作线程。
// 真实的控件、焦点和可访问名称始终属于已经切换好的目标页。
type metricMotion struct {
	home, detail, frame *canvas
	card                int
	start               time.Time
	duration            time.Duration
	closing             bool
	from, progress      float64 // 0=概览，1=详情
}

func (m *metricMotion) close() {
	for _, c := range []*canvas{m.home, m.detail, m.frame} {
		if c != nil {
			c.close()
		}
	}
}

func (a *desktop) startMetricMotion(v *metricView, closing bool) {
	if a.listing() || !a.panelVisible() || a.tray.hidden || a.tray.disposed || !metricMotionEnabled() {
		a.stopMetricMotion()
		return
	}
	card := idStats + v.tab - idContextTab
	m := a.motion
	if m == nil || m.card != card || m.closing == closing {
		a.stopMetricMotion()
		m = a.newMetricMotion(v)
		if m == nil {
			return
		}
		if closing {
			m.progress = 1
		}
		if !m.render(m.progress) {
			m.close()
			return
		}
		a.motion = m
	}
	m.begin(time.Now(), closing)
	if timer, _, _ := setTimer.Call(a.hwnd, metricTimer, 15, 0); timer == 0 {
		a.stopMetricMotion()
	}
}

// 中途按返回或再次打开同一卡片，从已经显示的帧反向，不跳到端点。
func (m *metricMotion) begin(now time.Time, closing bool) {
	m.start, m.closing, m.from = now, closing, m.progress
	duration, distance := 260*time.Millisecond, 1-m.from
	if closing {
		duration, distance = 210*time.Millisecond, m.from
	}
	m.duration = max(15*time.Millisecond, time.Duration(float64(duration)*math.Sqrt(distance)))
}

// 四次曲线，两端速度均为 0，前段起速、后段缓停。按单调时间而不是帧数推进。
func (m *metricMotion) at(now time.Time) float64 {
	t := min(1., max(0., float64(now.Sub(m.start))/float64(m.duration)))
	remaining := (1 + 3*t) * (1 - t) * (1 - t) * (1 - t)
	if m.closing {
		return m.from * remaining
	}
	return 1 - (1-m.from)*remaining
}

func (a *desktop) tickMetricMotion(now time.Time) {
	m := a.motion
	if m == nil {
		return // KillTimer 前已入队的消息。
	}
	if now.Sub(m.start) >= m.duration || !a.panelVisible() || !m.render(m.at(now)) {
		a.stopMetricMotion()
		return
	}
	a.redrawMetricBody(true)
}

func (a *desktop) stopMetricMotion() {
	if m := a.motion; m != nil {
		a.motion = nil
		killTimer.Call(a.hwnd, metricTimer)
		m.close()
		a.redrawMetricBody(false)
	}
}

// 主窗有 WS_CLIPCHILDREN。所有内容控件与父窗按同一帧的像素边界同步取图，
// 不重绘固定的顶栏。结束时通过常规 WM_PAINT 显示最新采样与键盘焦点。
func (a *desktop) redrawMetricBody(now bool) {
	if a.hwnd == 0 {
		return
	}
	area := windows.Rect{Top: int32(a.px(69)), Right: int32(a.px(pageWidth)), Bottom: int32(a.px(pageHeight))}
	flags := uintptr(0x0001 | 0x0080) // RDW_INVALIDATE | RDW_ALLCHILDREN
	if now {
		flags |= 0x0100 // RDW_UPDATENOW
	}
	metricRedraw.Call(a.hwnd, uintptr(unsafe.Pointer(&area)), 0, flags)
}

func (m *metricMotion) paint(dc uintptr, r rect) bool {
	c := m.frame
	x, y := c.x(r.x), c.y(r.y)
	ok, _, _ := bitBlt.Call(dc, 0, 0, uintptr(c.x(r.x+r.w)-x), uintptr(c.y(r.y+r.h)-y),
		c.dc, uintptr(x), uintptr(y), 0x00cc0020)
	return ok != 0
}

func (a *desktop) newMetricMotion(v *metricView) *metricMotion {
	// 只构建概览的两种状态。不要在设置或价目表上绘制或缓存原生编辑框。
	if a.page != overview || a.listing() {
		return nil
	}
	m := &metricMotion{card: idStats + v.tab - idContextTab}
	m.frame = a.newCanvas(rect{0, 0, pageWidth, pageHeight})
	m.home = a.metricSnapshot(nil)
	m.detail = a.metricSnapshot(v)
	if m.frame == nil || m.home == nil || m.detail == nil {
		m.close()
		return nil
	}
	return m
}

func (a *desktop) metricSnapshot(v *metricView) *canvas {
	screen := *a
	screen.inspect, screen.motion, screen.hover = v, nil, 0
	c := screen.newCanvas(rect{0, 0, pageWidth, pageHeight})
	if c == nil {
		return nil
	}
	c.drawPage()
	c.finishGraphics()
	// 与 WM_DRAWITEM 使用相同的裁剪和 DPI 取整，圆角抗锯齿不能越过子窗口边界。
	for id := idHome; id < idEnd; id++ {
		if !screen.shown(id) || controls[id].kind == edit {
			continue
		}
		child := screen.newCanvas(screen.controlBounds(id))
		if child == nil {
			c.close()
			return nil
		}
		child.drawControl(id, false, false)
		child.finishGraphics()
		ok, _, _ := bitBlt.Call(c.dc, uintptr(child.originX), uintptr(child.originY),
			uintptr(child.width), uintptr(child.height), child.dc, 0, 0, 0x00cc0020)
		child.close()
		if ok == 0 {
			c.close()
			return nil
		}
	}
	c.desktop = a
	return c
}

// 从端点位图以原像素大小取图，只做位移和淡入淡出，文字与图表均不拉伸。
func (c *canvas) metricLayer(src *canvas, r rect, dx, dy int, opacity float64) bool {
	alpha := uintptr(math.Round(255 * min(1., max(0., opacity))))
	if alpha == 0 {
		return true
	}
	sx, sy := src.x(r.x), src.y(r.y)
	w, h := uintptr(src.x(r.x+r.w)-sx), uintptr(src.y(r.y+r.h)-sy)
	c.finishGraphics()
	ok, _, _ := metricBlend.Call(c.dc, uintptr(c.x(r.x+dx)), uintptr(c.y(r.y+dy)), w, h,
		src.dc, uintptr(sx), uintptr(sy), w, h, alpha<<16) // AC_SRC_OVER + SourceConstantAlpha
	return ok != 0
}

// 背景从下方轻移入场。主体卡片单独绘制，不在起点或终点留下重影。
func (c *canvas) metricBody(src *canvas, hole rect, dy int, opacity float64) bool {
	if opacity <= 0 {
		return true
	}
	c.finishGraphics()
	token, _, _ := metricSave.Call(c.dc)
	if token == 0 {
		return false
	}
	defer metricRestore.Call(c.dc, token)
	hole = hole.inset(-2) // 同时排除 GDI+ 圆角边缘的抗锯齿像素。
	l, t := c.x(hole.x), c.y(hole.y+dy)
	clip, _, _ := metricExclude.Call(c.dc, uintptr(l), uintptr(t), uintptr(c.x(hole.x+hole.w)), uintptr(c.y(hole.y+hole.h+dy)))
	return clip != 0 && c.metricLayer(src, rect{0, 69, pageWidth, pageHeight - 69}, 0, dy, opacity)
}

func (m *metricMotion) render(p float64) bool {
	m.progress = p
	c := m.frame
	defer c.finishGraphics()
	if p <= 0 || p >= 1 {
		src := m.home
		if p >= 1 {
			src = m.detail
		}
		ok, _, _ := bitBlt.Call(c.dc, 0, 0, uintptr(c.width), uintptr(c.height), src.dc, 0, 0, 0x00cc0020)
		return ok != 0
	}
	start := controls[m.card].bounds
	end := rect{26, 134, 254, 86}
	colorEnd := color(0x174fae)
	switch m.card {
	case idStats:
		end = rect{26, 133, 252, 389}
		colorEnd = ocean
	case idCache:
		colorEnd = 0x603eb4
	}
	ramp := func(a, b float64) float64 {
		u := min(1., max(0., (p-a)/(b-a)))
		return u * u * (3 - 2*u)
	}
	lerp := func(a, b int) int { return a + int(math.Round(float64(b-a)*p)) }
	c.box(rect{0, 69, pageWidth, pageHeight - 69}, 0, backdrop)
	if !c.metricBody(m.home, start, lerp(0, 12), 1-ramp(.03, .45)) ||
		!c.metricBody(m.detail, end, lerp(21, 0), ramp(.39, .94)) {
		return false
	}

	// 上下文向下舒展，速度/缓存向左收拢到各自的彩色摘要。
	start.h -= 4 // 概览控件末尾 4 DIP 留给阴影
	b := rect{lerp(start.x, end.x), lerp(start.y, end.y), lerp(start.w, end.w), lerp(start.h, end.h)}
	if m.card == idStats {
		c.box(b, 16, ocean)
	} else if p < .26 {
		c.card(b)
	}
	copyContent := func(src *canvas, original rect, alpha float64) bool {
		r := original
		r.w, r.h = min(b.w, r.w), min(b.h, r.h)
		return c.metricLayer(src, r.inset(8), b.x-original.x, b.y-original.y, alpha)
	}
	if (p < .26 || m.card == idStats) && !copyContent(m.home, start, 1-ramp(.16, .30)) {
		return false
	}
	if m.card != idStats {
		c.boxARGB(b, lerp(16, 14), uintptr(colorEnd)|uintptr(math.Round(255*ramp(.11, .26)))<<24)
		return copyContent(m.detail, end, ramp(.205, .335))
	}
	// 圆环下方的三行数值和时间戳整行显现，避免伸展时切断字形。
	top := end
	top.h = 233
	if !copyContent(m.detail, top, ramp(.23, .36)) {
		return false
	}
	for i := range 4 {
		row := rect{end.x + 8, end.y + 225 + i*36, end.w - 16, 36}
		if i == 3 {
			row.h = 48
		}
		reveal := float64(row.y+row.h-end.y-start.h) / float64(end.h-start.h)
		if !c.metricLayer(m.detail, row, b.x-end.x, b.y-end.y, ramp(reveal, min(1., reveal+.13))) {
			return false
		}
	}
	return true
}
