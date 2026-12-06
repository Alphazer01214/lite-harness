package webui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

const (
	// One page that cannot keep up is disconnected instead of silently losing
	// frames: it reconnects, resyncs UI state and re-subscribes calls from the
	// last seq it saw. The buffer must hold a live burst from several parallel
	// turns; replay frames use the blocking path below instead of this bound.
	wsSendBufferFrames = 1024
	wsSendBufferBytes  = 8 << 20
	// The browser only sends small control messages. Anything larger is a bug
	// or an abuse of the transport.
	wsReadLimit = 64 << 10
	// The Host sends protocol-level pings every uiHeartbeatInterval and the
	// browser answers automatically, so a connection that stays silent this
	// long is dead.
	wsReadTimeout  = 60 * time.Second
	wsWriteTimeout = 10 * time.Second

	callChannelPrefix = "call:"
)

// wsUpgrader keeps the same origin policy as every mutating HTTP endpoint:
// same host or no browser Origin, nothing else.
var wsUpgrader = websocket.Upgrader{
	CheckOrigin: sameOrigin,
}

// wsClientMessage is the only shape a page may send. Capability Calls never
// travel over this channel: unconsumed events belong to the call channel and
// unary work keeps using POST /bridge/call.
type wsClientMessage struct {
	Type    string `json:"type"`
	Channel string `json:"channel,omitempty"`
	After   uint64 `json:"after,omitempty"`
}

// Call channel frames reuse the HTTP attach shapes so both transports stay
// one contract. Channel is additive and stripped by the browser client.
type wsCallReplay struct {
	callAttachMeta
	Channel string `json:"channel"`
}

type wsCallEvent struct {
	callAttachEvent
	Channel string `json:"channel"`
}

type wsCallReplayEnd struct {
	Version   int    `json:"version"`
	Type      string `json:"type"`
	Channel   string `json:"channel"`
	CallID    string `json:"call_id"`
	Truncated bool   `json:"truncated"`
}

type wsCallResult struct {
	callAttachResult
	Channel string `json:"channel"`
}

type wsCallError struct {
	Version int    `json:"version"`
	Type    string `json:"type"`
	Channel string `json:"channel"`
	CallID  string `json:"call_id,omitempty"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type wsCallSub struct {
	id     string
	cancel func()
}

// wsConn is one browser page. A single writer goroutine drains send, so the
// record fanout and UI broadcast never block on a slow socket.
type wsConn struct {
	server *Server
	ws     *websocket.Conn

	send      chan []byte
	done      chan struct{}
	closeOnce sync.Once
	queued    atomic.Int64
	// replaying marks the reader's blocking replay phase. While it is set, live
	// UI envelopes are dropped instead of disconnecting a page that is merely
	// catching up through a long replay.
	replaying atomic.Int32

	mu    sync.Mutex
	ui    bool
	calls map[string]*wsCallSub
	// reason explains why this connection was retired. Logged once by serveWS
	// so reconnect storms can be diagnosed from the server log.
	reason string
}

func newWSConn(server *Server, conn *websocket.Conn) *wsConn {
	return &wsConn{
		server: server,
		ws:     conn,
		send:   make(chan []byte, wsSendBufferFrames),
		done:   make(chan struct{}),
		calls:  make(map[string]*wsCallSub),
	}
}

// serveWS upgrades a page to the multiplexed transport. The upgrader rejects
// cross-origin handshakes through sameOrigin.
func (s *Server) serveWS(w http.ResponseWriter, r *http.Request) {
	if s.ws == nil {
		http.Error(w, "websocket transport unavailable", http.StatusServiceUnavailable)
		return
	}
	conn, err := wsUpgrader.Upgrade(w, r, nil)
	if err != nil {
		s.log("webui: websocket accept: %v", err)
		return
	}
	conn.SetReadLimit(wsReadLimit)

	c := newWSConn(s, conn)
	if !s.ws.add(c) {
		deadline := time.Now().Add(wsWriteTimeout)
		_ = conn.WriteControl(
			websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.CloseGoingAway, "server shutting down"),
			deadline,
		)
		_ = conn.Close()
		return
	}
	defer s.ws.remove(c)
	c.run()
	s.log("webui: websocket closed: %s", c.closeReason())
}

func (c *wsConn) run() {
	defer c.close()
	go c.writeLoop()

	// Every pong extends the read deadline; gorilla answers peer pings itself.
	c.ws.SetPongHandler(func(string) error {
		return c.ws.SetReadDeadline(time.Now().Add(wsReadTimeout))
	})
	if err := c.ws.SetReadDeadline(time.Now().Add(wsReadTimeout)); err != nil {
		return
	}

	if !c.sendJSON(map[string]any{"version": BrowserVersion, "type": "hello"}) {
		return
	}
	for {
		kind, data, err := c.ws.ReadMessage()
		if err != nil {
			c.setCloseReason("read: %v", err)
			return
		}
		if kind != websocket.TextMessage {
			continue
		}
		var message wsClientMessage
		if err := json.Unmarshal(data, &message); err != nil {
			c.sendJSON(map[string]any{
				"version": BrowserVersion,
				"type":    "error",
				"code":    "bad_message",
				"message": "invalid websocket message",
			})
			continue
		}
		c.handle(message)
	}
}

func (c *wsConn) writeLoop() {
	heartbeat := time.NewTicker(uiHeartbeatInterval)
	defer heartbeat.Stop()
	for {
		select {
		case message := <-c.send:
			c.queued.Add(-int64(len(message)))
			_ = c.ws.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
			if err := c.ws.WriteMessage(websocket.TextMessage, message); err != nil {
				c.setCloseReason("write: %v", err)
				c.close()
				return
			}
		case <-heartbeat.C:
			// WriteControl is safe alongside the data writer in this goroutine.
			deadline := time.Now().Add(wsWriteTimeout)
			if err := c.ws.WriteControl(websocket.PingMessage, nil, deadline); err != nil {
				c.setCloseReason("ping: %v", err)
				c.close()
				return
			}
		case <-c.done:
			return
		}
	}
}

func (c *wsConn) handle(message wsClientMessage) {
	switch message.Type {
	case "subscribe":
		c.subscribe(message.Channel, message.After)
	case "unsubscribe":
		c.unsubscribe(message.Channel)
	case "ping":
		c.sendJSON(map[string]any{"version": BrowserVersion, "type": "pong"})
	case "hello", "pong":
		// Informational: subscriptions are explicit.
	default:
		c.sendJSON(map[string]any{
			"version": BrowserVersion,
			"type":    "error",
			"code":    "unknown_message",
			"message": fmt.Sprintf("unsupported message type %q", message.Type),
		})
	}
}

func (c *wsConn) subscribe(channel string, after uint64) {
	switch {
	case channel == "ui":
		c.mu.Lock()
		c.ui = true
		c.mu.Unlock()
		c.sendJSON(map[string]any{"version": BrowserVersion, "type": "subscribed", "channel": "ui"})
	case strings.HasPrefix(channel, callChannelPrefix):
		c.subscribeCall(strings.TrimPrefix(channel, callChannelPrefix), after)
	default:
		c.sendJSON(map[string]any{
			"version": BrowserVersion,
			"type":    "error",
			"code":    "unknown_channel",
			"message": fmt.Sprintf("unsupported channel %q", channel),
		})
	}
}

// subscribeCall binds one channel to the same replay + live machinery as
// GET /bridge/calls/{call}. Re-subscribing replaces the previous attachment,
// which is how the browser resumes after a reconnect without duplicates.
func (c *wsConn) subscribeCall(callID string, after uint64) {
	channel := callChannelPrefix + callID
	if callID == "" {
		c.sendCallError("", "invalid_channel", "call channel requires an id")
		return
	}
	record, ok := c.server.callHub.lookup(callID)
	if !ok {
		c.sendCallError(callID, "call_not_found", fmt.Sprintf("call %s is not attached", callID))
		return
	}
	c.replaying.Add(1)
	defer c.replaying.Add(-1)
	snapshot, live, cancel := record.attach(after)
	sub := c.registerCall(callID, cancel)

	meta := callAttachMeta{
		Version:    BrowserVersion,
		Type:       "replay",
		CallID:     callID,
		Capability: snapshot.Capability,
		Method:     snapshot.Method,
		Request:    snapshot.Request,
		SessionID:  snapshot.SessionID,
		Status:     snapshot.Status,
		StartedAt:  snapshot.StartedAt.UnixMilli(),
		FirstSeq:   snapshot.FirstSeq,
		NextSeq:    snapshot.NextSeq,
		Truncated:  snapshot.Truncated,
	}
	if !snapshot.FinishedAt.IsZero() {
		meta.FinishedAt = snapshot.FinishedAt.UnixMilli()
	}
	// Replay uses the blocking path: a long call can exceed the live queue.
	// The reader is busy here, so pongs are not processed until replay ends;
	// the deadline is refreshed before returning to ReadMessage.
	if !c.sendJSONBlocking(wsCallReplay{callAttachMeta: meta, Channel: channel}) {
		return
	}
	for _, event := range snapshot.Replay {
		if !c.sendJSONBlocking(wsCallEvent{
			callAttachEvent: callAttachEvent{
				Version: BrowserVersion,
				Type:    "event",
				CallID:  callID,
				Seq:     event.Seq,
				Event:   event.Frame,
			},
			Channel: channel,
		}) {
			return
		}
	}
	if !c.sendJSONBlocking(wsCallReplayEnd{
		Version:   BrowserVersion,
		Type:      "replay_end",
		Channel:   channel,
		CallID:    callID,
		Truncated: snapshot.Truncated,
	}) {
		return
	}
	_ = c.ws.SetReadDeadline(time.Now().Add(wsReadTimeout))

	if live == nil {
		c.finishCall(sub)
		c.sendJSONBlocking(wsCallResult{
			callAttachResult: callAttachResult{
				Version:  BrowserVersion,
				Type:     "result",
				CallID:   callID,
				Status:   snapshot.Status,
				Response: snapshot.Final,
			},
			Channel: channel,
		})
		return
	}
	go c.pumpCall(sub, live)
}

func (c *wsConn) pumpCall(sub *wsCallSub, live <-chan callEvent) {
	defer c.finishCall(sub)
	channel := callChannelPrefix + sub.id
	for {
		select {
		case event, ok := <-live:
			if !ok {
				select {
				case <-c.done:
					// The connection is going away; nobody to notify.
				default:
					// The record dropped this subscriber (live backlog overflow)
					// without a final event. Ask the page to resubscribe so the
					// replay can fill the gap instead of stalling the turn.
					c.sendJSONBlocking(wsCallError{
						Version: BrowserVersion,
						Type:    "error",
						Channel: channel,
						CallID:  sub.id,
						Code:    "call_stream_reset",
						Message: "call stream was reset; resubscribe to resume",
					})
				}
				return
			}
			if event.Final {
				c.sendJSONBlocking(wsCallResult{
					callAttachResult: callAttachResult{
						Version:  BrowserVersion,
						Type:     "result",
						CallID:   sub.id,
						Status:   event.Status,
						Response: event.Frame,
					},
					Channel: channel,
				})
				return
			}
			if !c.sendJSONBlocking(wsCallEvent{
				callAttachEvent: callAttachEvent{
					Version: BrowserVersion,
					Type:    "event",
					CallID:  sub.id,
					Seq:     event.Seq,
					Event:   event.Frame,
				},
				Channel: channel,
			}) {
				return
			}
		case <-c.done:
			return
		}
	}
}

func (c *wsConn) unsubscribe(channel string) {
	if !strings.HasPrefix(channel, callChannelPrefix) {
		if channel == "ui" {
			c.mu.Lock()
			c.ui = false
			c.mu.Unlock()
		}
		return
	}
	id := strings.TrimPrefix(channel, callChannelPrefix)

	c.mu.Lock()
	sub := c.calls[id]
	delete(c.calls, id)
	c.mu.Unlock()
	if sub != nil && sub.cancel != nil {
		sub.cancel()
	}
}

func (c *wsConn) registerCall(callID string, cancel func()) *wsCallSub {
	sub := &wsCallSub{id: callID, cancel: cancel}
	c.mu.Lock()
	old := c.calls[callID]
	c.calls[callID] = sub
	c.mu.Unlock()
	if old != nil && old.cancel != nil {
		old.cancel()
	}
	return sub
}

func (c *wsConn) finishCall(sub *wsCallSub) {
	c.mu.Lock()
	if c.calls[sub.id] == sub {
		delete(c.calls, sub.id)
	}
	c.mu.Unlock()
	if sub.cancel != nil {
		sub.cancel()
	}
}

func (c *wsConn) isUISubscribed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ui
}

func (c *wsConn) sendCallError(callID, code, message string) {
	c.sendJSON(wsCallError{
		Version: BrowserVersion,
		Type:    "error",
		Channel: callChannelPrefix + callID,
		CallID:  callID,
		Code:    code,
		Message: message,
	})
}

func (c *wsConn) sendJSON(value any) bool {
	data, err := json.Marshal(value)
	if err != nil {
		return false
	}
	return c.enqueue(data)
}

// sendJSONBlocking waits for queue space instead of disconnecting. It is used
// only for call replay, which can legitimately exceed the live burst budget;
// the writer drains it and a dead socket still fails on the write deadline.
func (c *wsConn) sendJSONBlocking(value any) bool {
	data, err := json.Marshal(value)
	if err != nil {
		return false
	}
	return c.enqueueBlocking(data)
}

func (c *wsConn) enqueueBlocking(message []byte) bool {
	if len(message) > wsSendBufferBytes {
		c.setCloseReason("frame too large: %d bytes", len(message))
		c.close()
		return false
	}
	select {
	case <-c.done:
		return false
	case c.send <- message:
		c.queued.Add(int64(len(message)))
		return true
	}
}

// enqueue is the only backpressure point. A full queue disconnects this page;
// meanwhile the Host keeps the call running and records stay attachable.
func (c *wsConn) enqueue(message []byte) bool {
	select {
	case <-c.done:
		return false
	default:
	}
	if len(c.send) >= wsSendBufferFrames || c.queued.Load()+int64(len(message)) > wsSendBufferBytes {
		if c.replaying.Load() > 0 {
			// Replay owns the queue; a snapshot that arrives now is superseded
			// by the state the page reloads after reconnecting the UI bus anyway.
			return false
		}
		c.setCloseReason("backpressure: %d frames queued", len(c.send))
		c.close()
		return false
	}
	select {
	case c.send <- message:
		c.queued.Add(int64(len(message)))
		return true
	default:
		if c.replaying.Load() > 0 {
			return false
		}
		c.setCloseReason("backpressure: send queue full")
		c.close()
		return false
	}
}

func (c *wsConn) setCloseReason(format string, args ...any) {
	c.mu.Lock()
	if c.reason == "" {
		c.reason = fmt.Sprintf(format, args...)
	}
	c.mu.Unlock()
}

func (c *wsConn) closeReason() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.reason == "" {
		return "client closed"
	}
	return c.reason
}

func (c *wsConn) close() {
	c.closeOnce.Do(func() {
		close(c.done)
		if c.ws != nil {
			_ = c.ws.Close()
		}

		c.mu.Lock()
		subs := make([]*wsCallSub, 0, len(c.calls))
		for id, sub := range c.calls {
			delete(c.calls, id)
			subs = append(subs, sub)
		}
		c.mu.Unlock()
		for _, sub := range subs {
			if sub.cancel != nil {
				sub.cancel()
			}
		}
	})
}
