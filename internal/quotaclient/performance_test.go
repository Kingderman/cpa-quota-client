package quotaclient

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

const performanceSample = `{"latest":{"generation_ms":12500,"output_tokens":1280,"ttft_ms":680}}`

func TestQueryPerformance(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodGet || r.RequestURI != "/team/v0/resource/plugins/cpa-usage-manager/performance" ||
			r.Header.Get("Authorization") != "Bearer "+testKey || r.Header.Get("Accept") != "application/json" ||
			r.Header.Get("Cache-Control") != "no-store" || r.Header.Get("Cookie") != "" ||
			r.Header.Get("X-API-Key") != "" || r.Header.Get("X-CPA-Include-Discounts") != "" || r.ContentLength != 0 {
			t.Error("性能查询只能用 Bearer Key 读取固定资源")
		}
		fmt.Fprint(w, performanceSample)
	}))
	defer server.Close()

	p, err := QueryPerformance(t.Context(), server.URL+"/team/v1/", testKey)
	want := &Performance{OutputTokens: new(int64(1280)), GenerationMS: new(int64(12500)), TTFTMS: new(int64(680))}
	if err != nil || !reflect.DeepEqual(p, want) {
		t.Fatalf("原始读数不一致: %v %v", p, err)
	}
	if p, err := QueryPerformance(t.Context(), server.URL+"/"+testKey, testKey); p != nil || !errors.Is(err, errURL) {
		t.Fatal("应拦截 URL 中的 Key")
	}
	if p, err := QueryPerformance(t.Context(), server.URL, "management"); p != nil || !errors.Is(err, errKey) {
		t.Fatal("应拦截非插件 Key")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if p, err := QueryPerformance(ctx, server.URL, testKey); p != nil || !errors.Is(err, context.Canceled) {
		t.Fatal("取消后不应继续查询")
	}
	if calls.Load() != 1 {
		t.Fatal("额外发起了请求")
	}
}

func TestPerformanceErrorsRedactAndNeverRedirect(t *testing.T) {
	for _, tc := range []struct {
		code int
		body string
		want error
	}{
		{404, testKey, ErrPerformanceUnavailable},
		{401, testKey, nil}, {403, testKey, nil}, {503, testKey, nil}, {302, testKey, nil},
		{200, testKey, errPerformanceReply},
		{200, performanceSample + strings.Repeat(" ", maxReply), errPerformanceReply},
	} {
		var calls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			w.Header().Set("Location", "/redirect/"+testKey)
			w.WriteHeader(tc.code)
			fmt.Fprint(w, tc.body)
		}))
		p, err := QueryPerformance(t.Context(), server.URL, testKey)
		server.Close()
		if p != nil || err == nil || (tc.want != nil && !errors.Is(err, tc.want)) ||
			strings.Contains(err.Error(), testKey) || calls.Load() != 1 {
			t.Errorf("HTTP %d 的错误分类、脱敏或请求次数不正确", tc.code)
		}
	}
}

func TestPerformanceStrictWire(t *testing.T) {
	for _, tc := range []struct {
		body string
		want *Performance
	}{
		{`{"latest":null}`, nil},
		{`{"latest":{"output_tokens":null,"ttft_ms":null,"generation_ms":null}}`, &Performance{}},
		{`{"latest":{"output_tokens":0,"ttft_ms":null,"generation_ms":9223372036854775807}}`,
			&Performance{OutputTokens: new(int64(0)), GenerationMS: new(int64(math.MaxInt64))}},
	} {
		if p, err := decodePerformance([]byte(tc.body)); err != nil || !reflect.DeepEqual(p, tc.want) {
			t.Fatalf("未区分空记录、缺失值和实测值: %v %v", p, err)
		}
	}
	for _, body := range []string{
		``, `null`, `{}`, `{"Latest":null}`, `{"latest":{}}`, `{"latest":[]}`, `{"latest":null,"latest":null}`,
		`{"latest":{"output_tokens":1,"generation_ms":100}}`, `{"latest":null,"key":"x"}`,
		performanceSample + "{}", performanceSample + "#", performanceSample[:len(performanceSample)-1],
		strings.Replace(performanceSample, "1280", `1280,"output_\u0074okens":0`, 1),
		strings.Replace(performanceSample, "1280", `1280,"tps":102.4`, 1),
		strings.Replace(performanceSample, "ttft_ms", "TTFT_MS", 1),
		strings.Replace(performanceSample, "12500", "-1", 1),
		strings.Replace(performanceSample, "680", "0.1", 1),
		strings.Replace(performanceSample, "680", "1e3", 1),
		strings.Replace(performanceSample, "1280", "true", 1),
		strings.Replace(performanceSample, "1280", `"42"`, 1),
		strings.Replace(performanceSample, "1280", "9223372036854775808", 1),
	} {
		if p, err := decodePerformance([]byte(body)); p != nil || !errors.Is(err, errPerformanceReply) {
			t.Errorf("错误接受了无效性能数据 %q", body)
		}
	}
}
