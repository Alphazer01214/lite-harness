package main

import (
	"errors"
	"sync"
)

// Entries are immutable projections. Do not keep binary attachments or charge
// reads on different sessions to a shared lock.
const (
	historyBudget   = 32 << 20
	historySessions = 64
)

type historyEntry struct {
	id    string
	next  int
	facts []sessionFact
	bytes int
	used  uint64
}

type historyCache struct {
	mu      sync.Mutex
	entries map[string]historyEntry
	bytes   int
	clock   uint64
}

func (c *historyCache) save(key string, entry historyEntry) {
	for _, f := range entry.facts {
		if len(f.Files) != 0 {
			entry.bytes = historyBudget + 1
			break
		}
		entry.bytes += 256 + len(f.Type) + len(f.TextContent) + len(f.Role) + len(f.Meta) + len(f.Reasoning) + len(f.ToolCallID)
		for _, call := range f.ToolCalls {
			entry.bytes += 128 + len(call.ID) + len(call.Type) + len(call.FunctionCall.Name) + len(call.FunctionCall.Arguments)
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[string]historyEntry)
	}
	c.bytes -= c.entries[key].bytes
	delete(c.entries, key)
	if entry.bytes > historyBudget || entry.id == "" || entry.next <= 1 {
		return
	}
	for len(c.entries) >= historySessions || c.bytes+entry.bytes > historyBudget {
		var oldest string
		for k, e := range c.entries {
			if oldest == "" || e.used < c.entries[oldest].used {
				oldest = k
			}
		}
		c.bytes -= c.entries[oldest].bytes
		delete(c.entries, oldest)
	}
	c.clock++
	entry.used = c.clock
	c.entries[key] = entry
	c.bytes += entry.bytes
}

var errHistoryChanged = errors.New("session history replaced during pagination")

func (c *historyCache) load(key string, read func(factsReq) (factsResp, error)) ([]sessionFact, error) {
	c.mu.Lock()
	prev, ok := c.entries[key]
	c.mu.Unlock()
	if ok {
		req := historyRequest(key)
		req.AfterSeq = prev.next - 1
		page, err := read(req)
		if err != nil {
			return nil, err
		}
		if page.HistoryID == prev.id && page.NextSeq >= prev.next && !page.HasMore {
			merged, valid := extendHistory(prev, page)
			if valid {
				c.save(key, historyEntry{id: prev.id, next: page.NextSeq, facts: merged})
				return merged[:len(merged):len(merged)], nil
			}
		}
	}
	// A changed history ID (rollback/restart), a large gap or compaction
	// requires the original backwards projection. Capture the first page's
	// high-water mark only: concurrent appends belong to the next refresh.
	var entry historyEntry
	rows, err := loadContextFacts(key, func(req factsReq) (factsResp, error) {
		page, err := read(req)
		if err != nil {
			return page, err
		}
		if req.BeforeSeq == 0 {
			entry.id, entry.next = page.HistoryID, page.NextSeq
		} else if entry.id != page.HistoryID {
			return page, errHistoryChanged
		}
		return page, nil
	})
	if err != nil {
		return nil, err
	}
	entry.facts = rows
	c.save(key, entry)
	return rows[:len(rows):len(rows)], nil
}

func extendHistory(prev historyEntry, page factsResp) ([]sessionFact, bool) {
	if len(page.Facts) == 0 {
		return prev.facts, true
	}
	latest := make(map[string]int)
	last := prev.next - 1
	for _, f := range page.Facts {
		if f.Seq <= last || f.Seq >= page.NextSeq || f.Type == factTypeContextCompaction || len(f.Files) > 0 {
			return nil, false
		}
		last = f.Seq
		if f.Type != factTypeMessage {
			latest[f.Type] = f.Seq
		}
	}
	out := make([]sessionFact, 0, len(prev.facts)+len(page.Facts))
	for _, rows := range [][]sessionFact{prev.facts, page.Facts} {
		for _, f := range rows {
			if seq := latest[f.Type]; seq == 0 || seq == f.Seq {
				out = append(out, f)
			}
		}
	}
	return out, true
}
