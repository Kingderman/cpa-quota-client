// Package quotaclient 提供本机额度面板和 ChatGPT 插件共用的 CPA 资源客户端。
package quotaclient

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const quotaPath = "/v0/resource/plugins/cpa-usage-manager/quota"
const maxReply = 16 << 10

var (
	// 现有服务端签发的是 16 位十六进制 kid 和 32 字节 RawURL 编码的 secret；不要误拦
	// 诸如 cum-quota-service.example 这样的正常部署名。
	issuedKeyInURL = regexp.MustCompile(`(?i)cum-[0-9a-f]{16}-[a-z0-9_-]{43}`)
	errURL         = errors.New("请填写 CPA 服务器的 HTTPS 地址，不要包含凭据、查询参数或片段；HTTP 仅限本机回环地址")
	errKey         = errors.New("请填写该服务器签发的完整 cum- API 密钥，不要使用管理密钥")
	errReply       = errors.New("服务器返回的额度信息格式不正确，请检查插件版本")
	errNetwork     = errors.New("无法连接 CPA 服务器，请检查地址、网络和 HTTPS 证书")
	errTimeout     = errors.New("请求 CPA 服务器超时，请稍后重试")
)

// normalizeBase 接受站点根地址和反向代理前缀。只拼接固定资源路由，不把用户输入当作相对跳转目标。
func normalizeBase(input string) (*url.URL, error) {
	input = strings.TrimSpace(input)
	if input == "" || len(input) > 2048 || strings.ContainsAny(input, "\\%?#") || strings.ContainsAny(input, "\r\n\t ") {
		return nil, errURL
	}
	u, err := url.Parse(input)
	if err != nil || u.Host == "" || u.Hostname() == "" || u.User != nil || u.Opaque != "" || strings.HasSuffix(u.Host, ":") {
		return nil, errURL
	}
	if port := u.Port(); port != "" {
		p, err := strconv.ParseUint(port, 10, 16)
		if err != nil || p == 0 {
			return nil, errURL
		}
	}
	addr, _ := netip.ParseAddr(u.Hostname())
	if u.Scheme != "https" && !(u.Scheme == "http" && (strings.EqualFold(u.Hostname(), "localhost") || addr.IsLoopback())) {
		return nil, errURL
	}
	// 不接受双斜线、点段、编码分隔符或密钥形状的前缀。绝不自动跳到其他 origin。
	if strings.Contains(u.Path, "//") || issuedKeyInURL.MatchString(u.Host+u.Path) {
		return nil, errURL
	}
	for _, part := range strings.Split(u.Path, "/") {
		if part == "." || part == ".." {
			return nil, errURL
		}
		for i := 0; i < len(part); i++ {
			c := part[i]
			if !(asciiWord(c) || c == '.' || c == '~') {
				return nil, errURL
			}
		}
	}
	u.Path = strings.TrimSuffix(u.Path, "/")
	// OpenAI 兼容客户端常复制的是 API base（末尾 /v1），不是 CPA 插件资源的前缀。
	u.Path = strings.TrimSuffix(u.Path, "/v1")
	return u, nil
}

func urlContainsKey(u *url.URL, key string) bool {
	return key != "" && strings.Contains(strings.ToLower(u.Host+u.Path), strings.ToLower(key))
}

func asciiWord(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_'
}

func validKey(key string) bool {
	if len(key) > 512 || !strings.HasPrefix(key, "cum-") {
		return false
	}
	kid, secret, ok := strings.Cut(key[4:], "-")
	if !ok || kid == "" || secret == "" {
		return false
	}
	for i := 4; i < len(key); i++ {
		if !asciiWord(key[i]) {
			return false
		}
	}
	return true
}

var requestClient = &http.Client{
	Timeout:       10 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	Transport: &http.Transport{
		// 不使用环境代理。明文 localhost 固定拨回环，不依赖 DNS/hosts。
		DialContext:            dialDirect,
		TLSHandshakeTimeout:    5 * time.Second,
		ResponseHeaderTimeout:  8 * time.Second,
		MaxResponseHeaderBytes: 32 << 10,
		IdleConnTimeout:        30 * time.Second,
		MaxIdleConns:           4,
		DisableCompression:     true,
	},
}

func dialDirect(ctx context.Context, network, address string) (net.Conn, error) {
	d := net.Dialer{Timeout: 5 * time.Second}
	host, port, err := net.SplitHostPort(address)
	if err != nil || !strings.EqualFold(host, "localhost") {
		return d.DialContext(ctx, network, address)
	}
	conn, err := d.DialContext(ctx, network, net.JoinHostPort("127.0.0.1", port))
	if err == nil || ctx.Err() != nil {
		return conn, err
	}
	return d.DialContext(ctx, network, net.JoinHostPort("::1", port))
}

// getResource 只接受客户端内置的资源路径。调用方检查各自的状态码、限制响应大小并关闭 Body。
func getResource(ctx context.Context, serverURL, apiKey, path string) (*http.Response, error) {
	return requestResource(ctx, serverURL, apiKey, path, "", "")
}

func requestResource(ctx context.Context, serverURL, apiKey, path, revision, voucherID string) (*http.Response, error) {
	u, err := normalizeBase(serverURL)
	if err != nil {
		return nil, err
	}
	if !validKey(apiKey) {
		return nil, errKey
	}
	if urlContainsKey(u, apiKey) {
		return nil, errURL
	}
	u.Path += path
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, errURL
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Cache-Control", "no-store")
	client := requestClient
	switch path {
	case pricesPath:
		req.Header.Set("X-CPA-Include-Discounts", "1")
		req.Header.Set("X-CPA-Include-Original-Prices", "1")
	case fastStatusPath:
		req.Header.Set("X-CPA-Fast-Receipt", fastReceiptMode)
	case bankedResetRedeemPath:
		if !bankedResetRevision.MatchString(revision) {
			return nil, errBankedResetRevision
		}
		req.Header.Set("X-CPA-Reset-Action", "redeem")
		req.Header.Set("X-CPA-Reset-Revision", revision)
		client = bankedResetRedeemClient
	case voucherRedeemPath:
		if !bankedResetRevision.MatchString(revision) || !bankedResetRevision.MatchString(voucherID) {
			return nil, errVoucherReply
		}
		req.Header.Set("X-CPA-Voucher-Action", "redeem")
		req.Header.Set("X-CPA-Voucher-ID", voucherID)
		req.Header.Set("X-CPA-Voucher-Revision", revision)
		client = bankedResetRedeemClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, safeNetworkError(err)
	}
	switch {
	case resp.StatusCode >= 300 && resp.StatusCode < 400:
		resp.Body.Close()
		return nil, errors.New("服务器返回了重定向；为保护密钥已停止，请填写最终的 CPA 地址")
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		resp.Body.Close()
		if path == bankedResetPath || path == bankedResetRedeemPath {
			return nil, ErrBankedResetUnauthorized
		}
		if path == voucherPath || path == voucherRedeemPath {
			return nil, ErrVoucherUnauthorized
		}
		return nil, fmt.Errorf("服务器拒绝了此密钥（HTTP %d），请检查密钥和服务器地址", resp.StatusCode)
	}
	return resp, nil
}

// Query 仅由用户触发。密钥只进 Authorization；无 Cookie、重定向、重试循环或自动轮询。
func Query(ctx context.Context, serverURL, apiKey string) (Result, error) {
	resp, err := getResource(ctx, serverURL, apiKey, quotaPath)
	if err != nil {
		return Result{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return Result{}, errors.New("找不到额度查询接口（HTTP 404），请检查服务器地址和插件版本")
	}
	if resp.StatusCode != http.StatusOK {
		return Result{}, fmt.Errorf("额度查询失败（HTTP %d）", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxReply+1))
	if err != nil {
		return Result{}, safeNetworkError(err)
	}
	if len(data) > maxReply {
		return Result{}, errReply
	}
	return decodeResult(data)
}

func safeNetworkError(err error) error {
	switch {
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return errTimeout
	default:
		return errNetwork // 不回显 *url.Error、TLS、响应正文或重定向目标。
	}
}
