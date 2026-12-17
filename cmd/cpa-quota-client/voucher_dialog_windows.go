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

var voucherParts = []ticketPart{
	{resetSummary, rect{0, 0, resetDialogWidth, 270}, "使用代金券"},
	{resetCancel, rect{164, 286, 80, 36}, "取消"},
	{resetUse, rect{254, 286, 130, 36}, "确认使用"},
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
	for _, part := range voucherParts {
		item, _, _ := closeGetItem.Call(h, part.id)
		if part.id == resetSummary {
			t := v.ticket()
			setText(item, fmt.Sprintf("%s，%s，券余额 %s，%s。%s，%s。%s", t.title, t.index, t.amount, t.issued, t.detail, t.change, t.note))
		} else {
			setEnabled(item, v.enabled(part.id))
		}
		invalidate(item)
	}
}

type voucherTicket struct {
	title, index, amount, issued string
	detail, change, note         string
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
		t.change = "累计花费    " + voucherUSD(s.Spent) + "  →  " + voucherUSD(s.Spent-used)
		t.note = "仅抵扣已结算金额，保留历史账单。"
		if used == 0 {
			t.title, t.note = "查看代金券", "暂无可抵扣花费，代金券将保留供以后使用。"
		}
	case !s.CanUse(v.index):
		t.title, t.detail, t.note = "查看代金券", "总额度超出可设置范围", "请联系管理员，代金券仍会保留。"
	default:
		t.detail = "总额度增加 " + t.amount
		t.change = voucherUSD(*s.Quota) + "  →  " + voucherUSD(*s.Quota+item.Amount)
		t.note = "仅提升总金额上限，已用金额和周期限额不变。"
	}
	return t
}

func (c *canvas) drawVoucherSummary() {
	t := c.vouchers.ticket()
	c.text(rect{24, 14, 246, 38}, t.title, -21, ink, left)
	c.text(rect{267, 14, 117, 38}, t.index, 14, body, right)
	c.ticketShape(rect{24, 62, 360, 82}, 153, blue, white, white)
	c.glint(51, 103, 13, white)
	c.glint(63, 93, 5, white)
	c.text(rect{78, 62, 70, 82}, "代金券", -17, white, left)
	c.number(rect{165, 69, 207, 40}, t.amount, c.fitNumber(t.amount, -26, 202), white, center)
	c.text(rect{165, 109, 207, 26}, t.issued, 12, white, center)
	detailSize := -16
	for detailSize < -10 && c.widthOf(t.detail, detailSize, false) > 356 {
		detailSize++
	}
	c.text(rect{24, 154, 360, 34}, t.detail, detailSize, ink, left)
	size := 15
	for size > 10 && c.widthOf(t.change, size, false) > 356 {
		size--
	}
	c.text(rect{24, 188, 360, 30}, t.change, size, blueText, left)
	c.text(rect{24, 226, 360, 34}, t.note, 14, body, left)
}
