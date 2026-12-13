package codexstats

import (
	"bytes"
	"encoding/json"
	"hash/maphash"
	"strings"
	"time"
)

// ContextBreakdown 对应最近一条有效用量的已用上下文。除独立上报的技能
// 目录外，分项为本机可见内容的估算；Other 保留尚未归类的全部差额。
type ContextBreakdown struct {
	MCP, Skills, Conversation, Tools, Instructions, Other int64
	Partial, Compacted, SkillsReported                    bool
}

// 只缓存数值、时间和进程内散列，不把对话、调用参数或工具输出交给界面。
// 静态目录可被 world_state 更新，动态文字随压缩替换，不能跨窗口累加。
type contextTracker struct {
	visible                            ContextBreakdown
	base, skillList, toolList, mcpList int64
	directories                        [3]int64
	mcpDescriptions                    map[uint64]int64
	calls                              map[uint64]bool
	pending, current                   contextSample
	replaced                           bool
	lastUsage                          usageStamp
}

type contextSample struct {
	at    time.Time
	total int64
	value ContextBreakdown
}

var contextSeed = maphash.MakeSeed()

func (c *contextTracker) reset(truncated bool) {
	*c = contextTracker{}
	c.visible.Partial = truncated
}

func (c *contextTracker) compact() {
	// 技能目录与基础指令独立于历史正文，后续 world_state 可刷新目录。
	*c = contextTracker{
		base: c.base, directories: c.directories, replaced: true,
		visible: ContextBreakdown{Partial: c.visible.Partial, Compacted: true},
	}
}

func (c *contextTracker) skipped(prefix ...[]byte) {
	if len(prefix) != 0 && bytes.Contains(prefix[0], []byte(`"compacted"`)) {
		c.compact()
	}
	c.visible.Partial = true
}

// 普通文本采用项目的 ASCII 每 4 字节、其他 UTF-8 每 3 字节的近似口径。
// 跳过内联媒体，不从图片大小推断 Token 数。只估算送入上下文的可见文本。
func textUnits(s string) int64 {
	if s == "" || strings.HasPrefix(s, "data:image/") || strings.HasPrefix(s, "data:audio/") {
		return 0
	}
	var ascii int64
	for i := 0; i < len(s); i++ {
		if s[i] < 128 {
			ascii++
		}
	}
	return (3*ascii + 4*(int64(len(s))-ascii) + 11) / 12
}

func (c *contextTracker) counts(used int64) ContextBreakdown {
	b := c.visible
	b.Instructions += c.base
	b.Tools += c.toolList
	if c.mcpList != 0 {
		b.MCP += c.mcpList
	} else {
		for _, n := range c.mcpDescriptions {
			b.MCP += n
		}
	}
	// skills 可能与 host_skills / cloud_skills 表示同一目录。
	reported := max(c.directories[0], c.directories[1]+c.directories[2])
	if reported > used {
		return ContextBreakdown{Other: used, Partial: true, Compacted: b.Compacted}
	}
	if reported > 0 {
		b.SkillsReported = b.Skills == 0
	} else {
		b.Skills += c.skillList
	}
	sum := b.MCP + b.Skills + b.Conversation + b.Tools + b.Instructions
	// 只有可见估算超过剩余预算时才向下限幅。绝不放大样本填满未归类空间。
	if room := used - reported; sum > room {
		b.Partial = true
		for _, n := range []*int64{&b.MCP, &b.Skills, &b.Conversation, &b.Tools, &b.Instructions} {
			*n = int64(float64(*n) * float64(room) / float64(sum))
		}
	}
	b.Skills += reported
	b.Other = used - b.MCP - b.Skills - b.Conversation - b.Tools - b.Instructions
	return b
}

func (c *contextTracker) breakdown(used int64, at time.Time) ContextBreakdown {
	if used <= 0 {
		return ContextBreakdown{}
	}
	if c.current.total == used && c.current.at.Equal(at) {
		return c.current.value
	}
	return ContextBreakdown{Other: used, Partial: true}
}

type contextEnvelope struct {
	Time    time.Time `json:"timestamp"`
	Type    string    `json:"type"`
	Payload struct {
		contextItem
		Base struct {
			Text string `json:"text"`
		} `json:"base_instructions"`
		Full  bool `json:"full"`
		State struct {
			Skills *skillUsage        `json:"skills"`
			Host   *skillUsage        `json:"host_skills"`
			Cloud  *skillUsage        `json:"cloud_skills"`
			Tools  map[string]*string `json:"tools"`
		} `json:"state"`
		Replacement []contextItem `json:"replacement_history"`
		Usage       tokenUsage    `json:"usage"`
		Info        *struct {
			Last  *tokenUsage `json:"last_token_usage"`
			Total *tokenUsage `json:"total_token_usage"`
		} `json:"info"`
		RateLimits jsonPresent `json:"rate_limits"`
	} `json:"payload"`
}

type skillUsage struct {
	Usage *struct {
		Tokens *int64 `json:"tokens"`
	} `json:"usage"`
}

func (c *contextTracker) observe(line []byte) {
	// 跳过推理、工具执行副本等大行。output 字段和 message 正文仅在
	// response_item 解码一次，event_msg 的同一内容副本不参与估算。
	if !bytes.Contains(line, []byte(`"response_item"`)) &&
		!bytes.Contains(line, []byte(`"world_state"`)) &&
		!bytes.Contains(line, []byte(`"session_meta"`)) &&
		!bytes.Contains(line, []byte(`"compacted"`)) &&
		!bytes.Contains(line, []byte(`"token_usage_record"`)) &&
		!bytes.Contains(line, []byte(`"token_count"`)) &&
		!bytes.Contains(line, []byte(`"context_compacted"`)) {
		return
	}
	var e contextEnvelope
	if json.Unmarshal(bytes.TrimPrefix(line, []byte("\xef\xbb\xbf")), &e) != nil {
		c.skipped(line)
		return
	}
	p := &e.Payload
	switch e.Type {
	case "session_meta":
		c.base = textUnits(p.Base.Text)
	case "world_state":
		if p.Full {
			c.directories = [3]int64{}
			c.mcpDescriptions = nil
		}
		for i, d := range []*skillUsage{p.State.Skills, p.State.Host, p.State.Cloud} {
			if d != nil && d.Usage != nil && d.Usage.Tokens != nil {
				n := *d.Usage.Tokens
				if n >= 0 && n < 1<<40 {
					c.directories[i] = n
				}
			}
		}
		for k, v := range p.State.Tools {
			if !strings.HasPrefix(k, "mcp__") {
				continue
			}
			if c.mcpDescriptions == nil {
				c.mcpDescriptions = make(map[uint64]int64)
			}
			h := maphash.String(contextSeed, k)
			if v == nil {
				delete(c.mcpDescriptions, h)
				continue
			}
			if len(c.mcpDescriptions) < 512 {
				c.mcpDescriptions[h] = textUnits(k) + textUnits(*v)
			} else {
				c.visible.Partial = true
			}
		}
	case "compacted":
		c.compact()
		for i := range p.Replacement {
			c.include(&p.Replacement[i])
		}
	case "response_item":
		c.include(&p.contextItem)
	case "token_usage_record":
		// 此记录通常先于工具返回，token_count 可能在工具返回之后。
		// 用同一次请求的快照，不能把刚返回、下轮才发送的内容提前计入。
		if n := p.Usage.Total; n != nil && *n > 0 {
			c.pending = contextSample{e.Time, *n, c.counts(*n)}
		}
	case "event_msg":
		if p.Type == "context_compacted" {
			if !c.replaced {
				c.compact()
			}
			return
		}
		if p.Type != "token_count" || p.Info == nil || p.Info.Last == nil || e.Time.Before(c.current.at) {
			return
		}
		var usage Snapshot
		usage.usage(e.Time, 0, *p.Info.Last)
		if usage.ContextUsed <= 0 {
			return
		}
		c.replaced = false
		// 限流刷新可重放同一次 token_count，期间到达的工具结果属于下一次输入。
		u := p.Info.Last
		id := usageStamp{input: countOrMissing(u.Input), cached: countOrMissing(u.Cached), output: countOrMissing(u.Output), used: usage.ContextUsed, total: -1}
		if p.Info.Total != nil {
			id.total = countOrMissing(p.Info.Total.Total)
		}
		if c.pending.total == 0 && c.lastUsage == id && (id.total >= 0 || bool(p.RateLimits) || c.current.at.Equal(e.Time)) {
			c.current.at = e.Time
			return
		}
		c.lastUsage = id
		b := c.pending
		if b.total != usage.ContextUsed || b.at.After(e.Time) {
			b = contextSample{e.Time, usage.ContextUsed, c.counts(usage.ContextUsed)}
		}
		b.at = e.Time
		c.current = b
		c.pending = contextSample{}
	}
}
