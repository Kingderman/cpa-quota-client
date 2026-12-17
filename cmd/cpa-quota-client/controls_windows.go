package main

import (
	"fmt"
	"strings"
	"time"
	"unsafe"
)

type kind int

const (
	action kind = iota
	edit
	readout
)

type control struct {
	page   page
	kind   kind
	label  string
	bounds rect
}

const (
	idHome = 100 + iota
	idPrices
	idSettings
	idFloat
	idMode
	idMore
	idSync
	idOrderNewest
	idOrderPriceAsc
	idOrderPriceDesc
	idFilter
	idPriceCurrency
	idPrev
	idNext
	idPriceBack
	idTierPrev
	idTierNext
	idPriceInfo
	idURL
	idKey
	idRemember
	idFollow
	idStartup
	idMotionAuto
	idMotionOn
	idMotionOff
	idCloseAsk
	idCloseTray
	idCloseExit
	idBack
	idSave
	idUpdateStatus
	idUpdateGitHub
	idUpdateGitee
	idCheckUpdate
	idQuery
	idQuotaPercent
	idQuotaAmount
	idVoucher
	idBankedRedeem
	idSessionPick
	idStats
	idSpeed
	idCache
	idMetricBack
	idContextTab
	idSpeedTab
	idCacheTab
	idRange20
	idRange60
	idTrend
	idBreakdown
	idSessionPrev
	idSessionNext
	idSessionBack
	idSessionExpand
	idSessionRow
	idQuota     = idSessionRow + expandedRows
	idPriceStar = idQuota + 1
	idPriceRow  = idPriceStar + priceRows
	idEnd       = idPriceRow + priceRows
	// 票面读数与操作共用一个原生按钮和一个可访问名称。
	idBankedStatus = idBankedRedeem
)

var controls = func() [idEnd]control {
	c := [idEnd]control{
		idHome:           {allPages, action, "概览", rect{290, 16, 88, controlHeight}},
		idPrices:         {allPages, action, "价目表", rect{378, 16, 88, controlHeight}},
		idSettings:       {allPages, action, "设置", rect{466, 16, 88, controlHeight}},
		idFloat:          {allPages, action, "打开悬浮窗", rect{782, 16, 36, controlHeight}},
		idMode:           {overview, action, "切换到小窗", rect{738, 16, 36, controlHeight}},
		idMore:           {overview, action, "更多操作", rect{298, 8, 36, controlHeight}},
		idSessionPick:    {overview, action, "切换会话", rect{19, 454, 245, 64}},
		idMotionAuto:     {settings, action, "跟随系统", rect{460, 280, 111, controlHeight}},
		idMotionOn:       {settings, action, "流畅", rect{571, 280, 111, controlHeight}},
		idMotionOff:      {settings, action, "关闭", rect{682, 280, 111, controlHeight}},
		idQuery:          {overview, action, "查询额度", rect{690, 84, 122, controlHeight}},
		idQuotaPercent:   {overview, action, "百分比", rect{179, 84, 85, controlHeight}},
		idQuotaAmount:    {overview, action, "金额", rect{264, 84, 85, controlHeight}},
		idVoucher:        {overview, action, "代金券", rect{478, 238, 132, controlHeight}},
		idBankedRedeem:   {overview, action, bankedTitle, rect{622, 238, 190, controlHeight}},
		idSync:           {prices, action, "同步价格", rect{688, 97, 130, controlHeight}},
		idOrderNewest:    {prices, action, "最新优先", rect{226, 97, 90, controlHeight}},
		idOrderPriceAsc:  {prices, action, "输入价升序", rect{316, 97, 90, controlHeight}},
		idOrderPriceDesc: {prices, action, "输入价降序", rect{406, 97, 90, controlHeight}},
		idFilter:         {prices, edit, "", rect{545, 104, 116, 22}},
		idPriceCurrency:  {prices, action, "切换人民币", rect{326, 96, 111, 38}},
		idPrev:           {prices, action, "上一页", rect{620, 486, 80, 32}},
		idNext:           {prices, action, "下一页", rect{713, 486, 80, 32}},
		idPriceBack:      {prices, action, "返回价目表", rect{26, 86, 118, controlHeight}},
		idTierPrev:       {prices, action, "上一档", rect{626, 86, 91, 36}},
		idTierNext:       {prices, action, "下一档", rect{727, 86, 91, 36}},
		idPriceInfo:      {prices, readout, "价格详情", rect{26, 136, 792, 410}},
		idURL:            {settings, edit, "", rect{63, 174, 323, 22}},
		idKey:            {settings, edit, "", rect{63, 263, 323, 22}},
		idRemember:       {settings, action, "记住插件 Key", rect{37, 336, 364, 56}},
		idFollow:         {settings, action, "跟随 ChatGPT", rect{448, 134, 346, 54}},
		idStartup:        {settings, action, "登录时自动启动", rect{448, 188, 346, 54}},
		idCloseAsk:       {settings, action, "每次询问", rect{460, 359, 111, controlHeight}},
		idCloseTray:      {settings, action, "最小化到托盘", rect{571, 359, 111, controlHeight}},
		idCloseExit:      {settings, action, "完全退出", rect{682, 359, 111, controlHeight}},
		idBack:           {settings, action, "取消", rect{572, 446, 96, controlHeight}},
		idSave:           {settings, action, "保存设置", rect{678, 446, 116, controlHeight}},
		idUpdateStatus:   {settings, readout, "版本与更新状态", rect{26, 521, 388, 40}},
		idUpdateGitHub:   {settings, action, updateSources[0].Label(), rect{468, 523, 107, controlHeight}},
		idUpdateGitee:    {settings, action, updateSources[1].Label(), rect{575, 523, 107, controlHeight}},
		idCheckUpdate:    {settings, action, "检查更新", rect{700, 523, 118, controlHeight}},
		idStats:          {overview, action, "上下文占用", rect{722, 404, 100, controlHeight}},
		idSpeed:          {overview, action, "输出速度", rect{279, 454, 314, 64}},
		idCache:          {overview, action, "缓存命中率", rect{602, 454, 222, 64}},
		idMetricBack:     {overview, action, "返回", rect{26, 83, 79, controlHeight}},
		idContextTab:     {overview, action, "上下文占用", rect{479, 83, 113, controlHeight}},
		idSpeedTab:       {overview, action, "输出速度", rect{592, 83, 113, controlHeight}},
		idCacheTab:       {overview, action, "缓存命中率", rect{705, 83, 113, controlHeight}},
		idRange20:        {overview, action, "近 20 次", rect{627, 240, 84, controlHeight}},
		idRange60:        {overview, action, "近 60 次", rect{711, 240, 84, controlHeight}},
		idTrend:          {overview, action, "历史折线图", rect{38, 282, 768, 230}},
		idBreakdown:      {overview, readout, "上下文构成", rect{26, 133, 792, 394}},
		idSessionPrev:    {overview, action, "上一页会话", rect{668, 75, 31, 29}},
		idSessionNext:    {overview, action, "下一页会话", rect{787, 75, 31, 29}},
		idSessionBack:    {overview, action, "全部会话", rect{626, 404, 88, controlHeight}},
		idSessionExpand:  {overview, action, "展开", rect{574, 75, 80, 29}},
		idQuota:          {overview, readout, "可用额度", rect{26, 356, 792, 154}},
	}
	for i := 0; i < expandedRows; i++ {
		c[idSessionRow+i] = control{overview, action, "", rect{33, 143 + 31*i, 778, 31}}
	}
	for i := 0; i < priceRows; i++ {
		// 星标固定在 x=71，与页脚首个数字对齐；档位按钮紧接星标点击区。
		c[idPriceStar+i] = control{prices, action, "", rect{53, 203 + i*46, 36, 38}}
		c[idPriceRow+i] = control{prices, action, "", rect{89, 199 + i*46, 725, 46}}
	}
	return c
}()

func (a *desktop) shown(id int) bool {
	spec := controls[id]
	if a.mini() {
		switch id {
		case idSpeed, idCache, idSessionPick, idMore, idMode, idFloat, idQuery, idQuota:
			return true
		}
		return false
	}
	if id == idMore {
		return false
	}
	if spec.page != allPages && spec.page != a.page {
		return false
	}
	if spec.page == prices {
		if p, ok := a.catalog.selectedPrice(); ok {
			return id == idPriceBack || id == idPriceInfo || id == idPriceCurrency || (p.ContextMode != "" && (id == idTierPrev || id == idTierNext))
		}
		if id == idPriceCurrency || (id >= idPriceBack && id <= idPriceInfo) {
			return false
		}
	}
	if spec.page == overview && a.inspect != nil {
		switch id {
		case idMetricBack, idContextTab, idSpeedTab, idCacheTab:
			return true
		case idRange20, idRange60, idTrend:
			return a.inspect.tab != idContextTab
		case idBreakdown:
			return a.inspect.tab == idContextTab
		}
		return false
	}
	switch {
	case id >= idMetricBack && id <= idBreakdown:
		return false
	case id == idQuotaPercent || id == idQuotaAmount:
		return !a.fullList() && a.configured() && a.reading.tiered()
	case id == idQuota || id == idQuery:
		return !a.fullList()
	case id == idBankedRedeem:
		return a.configured() && !a.fullList()
	case id == idVoucher:
		return a.configured() && !a.fullList() && (a.vouchers.status.Revision != "" || a.vouchers.message != "" || a.vouchers.notice != "" || a.banked.phase == voucherRedeem)
	case id == idSessionExpand:
		return a.listing() && len(a.sessions) > sessionRows
	case id >= idStats && id <= idCache:
		return !a.listing()
	case id == idSessionPrev || id == idSessionNext:
		return a.listing() && a.sessionPages() > 1
	case id == idSessionBack:
		return a.selectedID != ""
	case isSessionRow(id):
		_, ok := a.sessionAt(id - idSessionRow)
		return a.listing() && ok
	case id == idPrev || id == idNext:
		return a.catalog.pages() > 1 && !a.pricesLoading()
	case id == idFilter || isCatalogOrder(id):
		return len(a.catalog.items) > 0
	case isPriceStar(id):
		row := id - idPriceStar
		return !a.pricesLoading() && a.catalog.modelSpan(row).first == row
	case id >= idPriceRow:
		_, ok := a.catalog.at(id - idPriceRow)
		return ok && !a.pricesLoading()
	}
	return true
}

func (a *desktop) enabled(id int) bool {
	switch id {
	case idSessionPick:
		return len(a.sessions) > 0 || a.recent != nil
	case idTrend:
		return a.inspect != nil && a.inspect.count() != 0
	case idSessionPrev:
		return a.sessionPage > 0
	case idSessionNext:
		return a.sessionPage+1 < a.sessionPages()
	case idQuery:
		// 手动刷新可接管对应的启动查询，但不能重复提交或打断正在兑换的重置卡。
		return a.request.cancel == nil && !a.banked.writePending() && !a.banked.confirming
	case idBankedRedeem:
		return !a.quotaLoading() && !a.banked.pending() && !a.banked.confirming && a.banked.status.CanRedeem()
	case idVoucher:
		return !a.quotaLoading() && !a.banked.pending() && !a.banked.confirming && len(a.vouchers.status.Items) > 0
	case idSync:
		return a.request.cancel == nil
	case idFilter, idOrderNewest, idOrderPriceAsc, idOrderPriceDesc:
		return !a.pricesLoading()
	case idPrev:
		return a.catalog.index > 0
	case idNext:
		return a.catalog.index+1 < a.catalog.pages()
	case idTierPrev:
		return a.catalog.canStep(-1)
	case idTierNext:
		return a.catalog.canStep(1)
	case idCheckUpdate, idUpdateGitHub, idUpdateGitee:
		return !a.updateBusy()
	case idStartup:
		return a.startupKnown
	}
	return true
}

func (a *desktop) label(id int) string {
	if g := a.segments(id); g.first != 0 {
		state := "未选中"
		if id == g.selected {
			state = "已选中"
		}
		return g.name + "，" + controls[id].label + "，" + state
	}
	switch {
	case id == idMode && a.mini():
		return "展开详情"
	case id == idSessionPick:
		if !a.mini() && a.listing() {
			return fmt.Sprintf("全部会话，%d 个运行中，切换会话", len(a.sessions))
		}
		if s, ok := a.currentTask(); ok {
			action := "切换会话"
			if len(a.sessions) <= 1 {
				action = "会话菜单"
			}
			return sessionIdentity(s, len(a.sessions) == 0) + action
		}
		return "等待 Codex 会话"
	case id == idQuery && !a.configured():
		return "连接服务"
	case id == idQuery && !a.mini() && !a.quotaLoading() && !a.reading.updated.IsZero():
		return "刷新额度"
	case id == idFloat && a.floatVisible():
		return "关闭悬浮窗"
	case id == idSessionExpand && a.fullList():
		return "收起"
	case id == idUpdateStatus:
		version, status := a.updateCaption()
		return version + "，" + status
	case id == idCheckUpdate && a.updateBusy():
		return "请稍候…"
	case id == idQuery && a.quotaLoading():
		return "查询中…"
	case id == idBankedRedeem:
		return a.bankedCaption()
	case id == idVoucher:
		return a.voucherCaption()
	case id == idSync && a.pricesLoading():
		return "同步中…"
	case id >= idRemember && id <= idStartup:
		state := "关闭"
		if a.checks[id-idRemember] {
			state = "开启"
		}
		return controls[id].label + "，" + state
	case id == idPriceCurrency && a.showRMB:
		return "显示原币种"
	case isPriceStar(id):
		if p, ok := a.catalog.at(id - idPriceStar); ok {
			if a.catalogPrefs.isFavorite(p.Model) {
				return "取消收藏 " + p.Model + "，已置顶"
			}
			return "收藏并置顶 " + p.Model
		}
		return ""
	case id == idPriceInfo:
		if p, ok := a.catalog.selectedPrice(); ok {
			return priceDetails(p, a.showRMB)
		}
		return ""
	case id >= idPriceRow:
		if p, ok := a.catalog.at(id - idPriceRow); ok {
			return a.catalog.priceSummary(p, a.showRMB)
		}
		return ""
	case id == idQuota && a.mini():
		title, value, extra := a.balanceText()
		return strings.TrimSpace(title + " " + value + " " + extra)
	case id == idQuota:
		if a.quotaLoading() {
			return "正在查询额度"
		}
		if a.banked.phase == bankedRecheck {
			return "正在刷新额度"
		}
		rows, status := a.reading.displayed(a.quotaAmounts)
		performance := a.reading.performance.description()
		if a.reading.totalOnly() {
			label, value, extra := a.balanceText()
			balance := strings.TrimSpace(label+" "+value+" "+extra) + "。"
			if a.reading.totalLimit != "" {
				balance += "总额度 " + a.reading.totalLimit + "，已占用 " + a.reading.occupied + "。"
			}
			return balance + performance
		}
		if status != "" {
			if performance != "" {
				return strings.TrimSuffix(status, "。") + "。" + performance
			}
			return status
		}
		if len(rows) == 0 {
			return "尚未查询额度"
		}
		var b strings.Builder
		for _, row := range rows {
			fmt.Fprintf(&b, "%s %s。", row.Label, row.Value)
		}
		return b.String() + performance
	case id >= idStats && id <= idCache:
		if item, ok := a.currentTask(); ok {
			m := metrics(item.Snapshot)[id-idStats]
			if id == idStats {
				return "会话详情，" + sessionIdentity(item, len(a.sessions) == 0) + m.title + " " + m.display()
			}
			if id == idSpeed && a.fast.card {
				m.title += "，已发送 Fast 请求，"
			}
			return sessionIdentity(item, len(a.sessions) == 0) + m.title + " " + m.display() + "。查看详情"
		}
		return controls[id].label + "，" + a.sessionStatus
	case id == idTrend || id == idBreakdown:
		return a.inspect.description()
	case isSessionRow(id):
		if item, ok := a.sessionAt(id - idSessionRow); ok {
			if a.fast.rows[id-idSessionRow] {
				return sessionLabel(item, false) + "已发送 Fast 请求。"
			}
			return sessionLabel(item, false)
		}
		return ""
	}
	return controls[id].label
}

func (a *desktop) updateControl(id int) {
	h := a.handles[id]
	if controls[id].kind != edit {
		label := a.label(id)
		setText(h, label)
		a.updateTip(id, label)
		invalidate(h)
	}
	setEnabled(h, a.enabled(id))
}

func (a *desktop) refresh() {
	a.syncControls(idHome, idEnd)
}

func (a *desktop) syncControls(start, end int) {
	resized := a.resizeForView()
	a.syncFastMotion(time.Now())
	a.syncBalance(a.panelVisible())
	wasLoading := a.loading
	a.loading = true
	defer func() { a.loading = wasLoading }()
	before, _, _ := getFocus.Call()
	focused := a.fromHandle(before)
	for id := start; id < end; id++ {
		if !a.shown(id) {
			showWindow.Call(a.handles[id], swHide)
			// 隐藏控件仍能通过原生辅助功能读取名称。切页、末页、筛选和
			// 空表不应留有不可见的旧读数。编辑框的草稿由页面切换单独管理。
			if controls[id].kind == readout || id >= idPriceStar || isSessionRow(id) ||
				(id >= idStats && id <= idCache) || id == idTrend || id == idSessionPick || id == idBankedStatus || id == idVoucher {
				setText(a.handles[id], "")
			}
			continue
		}
		if _, variable := miniBounds[id]; resized || variable || id >= idSessionPrev && id < idQuota || isPriceStar(id) || id == idPriceCurrency {
			r := a.controlBounds(id)
			x, y := a.px(r.x), a.px(r.y)
			setWindowPos.Call(a.handles[id], 0, uintptr(x), uintptr(y), uintptr(a.px(r.x+r.w)-x), uintptr(a.px(r.y+r.h)-y), 0x14)
		}
		a.updateControl(id)
		showWindow.Call(a.handles[id], swShowNoActivate)
	}
	// 任务结束、分页或收起可能隐藏当前控件。把焦点落到可见的本地操作，
	// 避免用户下一次按 Enter 时意外触发远程查询。
	if focused >= start && focused < end && (!a.shown(focused) || !a.enabled(focused)) {
		target := idHome
		if a.mini() {
			target = idMode
		} else if a.shown(idSessionRow) {
			target = idSessionRow
		} else if a.shown(idSessionBack) {
			target = idSessionBack
		} else if a.page == prices {
			target = idPrices
		}
		a.focus(target)
	}
	if resized {
		a.revealOverview()
	}
	invalidate(a.hwnd)
}

func (a *desktop) focus(id int) {
	if a.hwnd == 0 {
		return
	}
	if visible, _, _ := isWindowVisible.Call(a.hwnd); visible != 0 && a.shown(id) && a.enabled(id) {
		setFocus.Call(a.handles[id])
	}
}

func (a *desktop) fromHandle(h uintptr) int {
	if h != 0 {
		for id := idHome; id < idEnd; id++ {
			if a.handles[id] == h {
				return id
			}
		}
	}
	return 0
}

func (a *desktop) isButton(h uintptr) bool {
	id := a.fromHandle(h)
	return id != 0 && controls[id].kind == action && a.enabled(id)
}

// Owner-draw 按钮保留原生 Tab、空格、鼠标捕获及辅助功能名称；Enter 仅触发聚焦按钮。
// 在价格搜索框中按 Enter 不联网。
func (a *desktop) intercept(m winMsg) bool {
	if a.motion != nil && a.motion.entrance.w > 0 && (m.Message == wmLButtonDown || m.Message == wmKeyDown) {
		dismiss := a.motion.reset != nil && m.Message == wmKeyDown && m.WParam == 27
		a.stopMetricMotion()
		if dismiss {
			return true // Esc 只跳过动效，其他按钮仍然可操作。
		}
	}
	switch m.Message {
	case wmMouseMove:
		a.balancePointer(m.Window, m.LParam)
		if a.motion != nil && a.motion.reset == nil && a.fromHandle(m.Window) >= idQuery {
			return false
		}
		if !a.isButton(m.Window) {
			return false
		}
		id := a.fromHandle(m.Window)
		if id == idTrend && a.shown(idTrend) {
			a.chartPointer(m.LParam, false)
		}
		if a.hover != id {
			invalidate(a.handles[a.hover])
			if a.mini() && (id == idQuery || a.hover == idQuery) {
				invalidate(a.handles[idQuota])
			}
			a.hover = id
			invalidate(m.Window)
			tr := mouseTrack{Window: m.Window, Flags: 2}
			tr.Size = uint32(unsafe.Sizeof(tr))
			trackMouseEvent.Call(uintptr(unsafe.Pointer(&tr)))
		}
	case wmMouseLeave:
		if m.Window == a.hwnd || m.Window == a.handles[idQuota] {
			a.overBalance = false
		}
		if m.Window == a.handles[idTrend] && a.shown(idTrend) && !a.inspect.locked {
			a.inspect.cursor = -1
			a.updateControl(idTrend)
		}
		if m.Window == a.handles[a.hover] {
			if a.mini() && a.hover == idQuery {
				invalidate(a.handles[idQuota])
			}
			a.hover = 0
			invalidate(m.Window)
		}
	case wmLButtonDown:
		a.keyboard = false
		if a.motion != nil {
			id := a.fromHandle(m.Window)
			if id == idQuery || id == idQuotaPercent || id == idQuotaAmount || id == idBankedRedeem || id == idVoucher || id == idTrend || id == idRange20 || id == idRange60 {
				// 不将点击交给尚未落位的查询按钮或图表。
				a.stopMetricMotion()
				return true
			}
		}
		if m.Window == a.handles[idTrend] && a.shown(idTrend) {
			a.chartPointer(m.LParam, true)
		}
	case wmKeyDown:
		a.keyboard = true
		if a.motion != nil && m.WParam != 27 && m.WParam != 13 && m.WParam != 32 {
			a.stopMetricMotion()
		}
		id := a.fromHandle(m.Window)
		if a.stepSegment(id, m.WParam) {
			return true
		}
		if a.shown(idTrend) && a.moveCursor(m.WParam) {
			return true
		}
		// 长按 Enter 保存设置后，不得把连发的按键应用到下一页的查询按钮。
		if (m.WParam == 13 || m.WParam == 27) && m.LParam&(1<<30) != 0 {
			return true
		}
		switch m.WParam {
		case 13:
			id := a.fromHandle(m.Window)
			if a.isButton(m.Window) {
				a.command(id, 0)
			} else if id != idFilter {
				a.command(1, 0)
			}
			return true
		case 27:
			a.command(2, 0)
			return true
		case 33, 34:
			if m.WParam == 33 {
				return a.pageBy(-1)
			}
			return a.pageBy(1)
		case 'M':
			if ctrl, _, _ := getKeyState.Call(17); ctrl&0x8000 != 0 && a.shown(idMode) && m.LParam&(1<<30) == 0 {
				a.command(idMode, 0)
				return true
			}
		case 'F':
			if ctrl, _, _ := getKeyState.Call(17); a.page == prices && ctrl&0x8000 != 0 && a.shown(idFilter) {
				a.focus(idFilter)
				sendMessage.Call(a.handles[idFilter], 0x00b1, 0, ^uintptr(0)) // EM_SETSEL
				return true
			}
		}
	}
	return false
}
