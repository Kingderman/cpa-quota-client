package codexstats

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// Session 表示一条主会话当前这一轮的读数。ID 是会话短标识，同一会话的新任务
// 沿用 ID，通过 StartedAt 区分。Project 仅保留清洗过的工作目录末段。
type Session struct {
	Snapshot
	ID, Project          string
	StartedAt, UpdatedAt time.Time
	Breakdown            ContextBreakdown
	// 详情历史跨越同一主会话的多轮任务，按时间升序，不能用于本轮的即时读数。
	SpeedHistory []SpeedSample
	CacheHistory []CacheSample
}

const (
	idle        = "暂无运行中的任务"
	missing     = "未找到 Codex 会话"
	unavailable = "无法读取 Codex 会话"
	running     = "运行中"
	finished    = "最近完成"
	idleTimeout = 30 * time.Minute
	recentLimit = 24 * time.Hour
)

// ReadActive 返回所有运行中的主任务，按开始时间升序排列，避免行随每次写入跳动。
func (r *Reader) ReadActive() ([]Session, string) { return r.readActive(time.Now()) }

// LastFinished 从各会话最后一轮中返回 24 小时内最近正常完成的一轮，不重复访问文件。
func (r *Reader) LastFinished() (Session, bool) {
	return r.last, r.last.Status == finished
}

var (
	uuid        = regexp.MustCompile(`(?i)^[a-f0-9]{8}(-[a-f0-9]{4}){3}-[a-f0-9]{12}$`)
	projectName = regexp.MustCompile(`^[\pL\pN._() -]{1,64}$`)
	credential  = regexp.MustCompile(`(?i)cum-|(^|[^\pL\pN])(sk-|bearer |authorization|x-api-key|api[_-]key)`)
)

func shortID(id, name string) string {
	if uuid.MatchString(id) {
		return strings.ToLower(id[len(id)-8:])
	}
	hash := sha256.Sum256([]byte(name))
	return hex.EncodeToString(hash[:4])
}

func displayProject(cwd string) string {
	base := path.Base(strings.TrimRight(strings.ReplaceAll(cwd, `\`, "/"), "/"))
	if !projectName.MatchString(base) || base == "." || base == ".." ||
		strings.TrimSpace(base) != base || credential.MatchString(base) {
		return "本地会话"
	}
	return base
}

// 只记录字段是否有非 null 值，不保留错误文本或限流详情。
type jsonPresent bool

func (flag *jsonPresent) UnmarshalJSON(b []byte) error {
	*flag = jsonPresent(!bytes.Equal(b, []byte("null")))
	return nil
}

func (e event) starts() bool {
	return e.Type == "event_msg" && (e.Payload.Type == "task_started" || e.Payload.Type == "turn_started")
}

// 旧格式没有 thread_id。只要出现显式归属，就不能将其他线程的数据算进主会话。
func (e *event) forThread(hash [sha256.Size]byte) bool {
	if hash == ([sha256.Size]byte{}) {
		return true
	}
	for _, id := range [...]string{e.ThreadID, e.Payload.ThreadID} {
		if id != "" && sha256.Sum256([]byte(strings.ToLower(id))) != hash {
			return false
		}
	}
	return true
}

func (e event) ends() bool {
	if e.Type == "event_msg" {
		switch e.Payload.Type {
		case "task_complete", "turn_complete", "turn_aborted", "task_aborted", "shutdown_complete":
			return true
		}
	}
	return false
}

func (e event) success() bool {
	return !bool(e.Payload.Error) && (e.Payload.Type == "task_complete" || e.Payload.Type == "turn_complete")
}

func (e *event) decode(line []byte, now time.Time) bool {
	if json.Unmarshal(line, e) != nil {
		return false
	}
	if e.Time.IsZero() {
		switch {
		case e.starts() && e.Payload.Started > 0:
			e.Time = time.Unix(e.Payload.Started, 0)
		case e.ends() && e.Payload.Completed > 0:
			e.Time = time.Unix(e.Payload.Completed, 0)
		case e.Type == "event_msg" && e.Payload.End > 0:
			e.Time = time.UnixMilli(e.Payload.End)
		}
	}
	return !e.Time.After(now.Add(allowedClockSkew))
}

func (s *session) begin(e event) {
	s.turnOffset = s.offset
	s.StartedAt, s.UpdatedAt, s.turn = e.Time, e.Time, e.Payload.Turn
	s.Project = s.initialProject
	s.Snapshot = Snapshot{Status: running, ContextWindow: e.Payload.Window}
	if s.fastThreadID != "" && uuid.MatchString(s.turn) {
		digest := sha256.Sum256([]byte(s.fastThreadID + "\n" + strings.ToLower(s.turn)))
		s.FastTurnHash = hex.EncodeToString(digest[:])
	}
	s.awaitCount, s.lastCount = false, usageStamp{}
	s.pending = false
}

func (s *session) observe(line []byte, now time.Time) {
	var e event
	if e.decode(line, now) {
		s.record(e)
	} else if bytes.Contains(line, []byte(`"token_usage_record"`)) {
		s.clearResponse()
	}
}

func (s *session) clearResponse() {
	s.ResponseHash, s.ResponseAt, s.awaitCount = "", time.Time{}, false
}

// 只采集本轮结构化用量中的响应 ID。它不是加速证明，是否生效还要向服务器核对。
func (s *session) observeResponse(e event) {
	p := e.Payload
	if p.Error {
		s.clearResponse()
		return
	}
	if e.Type == "token_usage_record" {
		if e.Time.Before(s.ResponseAt) && !e.Time.IsZero() {
			return
		}
		id := p.ResponseID
		if id == "" || len(id) > 512 || strings.TrimSpace(id) != id || strings.IndexFunc(id, unicode.IsControl) != -1 || e.Time.IsZero() {
			s.clearResponse()
			return
		}
		digest := sha256.Sum256([]byte(id))
		hash := hex.EncodeToString(digest[:])
		if s.ResponseHash != hash {
			s.ResponseHash, s.ResponseAt = hash, e.Time
		}
		s.awaitCount = true
		return
	}
	if e.Type != "event_msg" {
		return
	}
	switch p.Type {
	case "error", "stream_error", "response_started", "request_started":
		s.clearResponse()
	case "item_started", "item_completed":
		// 常见顺序为新消息先到、用量稍后到。绝不能让旧回执为新消息着色。
		if isModelOutput(p.Item.Type) {
			s.clearResponse()
		}
	case "token_count":
		if p.Info == nil || p.Info.Last == nil {
			return
		}
		u := p.Info.Last
		stamp := usageStamp{input: countOrMissing(u.Input), cached: countOrMissing(u.Cached), output: countOrMissing(u.Output), used: countOrMissing(u.Total), total: -1}
		if p.Info.Total != nil {
			stamp.total = countOrMissing(p.Info.Total.Total)
		}
		if !s.awaitCount && stamp != s.lastCount {
			// 只有旧格式用量的新请求没有可用于匹配的 ID。
			s.clearResponse()
		}
		s.awaitCount, s.lastCount = false, stamp
	}
}

func terminalPrefix(line []byte) bool {
	return bytes.Contains(line, []byte(`"event_msg"`)) &&
		(bytes.Contains(line, []byte(`"task_complete"`)) || bytes.Contains(line, []byte(`"turn_complete"`)) ||
			bytes.Contains(line, []byte(`"task_aborted"`)) || bytes.Contains(line, []byte(`"turn_aborted"`)) ||
			bytes.Contains(line, []byte(`"shutdown_complete"`)))
}

func (s *session) record(e event) {
	if !e.forThread(s.threadHash) {
		if e.Type == "token_usage_record" {
			s.clearResponse()
		}
		return
	}
	if e.starts() && !e.Time.IsZero() {
		if s.Status == running && s.turn != "" && s.turn == e.Payload.Turn {
			return
		}
		s.begin(e)
		return
	}
	if s.Status != running || (s.turn != "" && e.Payload.Turn != "" && e.Payload.Turn != s.turn) ||
		(!e.Time.IsZero() && e.Time.Before(s.StartedAt)) {
		return
	}
	if e.ends() {
		s.Status = ""
		s.FastTurnHash = ""
		if e.success() && !e.Time.IsZero() {
			s.Status, s.UpdatedAt = finished, e.Time
		} else {
			s.clearResponse()
		}
		return
	}
	switch e.Type {
	case "event_msg", "response_item", "turn_context", "token_usage_record", "compacted":
		if e.Type == "turn_context" && e.Payload.CWD != "" {
			s.Project = displayProject(e.Payload.CWD)
		}
		if e.Time.After(s.UpdatedAt) {
			s.UpdatedAt = e.Time
		}
		if e.Payload.End > 0 && time.UnixMilli(e.Payload.End).Before(s.StartedAt) {
			return
		}
		s.observeResponse(e)
		s.apply(e)
	}
}

// 逆向扫描按实际换行位置取完整行。跨块时只补读这一行的缺口，
// 超长行仅允许与此次逆查相关的候选事件补读，避免把大段工具输出装入内存。
func (b *buffers) lineAt(f *os.File, suffix []byte, offset, size int64, allowLong func([]byte) bool) ([]byte, error) {
	if size <= 0 || size >= maxTail {
		return nil, nil
	}
	n := min(size, maxLine)
	var prefix []byte
	if int64(len(suffix)) >= n {
		prefix = suffix[:n]
	} else {
		prefix = b.tail[maxLine : maxLine+n]
		copy(prefix, suffix)
		if _, err := f.ReadAt(prefix[len(suffix):], offset+int64(len(suffix))); err != nil {
			return nil, err
		}
	}
	if size < maxLine {
		return prefix, nil
	}
	if !allowLong(prefix) {
		return nil, nil
	}
	line := make([]byte, size)
	copy(line, prefix)
	_, err := f.ReadAt(line[n:], offset+n)
	return line, err
}

// 从尾到头按行访问 [from, to)，跳过尚未换行的尾行。逆查起点和累计量
// 共用同一缓存，不移动正向增量读取的游标，也不把大段正文拼入内存。
func (b *buffers) reverseLines(f *os.File, from, to int64, allowLong func([]byte) bool, visit func([]byte, int64, int64) bool) error {
	if b.tail == nil {
		b.tail = make([]byte, 2*maxLine)
	}
	lineEnd := int64(-1)
	for end := to; end > from; {
		start := max(from, end-maxLine)
		block := b.tail[:end-start]
		if _, err := f.ReadAt(block, start); err != nil {
			return err
		}
		for limit := len(block); limit >= 0; {
			stop := bytes.LastIndexByte(block[:limit], '\n')
			if stop < 0 && start != from {
				break
			}
			limit = stop
			pos := start + int64(stop+1)
			line, err := b.lineAt(f, block[stop+1:], pos, lineEnd-pos, allowLong)
			if err != nil {
				return err
			}
			if len(line) > 0 && visit(line, pos, lineEnd+1) {
				return nil
			}
			lineEnd = pos - 1
		}
		end = start
	}
	return nil
}

// 首读或追加跨越尾窗时，逆向分块找最近一轮开始位置。即使工具输出很大，
// task_started 早已离开 4 MiB 的指标窗口，也能确定当前任务及其初始模型。
func (s *session) seekTurn(f *os.File, b *buffers, now time.Time, hydrate bool) error {
	var model, project, turn string
	var terminalEnd, pos, after int64
	var first event
	var boundary bool
	err := b.reverseLines(f, s.offset, s.info.Size(), terminalPrefix, func(line []byte, at, next int64) bool {
		if !bytes.Contains(line, []byte(`"event_msg"`)) &&
			!bytes.Contains(line, []byte(`"turn_context"`)) {
			return false
		}
		if first.starts() && !terminalPrefix(line) && !bytes.Contains(line, []byte(`"task_started"`)) &&
			!bytes.Contains(line, []byte(`"turn_started"`)) && !bytes.Contains(line, []byte(`"turn_context"`)) {
			return false
		}
		var e event
		if !e.decode(line, now) || !e.forThread(s.threadHash) {
			return false
		}
		if first.starts() {
			// 同一活动轮可能重发 started。其他轮次的终点可能迟到，
			// 只有不同的起点或本轮上次的终点才足以确认边界。
			if e.ends() && (e.Payload.Turn == "" || e.Payload.Turn == first.Payload.Turn) ||
				e.starts() && !e.Time.IsZero() && e.Payload.Turn != first.Payload.Turn {
				boundary = true
				return true
			}
			if !e.starts() && (e.Type != "turn_context" || e.Payload.Turn != first.Payload.Turn) {
				return false
			}
		}
		if e.Type == "turn_context" && model == "" {
			model, turn = displayModel(e.Payload.Model), e.Payload.Turn
			if e.Payload.CWD != "" {
				project = displayProject(e.Payload.CWD)
			}
		}
		if e.starts() && !e.Time.IsZero() {
			first, pos, after = e, at, next
			return e.Payload.Turn == ""
		}
		if !e.ends() {
			return false
		}
		if at < s.info.Size()-maxTail {
			terminalEnd = next
		}
		if !hydrate && s.Status != running && !e.Time.IsZero() && now.Sub(e.Time) >= idleTimeout {
			s.Status, s.UpdatedAt, s.pending = "", e.Time, e.success()
			s.FastTurnHash = ""
			if s.pending {
				s.Status = finished
			}
			s.offset, s.skip = next, false
			return true
		}
		return false
	})
	if err != nil {
		return err
	}
	if first.starts() && (boundary || s.Status != running || s.turn == "" || first.Payload.Turn != s.turn) {
		s.begin(first)
		s.turnOffset = pos
		if turn == "" || s.turn == "" || turn == s.turn {
			s.Model = model
			if project != "" {
				s.Project = project
			}
		}
		s.offset, s.skip = after, false
	}
	// 收尾后仍可能产生大量工具事件。先读到收尾，不能因最后的指标窗口
	// 不含终止事件就误将已完成任务当作运行中。
	if terminalEnd > s.offset {
		return s.consume(f, b.reader, terminalEnd, now)
	}
	return nil
}
