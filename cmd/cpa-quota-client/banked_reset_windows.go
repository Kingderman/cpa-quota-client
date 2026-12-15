package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unsafe"

	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
)

const wmAppBankedReset = 0x8000 + 42

const (
	bankedTitle      = "Banked Reset"
	bankedTitleWidth = 101
	bankedCountWidth = 58
	bankedTextSize   = -13
)

type bankedPhase uint8

const (
	bankedIdle bankedPhase = iota
	bankedRead
	bankedRedeem
	bankedRecheck
)

type bankedResetReply struct {
	id       uint64
	status   quotaclient.BankedResetStatus
	err      error
	quota    quotaclient.Result
	quotaErr error
}

// 状态仅由窗口消息线程持有。查询可以随页面取消，已提交的兑换在原连接上继续收取结果。
type bankedResetUI struct {
	gate       queryGate
	phase      bankedPhase
	status     quotaclient.BankedResetStatus
	message    string
	notice     string
	answers    chan bankedResetReply
	confirming bool
	confirm    func() bool
}

func (b *bankedResetUI) pending() bool { return b.phase != bankedIdle }

func (b *bankedResetUI) writePending() bool {
	return b.phase == bankedRedeem || b.phase == bankedRecheck
}

func (a *desktop) cancelBankedResetRead() {
	if a.banked.phase == bankedRead {
		a.banked.gate.invalidate()
		a.banked.phase = bankedIdle
	}
}

func (a *desktop) clearBankedReset() {
	b := &a.banked
	b.gate.invalidate()
	b.phase = bankedIdle
	b.status, b.message, b.notice = quotaclient.BankedResetStatus{}, "", ""
}

func (a *desktop) startBankedReset(phase bankedPhase, work func(context.Context, quotaclient.Settings) bankedResetReply) {
	b := &a.banked
	ctx, id, ok := b.gate.begin()
	if !ok {
		return
	}
	b.phase = phase
	cfg, hwnd, answers, done := a.cfg, a.hwnd, b.answers, a.done
	go func() {
		result := work(ctx, cfg)
		result.id = id
		select {
		case answers <- result:
			postMessage.Call(hwnd, wmAppBankedReset, 0, 0)
		case <-done:
		}
	}()
}

func queryBankedReset(ctx context.Context, cfg quotaclient.Settings) bankedResetReply {
	status, err := quotaclient.QueryBankedReset(ctx, cfg.ServerURL, cfg.APIKey)
	return bankedResetReply{status: status, err: err}
}

func (a *desktop) fetchBankedReset() {
	a.startBankedReset(bankedRead, queryBankedReset)
}

func (a *desktop) confirmBankedReset() bool {
	if a.banked.confirm != nil {
		return a.banked.confirm()
	}
	const message = "将消耗 1 次重置，恢复本 Key 所有已设限的周期和总额度。\n\n历史账单保留，在途请求完成后仍计入额度。\n\n确认继续吗？"
	const yesNoWarningDefaultNo = 0x0004 | 0x0030 | 0x0100
	id, _, _ := messageBox.Call(a.hwnd, uintptr(unsafe.Pointer(wide(message))),
		uintptr(unsafe.Pointer(wide("确认重置额度"))), yesNoWarningDefaultNo)
	return id == 6 // IDYES
}

func (a *desktop) redeemBankedReset() {
	if !a.shown(idBankedRedeem) || !a.enabled(idBankedRedeem) || a.tray.asking || a.tray.disposed {
		return
	}
	b := &a.banked
	cfg, status, version := a.cfg, b.status, b.gate.id
	b.confirming = true
	confirmed := a.confirmBankedReset()
	b.confirming = false
	// Windows 模态循环可处理后台消息。确认只适用于打开对话框时看到的连接和版本。
	if a.tray.disposed {
		return
	}
	if !confirmed || cfg != a.cfg || status != b.status || version != b.gate.id ||
		!a.shown(idBankedRedeem) || !a.enabled(idBankedRedeem) {
		a.refresh()
		return
	}
	b.message, b.notice = "", ""
	a.startBankedReset(bankedRedeem, func(ctx context.Context, cfg quotaclient.Settings) bankedResetReply {
		value, err := quotaclient.RedeemBankedReset(ctx, cfg.ServerURL, cfg.APIKey, status.Revision)
		return bankedResetReply{status: value, err: err}
	})
	a.refresh()
}

func (a *desktop) refreshAfterBankedReset(confirmed bool) {
	a.startBankedReset(bankedRecheck, func(ctx context.Context, cfg quotaclient.Settings) bankedResetReply {
		var result bankedResetReply
		if confirmed {
			result.quota, result.quotaErr = quotaclient.Query(ctx, cfg.ServerURL, cfg.APIKey)
			return result
		}
		state := make(chan bankedResetReply, 1)
		go func() { state <- queryBankedReset(ctx, cfg) }()
		quota, quotaErr := quotaclient.Query(ctx, cfg.ServerURL, cfg.APIKey)
		result = <-state
		result.quota, result.quotaErr = quota, quotaErr
		return result
	})
}

func (a *desktop) collectBankedReset() {
	b := &a.banked
	for {
		select {
		case result := <-b.answers:
			if !b.gate.finish(result.id) {
				continue
			}
			phase := b.phase
			b.phase = bankedIdle
			switch phase {
			case bankedRead:
				b.setStatus(result)
			case bankedRedeem:
				b.setStatus(result)
				if result.err == nil {
					b.notice = "已重置额度"
				} else {
					b.notice = bankedRedeemNotice(result.err)
				}
				a.refreshAfterBankedReset(result.err == nil)
			case bankedRecheck:
				if b.status.Revision == "" {
					b.setStatus(result)
				}
				perf := a.reading.performance
				a.reading = quotaResultReading(result.quota, result.quotaErr)
				a.reading.performance = perf
				if result.quotaErr != nil && b.notice == "已重置额度" {
					b.notice = "已重置，额度刷新失败"
				}
			}
			a.refresh()
		default:
			return
		}
	}
}

func (b *bankedResetUI) setStatus(r bankedResetReply) {
	b.status = r.status
	b.message = ""
	switch {
	case r.err == nil:
	case errors.Is(r.err, quotaclient.ErrBankedResetUnsupported):
		b.message = "服务器未开通"
	case errors.Is(r.err, quotaclient.ErrBankedResetUnauthorized):
		b.message = "请检查插件 Key"
	case errors.Is(r.err, quotaclient.ErrBankedResetServiceUnavailable):
		b.message = "服务器暂不可用"
	default:
		b.message = "暂无法读取次数"
	}
}

func bankedRedeemNotice(err error) string {
	switch {
	case errors.Is(err, quotaclient.ErrBankedResetStale):
		return "重置状态已变化"
	case errors.Is(err, quotaclient.ErrBankedResetUnavailable):
		return "当前无法兑换"
	case errors.Is(err, quotaclient.ErrBankedResetUnauthorized):
		return "重置失败，请检查 Key"
	case errors.Is(err, quotaclient.ErrBankedResetUnsupported):
		return "服务器未开通"
	default:
		return "结果待确认，请核对次数"
	}
}

func (a *desktop) bankedDetail() string {
	b := &a.banked
	switch {
	case b.phase == bankedRedeem:
		return "正在重置额度…"
	case b.phase == bankedRead || a.request.cancel != nil && a.page == overview:
		return "正在查询次数…"
	case b.phase == bankedRecheck && b.status.Revision == "":
		return "正在核对重置结果…"
	case b.notice != "":
		return b.notice
	case b.message != "":
		return b.message
	case b.status.Revision == "":
		return "随额度查询更新"
	case !b.status.Eligible:
		return "共享额度无法重置"
	case b.status.Remaining == 0:
		return "暂无可用次数"
	case !b.status.HasUsage:
		return "暂无可重置用量"
	default:
		return "可恢复本 Key 额度"
	}
}

func (a *desktop) bankedCaption() string {
	if a.banked.status.Revision == "" {
		return "Banked Reset，" + a.bankedDetail()
	}
	return fmt.Sprintf("Banked Reset，可用重置次数 %d。%s", a.banked.status.Remaining, a.bankedDetail())
}

func (c *canvas) drawBankedResetStatus(b rect) {
	c.box(b, 0, white)
	c.frame(b.inset(1), controlRadius, border, backdrop)
	c.number(rect{b.x + 12, b.y + 3, bankedTitleWidth, 17}, bankedTitle, bankedTextSize, ink, left)
	count := "—"
	if c.banked.status.Revision != "" {
		count = fmt.Sprint(c.banked.status.Remaining)
	}
	c.number(rect{b.x + b.w - 12 - bankedCountWidth, b.y + 3, bankedCountWidth, 17}, count, bankedTextSize, blueText, right)
	detail := c.bankedDetail()
	if strings.HasPrefix(detail, "结果待确认") {
		c.text(rect{b.x + 12, b.y + 20, b.w - 24, 15}, detail, 11, red, left)
	} else {
		c.text(rect{b.x + 12, b.y + 20, b.w - 24, 15}, detail, 11, subtle, left)
	}
}

func (c *canvas) drawBankedResetButton(b rect, hot, pressed bool) {
	c.box(b, 0, white)
	line, fill, fg := border, backdrop, subtle
	if c.enabled(idBankedRedeem) {
		line, fill, fg = 0xb6d8ff, selectedFill, blueText
		if hot || pressed {
			line, fill = blue, 0xcde7ff
		}
	}
	c.frame(b.inset(1), controlRadius, line, fill)
	c.text(b, c.label(idBankedRedeem), -13, fg, center)
}
