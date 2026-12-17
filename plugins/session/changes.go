package main

import (
	"encoding/json"
	"sync"
	"time"
)

// Only keep dirty IDs. One publisher snapshots the most recent committed
// state, outside the write path. Slow pages cannot queue unbounded work.
const maxDirtySessions = 256

type changePublisher struct {
	mu       sync.Mutex
	dirty    map[string]struct{}
	overflow bool
	wake     chan struct{}
	done     chan struct{}
}

type sessionChanges struct {
	Sessions []infoResp `json:"sessions,omitempty"`
	Deleted  []string   `json:"deleted,omitempty"`
	Resync   bool       `json:"resync,omitempty"`
}

func newChangePublisher(p *plugin) *changePublisher {
	c := &changePublisher{wake: make(chan struct{}, 1), done: make(chan struct{})}
	go c.run(p)
	return c
}

func (c *changePublisher) close() { close(c.done) }

func (c *changePublisher) mark(id string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.dirty == nil {
		c.dirty = make(map[string]struct{})
	}
	if _, ok := c.dirty[id]; !ok && len(c.dirty) >= maxDirtySessions {
		c.overflow = true
	} else {
		c.dirty[id] = struct{}{}
	}
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

func (c *changePublisher) drain(p *plugin) sessionChanges {
	c.mu.Lock()
	ids, overflow := c.dirty, c.overflow
	c.dirty, c.overflow = nil, false
	c.mu.Unlock()
	if overflow {
		return sessionChanges{Resync: true}
	}
	var batch sessionChanges
	for id := range ids {
		p.mu.Lock()
		st := p.reg[id]
		p.mu.Unlock()
		if st == nil {
			batch.Deleted = append(batch.Deleted, id)
		} else {
			batch.Sessions = append(batch.Sessions, st.snapshot())
		}
	}
	return batch
}

func (c *changePublisher) run(p *plugin) {
	missed := false
	for {
		select {
		case <-c.done:
			return
		case <-c.wake:
		}
		select {
		case <-c.done:
			return
		case <-time.After(100 * time.Millisecond):
		}
		batch := c.drain(p)
		if !batch.Resync && len(batch.Sessions)+len(batch.Deleted) == 0 {
			continue
		}
		if missed {
			batch = sessionChanges{Resync: true}
		}
		payload, err := json.Marshal(batch)
		if err != nil || len(payload) > 1<<20 {
			payload = []byte(`{"resync":true}`)
		}
		missed = p.sdk.WebUI().SetState("chat", payload) != nil
	}
}
