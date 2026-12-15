package codexstats

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	historyScan = 30 * time.Second
	maxTail     = 4 << 20
	maxLine     = 256 << 10
)

var dateDir = regexp.MustCompile(`^[0-9]{4}(/[0-9]{2}){0,2}$`)

// Reader 供窗口后台单协程反复调用。每次读取后即关闭文件，不持有日志正文或半行。
type Reader struct {
	dir       string
	nextScan  time.Time
	files     map[string]*session
	ignored   map[string]stamp
	last      Session
	scannedAt time.Time
	viewed    *session
}

type session struct {
	Session
	details        *historyTracker
	initialProject string
	turn           string
	info           fs.FileInfo
	mark           [sha256.Size]byte
	offset         int64
	turnOffset     int64 // 本轮开始行起点，超长轮次也要从这里恢复全部模型计时。
	skip           bool
	pending        bool // 历史已完成会话先只取终点，选中最近完成后再读指标。
	awaitCount     bool // 同一请求的 token_count 可能晚于 token_usage_record。
	lastCount      usageStamp
	threadHash     [sha256.Size]byte
	fastThreadID   string // 仅在本机组合轮次匹配摘要。
}

type stamp struct {
	size int64
	at   time.Time
}

// New 遵循 Codex 的 CODEX_HOME 设置，未配置时使用当前用户的 .codex 目录。
func New() *Reader {
	home := os.Getenv("CODEX_HOME")
	if home == "" {
		profile, err := os.UserHomeDir()
		if err != nil {
			return &Reader{}
		}
		home = filepath.Join(profile, ".codex")
	}
	if !filepath.IsAbs(home) || strings.HasPrefix(filepath.ToSlash(home), "//") {
		return &Reader{}
	}
	return &Reader{
		dir:     filepath.Join(home, "sessions"),
		files:   make(map[string]*session),
		ignored: make(map[string]stamp),
	}
}

func (r *Reader) readActive(now time.Time) ([]Session, string) {
	viewed := r.viewed
	r.viewed, r.scannedAt = nil, now
	r.last = Session{}
	if r.dir == "" {
		return nil, unavailable
	}
	root, err := os.OpenRoot(r.dir)
	if err != nil {
		clear(r.files)
		clear(r.ignored)
		r.nextScan = time.Time{}
		if errors.Is(err, fs.ErrNotExist) {
			return nil, missing
		}
		return nil, unavailable
	}
	defer root.Close()

	var b buffers
	failed := r.scan(root.FS(), now, func(name string, st stamp) bool {
		if old, ok := r.ignored[name]; ok && old == st {
			return true
		}
		delete(r.ignored, name)
		// Windows 长期持有写句柄时目录的修改时间甚至长度可能滞后。
		// 对主会话始终重新打开并检查实际句柄，不按目录时间筛除。
		s, err := load(root, name, r.files[name], now, &b, false)
		if s == nil || err != nil {
			delete(r.files, name)
			if err == nil {
				r.ignored[name] = st
			}
			return err == nil || err == io.EOF
		}
		r.files[name] = s
		return true
	})
	var latest *session
	// 旧任务先只读取终点，最近一份才补齐本轮指标。如遇损坏的结束标记，
	// 从其余文件中重新选取，避免遮住真实的最近完成任务。
	for {
		name := r.lastName(now)
		if name == "" {
			break
		}
		if !r.files[name].pending {
			latest = r.files[name]
			r.last = latest.detailCopy(root, name, &b, now)
			break
		}
		s, err := load(root, name, nil, now, &b, true)
		if err != nil || s == nil {
			failed = true
			delete(r.files, name)
		} else {
			r.files[name] = s
		}
	}
	var active []Session
	for name, s := range r.files {
		if s.Status == running && now.Sub(s.UpdatedAt) < idleTimeout {
			active = append(active, s.detailCopy(root, name, &b, now))
		} else if s != latest && !(s == viewed && s.Status == finished && now.Sub(s.UpdatedAt) < recentLimit) {
			s.details = nil
		}
	}
	if len(active) != 0 {
		slices.SortFunc(active, func(a, b Session) int {
			if cmp := a.StartedAt.Compare(b.StartedAt); cmp != 0 {
				return cmp
			}
			return strings.Compare(a.ID, b.ID)
		})
		return active, running
	}
	if failed {
		return nil, unavailable
	}
	if len(r.files) == 0 {
		return nil, missing
	}
	return nil, idle
}

// FinishedFor 在同一后台协程的 ReadActive 后调用，独立取得详情页所选任务的
// 终态。只检查已有索引，至多按需补读对应文件，不替换看板的最近完成。
func (r *Reader) FinishedFor(id string, started time.Time) (Session, bool) {
	if id == "" || started.IsZero() {
		return Session{}, false
	}
	for name, s := range r.files {
		if s.ID != id || !s.StartedAt.Equal(started) {
			continue
		}
		// 在下一次轮询中保留所选任务的增量游标。离开详情页后自动释放。
		r.viewed = s
		if s.Status != finished || r.scannedAt.Sub(s.UpdatedAt) >= recentLimit {
			return Session{}, false
		}
		if r.last.ID == id && r.last.StartedAt.Equal(started) {
			return r.last, true
		}
		root, err := os.OpenRoot(r.dir)
		if err != nil {
			return Session{}, false
		}
		defer root.Close()
		return s.detailCopy(root, name, &buffers{}, r.scannedAt), true
	}
	return Session{}, false
}

func (r *Reader) lastName(now time.Time) string {
	var chosen string
	var latest time.Time
	for name, s := range r.files {
		if s.Status != finished || now.Sub(s.UpdatedAt) >= recentLimit {
			continue
		}
		if s.UpdatedAt.After(latest) || (s.UpdatedAt.Equal(latest) && name > chosen) {
			chosen, latest = name, s.UpdatedAt
		}
	}
	return chosen
}

// 常规刷新枚举当前日期和所有运行中任务的日期。定期重查历史目录以发现旧会话恢复。
// 如果会话被删除或移走，只清除本次检查过的目录中的失效项。
func (r *Reader) scan(fsys fs.FS, now time.Time, loadFile func(string, stamp) bool) bool {
	failed := false
	seen := make(map[string]bool)
	add := func(name string, entry fs.DirEntry) {
		base := entry.Name()
		if !entry.Type().IsRegular() || len(path.Dir(name)) != len("2006/01/02") ||
			!strings.HasPrefix(base, "rollout-") || !strings.HasSuffix(base, ".jsonl") {
			return
		}
		seen[name] = true
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() || !loadFile(name, stamp{info.Size(), info.ModTime()}) {
			failed = true
			delete(r.files, name)
		}
	}
	var dirs map[string]bool
	if now.Before(r.nextScan) {
		dirs = map[string]bool{now.Format("2006/01/02"): true, now.UTC().Format("2006/01/02"): true}
		for name, s := range r.files {
			if s.Status == running && now.Sub(s.UpdatedAt) < idleTimeout {
				dirs[path.Dir(name)] = true
			}
		}
		for dir := range dirs {
			entries, err := fs.ReadDir(fsys, dir)
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				failed = true
			}
			for _, entry := range entries {
				add(path.Join(dir, entry.Name()), entry)
			}
		}
	} else {
		_ = fs.WalkDir(fsys, ".", func(name string, entry fs.DirEntry, err error) error {
			if err != nil {
				failed = true
				return nil
			}
			if entry.IsDir() {
				if name != "." && !dateDir.MatchString(name) {
					return fs.SkipDir
				}
			} else {
				add(name, entry)
			}
			return nil
		})
		r.nextScan = now.Add(historyScan)
	}
	disappeared := func(name string) bool { return !seen[name] && (dirs == nil || dirs[path.Dir(name)]) }
	for name := range r.files {
		if disappeared(name) {
			delete(r.files, name)
		}
	}
	for name := range r.ignored {
		if disappeared(name) {
			delete(r.ignored, name)
		}
	}
	return failed
}

// 文件身份和长度能识别替换、截断。追加前还校验旧文件的末尾摘要，识别同一文件
// 在两次轮询之间先截断又写得更长的情况，避免将两次会话拼在一起。
func checkpoint(f *os.File, size int64) ([sha256.Size]byte, error) {
	var b [256]byte
	n := min(int64(len(b)), size)
	_, err := f.ReadAt(b[:n], size-n)
	return sha256.Sum256(b[:n]), err
}

type buffers struct {
	reader *bufio.Reader
	tail   []byte
	large  []byte
}

func load(root *os.Root, name string, s *session, now time.Time, b *buffers, hydrate bool) (*session, error) {
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		return nil, err
	}
	if fi.Size() == 0 {
		return nil, io.EOF // 初写的文件不能永久记入忽略列表。
	}
	same := s != nil && os.SameFile(s.info, fi) && fi.Size() >= s.info.Size()
	if same && fi.Size() == s.info.Size() && fi.ModTime().Equal(s.info.ModTime()) {
		return s, nil
	}
	if same {
		mark, err := checkpoint(f, s.info.Size())
		if err != nil {
			return nil, err
		}
		same = mark == s.mark && fi.Size() > s.info.Size()
	}
	if b.reader == nil {
		b.reader = bufio.NewReaderSize(f, maxLine)
	}
	if !same {
		b.reader.Reset(f)
		first, err := b.reader.ReadSlice('\n')
		if err == bufio.ErrBufferFull {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		s = mainSession(first, name)
		if s == nil {
			return nil, nil
		}
	}
	s.info = fi
	if s.mark, err = checkpoint(f, fi.Size()); err != nil {
		return nil, err
	}
	if !same || fi.Size()-s.offset > maxTail {
		if err := s.seekTurn(f, b, now, hydrate); err != nil {
			return nil, err
		}
	}
	if err := s.consume(f, b.reader, fi.Size(), now); err != nil {
		return nil, err
	}
	return s, nil
}

func mainSession(first []byte, name string) *session {
	var header struct {
		Type    string `json:"type"`
		Payload *struct {
			Source json.RawMessage `json:"source"`
			ID     string          `json:"id"`
			CWD    string          `json:"cwd"`
		} `json:"payload"`
	}
	if json.Unmarshal(bytes.TrimPrefix(first, []byte("\xef\xbb\xbf")), &header) != nil ||
		header.Type != "session_meta" || header.Payload == nil ||
		bytes.Contains(header.Payload.Source, []byte(`"subagent"`)) {
		return nil
	}
	s := &session{
		Session:        Session{ID: shortID(header.Payload.ID, name)},
		initialProject: displayProject(header.Payload.CWD),
		offset:         int64(len(first)),
	}
	if header.Payload.ID != "" {
		s.threadHash = sha256.Sum256([]byte(strings.ToLower(header.Payload.ID)))
		if uuid.MatchString(header.Payload.ID) {
			s.fastThreadID = strings.ToLower(header.Payload.ID)
		}
	}
	return s
}

func (s *session) consume(f *os.File, buf *bufio.Reader, size int64, now time.Time) error {
	if size-s.offset > maxTail {
		// 跳过的部分可能已经开始新响应。只有窗口内的新证据才能再次匹配回执。
		s.clearResponse()
		// 多读前一个字节，若恰为换行符可完整处理第一行。
		s.offset, s.skip = size-maxTail-1, true
	}
	buf.Reset(io.NewSectionReader(f, s.offset, size-s.offset))
	for {
		line, err := buf.ReadSlice('\n')
		switch err {
		case io.EOF:
			// Codex 可能只写了半行。不前移游标，下次追加后从该行开头重读。
			return nil
		case bufio.ErrBufferFull:
			// 收尾与可见输出事件可能携带很长的回复。仅允许候选事件补读
			// 至尾窗上限，仍须有完整换行，仅解码白名单元数据。
			if !s.skip && (terminalPrefix(line) || bytes.Contains(line, []byte(`"item_completed"`))) {
				data := make([]byte, min(maxTail, size-s.offset))
				if _, err := f.ReadAt(data, s.offset); err != nil {
					return err
				}
				if n := bytes.IndexByte(data, '\n'); n >= 0 {
					var e event
					if e.decode(data[:n], now) && (e.ends() || isModelOutput(e.Payload.Item.Type)) {
						s.record(e)
					}
				} else if len(data) < maxTail {
					return nil
				}
			}
			s.skip = true
		case nil:
			if !s.skip {
				s.observe(line, now)
			}
			s.skip = false
		default:
			return err
		}
		s.offset += int64(len(line))
	}
}
