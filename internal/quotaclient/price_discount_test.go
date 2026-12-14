package quotaclient

import (
	"fmt"
	"math"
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

func TestFetchDiscountsOnlyOnPriceSync(t *testing.T) {
	const header = "X-CPA-Include-Discounts"
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.RequestURI {
		case "/team" + pricesPath:
			if !slices.Equal(r.Header.Values(header), []string{"1"}) {
				t.Error("同步价目表必须且只能发送一次折扣请求头")
			}
			fmt.Fprintf(w, `{"items":[%s,%s]}`, samplePrice, withTiers(priceWithDiscount, "progressive", tierOne+","+tierTwo))
		case "/team" + quotaPath:
			if len(r.Header.Values(header)) != 0 {
				t.Error("查询额度不应发送折扣请求头")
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
	if rows[0].Discount != nil || rows[0].DiscountLabel() != "" {
		t.Error("没有折扣字段的旧报价不能推测折数")
	}
	for _, row := range rows[1:] {
		if row.Discount == nil || *row.Discount != (PriceDiscount{8000, 9000}) || row.DiscountLabel() != "7.2 折" {
			t.Fatalf("各档均需保留模型折扣：%+v", row)
		}
	}
	p := rows[3]
	for _, tc := range []struct {
		micro, milli      int64
		original, current string
	}{
		{p.InputMicro, p.InputMilli, "≈2.00", "1.44"},
		{p.OutputMicro, p.OutputMilli, "1.25000125", "0.90000125"},
		{p.CacheReadMicro, p.CacheReadMilli, "≈1.500006", "1.0800045"},
		{p.CacheCreationMicro, p.CacheCreationMilli, "", "0.00"},
	} {
		if a, b := p.DisplayPrices(tc.micro, tc.milli, false); a != tc.original || b != tc.current {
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

func TestDisplayDiscountedPrices(t *testing.T) {
	rate := &PriceDiscount{8000, 9000}
	half := &PriceDiscount{10000, 5000}
	for _, tc := range []struct {
		rate              *PriceDiscount
		micro, milli      int64
		currency          string
		cny               bool
		original, current string
	}{
		{nil, 720000, 0, "USD", false, "", "0.72"},
		{&PriceDiscount{10000, 10000}, 720000, 0, "USD", true, "", "5.04"},
		{&PriceDiscount{0, 8000}, 0, 1000, "USD", false, "", "0.00"},
		{rate, 0, 0, "USD", false, "", "0.00"},
		{rate, 720000, 0, "USD", false, "≈1.00", "0.72"}, // 999999 和 1000000 都向上取整至 720000。
		{rate, 720001, 0, "USD", false, "1.000001", "0.720001"},
		{rate, 720003, 0, "USD", false, "≈1.000004", "0.720003"},
		{rate, 720000, 1500, "USD", true, "≈10.50", "7.56"},
		{rate, 720001, 1500, "USD", true, "10.5000105", "7.5600105"},
		{rate, 720001, 1500, "CNY", true, "1.5000015", "1.0800015"},
		{rate, 1, 1, "USD", true, "", "0.000000007"}, // 未实际降价。
		{half, 500000, 0, "USD", false, "≈1.00", "0.50"},
		{half, 2, 0, "USD", false, "", "0.000002"},                       // 可能为 3 或 4，误差过大。
		{&PriceDiscount{5001, 5001}, 2, 0, "USD", false, "", "0.000002"}, // 4 和 7 都向上取整为 2。
		{&PriceDiscount{1, 1}, 2, 0, "USD", false, "", "0.000002"},
		{half, math.MaxInt64, 0, "USD", false, "", "9223372036854.775807"},               // 不存在可行的 int64 原价。
		{half, 1 << 62, 0, "USD", false, "9223372036854.775807", "4611686018427.387904"}, // 上界截断后唯一解。
	} {
		p := Price{Discount: tc.rate, Currency: tc.currency}
		if a, b := p.DisplayPrices(tc.micro, tc.milli, tc.cny); a != tc.original || b != tc.current {
			t.Errorf("%+v 原价、现价为 %q、%q", tc, a, b)
		}
	}
}
