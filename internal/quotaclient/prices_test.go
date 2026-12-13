package quotaclient

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const samplePrice = `{"model":"示例/model-1","currency":"USD","input_micro":1234567,"output_micro":9223372036854775807,"cache_read_micro":1,"cache_creation_micro":0}`

func TestHTTPPrices(t *testing.T) {
	var provider PriceProvider = HTTPPriceProvider{}
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.RequestURI != "/team/v0/resource/plugins/cpa-usage-manager/prices" ||
			!slices.Equal(r.Header.Values("Authorization"), []string{"Bearer " + testKey}) ||
			r.Header.Get("Accept") != "application/json" || r.Header.Get("Cache-Control") != "no-store" ||
			r.Header.Get("Cookie") != "" || r.Header.Get("X-API-Key") != "" || r.ContentLength != 0 {
			t.Error("价目表只应使用同源资源路径和单个 Bearer")
		}
		w.Header().Set("Content-Type", "application/json")
		if calls.Add(1) == 1 {
			fmt.Fprintf(w, `{"items":[%s,%s]}`, samplePrice, strings.Replace(samplePrice, "USD", "CNY", 1))
			return
		}
		fmt.Fprint(w, `{"items":[]}`)
	}))
	defer s.Close()
	got, err := provider.Fetch(t.Context(), s.URL+"/team/v1/", testKey)
	row := Price{Model: "示例/model-1", Currency: "USD", InputMicro: 1234567, OutputMicro: math.MaxInt64, CacheReadMicro: 1}
	cny := row
	cny.Currency = "CNY"
	if err != nil || !slices.Equal(got, []Price{row, cny}) || calls.Load() != 1 {
		t.Fatalf("取价失败或丢失精度：%v，%v", got, err)
	}
	got, err = provider.Fetch(t.Context(), s.URL+"/team", testKey)
	if err != nil || got == nil || len(got) != 0 || calls.Load() != 2 {
		t.Fatal("空表应成功返回零行，不能重用之前的价格")
	}
}

func TestFormatPrice(t *testing.T) {
	for micro, want := range map[int64]string{
		0: "0.00", 1: "0.000001", 10000: "0.01", 1000000: "1.00", 1250000: "1.25",
		1234500: "1.2345", 1234567: "1.234567", math.MaxInt64: "9223372036854.775807",
	} {
		if got := FormatPrice(micro); got != want {
			t.Errorf("FormatPrice(%d) = %s，期望 %s", micro, got, want)
		}
	}
}

func TestPricesRejectInvalidRowsAndEnvelopes(t *testing.T) {
	valid := `{"items":[` + samplePrice + `]}`
	change := func(before, after string) string {
		return strings.Replace(valid, before, after, 1)
	}
	bad := []string{
		"", "null", "{}", "[]", valid + "{}", valid + "x", `{"items":null}`, `{"items":[null]}`,
		`{"items":[],"items":[]}`, `{"items":[],"other":"ignored?"}`, `{"items":[` + samplePrice + `,{}]}`,
		change("USD", "EUR"), change("USD", "usd"), change(`"USD"`, "null"),
		change(`"model":`, `"model":"other","model":`), change(`"model":`, `"private":"data","model":`),
		change(`"input_micro":`, `"input_micro":0,"input_micro":`), change(`,"cache_creation_micro":0`, ""),
		change(`"input_micro"`, `"INPUT_MICRO"`), change(`"cache_read_micro":1`, `"cache_read_micro":null`),
	}
	bad = append(bad, `{"items":[`+samplePrice+`,`+strings.Replace(samplePrice, "model-1", "MODEL-1", 1)+`]}`)
	for _, value := range []string{"null", "-1", "1e2", "1.5", `"100"`, "true", "9223372036854775808", "[]", "{}"} {
		bad = append(bad, change("1234567", value))
	}
	for _, name := range []string{"", " ", " model", "model ", "<b>", `x\u0000z`, `x\u202Ey`, `x\ny`, `\uD800`, "\xff", strings.Repeat("a", 129),
		"prefix/" + strings.ToUpper(testKey), "cum-0123456789abcdef-" + strings.Repeat("A", 43)} {
		bad = append(bad, change("示例/model-1", name))
	}
	for i, input := range bad {
		if rows, err := decodePrices([]byte(input), testKey); !errors.Is(err, errPricesReply) || rows != nil {
			t.Fatalf("错误响应 %d 未被整表拒绝", i)
		}
	}
}

func TestPriceModelCredentials(t *testing.T) {
	// 上游可能把凭据混进渠道前缀、模型标识或别名。响应中有正常行也必须拒绝整表。
	decode := func(name string) ([]Price, error) {
		second := strings.Replace(samplePrice, "示例/model-1", name, 1)
		return decodePrices([]byte(`{"items":[`+samplePrice+`,`+second+`]}`), testKey)
	}
	synthetic := strings.Repeat("Synthetic7", 3)
	for i, name := range []string{
		"sk-" + synthetic, "provider/SK-" + synthetic, "team/sub/sK-proj-" + synthetic,
		"sk-example/model", "provider:Sk-example", "provider@SK-example", "模型 (sk-example)",
		"provider.Sk-example", "provider_sk-example", "provider-sk-example", "provider+sk-example",
		"CuM-other-example", "渠道/cum-other-example", "provider BeArEr " + synthetic,
		"vendor/X-API-Key:" + synthetic, "API_KEY: " + synthetic, "Authorization: " + synthetic,
	} {
		if rows, err := decode(name); rows != nil || err != errPricesReply {
			t.Errorf("应以固定错误拒绝含凭据的价目表，样例 %d", i)
		}
	}
	for _, name := range []string{
		"task-fast", "渠道/task-fast", "team/multi-task-fast", "MASK-feature",
		"provider/gpt-5.4-codex-2026-12-01", "normal/" + strings.Repeat("modelv1234", 10),
	} {
		if rows, err := decode(name); err != nil || len(rows) != 2 || rows[1].Model != name {
			t.Errorf("合法模型名被误删 %q", name)
		}
	}
}

func TestPriceCountLimit(t *testing.T) {
	var b strings.Builder
	b.WriteString(`{"items":[`)
	for i := 0; i <= maxPrices; i++ {
		if i == maxPrices {
			rows, err := decodePrices([]byte(b.String()+`]}`), testKey)
			if err != nil || len(rows) != maxPrices {
				t.Fatal("应接受刚好达到行数上限的价目表")
			}
		}
		if i != 0 {
			b.WriteByte(',')
		}
		b.WriteString(strings.Replace(samplePrice, "model-1", fmt.Sprintf("model-%d", i), 1))
	}
	b.WriteString(`]}`)
	if rows, err := decodePrices([]byte(b.String()), testKey); err != errPricesReply || rows != nil {
		t.Fatal("行数超限应拒绝整表")
	}
}

func TestHTTPPricesGuards(t *testing.T) {
	provider := HTTPPriceProvider{}
	var redirected atomic.Bool
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { redirected.Store(true) }))
	defer target.Close()
	for _, status := range []int{200, 204, 301, 307, 401, 403, 404, 500, 501} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Location", target.URL+"/secret")
				w.WriteHeader(status)
				fmt.Fprint(w, "private diagnostic "+testKey)
			}))
			defer s.Close()
			rows, err := provider.Fetch(t.Context(), s.URL, testKey)
			if err == nil || rows != nil || errors.Is(err, ErrPricesUnavailable) != (status == 404 || status == 501) ||
				strings.Contains(err.Error(), testKey) || strings.Contains(err.Error(), "private") ||
				strings.Contains(err.Error(), s.URL) || strings.Contains(err.Error(), target.URL) || redirected.Load() {
				t.Fatal("必须区分未开通和同步失败，并阻止重定向和错误信息泄露")
			}
		})
	}
	for _, cfg := range []Settings{
		{ServerURL: target.URL, APIKey: "wrong-secret"}, {ServerURL: target.URL + "/" + testKey, APIKey: testKey},
		{ServerURL: target.URL + "?key=example", APIKey: testKey}, {ServerURL: "http://example.test", APIKey: testKey},
	} {
		if _, err := provider.Fetch(t.Context(), cfg.ServerURL, cfg.APIKey); err == nil || cfg.Validate() != err || redirected.Load() {
			t.Fatal("保存前校验和同步都应在网络请求前拒绝无效设置")
		}
	}
}

func TestHTTPPricesBoundedReadAndCancellation(t *testing.T) {
	provider := HTTPPriceProvider{}
	started := make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"items":[]}`)
		w.(http.Flusher).Flush() // 不提供 Content-Length，验证实际读取上限和取消。
		if r.URL.Path == pricesPath {
			fmt.Fprint(w, strings.Repeat(" ", maxPricesReply))
			return
		}
		close(started)
		<-r.Context().Done()
	}))
	defer s.Close()
	if rows, err := provider.Fetch(t.Context(), s.URL, testKey); err != errPricesReply || rows != nil {
		t.Fatal("应拒绝分块传输的超大响应")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := provider.Fetch(ctx, s.URL+"/wait", testKey)
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("服务器未收到请求")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("未正确处理取消：%v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("取消同步后未能及时结束")
	}
}
