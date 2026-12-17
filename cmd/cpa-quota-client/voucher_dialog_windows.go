package main

import (
	"fmt"
	"time"

	"github.com/Kingderman/cpa-quota-client/internal/quotaclient"
)

const (
	voucherPrev         = 43
	voucherNext         = 44
	voucherDialogHeight = 346
)

var voucherParts = []dialogPart{
	{resetSummary, rect{0, 0, dialogWidth, 270}, "使用代金券"},
	{resetCancel, rect{160, 286, 88, 36}, "取消"},
	{resetUse, rect{260, 286, 124, 36}, "确认使用"},
	{voucherPrev, rect{24, 286, 60, 36}, "上张"},
	{voucherNext, rect{90, 286, 60, 36}, "下张"},
}

func (v *voucherUI) enabled(id uintptr) bool {
	switch id {
	case resetUse:
		return v.status.CanUse(v.index)
	case voucherPrev:
		return v.index > 0
	case voucherNext:
		return v.index+1 < len(v.status.Items)
	}
	return true
}

func (v *voucherUI) step(h, id uintptr) {
	if !v.enabled(id) {
		return
	}
	if id == voucherNext {
		v.index++
	} else {
		v.index--
	}
	v.refreshDialog(h)
}

func (v *voucherUI) refreshDialog(h uintptr) {
	focus, _, _ := getFocus.Call()
	for _, part := range voucherParts {
		item, _, _ := closeGetItem.Call(h, part.id)
		if part.id == resetSummary {
			t := v.ticket()
			name := fmt.Sprintf("%s，%s，券余额 %s，%s。%s。", t.title, t.index, t.amount, t.issued, t.detail)
			if t.before != "" {
				name += t.metric + "由 " + t.before + " 变为 " + t.after + "。"
			}
			setText(item, name+t.note)
		} else {
			enabled := v.enabled(part.id)
			if !enabled && item == focus {
				// 翻到首尾时，焦点不能留在即将禁用的翻页按钮上。
				cancel, _, _ := closeGetItem.Call(h, resetCancel)
				setFocus.Call(cancel)
			}
			setEnabled(item, enabled)
		}
		invalidate(item)
	}
}

type voucherTicket struct {
	title, index, amount, issued        string
	detail, metric, before, after, note string
}

func (v *voucherUI) ticket() voucherTicket {
	s := v.status
	item := s.Items[v.index]
	t := voucherTicket{
		title:  "使用代金券？",
		index:  fmt.Sprintf("第 %d / %d 张", v.index+1, len(s.Items)),
		amount: voucherUSD(item.Amount),
		issued: time.UnixMilli(item.IssuedAt).Local().Format("2006-01-02 15:04 发放"),
	}
	switch {
	case !s.Eligible:
		t.title, t.detail, t.note = "查看代金券", "当前计额方式暂不支持用券", "需使用独立计额的总额或累计花费账号。"
	case s.Mode == quotaclient.VoucherReduce:
		used := min(item.Amount, s.Spent)
		t.detail = "本次抵扣 " + voucherUSD(used) + "    券内保留 " + voucherUSD(item.Amount-used)
		t.metric, t.before, t.after = "累计花费", voucherUSD(s.Spent), voucherUSD(s.Spent-used)
		t.note = "仅抵扣已结算金额，保留历史账单。"
		if used == 0 {
			t.title, t.note = "查看代金券", "暂无可抵扣花费，代金券将保留供以后使用。"
		}
	case !s.CanUse(v.index):
		t.title, t.detail, t.note = "查看代金券", "总额度超出可设置范围", "请联系管理员，代金券仍会保留。"
	default:
		t.detail = "总额度增加 " + t.amount
		t.metric, t.before, t.after = "总额上限", voucherUSD(*s.Quota), voucherUSD(*s.Quota+item.Amount)
		t.note = "仅提升总金额上限，已用金额和周期限额不变。"
	}
	return t
}

func (c *canvas) drawVoucherSummary() {
	t := c.vouchers.ticket()
	c.dialogHeading(t.title, 220)
	c.text(rect{244, 14, 140, 38}, t.index, 14, body, right)
	c.ticketShape(rect{24, 62, 360, 82}, 153, blue, white, white)
	c.glint(51, 103, 13, white)
	c.glint(63, 93, 5, white)
	c.text(rect{78, 62, 70, 82}, "代金券", -17, white, left)
	c.number(rect{165, 69, 207, 40}, t.amount, c.fitNumber(t.amount, -26, 202), white, center)
	c.text(rect{165, 109, 207, 26}, t.issued, 12, white, center)
	detailSize := -16
	for detailSize < -12 && c.widthOf(t.detail, detailSize, false) > 356 {
		detailSize++
	}
	if t.before == "" {
		c.text(rect{24, 168, 360, 34}, t.detail, detailSize, ink, left)
		c.text(rect{24, 206, 360, 28}, t.note, 14, body, left)
		return
	}
	c.text(rect{24, 154, 360, 34}, t.detail, detailSize, ink, left)
	change := t.metric + "    " + t.before + "  →  " + t.after
	if c.widthOf(change, 15, false) <= 356 {
		c.text(rect{24, 188, 360, 30}, change, 15, blueText, left)
	} else {
		// 极大金额保留小数精度并分行展示，不缩成难以辨认的小字。
		c.text(rect{24, 186, 68, 22}, t.metric, 14, blueText, left)
		c.text(rect{24, 208, 68, 22}, "使用后", 14, blueText, left)
		c.text(rect{96, 186, 288, 22}, t.before, 14, blueText, left)
		c.text(rect{96, 208, 288, 22}, t.after, 14, blueText, left)
	}
	c.text(rect{24, 232, 360, 28}, t.note, 14, body, left)
}
