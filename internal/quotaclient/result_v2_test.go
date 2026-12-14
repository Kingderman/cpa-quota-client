package quotaclient

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"

	"github.com/Kingderman/cpa-quota-client/internal/money"
)

const quotaV2ExampleA = `{"quota_version":2,"limits":[
{"period":"window","window_minutes":300,"limit_usd":"20.00","remaining_usd":"12.345678"},
{"period":"daily","limit_usd":"50.00","remaining_usd":"37.65"},
{"period":"weekly","limit_usd":"200.00","remaining_usd":"0.00"},
{"period":"total","limit_usd":"500.00","remaining_usd":"500.00"}
]}`

func TestQuotaV2DocumentExamples(t *testing.T) {
	for _, tc := range []struct {
		name, body       string
		percent, amounts []Row
		emptyMoney       bool
	}{
		{"A", quotaV2ExampleA, []Row{{"5 小时剩余", "61.7%"}, {"今日剩余", "75.3%"}, {"本周剩余", "0.0%"}, {"总额度剩余", "100.0%"}},
			[]Row{{"5 小时剩余", "$12.345678"}, {"今日剩余", "$37.65"}, {"本周剩余", "$0.00"}, {"总额度剩余", "$500.00"}}, false},
		{"B", `{"quota_version":2,"limits":[],"spent_usd":"12.345678"}`,
			[]Row{{"累计花费", "$12.345678"}}, []Row{{"累计花费", "$12.345678"}}, false},
		{"B-zero", `{"quota_version":2,"limits":[],"spent_usd":"0.00"}`,
			[]Row{{"累计花费", "$0.00"}}, []Row{{"累计花费", "$0.00"}}, false},
		{"C", `{"quota_version":2,"limits":[]}`, []Row{}, []Row{}, true},
		{"total only", `{"quota_version":2,"limits":[{"period":"total","limit_usd":"3.00","remaining_usd":"1.00"}]}`,
			[]Row{{"总额度剩余", "33.3%"}}, []Row{{"总额度剩余", "$1.00"}}, false},
		{"zero cap", `{"quota_version":2,"limits":[{"period":"daily","limit_usd":"0.00","remaining_usd":"0.00"}]}`,
			[]Row{{"今日剩余", "0.0%"}}, []Row{{"今日剩余", "$0.00"}}, false},
		{"micro and custom window", `{"quota_version":2,"limits":[{"period":"window","window_minutes":90,"limit_usd":"0.000003","remaining_usd":"0.000001"}]}`,
			[]Row{{"90 分钟剩余", "33.3%"}}, []Row{{"90 分钟剩余", "$0.000001"}}, false},
		{"truncate tiny, not exhausted", `{"quota_version":2,"limits":[{"period":"window","window_minutes":240,"limit_usd":"99.00","remaining_usd":"0.000001","remaining_percent":100}]}`,
			[]Row{{"4 小时剩余", "0.0%"}}, []Row{{"4 小时剩余", "$0.000001"}}, false},
		{"max integer, shuffled", `{"quota_version":2,"limits":[{"period":"total","limit_usd":"9223372036854.775807","remaining_usd":"9223372036854.775806"},{"period":"monthly","limit_usd":"9223372036854.775807","remaining_usd":"9223372036854.775807"}]}`,
			[]Row{{"本月剩余", "100.0%"}, {"总额度剩余", "99.9%"}}, []Row{{"本月剩余", "$9223372036854.775807"}, {"总额度剩余", "$9223372036854.775806"}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := decodeResult([]byte(tc.body))
			if err != nil || !r.MonetaryPercent() || r.NoMonetaryLimits() != tc.emptyMoney ||
				!reflect.DeepEqual(r.Rows(), tc.percent) || !reflect.DeepEqual(r.AmountRows(), tc.amounts) {
				t.Fatalf("percent=%v, USD=%v, empty=%v, err=%v", r.Rows(), r.AmountRows(), r.NoMonetaryLimits(), err)
			}
		})
	}
}

func TestQuotaV2RejectsBadSnapshots(t *testing.T) {
	const goodRow = `{"period":"weekly","limit_usd":"10.00","remaining_usd":"5.00"}`
	for _, b := range []string{
		`{"quota_version":2}`,
		`{"quota_version":2,"limits":null}`,
		`{"quota_version":2,"limits":{}}`,
		`{"quota_version":2,"limits":[null]}`,
		`{"quota_version":2,"limits":[` + goodRow + `,` + goodRow + `]}`,
		`{"quota_version":2,"limits":[` + goodRow + `],"spent_usd":"0.00"}`,
		`{"quota_version":2,"limits":[],"spent_usd":null}`,
		`{"quota_version":2,"limits":[{"period":"window","limit_usd":"10.00","remaining_usd":"5.00"}]}`,
		`{"quota_version":2,"limits":[{"period":"window","window_minutes":0,"limit_usd":"10.00","remaining_usd":"5.00"}]}`,
		`{"quota_version":2,"limits":[{"period":"window","window_minutes":90.1,"limit_usd":"10.00","remaining_usd":"5.00"}]}`,
		`{"quota_version":2,"limits":[{"period":"weekly","window_minutes":null,"limit_usd":"10.00","remaining_usd":"5.00"}]}`,
		`{"quota_version":2,"limits":[{"period":"concurrent","limit_usd":"10.00","remaining_usd":"5.00"}]}`,
		`{"quota_version":2,"limits":[{"period":"total","remaining_usd":"5.00","remaining_percent":50}]}`,
		`{"quota_version":2,"limits":[{"period":"total","limit_usd":"10.00","remaining_percent":50}]}`,
	} {
		got, err := decodeResult([]byte(b))
		if !errors.Is(err, errQuotaData) || len(got.Rows()) != 0 || len(got.AmountRows()) != 0 {
			t.Fatalf("invalid response was not rejected: %v %v", got, err)
		}
	}
	for _, sides := range [][2]string{
		{`"0.00"`, `"0.000001"`}, {`"5.00"`, `"5.000001"`},
		{`"-0.01"`, `"0.00"`}, {`"20.00"`, `"-0.00"`},
		{`"02.00"`, `"1.00"`}, {`"2.0"`, `"1.00"`}, {`"2.00"`, `"1.0000000"`},
		{`2.00`, `"1.00"`}, {`"2.00"`, `1`}, {`"2.00"`, `"1e-6"`},
		{`"9223372036854.775808"`, `"0.00"`}, {`"9223372036854.775807"`, `"9223372036854.775808"`},
		{`"2.00"`, `"$1.00"`}, {`"2.00"`, `"1,000.00"`},
	} {
		b := fmt.Sprintf(`{"quota_version":2,"limits":[{"period":"weekly","limit_usd":%s,"remaining_usd":%s}]}`, sides[0], sides[1])
		if _, err := decodeResult([]byte(b)); !errors.Is(err, errQuotaData) {
			t.Errorf("accepted invalid exact arithmetic input %v", sides)
		}
	}
	for _, version := range []string{`1`, `99`, `null`, `"2"`, `2.0`, `true`} {
		b := fmt.Sprintf(`{"quota_version":%s,"limits":[{"period":"weekly","remaining_percent":80}]}`, version)
		if _, err := decodeResult([]byte(b)); !errors.Is(err, errQuotaVersion) {
			t.Errorf("unsupported version bypassed via the legacy parser: %s; %v", version, err)
		}
	}
}

func TestQuotaLegacyBalancesWithoutCap(t *testing.T) {
	for _, response := range []string{
		`{"limits":[{"period":"window","window_minutes":300,"remaining_usd":"12.345678"},{"period":"weekly","remaining_percent":42.50,"remaining_usd":"2.10"}]}`,
		`{"five_hour":{"status":"limited","remaining_usd":"12.345678"},"weekly":{"status":"limited","remaining_percent":42.50,"remaining_usd":"2.10"}}`,
		`{"five_hour":{"status":"limited","remaining_percent":null,"remaining_usd":"12.345678"},"weekly":{"status":"limited","remaining_percent":42.50,"remaining_usd":"2.10"}}`,
	} {
		r, err := decodeResult([]byte(response))
		if err != nil || r.MonetaryPercent() ||
			!reflect.DeepEqual(r.Rows(), []Row{{"5 小时剩余", "暂不可用"}, {"本周剩余", "42.50%"}}) ||
			!reflect.DeepEqual(r.AmountRows(), []Row{{"5 小时剩余", "$12.345678"}, {"本周剩余", "$2.10"}}) {
			t.Errorf("legacy: %v; %v; %v", r.Rows(), r.AmountRows(), err)
		}
	}
}

func TestQuotaV2QueryTakesFreshDenominatorWithoutLegacyHeader(t *testing.T) {
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != quotaPath || r.URL.RawQuery != "" ||
			r.Header.Get("Authorization") != "Bearer "+testKey ||
			r.Header.Get("X-CPA-Include-Quota-Amounts") != "" || r.Header.Get("Cache-Control") != "no-store" {
			t.Error("unexpected quota request")
		}
		n := calls.Add(1)
		if n == 3 {
			fmt.Fprint(w, `{"quota_version":2,"limits":[{"period":"total","remaining_usd":"10.00"}]}`)
			return
		}
		cap := "20.00"
		if n == 2 {
			cap = "40.00"
		}
		fmt.Fprintf(w, `{"quota_version":2,"limits":[{"period":"total","limit_usd":%q,"remaining_usd":"10.00"}]}`, cap)
	}))
	defer s.Close()
	for i, want := range []string{"50.0%", "25.0%"} {
		r, err := Query(t.Context(), s.URL, testKey)
		if err != nil || len(r.Rows()) != 1 || r.Rows()[0].Value != want ||
			r.AmountRows()[0].Value != "$10.00" || r.Rows()[0].Value != want ||
			calls.Load() != int32(i+1) {
			t.Fatalf("refresh #%d: %v / %v, %v, HTTP calls=%d", i, r.Rows(), r.AmountRows(), err, calls.Load())
		}
	}
	r, err := Query(t.Context(), s.URL, testKey)
	if !errors.Is(err, errQuotaData) || len(r.Rows()) != 0 || len(r.AmountRows()) != 0 || calls.Load() != 3 {
		t.Fatalf("invalid refresh must not reuse prior snapshot: %v; %v", r, err)
	}
}

func TestQuotaV2PercentMatchesBigIntOracle(t *testing.T) {
	rng := rand.New(rand.NewPCG(13, 2))
	for i := range 2000 {
		cap := int64(rng.Uint64N(math.MaxInt64) + 1)
		left := int64(rng.Uint64N(uint64(cap) + 1))
		if i%5 == 0 {
			cap = math.MaxInt64
			left = cap - int64(i)
		}
		num := new(big.Int).Mul(big.NewInt(left), big.NewInt(1000))
		n := num.Quo(num, big.NewInt(cap)).Int64()
		if got := monetaryPercent(money.Micro(cap), money.Micro(left)).String(); got != fmt.Sprintf("%d.%d", n/10, n%10) {
			t.Fatalf("cap=%d left=%d percent=%s; oracle=%d", cap, left, got, n)
		}
	}
}
