package main

import (
	"math"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	metricBlend    = gdi32.NewProc("GdiAlphaBlend")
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
	entrance            rect
	reset               *resetEffect
	from, progress      float64 // 0=概览，1=详情
}

func (m *metricMotion) close() {
	for _, c := range []*canvas{m.home, m.detail, m.frame} {
		if c != nil {
			c.close()
		}
	}
}

// 窗口尺寸改变时只绘制目标视图，不缩放文字、不采集桌面，也不保留连接页输入。
func (a *desktop) revealOverview() {
	if a.page != overview || !a.panelVisible() || a.tray.hidden || a.tray.disposed || !a.animateUI() {
		return
	}
	a.stopMetricMotion()
	area := rect{0, 0, pageWidth, pageHeight}
	if a.mini() {
		area = rect{0, 0, miniWidth, miniHeight}
	}
	m := &metricMotion{entrance: area, frame: a.newCanvas(area), detail: a.metricSnapshot(a.inspect), duration: 210 * time.Millisecond}
	if m.frame == nil || m.detail == nil || !m.render(0) {
		m.close()
		return
	}
	a.playOverview(m)
}

func (a *desktop) playOverview(m *metricMotion) {
	m.start = time.Now()
	a.motion = m
	if timer, _, _ := setTimer.Call(a.hwnd, metricTimer, 15, 0); timer == 0 {
		a.stopMetricMotion()
	}
}

func (a *desktop) startMetricMotion(v *metricView, closing bool) {
	if a.compact || a.listing() || !a.panelVisible() || a.tray.hidden || a.tray.disposed || !a.animateUI() {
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
	if m.reset != nil {
		return t
	}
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
	if m.reset != nil {
		invalidate(a.handles[idQuota])
		return
	}
	a.redrawMetricBody(true)
}

func (a *desktop) stopMetricMotion() {
	if m := a.motion; m != nil {
		a.motion = nil
		killTimer.Call(a.hwnd, metricTimer)
		m.close()
		if m.reset != nil {
			// 回弹的末帧和常驻星空的首帧共用零相位。
			if !a.balanceEpoch.IsZero() {
				a.balanceEpoch = time.Now()
				a.balancePhase = 0
			}
			invalidate(a.handles[idQuota])
			return
		}
		a.redrawMetricBody(false)
	}
}

// 主窗有 WS_CLIPCHILDREN。所有内容控件与父窗按同一帧的像素边界同步取图，
// 切换尺寸时包含顶栏。结束时通过常规 WM_PAINT 显示最新采样与键盘焦点。
func (a *desktop) redrawMetricBody(now bool) {
	if a.hwnd == 0 {
		return
	}
	area := windows.Rect{Right: int32(a.px(pageWidth)), Bottom: int32(a.px(pageHeight))}
	flags := uintptr(0x0001 | 0x0080) // RDW_INVALIDATE | RDW_ALLCHILDREN
	if now {
		flags |= 0x0100 // RDW_UPDATENOW
	}
	metricRedraw.Call(a.hwnd, uintptr(unsafe.Pointer(&area)), 0, flags)
}

func (m *metricMotion) paint(dc uintptr, r rect) bool {
	if m.reset != nil {
		return false
	} // 只有余额条在绘制自己的时候读取局部帧。
	c := m.frame
	x, y := c.x(r.x), c.y(r.y)
	w, h := min(c.width, c.x(r.x+r.w))-x, min(c.height, c.y(r.y+r.h))-y
	if w <= 0 || h <= 0 {
		return false
	}
	ok, _, _ := bitBlt.Call(dc, 0, 0, uintptr(w), uintptr(h),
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
	screen.transitions = nil
	screen.fast.fastTargets = screen.fastSurfaces(time.Now(), true, false)
	bounds := rect{0, 0, pageWidth, pageHeight}
	if screen.mini() {
		bounds = rect{0, 0, miniWidth, miniHeight}
	}
	c := screen.newCanvas(bounds)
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

func (m *metricMotion) render(p float64) bool {
	m.progress = p
	c := m.frame
	defer c.finishGraphics()
	if m.reset != nil {
		return m.reset.render(c, m.detail, m.entrance, p)
	}
	if m.entrance.w > 0 {
		c.box(m.entrance, 0, white)
		dy := int(math.Round(9 * (1 - p)))
		return c.metricLayer(m.detail, m.entrance, 0, dy, 0.50+0.50*p)
	}
	if p <= 0 || p >= 1 {
		src := m.home
		if p >= 1 {
			src = m.detail
		}
		ok, _, _ := bitBlt.Call(c.dc, 0, 0, uintptr(c.width), uintptr(c.height), src.dc, 0, 0, 0x00cc0020)
		return ok != 0
	}
	// 导航固定。详情从右侧覆盖概览，底页移动四分之一的距离，让两层文字始终分开。
	top := rect{0, 0, pageWidth, 69}
	if !c.metricLayer(m.home, top, 0, 0, 1) || !c.metricLayer(m.detail, top, 0, 0, p) {
		return false
	}
	y := c.px(top.h)
	h := c.height - y
	travel := int(math.Round(float64(c.width) * p))
	edge := c.width - travel
	blit := func(src *canvas, x, sx, w int) bool {
		if w == 0 {
			return true
		}
		ok, _, _ := bitBlt.Call(c.dc, uintptr(x), uintptr(y), uintptr(w), uintptr(h),
			src.dc, uintptr(sx), uintptr(y), 0x00cc0020)
		return ok != 0
	}
	if !blit(m.home, 0, travel/4, edge) || !blit(m.detail, edge, 0, travel) {
		return false
	}
	if edge > 0 && travel > 0 {
		c.fillPixels(rect{0, y, edge, h}, 0, uintptr(24*p)<<24|uintptr(ink))
		for i, alpha := range []uintptr{4, 7, 12} {
			w := min(edge, c.px(12>>i))
			c.fillPixels(rect{edge - w, y, w, h}, 0, alpha<<24|uintptr(ink))
		}
	}
	return true
}
