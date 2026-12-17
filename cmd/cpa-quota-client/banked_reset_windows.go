package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
)

const wmAppBankedReset = 0x8000 + 42

const (
	bankedTitle      = "使用重置卡"
	bankedTitleWidth = 101
	bankedCountWidth = 58
	bankedTextSize   = -13
)

type bankedPhase uint8

const (
	bankedIdle bankedPhase = iota
	bankedRead
	bankedRedeem
	voucherRedeem
	bankedRecheck
)

type bankedResetReply struct {
	id         uint64
	status     quotaclient.BankedResetStatus
	err        error
	quota      quotaclient.Result
	quotaErr   error
	redeemed   bool
	vouchers   quotaclient.Vouchers
	voucherErr error
	viaVoucher bool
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
	return b.phase == bankedRedeem || b.phase == voucherRedeem || b.phase == bankedRecheck
}

func (a *desktop) cancelBankedResetRead() {
	if a.banked.phase == bankedRead {
		a.banked.gate.invalidate()
		a.banked.phase = bankedIdle
	}
}

func (a *desktop) clearBankedReset() {
	a.vouchers.clear()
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
	return a.showResetDialog()
}

func (a *desktop) redeemBankedReset() {
	if !a.shown(idBankedRedeem) || !a.enabled(idBankedRedeem) || a.tray.asking || a.tray.disposed || a.update.startup.prompting {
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
	a.vouchers.clear()
	a.startBankedReset(bankedRedeem, func(ctx context.Context, cfg quotaclient.Settings) bankedResetReply {
		value, err := quotaclient.RedeemBankedReset(ctx, cfg.ServerURL, cfg.APIKey, status.Revision)
		return bankedResetReply{status: value, err: err}
	})
	a.refresh()
}

func (a *desktop) refreshAfterBankedReset(confirmed bool, voucher bool) {
	a.startBankedReset(bankedRecheck, func(ctx context.Context, cfg quotaclient.Settings) bankedResetReply {
		var result bankedResetReply
		result.redeemed, result.viaVoucher = confirmed, voucher
		// 重置会改变可抵扣的已用金额，抵扣也会改变重置资格。写入只尝试一次，
		// 成功使用写入回执，状态冲突或网络异常只重读当前 Key 的快照。
		var resets, vouchers chan bankedResetReply
		if !confirmed || voucher {
			resets = make(chan bankedResetReply, 1)
			go func() { resets <- queryBankedReset(ctx, cfg) }()
		}
		if !confirmed && voucher {
			vouchers = make(chan bankedResetReply, 1)
			go func() {
				v, err := quotaclient.QueryVouchers(ctx, cfg.ServerURL, cfg.APIKey)
				vouchers <- bankedResetReply{vouchers: v, voucherErr: err}
			}()
		}
		result.quota, result.quotaErr = quotaclient.Query(ctx, cfg.ServerURL, cfg.APIKey)
		if resets != nil {
			r := <-resets
			result.status, result.err = r.status, r.err
		}
		if vouchers != nil {
			v := <-vouchers
			result.vouchers, result.voucherErr = v.vouchers, v.voucherErr
		}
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
				a.refreshAfterBankedReset(result.err == nil, false)
				a.fetchVouchers()
			case voucherRedeem:
				a.vouchers.redeemNotice(result.vouchers, result.voucherErr)
				a.vouchers.setStatus(result.vouchers, result.voucherErr)
				a.refreshAfterBankedReset(result.voucherErr == nil, true)
			case bankedRecheck:
				if b.status.Revision == "" {
					b.setStatus(result)
				}
				if result.viaVoucher && !result.redeemed {
					a.vouchers.setStatus(result.vouchers, result.voucherErr)
				}
				before := a.reading
				a.reading = quotaResultReading(result.quota, result.quotaErr)
				a.reading.performance = before.performance
				a.refreshFloat()
				// 仅在兑换明确成功且取得新快照后庆祝。冲突后核对到满额也不等于本次兑换成功。
				if result.redeemed && result.quotaErr == nil && a.reading.status == "" {
					if result.viaVoucher {
						a.celebrateVoucher(before)
					} else {
						a.celebrateReset(before)
					}
				}
				if result.quotaErr != nil && result.viaVoucher && result.redeemed {
					a.vouchers.notice = "已用券，额度刷新失败"
					a.vouchers.success = false
				}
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
	case b.phase == bankedRead || a.quotaLoading():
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
		return bankedTitle + "，" + a.bankedDetail()
	}
	return fmt.Sprintf("%s，可用重置次数 %d。%s", bankedTitle, a.banked.status.Remaining, a.bankedDetail())
}

func (c *canvas) drawResetButton(b rect, state buttonState) {
	count := "—"
	if c.banked.status.Revision != "" {
		count = fmt.Sprint(c.banked.status.Remaining)
	}
	c.resetTicket(b, count, state)
}

func (c *canvas) ticketShape(b rect, cut int, fill, fg, bg color) {
	c.box(b, min(12, b.h/4), fill)
	for _, y := range []int{b.y, b.y + b.h} {
		c.dot(cut, y, b.h/9, bg)
	}
	for i := b.h/9 + 3; i < b.h-b.h/9-2; i += 5 {
		c.boxARGB(rect{cut, b.y + i, 1, 2}, 0, 0x94000000|uintptr(fg))
	}
}

// 整张票包括右侧数量都是同一点击目标。
func (c *canvas) resetTicket(b rect, count string, state buttonState) {
	c.box(b, 0, white)
	fill, fg := blue, white
	switch {
	case state.disabled:
		fill, fg = pale, body
	case state.pressed:
		fill = blueText
	case state.hot:
		fill = fastBlue
	}
	cut := b.x + b.w - bankedCountWidth - 6
	c.ticketShape(b, cut, fill, fg, white)
	x, y := b.x+20, b.y+b.h/2
	c.glint(x, y, 10, fg)
	c.glint(x+8, y-7, 4, fg)
	c.text(rect{b.x + 38, b.y, cut - b.x - 40, b.h}, bankedTitle, -15, fg, left)
	w := b.x + b.w - cut
	c.number(rect{cut + 1, b.y, w - 2, b.h}, count, c.fitNumber(count, -18, w-7), fg, center)
}
