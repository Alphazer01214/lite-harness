package main

import (
	"context"
	"encoding/json"
	"slices"
	"sort"
)

// JSONL 是唯一持久化数据。偏移索引在恢复、追加与回退时同步更新。
type factOffset struct {
	start     int64
	size, seq int
	kind      string
	message   bool
}

func indexFact(f Fact, start int64, size int) factOffset {
	return factOffset{start: start, size: size, seq: f.Seq, kind: f.Type, message: isMessageFact(f)}
}

// 按原始 JSON 字节预算分页，给响应封装留出空间。单条大记录仍单独返回。
const pageBytes = 8 << 20

func (s *store) page(ctx context.Context, req factsReq, messages bool) (*factsResp, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureOpen(); err != nil {
		return nil, err
	}
	out := &factsResp{HistoryID: s.historyID, Facts: []Fact{}, NextSeq: s.nextSeq, Total: s.factCnt}
	if messages {
		out.Total = s.messageCnt
	}
	rows := s.index
	if req.AfterSeq > 0 {
		rows = rows[sort.Search(len(rows), func(i int) bool { return rows[i].seq > req.AfterSeq }):]
	}
	if req.BeforeSeq > 0 {
		rows = rows[:sort.Search(len(rows), func(i int) bool { return rows[i].seq >= req.BeforeSeq })]
	}
	// 游标之后按时间正序取最早一页，供前端增量追加。
	// 默认页和 before_seq 页取最新一批。
	backward := req.AfterSeq <= 0 && req.Limit > 0
	var buf []byte
	used := 0
	for i := range rows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		j := i
		if backward {
			j = len(rows) - 1 - i
		}
		row := rows[j]
		if (messages && !row.message) || (len(req.Types) > 0 && !slices.Contains(req.Types, row.kind)) {
			continue
		}
		if req.Limit > 0 && (len(out.Facts) >= req.Limit || (used > 0 && used+row.size > pageBytes)) {
			out.HasMore = true
			break
		}
		if cap(buf) < row.size {
			buf = make([]byte, row.size)
		}
		buf = buf[:row.size]
		if _, err := s.f.ReadAt(buf, row.start); err != nil {
			return nil, err
		}
		var record factRecord
		if err := json.Unmarshal(buf, &record); err != nil {
			return nil, err
		}
		out.Facts = append(out.Facts, record.Fact)
		used += row.size
	}
	// 无前向游标时取最新的一页：记录面板只关心最近的事实。
	if backward {
		slices.Reverse(out.Facts)
	}
	return out, nil
}
