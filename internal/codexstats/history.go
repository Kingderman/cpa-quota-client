package codexstats

import (
	"bytes"
	"crypto/sha256"
	"slices"
	"time"
)

const (
	maxSamples = 60
	detailTail = 64 << 20
)

// SpeedSample 是一次可见回复的实际完成时间与速度。
type SpeedSample struct {
	At  time.Time
	TPS float64
}

// CacheSample 记录单次请求的输入和缓存命中 Token，保留真实零命中。
type CacheSample struct {
	At            time.Time
	Input, Cached int64
}

// SpeedStats 返回所选可见回复样本的算术均值、峰值和谷值。空切片没有统计值。
func (s Session) SpeedStats() (average, peak, low float64) {
	if len(s.SpeedHistory) == 0 {
		return 0, 0, 0
	}
	low = s.SpeedHistory[0].TPS
	for _, sample := range s.SpeedHistory {
		average += sample.TPS
		peak = max(peak, sample.TPS)
		low = min(low, sample.TPS)
	}
	return average / float64(len(s.SpeedHistory)), peak, low
}

// CacheHitRate 为所选请求的总命中量除以总输入量（0..1），与单次命中率同一口径。
// 先转为浮点数再累加以免异常的大计数导致整数溢出。
func (s Session) CacheHitRate() float64 {
	var input, cached float64
	for _, sample := range s.CacheHistory {
		input += float64(sample.Input)
		cached += float64(sample.Cached)
	}
	if input == 0 {
		return 0
	}
	return cached / input
}

// historyTracker 与单轮 Snapshot 的游标和数据分离。只保留最近样本、请求指纹
// 与上下文估算的计数，不持有消息、工具输出、原始请求标识或未写完的一行。
type historyTracker struct {
	detailCursor
	size     int64
	split    contextTracker
	turn     string
	started  time.Time
	active   bool
	speeds   []SpeedSample
	cache    []CacheSample
	pending  [sha256.Size]byte
	seen     [][sha256.Size]byte
	previous usageStamp
}

type usageStamp struct {
	at                                 time.Time
	input, cached, output, used, total int64
}

func retain[T any](samples []T, sample T) []T {
	if len(samples) == maxSamples {
		copy(samples, samples[1:])
		samples = samples[:len(samples)-1]
	}
	return append(samples, sample)
}

func (h *historyTracker) observe(line []byte, now time.Time) {
	if !bytes.Contains(line, []byte(`"event_msg"`)) && !bytes.Contains(line, []byte(`"token_usage_record"`)) {
		h.split.observe(line)
		return
	}
	var e event
	if !e.decode(line, now) {
		return
	}
	p := e.Payload
	if e.Type != "token_usage_record" && (e.Type != "event_msg" || p.Type != "token_count") {
		h.split.observe(line)
	}
	if e.starts() && !e.Time.IsZero() {
		h.turn, h.started, h.active = p.Turn, e.Time, true
		h.pending = [sha256.Size]byte{}
		return
	}
	if !h.active || (h.turn != "" && p.Turn != "" && p.Turn != h.turn) ||
		(!e.Time.IsZero() && e.Time.Before(h.started)) {
		return
	}
	switch {
	case e.ends():
		h.active = false
	case e.Type == "token_usage_record":
		h.split.observe(line)
		// 同一请求随后还有 token_count，不能将两类记录相加。
		h.pending = [sha256.Size]byte{}
		if p.ResponseID != "" {
			h.pending = sha256.Sum256([]byte(p.ResponseID))
		}
	case e.Type == "event_msg" && p.Type == "token_count" && p.Info != nil && p.Info.Last != nil:
		h.split.observe(line)
		h.cacheUsage(e)
	case e.Type == "event_msg" && p.Type == "item_completed":
		if sample, ok := e.visibleSpeed(now); ok && !sample.At.Before(h.started) &&
			(len(h.speeds) == 0 || sample.At.After(h.speeds[len(h.speeds)-1].At)) {
			h.speeds = retain(h.speeds, sample)
		}
	}
}

func countOrMissing(n *int64) int64 {
	if n == nil {
		return -1
	}
	return *n
}

// 近期日志会因限流刷新再次输出完全相同的 token_count。优先按关联请求
// 区分重放，否则结合总量、时间与限流字段判断，不能只看命中率是否相同。
func (h *historyTracker) cacheUsage(e event) {
	id := h.pending
	h.pending = [sha256.Size]byte{}
	u := e.Payload.Info.Last
	if e.Time.IsZero() || e.Time.Before(h.previous.at) || !u.hasCache() {
		return
	}
	stamp := usageStamp{at: e.Time, input: *u.Input, cached: *u.Cached, output: countOrMissing(u.Output), used: countOrMissing(u.Total), total: -1}
	if t := e.Payload.Info.Total; t != nil {
		stamp.total = countOrMissing(t.Total)
	}
	if id != ([sha256.Size]byte{}) {
		if slices.Contains(h.seen, id) {
			return
		}
		h.seen = retain(h.seen, id)
	} else {
		prev := h.previous
		sameTime := prev.at.Equal(stamp.at)
		prev.at = stamp.at
		if prev == stamp && (sameTime || stamp.total >= 0 || bool(e.Payload.RateLimits)) {
			return
		}
	}
	h.previous = stamp
	h.cache = retain(h.cache, CacheSample{At: e.Time, Input: stamp.input, Cached: stamp.cached})
}
