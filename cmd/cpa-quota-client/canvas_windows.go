package main

import (
	"math"
	"unsafe"

	"golang.org/x/sys/windows"
)

// 每个 WM_PAINT / WM_DRAWITEM 在同尺寸 DIB 内完稿后一次贴到屏幕。
// 图形使用系统 GDI+ 抗锯齿，中文和数字使用 GDI 字体、原生字宽及省略规则。
var (
	createDC     = gdi32.NewProc("CreateCompatibleDC")
	deleteDC     = gdi32.NewProc("DeleteDC")
	createDIB    = gdi32.NewProc("CreateDIBSection")
	selectObject = gdi32.NewProc("SelectObject")
	bitBlt       = gdi32.NewProc("BitBlt")
	setTextColor = gdi32.NewProc("SetTextColor")
	setBkColor   = gdi32.NewProc("SetBkColor")
	setBkMode    = gdi32.NewProc("SetBkMode")
	textExtent   = gdi32.NewProc("GetTextExtentPoint32W")
	drawText     = user32.NewProc("DrawTextW")

	gdip           = windows.NewLazySystemDLL("gdiplus.dll")
	startup        = gdip.NewProc("GdiplusStartup")
	stopGraphics   = gdip.NewProc("GdiplusShutdown")
	createGraphics = gdip.NewProc("GdipCreateFromHDC")
	deleteGraphics = gdip.NewProc("GdipDeleteGraphics")
	smoothing      = gdip.NewProc("GdipSetSmoothingMode")
	pixelOffset    = gdip.NewProc("GdipSetPixelOffsetMode")
	createBrush    = gdip.NewProc("GdipCreateSolidFill")
	deleteBrush    = gdip.NewProc("GdipDeleteBrush")
	fillRect       = gdip.NewProc("GdipFillRectangleI")
	fillEllipse    = gdip.NewProc("GdipFillEllipse")
	createPath     = gdip.NewProc("GdipCreatePath")
	closePath      = gdip.NewProc("GdipClosePathFigure")
	addArc         = gdip.NewProc("GdipAddPathArcI")
	fillPath       = gdip.NewProc("GdipFillPath")
	deletePath     = gdip.NewProc("GdipDeletePath")
	createPen      = gdip.NewProc("GdipCreatePen1")
	deletePen      = gdip.NewProc("GdipDeletePen")
	lineJoin       = gdip.NewProc("GdipSetPenLineJoin")
	startCap       = gdip.NewProc("GdipSetPenStartCap")
	endCap         = gdip.NewProc("GdipSetPenEndCap")
	drawLines      = gdip.NewProc("GdipDrawLines")
	drawArc        = gdip.NewProc("GdipDrawArc")
	fillPolygon    = gdip.NewProc("GdipFillPolygon")
)

func startGraphics() (uintptr, bool) {
	var token uintptr
	input := struct {
		Version            uint32
		Callback           uintptr
		NoThread, NoCodecs int32
	}{Version: 1, NoCodecs: 1}
	if startup.Find() != nil {
		return 0, false
	}
	code, _, _ := startup.Call(uintptr(unsafe.Pointer(&token)), uintptr(unsafe.Pointer(&input)), 0)
	return token, code == 0
}

type color uint32

func (c color) bgr() uintptr  { return uintptr(c>>16 | c&0xff00 | (c&0xff)<<16) }
func (c color) argb() uintptr { return uintptr(c) | 0xff000000 }

type fontKey struct {
	size, weight int
	latin        bool
}
type bitmapHeader struct {
	Size                   uint32
	Width, Height          int32
	Planes, BitCount       uint16
	Compression, SizeImage uint32
	XMeter, YMeter         int32
	Used, Important        uint32
}

type canvas struct {
	*desktop
	dc, bmp, old, graphics          uintptr
	originX, originY, width, height int
	pixels                          unsafe.Pointer
}

func (a *desktop) newCanvas(r rect) *canvas {
	c := &canvas{desktop: a, originX: a.px(r.x), originY: a.px(r.y)}
	c.width = a.px(r.x+r.w) - c.originX
	c.height = a.px(r.y+r.h) - c.originY
	c.dc, _, _ = createDC.Call(0)
	if c.dc == 0 {
		return nil
	}
	bitmap := bitmapHeader{Width: int32(c.width), Height: -int32(c.height), Planes: 1, BitCount: 32}
	bitmap.Size = uint32(unsafe.Sizeof(bitmap))
	c.bmp, _, _ = createDIB.Call(c.dc, uintptr(unsafe.Pointer(&bitmap)), 0, uintptr(unsafe.Pointer(&c.pixels)), 0, 0)
	if c.bmp == 0 {
		deleteDC.Call(c.dc)
		return nil
	}
	c.old, _, _ = selectObject.Call(c.dc, c.bmp)
	setBkMode.Call(c.dc, 1)
	return c
}

func (c *canvas) g() uintptr {
	if c.graphics == 0 {
		createGraphics.Call(c.dc, uintptr(unsafe.Pointer(&c.graphics)))
		smoothing.Call(c.graphics, 4)
		// 让路径的整数边界落在像素之间，避免右侧和底部的半个像素被子窗口裁掉。
		pixelOffset.Call(c.graphics, 4) // PixelOffsetModeHalf
	}
	return c.graphics
}
func (c *canvas) finishGraphics() {
	if c.graphics != 0 {
		deleteGraphics.Call(c.graphics)
		c.graphics = 0
	}
}
func (c *canvas) close() {
	c.finishGraphics()
	selectObject.Call(c.dc, c.old)
	deleteObject.Call(c.bmp)
	deleteDC.Call(c.dc)
}

func (c *canvas) commit(dc uintptr) {
	c.finishGraphics()
	bitBlt.Call(dc, 0, 0, uintptr(c.width), uintptr(c.height), c.dc, 0, 0, 0x00cc0020)
	c.close()
}
func (a *desktop) paint(h uintptr) {
	var ps paintStruct
	dc, _, _ := beginPaint.Call(h, uintptr(unsafe.Pointer(&ps)))
	defer endPaint.Call(h, uintptr(unsafe.Pointer(&ps)))
	if a.motion != nil && a.motion.paint(dc, rect{0, 0, pageWidth, pageHeight}) {
		return
	}
	if a.paintFastSession(dc, ps.Paint) {
		return
	}
	bounds := rect{0, 0, pageWidth, pageHeight}
	if a.mini() {
		bounds = rect{0, 0, miniWidth, miniHeight}
	}
	if c := a.newCanvas(bounds); c != nil {
		c.drawPage()
		c.commit(dc)
	}
}

func (a *desktop) ownerDraw(lp uintptr) uintptr {
	if lp == 0 {
		return 0
	}
	// WM_DRAWITEM 的 LPARAM 是系统同步借出的 DRAWITEMSTRUCT，仅在回调内使用。
	item := *(**drawItem)(unsafe.Pointer(&lp))
	id := int(item.ID)
	if id < idHome || id >= idEnd || item.Hwnd != a.handles[id] {
		return 0
	}
	if a.motion != nil && (a.motion.entrance.w > 0 || id == idSessionPick || id == idMode || id >= idQuery && id <= idQuota) && a.motion.paint(item.DC, a.controlBounds(id)) {
		return 1
	}
	if c := a.newCanvas(a.controlBounds(id)); c != nil {
		c.drawControl(id, item.State&1 != 0, a.keyboard && item.State&0x10 != 0)
		c.commit(item.DC)
	}
	return 1
}

func (a *desktop) font(f fontKey) uintptr {
	if h := a.fonts[f]; h != 0 {
		return h
	}
	name := "Microsoft YaHei UI"
	if f.latin {
		name = "Segoe UI"
	}
	h, _, _ := createFont.Call(uintptr(-a.px(f.size)), 0, 0, 0, uintptr(f.weight), 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(wide(name))))
	if h == 0 {
		h, _, _ = getStockObject.Call(17)
		return h
	}
	a.fonts[f] = h
	return h
}
func (a *desktop) freeFonts() {
	for _, h := range a.fonts {
		deleteObject.Call(h)
	}
	clear(a.fonts)
}

// 同一 HDC 上先释放 GDI+ Graphics 再切换回 GDI。字号为负表示加粗。
func (c *canvas) useFont(size int, latin bool) uintptr {
	c.finishGraphics()
	weight := 400
	if size < 0 {
		size = -size
		weight = 600
		if !latin {
			weight = 700
		}
	}
	prev, _, _ := selectObject.Call(c.dc, c.font(fontKey{size, weight, latin}))
	return prev
}

const (
	left   = 0
	center = 1
	right  = 2
)

func (c *canvas) widthOf(text string, size int, latin bool) int {
	return (c.textPixels(text, size, latin)*96 + c.dpi - 1) / c.dpi
}

// 数字轮逐位排版时保留字体实际步长，避免每一位都取整产生累计偏移。
func (c *canvas) textPixels(text string, size int, latin bool) int {
	prev := c.useFont(size, latin)
	defer selectObject.Call(c.dc, prev)
	s, err := windows.UTF16FromString(text)
	if err != nil {
		return 0
	}
	var extent [2]int32
	textExtent.Call(c.dc, uintptr(unsafe.Pointer(&s[0])), uintptr(len(s)-1), uintptr(unsafe.Pointer(&extent[0])))
	return int(extent[0])
}

func (c *canvas) text(b rect, s string, size int, ink color, align int) {
	c.write(b, s, size, ink, align, false, false)
}
func (c *canvas) number(b rect, s string, size int, ink color, align int) {
	c.write(b, s, size, ink, align, true, false)
}

// 速度读数最多六位，保持时还带有 ~。在不同 DPI 下按实际字宽缩放粗体数字。
func (c *canvas) fitNumber(text string, size, width int) int {
	for size < -9 && c.widthOf(text, size, true) > width {
		size++
	}
	return size
}

func (c *canvas) write(b rect, s string, size int, col color, align int, latin, wrap bool) {
	if s == "" {
		return
	}
	prev := c.useFont(size, latin)
	defer selectObject.Call(c.dc, prev)
	setTextColor.Call(c.dc, col.bgr())
	r := windows.Rect{Left: int32(c.x(b.x)), Top: int32(c.y(b.y)), Right: int32(c.x(b.x + b.w)), Bottom: int32(c.y(b.y + b.h))}
	flags := align | 0x0800 | 0x8000 // DT_NOPREFIX | DT_END_ELLIPSIS
	if wrap {
		flags |= 0x10 | 0x2000
	} else {
		flags |= 4 | 0x20
	} // DT_WORDBREAK | DT_EDITCONTROL 或 DT_VCENTER | DT_SINGLELINE
	drawText.Call(c.dc, uintptr(unsafe.Pointer(wide(s))), ^uintptr(0), uintptr(unsafe.Pointer(&r)), uintptr(flags))
}

func (c *canvas) x(v int) int   { return c.px(v) - c.originX }
func (c *canvas) y(v int) int   { return c.px(v) - c.originY }
func (b rect) inset(n int) rect { return rect{b.x + n, b.y + n, b.w - 2*n, b.h - 2*n} }
func real32(v float64) uintptr  { return uintptr(math.Float32bits(float32(v))) }

func brush(col color) uintptr {
	var h uintptr
	createBrush.Call(col.argb(), uintptr(unsafe.Pointer(&h)))
	return h
}

func (c *canvas) box(b rect, radius int, col color) {
	c.boxARGB(b, radius, col.argb())
}

func (c *canvas) pixelBounds(b rect) rect {
	x, y := c.x(b.x), c.y(b.y)
	return rect{x, y, c.x(b.x+b.w) - x, c.y(b.y+b.h) - y}
}

// 外框只做一次 DPI 取整。内框在物理像素上等距收缩，圆角与外框同心。
func (c *canvas) frame(b rect, radius int, line, fill color) {
	p := c.pixelBounds(b)
	d := min(p.w, p.h, c.px(2*radius))
	c.fillPixels(p, d, line.argb())
	c.fillPixels(p.inset(1), d-2, fill.argb())
}

func (c *canvas) boxARGB(b rect, radius int, argb uintptr) {
	p := c.pixelBounds(b)
	// 单位宽度的横竖分隔线与边框保持同样的物理线宽。
	if radius == 0 {
		if b.h == 1 {
			p.h = 1
		}
		if b.w == 1 {
			p.w = 1
		}
	}
	c.fillPixels(p, min(p.w, p.h, c.px(radius*2)), argb)
}

func (c *canvas) fillPixels(p rect, d int, argb uintptr) {
	x, y, w, h := p.x, p.y, p.w, p.h
	if w <= 0 || h <= 0 {
		return
	}
	var br uintptr
	createBrush.Call(argb, uintptr(unsafe.Pointer(&br)))
	defer deleteBrush.Call(br)
	if d <= 1 {
		// 实心矩形边缘要覆盖整个像素，否则新 DIB 左侧和顶侧会透出一条黑边。
		g := c.g()
		smoothing.Call(g, 3) // SmoothingModeNone
		fillRect.Call(g, br, uintptr(x), uintptr(y), uintptr(w), uintptr(h))
		smoothing.Call(g, 4)
		return
	}
	var path uintptr
	createPath.Call(0, uintptr(unsafe.Pointer(&path)))
	defer deletePath.Call(path)
	for i, origin := range [4][2]int{{x, y}, {x + w - d, y}, {x + w - d, y + h - d}, {x, y + h - d}} {
		addArc.Call(path, uintptr(origin[0]), uintptr(origin[1]), uintptr(d), uintptr(d), real32(float64(i*90+180)), real32(90))
	}
	closePath.Call(path)
	fillPath.Call(c.g(), br, path)
}

// 共用圆心的弧、轨道和圆点到栅格化时再取整。
func (c *canvas) circleBounds(x, y, r int) (uintptr, uintptr, uintptr) {
	scale := float64(c.dpi) / 96
	return real32(float64(x-r)*scale - float64(c.originX)), real32(float64(y-r)*scale - float64(c.originY)), real32(float64(2*r) * scale)
}

func (c *canvas) dot(x, y, r int, col color) {
	br := brush(col)
	defer deleteBrush.Call(br)
	left, top, d := c.circleBounds(x, y, r)
	fillEllipse.Call(c.g(), br, left, top, d, d)
}

func (c *canvas) pen(col color, width float64) uintptr {
	var h uintptr
	createPen.Call(col.argb(), real32(width*float64(c.dpi)/96), 2, uintptr(unsafe.Pointer(&h)))
	lineJoin.Call(h, 2)
	startCap.Call(h, 2)
	endCap.Call(h, 2)
	return h
}
func (c *canvas) arc(x, y, r int, from, sweep, width float64, col color) {
	if sweep == 0 {
		return
	}
	p := c.pen(col, width)
	defer deletePen.Call(p)
	left, top, d := c.circleBounds(x, y, r)
	drawArc.Call(c.g(), p, left, top, d, d, real32(from), real32(sweep))
}

func (c *canvas) shape(col color, width float64, xy ...int) {
	scale := float32(c.dpi) / 96
	pts := make([]float32, len(xy))
	for i := 0; i < len(xy); i += 2 {
		pts[i], pts[i+1] = float32(xy[i])*scale-float32(c.originX), float32(xy[i+1])*scale-float32(c.originY)
	}
	if width == 0 {
		br := brush(col)
		defer deleteBrush.Call(br)
		fillPolygon.Call(c.g(), br, uintptr(unsafe.Pointer(&pts[0])), uintptr(len(pts)/2), 0)
	} else {
		p := c.pen(col, width)
		defer deletePen.Call(p)
		drawLines.Call(c.g(), p, uintptr(unsafe.Pointer(&pts[0])), uintptr(len(pts)/2))
	}
}
