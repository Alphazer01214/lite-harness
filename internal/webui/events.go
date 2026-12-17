package webui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// sseSubscriberBuffer holds a live burst from several parallel turns before a
// slow page is retired; fallback pages have no per-call replay to recover gaps.
const sseSubscriberBuffer = 1024

type sseEvent struct {
	ID   uint64
	Name string
	Data json.RawMessage
}

type sseSubscriber struct {
	ch       chan *sseEvent
	overflow chan struct{}
	once     sync.Once
}

func newSSESubscriber() *sseSubscriber {
	return &sseSubscriber{
		ch:       make(chan *sseEvent, sseSubscriberBuffer),
		overflow: make(chan struct{}),
	}
}

func (s *sseSubscriber) markOverflow() {
	s.once.Do(func() { close(s.overflow) })
}

// sseHub fans live events out to EventSource connections. It never drops a
// frame silently: a slow connection is closed instead, and the browser
// reconnects with resync.
type sseHub struct {
	mu     sync.Mutex
	subs   map[*sseSubscriber]struct{}
	closed bool
}

func newSSEHub() *sseHub {
	return &sseHub{subs: make(map[*sseSubscriber]struct{})}
}

func (h *sseHub) add() *sseSubscriber {
	sub := newSSESubscriber()
	h.mu.Lock()
	if h.closed {
		// Shutdown already started: the handler must return at once instead of
		// holding the HTTP server open with a connection nobody consumes.
		sub.markOverflow()
	} else {
		h.subs[sub] = struct{}{}
	}
	h.mu.Unlock()
	return sub
}

// closeAll retires every live stream so serveEvents returns and
// http.Server.Shutdown is not blocked by connections that never go idle.
func (h *sseHub) closeAll() {
	h.mu.Lock()
	h.closed = true
	subs := make([]*sseSubscriber, 0, len(h.subs))
	for sub := range h.subs {
		subs = append(subs, sub)
	}
	h.mu.Unlock()

	for _, sub := range subs {
		sub.markOverflow()
	}
}

func (h *sseHub) remove(sub *sseSubscriber) {
	h.mu.Lock()
	delete(h.subs, sub)
	h.mu.Unlock()
}

func (h *sseHub) broadcast(event *sseEvent) bool {
	h.mu.Lock()
	subs := make([]*sseSubscriber, 0, len(h.subs))
	for sub := range h.subs {
		subs = append(subs, sub)
	}
	h.mu.Unlock()

	delivered := false
	for _, sub := range subs {
		select {
		case sub.ch <- event:
			delivered = true
		default:
			sub.markOverflow()
		}
	}
	return delivered
}

func (s *Server) serveEvents(w http.ResponseWriter, r *http.Request) {
	sub := s.events.add()
	defer s.events.remove(sub)

	controller := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	if err := controller.Flush(); err != nil {
		return
	}

	write := func(format string, args ...any) bool {
		if _, err := fmt.Fprintf(w, format, args...); err != nil {
			return false
		}
		return controller.Flush() == nil
	}
	if !write("retry: 1000\n\n") {
		return
	}
	hello, err := json.Marshal(map[string]any{"version": BrowserVersion, "type": "hello"})
	if err != nil {
		return
	}
	if !write("event: hello\ndata: %s\n\n", hello) {
		return
	}

	heartbeat := time.NewTicker(uiHeartbeatInterval)
	defer heartbeat.Stop()
	for {
		select {
		case event := <-sub.ch:
			if !write("id: %d\nevent: %s\ndata: %s\n\n", event.ID, event.Name, event.Data) {
				return
			}
		case <-heartbeat.C:
			if !write(": ping\n\n") {
				return
			}
		case <-sub.overflow:
			s.log("webui: sse closed: slow consumer")
			return
		case <-r.Context().Done():
			return
		}
	}
}

func (h *sseHub) listening() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs) > 0
}

// broadcastSSE publishes one event with a fresh stream id. Ids share the
// envelope sequence so an EventSource cursor stays monotonic across sources.
func (s *Server) broadcastSSE(name string, payload any) {
	if s.events == nil || !s.events.listening() {
		return
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return
	}
	s.events.broadcast(&sseEvent{ID: s.envelopeSeq.Add(1), Name: name, Data: data})
}

// sseEventFor maps one UI envelope to its EventSource representation. Event
// names and data shapes are the browser-facing contract; keep them in sync
// with the BridgeClient.
func sseEventFor(envelope *uiEnvelope) *sseEvent {
	if envelope == nil || envelope.Seq == 0 {
		return nil
	}
	switch envelope.Type {
	case "ui":
		if envelope.Mount == nil {
			return nil
		}
		data, err := json.Marshal(struct {
			Mount   MountRef        `json:"mount"`
			Command string          `json:"command,omitempty"`
			Payload json.RawMessage `json:"payload,omitempty"`
		}{
			Mount:   *envelope.Mount,
			Command: envelope.Command,
			Payload: compactJSON(envelope.Payload),
		})
		if err != nil {
			return nil
		}
		name := "ui.state"
		if envelope.Kind == "command" {
			name = "ui.command"
		}
		return &sseEvent{ID: envelope.Seq, Name: name, Data: data}
	case "call":
		payload := compactJSON(envelope.Payload)
		if payload == nil {
			return nil
		}
		return &sseEvent{ID: envelope.Seq, Name: "call.phase", Data: payload}
	case "diagnostic":
		if envelope.Diagnostic == nil {
			return nil
		}
		data, err := json.Marshal(envelope.Diagnostic)
		if err != nil {
			return nil
		}
		return &sseEvent{ID: envelope.Seq, Name: "diagnostic", Data: data}
	}
	return nil
}

func compactJSON(raw json.RawMessage) json.RawMessage {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, raw); err != nil {
		return nil
	}
	return buf.Bytes()
}
