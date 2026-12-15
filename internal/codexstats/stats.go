// Package codexstats 只读本机 Codex 会话的统计字段，不请求网络，也不接触认证文件。
package codexstats

import (
	"math"
	"regexp"
	"strings"
	"time"
)

const (
	maxTPS           = 3000 // 与服务端和管理面板的可信上限一致。
	maxHistory       = 20
	allowedClockSkew = 5 * time.Minute
)

// Snapshot 是单个任务的快照。UsageAt 对应最近一次请求，SpeedAt 对应最近一条
// 已完成的可见消息。两者可能不同步。HasCache 可区分真实的 0% 和缺失的缓存数据。
type Snapshot struct {
	Model                      string
	ContextUsed, ContextWindow int64
	Input, Cached              int64
	TPS                        float64
	UsageAt, SpeedAt           time.Time
	HasContext, HasCache       bool
	HasTPS                     bool
	History                    []float64 // 仅保留有效的可见消息速度，按时间从旧到新。
	Status                     string
	// 当前请求的本地匹配信息，不能发给服务器或记入配置。新一轮随快照清空。
	ResponseHash string    `json:"-"`
	ResponseAt   time.Time `json:"-"`
}

// 指针保留省略字段与数值 0 的区别。Codex 的 input 已包含 cached，output 已包含推理。
type tokenUsage struct {
	Total  *int64 `json:"total_tokens"`
	Input  *int64 `json:"input_tokens"`
	Cached *int64 `json:"cached_input_tokens"`
	Output *int64 `json:"output_tokens"`
}

// 只解码白名单元数据。没有 message、content、text、arguments 或工具输出字段。
type event struct {
	Time    time.Time `json:"timestamp"`
	Type    string    `json:"type"`
	Payload struct {
		Type       string      `json:"type"`
		Model      string      `json:"model"`
		Turn       string      `json:"turn_id"`
		CWD        string      `json:"cwd"`
		Started    int64       `json:"started_at"`
		Completed  int64       `json:"completed_at"`
		Error      jsonPresent `json:"error"`
		ResponseID string      `json:"response_id"`
		ThreadID   string      `json:"thread_id"`
		RateLimits jsonPresent `json:"rate_limits"`
		Window     int64       `json:"model_context_window"`
		Info       *struct {
			Last   *tokenUsage `json:"last_token_usage"`
			Total  *tokenUsage `json:"total_token_usage"`
			Window int64       `json:"model_context_window"`
		} `json:"info"`
		Item struct {
			Type string `json:"type"`
		} `json:"item"`
		Tokens int64 `json:"content_token_count"`
		Start  int64 `json:"started_at_ms"`
		End    int64 `json:"completed_at_ms"`
	} `json:"payload"`
}

func (s *Snapshot) apply(e event, now time.Time) {
	p := e.Payload
	switch e.Type {
	case "turn_context", "token_usage_record":
		// token_usage_record 与 token_count 记录同一次调用。这里只用前者补充模型名。
		if p.Model != "" {
			s.Model = displayModel(p.Model)
		}
	case "event_msg":
		switch p.Type {
		case "token_count":
			if p.Info != nil && p.Info.Last != nil && !e.Time.Before(s.UsageAt) {
				s.usage(e.Time, p.Info.Window, *p.Info.Last)
			}
		case "item_completed":
			if sample, ok := e.visibleSpeed(now); ok {
				s.speed(sample.At, sample.TPS)
			}
		}
	}
}

func (u tokenUsage) hasCache() bool {
	return u.Input != nil && *u.Input > 0 && u.Cached != nil && *u.Cached >= 0 && *u.Cached <= *u.Input
}

func (e event) visibleSpeed(now time.Time) (SpeedSample, bool) {
	p := e.Payload
	if p.Item.Type != "AgentMessage" || p.Start <= 0 || p.End <= p.Start || p.Tokens <= 0 {
		return SpeedSample{}, false
	}
	sample := SpeedSample{At: time.UnixMilli(p.End), TPS: float64(p.Tokens) * 1000 / float64(p.End-p.Start)}
	return sample, !sample.At.After(now.Add(allowedClockSkew)) && sample.TPS <= maxTPS
}

func (s *Snapshot) usage(at time.Time, window int64, u tokenUsage) {
	s.UsageAt = at
	if window > 0 {
		s.ContextWindow = window
	}
	s.Input, s.Cached, s.ContextUsed = 0, 0, 0
	if u.Input != nil && *u.Input > 0 {
		s.Input = *u.Input
	}
	s.HasCache = u.hasCache()
	if s.HasCache {
		s.Cached = *u.Cached
	}
	if u.Total != nil && *u.Total > 0 {
		s.ContextUsed = *u.Total
	} else if u.Total == nil && s.Input > 0 && u.Output != nil && *u.Output >= 0 && *u.Output <= math.MaxInt64-s.Input {
		s.ContextUsed = s.Input + *u.Output
	}
	s.HasContext = s.ContextWindow > 0 && s.ContextUsed > 0
}

func (s *Snapshot) speed(at time.Time, tps float64) {
	if !at.After(s.SpeedAt) {
		return
	}
	s.SpeedAt, s.TPS, s.HasTPS = at, tps, true
	if len(s.History) == maxHistory {
		copy(s.History, s.History[1:])
		s.History[maxHistory-1] = tps
	} else {
		s.History = append(s.History, tps)
	}
}

var modelName = regexp.MustCompile(`^[\pL\pN][\pL\pN._/@+:()~-]{0,95}$`)

func displayModel(name string) string {
	if !modelName.MatchString(name) || strings.Contains(name, ":/") || credential.MatchString(name) {
		return ""
	}
	return name
}
