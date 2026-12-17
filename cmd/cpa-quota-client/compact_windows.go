package main

import (
	"fmt"
	"strings"
	"unsafe"

	"github.com/Kingderman/cpa-quota-client/internal/codexstats"
	"golang.org/x/sys/windows"
)

const miniWidth, miniHeight = 348, 228

var miniBounds = map[int]rect{
	idSessionPick: {8, 6, 212, 40},
	idMode:        {222, 8, 36, controlHeight},
	idFloat:       {260, 8, 36, controlHeight},
	idSpeed:       {8, 48, 332, 74},
	idCache:       {8, 142, 332, 36},
	idQuota:       {8, 178, 288, 44},
	idQuery:       {298, 182, 36, controlHeight},
}

func (a *desktop) mini() bool { return a.compact && a.page == overview && a.inspect == nil }

func (a *desktop) currentTask() (codexstats.Session, bool) {
	if a.mini() && a.listing() {
		return a.sessions[a.floatIndex()], true
	}
	return a.detail()
}

// 从小窗展开或查看历史，都保留眼前这一轮。只有明确选择列表时才切换范围。
func (a *desktop) pinMiniTask() {
	if a.mini() && a.listing() {
		i := a.floatIndex()
		s := a.sessions[i]
		a.selectedID, a.selectedAt = s.ID, s.StartedAt
		a.sessionPage = i / a.perPage()
	}
}

func (a *desktop) toggleMode() {
	a.compact = !a.compact
	a.hover = 0
	if err := a.settingsIO.saveCompact(a.compact); err != nil {
		a.note("本次已切换，未能保存窗口偏好")
	}
	a.refresh()
	a.playBalance()
	a.focus(idMode)
}

// 原生标题栏始终保留。按原窗口的位置展开，在靠近屏幕边缘时才向内移动。
func (a *desktop) resizeForView() bool {
	mini := a.mini()
	if a.hwnd == 0 || a.narrow == mini {
		return false
	}
	var old, frame windows.Rect
	if ok, _, _ := closeGetRect.Call(a.hwnd, uintptr(unsafe.Pointer(&old))); ok == 0 {
		return false
	}
	adjustWindowRect.Call(uintptr(unsafe.Pointer(&frame)), dialogStyle, 0, exControlParent)
	w, h := pageWidth, pageHeight
	if mini {
		w, h = miniWidth, miniHeight
	}
	width, height := int32(a.px(w))+frame.Right-frame.Left, int32(a.px(h))+frame.Bottom-frame.Top
	x, y := old.Left, old.Top
	if mini {
		// 展开时为避让屏幕边缘移动的距离，在收起时抵消；保留用户手动拖动的位移。
		x += a.miniOffset[0]
		y += a.miniOffset[1]
		if visible, _, _ := isWindowVisible.Call(a.hwnd); visible == 0 && !a.tray.hidden {
			x += (old.Right - old.Left - width) / 2
			y += (old.Bottom - old.Top - height) / 2
		}
	}
	monitor, _, _ := monitorFromWindow.Call(a.hwnd, 2)
	info := monitorInfo{size: uint32(unsafe.Sizeof(monitorInfo{}))}
	if ok, _, _ := getMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&info))); ok != 0 {
		x = max(info.work.Left, min(x, info.work.Right-width))
		y = max(info.work.Top, min(y, info.work.Bottom-height))
	}
	if ok, _, _ := setWindowPos.Call(a.hwnd, 0, uintptr(x), uintptr(y), uintptr(width), uintptr(height), 0x14); ok == 0 {
		return false
	}
	if !mini {
		a.miniOffset = [2]int32{old.Left - x, old.Top - y}
	}
	a.narrow = mini
	return true
}

func (a *desktop) overviewMenu(id int) {
	if a.tray.menu || a.tray.disposed {
		return
	}
	menu, _, _ := trayCreateMenu.Call()
	if menu == 0 {
		return
	}
	defer trayDestroyMenu.Call(menu)
	a.tray.menu = true
	defer func() { a.tray.menu = false }()
	add := func(cmd int, label string, flags uintptr) {
		trayAppendMenu.Call(menu, flags, uintptr(cmd), uintptr(unsafe.Pointer(wide(strings.ReplaceAll(label, "&", "&&")))))
	}
	// 弹出菜单也会处理新采样。按会话和开始时间重新定位，避免选中刚补入同一行的另一个任务。
	tasks := a.sessions
	if id == idSessionPick {
		selected, ok := a.currentTask()
		if len(tasks) <= 1 && ok {
			add(0, strings.TrimSpace(selected.Model+"   #"+selected.ID), 1)
			add(0, "", 0x800)
			if a.mini() {
				add(idMode, "展开详情\tCtrl+M", 0)
			} else {
				add(idStats, "会话详情", 0)
			}
			add(idSpeed, "速度历史", 0)
			add(idCache, "缓存历史", 0)
		} else {
			for i, s := range tasks {
				var flags uintptr
				if s.ID == selected.ID && s.StartedAt.Equal(selected.StartedAt) {
					flags = 8
				}
				add(1000+i, fmt.Sprintf("%s   ·   %s   #%s", s.Project, s.Model, s.ID), flags)
			}
			if a.mini() || !a.listing() {
				add(0, "", 0x800)
				add(idSessionBack, "全部会话", 0)
			}
		}
	} else {
		if !a.reading.updated.IsZero() {
			_, pct := a.reading.displayTotalBalance()
			if pct != "" {
				add(0, "剩余额度  "+pct, 1)
			}
			add(0, "上次查询  "+sampleTime(a.reading.updated), 1)
			add(0, "", 0x800)
		}
		add(idMode, "展开详情\tCtrl+M", 0)
		add(idPrices, "模型价目表", 0)
		add(idSettings, "设置", 0)
		add(0, "", 0x800)
		add(idFloat, a.label(idFloat), 0)
		add(trayExit, "关闭窗口", 0)
	}
	var b windows.Rect
	closeGetRect.Call(a.handles[id], uintptr(unsafe.Pointer(&b)))
	x, flags := b.Left, uintptr(0x180)
	if id == idMore {
		x, flags = b.Right, flags|8
	}
	var cmd uintptr
	if pick := a.tray.track; pick != nil {
		cmd = uintptr(pick(menu, x, b.Bottom))
	} else {
		cmd, _, _ = trayTrackMenu.Call(menu, flags, uintptr(x), uintptr(b.Bottom), 0, a.hwnd, 0)
	}
	if a.tray.disposed || !a.shown(id) {
		return
	}
	switch choice := int(cmd); choice {
	case idSessionBack:
		if len(a.sessions) < 2 {
			return
		}
		if a.mini() {
			a.selectedID = ""
			a.toggleMode()
		} else {
			a.backToSessions()
		}
	case idMode, idStats, idSpeed, idCache, idFloat:
		a.command(choice, 0)
	case trayExit:
		a.requestClose()
	case idSettings, idPrices:
		a.changePage(page(choice-idHome), "")
	default:
		i := choice - 1000
		if i < 0 || i >= len(tasks) {
			return
		}
		for j, s := range a.sessions {
			if s.ID == tasks[i].ID && s.StartedAt.Equal(tasks[i].StartedAt) {
				if len(a.sessions) == 1 {
					return
				}
				a.selectedID, a.selectedAt = s.ID, s.StartedAt
				a.sessionPage = j / a.perPage()
				a.floatSelect(s)
				a.refresh()
				return
			}
		}
	}
}

func (c *canvas) miniPage() {
	c.box(rect{0, 0, miniWidth, miniHeight}, 0, white)
	if c.hint != "" {
		c.text(rect{20, 122, 308, 20}, c.hint, captionSize, c.hintColor(), left)
	} else {
		c.box(rect{20, 132, 308, 1}, 0, pale)
	}
}

func (c *canvas) taskButton(b rect, hot bool) {
	c.box(b, 0, white)
	arrow := body
	if c.fast.card && !c.mini() && !c.listing() {
		c.fastBackdrop(fastSessionBounds(), overviewTrend(), false)
		if hot {
			arrow = blue
		}
	} else if hot && c.enabled(idSessionPick) {
		c.starLights(b).fadeBand(backdrop)
	}
	s, ok := c.currentTask()
	name, dot := "等待会话", subtle
	if c.listing() && !c.mini() {
		name, dot = fmt.Sprintf("全部会话 · %d", len(c.sessions)), blue
	} else if ok {
		name = s.Project
		if name == "" {
			name = "Codex"
		}
		if len(c.sessions) > 0 {
			dot = blue
		} else {
			name += " · 已完成"
		}
	} else if c.sessionStatus != "" {
		name = c.sessionStatus
	}
	y := b.y + b.h/2
	if !c.mini() && !c.listing() && ok && s.Model != "" {
		y -= 12
		c.text(rect{b.x + 26, y + 12, b.w - 33, 24}, s.Model, captionSize, subtle, left)
	}
	c.dot(b.x+13, y, 4, dot)
	w := min(b.w-51, c.widthOf(name, -15, false)+3)
	c.text(rect{b.x + 26, y - 18, w, 36}, name, -15, ink, left)
	if c.enabled(idSessionPick) {
		c.icon("down", b.x+38+w, y, arrow)
	}
}

// 周期配额不能相加或当作总额。没有总额时只提示打开详情。
func (p panelReading) totalBalance() (amount, percent string) {
	for i, row := range p.rows {
		if row.Label != "总额度剩余" {
			continue
		}
		if strings.HasSuffix(row.Value, "%") {
			percent = row.Value
		}
		if i < len(p.amountRows) && strings.HasPrefix(p.amountRows[i].Value, "$") {
			amount = p.amountRows[i].Value
		}
		break
	}
	return
}

func (p panelReading) displayTotalBalance() (amount, percent string) {
	p.rows, _ = p.displayed(false)
	return p.totalBalance()
}

func (a *desktop) balanceText() (title, value, extra string) {
	title = "剩余额度"
	switch {
	case a.quotaLoading() || a.banked.phase == bankedRecheck:
		return title, "", "正在查询…"
	case a.reading.status != "":
		return title, "", a.reading.status
	case !a.configured():
		return title, "", "未连接"
	case len(a.reading.rows) == 0:
		return title, "", "尚未查询"
	case a.reading.metered():
		return "累计花费", a.reading.rows[0].Value, ""
	}
	amount, pct := a.reading.displayTotalBalance()
	if amount != "" {
		return title, amount, pct
	}
	if pct != "" {
		return title, pct, ""
	}
	return title, "", "请展开查看限额"
}

// 速度是持续变化的读数。其余两项固定右侧数字列，避免采样变化引起跳动。
func (c *canvas) miniMetric(id int, b rect, hot bool) {
	item, _ := c.currentTask()
	m := metrics(item.Snapshot)[id-idStats]
	c.box(b, 0, white)
	if hot && (id != idSpeed || !c.fast.card) {
		c.starLights(b).fadeBand(backdrop)
	}
	if id == idCache {
		c.text(rect{20, b.y, 125, b.h}, m.title, labelSize, body, left)
		c.number(rect{160, b.y, 132, b.h}, m.value+m.unit, -18, ink, right)
		c.icon("right", 316, b.y+b.h/2, subtle)
		return
	}
	trend := rect{188, b.y + 20, 132, 31}
	if c.fast.card {
		c.fastBackdrop(b, trend, hot)
		c.icon("priorityBolt", 90, b.y+13, fastBlue)
	}
	c.text(rect{20, b.y + 1, 90, 24}, "输出速度", labelSize, body, left)
	size := c.fitNumber(m.value, -readingSize, 152-c.widthOf(m.unit, 15, true))
	w := c.widthOf(m.value, size, true)
	c.number(rect{18, b.y + 22, w + 5, 49}, m.value, size, ink, left)
	c.number(rect{23 + w, b.y + 35, 45, 32}, m.unit, 15, body, left)
	if len(item.History) > 0 {
		c.sparkline(trend, item.History)
	}
}

func (c *canvas) miniQuota(b rect) {
	c.box(b, 0, white)
	label, value, extra := c.balanceText()
	if value == "" && c.reading.status != "" && !c.quotaLoading() && c.banked.phase != bankedRecheck {
		tone := body
		if c.reading.status != panelNoMonetary {
			tone = red
		}
		note := rect{20, b.y, b.w - 16, b.h}
		wrap := c.widthOf(extra, captionSize, false) > note.w
		if wrap {
			note.y += 3
			note.h -= 3
		}
		c.write(note, extra, captionSize, tone, left, false, wrap)
		return
	}
	c.text(rect{20, b.y, 72, b.h}, label, labelSize, body, left)
	r := rect{94, b.y, 198, b.h}
	if value == "" {
		if c.configured() {
			c.text(r, extra, labelSize, body, right)
		}
		return
	}
	size := c.fitNumber(value, -18, r.w-2)
	c.number(r, value, size, ink, right)
	if extra != "" && c.hover == idQuery {
		r.w -= c.widthOf(value, size, true) + 12
		if c.widthOf(extra, labelSize, true) <= r.w {
			c.number(r, extra, labelSize, balanceLabelColor(extra), right)
		}
	}
}
