package main

import (
	"fmt"
	"math"
	"strconv"
	"unsafe"

	"github.com/Kingderman/cpa-quota-client/internal/codexstats"
)

const (
	floatWidth           = 70
	floatHeight          = floatWidth
	floatInset           = 5
	floatRadius          = floatWidth/2 - floatInset
	floatCenter          = floatWidth / 2
	floatArcRadius       = 23
	hintInset            = 10
	hintWidth            = 316
	hintHeight           = 188
	floatInk       color = 0x141519
	floatMuted     color = 0x60646f
	floatFace      color = 0xf5f5f7
)

type floatView struct {
	snapshot              codexstats.Snapshot
	completed             string
	project, id, status   string
	index, count          int
	speed, cache, context string
}

func (v floatView) label() string {
	task := v.project
	if v.id != "" {
		task += " #" + v.id
	}
	if v.count > 1 {
		task += fmt.Sprintf(" %d/%d", v.index+1, v.count)
	}
	return fmt.Sprintf("%s，%s，%s。输出速度 %s TPS，缓存命中率 %s，上下文占用 %s。", title, task, v.status, v.speed, v.cache, v.context)
}

func (a *desktop) floatReading() floatView {
	var s codexstats.Session
	v := floatView{count: len(a.sessions)}
	switch {
	case v.count > 0:
		v.index = a.floatIndex()
		s = a.sessions[v.index]
		a.float.currentID, a.float.started = s.ID, s.StartedAt
		v.status = "运行中"
	case a.recent != nil:
		s = *a.recent
		v.completed = sampleTime(s.UpdatedAt)
		v.status = "最近完成"
	default:
		v.status = "等待会话"
		if a.sessionStatus == "无法读取 Codex 会话" {
			v.status = "无法读取"
		}
	}
	v.project, v.id = s.Project, s.ID
	if v.project == "" {
		v.project = "本机 Codex"
	}
	v.snapshot = s.Snapshot
	m := metrics(s.Snapshot)
	v.speed = m[1].value
	v.cache = m[2].value + m[2].unit
	v.context = m[0].value + m[0].unit
	return v
}

func (a *desktop) floatHit(x, y int) uintptr {
	dx, dy := x-a.px(floatWidth/2), y-a.px(floatHeight/2)
	r := a.px(floatRadius)
	if dx*dx+dy*dy > r*r {
		return ^uintptr(0)
	} // HTTRANSPARENT，投影放行
	r = a.px(18)
	if len(a.sessions) > 1 && dx*dx+dy*dy <= r*r {
		return floatClient
	}
	return floatCaption
}

// 开口弧占整圆的 2/3，从左下顺时针填充。底部四点各代表 25%，
// 例如 62.5% 绘制两个实心点、第三个半满和第四个空心点。
func (v floatView) gauge() (sweep float64, dots [4]float64) {
	s := v.snapshot
	sweep = -1
	if s.HasContext && s.ContextWindow > 0 {
		sweep = 240 * max(0., min(1., float64(s.ContextUsed)/float64(s.ContextWindow)))
	}
	for i := range dots {
		dots[i] = -1
		if s.HasCache && s.Input > 0 {
			dots[i] = min(1., max(0., 4*float64(s.Cached)/float64(s.Input)-float64(i)))
		}
	}
	return
}

var (
	floatClip      = gdip.NewProc("GdipSetClipRectI")
	floatClearClip = gdip.NewProc("GdipResetClip")
)

func (c *canvas) cacheDot(x, y int, fraction float64, ink color) {
	if fraction < 0 {
		c.dot(x, y, 2, 0xc8cbd1)
		return
	}
	c.dot(x, y, 3, ink)
	if fraction < 1 {
		c.dot(x, y, 2, floatFace)
		if fraction > 0 {
			fill := int(math.Round(fraction * float64(c.px(4))))
			floatClip.Call(c.g(), uintptr(c.x(x-2)), uintptr(c.y(y-3)), uintptr(fill), uintptr(c.px(6)), 0)
			c.dot(x, y, 2, ink)
			floatClearClip.Call(c.g())
		}
	}
}

// 圆心直接对原始读数取整。提示和辅助名称保留原精度，不能先按一位小数舍入。
func (v floatView) centerTPS() string {
	s := v.snapshot
	if !s.HasTPS || !(s.TPS > 0 && s.TPS <= 3000) {
		return "—"
	}
	return strconv.Itoa(int(math.Round(s.TPS)))
}

func (c *canvas) drawFloat(v floatView) {
	c.box(rect{0, 0, floatWidth, floatHeight}, 0, floatFace)
	mark := floatInk
	if v.count == 0 {
		mark = floatMuted
	}
	sweep, dots := v.gauge()
	if sweep < 0 {
		for i := 0; i < 12; i++ {
			c.arc(floatCenter, floatCenter, floatArcRadius, float64(155+i*20), 10, 2, 0xd0d2d8)
		}
	} else {
		c.arc(floatCenter, floatCenter, floatArcRadius, 150, 240, 3.2, 0xd6d8de)
		if sweep > 0 {
			c.arc(floatCenter, floatCenter, floatArcRadius, 150, sweep, 3.2, mark)
		}
	}
	for i, xy := range [][2]int{{23, 54}, {31, 57}, {39, 57}, {47, 54}} {
		c.cacheDot(xy[0], xy[1], dots[i], mark)
	}
	// 单行数字与圆心对齐，按实测字宽为四位数留出圆弧两侧的间距。
	value := v.centerTPS()
	size := -22
	for size < -12 && c.widthOf(value, size, true) > 35 {
		size++
	}
	c.number(rect{16, 20, 38, 30}, value, size, mark, center)
	c.floatAlpha(floatRadius, floatInset)
}

func (c *canvas) drawFloatHint(v floatView) {
	c.box(rect{0, 0, hintWidth, hintHeight}, 0, floatFace)
	status, rightColor := v.status, floatMuted
	if v.count > 0 {
		rightColor = green
	}
	if v.count > 1 {
		status = fmt.Sprintf("%d / %d", v.index+1, v.count)
	}
	nameW := min(121, c.widthOf(v.project, -14, false)+4)
	c.dot(28, 33, 3, rightColor)
	c.text(rect{38, 19, nameW, 28}, v.project, -14, floatInk, left)
	if v.id != "" {
		c.number(rect{44 + nameW, 19, 76, 28}, "#"+v.id, 12, floatMuted, left)
	}
	c.text(rect{240, 19, 49, 28}, status, 12, rightColor, right)
	c.box(rect{26, 52, 262, 1}, 0, 0xd9dbe1)
	s := v.snapshot
	detail := [3]string{"等待用量记录", "等待回复完成", "等待输入记录"}
	values := [3]string{"—", v.speed, "—"}
	if s.HasContext && s.ContextWindow > 0 {
		values[0] = ratioText(100*float64(s.ContextUsed)/float64(s.ContextWindow)) + "%"
		detail[0] = tokens(s.ContextUsed) + " / " + tokens(s.ContextWindow)
	}
	if s.HasTPS {
		values[1] += " TPS"
		detail[1] = sampleTime(s.SpeedAt)
	}
	if s.HasCache && s.Input > 0 {
		values[2] = ratioText(100*float64(s.Cached)/float64(s.Input)) + "%"
		detail[2] = tokens(s.Cached) + " / " + tokens(s.Input)
	}
	for i, name := range []string{"上下文", "输出速度", "缓存命中"} {
		y := 58 + i*27
		c.text(rect{26, y, 61, 26}, name, 13, floatMuted, left)
		c.number(rect{86, y, 75, 26}, values[i], -14, floatInk, right)
		c.text(rect{164, y, 125, 26}, detail[i], 12, floatMuted, right)
	}
	note := "拖动圆环移动  ·  双击打开主窗口"
	if v.count > 1 {
		note = "点击数字切换会话  ·  双击打开主窗口"
	}
	if v.id != "" && v.count == 0 {
		note = "最近完成  ·  " + v.completed
	}
	c.box(rect{26, 144, 262, 1}, 0, 0xd9dbe1)
	c.text(rect{24, 146, 268, 28}, note, 12, floatMuted, center)
	c.floatAlpha(18, hintInset)
}

// GDI 对文字写入后的 alpha 不做保证。内容区强制不透明；边缘按圆角
// 距离计算像素覆盖与柔和投影，输出 UpdateLayeredWindow 所需的预乘 BGRA。
func (c *canvas) floatAlpha(corner, margin int) {
	c.finishGraphics()
	floatFlush.Call()
	pixels := unsafe.Slice((*byte)(c.pixels), c.width*c.height*4)
	scale := float64(c.dpi) / 96
	shadowScale := scale * float64(margin) / 10
	radius := float64(c.px(2*corner)) / 2
	inset := float64(c.px(margin))
	cx, cy := float64(c.width)/2, float64(c.height)/2
	// 125% 时含阴影的 70 DIP 为 88 px，圆面 60 DIP 为 75 px，边距均分至半像素。
	if c.width == c.height {
		inset = cx - radius
	}
	for y := 0; y < c.height; y++ {
		dy := math.Max(0, math.Abs(float64(y)+.5-cy)-(cy-inset-radius))
		shadowY := math.Max(0, math.Abs(float64(y)+.5-cy-2*shadowScale)-(cy-inset-radius))
		for x := 0; x < c.width; x++ {
			k := (y*c.width + x) * 4
			dx := max(0, math.Abs(float64(x)+.5-cx)-(cx-inset-radius))
			d := math.Sqrt(dx*dx+dy*dy) - radius
			if d <= -scale-0.5 {
				pixels[k+3] = 255
				continue
			}
			face := min(1., max(0., .5-d))
			stroke := max(0., min(1., d+scale+.5))
			shadow := max(0., math.Sqrt(dx*dx+shadowY*shadowY)-radius) / shadowScale
			alpha := face + (1-face)*.19*math.Exp(-shadow*shadow/26)
			for i := 0; i < 3; i++ {
				pixels[k+i] = byte((float64(pixels[k+i])-stroke*36)*face + .5)
			}
			pixels[k+3] = byte(255*alpha + .5)
		}
	}
}
