package webui

import (
	"encoding/json"
	"sync"
	"time"

	"github.com/Alphazer01214/lite-harness/protocol"
)

const (
	// A finished call stays attachable for a while so a reload can collect its
	// result without racing the browser response.
	defaultCallTTL         = 10 * time.Minute
	defaultCompletedBudget = 64 << 20
	maxCompletedCalls      = 1024
	// Buffers are bounded per call: long turns keep only the newest events and
	// report truncation to late attachers.
	defaultCallMaxEvents = 8192
	defaultCallMaxBytes  = 1 << 20
	// One attached page is a slow consumer only for itself; the call keeps
	// running and the page can reattach from its last seq. The buffer must cover
	// live traffic while a websocket subscription replays a long call.
	defaultCallSubscriberBuffer = 1024
)

type callEvent struct {
	Seq    uint64
	Status string
	Frame  *protocol.Frame
	Final  bool
}

type callSubscriber struct {
	resultOnly bool
	ch         chan callEvent
}

// callRecord is the host-side memory of one browser-initiated call. It is
// independent from the HTTP response so a reload can reattach.
type callRecord struct {
	id         string
	capability string
	method     string
	request    json.RawMessage
	startedAt  time.Time
	maxEvents  int
	maxBytes   int
	// retain keeps a job call attachable even when it finished without events:
	// a websocket subscriber may arrive after the job completed and still needs
	// its result. Unary calls keep the original "drop eventless" behavior.
	retain bool

	mu     sync.Mutex
	closed bool   // hub shutdown: no new attach, live subscribers retired
	status string // running | finished | failed
	// sessionID is learned from the first loop.started event and kept outside
	// the replay buffer: recovery must not depend on events that may be trimmed.
	sessionID  string
	events     []callEvent
	bytes      int
	hasEvents  bool
	nextSeq    uint64
	firstSeq   uint64
	truncated  bool
	final      *protocol.Frame
	finishedAt time.Time
	subs       map[*callSubscriber]struct{}
	onStart    func(*callRecord)
}

type callSummary struct {
	CallID     string          `json:"call_id"`
	Capability string          `json:"capability"`
	Method     string          `json:"method"`
	Request    json.RawMessage `json:"request,omitempty"`
	SessionID  string          `json:"session_id,omitempty"`
	Status     string          `json:"status"`
	StartedAt  int64           `json:"started_at"`
	FinishedAt int64           `json:"finished_at,omitempty"`
	EventCount int             `json:"event_count"`
	FirstSeq   uint64          `json:"first_seq"`
	NextSeq    uint64          `json:"next_seq"`
	Truncated  bool            `json:"truncated"`
}

type callAttachSnapshot struct {
	Capability string
	Method     string
	Request    json.RawMessage
	SessionID  string
	Status     string
	StartedAt  time.Time
	FinishedAt time.Time
	FirstSeq   uint64
	NextSeq    uint64
	Truncated  bool
	Final      *protocol.Frame
	Replay     []callEvent
}

// callHub owns every browser call known to this Host process. Calls without
// events are removed as soon as they finish: unary capability calls have
// nothing worth attaching to.
type callHub struct {
	completed       []*callRecord
	completedBytes  int
	completedBudget int
	mu              sync.Mutex
	calls           map[string]*callRecord
	ttl             time.Duration
	maxEvents       int
	maxBytes        int
	onFinish        func(*callRecord)
}

func newCallHub(onFinish func(*callRecord)) *callHub {
	return &callHub{
		calls:           make(map[string]*callRecord),
		ttl:             defaultCallTTL,
		completedBudget: defaultCompletedBudget,
		maxEvents:       defaultCallMaxEvents,
		maxBytes:        defaultCallMaxBytes,
		onFinish:        onFinish,
	}
}

func (h *callHub) begin(
	id, capability, method string,
	request json.RawMessage,
	onStart func(*callRecord),
) *callRecord {
	h.mu.Lock()
	h.cleanupLocked(time.Now())
	rec := &callRecord{
		id:         id,
		capability: capability,
		method:     method,
		request:    append(json.RawMessage(nil), request...),
		startedAt:  time.Now(),
		maxEvents:  h.maxEvents,
		maxBytes:   h.maxBytes,
		status:     "running",
		subs:       make(map[*callSubscriber]struct{}),
		onStart:    onStart,
	}
	h.calls[id] = rec
	h.mu.Unlock()
	return rec
}

func (h *callHub) lookup(id string) (*callRecord, bool) {
	h.mu.Lock()
	rec, ok := h.calls[id]
	h.mu.Unlock()
	return rec, ok
}

// closeAll retires live attach streams at shutdown. Without it a served
// GET /bridge/calls/{call} response would keep the HTTP server waiting for a
// connection that only ends when the call finishes.
func (h *callHub) closeAll() {
	h.mu.Lock()
	recs := make([]*callRecord, 0, len(h.calls))
	for _, rec := range h.calls {
		recs = append(recs, rec)
	}
	h.mu.Unlock()

	for _, rec := range recs {
		rec.closeSubscribers()
	}
}

func (h *callHub) list() []callSummary {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.cleanupLocked(time.Now())
	out := make([]callSummary, 0, len(h.calls))
	for _, rec := range h.calls {
		out = append(out, rec.summary())
	}
	return out
}

func (h *callHub) finish(rec *callRecord, frame *protocol.Frame, failed bool) {
	broadcast, tracked := rec.finish(frame, failed)
	if !tracked && !rec.retain {
		h.mu.Lock()
		delete(h.calls, rec.id)
		h.mu.Unlock()
		return
	}
	// Finalized records are immutable. Keep an eviction queue so the normal
	// request path never needs to lock and scan every active call.
	h.mu.Lock()
	if h.calls[rec.id] == rec {
		h.completed = append(h.completed, rec)
		h.completedBytes += rec.retainedBytes()
		h.cleanupLocked(time.Now())
	}
	h.mu.Unlock()
	if broadcast && h.onFinish != nil {
		h.onFinish(rec)
	}
}

func (h *callHub) cleanupLocked(now time.Time) {
	for len(h.completed) > 0 {
		rec := h.completed[0]
		if len(h.completed) <= maxCompletedCalls && h.completedBytes <= h.completedBudget && !rec.expired(now, h.ttl) {
			break
		}
		h.completedBytes -= rec.retainedBytes()
		h.completed[0] = nil
		h.completed = h.completed[1:]
		if h.calls[rec.id] == rec {
			delete(h.calls, rec.id)
		}
	}
}

func (r *callRecord) retainedBytes() int {
	return r.bytes + len(r.request) + frameBytes(r.final)
}

func (r *callRecord) summary() callSummary {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.summaryLocked()
}

func (r *callRecord) summaryLocked() callSummary {
	out := callSummary{
		CallID:     r.id,
		Capability: r.capability,
		Method:     r.method,
		Request:    append(json.RawMessage(nil), r.request...),
		SessionID:  r.sessionID,
		Status:     r.status,
		StartedAt:  r.startedAt.UnixMilli(),
		EventCount: len(r.events),
		FirstSeq:   r.firstSeq,
		NextSeq:    r.nextSeq,
		Truncated:  r.truncated,
	}
	if !r.finishedAt.IsZero() {
		out.FinishedAt = r.finishedAt.UnixMilli()
	}
	return out
}

func (r *callRecord) expired(now time.Time, ttl time.Duration) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.status != "running" && !r.finishedAt.IsZero() && now.Sub(r.finishedAt) > ttl
}

// appendFrame stores one browser-shaped event and returns its per-call seq.
// The first event also announces the call on the UI bus so sidebars can show
// a running marker. A zero seq means the call is no longer accepting events.
func (r *callRecord) appendFrame(frame *protocol.Frame) uint64 {
	r.mu.Lock()
	if r.status != "running" {
		r.mu.Unlock()
		return 0
	}
	r.nextSeq++
	event := callEvent{Seq: r.nextSeq, Frame: cloneFrame(frame)}
	// Capture the session announced by loop.started outside the bounded event
	// buffer; a trimmed replay must still know which session the call belongs to.
	if r.sessionID == "" && frame != nil && frame.Type == protocol.FrameEvent && frame.Method == "started" {
		var started struct {
			SessionID string `json:"session_id"`
		}
		if json.Unmarshal(frame.Payload, &started) == nil && started.SessionID != "" {
			r.sessionID = started.SessionID
		}
	}
	r.events = append(r.events, event)
	r.bytes += frameBytes(frame)
	if r.firstSeq == 0 {
		r.firstSeq = event.Seq
	}
	first := !r.hasEvents
	r.hasEvents = true
	r.trimLocked()
	r.fanoutLocked(event)
	onStart := r.onStart
	if first {
		r.onStart = nil
	}
	r.mu.Unlock()

	if first && onStart != nil {
		onStart(r)
	}
	return event.Seq
}

func (r *callRecord) trimLocked() {
	for len(r.events) > 0 && (len(r.events) > r.maxEvents || r.bytes > r.maxBytes) {
		r.bytes -= frameBytes(r.events[0].Frame)
		r.events[0] = callEvent{}
		r.events = r.events[1:]
		r.truncated = true
	}
	if len(r.events) > 0 {
		r.firstSeq = r.events[0].Seq
	}
}

// finish closes the call and returns whether the call had events (which keeps
// it attachable) and whether the UI bus should announce the terminal state.
func (r *callRecord) finish(frame *protocol.Frame, failed bool) (broadcast, tracked bool) {
	r.mu.Lock()
	if r.status != "running" {
		r.mu.Unlock()
		return false, true
	}
	if failed {
		r.status = "failed"
	} else {
		r.status = "finished"
	}
	r.final = cloneFrame(frame)
	r.finishedAt = time.Now()
	broadcast = r.hasEvents
	tracked = r.hasEvents
	r.fanoutLocked(callEvent{Final: true, Status: r.status, Frame: cloneFrame(frame)})
	r.mu.Unlock()
	return broadcast, tracked
}

func (r *callRecord) fanoutLocked(event callEvent) {
	for sub := range r.subs {
		if sub.resultOnly && !event.Final {
			continue
		}
		select {
		case sub.ch <- event:
		default:
			delete(r.subs, sub)
			close(sub.ch)
		}
	}
	// A final event retires every subscriber; the handler will read it and the
	// closed channel stops the loop.
	if event.Final {
		for sub := range r.subs {
			delete(r.subs, sub)
			close(sub.ch)
		}
	}
}

// attach returns the current snapshot, buffered events after the requested
// seq, and a live channel while the call is running. after=0 replays every
// retained event.
func (r *callRecord) attach(after uint64) (callAttachSnapshot, <-chan callEvent, func()) {
	return r.attachMode(after, false)
}

func (r *callRecord) attachMode(after uint64, resultOnly bool) (callAttachSnapshot, <-chan callEvent, func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	snap := callAttachSnapshot{
		Capability: r.capability,
		Method:     r.method,
		SessionID:  r.sessionID,
		Status:     r.status,
		StartedAt:  r.startedAt,
		FinishedAt: r.finishedAt,
		FirstSeq:   r.firstSeq,
		NextSeq:    r.nextSeq,
		Truncated:  r.truncated,
		Final:      cloneFrame(r.final),
	}
	capacity := 1
	if !resultOnly {
		capacity = defaultCallSubscriberBuffer
		snap.Request = append(json.RawMessage(nil), r.request...)
		for _, event := range r.events {
			if after == 0 || event.Seq > after {
				snap.Replay = append(snap.Replay, event)
			}
		}
	}
	if r.status != "running" || r.closed {
		return snap, nil, func() {}
	}
	sub := &callSubscriber{resultOnly: resultOnly, ch: make(chan callEvent, capacity)}
	r.subs[sub] = struct{}{}
	cancel := func() {
		r.mu.Lock()
		if _, ok := r.subs[sub]; ok {
			delete(r.subs, sub)
			close(sub.ch)
		}
		r.mu.Unlock()
	}
	return snap, sub.ch, cancel
}

// closeSubscribers terminates every live attach stream and refuses new ones.
func (r *callRecord) closeSubscribers() {
	r.mu.Lock()
	r.closed = true
	for sub := range r.subs {
		delete(r.subs, sub)
		close(sub.ch)
	}
	r.mu.Unlock()
}

func cloneFrame(frame *protocol.Frame) *protocol.Frame {
	if frame == nil {
		return nil
	}
	out := *frame
	out.Payload = append(json.RawMessage(nil), frame.Payload...)
	return &out
}

func frameBytes(frame *protocol.Frame) int {
	if frame == nil {
		return 0
	}
	return len(frame.Payload) + len(frame.ErrorMsg) + 128
}
