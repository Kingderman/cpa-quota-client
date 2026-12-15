package main

import (
	"fmt"
	"strings"
	"unsafe"

	"github.com/Kingderman/cpa-quota-client/internal/codexstats"
	"golang.org/x/sys/windows"
)

const miniWidth, miniHeight = 400, 342

var miniBounds = map[int]rect{
	idFloat: {300, 17, 36, 36},
	idMode:  {251, 297, 131, 34},
	idSpeed: {15, 73, 181, 117},
	idCache: {204, 73, 181, 117},
	idQuery: {271, 225, 109, 36},
	idQuota: {20, 206, 247, 75},
}

func (a *desktop) mini() bool { return a.compact && a.page == overview && a.inspect == nil }

func (a *desktop) currentTask() (codexstats.Session, bool) {
	if a.mini() && a.listing() {
		return a.sessions[a.floatIndex()], true
	}
	return a.detail()
}

func (a *desktop) toggleMode() {
	a.compact = !a.compact
	a.hover = 0
	if err := a.settingsIO.saveCompact(a.compact); err != nil {
		a.note("本次已切换，未能保存窗口偏好")
	}
	a.refresh()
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

func (a *desktop) miniMenu(id int) {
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
		selected, _ := a.currentTask()
		for i, s := range tasks {
			var flags uintptr
			if s.ID == selected.ID && s.StartedAt.Equal(selected.StartedAt) {
				flags = 8
			}
			add(1000+i, fmt.Sprintf("%s   ·   %s   #%s", s.Project, s.Model, s.ID), flags)
		}
		if len(tasks) > 0 {
			add(0, "", 0x800)
		}
		add(idMode, "全部会话", 0)
	} else {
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
	if a.tray.disposed || !a.mini() {
		return
	}
	switch choice := int(cmd); choice {
	case idMode:
		if id == idSessionPick {
			a.selectedID = ""
		}
		a.toggleMode()
	case idFloat:
		a.command(idFloat, 0)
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
	c.box(rect{22, 289, 356, 1}, 0, pale)
	stamp := "会话统计仅在本机处理"
	if !c.reading.updated.IsZero() {
		stamp = "查询于 " + sampleTime(c.reading.updated)
	}
	if c.hint != "" {
		stamp = c.hint
	}
	c.text(rect{22, 296, 225, 36}, stamp, 12, subtle, left)
}

func (c *canvas) taskButton(b rect, hot bool) {
	c.box(b, 0, white)
	if hot {
		c.box(b, 12, backdrop)
	}
	s, ok := c.currentTask()
	name, detail, dot := "Codex", c.sessionStatus, subtle
	if ok {
		if s.Project != "" {
			name = s.Project
		}
		detail = strings.TrimSpace(s.Model + "   #" + s.ID)
		if len(c.sessions) > 0 {
			dot = blue
		} else {
			detail = "最近完成   " + detail
		}
	} else if detail == "" {
		detail = "等待本机会话"
	}
	c.dot(27, 27, 7, selectedFill)
	c.dot(27, 27, 4, dot)
	w := min(213, c.widthOf(name, -18, false)+3)
	c.text(rect{43, 12, w, 29}, name, -18, ink, left)
	x := 53 + w
	c.shape(body, 1.6, x, 25, x+4, 29, x+8, 25)
	c.text(rect{43, 39, 241, 21}, detail, 12, subtle, left)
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

func (p panelReading) totalOnly() bool {
	return len(p.rows) == 1 && p.rows[0].Label == "总额度剩余"
}

func (a *desktop) balanceText() (title, value, extra string) {
	title = "剩余额度"
	switch {
	case a.request.cancel != nil || a.banked.phase == bankedRecheck:
		return title, "", "正在查询…"
	case a.reading.status != "":
		return title, "", a.reading.status
	case !a.configured():
		return title, "", "连接 CPA 服务后即可查询余额"
	case len(a.reading.rows) == 0:
		return title, "", "尚未查询"
	case a.reading.metered():
		return "累计花费", a.reading.rows[0].Value, ""
	}
	amount, pct := a.reading.totalBalance()
	if amount != "" {
		return title, amount, pct
	}
	if pct != "" {
		return title, pct, ""
	}
	return title, "", "服务未提供总余额，展开查看详情"
}

func (c *canvas) miniQuota(b rect) {
	c.box(b, 0, white)
	label, value, extra := c.balanceText()
	c.text(rect{22, 207, 226, 25}, label, 14, body, left)
	if value == "" {
		c.write(rect{22, 239, 239, 42}, extra, 13, body, left, false, true)
		return
	}
	width := 236
	if extra != "" {
		width -= c.widthOf(extra, -14, true) + 15
	}
	size := c.fitNumber(value, -32, width)
	if size > -18 && extra != "" {
		c.number(rect{119, 207, 143, 25}, extra, -14, blueText, left)
		extra = ""
		size = c.fitNumber(value, -32, 236)
	}
	w := c.widthOf(value, size, true)
	c.number(rect{21, 232, w + 4, 44}, value, size, ink, left)
	if extra != "" {
		c.number(rect{33 + w, 239, 231 - w, 36}, extra, -14, blueText, left)
	}
}
