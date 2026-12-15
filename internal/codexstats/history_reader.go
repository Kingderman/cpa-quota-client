package codexstats

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"slices"
	"time"
)

// 只给运行中、最近完成及详情页选定的会话载入详情。读取失败时不影响已有摘要，
// 下次轮询可重新载入，不将别的会话或旧文件的详情关联到当前任务。
func (s *session) detailCopy(root *os.Root, name string, b *buffers, now time.Time) Session {
	result := s.Session
	if s.details == nil || s.details.size != s.info.Size() {
		if err := s.loadDetails(root, name, b, now); err != nil {
			s.details = nil
			result.Breakdown = ContextBreakdown{Other: s.ContextUsed, Partial: true}
			return result
		}
	}
	h := s.details
	h.applySpeed(&result, s.turn)
	result.CacheHistory = slices.Clone(h.cache)
	result.Breakdown = h.split.breakdown(result.ContextUsed, result.UsageAt)
	// 极长的收尾输出可能把整轮移出详情尾窗，仍保留已核实的最后样本。
	if len(result.CacheHistory) == 0 && s.HasCache && !s.UsageAt.IsZero() {
		result.CacheHistory = []CacheSample{{At: s.UsageAt, Input: s.Input, Cached: s.Cached}}
	}
	return result
}

func (s *session) loadDetails(root *os.Root, name string, b *buffers, now time.Time) error {
	f, err := root.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	size := s.info.Size()
	if !os.SameFile(fi, s.info) || fi.Size() < size {
		return io.ErrUnexpectedEOF
	}
	mark, err := checkpoint(f, size)
	if err != nil {
		return err
	}
	if mark != s.mark {
		return io.ErrUnexpectedEOF
	}
	if b.reader == nil {
		b.reader = bufio.NewReaderSize(f, maxLine)
	}

	h := s.details
	if h == nil {
		truncated := size > detailTail
		h = &historyTracker{threadHash: s.threadHash}
		h.split.reset(truncated)
		if truncated {
			// 模型时间必须从真实开始事件起完整重放。若本轮超出详情尾窗，
			// 额外流式扫描本轮，窗口外不估算上下文。需要前轮累计基线时再逆查。
			h.splitFrom = size - detailTail
			h.offset = min(h.splitFrom-1, s.turnOffset)
			h.skip = h.offset > 0 && h.offset != s.turnOffset
			if h.offset > 0 {
				h.prefixEnd = -1
			}
			var head detailCursor
			prefix := min(int64(1<<20), h.splitFrom)
			if err := head.read(f, b, prefix, func(line []byte) {
				if bytes.Contains(line, []byte(`"session_meta"`)) || bytes.Contains(line, []byte(`"world_state"`)) {
					h.split.observe(line)
				}
			}, nil); err != nil {
				return err
			}
		}
	}
	// 只在本次读盘期间引用文件。正向游标不受 ReadAt 逆查影响。
	restore := func(e event) {
		if err == nil {
			err = h.restoreCounter(f, b, now, e)
		}
	}
	visit := func(line []byte) {
		if h.prefixEnd < 0 {
			h.prefixEnd = h.offset
		}
		h.observeRow(line, now, restore)
	}
	if readErr := h.read(f, b, size, visit, h.skipped); readErr != nil {
		return readErr
	}
	if err != nil {
		return err
	}
	h.size = size
	s.details = h
	return nil
}

// 仅当第一次收到某种有效累计量且没有可用的当轮口径时，才逆查该载体。
// 首个有效读数随后会把 known 置真；即使历史中没有基线，也只追溯一次。
func (h *historyTracker) restoreCounter(f *os.File, b *buffers, now time.Time, e event) error {
	structured := e.Type == "token_usage_record"
	target, field := &h.tps.counters.legacy, []byte(`"total_token_usage"`)
	if structured {
		target, field = &h.tps.counters.structured, []byte(`"thread_token_usage"`)
	}
	if target.known || e.turnOutput() > 0 {
		return nil
	}
	var current outputCounters
	current.observe(e)
	if !current.structured.known && !current.legacy.known {
		return nil
	}
	longUsage := func(prefix []byte) bool {
		return bytes.Contains(prefix, []byte(`"token_usage_record"`)) || bytes.Contains(prefix, []byte(`"token_count"`))
	}
	return b.reverseLines(f, 0, h.prefixEnd, longUsage, func(line []byte, _, _ int64) bool {
		if !bytes.Contains(line, field) {
			return false
		}
		var previous event
		if !previous.decode(line, now) || !previous.forThread(h.threadHash) {
			return false
		}
		var prior outputCounters
		prior.observe(previous)
		if structured {
			*target = prior.structured
		} else {
			*target = prior.legacy
		}
		return target.known
	})
}

// 时间戳可能损坏。单独解出归属再判断是否影响当前轮，不能用正文中的
// thread_id、turn_id 或 function_call 字样猜测事件类型。
func (h *historyTracker) skipped(line []byte) {
	var meta struct {
		event
		Stamp json.RawMessage `json:"timestamp"`
		Turn  string          `json:"turn_id"`
	}
	if json.Unmarshal(line, &meta) != nil {
		if h.offset >= h.splitFrom {
			h.split.skipped()
		}
		return
	}
	p := &meta.Payload
	if !meta.forThread(h.threadHash) || h.turn != "" &&
		(meta.Turn != "" && meta.Turn != h.turn || p.Turn != "" && p.Turn != h.turn) {
		return
	}
	var at time.Time
	if json.Unmarshal(meta.Stamp, &at) == nil && !at.IsZero() && at.Before(h.started) {
		return
	}
	if h.offset >= h.splitFrom {
		h.split.skipped(line)
	}
	if !h.active {
		return
	}
	switch meta.Type {
	case "response_item":
		switch p.Type {
		case "function_call_output", "custom_tool_call_output":
			h.tps.anchor = 0
		case "function_call", "custom_tool_call", "local_shell_call":
			h.tps.incomplete = true
		}
	case "event_msg":
		switch p.Type {
		case "item_completed":
			if p.Item.Type == "" || isModelOutput(p.Item.Type) {
				h.tps.incomplete = true
			} else {
				h.tps.activity = true
			}
		case "token_count":
			h.tps.incomplete = true
		}
	case "token_usage_record":
		h.tps.incomplete = true
	}
}

// 超限行的归属字段可能在巨大参数或输出之后。流式省略长字符串、数组和
// 三层以下的对象，再用 encoding/json 解出记录、payload、item 的白名单字段。
// 只在本次读取中保存有界的结构，跨轮询不持有正文或未写完的一行。
type recordShape struct {
	data               []byte
	depth, omit, start int
	quoted, escaped    bool
}

func (s *recordShape) write(block []byte) {
	for _, c := range block {
		if len(s.data) >= maxLine {
			return
		}
		if s.quoted {
			if c == '"' && !s.escaped {
				s.quoted = false
				if s.omit == 0 {
					if len(s.data)-s.start > 1024 {
						s.data = s.data[:s.start]
					}
					s.data = append(s.data, c)
				}
			} else {
				if s.omit == 0 && len(s.data)-s.start <= 1024 {
					s.data = append(s.data, c)
				}
				s.escaped = c == '\\' && !s.escaped
			}
			continue
		}
		switch c {
		case '"':
			s.quoted, s.start = true, len(s.data)+1
		case '[', '{':
			s.depth++
			if s.omit == 0 && (c == '[' || s.depth > 3) {
				s.omit = s.depth
				s.data = append(s.data, "null"...)
			}
		case ']', '}':
			s.depth--
			if s.omit != 0 && s.depth < s.omit {
				s.omit = 0
				continue
			}
		}
		if s.omit == 0 {
			s.data = append(s.data, c)
		}
	}
}

type detailCursor struct {
	offset int64
	skip   bool
}

// 读取完整行后才推进游标。大行分块处理，仅对可能影响详情的行补读至
// 4 MiB 上限，省略的行告知上下文估算器，避免将局部估算标为完整。
func (c *detailCursor) read(f *os.File, b *buffers, end int64, visit, skipped func([]byte)) error {
	b.reader.Reset(io.NewSectionReader(f, c.offset, end-c.offset))
	var large []byte
	var shape *recordShape
	var shapeStart int64
	for {
		line, err := b.reader.ReadSlice('\n')
		switch err {
		case io.EOF:
			if shape != nil {
				c.offset, c.skip = shapeStart, false
			}
			return nil
		case bufio.ErrBufferFull, nil:
		default:
			return err
		}
		if !c.skip && (err == bufio.ErrBufferFull || len(large) > 0) {
			if (len(large) == 0 && !longDetail(line)) || len(large)+len(line) > maxTail {
				if skipped != nil {
					prefix := line
					if len(large) > 0 {
						prefix = large[:maxLine]
					}
					if bytes.HasPrefix(bytes.TrimSpace(prefix), []byte("{")) {
						shape, shapeStart = &recordShape{}, c.offset
						shape.write(large)
					} else {
						skipped(nil)
					}
				}
				c.offset += int64(len(large))
				c.skip = true
			} else {
				if len(large) == 0 {
					if b.large == nil {
						b.large = make([]byte, 0, maxTail)
					}
					large = b.large[:0]
				}
				large = append(large, line...)
				if err == bufio.ErrBufferFull {
					continue
				}
				line = large
			}
			large = nil
		}
		if !c.skip {
			visit(line)
		} else if shape != nil {
			shape.write(line)
			if err == nil {
				skipped(shape.data)
				shape = nil
			}
		}
		c.offset += int64(len(line))
		c.skip = err == bufio.ErrBufferFull
	}
}

func longDetail(prefix []byte) bool {
	return terminalPrefix(prefix) || bytes.Contains(prefix, []byte(`"item_completed"`)) ||
		bytes.Contains(prefix, []byte(`"token_count"`)) || bytes.Contains(prefix, []byte(`"token_usage_record"`)) ||
		bytes.Contains(prefix, []byte(`"response_item"`)) || bytes.Contains(prefix, []byte(`"compacted"`)) ||
		bytes.Contains(prefix, []byte(`"world_state"`))
}
