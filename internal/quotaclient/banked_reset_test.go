package quotaclient

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

const (
	resetTestRevision    = "00000000000000000000000000000000"
	resetTestNewRevision = "60a47de31c221603d99feaa1e084bcaf"
	resetTestBefore      = `{"remaining":2,"eligible":true,"has_usage":true,"revision":"` + resetTestRevision + `"}`
	resetTestAfter       = `{"remaining":1,"eligible":true,"has_usage":false,"revision":"` + resetTestNewRevision + `"}`
)

func TestBankedResetQueryAndRedeem(t *testing.T) {
	var calls, redemptions atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		payload, err := io.ReadAll(r.Body)
		if r.Method != http.MethodGet || r.URL.RawQuery != "" || r.ContentLength != 0 || len(payload) != 0 || err != nil ||
			r.Header.Get("Accept") != "application/json" || r.Header.Get("Cache-Control") != "no-store" ||
			len(r.Header.Values("Authorization")) != 1 || r.Header.Get("Authorization") != "Bearer "+testKey ||
			r.Header.Get("Cookie") != "" || r.Header.Get("Origin") != "" || r.Header.Get("Purpose") != "" || r.Header.Get("Sec-Purpose") != "" {
			t.Error("重置请求携带了未约定的数据")
		}
		switch r.URL.Path {
		case "/tenant" + bankedResetPath:
			if len(r.Header.Values("X-CPA-Reset-Action")) != 0 || len(r.Header.Values("X-CPA-Reset-Revision")) != 0 {
				t.Error("查询不得携带任何兑换头")
			}
			fmt.Fprint(w, resetTestBefore)
		case "/tenant" + bankedResetRedeemPath:
			redemptions.Add(1)
			if len(r.Header.Values("X-CPA-Reset-Action")) != 1 || r.Header.Get("X-CPA-Reset-Action") != "redeem" ||
				len(r.Header.Values("X-CPA-Reset-Revision")) != 1 || r.Header.Get("X-CPA-Reset-Revision") != resetTestRevision {
				t.Error("兑换必须携带唯一动作和原样版本号")
			}
			if r.ProtoMajor != 1 || !r.Close {
				t.Error("兑换应使用不复用的 HTTP/1 连接")
			}
			fmt.Fprint(w, resetTestAfter)
		default:
			t.Error("请求未保留反向代理前缀")
		}
	}))
	defer s.Close()
	base := s.URL + "/tenant/v1/"
	before, err := QueryBankedReset(t.Context(), base, testKey)
	if err != nil || before != (BankedResetStatus{Remaining: 2, Revision: resetTestRevision, Eligible: true, HasUsage: true}) || !before.CanRedeem() {
		t.Fatalf("查询状态不正确：%+v %v", before, err)
	}
	after, err := RedeemBankedReset(t.Context(), base, testKey, before.Revision)
	if err != nil || after != (BankedResetStatus{Remaining: 1, Revision: resetTestNewRevision, Eligible: true}) || after.CanRedeem() {
		t.Fatalf("兑换状态不正确：%+v %v", after, err)
	}
	if calls.Load() != 2 || redemptions.Load() != 1 {
		t.Fatal("查询和兑换各应发送一次")
	}
}

func TestDecodeBankedResetRejectsAmbiguousState(t *testing.T) {
	for _, bad := range []string{
		`{}`, `null`, `[]`, resetTestBefore + `{}`,
		strings.Replace(resetTestBefore, `"remaining":2,`, "", 1),
		strings.Replace(resetTestBefore, `"eligible":true,`, "", 1),
		strings.Replace(resetTestBefore, `"has_usage":true,`, "", 1),
		strings.Replace(resetTestBefore, `,"revision":"`+resetTestRevision+`"`, "", 1),
		strings.Replace(resetTestBefore, `"remaining":2`, `"remaining":null`, 1),
		strings.Replace(resetTestBefore, `"remaining":2`, `"remaining":"2"`, 1),
		strings.Replace(resetTestBefore, `"remaining":2`, `"remaining":-1`, 1),
		strings.Replace(resetTestBefore, `"remaining":2`, `"remaining":1000001`, 1),
		strings.Replace(resetTestBefore, `"remaining":2`, `"remaining":2.5`, 1),
		strings.Replace(resetTestBefore, `"remaining":2`, `"remaining":2,"remaining":1`, 1),
		strings.Replace(resetTestBefore, `"eligible":true`, `"eligible":null`, 1),
		strings.Replace(resetTestBefore, `"eligible":true`, `"eligible":"true"`, 1),
		strings.Replace(resetTestBefore, `"has_usage":true`, `"has_usage":1`, 1),
		strings.Replace(resetTestBefore, `"has_usage":true`, `"HAS_USAGE":true`, 1),
		strings.Replace(resetTestBefore, resetTestRevision, strings.Repeat("A", 32), 1),
		strings.Replace(resetTestBefore, resetTestRevision, "0", 1),
	} {
		if out, err := decodeBankedReset([]byte(bad)); err != errBankedResetReply || out != (BankedResetStatus{}) {
			t.Errorf("应禁用含无效状态的响应 %q：%+v %v", bad, out, err)
		}
	}
	for _, tc := range []BankedResetStatus{
		{Remaining: 0, Revision: resetTestRevision, Eligible: true, HasUsage: true},
		{Remaining: 1, Revision: resetTestRevision, Eligible: false, HasUsage: true},
		{Remaining: 1, Revision: resetTestRevision, Eligible: true, HasUsage: false},
		{Remaining: 1, Revision: "short", Eligible: true, HasUsage: true},
	} {
		if tc.CanRedeem() {
			t.Errorf("无资格时不应启用兑换：%+v", tc)
		}
	}
}

func TestBankedResetSafeErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		code int
		body string
		want error
	}{
		{"旧服务", 404, "<html>not found</html>", ErrBankedResetUnsupported},
		{"未实现", 501, testKey, ErrBankedResetUnsupported},
		{"拒绝密钥", 401, testKey, ErrBankedResetUnauthorized},
		{"无权限", 403, testKey, ErrBankedResetUnauthorized},
		{"已更新", 409, `{"error":"stale_revision"}`, ErrBankedResetStale},
		{"无资格", 409, `{"error":"reset_unavailable"}`, ErrBankedResetUnavailable},
		{"服务不可用", 503, testKey, ErrBankedResetServiceUnavailable},
		{"异常大小", 200, resetTestBefore + strings.Repeat(" ", maxReply), errBankedResetReply},
		{"异常冲突", 409, testKey, nil},
		{"错误方法", 405, testKey, nil},
		{"成功但版本未更新", 200, resetTestBefore, errBankedResetReply},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.code)
				fmt.Fprint(w, tc.body)
			}))
			defer s.Close()
			out, err := RedeemBankedReset(t.Context(), s.URL, testKey, resetTestRevision)
			if out != (BankedResetStatus{}) || err == nil || strings.Contains(err.Error(), testKey) || strings.Contains(err.Error(), s.URL) {
				t.Fatalf("需要脱敏错误且不显示旧次数：%+v %v", out, err)
			}
			if tc.want != nil && !errors.Is(err, tc.want) {
				t.Errorf("收到错误 %v，预期 %v", err, tc.want)
			}
		})
	}
}

func TestBankedResetRedeemDoesNotRetryOrFollowRedirect(t *testing.T) {
	for _, drop := range []bool{false, true} {
		t.Run(fmt.Sprintf("drop=%t", drop), func(t *testing.T) {
			var hits, followHits atomic.Int32
			sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				followHits.Add(1)
			}))
			defer sink.Close()
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == bankedResetPath {
					fmt.Fprint(w, resetTestBefore)
					return
				}
				hits.Add(1)
				if drop {
					// 模拟服务器已执行兑换但没有送达响应。连接失败不能
					// 触发 Go 对幂等 GET 的传输层自动重试。
					conn, _, err := w.(http.Hijacker).Hijack()
					if err != nil {
						t.Error(err)
						return
					}
					conn.Close()
				} else {
					http.Redirect(w, r, sink.URL, http.StatusTemporaryRedirect)
				}
			}))
			defer s.Close()
			if _, err := RedeemBankedReset(t.Context(), s.URL, testKey, "invalid"); err != errBankedResetRevision || hits.Load() != 0 {
				t.Fatalf("无效版本不得产生兑换请求：%v", err)
			}
			before, err := QueryBankedReset(t.Context(), s.URL, testKey)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := RedeemBankedReset(t.Context(), s.URL, testKey, before.Revision); err == nil || hits.Load() != 1 || followHits.Load() != 0 {
				t.Fatalf("失去响应或重定向后应停止，兑换请求 %d，跳转请求 %d，错误 %v", hits.Load(), followHits.Load(), err)
			}
		})
	}
}
