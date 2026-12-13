package quotaclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const testKey = "cum-test-only_synthetic"
const goodBody = `{"five_hour":{"status":"limited","remaining_percent":0.10},"weekly":{"status":"limited","remaining_percent":100.0}}`

func TestQueryUserKeyOnlyAndServerNumberUnchanged(t *testing.T) {
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "GET" || r.URL.Path != "/team"+quotaPath || r.URL.RawQuery != "" || r.Header.Get("Authorization") != "Bearer "+testKey || r.Header.Get("Cookie") != "" || r.Header.Get("X-API-Key") != "" || r.Header.Get("Cache-Control") != "no-store" {
			t.Error("请求应仅携带自有的 Bearer，路径不可选择用户或投递到管理接口")
		}
		fmt.Fprint(w, goodBody)
	}))
	defer s.Close()
	// 这是客户端实际入口，包括本机 HTTP 拨号（不需要 DNS）和常用 /v1 base。
	u, _ := url.Parse(s.URL)
	_, port, _ := net.SplitHostPort(u.Host)
	got, err := Query(t.Context(), "http://localhost:"+port+"/team/v1/", testKey)
	if err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 || got.FiveHour.Status != "limited" || got.FiveHour.RemainingPercent.String() != "0.10" || got.Weekly.RemainingPercent.String() != "100.0" {
		t.Fatalf("百分比未原样传递：%+v", got)
	}
	b, err := json.Marshal(got)
	if err != nil || string(b) != goodBody {
		t.Fatalf("插件应能同样转发数字精度: %s %v", b, err)
	}
}

func TestQueryStatesAndNumbers(t *testing.T) {
	for _, tc := range []struct{ five, week string }{
		{`{"status":"unlimited","remaining_percent":null}`, `{"status":"unlimited","remaining_percent":null}`},
		{`{"status":"not_five_hour","remaining_percent":null}`, `{"status":"limited","remaining_percent":0}`},
		{`{"status":"limited","remaining_percent":2.40e1}`, `{"status":"limited","remaining_percent":99.99}`},
	} {
		b := `{"five_hour":` + tc.five + `,"weekly":` + tc.week + `}`
		r, err := decodeResult([]byte(b))
		if err != nil {
			t.Fatalf("合法结果：%v", err)
		}
		out, err := json.Marshal(r)
		if err != nil || string(out) != b {
			t.Errorf("数值/状态变化：%s", out)
		}
	}
	for _, w := range []string{
		`{}`, `null`, `{"status":"limited"}`, `{"status":"unlimited"}`, `{"status":"unlimited","remaining_percent":100}`,
		`{"status":"limited","remaining_percent":null}`, `{"status":"limited","remaining_percent":"40"}`, `{"status":"limited","remaining_percent":-1}`,
		`{"status":"limited","remaining_percent":100.000000000000000000000001}`, `{"status":"limited","remaining_percent":1e10000000000}`,
		`{"status":"other","remaining_percent":20}`, `{"status":"limited","remaining_percent":{"value":4}}`,
	} {
		b := `{"five_hour":` + w + `,"weekly":{"status":"limited","remaining_percent":2}}`
		if r, err := decodeResult([]byte(b)); err != errReply || !reflect.DeepEqual(r, Result{}) {
			t.Errorf("不应接受 %s: %+v %v", w, r, err)
		}
	}
	for _, bad := range []string{`{}`, `null`, `[]`, goodBody + `{}`, strings.Replace(goodBody, `"limited","remaining_percent":100.0`, `"not_five_hour","remaining_percent":null`, 1)} {
		if _, err := decodeResult([]byte(bad)); err != errReply {
			t.Errorf("无效响应不应显示为两条余额：%s", bad)
		}
	}
}

func TestQueryRefusesUntrustedDestinationsAndCredentials(t *testing.T) {
	for _, input := range []string{
		"", "//127.0.0.1", "file:///tmp/local", "http://example.com", "http://localhost.example.com", "http://127.example",
		"http://192.168.1.50", "http://localhost.", "http://[fe80::1]", "https://", "https://:123",
		"http://someone@localhost", "https://person:secret@example.test", "https://example.test?", "https://example.test#",
		"https://example.test?a=b", "https://example.test/site#frag", "https://example.test/cum-0123456789abcdef-" + strings.Repeat("a", 43), "http://localhost:65536", "http://localhost:0", "http://localhost:",
		"https://example.test/../x", "https://example.test/%2f%2Felsewhere", "https://example.test//other", `https://example.test\other`,
	} {
		if _, err := normalizeBase(input); !errors.Is(err, errURL) {
			t.Errorf("不应接受 %q", input)
		}
	}
	for input, want := range map[string]string{
		"https://cum-quota-service.example": "https://cum-quota-service.example", "https://example.test": "https://example.test", "https://example.test/": "https://example.test",
		"https://example.test/team/a-v1": "https://example.test/team/a-v1", "https://example.test/tenant-1/v1/": "https://example.test/tenant-1",
		"http://127.2.3.4": "http://127.2.3.4", "http://[::1]:8317": "http://[::1]:8317",
	} {
		got, err := normalizeBase(input)
		if err != nil || got.String() != want {
			t.Errorf("规范化 %q: %v, %v", input, got, err)
		}
	}
	var requests atomic.Int32
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests.Add(1) }))
	defer local.Close()
	for _, key := range []string{"", "sk-not-a-cpa-key", "admin-secret", "cum-onlykid", "cum--x", "cum-x-", "cum-test-not\naheader", "cum-test-a b", "cum-test-a,b", "cum-test-" + strings.Repeat("x", 512)} {
		if _, err := Query(t.Context(), local.URL, key); err != errKey {
			t.Errorf("未拦截非本插件 Key")
		}
	}
	if _, err := Query(t.Context(), local.URL+"/path-"+testKey+"-extra", testKey); err != errURL {
		t.Fatal("不得把本次提供的 Key 放进请求路径")
	}
	if requests.Load() != 0 {
		t.Fatal("校验失败却发出了请求")
	}
}

func TestQueryNeverFollowsRedirect(t *testing.T) {
	var hits atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer other.Close()
	for _, target := range []string{other.URL + "/same-test-domain", "/elsewhere"} {
		t.Run(fmt.Sprint(len(target)), func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != quotaPath {
					hits.Add(1)
					return
				}
				w.Header().Set("Location", target)
				w.WriteHeader(http.StatusTemporaryRedirect)
				fmt.Fprint(w, testKey)
			}))
			defer s.Close()
			got, err := Query(t.Context(), s.URL, testKey)
			if err == nil || !reflect.DeepEqual(got, Result{}) || strings.Contains(err.Error(), testKey) || strings.Contains(err.Error(), target) {
				t.Fatal("重定向必须被安全拦截")
			}
		})
	}
	if hits.Load() != 0 {
		t.Fatalf("重定向目标共收到 %d 个请求，应为零", hits.Load())
	}
}

func TestQuerySafeErrorsLimitsAndCancellation(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		msg    string
	}{
		"fault": {500, testKey + " private server stack"}, "auth": {401, testKey}, "missing": {404, testKey},
		"html": {200, "<body>" + testKey + "</body>"}, "too long": {200, goodBody + strings.Repeat(" ", maxReply)},
	} {
		t.Run(name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(tc.status); fmt.Fprint(w, tc.msg) }))
			defer s.Close()
			v, err := Query(t.Context(), s.URL, testKey)
			if err == nil || !reflect.DeepEqual(v, Result{}) || strings.Contains(err.Error(), testKey) || strings.Contains(err.Error(), s.URL) {
				t.Fatal("缺少安全错误")
			}
		})
	}
	t.Run("canceled", func(t *testing.T) {
		start := make(chan struct{})
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { close(start); <-r.Context().Done() }))
		defer s.Close()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan error, 1)
		go func() { _, err := Query(ctx, s.URL, testKey); done <- err }()
		select {
		case <-start:
		case <-time.After(2 * time.Second):
			t.Fatal("未收到请求")
		}
		cancel()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Errorf("取消：%v", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("未响应取消")
		}
	})
	t.Run("certificate", func(t *testing.T) {
		var hits atomic.Int32
		s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
		defer s.Close()
		_, err := Query(t.Context(), s.URL, testKey)
		if err != errNetwork || hits.Load() != 0 {
			t.Fatal("不得跳过 TLS 证书校验")
		}
	})
}
