package codexstats

import (
	"math"
	"slices"
	"sort"
	"strings"
	"time"
)

// 本地口径与 CodexStatusbar 1.0.0-rc3-localfix.6 对齐。只读正式用量，
// 不用可见消息的 content_token_count、字符数或服务端速度补缺。
const (
	tpsAlpha      = 0.35
	maxIntervalMS = 600_000
)

type outputCounter struct {
	latest, baseline int64
	known            bool
}

func (e *event) turnOutput() int64 {
	p := &e.Payload
	// 有的构建将整个线程累计量复制给当轮用量。只有可对照且不同才可信。
	if p.TurnUsage != nil && p.ThreadUsage != nil && counts(p.TurnUsage) != counts(p.ThreadUsage) {
		return max(0, countOrMissing(p.TurnUsage.Output))
	}
	return 0
}

func (c *outputCounter) observe(u *tokenUsage) {
	if u == nil || (countOrMissing(u.Input) <= 0 && countOrMissing(u.Output) <= 0 && countOrMissing(u.Total) <= 0) {
		return
	}
	c.latest = max(0, countOrMissing(u.Output))
	if !c.known {
		c.baseline, c.known = c.latest, true
	}
}

// fork 的两种日志载体可以有不同起点。只能各自求差，不能相互相减。
type outputCounters struct{ structured, legacy outputCounter }

func (c *outputCounters) observe(e event) {
	switch {
	case e.Type == "token_usage_record":
		c.structured.observe(e.Payload.ThreadUsage)
	case e.Type == "event_msg" && e.Payload.Type == "token_count" && e.Payload.Info != nil:
		c.legacy.observe(e.Payload.Info.Total)
	}
}

// 两种载体给同一响应写入的计数一致。按数值去重，缺失字段按零处理。
// 不用响应 ID 做加法，也不重复计入已包含在 output_tokens 里的推理量。
type responseCounts struct{ input, cached, output, total int64 }

func counts(u *tokenUsage) responseCounts {
	return responseCounts{max(0, countOrMissing(u.Input)), max(0, countOrMissing(u.Cached)),
		max(0, countOrMissing(u.Output)), max(0, countOrMissing(u.Total))}
}

type modelInterval struct{ start, end int64 }

type turnTPS struct {
	counters        outputCounters
	turn, responses int64
	seen            map[responseCounts]struct{}

	windows         []modelInterval
	elapsed, anchor int64
	incomplete      bool

	streaming, activity     bool
	lastOutput, lastElapsed int64
	sample                  SpeedSample
	trend                   []float64
}

func (t *turnTPS) begin() {
	*t = turnTPS{counters: t.counters, streaming: true}
	t.counters.structured.baseline = t.counters.structured.latest
	t.counters.legacy.baseline = t.counters.legacy.latest
}

func (t *turnTPS) output() int64 {
	if t.turn > 0 {
		return t.turn
	}
	c := t.counters
	return max(t.responses, c.structured.latest-c.structured.baseline, c.legacy.latest-c.legacy.baseline)
}

func (t *turnTPS) response(u *tokenUsage) {
	t.anchor = 0
	key := counts(u)
	if key.output <= 0 {
		return
	}
	if _, duplicate := t.seen[key]; duplicate {
		return
	}
	if t.seen == nil {
		t.seen = make(map[responseCounts]struct{})
	}
	t.seen[key] = struct{}{}
	if key.output > math.MaxInt64-t.responses {
		t.incomplete = true
		return
	}
	t.responses += key.output
}

// 按起点保持互不重叠的区间。常见的顺序追加不需要重新排序或重算整轮，
// 乱序、嵌套、相接和重复时间段都只计一次。
func (t *turnTPS) interval(start, end int64) bool {
	if start < 0 || end <= start || end-start > maxIntervalMS {
		return false
	}
	i := sort.Search(len(t.windows), func(i int) bool { return t.windows[i].end >= start })
	j := i
	for j < len(t.windows) && t.windows[j].start <= end {
		w := t.windows[j]
		start, end = min(start, w.start), max(end, w.end)
		t.elapsed -= w.end - w.start
		j++
	}
	t.windows = slices.Replace(t.windows, i, j, modelInterval{start, end})
	t.elapsed += end - start
	return true
}

func isModelOutput(kind string) bool {
	return strings.EqualFold(kind, "AgentMessage") || strings.EqualFold(kind, "Reasoning")
}

func (t *turnTPS) observe(e event) {
	p := &e.Payload
	t.counters.observe(e)
	if !t.streaming {
		return
	}
	switch {
	case e.Type == "token_usage_record":
		t.turn = max(t.turn, e.turnOutput())
		if p.Usage != nil {
			t.response(p.Usage)
		}
	case e.Type == "event_msg" && p.Type == "token_count" && p.Info != nil:
		if u := p.Info.Last; u != nil && countOrMissing(u.Output) > 0 {
			t.response(u)
		}
	case e.Type == "event_msg" && p.Type == "item_completed":
		if !isModelOutput(p.Item.Type) {
			t.activity = true
			return
		}
		if t.interval(p.Start, p.End) {
			t.anchor = max(t.anchor, p.End)
		}
	case e.Type == "response_item":
		switch p.Type {
		case "function_call_output", "custom_tool_call_output":
			t.anchor = 0
		case "function_call", "custom_tool_call", "local_shell_call":
			// 从同一响应中最近的模型输出末尾，到调用发出的时间，估算生成参数
			// 的耗时。不能从前一次响应借起点，工具执行和等待时间均不参与。
			end := e.Time.UnixMilli()
			if t.anchor == 0 || e.Time.IsZero() || !t.interval(t.anchor, end) {
				t.incomplete = true
				return
			}
			t.anchor = end
		}
		return
	default:
		return
	}
	t.refresh(e.Time)
}

func (t *turnTPS) rate() float64 {
	if t.incomplete || t.elapsed <= 0 || t.output() <= 0 {
		return 0
	}
	rate := 1000 * float64(t.output()) / float64(t.elapsed)
	if rate > MaxTPS {
		return 0
	}
	return rate
}

func (t *turnTPS) held() bool {
	return t.streaming && t.sample.TPS > 0 && (t.activity || t.incomplete ||
		t.elapsed > t.lastElapsed || t.output() > t.lastOutput)
}

func (t *turnTPS) refresh(at time.Time) {
	if t.elapsed <= t.lastElapsed || t.output() <= t.lastOutput {
		return
	}
	value := t.rate()
	if value == 0 {
		return
	}
	if t.sample.TPS > 0 {
		value = tpsAlpha*value + (1-tpsAlpha)*t.sample.TPS
	}
	t.lastOutput, t.lastElapsed, t.activity = t.output(), t.elapsed, false
	if at.IsZero() || at.Before(t.sample.At) {
		at = time.UnixMilli(t.windows[len(t.windows)-1].end)
		if at.Before(t.sample.At) {
			at = t.sample.At
		}
	}
	t.sample = SpeedSample{At: at, TPS: value}
	if len(t.trend) == maxHistory {
		t.trend = slices.Delete(t.trend, 0, 1)
	}
	t.trend = append(t.trend, value)
}

// 结算永远用最终总量重新取比值；最后只到一侧计数时也不能沿用平滑读数。
func (t *turnTPS) finish(e event) {
	t.streaming = false
	t.windows, t.seen = nil, nil
	rate := t.rate()
	if !e.success() || e.Time.IsZero() || rate == 0 {
		t.sample, t.trend = SpeedSample{}, nil
		return
	}
	t.sample = SpeedSample{At: e.Time, TPS: rate}
	if len(t.trend) == 0 {
		t.trend = []float64{rate}
	} else {
		t.trend[len(t.trend)-1] = rate
	}
}
