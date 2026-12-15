package quotaclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

const performancePath = "/v0/resource/plugins/cpa-usage-manager/performance"

var (
	ErrPerformanceUnavailable = errors.New("服务器未开通性能查询")
	errPerformanceReply       = errors.New("服务器返回的性能数据格式不正确")
)

// Performance 保存同一笔成功请求的原始读数，未知值与实测零值分开。
type Performance struct {
	OutputTokens *int64
	GenerationMS *int64
	TTFTMS       *int64
}

// QueryPerformance 只查询出示的 Key。成功但没有记录时返回 nil, nil。
func QueryPerformance(ctx context.Context, serverURL, apiKey string) (*Performance, error) {
	resp, err := getResource(ctx, serverURL, apiKey, performancePath)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotFound:
		return nil, ErrPerformanceUnavailable
	case http.StatusOK:
	default:
		return nil, fmt.Errorf("性能查询失败（HTTP %d）", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxReply+1))
	if err != nil {
		return nil, safeNetworkError(err)
	}
	if len(data) > maxReply {
		return nil, errPerformanceReply
	}
	return decodePerformance(data)
}

func decodePerformance(data []byte) (*Performance, error) {
	d := json.NewDecoder(bytes.NewReader(data))
	if !expectJSONToken(d, json.Delim('{')) || !expectJSONToken(d, "latest") {
		return nil, errPerformanceReply
	}
	start, err := d.Token()
	if err != nil || (start != nil && start != json.Delim('{')) {
		return nil, errPerformanceReply
	}
	var latest *Performance
	if start != nil {
		latest = &Performance{}
		// 每个字段必须且只能出现一次，拒绝服务端自带的 TPS 或额外文本。
		fields := map[string]**int64{
			"output_tokens": &latest.OutputTokens,
			"generation_ms": &latest.GenerationMS,
			"ttft_ms":       &latest.TTFTMS,
		}
		for d.More() {
			key, err := d.Token()
			name, _ := key.(string)
			dst := fields[name]
			if err != nil || dst == nil || d.Decode(dst) != nil || (*dst != nil && **dst < 0) {
				return nil, errPerformanceReply
			}
			delete(fields, name)
		}
		if len(fields) != 0 || !expectJSONToken(d, json.Delim('}')) {
			return nil, errPerformanceReply
		}
	}
	if !expectJSONToken(d, json.Delim('}')) {
		return nil, errPerformanceReply
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, errPerformanceReply
	}
	return latest, nil
}
