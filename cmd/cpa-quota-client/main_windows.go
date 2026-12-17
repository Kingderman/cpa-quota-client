package main

import (
	"context"
	"errors"
	"os"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"github.com/Kingderman/cpa-quota-client/internal/clientupdate"
	"github.com/Kingderman/cpa-quota-client/internal/codexstats"
	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
	"github.com/Kingderman/cpa-quota-client/internal/quotafollow"
	"golang.org/x/sys/windows"
)

const (
	title            = "CPA 额度助手"
	className        = "CPAQuotaClientWindow.v1"
	maxURL           = 2048
	maxKey           = 512
	followTimer      = 1
	statsTimer       = 2
	metricTimer      = 3
	priceTimer       = 4
	fastTimer        = 5
	uiTimer          = 6
	balanceTimer     = 7
	wmAppUpdate      = 0x8000 + 20
	wmAppUpdateReady = 0x8000 + 21
)

type reply struct {
	id          uint64
	startup     startupRefresh
	data        quotaclient.Result
	items       []quotaclient.Price
	performance *performanceReading
	vouchers    *quotaclient.Vouchers
	err         error
}

func (r reply) post(hwnd uintptr, answers chan<- reply, done <-chan struct{}) {
	select {
	case answers <- r:
		postMessage.Call(hwnd, wmAppResult, 0, 0)
	case <-done:
	}
}

// 除只用于投递的通道和一次只在一个后台任务中使用的 Reader，窗口状态均由消息线程独占。
type desktop struct {
	hwnd, instance            uintptr
	dpi                       int
	fonts                     map[fontKey]uintptr
	handles                   [idEnd]uintptr
	tips                      buttonTips
	hover                     int
	keyboard, loading         bool
	page, returnPage          page
	reading                   panelReading
	quotaAmounts, overBalance bool
	balanceEpoch              time.Time
	balancePhase              float64
	compact, narrow           bool
	miniOffset                [2]int32
	motionMode, motionDraft   int
	transitions               map[int]transition
	saveQuotaAmounts          func(bool) error
	catalog                   catalog
	catalogPrefs              catalogPreferences
	catalogPrefsPath          string
	catalogPrefsNotice        string
	showRMB                   bool // 价目表的本次运行显示偏好，不改变原始报价。
	provider                  quotaclient.PriceProvider
	hint                      string
	hintFailed                bool

	cfg                                     quotaclient.Settings
	remembered, startupKnown, startupBefore bool
	draftURL                                string
	checks                                  [3]bool
	following, hostKnown, lastRunning       bool
	closeDraft                              closeChoice
	settingsIO                              settingsIO

	request, performanceRequest         queryGate
	startupQuota, startupPrices         queryGate
	startupFetched, startupQuotaDetails bool
	recheckOnResume                     bool
	answers                             chan reply
	banked                              bankedResetUI
	vouchers                            voucherUI
	reader                              *codexstats.Reader
	sessionBoard
	tray    trayState
	float   floatWindow
	inspect *metricView
	motion  *metricMotion
	fastStatus
	fast         fastMotion
	isFast       func(codexstats.Session, time.Time) bool
	priceMotion  *priceMotion
	updates      chan sessionSample
	epoch        uint64
	sampling     bool
	done         chan struct{}
	updateSource clientupdate.Source
	checkRelease func(context.Context, string, clientupdate.Source) (*clientupdate.Release, error)
	update       updateUI
	updateReady  windows.Handle
}

var app *desktop

func newDesktop(dpi int) *desktop {
	return &desktop{
		dpi: dpi, page: allPages, fonts: make(map[fontKey]uintptr),
		provider: quotaclient.HTTPPriceProvider{}, answers: make(chan reply, 4),
		banked:  bankedResetUI{answers: make(chan bankedResetReply, 1)},
		updates: make(chan sessionSample, 1), done: make(chan struct{}),
		updateSource: clientupdate.GitHub, checkRelease: clientupdate.Check,
		settingsIO: settingsIO{
			readStartup: quotafollow.StartupEnabled, writeStartup: quotafollow.SetStartup,
			saveConnection: quotaclient.SaveSettings, saveUpdateSource: quotaclient.SaveUpdateSource,
			saveCompact: quotaclient.SaveCompact, saveMotion: quotaclient.SaveMotion,
		},
	}
}

func main() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if len(os.Args) > 1 && os.Args[1] == "--apply-staged-update" {
		runUpdateHelper(os.Args[2:])
		return
	}
	follow := len(os.Args) == 2 && os.Args[1] == "--follow-chatgpt"
	restart := parseUpdateRestart(os.Args[1:])
	if restart == nil && len(os.Args) > 1 && os.Args[1] == "--update-restarted" {
		return
	}
	if restart != nil {
		follow = restart.follow
		defer windows.CloseHandle(restart.ready)
		defer windows.CloseHandle(restart.helper)
	} else if len(os.Args) != 1 && !follow {
		// 不回显传入参数；不从命令行读取访问密钥。
		popup(usageNotice)
		return
	}
	if restart == nil && updateInProgress() {
		if !follow {
			popup(updatingNotice)
		}
		return
	}

	// 同一登录会话只运行一份；双击可找回跟随模式下的隐藏窗口。
	mu, err := windows.CreateMutex(nil, false, wide(`Local\CPAQuotaClient.Instance.v1`))
	if mu != 0 {
		defer windows.CloseHandle(mu)
	}
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		if !follow {
			revealExisting()
		}
		return
	}
	if err != nil {
		popup(instanceNotice)
		return
	}
	// 关闭检查和创建实例锁之间的很小竞态窗口。
	if restart == nil && updateInProgress() {
		return
	}

	dpi := desktopDPI()
	token, ok := startGraphics()
	if !ok {
		popup(graphicsNotice)
		return
	}
	defer stopGraphics.Call(token)
	app = newDesktop(dpi)
	app.compact, app.motionMode = quotaclient.LoadAppearance()
	defer app.freeFonts()
	if !app.create() {
		popup(windowNotice)
		return
	}
	app.tray.defaultClose = loadCloseChoice()
	app.updateSource = clientupdate.Source(quotaclient.LoadUpdateSource())
	app.quotaAmounts = quotaclient.LoadQuotaDisplayAmounts()
	app.saveQuotaAmounts = quotaclient.SaveQuotaDisplayAmounts
	if path, err := catalogPreferencesPath(); err == nil {
		app.restoreCatalogPreferences(path)
	} else {
		app.catalogPrefsNotice = catalogReadWarning
	}
	cfg, err := quotaclient.LoadSettings()
	if err == nil {
		app.cfg = cfg
		app.remembered = cfg.APIKey != ""
	} else {
		app.reading.status = "无法读取已保存的设置，请重新设置。"
	}
	app.initFastStatus()
	app.changePage(overview, "")
	app.ensureTray()
	app.setFollow(follow)
	app.restoreFloat()
	if timer, _, _ := setTimer.Call(app.hwnd, statsTimer, 3000, 0); timer == 0 {
		app.note("无法启动本机统计定时器，切回概览时更新。")
	}
	app.sample()
	if restart != nil {
		app.updateReady = restart.ready
		if restart.restored {
			app.update.text = "更新未完成，仍在使用旧版。"
		}
		// 由实际消息循环确认，不用 Process.Start 或进程仍存活代替就绪。
		postMessage.Call(app.hwnd, wmAppUpdateReady, 0, 0)
		restart.cleanAfterHelperExit()
	} else {
		app.fetchStartup()
		app.checkStartupUpdate()
	}

	var msg winMsg
	for {
		r, _, _ := getMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		if app.intercept(msg) {
			continue
		}
		handled, _, _ := isDialogMessage.Call(app.hwnd, uintptr(unsafe.Pointer(&msg)))
		if handled == 0 {
			translateMessage.Call(uintptr(unsafe.Pointer(&msg)))
			dispatchMessage.Call(uintptr(unsafe.Pointer(&msg)))
		}
	}
	// GetMessage 出错或收到额外的 WM_QUIT 时同样清理托盘与悬浮窗。
	if !app.tray.disposed {
		destroyWindow.Call(app.hwnd)
	}
}

func revealExisting() {
	// Mutex 可能刚刚由对方创建而窗口尚未注册。仅手动启动时等待一下。
	for i := 0; i < 40; i++ {
		h, _, _ := findWindow.Call(uintptr(unsafe.Pointer(wide(className))), 0)
		if h != 0 {
			postMessage.Call(h, wmAppReveal, 0, 0)
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	popup(waitNotice)
}

func windowProc(h uintptr, m uint32, w, l uintptr) uintptr {
	a := app
	if m == taskbarCreated && m != 0 {
		a.restoreTray()
		return 0
	}
	switch m {
	case wmPaint:
		a.paint(h)
		return 0
	case wmEraseBkgnd:
		return 1 // 一次性拷贝内存位图；系统擦背景会使更新闪烁。
	case wmDrawItem:
		return a.ownerDraw(l)
	case wmCtlColorEdit:
		setTextColor.Call(w, ink.bgr())
		setBkColor.Call(w, white.bgr())
		brush, _, _ := getStockObject.Call(0)
		return brush
	case wmSetCursor:
		if a.isButton(w) {
			cursor, _, _ := loadCursor.Call(0, 32649) // IDC_HAND
			setCursor.Call(cursor)
			return 1
		}
	case wmCommand:
		if !a.loading {
			a.command(int(w&0xffff), int((w>>16)&0xffff))
		}
		return 0
	case wmAppResult:
		a.collect()
		return 0
	case wmAppBankedReset:
		a.collectBankedReset()
		return 0
	case wmAppUpdate:
		a.collectUpdate()
		return 0
	case wmAppFastStatus:
		a.collectFastStatus()
		return 0
	case wmAppUpdateReady:
		if a.updateReady != 0 && h == a.hwnd {
			_ = windows.SetEvent(a.updateReady)
			a.updateReady = 0
			// 先完成更新器握手，再加载余额和价目表；不要再次检查更新。
			a.fetchStartup()
		}
		return 0
	case wmAppStats:
		select {
		case s := <-a.updates:
			a.sampling = false
			if a.shouldSample() {
				if s.epoch == a.epoch {
					a.acceptSessions(s)
				} else {
					// 返回概览时，离开前的采样已过时。仍只允许一个后台 Reader。
					a.sample()
				}
			}
		default:
		}
		return 0
	case 0x0018: // WM_SHOWWINDOW
		if w != 0 && a.update.startup.release != nil {
			postMessage.Call(h, wmAppUpdate, 0, 0)
		}
		if w == 0 {
			if !a.floatVisible() {
				a.pauseFastStatus()
			}
			a.stopMetricMotion()
			a.stopPriceMotion()
			a.stopUI()
		}
		a.animateFast(time.Now(), w != 0, false)
		a.syncBalance(w != 0)
	case 0x001a: // WM_SETTINGCHANGE
		if !a.animateUI() {
			a.stopMetricMotion()
			a.stopPriceMotion()
			a.stopUI()
		}
		a.syncFastMotion(time.Now())
		a.syncBalance(a.panelVisible())
	case wmSize:
		a.stopUI()
		a.stopMetricMotion()
		a.stopPriceMotion()
		a.animateFast(time.Now(), w != 1 && a.panelVisible(), false)
		a.syncBalance(w != 1 && a.panelVisible())
		if w == 1 { // SIZE_MINIMIZED
			if !a.floatVisible() {
				a.pauseFastStatus()
			}
			a.epoch++
		} else if h == a.hwnd {
			if a.update.startup.release != nil {
				postMessage.Call(h, wmAppUpdate, 0, 0)
			}
			a.sample()
		}
	case wmAppReveal:
		if !a.tray.asking && !a.update.startup.prompting && !a.banked.confirming {
			a.setFollow(false)
			a.checks[idFollow-idRemember] = false
		}
		a.revealMain()
		return 0
	case wmTray:
		a.trayEvent(w, l)
		return 0
	case wmTimer:
		switch w {
		case uiTimer:
			a.tickUI(time.Now())
		case balanceTimer:
			a.tickBalance(time.Now())
		case metricTimer:
			a.tickMetricMotion(time.Now())
		case priceTimer:
			a.tickPriceMotion(time.Now())
		case fastTimer:
			if a.fast.running {
				a.animateFast(time.Now(), a.panelVisible(), true)
			}
		case followTimer:
			if a.following && !a.tray.asking && !a.update.startup.prompting {
				a.pollHost()
			}
		case statsTimer:
			a.collectFastStatus()
			a.syncFastMotion(time.Now())
			// Also drain a worker result if posting the private message failed.
			a.collectUpdate()
			a.collectBankedReset()
			a.collect()
			if a.tray.wanted && !a.tray.ready {
				a.ensureTray()
			}
			a.sample()
		}
		return 0
	case wmMouseWheel:
		step := -1
		if int16(w>>16) < 0 {
			step = 1
		}
		if a.pageBy(step) {
			return 0
		}
	case wmClose:
		a.requestClose()
		return 0
	case wmQueryEndSession:
		return 1
	case wmEndSession:
		if w != 0 {
			destroyWindow.Call(h)
		}
		return 0
	case wmDestroy:
		a.stopUI()
		a.syncBalance(false)
		a.clearFastStatus()
		a.stopFastMotion()
		a.cancelUpdate()
		a.stopMetricMotion()
		a.stopPriceMotion()
		a.disposeTray()
		a.cancelStartupRefresh()
		a.cancelRequests()
		a.clearBankedReset()
		close(a.done)
		killTimer.Call(h, followTimer)
		killTimer.Call(h, statsTimer)
		postQuitMessage.Call(0)
		return 0
	}
	v, _, _ := defWindowProc.Call(h, uintptr(m), w, l)
	return v
}

func (a *desktop) command(id, code int) {
	if code == enChange {
		switch {
		case id == idURL && a.page == settings:
			// 修改了旧地址再改回也需重新填写 Key。
			if v := readText(a.handles[idURL], maxURL); v != a.draftURL {
				a.draftURL = v
				setText(a.handles[idKey], "")
			}
		case id == idFilter && a.page == prices:
			a.filterCatalog()
			a.refresh()
		}
		return
	}
	if code == enSetFocus || code == enKillFocus {
		invalidate(a.hwnd)
		return
	}
	if code != 0 {
		return
	}
	if a.motion != nil && a.motion.entrance.w > 0 {
		a.stopMetricMotion()
	}
	if a.motion != nil {
		switch id {
		case 1, idQuery, idBankedRedeem, idVoucher:
			// 收起中的曲线区域与查询按钮重叠，不让连续点击发起网络请求。
			return
		case 2, idHome:
			if a.motion.closing {
				return // 连按返回不能继续退到会话列表或退出应用。
			}
		case idStats, idSpeed, idCache, idMetricBack:
			// 保留反向过渡可用的当前帧。
		default:
			a.stopMetricMotion()
		}
	}
	switch id {
	case 1: // IDOK
		if a.page == settings {
			a.apply()
		} else if a.shown(idQuery) && a.enabled(idQuery) {
			if focus, _, _ := getFocus.Call(); focus != 0 && focus == a.handles[idQuery] {
				a.fetch()
			}
		}
		return
	case 2: // IDCANCEL
		switch a.page {
		case settings:
			a.changePage(a.returnPage, "")
		case prices:
			if a.catalog.detail != 0 {
				a.closePriceDetail()
			} else {
				a.changePage(overview, "")
			}
		case overview:
			if a.inspect != nil {
				a.closeMetric()
			} else if !a.mini() && a.selectedID != "" {
				a.backToSessions()
			} else {
				a.requestClose()
			}
		}
		return
	}
	if id < idHome || id >= idEnd || !a.shown(id) || !a.enabled(id) {
		return
	}
	switch id {
	case idMode:
		a.pinMiniTask()
		a.toggleMode()
	case idMore, idSessionPick:
		a.overviewMenu(id)
	case idMotionAuto, idMotionOn, idMotionOff:
		a.slideSegment(id)
		a.motionDraft = id - idMotionAuto
		a.syncControls(idMotionAuto, idMotionOff+1)
	case idHome, idPrices, idSettings:
		if id == idPrices && a.page == prices && a.catalog.detail != 0 {
			a.closePriceDetail()
			return
		}
		if id == idHome && a.inspect != nil {
			a.closeMetric()
			return
		}
		if id == idHome && a.page == overview && a.selectedID != "" {
			a.backToSessions()
			return
		}
		a.changePage(page(id-idHome), "")
	case idQuery, idSync:
		a.fetch()
	case idBankedRedeem:
		a.redeemBankedReset()
	case idVoucher:
		a.redeemVoucher()
	case idQuotaPercent, idQuotaAmount:
		next := id == idQuotaAmount
		if next != a.quotaAmounts {
			a.slideSegment(id)
			a.quotaAmounts = next
			if a.saveQuotaAmounts != nil {
				if err := a.saveQuotaAmounts(next); err != nil {
					a.note("无法保存额度显示偏好，本次切换仍然有效。")
				}
			}
			a.refresh()
		}
	case idOrderNewest, idOrderPriceAsc, idOrderPriceDesc:
		a.selectCatalogOrder(id)
	case idPriceCurrency:
		a.stopPriceMotion()
		a.showRMB = !a.showRMB
		a.refresh()
	case idFloat:
		a.setFloatVisible(!a.floatVisible())
	case idPrev:
		a.turnPage(a.catalog.index - 1)
	case idNext:
		a.turnPage(a.catalog.index + 1)
	case idPriceBack:
		a.closePriceDetail()
	case idTierPrev:
		a.stepPrice(-1)
	case idTierNext:
		a.stepPrice(1)
	case idSessionPrev:
		a.pageBy(-1)
	case idSessionNext:
		a.pageBy(1)
	case idSessionBack:
		a.backToSessions()
	case idSessionExpand:
		a.toggleExpanded()
	case idStats, idSpeed, idCache:
		a.openMetric(idContextTab + id - idStats)
	case idMetricBack:
		a.closeMetric()
	case idContextTab, idSpeedTab, idCacheTab:
		a.slideSegment(id)
		a.openMetric(id)
	case idRange20, idRange60:
		a.slideSegment(id)
		a.inspect.short = id == idRange20
		a.inspect.resetCursor()
		a.updateSessions()
		a.focus(idTrend)
	case idTrend:
		a.togglePoint()
	case idRemember, idFollow, idStartup:
		i := id - idRemember
		a.moveThumb(id, id, float64(boolParam(a.checks[i])), float64(boolParam(!a.checks[i])))
		a.checks[i] = !a.checks[i]
		a.updateControl(id)
	case idCloseAsk, idCloseTray, idCloseExit:
		a.selectCloseChoice(closeOptions[id-idCloseAsk])
	case idSave:
		a.apply()
	case idUpdateGitHub, idUpdateGitee:
		a.selectUpdateSource(id)
	case idCheckUpdate:
		a.startUpdate()
	case idBack:
		a.changePage(a.returnPage, "")
	default:
		if isSessionRow(id) {
			a.openSession(id - idSessionRow)
		} else if isPriceStar(id) {
			a.toggleCatalogStar(id - idPriceStar)
		} else if _, ok := a.catalog.at(id - idPriceRow); ok {
			a.catalog.detail = a.catalog.index*priceRows + id - idPriceRow + 1
			a.startPriceMotion()
			a.refresh()
			a.focus(idPriceBack)
		}
	}
}

func (a *desktop) changePage(next page, hint string) {
	if a.page == next {
		return
	}
	a.stopMetricMotion()
	if a.page != allPages && !a.mini() && !(next == overview && a.compact) {
		a.slideSegment(idHome + int(next))
	} else {
		a.stopUI()
	}
	a.cancelRequests()
	a.loading = true
	prev := a.page
	if prev == prices {
		a.stopPriceMotion()
		a.catalog.detail = 0
	}
	if prev == overview {
		if !a.floatVisible() {
			a.pauseFastStatus()
		}
		a.epoch++
		a.inspect = nil
	}
	a.page = next
	a.hint, a.hintFailed = hint, false
	a.hover = 0
	if next == settings {
		a.returnPage = prev
		a.motionDraft = a.motionMode
		a.closeDraft = a.tray.defaultClose
		a.draftURL = a.cfg.ServerURL
		setText(a.handles[idURL], a.cfg.ServerURL)
		setText(a.handles[idKey], a.cfg.APIKey)
		on, err := a.settingsIO.readStartup()
		a.startupKnown, a.startupBefore = err == nil, on
		a.checks = [3]bool{a.remembered, a.following, a.startupKnown && on}
		if err != nil {
			a.hint, a.hintFailed = "暂时无法读取 Windows 登录自启设置。", true
		}
	} else if prev == settings {
		setText(a.handles[idKey], "")
		a.draftURL = ""
	}
	a.loading = false
	a.refresh()
	if prev != allPages {
		id := idQuery
		if next == settings {
			id = idURL
			if a.cfg.ServerURL != "" && a.cfg.APIKey == "" {
				id = idKey
			}
		} else if next == prices {
			id = idSync
		} else if a.mini() {
			id = idMode
		} else if a.fullList() {
			id = idSessionRow
		}
		a.focus(id)
	}
	if next == overview {
		a.sample()
	}
}

func (a *desktop) apply() {
	cfg := quotaclient.Settings{
		ServerURL: strings.TrimSpace(readText(a.handles[idURL], maxURL)),
		APIKey:    strings.TrimSpace(readText(a.handles[idKey], maxKey)),
	}
	remember := a.checks[0] && cfg.APIKey != ""
	// 仅改应用偏好时不重写 DPAPI。连接为空也能保存退出方式。
	if cfg != a.cfg || remember != a.remembered {
		if err := cfg.Validate(); err != nil {
			a.note(err.Error())
			return
		}
		save := cfg
		if !remember {
			save.APIKey = ""
		}
		if err := a.settingsIO.saveConnection(save); err != nil {
			a.note(err.Error())
			return
		}
		if cfg != a.cfg {
			a.clearRemote()
		}
		a.cfg, a.remembered = cfg, remember
	}
	follow, startup := a.checks[idFollow-idRemember], a.checks[idStartup-idRemember]
	if a.startupKnown && startup != a.startupBefore {
		if err := a.settingsIO.writeStartup(startup); err != nil {
			a.note("无法更新 Windows 登录自启设置，请重试。")
			return
		}
		a.startupBefore = startup
	}
	if a.closeDraft != a.tray.defaultClose {
		if err := a.saveCloseChoice(a.closeDraft); err != nil {
			a.note(err.Error())
			return
		}
	}
	if a.motionDraft != a.motionMode {
		if err := a.settingsIO.saveMotion(a.motionDraft); err != nil {
			a.note(err.Error())
			return
		}
		a.motionMode = a.motionDraft
	}
	a.changePage(a.returnPage, "")
	if follow != a.following {
		a.setFollow(follow)
	}
}

func (a *desktop) note(text string) {
	a.hint, a.hintFailed = text, true
	invalidate(a.hwnd)
}

func (a *desktop) hintColor() color {
	if a.hintFailed {
		return red
	}
	return body
}

func (a *desktop) cancelRequests() {
	a.request.invalidate()
	if !a.startupQuotaDetails {
		a.cancelQuotaDetails()
	}
}

func (a *desktop) cancelQuotaDetails() {
	a.cancelBankedResetRead()
	a.vouchers.read.invalidate()
	if a.performanceRequest.cancel != nil {
		a.performanceRequest.invalidate()
		a.reading.performance = performanceReading{}
	}
}

func (a *desktop) clearRemote() {
	a.recheckOnResume = false
	if a.banked.confirming && a.tray.prompt != 0 {
		endCloseDialog.Call(a.tray.prompt, resetCancel)
	}
	a.clearFastStatus()
	a.stopMetricMotion()
	a.stopPriceMotion()
	a.cancelStartupRefresh()
	a.cancelRequests()
	a.clearBankedReset()
	a.reading = panelReading{}
	a.refreshFloat()
	a.catalog = catalog{}
	setText(a.handles[idFilter], "")
	// 隐藏页的辅助功能名称也不能留下旧密钥对应的读数。
	setText(a.handles[idQuota], "")
	setText(a.handles[idBankedStatus], "")
	setText(a.handles[idVoucher], "")
	setText(a.handles[idPriceInfo], "")
	for id := idPriceStar; id < idEnd; id++ {
		setText(a.handles[id], "")
	}
}

func (a *desktop) configured() bool { return a.cfg.ServerURL != "" && a.cfg.APIKey != "" }

func (a *desktop) fetch() {
	if !a.shown(idQuery) && !a.shown(idSync) {
		return
	}
	if !a.configured() {
		a.changePage(settings, "填写 CPA 地址和插件 Key，保存后即可手动查询。")
		return
	}
	if a.page == overview && (a.banked.writePending() || a.banked.confirming) {
		return
	}
	ctx, id, ok := a.request.begin()
	if !ok {
		return
	}
	if a.page == overview {
		delete(a.transitions, idQuota)
		a.recheckOnResume = false
		a.startupQuota.invalidate()
		a.startupQuotaDetails = false
		a.cancelQuotaDetails()
		a.banked.status, a.banked.message = quotaclient.BankedResetStatus{}, ""
		a.banked.notice = ""
		a.vouchers.clear()
		a.reading.performance = performanceReading{}
	} else {
		a.startupPrices.invalidate()
	}
	a.refresh()
	a.fetchRemote(ctx, id, a.page, manualRefresh)
}

func (a *desktop) fetchRemote(ctx context.Context, id uint64, mode page, startup startupRefresh) {
	cfg, hwnd, provider := a.cfg, a.hwnd, a.provider
	answers, done := a.answers, a.done
	go func() {
		r := reply{id: id, startup: startup}
		if mode == prices {
			r.items, r.err = provider.Fetch(ctx, cfg.ServerURL, cfg.APIKey)
		} else {
			r.data, r.err = quotaclient.Query(ctx, cfg.ServerURL, cfg.APIKey)
		}
		r.post(hwnd, answers, done)
	}()
}

// 额度成功后才追加一次可选查询。独立取消和接收，慢响应不会禁用查询按钮。
func (a *desktop) fetchPerformance() {
	ctx, id, ok := a.performanceRequest.begin()
	if !ok {
		return
	}
	a.reading.performance = performanceReading{status: "正在查询…"}
	cfg, hwnd, answers, done := a.cfg, a.hwnd, a.answers, a.done
	go func() {
		p, err := quotaclient.QueryPerformance(ctx, cfg.ServerURL, cfg.APIKey)
		reading := newPerformanceReading(p, err)
		reply{id: id, performance: &reading}.post(hwnd, answers, done)
	}()
}

func (a *desktop) collect() {
	for {
		select {
		case r := <-a.answers:
			// 每种查询只接收当前一轮的结果。启动查询可以跨页更新对应读数。
			if r.vouchers != nil {
				if a.vouchers.read.finish(r.id) {
					a.vouchers.setStatus(*r.vouchers, r.err)
					a.refresh()
				}
				continue
			}
			if r.performance != nil {
				if a.performanceRequest.finish(r.id) {
					a.reading.performance = *r.performance
					if a.shown(idQuota) {
						a.updateControl(idQuota)
						// 最近请求独立于额度读数，在主窗中单独绘制。
						if !a.mini() {
							invalidate(a.hwnd)
						}
					}
				}
				continue
			}
			switch r.startup {
			case refreshStartupQuota:
				if a.startupQuota.finish(r.id) {
					a.applyRemoteReply(overview, r)
				}
			case refreshStartupPrices:
				if a.startupPrices.finish(r.id) {
					a.applyRemoteReply(prices, r)
				}
			default:
				if a.request.finish(r.id) {
					a.applyRemoteReply(a.page, r)
				}
			}
		default:
			return
		}
	}
}

func (a *desktop) applyRemoteReply(mode page, r reply) {
	if mode == prices {
		if r.err != nil {
			a.catalog = catalog{status: r.err.Error(), unavailable: errors.Is(r.err, quotaclient.ErrPricesUnavailable)}
		} else {
			a.catalog = newCatalog(r.items, time.Now())
		}
		a.filterCatalog()
	} else {
		a.reading = quotaResultReading(r.data, r.err)
		a.refreshFloat()
		if r.err == nil {
			a.playBalance()
			a.startupQuotaDetails = r.startup == refreshStartupQuota
			a.fetchPerformance()
			a.fetchBankedReset()
			a.fetchVouchers()
		}
	}
	a.refresh()
}

func (a *desktop) turnPage(page int) {
	if a.page == prices && a.catalog.detail != 0 {
		a.stepPrice(page - a.catalog.index)
		return
	}
	if a.page != prices || page < 0 || page >= a.catalog.pages() || a.pricesLoading() || page == a.catalog.index {
		return
	}
	a.catalog.index = page
	a.refresh()
}

func (a *desktop) stepPrice(delta int) {
	if !a.catalog.canStep(delta) {
		return
	}
	a.stopPriceMotion()
	a.catalog.detail += delta
	a.catalog.index = (a.catalog.detail - 1) / priceRows
	a.refresh()
}

func (a *desktop) closePriceDetail() {
	a.stopPriceMotion()
	row := (a.catalog.detail - 1) % priceRows
	a.catalog.detail = 0
	a.refresh()
	a.focus(idPriceRow + row)
}

func (a *desktop) panelVisible() bool {
	return a.page == overview && a.mainVisible()
}

func (a *desktop) mainVisible() bool {
	if a.hwnd == 0 {
		return false
	}
	visible, _, _ := isWindowVisible.Call(a.hwnd)
	iconic, _, _ := isIconic.Call(a.hwnd)
	return visible != 0 && iconic == 0
}

func (a *desktop) setFollow(on bool) {
	killTimer.Call(a.hwnd, followTimer)
	a.tray.hidden = false
	a.following, a.hostKnown = on, false
	if !on {
		showWindow.Call(a.hwnd, swShow)
		return
	}
	if ok, _, _ := setTimer.Call(a.hwnd, followTimer, 2500, 0); ok == 0 {
		a.failFollow()
		return
	}
	a.pollHost()
}

func (a *desktop) failFollow() {
	// 故障降级也保留用户手动收起意图。
	if a.tray.hidden && a.tray.ready {
		killTimer.Call(a.hwnd, followTimer)
		a.following, a.hostKnown = false, false
	} else {
		a.setFollow(false)
	}
	a.checks[idFollow-idRemember] = false
	a.note("暂时无法检测 ChatGPT，已改为独立窗口。")
	a.refresh()
}

func (a *desktop) pollHost() {
	running, err := quotafollow.ChatGPTRunning()
	if err != nil {
		a.failFollow()
		return
	}
	a.applyHostState(running)
}

func (a *desktop) applyHostState(running bool) {
	if a.hostKnown && running == a.lastRunning {
		return
	}
	a.hostKnown, a.lastRunning = true, running
	if running {
		if !a.tray.hidden {
			showWindow.Call(a.hwnd, swShowNoActivate)
		}
		a.sample()
		a.recheckAfterHost()
		return
	}
	// Explorer 尚未就绪时不把最后的入口也藏起来。
	if a.tray.ready {
		showWindow.Call(a.hwnd, swHide)
	} else if a.tray.wanted {
		showWindow.Call(a.hwnd, swShowNoActivate)
	}
	pending := a.remembered && (a.banked.writePending() || a.recheckOnResume)
	a.clearRemote()
	a.recheckOnResume = pending
	if !a.remembered {
		a.cfg.APIKey = ""
	}
	a.epoch++
	if !a.floatVisible() {
		a.sessionBoard = sessionBoard{}
	}
	a.inspect = nil
	a.changePage(overview, "")
	a.refresh()
}

// 跟随模式会在隐藏时清空远端数据。恢复同一已记住的连接时，只核对
// 未收完回执的操作。重用启动查询的取消规则，不重发兑换，也不播放成功动效。
func (a *desktop) recheckAfterHost() {
	if !a.recheckOnResume || !a.remembered || !a.configured() || a.tray.disposed {
		return
	}
	if ctx, id, ok := a.startupQuota.begin(); ok {
		a.recheckOnResume = false
		a.vouchers.notice = "上次兑换结果待确认，请核对最新额度"
		a.fetchRemote(ctx, id, overview, refreshStartupQuota)
		a.refresh()
	}
}
