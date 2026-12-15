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
	resp, err := getResource(ctx, serverURL, apiKey, fastStatusPath)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotFound, http.StatusNotImplemented:
		return nil, ErrFastStatusUnavailable
	case http.StatusOK:
	default:
		return nil, errFastStatus
	}
	if resp.ContentLength > maxReply {
		return nil, errFastStatus
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxReply+1))
	if err != nil || len(data) > maxReply {
		return nil, errFastStatus
	}
	return decodeFastStatus(data)
}

func decodeFastStatus(data []byte) (map[string]time.Duration, error) {
	d := json.NewDecoder(bytes.NewReader(data))
	if !expectPriceToken(d, json.Delim('{')) || !expectPriceToken(d, "items") || !expectPriceToken(d, json.Delim('[')) {
		return nil, errFastStatus
	}
	out := make(map[string]time.Duration)
	for d.More() {
		if len(out) >= maxFastReceipts || !expectPriceToken(d, json.Delim('{')) {
			return nil, errFastStatus
		}
		var hash, tier string
		var millis int64
		// 只接受白名单字段，重复字段、未知档位或冲突的两份回执均拒绝。
		fields := map[string]any{"response_hash": &hash, "service_tier": &tier, "remaining_ms": &millis}
		for d.More() {
			k, err := d.Token()
			key, _ := k.(string)
			dst := fields[key]
			if err != nil || dst == nil || d.Decode(dst) != nil {
				return nil, errFastStatus
			}
			delete(fields, key)
		}
		if len(fields) != 0 || !expectPriceToken(d, json.Delim('}')) || !fastHash.MatchString(hash) ||
			(tier != "priority" && tier != "fast") || millis < 1 || millis > FastReceiptTTL.Milliseconds() || out[hash] != 0 {
			return nil, errFastStatus
		}
		out[hash] = time.Duration(millis) * time.Millisecond
	}
	if !expectPriceToken(d, json.Delim(']')) || !expectPriceToken(d, json.Delim('}')) {
		return nil, errFastStatus
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, errFastStatus
	}
	return out, nil
}
