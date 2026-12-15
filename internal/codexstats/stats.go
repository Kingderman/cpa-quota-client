// Package codexstats 只读本机 Codex 会话的统计字段，不请求网络，也不接触认证文件。
package codexstats

import (
	"math"
	"regexp"
	"strings"
	"time"
)

const (
	// MaxTPS 与本机 CodexStatusbar v6 的异常速度上限一致。
	MaxTPS           = 100_000
	maxHistory       = 20
	allowedClockSkew = 5 * time.Minute
)

// Snapshot 是单个任务的快照。UsageAt 对应最近一次请求，SpeedAt 对应本轮最近
// 一次有效测量或结算。HasCache 可区分真实的 0% 和缺失的缓存数据。
type Snapshot struct {
	Model                      string
	ContextUsed, ContextWindow int64
	Input, Cached              int64
	TPS                        float64
	UsageAt, SpeedAt           time.Time
	HasContext, HasCache       bool
	HasTPS, TPSHeld            bool
	History                    []float64 // 本轮有效测量的迷你趋势，新轮清空。
	Status                     string
	// 当前请求的本地匹配信息，不能发给服务器或记入配置。新一轮随快照清空。
	ResponseHash string    `json:"-"`
	ResponseAt   time.Time `json:"-"`
	FastTurnHash string    `json:"-"` // 仅进行中轮次可参与匹配。
}

// IsFinished 表示本轮已正常完成，TPS（若有）为最终值。
func (s Snapshot) IsFinished() bool { return s.Status == finished }

// 指针保留省略字段与数值 0 的区别。Codex 的 input 已包含 cached，output 已包含推理。
type tokenUsage struct {
	Total  *int64 `json:"total_tokens"`
	Input  *int64 `json:"input_tokens"`
	Cached *int64 `json:"cached_input_tokens"`
	Output *int64 `json:"output_tokens"`
}

// 只解码白名单元数据。没有 message、content、text、arguments 或工具输出字段。
type event struct {
	Time     time.Time `json:"timestamp"`
	Type     string    `json:"type"`
	ThreadID string    `json:"thread_id"`
	Payload  struct {
		Type        string      `json:"type"`
		Model       string      `json:"model"`
		Turn        string      `json:"turn_id"`
		CWD         string      `json:"cwd"`
		Started     int64       `json:"started_at"`
		Completed   int64       `json:"completed_at"`
		Error       jsonPresent `json:"error"`
		ResponseID  string      `json:"response_id"`
		ThreadID    string      `json:"thread_id"`
		RateLimits  jsonPresent `json:"rate_limits"`
		Window      int64       `json:"model_context_window"`
		Usage       *tokenUsage `json:"usage"`
		ThreadUsage *tokenUsage `json:"thread_token_usage"`
		TurnUsage   *tokenUsage `json:"turn_token_usage"`
		Info        *struct {
			Last   *tokenUsage `json:"last_token_usage"`
			Total  *tokenUsage `json:"total_token_usage"`
			Window int64       `json:"model_context_window"`
		} `json:"info"`
		Item struct {
			Type string `json:"type"`
		} `json:"item"`
		Start int64 `json:"started_at_ms"`
		End   int64 `json:"completed_at_ms"`
	} `json:"payload"`
}

func (s *Snapshot) apply(e event) {
	p := e.Payload
	switch e.Type {
	case "turn_context", "token_usage_record":
		// 速度在 historyTracker 统一计算。摘要仍只用 token_count 更新上下文和缓存。
		if p.Model != "" {
			s.Model = displayModel(p.Model)
		}
	case "event_msg":
		if p.Type == "token_count" && p.Info != nil && p.Info.Last != nil && !e.Time.Before(s.UsageAt) {
			s.usage(e.Time, p.Info.Window, *p.Info.Last)
		}
	}
}

func (u tokenUsage) hasCache() bool {
	return u.Input != nil && *u.Input > 0 && u.Cached != nil && *u.Cached >= 0 && *u.Cached <= *u.Input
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

var modelName = regexp.MustCompile(`^[\pL\pN][\pL\pN._/@+:()~-]{0,95}$`)

func displayModel(name string) string {
	if !modelName.MatchString(name) || strings.Contains(name, ":/") || credential.MatchString(name) {
		return ""
	}
	return name
}
