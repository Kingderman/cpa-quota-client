package main

import "fmt"

func (c *canvas) drawSessionHeader() {
	if c.listing() {
		c.drawSessionTable()
		return
	}
	x := 26
	if c.selectedID != "" {
		x = 151
	}
	s, ok := c.detail()
	if !ok {
		c.text(rect{x, 80, 196, 34}, "本机 Codex", -18, ink, left)
		c.text(rect{x + 142, 80, 480, 34}, "等待会话，查看本地指标无需配置服务", 13, subtle, left)
		return
	}
	marker, status := blue, "运行中"
	if len(c.sessions) == 0 {
		marker, status = subtle, "最近完成"
	}
	c.dot(x+6, 97, 4, marker)
	name := s.Project
	if name == "" {
		name = "本机 Codex"
	}
	w := min(200, c.widthOf(name, -18, false)+3)
	c.text(rect{x + 20, 79, w, 35}, name, -18, ink, left)
	x += w + 30
	c.number(rect{x, 80, 90, 34}, "#"+s.ID, 13, subtle, left)
	c.text(rect{x + 94, 80, 597 - x - 94, 34}, s.Model, 14, body, left)
	c.text(rect{599, 80, 89, 34}, status, 13, body, right)
}

func (c *canvas) drawSessionTable() {
	c.text(rect{26, 72, 113, 35}, "Codex 会话", -19, ink, left)
	summary := fmt.Sprintf("%d 个运行中", len(c.sessions))
	chipWidth := c.widthOf(summary, -13, false) + 30
	c.box(rect{143, 77, chipWidth, 25}, 8, pale)
	c.dot(155, 89, 3, blue)
	c.text(rect{165, 77, chipWidth - 26, 25}, summary, 13, ink, left)
	end := 818
	if len(c.sessions) > sessionRows {
		end = 556
	}
	if c.sessionPages() > 1 {
		c.number(rect{701, 75, 84, 29}, fmt.Sprintf("%d / %d", c.sessionPage+1, c.sessionPages()), -14, body, center)
	} else if c.fullList() {
		c.text(rect{672, 75, 146, 29}, "已显示全部会话", 13, subtle, right)
	}
	c.text(rect{end - 223, 74, 223, 31}, "点击会话查看详细指标", 13, subtle, right)

	b := rect{26, 109, 792, 166}
	if c.fullList() {
		b.h = 413
	}
	c.card(b)
	c.box(rect{44, b.y + 33, 750, 1}, 0, border)
	for _, column := range []struct {
		x, w int
		s    string
	}{
		{45, 143, "项目"}, {199, 83, "会话 ID"}, {288, 128, "模型"},
		{459, 133, "本地速度  TPS"}, {638, 142, "缓存命中率"},
	} {
		c.text(rect{column.x, b.y, column.w, 34}, column.s, -13, body, left)
	}
}

func (c *canvas) drawSessionNav(id int, b rect, hot bool) {
	c.box(b, 0, backdrop)
	bg, fg := white, body
	if hot {
		bg, fg = selectedFill, blueText
	}
	if !c.enabled(id) {
		fg = disabledInk
	}
	c.frame(b, controlRadius, border, bg)
	x, y := b.x+b.w/2, b.y+b.h/2
	if id == idSessionExpand {
		x = b.x + 18
		step := 1
		if c.fullList() {
			step = -1
		}
		c.shape(fg, 1.8, x-4, y-step*2, x, y+step*2, x+4, y-step*2)
		c.text(rect{b.x + 28, b.y, b.w - 35, b.h}, c.label(id), -14, fg, center)
		return
	}
	step := -1
	if id == idSessionNext {
		step = 1
	}
	if id == idSessionBack {
		x = b.x + 17
		c.text(rect{b.x + 26, b.y, b.w - 31, b.h}, c.label(id), -14, fg, center)
	}
	c.shape(fg, 1.8, x-step*2, y-4, x+step*2, y, x-step*2, y+4)
}

func (c *canvas) drawSessionRow(row int, b rect, hot bool) {
	s, ok := c.sessionAt(row)
	if !ok {
		return
	}
	c.box(b, 0, white)
	if hot {
		c.box(b.inset(1), 7, backdrop)
	}
	if row != 0 {
		c.box(rect{44, b.y, 750, 1}, 0, pale)
	}
	model := s.Model
	if model == "" {
		model = "—"
	}
	y := b.y + b.h/2
	c.text(rect{45, b.y, 144, b.h}, s.Project, -14, ink, left)
	c.number(rect{199, b.y, 83, b.h}, "#"+s.ID, 13, subtle, left)
	c.text(rect{288, b.y, 128, b.h}, model, 14, body, left)
	m := metrics(s.Snapshot)

	c.bar(rect{638, y - 2, 72, 5}, m[2].percent, blue)
	tone := ink
	if c.fast.rows[row] {
		c.box(rect{446, y - 12, 161, 24}, 8, fastPaper)
		c.fastField(rect{447, y - 11, 94, 22}, 16, .85, rect{})
		tone = fastInk
	}
	c.sparkline(rect{459, y - 7, 65, 14}, s.History, c.fast.rows[row])
	c.number(rect{537, b.y, 63, b.h}, m[1].value, c.fitNumber(m[1].value, -15, 55), tone, right)
	c.number(rect{716, b.y, 65, b.h}, m[2].value+m[2].unit, -15, ink, right)
	c.shape(subtle, 1.5, 795, y-4, 799, y, 795, y+4)
}
