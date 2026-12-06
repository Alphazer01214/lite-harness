package webui

import (
	"encoding/json"
	"sync"
)

// wsHub owns live /bridge/ws pages. It only fans out UI envelopes; call
// channels bypass the hub and attach directly to their callRecord, so replay
// and live delivery stay identical to GET /bridge/calls/{call}.
type wsHub struct {
	mu     sync.Mutex
	conns  map[*wsConn]struct{}
	closed bool
}

func newWSHub() *wsHub {
	return &wsHub{conns: make(map[*wsConn]struct{})}
}

func (h *wsHub) add(conn *wsConn) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return false
	}
	h.conns[conn] = struct{}{}
	return true
}

func (h *wsHub) remove(conn *wsConn) {
	h.mu.Lock()
	delete(h.conns, conn)
	h.mu.Unlock()
}

// closeAll retires every live websocket so http.Server.Shutdown does not wait
// for pages that never go idle.
func (h *wsHub) closeAll() {
	h.mu.Lock()
	h.closed = true
	conns := make([]*wsConn, 0, len(h.conns))
	for conn := range h.conns {
		conns = append(conns, conn)
	}
	h.mu.Unlock()

	for _, conn := range conns {
		conn.setCloseReason("server shutdown")
		conn.close()
	}
}

// broadcast publishes one UI event to every subscribed page. Delivery
// succeeds when at least one page queued it, which keeps PublishState's
// "nobody is listening" error honest for WS-only pages.
func (h *wsHub) broadcast(event *sseEvent) bool {
	message, err := json.Marshal(struct {
		Version int             `json:"version"`
		Type    string          `json:"type"`
		Channel string          `json:"channel"`
		Seq     uint64          `json:"seq,omitempty"`
		Name    string          `json:"name"`
		Data    json.RawMessage `json:"data"`
	}{
		Version: BrowserVersion,
		Type:    "event",
		Channel: "ui",
		Seq:     event.ID,
		Name:    event.Name,
		Data:    event.Data,
	})
	if err != nil {
		return false
	}

	h.mu.Lock()
	conns := make([]*wsConn, 0, len(h.conns))
	for conn := range h.conns {
		conns = append(conns, conn)
	}
	h.mu.Unlock()

	delivered := false
	for _, conn := range conns {
		if !conn.isUISubscribed() {
			continue
		}
		if conn.enqueue(message) {
			delivered = true
		}
	}
	return delivered
}
