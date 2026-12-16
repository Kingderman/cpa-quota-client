package main

import "fmt"

func (c *canvas) drawSessionTable() {
	top := c.tableTop()
	if c.sessionPages() > 1 {
		c.number(rect{701, top + 6, 84, 29}, fmt.Sprintf("%d / %d", c.sessionPage+1, c.sessionPages()), -14, body, center)
	}

	b := rect{32, top + 40, 780, 34}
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
	y := b.y + b.h/2
	trend := rect{459, y - 7, 65, 14}
	c.box(b, 0, white)
	if c.fast.rows[row] {
		c.fastBackdrop(b.inset(1), trend, hot)
	} else if hot {
		c.starLights(b.inset(1)).fadeBand(backdrop)
	}
	if row != 0 {
		c.box(rect{33, b.y, 778, 1}, 0, pale)
	}
	model := s.Model
	if model == "" {
		model = "—"
	}
	c.text(rect{36, b.y, 153, b.h}, s.Project, -14, ink, left)
	c.number(rect{199, b.y, 83, b.h}, "#"+s.ID, 13, subtle, left)
	c.text(rect{288, b.y, 128, b.h}, model, 14, body, left)
	m := metrics(s.Snapshot)

	tone := ink
	if c.fast.rows[row] {
		c.icon("priorityBolt", 436, y, fastBlue)
		tone = fastInk
	}
	c.sparkline(trend, s.History)
	c.number(rect{537, b.y, 63, b.h}, m[1].value, c.fitNumber(m[1].value, -15, 55), tone, right)
	c.number(rect{660, b.y, 103, b.h}, m[2].value+m[2].unit, -15, ink, right)
	c.icon("right", 800, y, subtle)
}
