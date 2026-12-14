package quotaclient

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

const (
	testDiscount      = `{"model_bps":9000,"global_bps":8000}`
	priceWithDiscount = `{"discount":` + testDiscount + `,"model":"standard","currency":"USD","input_micro":720000,"output_micro":720001,"cache_read_micro":720003,"cache_creation_micro":0}`
)

func TestFetchDiscountsAndOriginalsOnlyOnPriceSync(t *testing.T) {
	const discountHeader = "X-CPA-Include-Discounts"
	const originalHeader = "X-CPA-Include-Original-Prices"
	const originals = `{"input_micro":1000000,"output_micro":1000001,"cache_read_micro":1000004,"cache_creation_micro":0}`
	priced := `{"original":` + originals + `,` + priceWithDiscount[1:]
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.RequestURI {
		case "/team" + pricesPath:
			if !slices.Equal(r.Header.Values(discountHeader), []string{"1"}) ||
				!slices.Equal(r.Header.Values(originalHeader), []string{"1"}) {
				t.Error("同步价目表必须各发送一次 v1 折扣及原价请求头")
			}
			fmt.Fprintf(w, `{"items":[%s,%s]}`, samplePrice, withTiers(priced, "progressive", tierOne+","+tierTwo))
		case "/team" + quotaPath:
			if len(r.Header.Values(discountHeader)) != 0 || len(r.Header.Values(originalHeader)) != 0 {
				t.Error("查询额度不应发送折扣或原价请求头")
			}
			fmt.Fprint(w, goodBody)
		default:
			t.Error("不应访问其他接口")
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer s.Close()

	rows, err := (HTTPPriceProvider{}).Fetch(t.Context(), s.URL+"/team/v1", testKey)
	if err != nil || calls.Load() != 1 || len(rows) != 4 {
		t.Fatalf("未能一次同步统一报价与阶梯折扣：%v，%v", rows, err)
	}
	if rows[0].Discount != nil || rows[0].DiscountLabel() != "" || rows[0].Original != nil {
		t.Error("没有折扣、原价字段的旧报价不能推测折数或原价")
	}
	for _, row := range rows[1:] {
		if row.Discount == nil || *row.Discount != (PriceDiscount{8000, 9000}) || row.DiscountLabel() != "7.2 折" {
			t.Fatalf("各档均需保留模型折扣：%+v", row)
		}
		if row.Original == nil || *row.Original != (OriginalPrice{1000000, 1000001, 1000004, 0}) {
			t.Fatalf("各档均需保留折前基础价：%+v", row)
		}
	}
	p := rows[3]
	for _, tc := range []struct {
		kind              PriceKind
		original, current string
	}{
		{PriceInput, "2.00", "1.44"},
		{PriceOutput, "1.25000125", "0.90000125"},
		{PriceCacheRead, "1.500006", "1.0800045"},
		{PriceCacheCreation, "", "0.00"},
	} {
		if a, b := p.DisplayPrices(tc.kind, false); a != tc.original || b != tc.current {
			t.Errorf("原价、现价错误：%s、%s，期望 %s、%s", a, b, tc.original, tc.current)
		}
	}
	if _, err := Query(t.Context(), s.URL+"/team", testKey); err != nil || calls.Load() != 2 {
		t.Fatalf("额度请求不应受影响：%v", err)
	}
}

func TestPriceDiscountStrictDecode(t *testing.T) {
	for _, rate := range []string{
		`{"global_bps":0,"model_bps":10000}`, `{"global_bps":10000,"model_bps":0}`,
		`{"global_bps":10000,"model_bps":10000}`,
	} {
		item := `{"discount":` + rate + `,"model":"free","currency":"USD","input_micro":0,"output_micro":0,"cache_read_micro":0,"cache_creation_micro":0}`
		rows, err := decodePrices([]byte(`{"items":[`+item+`]}`), testKey)
		if err != nil || len(rows) != 1 || rows[0].DiscountLabel() != "免费" {
			t.Fatalf("基点边界值不应被拒绝：%s", rate)
		}
	}
	bad := []string{
		"null", "false", "[]", "{}", `"8 折"`, `{"global_bps":8000}`, `{"model_bps":9000}`,
		`{"global_bps":8000,"model_bps":9000,"other":0}`,
		`{"global_bps":8000,"model_bps":9000,"global_bps":8000}`,
		`{"model_bps":9000,"model_bps":9999,"global_bps":8000}`,
		`{"Global_BPS":8000,"model_bps":9000}`,
		testDiscount + `,"discount":` + testDiscount,
	}
	for _, value := range []string{"-1", "10001", "9223372036854775808", "null", "1e3", "1.5", "true", `"200"`, "[]", "{}"} {
		bad = append(bad, strings.Replace(testDiscount, "9000", value, 1), strings.Replace(testDiscount, "8000", value, 1))
	}
	for i, rate := range bad {
		item := strings.Replace(priceWithDiscount, testDiscount, rate, 1)
		if rows, err := decodePrices([]byte(`{"items":[`+samplePrice+","+item+`]}`), testKey); rows != nil || err != errPricesReply {
			t.Errorf("坏折扣样例 %d 未拒绝整表", i)
		}
	}
}

func TestDiscountLabel(t *testing.T) {
	for _, tc := range []struct {
		rate  *PriceDiscount
		micro int64
		want  string
	}{
		{nil, 100, ""}, {nil, 0, ""},
		{&PriceDiscount{10000, 10000}, 100, "原价"}, {&PriceDiscount{10000, 10000}, 0, "免费"},
		{&PriceDiscount{0, 9000}, 0, "免费"}, {&PriceDiscount{9000, 0}, 0, "免费"},
		{&PriceDiscount{0, 9000}, 100, ""},
		{&PriceDiscount{10000, 8000}, 100, "8 折"}, {&PriceDiscount{8000, 9000}, 0, "7.2 折"},
		{&PriceDiscount{5001, 5001}, 2, "2.5010001 折"},
		{&PriceDiscount{9999, 9999}, 100, "9.9980001 折"}, {&PriceDiscount{1, 1}, 1, "0.0000001 折"},
	} {
		p := Price{Discount: tc.rate, CacheCreationMicro: tc.micro}
		if got := p.DiscountLabel(); got != tc.want {
			t.Errorf("折扣 %+v 错误：%q，期望 %q", tc.rate, got, tc.want)
		}
	}
}
