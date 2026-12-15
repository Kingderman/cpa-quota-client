package quotaclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"time"
)

const (
	fastStatusPath  = "/v0/resource/plugins/cpa-usage-manager/fast-status"
	fastReceiptMode = "outbound-v1"
	FastReceiptTTL  = 15 * time.Second
	maxFastReceipts = 64
)

var (
	ErrFastStatusUnavailable = errors.New("服务器尚未支持加速回执")
	errFastStatus            = errors.New("服务器没有提供有效的加速回执")
	fastHash                 = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

// FastStatus 只按当前插件 Key 取短期回执，不向服务器发送本地会话或响应标识。
// 返回的有效期从客户端发出请求前起算，不能在收到后重新计时。
func FastStatus(ctx context.Context, serverURL, apiKey string) (map[string]time.Duration, error) {
	out, err := FetchFastReceipts(ctx, serverURL, apiKey)
	return out.Completed, err
}

// FastReceipts 返回已完成响应的有效期和当前正在加速请求的本地匹配摘要。
type FastReceipts struct {
	Completed map[string]time.Duration
	Active    map[string]struct{}
	Legacy    bool
}

func FetchFastReceipts(ctx context.Context, serverURL, apiKey string) (FastReceipts, error) {
	resp, err := getResource(ctx, serverURL, apiKey, fastStatusPath)
	if err != nil {
		return FastReceipts{}, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotFound, http.StatusNotImplemented:
		return FastReceipts{}, ErrFastStatusUnavailable
	case http.StatusOK:
	default:
		return FastReceipts{}, errFastStatus
	}
	if resp.ContentLength > maxReply {
		return FastReceipts{}, errFastStatus
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxReply+1))
	if err != nil || len(data) > maxReply {
		return FastReceipts{}, errFastStatus
	}
	out, err := decodeFastReceipts(data)
	if err != nil {
		return FastReceipts{}, err
	}
	// A legacy server with no receipts gives the same empty body as a new server.
	// A negotiated header disambiguates that case. Typed receipts remain usable
	// even if an intermediary does not forward the response header.
	if len(out.Completed) == 0 && out.Active == nil && resp.Header.Get("X-CPA-Fast-Receipt") != fastReceiptMode {
		out.Legacy = true
	}
	return out, nil
}

func decodeFastStatus(data []byte) (map[string]time.Duration, error) {
	out, err := decodeFastReceipts(data)
	return out.Completed, err
}

func decodeFastReceipts(data []byte) (FastReceipts, error) {
	d := json.NewDecoder(bytes.NewReader(data))
	if !expectJSONToken(d, json.Delim('{')) {
		return FastReceipts{}, errFastStatus
	}
	var out FastReceipts
	for d.More() {
		k, err := d.Token()
		if err != nil {
			return FastReceipts{}, errFastStatus
		}
		switch {
		case k == "items" && out.Completed == nil:
			out.Completed, out.Legacy, err = decodeCompletedReceipts(d)
		case k == "active" && out.Active == nil:
			out.Active, err = decodeActiveReceipts(d)
		default:
			return FastReceipts{}, errFastStatus
		}
		if err != nil {
			return FastReceipts{}, err
		}
	}
	if out.Completed == nil || (out.Legacy && out.Active != nil) || !expectJSONToken(d, json.Delim('}')) {
		return FastReceipts{}, errFastStatus
	}
	if _, err := d.Token(); err != io.EOF {
		return FastReceipts{}, errFastStatus
	}
	return out, nil
}

func decodeActiveReceipts(d *json.Decoder) (map[string]struct{}, error) {
	if !expectJSONToken(d, json.Delim('[')) {
		return nil, errFastStatus
	}
	out := make(map[string]struct{})
	for d.More() {
		raw, err := d.Token()
		hash, _ := raw.(string)
		if err != nil || len(out) >= maxFastReceipts || !fastHash.MatchString(hash) {
			return nil, errFastStatus
		}
		if _, exists := out[hash]; exists {
			return nil, errFastStatus
		}
		out[hash] = struct{}{}
	}
	if !expectJSONToken(d, json.Delim(']')) {
		return nil, errFastStatus
	}
	return out, nil
}

func decodeCompletedReceipts(d *json.Decoder) (map[string]time.Duration, bool, error) {
	if !expectJSONToken(d, json.Delim('[')) {
		return nil, false, errFastStatus
	}
	out := make(map[string]time.Duration)
	var legacyFormat bool
	for d.More() {
		if len(out) >= maxFastReceipts || !expectJSONToken(d, json.Delim('{')) {
			return nil, false, errFastStatus
		}
		var hash, legacyTier, outboundTier string
		var responseTier *string
		var millis int64
		// 回执只可采用同一种协议。上游返回的档位仅供诊断，不能单独激活提示。
		fields := map[string]any{
			"response_hash":         &hash,
			"remaining_ms":          &millis,
			"service_tier":          &legacyTier,
			"outbound_service_tier": &outboundTier,
			"response_service_tier": &responseTier,
		}
		for d.More() {
			k, err := d.Token()
			key, _ := k.(string)
			dst := fields[key]
			if err != nil || dst == nil || d.Decode(dst) != nil {
				return nil, false, errFastStatus
			}
			delete(fields, key)
		}
		_, noLegacy := fields["service_tier"]
		_, noOutbound := fields["outbound_service_tier"]
		_, noResponse := fields["response_service_tier"]
		legacy := !noLegacy && noOutbound && noResponse && isFastReceiptTier(legacyTier)
		outbound := noLegacy && !noOutbound && !noResponse && isFastReceiptTier(outboundTier) && validFastResponseTier(responseTier)
		_, noHash := fields["response_hash"]
		_, noTTL := fields["remaining_ms"]
		if noHash || noTTL || (!legacy && !outbound) || (len(out) != 0 && legacyFormat != legacy) ||
			!expectJSONToken(d, json.Delim('}')) || !fastHash.MatchString(hash) ||
			millis < 1 || millis > FastReceiptTTL.Milliseconds() || out[hash] != 0 {
			return nil, false, errFastStatus
		}
		legacyFormat = legacy
		out[hash] = time.Duration(millis) * time.Millisecond
	}
	if !expectJSONToken(d, json.Delim(']')) {
		return nil, false, errFastStatus
	}
	return out, legacyFormat, nil
}

func isFastReceiptTier(tier string) bool {
	return tier == "priority" || tier == "fast"
}

func validFastResponseTier(tier *string) bool {
	if tier == nil {
		return true
	}
	switch *tier {
	case "default", "auto", "priority", "fast", "flex":
		return true
	}
	return false
}
