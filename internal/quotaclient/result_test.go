package quotaclient

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestQuotaRows(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		rows []Row
	}{
		{
			"全部动态档位",
			`{"limits":[
				{"period":"window","window_minutes":90,"remaining_percent":42.50},
				{"period":"daily","remaining_percent":13.3},
				{"period":"weekly","remaining_percent":100.0},
				{"period":"monthly","remaining_percent":38},
				{"period":"total","remaining_percent":0},
				{"period":"concurrent","remaining_percent":2.40e1}
			]}`,
			[]Row{
				{"90 分钟剩余", "42.50%"}, {"今日剩余", "13.3%"}, {"本周剩余", "100.0%"},
				{"本月剩余", "38%"}, {"总额度剩余", "0%"}, {"并发剩余", "2.40e1%"},
			},
		},
		{
			"新版以 limits 为准",
			`{"five_hour":{"status":"limited","remaining_percent":80},"weekly":{"status":"limited","remaining_percent":99},
				"limits":[{"period":"window","window_minutes":300,"remaining_percent":40}],"key":"do-not-copy"}`,
			[]Row{{"5 小时剩余", "40%"}},
		},
		{
			"有效新版可忽略无法识别的旧字段",
			`{"five_hour":{"status":"new_state","remaining_percent":-15},"weekly":42,"limits":[{"period":"daily","remaining_percent":5}]}`,
			[]Row{{"今日剩余", "5%"}},
		},
		{
			"旧版仍支持两个限额",
			goodBody,
			[]Row{{"5 小时剩余", "0.10%"}, {"本周剩余", "100.0%"}},
		},
		{
			"旧版只展示已启用的限额",
			`{"five_hour":{"status":"not_five_hour","remaining_percent":null},"weekly":{"status":"limited","remaining_percent":0}}`,
			[]Row{{"本周剩余", "0%"}},
		},
		{
			"旧版无可展示档位",
			`{"five_hour":{"status":"unlimited","remaining_percent":null},"weekly":{"status":"unlimited","remaining_percent":null}}`,
			[]Row{},
		},
		{
			"无上限时零额有效",
			`{"limits":[],"spent_usd":"0.00"}`,
			[]Row{{"累计花费", "$0.00"}},
		},
		{
			"保留花费精度",
			`{"limits":[],"spent_usd":"12.120030"}`,
			[]Row{{"累计花费", "$12.120030"}},
		},
		{
			"独立并发及总额是上限",
			`{"limits":[{"period":"total","remaining_percent":50},{"period":"concurrent","remaining_percent":60}]}`,
			[]Row{{"总额度剩余", "50%"}, {"并发剩余", "60%"}},
		},
		{
			"未配置用量上限但有并发限制",
			`{"limits":[{"period":"concurrent","remaining_percent":100}]}`,
			[]Row{{"并发剩余", "100%"}},
		},
		{
			"最大花费保留精度",
			`{"limits":[],"spent_usd":"9223372036854.775807"}`,
			[]Row{{"累计花费", "$9223372036854.775807"}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := decodeResult([]byte(tc.body))
			if err != nil {
				t.Fatal(err)
			}
			rows := r.Rows()
			if rows == nil || !slices.Equal(rows, tc.rows) {
				t.Errorf("显示项错误，得到 %+v，期望 %+v", rows, tc.rows)
			}
			if tc.name == "新版以 limits 为准" && (r.FiveHour.RemainingPercent.String() != "80" || r.Weekly.RemainingPercent.String() != "99") {
				t.Errorf("新版兼容字段未保留：%+v", r)
			}
		})
	}
}

func TestDecodeInvalidNewQuota(t *testing.T) {
	const daily = `{"period":"daily","remaining_percent":30}`
	for _, body := range []string{
		`{"limits":null,"spent_usd":"0.00"}`,
		`{"limits":{},"spent_usd":"0.00"}`,
		`{"limits":[]}`,
		`{"limits":[null]}`,
		`{"limits":[{"period":"unknown","remaining_percent":1}]}`,
		`{"limits":[` + daily + `,` + daily + `]}`,
		`{"limits":[{"period":"weekly","remaining_percent":50},` + daily + `]}`,
		`{"limits":[{"period":"daily","window_minutes":null,"remaining_percent":30}]}`,
		`{"limits":[{"period":"daily","window_minutes":90,"remaining_percent":30}]}`,
		`{"limits":[{"period":"window","remaining_percent":30}]}`,
		`{"limits":[{"period":"window","window_minutes":0,"remaining_percent":30}]}`,
		`{"limits":[{"period":"window","window_minutes":1441,"remaining_percent":30}]}`,
		`{"limits":[{"period":"window","window_minutes":"90","remaining_percent":30}]}`,
		`{"limits":[{"period":"window","window_minutes":90.5,"remaining_percent":30}]}`,
		`{"limits":[{"period":"weekly","remaining_percent":null}]}`,
		`{"limits":[{"period":"weekly","remaining_percent":"34"}]}`,
		`{"limits":[{"period":"weekly","remaining_percent":100.000000000000000000000001}]}`,
		`{"limits":[{"period":"weekly","remaining_percent":-1}]}`,
		`{"limits":[{"period":"weekly"}]}`,
		`{"limits":[` + daily + `],"spent_usd":"12.00"}`,
		`{"limits":[{"period":"concurrent","remaining_percent":100}],"spent_usd":"12.00"}`,
		`{"limits":[{"period":"total","remaining_percent":100}],"spent_usd":"12.00"}`,
		strings.TrimSuffix(goodBody, "}") + `,"spent_usd":"0.00"}`,
		strings.TrimSuffix(goodBody, "}") + `,"limits":[]}`,
	} {
		if r, err := decodeResult([]byte(body)); !reflect.DeepEqual(r, Result{}) || err != errReply {
			t.Errorf("畸形新版结果被接受：%s，得到 %+v %v", body, r, err)
		}
	}
	for _, amount := range []string{
		`null`, `1.23`, `""`, `"0.0"`, `"01.00"`, `"0.0000000"`, `"-1.00"`, `"1:00"`, `"1e2.34"`,
		`"$1.00"`, `"1.00 "`, `"Bearer private"`, `"9223372036854.775808"`, `"10000000000000.00"`,
	} {
		body := `{"limits":[],"spent_usd":` + amount + `}`
		if _, err := decodeResult([]byte(body)); err != errReply {
			t.Errorf("畸形美元金额被接受：%s", amount)
		}
	}
}

func TestQueryNewQuotaReturnsOnlyDisplayRows(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"limits":[{"period":"daily","remaining_percent":12.50,"secret":"hidden"}],"unexpected":"other secret"}`)
	}))
	defer server.Close()
	r, err := Query(t.Context(), server.URL, testKey)
	if err != nil {
		t.Fatal(err)
	}
	wire, err := json.Marshal(r.Rows())
	if err != nil || string(wire) != `[{"label":"今日剩余","value":"12.50%"}]` {
		t.Fatalf("展示结果应仅包含标签和值：%s %v", wire, err)
	}
}
