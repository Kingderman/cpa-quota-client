package codexstats

import (
	"bufio"
	"bytes"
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
			// 额外流式扫描本轮及其前一段累计基线，窗口外不估算上下文。
			h.splitFrom = size - detailTail
			h.offset = max(0, min(h.splitFrom, s.turnOffset-maxTail)-1)
			h.skip = h.offset > 0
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
	if err := h.read(f, b, size, func(line []byte) { h.observe(line, now) }, h.skipped); err != nil {
		return err
	}
	h.size = size
	s.details = h
	return nil
}

func (h *historyTracker) skipped(prefix []byte) {
	if h.offset >= h.splitFrom {
		h.split.skipped(prefix)
	}
	if !h.active {
		return
	}
	// 超长工具返回仍然结束当前响应，不应连带丢失已经测到的模型时间。
	// 若被跳过的记录本身可能贡献计数或时间，不能把部分测量当成整轮。
	switch {
	case bytes.Contains(prefix, []byte(`"function_call_output"`)), bytes.Contains(prefix, []byte(`"custom_tool_call_output"`)):
		h.tps.anchor = 0
	case bytes.Contains(prefix, []byte(`"item_completed"`)) && (bytes.Contains(prefix, []byte(`"CommandExecution"`)) ||
		bytes.Contains(prefix, []byte(`"FileChange"`)) || bytes.Contains(prefix, []byte(`"McpToolCall"`))):
		h.tps.activity = true
	case bytes.Contains(prefix, []byte(`"item_completed"`)), bytes.Contains(prefix, []byte(`"token_count"`)),
		bytes.Contains(prefix, []byte(`"token_usage_record"`)), bytes.Contains(prefix, []byte(`"function_call"`)),
		bytes.Contains(prefix, []byte(`"custom_tool_call"`)), bytes.Contains(prefix, []byte(`"local_shell_call"`)):
		h.tps.incomplete = true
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
	for {
		line, err := b.reader.ReadSlice('\n')
		switch err {
		case io.EOF:
			return nil
		case bufio.ErrBufferFull, nil:
		default:
			return err
		}
		if !c.skip && (err == bufio.ErrBufferFull || len(large) > 0) {
			if (len(large) == 0 && !longDetail(line)) || len(large)+len(line) > maxTail {
				if skipped != nil {
					if len(large) > 0 {
						skipped(large[:maxLine])
					} else {
						skipped(line)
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
