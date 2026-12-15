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

// SpeedSample 每轮至多一个点。运行中为最新平滑测量，正常收尾后以整轮比值替换。
type SpeedSample struct {
	At  time.Time
	TPS float64
}

// CacheSample 记录单次请求的输入和缓存命中 Token，保留真实零命中。
type CacheSample struct {
	At            time.Time
	Input, Cached int64
}

// SpeedStats 返回所选轮次的算术均值、峰值和谷值。空切片没有统计值。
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
	size       int64
	split      contextTracker
	splitFrom  int64
	prefixEnd  int64 // 首次回放之前的旧区段，仅用于补缺失的累计基线。
	threadHash [sha256.Size]byte
	tps        turnTPS
	turn       string
	started    time.Time
	active     bool
	speeds     []SpeedSample
	cache      []CacheSample
	pending    [sha256.Size]byte
	seen       [][sha256.Size]byte
	previous   usageStamp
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

func (h *historyTracker) context(line []byte) {
	if h.offset >= h.splitFrom {
		h.split.observe(line)
	}
}

func (h *historyTracker) observe(line []byte, now time.Time) {
	h.observeRow(line, now, nil)
}

func (h *historyTracker) observeRow(line []byte, now time.Time, restore func(event)) {
	if !bytes.Contains(line, []byte(`"event_msg"`)) && !bytes.Contains(line, []byte(`"token_usage_record"`)) &&
		!bytes.Contains(line, []byte(`"response_item"`)) {
		h.context(line)
		return
	}
	var e event
	if !e.decode(line, now) {
		// 工具调用的时间戳损坏也意味着缺少计时，不能把调用当作不存在。
		if h.active && e.Time.IsZero() && bytes.Contains(line, []byte(`"response_item"`)) {
			h.skipped(line)
		}
		return
	}
	if !e.forThread(h.threadHash) {
		return
	}
	p := e.Payload
	if e.Type != "token_usage_record" && (e.Type != "event_msg" || p.Type != "token_count") {
		h.context(line)
	}
	if e.starts() && !e.Time.IsZero() {
		if h.active && h.turn != "" && h.turn == p.Turn {
			return
		}
		h.turn, h.started, h.active = p.Turn, e.Time, true
		h.pending = [sha256.Size]byte{}
		h.tps.begin()
		return
	}
	if !h.active {
		// 尾窗首轮可能不完整，只允许其线程累计量为下一轮提供基线。
		h.tps.counters.observe(e)
		return
	}
	if (h.turn != "" && p.Turn != "" && p.Turn != h.turn) ||
		(!e.Time.IsZero() && e.Time.Before(h.started)) {
		return
	}
	if e.Type == "event_msg" && p.Type == "item_completed" && p.End > 0 {
		end := time.UnixMilli(p.End)
		if end.Before(h.started) || end.After(now.Add(allowedClockSkew)) {
			return
		}
	}
	if restore != nil && h.prefixEnd > 0 && !h.tps.incomplete && h.tps.turn == 0 &&
		(e.Type == "token_usage_record" || e.Type == "event_msg" && p.Type == "token_count") {
		restore(e)
	}
	h.tps.observe(e)
	switch {
	case e.ends():
		h.active = false
		h.tps.finish(e)
		if sample := h.tps.sample; sample.TPS > 0 {
			h.speeds = retain(h.speeds, sample)
		}
	case e.Type == "token_usage_record":
		h.context(line)
		// 同一请求随后还有 token_count，不能将两类记录相加。
		h.pending = [sha256.Size]byte{}
		if p.ResponseID != "" {
			h.pending = sha256.Sum256([]byte(p.ResponseID))
		}
	case e.Type == "event_msg" && p.Type == "token_count" && p.Info != nil && p.Info.Last != nil:
		h.context(line)
		h.cacheUsage(e)
	}
}

// 已完成的轮次才入历史。运行中的末点只在快照中拼接，保持、重读和收尾
// 都不会为同一轮重复增加样本。摘要只能由已核实为同一轮的测量填入。
func (h *historyTracker) applySpeed(result *Session, turn string) {
	result.SpeedHistory = slices.Clone(h.speeds)
	t := &h.tps
	if turn != h.turn || !result.StartedAt.Equal(h.started) || h.active != (result.Status == running) ||
		t.sample.TPS <= 0 {
		return
	}
	result.HasTPS, result.TPSHeld = true, t.held()
	result.TPS, result.SpeedAt = t.sample.TPS, t.sample.At
	result.History = slices.Clone(t.trend)
	if h.active {
		result.SpeedHistory = retain(result.SpeedHistory, t.sample)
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
