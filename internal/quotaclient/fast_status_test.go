package quotaclient

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestFastStatusRequest(t *testing.T) {
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte("resp_synthetic")))
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "GET" || r.RequestURI != "/team"+fastStatusPath || r.ContentLength != 0 ||
			r.Header.Get("Authorization") != "Bearer "+testKey || r.Header.Get("Cache-Control") != "no-store" ||
			r.Header.Get("X-CPA-Include-Discounts") != "" || strings.Contains(fmt.Sprint(r.Header), hash) {
			t.Error("回执请求应只带密钥，不上报本机标识或请求明细")
		}
		fmt.Fprintf(w, `{"items":[{"response_hash":%q,"service_tier":"priority","remaining_ms":12000}]}`, hash)
	}))
	defer server.Close()
	got, err := FastStatus(t.Context(), server.URL+"/team/v1", testKey)
	if err != nil || len(got) != 1 || got[hash] != 12*time.Second {
		t.Fatalf("回执错误 %v %v", got, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = FastStatus(ctx, server.URL, testKey); !errors.Is(err, context.Canceled) {
		t.Fatal("应响应取消")
	}
	if _, err = FastStatus(t.Context(), server.URL, "invalid"); err == nil || calls.Load() != 1 {
		t.Fatal("无效 Key 不应请求")
	}
}

func TestFastStatusFailures(t *testing.T) {
	for _, code := range []int{200, 301, 401, 403, 404, 500, 501} {
		var calls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			w.Header().Set("Location", "/other")
			w.WriteHeader(code)
			fmt.Fprint(w, testKey+strings.Repeat("x", maxReply))
		}))
		got, err := FastStatus(t.Context(), server.URL, testKey)
		server.Close()
		if got != nil || err == nil || strings.Contains(err.Error(), testKey) || calls.Load() != 1 ||
			errors.Is(err, ErrFastStatusUnavailable) != (code == 404 || code == 501) {
			t.Errorf("错误状态 %d 未安全拒绝", code)
		}
	}
}

func TestFastStatusAndPerformanceAreSeparate(t *testing.T) {
	receipt := fmt.Sprintf(`{"items":[{"response_hash":"%064x","service_tier":"priority","remaining_ms":2000}]}`, 1)
	mixed := receipt[:len(receipt)-1] + "," + performanceSample[1:]
	for _, body := range []string{performanceSample, mixed} {
		if got, err := decodeFastStatus([]byte(body)); got != nil || !errors.Is(err, errFastStatus) {
			t.Error("性能查询结果不能用作加速回执")
		}
	}
	for _, body := range []string{receipt, performanceSample[:len(performanceSample)-1] + "," + receipt[1:]} {
		if got, err := decodePerformance([]byte(body)); got != nil || !errors.Is(err, errPerformanceReply) {
			t.Error("加速回执不能混入性能查询结果")
		}
	}
}

func TestFastStatusWire(t *testing.T) {
	hash := strings.Repeat("ab", 32)
	item := `{"service_tier":"fast","remaining_ms":1,"response_hash":"` + hash + `"}`
	body := func(s string) string { return `{"items":[` + s + `]}` }
	empty, err := decodeFastStatus([]byte(body("")))
	if err != nil || len(empty) != 0 {
		t.Fatal("空回执应合法")
	}
	got, err := decodeFastStatus([]byte(body(item)))
	if err != nil || got[hash] != time.Millisecond {
		t.Fatal("fast 及最短有效期应被接受")
	}
	var rows []string
	for i := range 65 {
		rows = append(rows, fmt.Sprintf(`{"response_hash":"%064x","remaining_ms":15000,"service_tier":"priority"}`, i))
	}
	if got, err := decodeFastStatus([]byte(body(strings.Join(rows[:64], ",")))); err != nil || len(got) != 64 {
		t.Fatal("64 项上限应有效")
	}
	bad := []string{"", "null", "{}", `{"items":null}`, `{"items":[],"items":[]}`, body(item) + body(""), body(item + "," + item), body(item + ",null"),
		body(strings.Join(rows, ",")), body(`{"active":true}`), body(strings.Replace(item, `"fast"`, `"fast","service_tier":"priority"`, 1))}
	for _, value := range []string{"-1", "0", "1.5", "1e2", "15001", "null", `"1000"`} {
		bad = append(bad, body(strings.Replace(item, ":1,", ":"+value+",", 1)))
	}
	for _, value := range []string{"", "default", "Fast", " priority", "standard", "auto"} {
		bad = append(bad, body(strings.Replace(item, "fast", value, 1)))
	}
	for _, value := range []string{"", hash[1:], hash + "a", strings.ToUpper(hash), strings.Repeat("z", 64)} {
		bad = append(bad, body(strings.Replace(item, hash, value, 1)))
	}
	for i, s := range bad {
		if got, err := decodeFastStatus([]byte(s)); got != nil || !errors.Is(err, errFastStatus) {
			t.Errorf("错误响应 %d 未完整拒绝", i)
		}
	}
}
