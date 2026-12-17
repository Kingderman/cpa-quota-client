package quotaclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"

	"github.com/Kingderman/cpa-quota-client/internal/money"
)

const (
	voucherPath       = "/v0/resource/plugins/cpa-usage-manager/vouchers"
	voucherRedeemPath = voucherPath + "/redeem"
	VoucherIncrease   = "increase_limit"
	VoucherReduce     = "reduce_spent"
)

var (
	ErrVoucherUnsupported  = errors.New("服务器未开通代金券")
	ErrVoucherUnauthorized = errors.New("请检查插件 Key")
	ErrVoucherConflict     = errors.New("代金券状态已变化，请核对最新读数")
	errVoucherReply        = errors.New("代金券数据异常，请刷新额度")
)

type Voucher struct {
	ID       string
	Amount   money.Micro
	IssuedAt int64
}

// Vouchers 是一次查询返回的完整快照。总限额和已结算金额不包含预占。
type Vouchers struct {
	Revision, Mode string
	Eligible       bool
	Spent          money.Micro
	Quota          *money.Micro
	Items          []Voucher
}

func (v Vouchers) CanUse(i int) bool {
	if i < 0 || i >= len(v.Items) || !v.Eligible {
		return false
	}
	amount := v.Items[i].Amount
	switch v.Mode {
	case VoucherReduce:
		return v.Spent > 0
	case VoucherIncrease:
		return v.Quota != nil && *v.Quota <= math.MaxInt64-amount
	}
	return false
}

// ConfirmsUse 只核对本次操作可以保证的效果。提额期间的在途消费可能
// 改变已用金额，足额抵扣时也可能有新消费，所以不要求这两种情形的已用金额固定。
func (v Vouchers) ConfirmsUse(i int, next Vouchers) bool {
	if !v.CanUse(i) || next.Mode != v.Mode || next.Revision == v.Revision || !next.Eligible {
		return false
	}
	item := v.Items[i]
	var balance money.Micro
	if v.Mode == VoucherIncrease {
		if next.Quota == nil || *next.Quota != *v.Quota+item.Amount {
			return false
		}
	} else if item.Amount > v.Spent {
		balance = item.Amount - v.Spent
		if next.Spent != 0 {
			return false
		}
	}
	for _, remaining := range next.Items {
		if remaining.ID == item.ID {
			return balance > 0 && remaining.Amount == balance && remaining.IssuedAt == item.IssuedAt
		}
	}
	return balance == 0
}

func QueryVouchers(ctx context.Context, serverURL, apiKey string) (Vouchers, error) {
	return vouchers(ctx, serverURL, apiKey, voucherPath, "", Voucher{})
}

// RedeemVoucher 只提交用户确认的券 ID 和版本。网络异常时不得自动重放。
func RedeemVoucher(ctx context.Context, serverURL, apiKey, revision string, item Voucher) (Vouchers, error) {
	return vouchers(ctx, serverURL, apiKey, voucherRedeemPath, revision, item)
}

func vouchers(ctx context.Context, serverURL, apiKey, path, revision string, used Voucher) (Vouchers, error) {
	resp, err := requestResource(ctx, serverURL, apiKey, path, revision, used.ID)
	if err != nil {
		return Vouchers{}, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotFound, http.StatusNotImplemented:
		return Vouchers{}, ErrVoucherUnsupported
	case http.StatusConflict:
		return Vouchers{}, ErrVoucherConflict
	case http.StatusOK:
	default:
		return Vouchers{}, errors.New("暂时无法使用代金券")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxReply+1))
	if err != nil {
		return Vouchers{}, safeNetworkError(err)
	}
	if len(data) > maxReply {
		return Vouchers{}, errVoucherReply
	}
	out, err := decodeVouchers(data)
	if err != nil {
		return Vouchers{}, err
	}
	if path == voucherRedeemPath {
		if out.Revision == revision {
			return Vouchers{}, errVoucherReply
		}
		for _, item := range out.Items {
			if item.ID == used.ID && (out.Mode != VoucherReduce || item.Amount >= used.Amount || item.IssuedAt != used.IssuedAt) {
				return Vouchers{}, errVoucherReply
			}
		}
	}
	return out, nil
}

// 严格校验字段名、重复字段和 null。拒绝把缺失或含糊的金额当成零。
func voucherFields(data []byte, fields map[string]any) bool {
	d := json.NewDecoder(bytes.NewReader(data))
	if !expectJSONToken(d, json.Delim('{')) {
		return false
	}
	for d.More() {
		key, err := d.Token()
		s, _ := key.(string)
		var raw json.RawMessage
		if err != nil || fields[s] == nil || d.Decode(&raw) != nil || (string(raw) == "null" && s != "quota_micro_usd") || json.Unmarshal(raw, fields[s]) != nil {
			return false
		}
		delete(fields, s)
	}
	if len(fields) > 0 || !expectJSONToken(d, json.Delim('}')) {
		return false
	}
	_, err := d.Token()
	return err == io.EOF
}

func decodeVouchers(data []byte) (Vouchers, error) {
	var v Vouchers
	var items []json.RawMessage
	if !voucherFields(data, map[string]any{
		"revision": &v.Revision, "eligible": &v.Eligible, "mode": &v.Mode,
		"spent_micro_usd": &v.Spent, "quota_micro_usd": &v.Quota, "items": &items,
	}) || !bankedResetRevision.MatchString(v.Revision) || v.Spent < 0 || v.Quota != nil && *v.Quota < 0 || len(items) > 100 {
		return Vouchers{}, errVoucherReply
	}
	switch {
	case v.Mode == VoucherIncrease && v.Eligible && v.Quota != nil && *v.Quota > 0:
	case v.Mode == VoucherReduce && v.Eligible && v.Quota == nil:
	case v.Mode == "unavailable" && !v.Eligible:
	default:
		return Vouchers{}, errVoucherReply
	}
	seen := make(map[string]bool, len(items))
	for _, raw := range items {
		var item Voucher
		if !voucherFields(raw, map[string]any{"id": &item.ID, "amount_micro_usd": &item.Amount, "issued_at": &item.IssuedAt}) ||
			!bankedResetRevision.MatchString(item.ID) || seen[item.ID] || item.Amount <= 0 || item.Amount > 1_000_000_000_000 || item.IssuedAt <= 0 || item.IssuedAt > 253402300799999 {
			return Vouchers{}, errVoucherReply
		}
		seen[item.ID] = true
		v.Items = append(v.Items, item)
	}
	return v, nil
}
