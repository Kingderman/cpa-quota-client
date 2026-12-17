package quotaclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
)

const (
	bankedResetPath       = "/v0/resource/plugins/cpa-usage-manager/banked-resets"
	bankedResetRedeemPath = bankedResetPath + "/redeem"
	maxBankedReset        = 1000000
)

var (
	ErrBankedResetUnsupported        = errors.New("当前服务器尚未提供 Banked Reset，请检查插件版本")
	ErrBankedResetUnauthorized       = errors.New("服务器拒绝了此密钥，请检查密钥和账号状态")
	ErrBankedResetStale              = errors.New("重置状态已变化，请核对最新额度和剩余次数")
	ErrBankedResetUnavailable        = errors.New("当前无法重置，请核对剩余次数、计额方式和已结算用量")
	ErrBankedResetServiceUnavailable = errors.New("服务器暂时无法提供 Banked Reset")
	errBankedResetReply              = errors.New("服务器返回的重置次数信息格式不正确")
	errBankedResetRevision           = errors.New("重置状态的版本无效，请刷新后再试")
	bankedResetRevision              = regexp.MustCompile(`^[0-9a-f]{32}$`)
)

var bankedResetRedeemClient = func() *http.Client {
	client := *requestClient
	transport := requestClient.Transport.(*http.Transport).Clone()
	// 宿主要求兑换使用 GET。禁用连接复用与 HTTP/2，防止传输层自动重试
	// 遇到连接中断的 GET。服务器的 revision 检查仍负责处理代理重复投递。
	transport.DisableKeepAlives = true
	transport.Protocols = new(http.Protocols)
	transport.Protocols.SetHTTP1(true)
	client.Transport = transport
	return &client
}()

// BankedResetStatus 是当前插件 Key 可用的重置次数及其并发控制版本。
type BankedResetStatus struct {
	Remaining int
	Revision  string
	Eligible  bool
	HasUsage  bool
}

func (s BankedResetStatus) CanRedeem() bool {
	return s.Eligible && s.HasUsage && s.Remaining > 0 && s.Remaining <= maxBankedReset && bankedResetRevision.MatchString(s.Revision)
}

// QueryBankedReset 查询当前 Key 的重置次数。
func QueryBankedReset(ctx context.Context, serverURL, apiKey string) (BankedResetStatus, error) {
	return bankedReset(ctx, serverURL, apiKey, bankedResetPath, "")
}

// RedeemBankedReset 在用户确认后消耗一次重置。业务或传输失败后应重新查询，
// 由用户再次确认是否需要兑换。
func RedeemBankedReset(ctx context.Context, serverURL, apiKey, revision string) (BankedResetStatus, error) {
	return bankedReset(ctx, serverURL, apiKey, bankedResetRedeemPath, revision)
}

func bankedReset(ctx context.Context, serverURL, apiKey, path, revision string) (BankedResetStatus, error) {
	resp, err := requestResource(ctx, serverURL, apiKey, path, revision, "")
	if err != nil {
		return BankedResetStatus{}, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotFound, http.StatusNotImplemented:
		return BankedResetStatus{}, ErrBankedResetUnsupported
	case http.StatusServiceUnavailable:
		return BankedResetStatus{}, ErrBankedResetServiceUnavailable
	case http.StatusOK, http.StatusConflict:
		// 仅成功和 409 使用受限的 JSON 正文。
	default:
		return BankedResetStatus{}, fmt.Errorf("重置次数请求失败（HTTP %d）", resp.StatusCode)
	}
	if resp.ContentLength > maxReply {
		return BankedResetStatus{}, errBankedResetReply
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxReply+1))
	if err != nil {
		return BankedResetStatus{}, safeNetworkError(err)
	}
	if len(data) > maxReply {
		return BankedResetStatus{}, errBankedResetReply
	}
	if resp.StatusCode == http.StatusConflict {
		var reply struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(data, &reply) == nil {
			switch reply.Error {
			case "stale_revision":
				return BankedResetStatus{}, ErrBankedResetStale
			case "reset_unavailable":
				return BankedResetStatus{}, ErrBankedResetUnavailable
			}
		}
		return BankedResetStatus{}, errors.New("重置次数请求冲突，请重新查询")
	}
	out, err := decodeBankedReset(data)
	if err == nil && path == bankedResetRedeemPath && out.Revision == revision {
		return BankedResetStatus{}, errBankedResetReply
	}
	return out, err
}

func decodeBankedReset(data []byte) (BankedResetStatus, error) {
	d := json.NewDecoder(bytes.NewReader(data))
	if !expectJSONToken(d, json.Delim('{')) {
		return BankedResetStatus{}, errBankedResetReply
	}
	var remaining *int
	var revision *string
	var eligible, hasUsage *bool
	fields := map[string]any{
		"remaining": &remaining,
		"revision":  &revision,
		"eligible":  &eligible,
		"has_usage": &hasUsage,
	}
	for d.More() {
		k, err := d.Token()
		name, _ := k.(string)
		dst := fields[name]
		if err != nil || dst == nil || d.Decode(dst) != nil {
			return BankedResetStatus{}, errBankedResetReply
		}
		delete(fields, name)
	}
	if !expectJSONToken(d, json.Delim('}')) || remaining == nil || revision == nil || eligible == nil || hasUsage == nil ||
		*remaining < 0 || *remaining > maxBankedReset || !bankedResetRevision.MatchString(*revision) {
		return BankedResetStatus{}, errBankedResetReply
	}
	if _, err := d.Token(); err != io.EOF {
		return BankedResetStatus{}, errBankedResetReply
	}
	return BankedResetStatus{Remaining: *remaining, Revision: *revision, Eligible: *eligible, HasUsage: *hasUsage}, nil
}
