package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Kingderman/cpa-quota-client/internal/money"
	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
)

// 代金券和重置卡共用写入锁和确认窗，独立读取。慢速的可选接口不能阻塞普通查询。
type voucherUI struct {
	read            queryGate
	status          quotaclient.Vouchers
	index           int
	dialog, success bool
	message, notice string
}

func (v *voucherUI) clear() {
	v.read.invalidate()
	*v = voucherUI{read: v.read}
}

func (a *desktop) fetchVouchers() {
	ctx, id, ok := a.vouchers.read.begin()
	if !ok {
		return
	}
	cfg, hwnd, answers, done := a.cfg, a.hwnd, a.answers, a.done
	go func() {
		v, err := quotaclient.QueryVouchers(ctx, cfg.ServerURL, cfg.APIKey)
		reply{id: id, vouchers: &v, err: err}.post(hwnd, answers, done)
	}()
}

func (v *voucherUI) setStatus(s quotaclient.Vouchers, err error) {
	v.status, v.message, v.index = s, "", 0
	switch {
	case err == nil:
		for i := range s.Items {
			if s.CanUse(i) {
				v.index = i
				break
			}
		}
	case errors.Is(err, quotaclient.ErrVoucherUnsupported):
		// 旧服务端保留原有重置卡布局。
	case errors.Is(err, quotaclient.ErrVoucherUnauthorized):
		v.message = "读取代金券失败，请检查插件 Key"
	default:
		v.message = "代金券暂不可用，请刷新额度"
	}
}

func (a *desktop) voucherCaption() string {
	v := &a.vouchers
	if v.message != "" {
		return v.message
	}
	if a.banked.phase == voucherRedeem {
		return "正在使用代金券…"
	}
	return fmt.Sprintf("代金券，未使用完 %d 张。%s", len(v.status.Items), v.notice)
}

func (a *desktop) voucherMessage() (string, color) {
	v := &a.vouchers
	switch {
	case a.banked.phase == voucherRedeem:
		return "正在使用代金券…", blueText
	case a.banked.phase == bankedRecheck:
		return "正在核对最新额度…", subtle
	case v.notice != "":
		if v.success {
			return v.notice, blueText
		}
		return v.notice, red
	case a.banked.notice != "" && a.banked.notice != "已重置额度":
		return a.banked.notice, red
	case v.message != "":
		return v.message, red
	case a.shown(idVoucher) && (a.banked.writePending() || a.banked.notice != ""):
		return a.bankedDetail(), blueText
	}
	return "", subtle
}

func voucherUSD(value money.Micro) string {
	w, f, _ := strings.Cut(value.USDString(), ".")
	return "$" + w + "." + f[:2] + strings.TrimRight(f[2:], "0")
}

func (v *voucherUI) redeemNotice(next quotaclient.Vouchers, err error) {
	v.success = err == nil
	switch {
	case err == nil:
		old := v.status.Items[v.index]
		v.notice = "已提升总额度 " + voucherUSD(old.Amount)
		if v.status.Mode == quotaclient.VoucherReduce {
			v.notice = "已抵扣 " + voucherUSD(old.Amount)
			for _, remaining := range next.Items {
				if remaining.ID == old.ID {
					v.notice = "已抵扣 " + voucherUSD(old.Amount-remaining.Amount) + "，券余额 " + voucherUSD(remaining.Amount)
				}
			}
		}
	case errors.Is(err, quotaclient.ErrVoucherConflict):
		v.notice = "代金券状态已变化，请核对"
	case errors.Is(err, quotaclient.ErrVoucherUnsupported):
		v.notice = "服务器未开通代金券"
	case errors.Is(err, quotaclient.ErrVoucherUnauthorized):
		v.notice = "用券失败，请检查插件 Key"
	default:
		v.notice = "结果待确认，请核对代金券和额度"
	}
}

func (a *desktop) redeemVoucher() {
	if !a.shown(idVoucher) || !a.enabled(idVoucher) || a.tray.asking || a.tray.disposed || a.update.startup.prompting {
		return
	}
	b, v := &a.banked, &a.vouchers
	cfg, revision, version := a.cfg, v.status.Revision, b.gate.id
	b.confirming, v.dialog = true, true
	confirmed := a.confirmBankedReset()
	b.confirming, v.dialog = false, false
	if a.tray.disposed {
		return
	}
	if !confirmed || cfg != a.cfg || revision != v.status.Revision || version != b.gate.id ||
		!a.shown(idVoucher) || !a.enabled(idVoucher) || !v.status.CanUse(v.index) {
		a.refresh()
		return
	}
	status, index := v.status, v.index
	item := status.Items[index]
	b.status, b.message, b.notice = quotaclient.BankedResetStatus{}, "", ""
	v.notice, v.success = "", false
	a.startBankedReset(voucherRedeem, func(ctx context.Context, cfg quotaclient.Settings) bankedResetReply {
		next, err := quotaclient.RedeemVoucher(ctx, cfg.ServerURL, cfg.APIKey, revision, item)
		if err == nil && !status.ConfirmsUse(index, next) {
			next, err = quotaclient.Vouchers{}, errors.New("兑换结果不符合预期")
		}
		return bankedResetReply{vouchers: next, voucherErr: err}
	})
	a.refresh()
}

func (c *canvas) drawVoucherButton(b rect, state buttonState) {
	c.box(b, 0, white)
	fill, fg := selectedFill, blueText
	switch {
	case state.disabled:
		fill, fg = pale, body
	case state.pressed:
		fill = hoverBorder
	case state.hot:
		fill = 0xd4ebff
	}
	cut := b.x + b.w - 44
	c.ticketShape(b, cut, fill, fg, white)
	c.glint(b.x+17, b.y+b.h/2, 8, fg)
	c.text(rect{b.x + 29, b.y, 54, b.h}, "代金券", -15, fg, left)
	count := "—"
	if c.vouchers.status.Revision != "" {
		count = fmt.Sprint(len(c.vouchers.status.Items))
	}
	c.number(rect{cut + 1, b.y, 42, b.h}, count, -17, fg, center)
}
