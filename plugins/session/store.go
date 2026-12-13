package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

// truncate 边界校验失败哨兵；handler 层映射为 bad_arguments。
var (
	errBoundaryNotFound       = errors.New("boundary fact not found")
	errBoundaryNotUserMessage = errors.New("boundary fact is not a user message")
)

// store 活跃的 session（即已加载到内存的会话日志）。
// 文件是 append-only JSONL：首行 meta，其余为 fact；meta 修订行也允许追加。
type store struct {
	id   string
	path string

	mu         sync.Mutex
	f          *os.File
	meta       Meta
	index      []factOffset
	factCnt    int
	messageCnt int
	nextSeq    int
	lastTS     int64
	usage      usageIndex
}

// createStore 新建日志并写入首行 meta。文件已存在时返回 os.IsExist 可识别的错误。
func createStore(path, id string, meta Meta) (*store, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	line, err := json.Marshal(metaRecord{Kind: RecordKindMeta, Meta: meta})
	if err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return nil, err
	}
	if _, err := f.WriteString(string(line) + "\n"); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return nil, err
	}
	return &store{id: id, path: path, f: f, meta: meta, nextSeq: 1}, nil
}

// openStore 以 O_APPEND 打开已有日志并恢复计数。
// O_APPEND 必须保留：否则重启后的首次写入会从文件头覆盖旧 Fact。
func openStore(path, id string) (*store, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	st := &store{id: id, path: path, f: f, nextSeq: 1}
	if err := st.recover(); err != nil {
		_ = f.Close()
		return nil, err
	}
	return st, nil
}

// recover 解析首行 meta 与后续记录，重建 nextSeq、factCnt、lastTS。
// 坏行跳过并写 stderr，不让一个损坏行拖垮整个会话。
func (s *store) recover() error {
	data, err := os.ReadFile(s.path)
	if err != nil {
		return err
	}
	first := true
	var offset int64
	for i, line := range strings.Split(string(data), "\n") {
		start, size := offset, len(line)
		offset += int64(size) + 1
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if first {
			meta, err := decodeMeta(line)
			if err != nil {
				return fmt.Errorf("session %s meta line %d: %w", s.id, i+1, err)
			}
			s.meta = meta
			if s.meta.SessionId == "" {
				s.meta.SessionId = s.id
			}
			first = false
			continue
		}
		isMeta, err := isMetaLine(line)
		if err != nil {
			fmt.Fprintf(os.Stderr, "session: skip corrupt line %s:%d: %v\n", s.id, i+1, err)
			continue
		}
		if isMeta {
			meta, err := decodeMeta(line)
			if err != nil {
				fmt.Fprintf(os.Stderr, "session: skip corrupt line %s:%d: %v\n", s.id, i+1, err)
				continue
			}
			s.meta = meta
			if s.meta.SessionId == "" {
				s.meta.SessionId = s.id
			}
			continue
		}
		fact, err := decodeFact(line)
		if err != nil {
			fmt.Fprintf(os.Stderr, "session: skip corrupt line %s:%d: %v\n", s.id, i+1, err)
			continue
		}
		s.index = append(s.index, indexFact(fact, start, size))
		s.usage.add(fact)
		s.factCnt++
		if isMessageFact(fact) {
			s.messageCnt++
		}
		if fact.Seq >= s.nextSeq {
			s.nextSeq = fact.Seq + 1
		}
		if fact.Timestamp > s.lastTS {
			s.lastTS = fact.Timestamp
		}
	}
	if first {
		return fmt.Errorf("session %s has no meta record", s.id)
	}
	// 完整但未换行的记录和损坏的末行都要隔开，避免吞掉下一次追加。
	if data[len(data)-1] != '\n' {
		if _, err := s.f.WriteString("\n"); err != nil {
			return fmt.Errorf("session %s repair trailing newline: %w", s.id, err)
		}
	}
	return nil
}

func decodeMeta(line string) (Meta, error) {
	var rec metaRecord
	if err := json.Unmarshal([]byte(line), &rec); err != nil {
		return Meta{}, err
	}
	return rec.Meta, nil
}

func decodeFact(line string) (Fact, error) {
	var rec factRecord
	if err := json.Unmarshal([]byte(line), &rec); err != nil {
		return Fact{}, err
	}
	return rec.Fact, nil
}

// isMessageFact matches the rows session.messages projects into chat messages.
func isMessageFact(fact Fact) bool {
	return fact.Type == TypeMessage && fact.Role != ""
}

// isMetaLine 按 kind 判断记录类型；缺少 kind 时用 seq 是否存在兜底。
func isMetaLine(line string) (bool, error) {
	var head struct {
		Kind string `json:"kind"`
		Seq  *int   `json:"seq"`
	}
	if err := json.Unmarshal([]byte(line), &head); err != nil {
		return false, err
	}
	return head.Kind == RecordKindMeta || (head.Kind == "" && head.Seq == nil), nil
}

// appendBatch 追加一批事实。整批序列化后一次写入；写入失败不推进序号。
func (s *store) appendBatch(ins []factIn) ([]int, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.f == nil {
		return nil, s.nextSeq, fmt.Errorf("session is closed")
	}

	batchTS := time.Now().UnixMilli()
	first := s.nextSeq
	lastTS := s.lastTS
	addedMessages := 0
	usage := s.usage
	seqs := make([]int, 0, len(ins))
	var b strings.Builder
	entries := make([]factOffset, 0, len(ins))
	for i, in := range ins {
		ts := in.Timestamp
		if ts <= 0 {
			ts = batchTS
		}
		f := Fact{
			Seq:         first + i,
			Type:        in.Type,
			Role:        in.Role,
			TextContent: in.TextContent,
			Reasoning:   in.Reasoning,
			Files:       in.Files,
			ToolCalls:   in.ToolCalls,
			ToolCallID:  in.ToolCallID,
			Meta:        in.Meta,
			Timestamp:   ts,
		}
		line, err := json.Marshal(factRecord{Kind: RecordKindFact, Fact: f})
		if err != nil {
			return nil, s.nextSeq, err
		}
		entries = append(entries, indexFact(f, int64(b.Len()), len(line)))
		b.Write(line)
		b.WriteByte('\n')
		seqs = append(seqs, f.Seq)
		usage.add(f)
		if isMessageFact(f) {
			addedMessages++
		}
		if ts > lastTS {
			lastTS = ts
		}
	}

	end, err := s.f.Seek(0, io.SeekEnd)
	if err != nil {
		return nil, s.nextSeq, err
	}
	if _, err := s.f.WriteString(b.String()); err != nil {
		// 回滚半截写入，避免下一条记录与残行粘成一行。
		_ = s.f.Truncate(end)
		return nil, s.nextSeq, err
	}

	for _, entry := range entries {
		entry.start += end
		s.index = append(s.index, entry)
	}
	s.nextSeq = first + len(seqs)
	s.factCnt += len(seqs)
	s.messageCnt += addedMessages
	s.lastTS = lastTS
	s.usage = usage
	return seqs, s.nextSeq, nil
}

// reviseMeta 在同一把锁内修改 meta 并追加一条修订行；恢复时 recover 应用最后一条修订。
func (s *store) reviseMeta(mutate func(Meta) Meta) (Meta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.f == nil {
		return Meta{}, fmt.Errorf("session is closed")
	}
	meta := mutate(s.meta)
	line, err := json.Marshal(metaRecord{Kind: RecordKindMeta, Meta: meta})
	if err != nil {
		return Meta{}, err
	}

	end, err := s.f.Seek(0, io.SeekEnd)
	if err != nil {
		return Meta{}, err
	}
	if _, err := s.f.WriteString(string(line) + "\n"); err != nil {
		_ = s.f.Truncate(end)
		return Meta{}, err
	}
	s.meta = meta
	return meta, nil
}

// updateMeta 追加一条 meta 修订行并更新内存快照。传入 nil 表示不改对应字段。
func (s *store) updateMeta(title *string, pinned *bool, model *string) (Meta, error) {
	return s.reviseMeta(func(m Meta) Meta {
		if title != nil {
			m.Title = *title
		}
		if pinned != nil {
			m.Pinned = *pinned
		}
		if model != nil {
			m.Model = strings.TrimSpace(*model)
		}
		return m
	})
}

// addChild 把子会话 id 登记进 meta 的分支列表（幂等）。
func (s *store) addChild(childID string) (Meta, error) {
	return s.reviseMeta(func(m Meta) Meta {
		for _, existing := range m.ChildrenSessionIds {
			if existing == childID {
				return m
			}
		}
		m.ChildrenSessionIds = append(m.ChildrenSessionIds, childID)
		return m
	})
}

// truncateAfter 保留 seq ≤ boundary 的 facts 并原地重写 JSONL。
// 边界必须已存在且为 user message：工具调用与结果成对落在同一轮内，从 user
// 消息回退不会拆散它们。原先复用同一个 fd（Truncate(0) 后 O_APPEND 从头写），
// 避免换文件名导致其他进程持有的句柄失效。现在先写临时文件，替换后重开句柄。
func (s *store) truncateAfter(boundary int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.f == nil {
		return fmt.Errorf("session is closed")
	}

	data, err := os.ReadFile(s.path)
	if err != nil {
		return err
	}
	meta := s.meta
	var kept []string
	var usage usageIndex
	var entries []factOffset
	factCnt, messageCnt, nextSeq, lastTS := 0, 0, 1, int64(0)
	boundaryOK := false
	first := true
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if first {
			// 首行原始 meta；其后可能还有修订行，逐条应用得到最新 meta。
			if decoded, err := decodeMeta(line); err == nil {
				meta = decoded
			}
			first = false
			continue
		}
		isMeta, err := isMetaLine(line)
		if err != nil {
			// 坏行与 recover 一致：跳过，不进入重写结果。
			fmt.Fprintf(os.Stderr, "session: truncate skips corrupt line %s: %v\n", s.id, err)
			continue
		}
		if isMeta {
			if decoded, err := decodeMeta(line); err == nil {
				meta = decoded
			}
			continue
		}
		fact, err := decodeFact(line)
		if err != nil {
			continue
		}
		if fact.Seq == boundary {
			if fact.Type != TypeMessage || fact.Role != pluginsdk.RoleUser {
				return errBoundaryNotUserMessage
			}
			boundaryOK = true
		}
		if fact.Seq > boundary {
			continue
		}
		kept = append(kept, line)
		usage.add(fact)
		entries = append(entries, indexFact(fact, 0, len(line)))
		factCnt++
		if isMessageFact(fact) {
			messageCnt++
		}
		if fact.Seq >= nextSeq {
			nextSeq = fact.Seq + 1
		}
		if fact.Timestamp > lastTS {
			lastTS = fact.Timestamp
		}
	}
	if first {
		return fmt.Errorf("session %s has no meta record", s.id)
	}
	if !boundaryOK {
		return errBoundaryNotFound
	}

	metaLine, err := json.Marshal(metaRecord{Kind: RecordKindMeta, Meta: meta})
	if err != nil {
		return err
	}
	var b strings.Builder
	b.Write(metaLine)
	b.WriteByte('\n')
	for i, line := range kept {
		entries[i].start = int64(b.Len())
		b.WriteString(line)
		b.WriteByte('\n')
	}
	// O_APPEND 句柄在 Windows 上没有 FILE_WRITE_DATA 权限，不能用 f.Truncate；
	// 用独立句柄清零后再追加会留下空文件窗口，改为同目录替换。
	if err := s.replaceLog(b.String()); err != nil {
		return err
	}
	s.meta = meta
	s.index = entries
	s.factCnt = factCnt
	s.messageCnt = messageCnt
	s.nextSeq = nextSeq
	s.lastTS = lastTS
	s.usage = usage
	return nil
}

// replaceLog 只在持有 s.mu 时调用。写入或同步失败时，原日志保持可用。
func (s *store) replaceLog(data string) error {
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".rollback-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.WriteString(data); err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err != nil || closeErr != nil {
		return errors.Join(err, closeErr)
	}

	// Windows 替换前必须关闭原句柄。替换失败时重新打开原文件。
	err = s.f.Close()
	if err == nil {
		err = os.Rename(tmp.Name(), s.path)
	}
	var openErr error
	s.f, openErr = os.OpenFile(s.path, os.O_RDWR|os.O_APPEND, 0)
	return errors.Join(err, openErr)
}

// readFacts 读取全部 fact（不含 meta 行），并在同一把锁内返回当前 nextSeq。
func (s *store) readFacts() ([]Fact, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := os.ReadFile(s.path)
	if err != nil {
		return nil, s.nextSeq, err
	}
	facts := make([]Fact, 0, s.factCnt)
	for i, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		isMeta, err := isMetaLine(line)
		if err != nil {
			fmt.Fprintf(os.Stderr, "session: skip corrupt line %s:%d: %v\n", s.id, i+1, err)
			continue
		}
		if isMeta {
			continue
		}
		fact, err := decodeFact(line)
		if err != nil {
			fmt.Fprintf(os.Stderr, "session: skip corrupt line %s:%d: %v\n", s.id, i+1, err)
			continue
		}
		facts = append(facts, fact)
	}
	return facts, s.nextSeq, nil
}

// snapshot 返回当前 meta 与计数快照。
func (s *store) snapshot() infoResp {
	s.mu.Lock()
	defer s.mu.Unlock()
	return infoResp{
		sessionSummary: sessionSummary{Meta: s.meta, FactCnt: s.factCnt, MessageCnt: s.messageCnt,
			NextSeq: s.nextSeq, LastTs: s.lastTS, SessionUsage: s.usage.summary()},
		LatestUsage: s.usage.latest,
	}
}

func (s *store) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.f != nil {
		_ = s.f.Close()
		s.f = nil
	}
}
