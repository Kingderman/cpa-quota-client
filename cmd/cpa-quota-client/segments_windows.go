package main

import (
	"math"
	"slices"
)

// 绘制、键盘和辅助功能共用选中项，避免屏幕读数与实际状态不一致。
type segmentGroup struct {
	first, last, selected int
	name                  string
}

func (a *desktop) segments(id int) segmentGroup {
	switch {
	case id >= idHome && id <= idSettings:
		return segmentGroup{idHome, idSettings, idHome + int(a.page), "页面"}
	case isCatalogOrder(id):
		i := max(0, slices.Index(catalogOrders[:], a.catalogPrefs.Sort))
		return segmentGroup{idOrderNewest, idOrderPriceDesc, idOrderNewest + i, "模型排序"}
	case id >= idMotionAuto && id <= idMotionOff:
		return segmentGroup{idMotionAuto, idMotionOff, idMotionAuto + a.motionDraft, "界面动效"}
	case id >= idCloseAsk && id <= idCloseExit:
		i := slices.Index(closeOptions[:], a.closeDraft)
		return segmentGroup{idCloseAsk, idCloseExit, idCloseAsk + i, "默认退出方式"}
	case id == idUpdateGitHub || id == idUpdateGitee:
		i := slices.Index(updateSources[:], a.updateSource)
		return segmentGroup{idUpdateGitHub, idUpdateGitee, idUpdateGitHub + i, "更新源"}
	case id == idQuotaPercent || id == idQuotaAmount:
		return segmentGroup{idQuotaPercent, idQuotaAmount, idQuotaPercent + int(boolParam(a.quotaAmounts)), "额度显示"}
	case a.inspect != nil && id >= idContextTab && id <= idCacheTab:
		return segmentGroup{idContextTab, idCacheTab, a.inspect.tab, "会话指标"}
	case a.inspect != nil && (id == idRange20 || id == idRange60):
		return segmentGroup{idRange20, idRange60, idRange60 - int(boolParam(a.inspect.short)), "历史范围"}
	}
	return segmentGroup{}
}

func (a *desktop) slideSegment(id int) {
	g := a.segments(id)
	if g.first == 0 || g.selected == id || g.selected < g.first || g.selected > g.last {
		return
	}
	span := float64(g.last - g.first)
	a.moveThumb(g.first, g.last, float64(g.selected-g.first)/span, float64(id-g.first)/span)
}

// 各原生按钮裁剪同一条底轨和滑块，滑块跨越边界时仍保持完整轮廓。
func (c *canvas) drawSegment(g segmentGroup, id int, b rect, state buttonState) {
	first, last := c.controlBounds(g.first), c.controlBounds(g.last)
	c.box(b, 0, white)
	c.box(rect{first.x, first.y, last.x + last.w - first.x, first.h}, controlRadius, pale)
	if t, ok := c.transitions[g.first]; ok {
		thumb := first
		thumb.x += int(math.Round(float64(last.x-first.x) * t.value))
		c.frame(thumb.inset(3), controlRadius-3, border, white)
	} else if g.selected == id {
		c.frame(b.inset(3), controlRadius-3, border, white)
	} else if !state.disabled && (state.hot || state.pressed) {
		c.box(b.inset(3), controlRadius-3, border)
	}
	fg, size := body, labelSize
	if g.selected == id {
		fg, size = ink, -labelSize
	} else if state.hot {
		fg = ink
	}
	if state.disabled {
		fg = disabledInk
	}
	c.text(b, controls[id].label, size, fg, center)
}

func (a *desktop) stepSegment(id int, key uintptr) bool {
	if key < 37 || key > 40 || id == 0 || !a.shown(id) || !a.enabled(id) {
		return false
	}
	g := a.segments(id)
	if g.first == 0 {
		return false
	}
	if g.first == idCloseAsk {
		return a.stepCloseChoice(id, key)
	}
	if g.first == idUpdateGitHub {
		return a.stepUpdateSource(id, key)
	}
	step := 1
	if key <= 38 {
		step = -1
	}
	n := g.last - g.first + 1
	next := g.first + (id-g.first+n+step)%n
	// 跨页会清空未保存的表单，方向键只移动焦点，回车才切换。
	if g.first != idHome {
		a.command(next, 0)
	}
	a.focus(next)
	return true
}
