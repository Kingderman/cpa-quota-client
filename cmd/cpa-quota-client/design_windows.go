package main

// 绘制时只在像素边界取整。尺寸均为 96 DPI 下的逻辑像素，负字号表示加粗。
const (
	dialogWidth   = 408
	cardRadius    = 18
	controlRadius = 11
	badgeRadius   = 8
	controlHeight = 36
	labelSize     = 14
	captionSize   = 13
	titleSize     = 17
	readingSize   = 40
	buttonGap     = 6

	backdrop     color = 0xf9f9f9
	white        color = 0xffffff
	ink          color = 0x1a1c1f
	body         color = 0x5d5d5d
	subtle       color = 0x707070
	border       color = 0xe3e4e4
	pale         color = 0xededed
	selectedFill color = 0xe5f3ff
	disabledInk  color = 0x8f8f8f
	blue         color = 0x0169cc
	blueText     color = 0x004f99
	primaryHover color = 0x35383b
	primaryDown  color = 0x090a0b
	switchOff    color = 0xcacaca
	hoverBorder  color = 0xcce6ff
	fastInk      color = blueText
	fastBlue     color = 0x0866e4
	fastPaper    color = 0xf0f7ff
	red          color = 0xba2623
)

type buttonStyle int

const (
	secondaryButton buttonStyle = iota
	primaryButton
	quietButton
	activeButton
)

type buttonState struct {
	hot, pressed, disabled, focused bool
}

func (c *canvas) button(b rect, bg color, style buttonStyle, state buttonState, label, symbol string) {
	c.box(b, 0, bg)
	fill, line, fg := white, border, ink
	if state.disabled {
		fill, fg = backdrop, disabledInk
	} else if state.pressed {
		fill = pale
	} else if state.hot {
		fill = backdrop
	}
	switch style {
	case primaryButton:
		fill, fg = ink, white
		switch {
		case state.disabled:
			fill = disabledInk
		case state.pressed:
			fill = primaryDown
		case state.hot:
			fill = primaryHover
		}
		line = fill
	case quietButton:
		fill = bg
		if state.pressed {
			fill = border
		} else if state.hot {
			fill = pale
		}
		line = fill
	case activeButton:
		fill, line, fg = selectedFill, selectedFill, blueText
		if state.pressed || state.hot {
			line = blue
		}
	}
	// 细描边沿着按钮轮廓显示，避免焦点线横穿胶囊的底部圆角。
	if state.focused && !state.disabled && style != primaryButton {
		line = blue
	}
	if line == fill {
		c.box(b, b.h/2, fill)
	} else {
		c.frame(b, b.h/2, line, fill)
	}
	if state.focused && !state.disabled && style == primaryButton {
		inner := b.inset(3)
		c.frame(inner, inner.h/2, white, fill)
	}
	size := labelSize
	if style == primaryButton {
		size = -labelSize
	}
	if symbol == "" {
		c.text(b, label, size, fg, center)
		return
	}
	x, y := b.x+b.w/2, b.y+b.h/2
	if label != "" {
		w := c.widthOf(label, size, false)
		x = b.x + (b.w-w-buttonGap)/2
		c.text(rect{x + 10 + buttonGap, b.y, w + 3, b.h}, label, size, fg, left)
	}
	c.symbol(symbol, x, y, fg, fill)
}

func (c *canvas) focusMark(b rect, col color) {
	c.box(rect{b.x + 10, b.y + b.h - 4, b.w - 20, 2}, 1, col)
}

func (c *canvas) badge(b rect, label string, bg, fg color) {
	c.box(b, badgeRadius, bg)
	c.text(b, label, -captionSize, fg, center)
}

func (c *canvas) field(id int, b rect) {
	frame := border
	focus, _, _ := getFocus.Call()
	if focus != 0 && focus == c.handles[id] {
		frame = blue
	}
	c.frame(b, controlRadius, frame, white)
}

func (c *canvas) checkbox(tile rect, checked, focused bool) {
	line := disabledInk
	if checked || focused {
		line = blue
	}
	c.frame(tile, 5, line, white)
	if checked {
		c.box(tile.inset(3), 3, blue)
	}
}

func (c *canvas) toggle(b rect, on, disabled bool, id int) {
	track := switchOff
	if on {
		track = blue
	}
	if disabled {
		track = pale
	}
	// 滑块相对轨道等距内缩，保证开关两端的留白一致。
	rail := rect{c.x(b.x+b.w) - c.px(b.w), c.y(b.y), c.px(b.w), c.px(b.h)}
	c.fillPixels(rail, rail.h, track.argb())
	thumb := rail.inset(c.px(3))
	if t, ok := c.transitions[id]; ok {
		thumb.x += int(t.value*float64(thumb.w-thumb.h) + .5)
	} else if on {
		thumb.x += thumb.w - thumb.h
	}
	thumb.w = thumb.h
	c.fillPixels(thumb, thumb.h, white.argb())
}

func (c *canvas) dialogHeading(label string, width int) {
	c.text(rect{24, 14, width, 38}, label, -21, ink, left)
}

type dialogPart struct {
	id     uintptr
	bounds rect
	label  string
}
