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
			r.Header.Get("X-CPA-Fast-Receipt") != "outbound-v1" ||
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

func TestFastStatusOutboundWire(t *testing.T) {
	row := func(i int, outbound, response string) string {
		return fmt.Sprintf(`{"response_hash":"%064x","outbound_service_tier":%q,"response_service_tier":%s,"remaining_ms":9000}`, i, outbound, response)
	}
	body := func(rows ...string) []byte { return []byte(`{"items":[` + strings.Join(rows, ",") + `]}`) }
	for _, response := range []string{`"default"`, `"auto"`, `"priority"`, `"fast"`, `"flex"`, "null"} {
		got, err := decodeFastStatus(body(row(1, "priority", response), row(2, "fast", response)))
		if err != nil || len(got) != 2 || got[fmt.Sprintf("%064x", 1)] != 9*time.Second {
			t.Errorf("明确出站加速时应接受诊断档位 %s", response)
		}
	}
	valid := row(1, "priority", `"default"`)
	legacy := fmt.Sprintf(`{"response_hash":"%064x","service_tier":"priority","remaining_ms":100}`, 3)
	for i, invalid := range [][]byte{
		body(row(1, "default", `"priority"`)),
		body(row(1, "auto", `"fast"`)),
		body(row(1, "", `"priority"`)),
		body(row(1, "priority", `""`)),
		body(row(1, "priority", `"other"`)),
		body(row(1, "priority", "42")),
		body(strings.Replace(valid, `"outbound_service_tier":"priority",`, "", 1)),
		body(strings.Replace(valid, `"response_service_tier":"default",`, "", 1)),
		body(strings.Replace(valid, `,"remaining_ms":9000`, "", 1)),
		body(strings.Replace(valid, fmt.Sprintf(`"response_hash":"%064x",`, 1), "", 1)),
		body(strings.Replace(valid, `"remaining_ms"`, `"unknown":1,"remaining_ms"`, 1)),
		body(strings.Replace(valid, `"remaining_ms"`, `"response_service_tier":null,"remaining_ms"`, 1)),
		body(strings.Replace(valid, `"remaining_ms"`, `"service_tier":"priority","remaining_ms"`, 1)),
		body(valid, legacy),
		body(legacy, valid),
		body(valid, row(1, "fast", "null")),
	} {
		if got, err := decodeFastStatus(invalid); got != nil || !errors.Is(err, errFastStatus) {
			t.Errorf("错误的出站回执 %d 未完整拒绝", i+1)
		}
	}
}

func TestFastStatusActiveWire(t *testing.T) {
	hash := strings.Repeat("b", 64)
	completed := fmt.Sprintf(`{"response_hash":%q,"outbound_service_tier":"priority","response_service_tier":"default","remaining_ms":15000}`, hash)
	got, err := decodeFastReceipts(fmt.Appendf(nil, `{"active":[%q],"items":[%s]}`, hash, completed))
	if err != nil || got.Legacy || len(got.Active) != 1 || got.Completed[hash] != 15*time.Second {
		t.Fatal("应同时接受进行中轮次和完成后的响应两类摘要")
	}
	if _, ok := got.Active[hash]; !ok {
		t.Fatal("未正确解码进行中轮次")
	}
	activeOnly, err := decodeFastReceipts(fmt.Appendf(nil, `{"items":[],"active":[%q]}`, hash))
	if err != nil || len(activeOnly.Active) != 1 || len(activeOnly.Completed) != 0 {
		t.Fatal("进行中提示不依赖已有完成的回执")
	}
	legacy := fmt.Sprintf(`{"response_hash":%q,"service_tier":"priority","remaining_ms":15000}`, hash)
	old, err := decodeFastReceipts(fmt.Appendf(nil, `{"items":[%s]}`, legacy))
	if err != nil || !old.Legacy || old.Active != nil {
		t.Fatal("应维持旧回执协议兼容")
	}
	var many []string
	for i := range maxFastReceipts + 1 {
		many = append(many, fmt.Sprintf(`"%064x"`, i))
	}
	got, err = decodeFastReceipts(fmt.Appendf(nil, `{"items":[],"active":[%s]}`, strings.Join(many[:maxFastReceipts], ",")))
	if err != nil || len(got.Active) != maxFastReceipts {
		t.Fatal("应接受有界的批量轮次确认")
	}
	for i, data := range []string{
		fmt.Sprintf(`{"active":[%q]}`, hash),
		fmt.Sprintf(`{"items":[%s],"active":[%q]}`, legacy, hash),
		fmt.Sprintf(`{"items":[],"active":[%q,%q]}`, hash, hash),
		fmt.Sprintf(`{"items":[],"active":[%q]}`, strings.ToUpper(hash)),
		fmt.Sprintf(`{"items":[],"active":[%s]}`, strings.Join(many, ",")),
		`{"items":[],"active":[],"active":[]}`, `{"items":[],"active":[{}]}`,
		`{"items":[],"active":null}`, `{"items":[],"active":[null]}`,
		`{"items":[],"active":{"task":"other"}}`, `{"items":[],"active":[],"unknown":[]}`,
	} {
		if bad, err := decodeFastReceipts([]byte(data)); !errors.Is(err, errFastStatus) || bad.Active != nil || bad.Completed != nil {
			t.Errorf("错误的进行中确认 %d 未完整拒绝", i+1)
		}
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
