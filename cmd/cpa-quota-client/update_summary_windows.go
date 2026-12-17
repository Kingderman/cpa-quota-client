package main

import (
	"math"
	"strings"
)

const (
	updateHeading     = "发现新版本"
	updateInstallHint = "下载并校验更新包后，额度助手将自动重启。"
	updateLaterHint   = "选择「暂不更新」，本次运行将不再提醒。"
)

// 正式版号已由 clientupdate 校验。保留完整段数，四段的 Windows 版本号也可读。
func versionLabel(v string) string {
	return "v" + strings.TrimPrefix(v, "v")
}

func (c *canvas) drawUpdateSummary(current, tag, source string) {
	c.dialogHeading(updateHeading, 190)
	c.text(rect{214, 14, 170, 38}, "更新源  "+source, captionSize, subtle, right)
	b := rect{24, 62, 360, 88}
	c.drawVersionPanel(b)
	for i, item := range [...]struct{ label, version string }{{"当前版本", current}, {"新版本", tag}} {
		r := rect{b.x + 8 + i*202, b.y + 13, 142, 22}
		c.text(r, item.label, captionSize, 0xdbefff, center)
		r.y += 19
		r.h = 41
		version := versionLabel(item.version)
		c.number(r, version, c.fitNumber(version, -25, r.w-4), white, center)
	}
	c.text(rect{24, 164, 360, 28}, updateInstallHint, labelSize, ink, left)
	c.text(rect{24, 192, 360, 28}, updateLaterHint, labelSize, body, left)
}

// 沿用额度条的蓝色、弧光和四角星。把光带放在版本号下方，中间留出方向箭头。
func (c *canvas) drawVersionPanel(b rect) {
	l := c.starLights(b)
	box := l.clip
	s := float64(box.w) / float64(b.w)
	h := float64(box.h) / s / 2
	for x := 0; x < box.w; x++ {
		u := (float64(x) + .5) / float64(box.w)
		edge := float64(min(x, box.w-1-x)+1)/s - .5/s
		tone := trackTint(0x0b286a, blue, u)
		arc := h + 4 - 22*math.Sin(3.8*u-2.39)
		wave := h + 1 + 13*math.Sin(7*u-2.3)
		for y := 0; y < box.h; y++ {
			dy := (float64(y)+.5)/s - h
			a := capsuleAlpha(edge, dy, h, 14, s)
			if a <= 0 {
				continue
			}
			v := trackTint(tone, 0x586bff, .34*bell((dy-wave)/11))
			v = trackTint(v, 0x3edfff, .32*bell((dy-arc)/8)+.34*bell((dy-arc)/.6))
			v = trackTint(v, 0x72dfff, .18*bell((dy-wave)/.85))
			l.data[(box.y+y)*l.stride+box.x+x] = uint32(trackTint(white, v, a).argb())
		}
	}
	// 星点只出现在留白处，不与版本号和小数点混在一起。
	for i := range 46 {
		x := float64(b.x + 11 + (i*137)%(b.w-22))
		y := float64(b.y + 6 + (i*31)%(b.h-12))
		if y > float64(b.y+10) && y < float64(b.y+b.h-13) && x > float64(b.x+16) && x < float64(b.x+b.w-16) {
			continue
		}
		l.glow(x, y, 1.3, 1.3, .66, white, false)
	}
	for _, p := range [][3]float64{{16, 21, 3}, {149, 67, 4}, {207, 16, 3}, {334, 16, 5}, {342, 23, 2}} {
		x, y, r := float64(b.x)+p[0], float64(b.y)+p[1], p[2]
		l.glow(x, y, r*2.4, r*1.6, .26, 0x90e3ff, false)
		l.glow(x, y, r, r, 1, white, true)
	}
	x, y := b.x+b.w/2, b.y+b.h/2
	c.shape(white, 2, x-12, y, x+12, y)
	c.shape(white, 2, x+5, y-7, x+12, y, x+5, y+7)
}
