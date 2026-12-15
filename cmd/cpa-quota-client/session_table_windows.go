package main

import "fmt"

func (c *canvas) drawSessionTable() {
	c.text(rect{32, 73, 245, 34}, "运行中的会话", -labelSize, ink, left)
	if c.sessionPages() > 1 {
		c.number(rect{701, 75, 84, 29}, fmt.Sprintf("%d / %d", c.sessionPage+1, c.sessionPages()), -14, body, center)
	}

	b := rect{32, 109, 780, 34}
	c.box(rect{32, b.y + 33, 780, 1}, 0, border)
	for _, column := range []struct {
		x, w, align int
		s           string
	}{
		{36, 143, left, "项目"}, {199, 83, left, "会话 ID"}, {288, 128, left, "模型"},
		{459, 141, left, "输出速度 (TPS)"}, {660, 103, right, "缓存命中率"},
	} {
		c.text(rect{column.x, b.y, column.w, 34}, column.s, captionSize, body, column.align)
	}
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
		c.box(rect{33, b.y, 778, 1}, 0, pale)
	}
	model := s.Model
	if model == "" {
		model = "—"
	}
	y := b.y + b.h/2
	c.text(rect{36, b.y, 153, b.h}, s.Project, -14, ink, left)
	c.number(rect{199, b.y, 83, b.h}, "#"+s.ID, 13, subtle, left)
	c.text(rect{288, b.y, 128, b.h}, model, 14, body, left)
	m := metrics(s.Snapshot)

	tone := ink
	if c.fast.rows[row] {
		c.icon("priorityBolt", 436, y, fastBlue)
		tone = fastInk
	}
	c.sparkline(rect{459, y - 7, 65, 14}, s.History, c.fast.rows[row])
	c.number(rect{537, b.y, 63, b.h}, m[1].value, c.fitNumber(m[1].value, -15, 55), tone, right)
	c.number(rect{660, b.y, 103, b.h}, m[2].value+m[2].unit, -15, ink, right)
	c.icon("right", 800, y, subtle)
}
