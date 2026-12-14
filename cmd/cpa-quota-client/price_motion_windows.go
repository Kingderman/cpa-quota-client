package main

import (
	"math"
	"strings"
	"time"
)

const (
	originalGray  color = 0x707070
	priceHold           = 30 * time.Millisecond
	priceSweep          = 175 * time.Millisecond
	priceFade           = 75 * time.Millisecond
	priceDuration       = priceHold + priceSweep + priceFade
)

func priceColumnTitles(items [4]priceItem) (base, unit string) {
	base, unit = "基础单价", "本档单价"
	for _, item := range items {
		if strings.HasPrefix(item.original, "≈") {
			return "折后基础价", "本档原价（≈ 表示估算） / 现价"
		}
		if item.original != "" {
			base, unit = "折后基础价", "本档原价 / 现价"
		}
	}
	return base, unit
}

// 先为现价预留位置，再根据两个实际字宽确定原价与划线的位置。长数字一起缩小，
// 字号始终相差 2 个逻辑像素；不能靠截断或舍入来缩短金额。
func (c *canvas) drawPricePair(cell rect, item priceItem) {
	const gap = 12
	size := 18
	var oldW, currentW int
	for {
		currentW = c.widthOf(item.unit, -size, true) + 2
		if item.original != "" {
			oldW = c.widthOf(item.original, size-2, true) + 2
		}
		if oldW+gap+currentW <= cell.w || size <= 11 {
			break
		}
		size--
	}
	current := rect{cell.x + cell.w - currentW, cell.y, currentW, cell.h}
	if item.original == "" {
		c.number(current, item.unit, -size, green, right)
		return
	}

	old := rect{current.x - gap - oldW, cell.y, oldW, cell.h}
	line, opacity := c.priceMotion.frame()
	c.number(old, item.original, size-2, originalGray, center)
	// 不划掉约等号，避免估算值被误认成精确原价。
	start := old.x
	if strings.HasPrefix(item.original, "≈") {
		start += c.widthOf("≈", size-2, true)
	}
	length := int(math.Round(float64(old.x+old.w-start) * line))
	c.box(rect{start, old.y + old.h/2 - 1, length, 1}, 0, originalGray)
	if opacity > 0 {
		c.number(current, item.unit, -size, green, right)
		if opacity < 1 {
			c.boxARGB(current, 0, uintptr(white)|uintptr(math.Round(255*(1-opacity)))<<24)
		}
	}
}

// 只由用户打开报价时启动。动画仅改变价格详情 DIB 的绘制，不延迟或替换
// 原生控件、焦点和包含完整现价的辅助功能名称。
type priceMotion struct {
	start   time.Time
	elapsed time.Duration
}

func (m *priceMotion) frame() (line, opacity float64) {
	if m == nil {
		return 1, 1
	}
	ease := func(elapsed, duration time.Duration) float64 {
		t := min(1., max(0., float64(elapsed)/float64(duration)))
		return t * t * (3 - 2*t)
	}
	return ease(m.elapsed-priceHold, priceSweep), ease(m.elapsed-priceHold-priceSweep, priceFade)
}

func (a *desktop) startPriceMotion() {
	a.stopPriceMotion()
	p, ok := a.catalog.selectedPrice()
	if !ok || !a.mainVisible() || !metricMotionEnabled() {
		return
	}
	for _, item := range priceItems(p, a.showRMB) {
		if item.original != "" {
			if timer, _, _ := setTimer.Call(a.hwnd, priceTimer, 15, 0); timer != 0 {
				a.priceMotion = &priceMotion{start: time.Now()}
			}
			return
		}
	}
}

func (a *desktop) tickPriceMotion(now time.Time) {
	m := a.priceMotion
	if m == nil {
		return
	}
	m.elapsed = now.Sub(m.start)
	if m.elapsed >= priceDuration || !a.shown(idPriceInfo) {
		a.stopPriceMotion()
		return
	}
	invalidate(a.handles[idPriceInfo])
}

func (a *desktop) stopPriceMotion() {
	if a.priceMotion != nil {
		a.priceMotion = nil
		killTimer.Call(a.hwnd, priceTimer)
		invalidate(a.handles[idPriceInfo])
	}
}
