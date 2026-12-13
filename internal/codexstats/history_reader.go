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
	result := s.copy()
	if s.details == nil || s.details.size != s.info.Size() {
		if err := s.loadDetails(root, name, b, now); err != nil {
			s.details = nil
			result.Breakdown = ContextBreakdown{Other: s.ContextUsed, Partial: true}
			return result
		}
	}
	h := s.details
	result.SpeedHistory = slices.Clone(h.speeds)
	result.CacheHistory = slices.Clone(h.cache)
	result.Breakdown = h.split.breakdown(result.ContextUsed, result.UsageAt)
	// 极长的收尾输出可能把整轮移出详情尾窗，仍保留已核实的最后样本。
	if len(result.SpeedHistory) == 0 && s.HasTPS {
		result.SpeedHistory = []SpeedSample{{At: s.SpeedAt, TPS: s.TPS}}
	}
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
	if h == nil || size-h.offset > detailTail {
		truncated := size > detailTail
		h = &historyTracker{}
		h.split.reset(truncated)
		if truncated {
			// 尾窗可能从任务中间开始。遇到首个完整起始事件前，只接受能
			// 归入已知末轮的样本，避免把更早任务收尾后的事件误认成请求。
			h.started, h.turn = s.StartedAt, s.turn
			h.active = s.Status == running || s.endOffset >= size-detailTail
			// 超长会话只额外补读开头的元信息，不把旧对话或指标混进尾窗。
			var head detailCursor
			prefix := min(int64(1<<20), size-detailTail)
			if err := head.read(f, b, prefix, func(line []byte) {
				if bytes.Contains(line, []byte(`"session_meta"`)) || bytes.Contains(line, []byte(`"world_state"`)) {
					h.split.observe(line)
				}
			}, nil); err != nil {
				return err
			}
			h.offset, h.skip = size-detailTail-1, true
		}
	}
	if err := h.read(f, b, size, func(line []byte) { h.observe(line, now) }, func(prefix []byte) { h.split.skipped(prefix) }); err != nil {
		return err
	}
	h.size = size
	s.details = h
	return nil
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
	return terminalPrefix(prefix) || bytes.Contains(prefix, []byte(`"AgentMessage"`)) ||
		bytes.Contains(prefix, []byte(`"response_item"`)) || bytes.Contains(prefix, []byte(`"compacted"`)) ||
		bytes.Contains(prefix, []byte(`"world_state"`))
}
