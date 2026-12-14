package quotaclient

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestQuotaAmountQueryAndLegacyFallback(t *testing.T) {
	const current = `{"limits":[{"period":"window","window_minutes":300,"remaining_percent":0,"remaining_usd":"9.699997"},{"period":"daily","remaining_percent":0,"remaining_usd":"0.00"},{"period":"weekly","remaining_percent":70},{"period":"monthly","remaining_percent":90,"remaining_usd":"9223372036854.775807"},{"period":"concurrent","remaining_percent":50}],"amounts_included":true}`
	const old = `{"limits":[{"period":"daily","remaining_percent":42.5}]}`
	for _, tc := range []struct {
		name, body       string
		percent, amounts []Row
	}{
		{"current", current,
			[]Row{{"5 小时剩余", "0%"}, {"今日剩余", "0%"}, {"本周剩余", "70%"}, {"本月剩余", "90%"}, {"并发剩余", "50%"}},
			[]Row{{"5 小时剩余", "$9.699997"}, {"今日剩余", "$0.00"}, {"本周剩余", "未设金额"}, {"本月剩余", "$9223372036854.775807"}, {"并发剩余", "不适用"}}},
		{"old", old, []Row{{"今日剩余", "42.5%"}}, nil},
		{"metered", `{"limits":[],"amounts_included":true,"spent_usd":"1.23456"}`,
			[]Row{{"累计花费", "$1.23456"}}, []Row{{"累计花费", "$1.23456"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != quotaPath || r.URL.RawQuery != "" ||
					!reflect.DeepEqual(r.Header.Values("X-CPA-Include-Quota-Amounts"), []string{"1"}) ||
					r.Header.Get("Authorization") != "Bearer "+testKey {
					t.Error("金额与百分比必须在同一只读请求中查询")
				}
				fmt.Fprint(w, tc.body)
			}))
			defer s.Close()
			got, err := Query(t.Context(), s.URL, testKey)
			if err != nil || !reflect.DeepEqual(got.Rows(), tc.percent) || !reflect.DeepEqual(got.AmountRows(), tc.amounts) {
				t.Fatalf("原始精度、非金额档或旧版行为不正确: %v; %v; %v", got.Rows(), got.AmountRows(), err)
			}
		})
	}
}

func TestQuotaAmountRejectsNonExactOrInvalidUSD(t *testing.T) {
	for _, value := range []string{`-1`, `"1e2"`, `"001.00"`, `"-0.01"`, `5.25`, `null`, `"0.0000001"`, `"9223372036854.775808"`, `"USD 1.00"`} {
		body := fmt.Sprintf(`{"limits":[{"period":"daily","remaining_percent":80,"remaining_usd":%s}],"amounts_included":true}`, value)
		if _, err := decodeResult([]byte(body)); err == nil {
			t.Errorf("接受了非法金额 %s", value)
		}
	}
	body := `{"limits":[{"period":"concurrent","remaining_percent":100,"remaining_usd":"1.00"}],"amounts_included":true}`
	if _, err := decodeResult([]byte(body)); err == nil {
		t.Fatal("并发不应显示美元")
	}
	old, err := decodeResult([]byte(strings.ReplaceAll(body, `,"amounts_included":true`, "")))
	if err != nil || old.AmountRows() != nil || old.Rows()[0].Value != "100%" {
		t.Fatalf("未明确支持金额的服务端仍应兼容: %v, %v", old, err)
	}
}
