package quotaclient

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

const voucherTestItem = `{"id":"b160f83bfb4e21b856b788c97457ba6a","amount_micro_usd":20000000,"issued_at":1797408000000}`
const voucherTestReply = `{"revision":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","eligible":true,"mode":"reduce_spent","spent_micro_usd":12000000,"quota_micro_usd":null,"items":[` + voucherTestItem + `]}`

func TestVoucherWire(t *testing.T) {
	for _, tc := range [][2]string{
		{`"revision"`, `"revision":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","revision"`},
		{`"eligible":true`, `"eligible":false`},
		{`"eligible":true`, `"eligible":null`},
		{`"quota_micro_usd":null`, `"quota_micro_usd":0`},
		{`"spent_micro_usd":12000000`, `"spent_micro_usd":-1`},
		{`"spent_micro_usd":12000000`, `"spent_micro_usd":null`},
		{`"reduce_spent"`, `"increase_limit"`},
		{`"items":`, `"unexpected":true,"items":`},
		{voucherTestItem, voucherTestItem + "," + voucherTestItem},
		{"b160f83b", "B160F83B"},
		{"20000000", "0"}, {"20000000", "1000000000001"}, {"20000000", "1.2"},
		{`"id":`, `"id":null,"id":`},
		{"1797408000000", "null"},
		{"[" + voucherTestItem + "]", "null"},
		{"]}", "]} {}"},
	} {
		if _, err := decodeVouchers([]byte(strings.Replace(voucherTestReply, tc[0], tc[1], 1))); err == nil {
			t.Fatalf("未拒绝异常字段 %q", tc)
		}
	}
	for _, quota := range []string{"1", "9223372036854775807"} {
		raw := strings.NewReplacer("reduce_spent", "increase_limit", "null", quota).Replace(voucherTestReply)
		v, err := decodeVouchers([]byte(raw))
		if err != nil || v.CanUse(0) != (quota == "1") || v.CanUse(-1) || v.CanUse(1) {
			t.Fatal("总额度范围检查错误")
		}
	}
}

func TestVoucherResource(t *testing.T) {
	const key = "cum-test-synthetic"
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.RawQuery != "" || r.Header.Get("Authorization") != "Bearer "+key ||
			r.Header.Get("Cache-Control") != "no-store" || r.Header.Get("X-CPA-Reset-Action") != "" || r.ContentLength != 0 {
			t.Error("请求无效")
		}
		switch requests.Add(1) {
		case 1:
			if r.URL.Path != voucherPath || r.Header.Get("X-CPA-Voucher-Action") != "" {
				t.Error("查询不能携带兑换动作")
			}
			fmt.Fprint(w, voucherTestReply)
		case 2:
			if r.URL.Path != voucherRedeemPath || !r.Close || r.Header.Get("X-CPA-Voucher-Action") != "redeem" ||
				r.Header.Get("X-CPA-Voucher-Revision") != strings.Repeat("a", 32) || r.Header.Get("X-CPA-Voucher-ID") != "b160f83bfb4e21b856b788c97457ba6a" {
				t.Error("缺少兑换意图、版本或券 ID")
			}
			fmt.Fprint(w, strings.NewReplacer(strings.Repeat("a", 32), strings.Repeat("b", 32), "12000000", "0", "20000000", "8000000").Replace(voucherTestReply))
		case 3:
			fmt.Fprint(w, voucherTestReply)
		case 4:
			w.WriteHeader(409)
		case 5:
			w.WriteHeader(404)
		case 6:
			w.WriteHeader(401)
		case 7:
			http.Redirect(w, r, "/unsupported", 302)
		default:
			t.Error("兑换不应自动重试或跟随重定向")
		}
	}))
	defer server.Close()
	ctx := t.Context()
	v, err := QueryVouchers(ctx, server.URL+"/v1", key)
	if err != nil || !v.CanUse(0) || v.Spent != 12_000_000 {
		t.Fatal("应允许部分抵扣")
	}
	item := v.Items[0]
	if _, err := RedeemVoucher(ctx, server.URL, key, "", item); err == nil {
		t.Fatal("无版本不应发请求")
	}
	if _, err := RedeemVoucher(ctx, server.URL, key, v.Revision, Voucher{}); err == nil {
		t.Fatal("缺券 ID 不应发请求")
	}
	next, err := RedeemVoucher(ctx, server.URL, key, v.Revision, item)
	if err != nil || next.CanUse(0) || len(next.Items) != 1 || next.Items[0].Amount != 8_000_000 || !v.ConfirmsUse(0, next) {
		t.Fatal("余券数据错误")
	}
	next.Items = nil
	if v.ConfirmsUse(0, next) {
		t.Fatal("部分抵扣后缺失余券，不能显示成功")
	}
	for _, want := range []error{errVoucherReply, ErrVoucherConflict, ErrVoucherUnsupported, ErrVoucherUnauthorized, nil} {
		_, err := RedeemVoucher(ctx, server.URL, key, v.Revision, item)
		if err == nil || want != nil && !errors.Is(err, want) || strings.Contains(err.Error(), key) {
			t.Fatalf("意外错误 %v", err)
		}
	}
	if requests.Load() != 7 {
		t.Fatal("请求数错误")
	}
}
