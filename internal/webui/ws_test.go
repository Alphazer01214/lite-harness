package webui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/Alphazer01214/lite-harness/protocol"
)

func dialWS(t *testing.T, serverURL string) *websocket.Conn {
	t.Helper()
	url := strings.Replace(serverURL, "http://", "ws://", 1) + "/bridge/ws"
	conn, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("dial websocket: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func readWS(t *testing.T, conn *websocket.Conn) map[string]any {
	t.Helper()
	if err := conn.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatalf("set read deadline: %v", err)
	}
	_, data, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read websocket: %v", err)
	}
	var message map[string]any
	if err := json.Unmarshal(data, &message); err != nil {
		t.Fatalf("decode websocket message: %v", err)
	}
	return message
}

func writeWS(t *testing.T, conn *websocket.Conn, value any) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.SetWriteDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatalf("set write deadline: %v", err)
	}
	if err := conn.WriteMessage(websocket.TextMessage, data); err != nil {
		t.Fatalf("write websocket: %v", err)
	}
}

func subscribeWS(t *testing.T, conn *websocket.Conn, channel string, after uint64) {
	t.Helper()
	writeWS(t, conn, map[string]any{"type": "subscribe", "channel": channel, "after": after})
}

func startWSJob(t *testing.T, server *httptest.Server, id string) {
	t.Helper()
	body := `{"version":1,"id":"` + id + `","type":"req","capability":"loop","method":"turn","payload":{}}`
	response, err := http.Post(server.URL+"/bridge/calls", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusAccepted {
		t.Fatalf("call start status = %d", response.StatusCode)
	}
}

func TestWSHelloAndUIFanout(t *testing.T) {
	s := NewServer(nil, nil)
	server := httptest.NewServer(s.Handler())
	defer server.Close()

	conn := dialWS(t, server.URL)
	if hello := readWS(t, conn); hello["type"] != "hello" {
		t.Fatalf("first message = %+v, want hello", hello)
	}
	subscribeWS(t, conn, "ui", 0)
	if ack := readWS(t, conn); ack["type"] != "subscribed" || ack["channel"] != "ui" {
		t.Fatalf("subscribe ack = %+v", ack)
	}

	delivered := s.enqueueUI(&uiEnvelope{
		Version: protocol.FrameVersion,
		ID:      "ui-push-test",
		Type:    "ui",
		Mount:   &MountRef{Plugin: "session", ID: "chat"},
		Kind:    "state",
		Payload: json.RawMessage(`{"text":"hi"}`),
	})
	if !delivered {
		t.Fatal("ui envelope was not delivered over websocket")
	}
	event := readWS(t, conn)
	if event["type"] != "event" || event["channel"] != "ui" || event["name"] != "ui.state" {
		t.Fatalf("unexpected ui event: %+v", event)
	}
	data, _ := event["data"].(map[string]any)
	mount, _ := data["mount"].(map[string]any)
	payload, _ := data["payload"].(map[string]any)
	if mount["plugin"] != "session" || payload["text"] != "hi" {
		t.Fatalf("unexpected ui payload: %+v", data)
	}
}

func TestWSCallReplayThenLiveResult(t *testing.T) {
	release := make(chan struct{})
	backend := &callBackend{
		events:  []*protocol.Frame{eventFrame(1, "a"), eventFrame(2, "b")},
		final:   finalFrame(`{"ok":true}`),
		release: release,
	}
	server := httptest.NewServer(NewServer(nil, backend).Handler())
	defer server.Close()

	startWSJob(t, server, "ws-call")
	conn := dialWS(t, server.URL)
	readWS(t, conn)
	subscribeWS(t, conn, "call:ws-call", 0)

	var seqs []uint64
	sawReplay := false
	sawEnd := false
	for {
		message := readWS(t, conn)
		if message["channel"] != "call:ws-call" {
			t.Fatalf("unexpected channel: %+v", message)
		}
		switch message["type"] {
		case "replay":
			sawReplay = true
			if message["call_id"] != "ws-call" {
				t.Fatalf("replay call id = %v", message["call_id"])
			}
		case "event":
			seqs = append(seqs, uint64(message["seq"].(float64)))
		case "replay_end":
			sawEnd = true
			close(release)
		case "result":
			if !sawReplay || !sawEnd {
				t.Fatalf("result before replay completed: %+v", message)
			}
			if message["status"] != "finished" {
				t.Fatalf("result status = %v", message["status"])
			}
			response, _ := message["response"].(map[string]any)
			payload, _ := response["payload"].(map[string]any)
			if payload["ok"] != true {
				t.Fatalf("unexpected result payload: %+v", response)
			}
			goto done
		}
	}
done:
	if len(seqs) != 2 || seqs[0] != 1 || seqs[1] != 2 {
		t.Fatalf("event seqs = %v, want [1 2]", seqs)
	}
}

func TestWSSubscribeKeepsEventlessJobResult(t *testing.T) {
	s := NewServer(nil, &fakeJobBackend{final: finalFrame(`{"ok":true}`)})
	server := httptest.NewServer(s.Handler())
	defer server.Close()

	startWSJob(t, server, "ws-empty")
	deadline := time.Now().Add(2 * time.Second)
	for {
		record, ok := s.callHub.lookup("ws-empty")
		if ok && record.summary().Status != "running" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("eventless job disappeared before it could be attached")
		}
		time.Sleep(10 * time.Millisecond)
	}

	conn := dialWS(t, server.URL)
	readWS(t, conn)
	subscribeWS(t, conn, "call:ws-empty", 0)

	types := []string{}
	for i := 0; i < 3; i++ {
		message := readWS(t, conn)
		types = append(types, message["type"].(string))
		if message["type"] == "result" {
			if message["status"] != "finished" {
				t.Fatalf("result status = %v", message["status"])
			}
		}
	}
	want := []string{"replay", "replay_end", "result"}
	for i := range want {
		if types[i] != want[i] {
			t.Fatalf("message types = %v, want %v", types, want)
		}
	}
}

func TestWSReplayTruncatesAndResumesFromSeq(t *testing.T) {
	backend := &fakeJobBackend{
		events: []*protocol.Frame{eventFrame(1, "a"), eventFrame(2, "b"), eventFrame(3, "c")},
		final:  finalFrame(`{"ok":true}`),
	}
	s := NewServer(nil, backend)
	s.callHub.maxEvents = 2
	server := httptest.NewServer(s.Handler())
	defer server.Close()

	startWSJob(t, server, "ws-trunc")
	deadline := time.Now().Add(2 * time.Second)
	for {
		record, ok := s.callHub.lookup("ws-trunc")
		if ok && record.summary().Status != "running" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("call did not finish")
		}
		time.Sleep(10 * time.Millisecond)
	}

	conn := dialWS(t, server.URL)
	readWS(t, conn)
	subscribeWS(t, conn, "call:ws-trunc", 1)

	replay := readWS(t, conn)
	if replay["type"] != "replay" || replay["truncated"] != true {
		t.Fatalf("unexpected replay meta: %+v", replay)
	}
	if uint64(replay["first_seq"].(float64)) != 2 {
		t.Fatalf("first seq after trim = %v, want 2", replay["first_seq"])
	}
	var seqs []uint64
	var endTruncated bool
	for {
		message := readWS(t, conn)
		switch message["type"] {
		case "event":
			seqs = append(seqs, uint64(message["seq"].(float64)))
		case "replay_end":
			endTruncated = message["truncated"].(bool)
		case "result":
			if len(seqs) != 2 || seqs[0] != 2 || seqs[1] != 3 {
				t.Fatalf("resumed seqs = %v, want [2 3]", seqs)
			}
			if !endTruncated {
				t.Fatal("replay_end must report truncation")
			}
			return
		}
	}
}

func TestWSReplayBeyondLiveBuffer(t *testing.T) {
	const eventCount = 1500
	events := make([]*protocol.Frame, eventCount)
	for i := range events {
		events[i] = eventFrame(i+1, "x")
	}
	backend := &fakeJobBackend{events: events, final: finalFrame(`{"ok":true}`)}
	server := httptest.NewServer(NewServer(nil, backend).Handler())
	defer server.Close()

	startWSJob(t, server, "ws-large")

	conn := dialWS(t, server.URL)
	readWS(t, conn)
	subscribeWS(t, conn, "call:ws-large", 0)

	if replay := readWS(t, conn); replay["type"] != "replay" {
		t.Fatalf("unexpected replay meta: %+v", replay)
	}
	received := 0
	for {
		message := readWS(t, conn)
		switch message["type"] {
		case "event":
			received++
			if int(message["seq"].(float64)) != received {
				t.Fatalf("event %d has seq %v", received, message["seq"])
			}
		case "result":
			if received != eventCount {
				t.Fatalf("received %d events, want %d", received, eventCount)
			}
			// The connection must stay usable after a long replay.
			subscribeWS(t, conn, "ui", 0)
			if ack := readWS(t, conn); ack["type"] != "subscribed" {
				t.Fatalf("connection unusable after replay: %+v", ack)
			}
			return
		}
	}
}

func TestWSUnknownCallReturnsError(t *testing.T) {
	s := NewServer(nil, nil)
	server := httptest.NewServer(s.Handler())
	defer server.Close()

	conn := dialWS(t, server.URL)
	readWS(t, conn)
	subscribeWS(t, conn, "call:missing", 0)
	message := readWS(t, conn)
	if message["type"] != "error" || message["code"] != "call_not_found" {
		t.Fatalf("unexpected error message: %+v", message)
	}
}

func TestWSBackpressureClosesSlowConsumer(t *testing.T) {
	conn := &wsConn{
		send:  make(chan []byte, wsSendBufferFrames),
		done:  make(chan struct{}),
		calls: make(map[string]*wsCallSub),
	}
	message := make([]byte, 1024)
	for i := 0; i < wsSendBufferFrames; i++ {
		if !conn.enqueue(message) {
			t.Fatalf("enqueue %d unexpectedly failed", i)
		}
	}
	if conn.enqueue(message) {
		t.Fatal("enqueue past the buffer limit must disconnect the page")
	}
	select {
	case <-conn.done:
	default:
		t.Fatal("slow consumer connection was not closed")
	}
}

func TestWSServerCloseRetiresConnections(t *testing.T) {
	s := NewServer(nil, nil)
	server := httptest.NewServer(s.Handler())
	defer server.Close()

	conn := dialWS(t, server.URL)
	readWS(t, conn)
	s.Close()

	if err := conn.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := conn.ReadMessage(); err == nil {
		t.Fatal("connection survived server shutdown")
	}
}

func TestWSBackgroundResultAndResume(t *testing.T) {
	s := NewServer(nil, nil)
	server := httptest.NewServer(s.Handler())
	defer server.Close()
	conn := dialWS(t, server.URL)
	readWS(t, conn)
	rec := s.callHub.begin("bg", "test", "stream", json.RawMessage(`{"data":"large"}`), nil)
	rec.appendFrame(eventFrame(1, "a"))
	quiet := func() {
		writeWS(t, conn, map[string]any{"type": "subscribe", "channel": "call:bg", "result_only": true})
		if m := readWS(t, conn); m["type"] != "replay" || m["request"] != nil {
			t.Fatal(m)
		}
		if m := readWS(t, conn); m["type"] != "replay_end" {
			t.Fatal(m)
		}
	}
	quiet()
	rec.appendFrame(eventFrame(2, "b"))
	subscribeWS(t, conn, "call:bg", 1)
	if m := readWS(t, conn); m["type"] != "replay" {
		t.Fatal(m)
	}
	if m := readWS(t, conn); m["type"] != "event" || m["seq"] != float64(2) {
		t.Fatal(m)
	}
	if m := readWS(t, conn); m["type"] != "replay_end" {
		t.Fatal(m)
	}
	quiet()
	rec.appendFrame(eventFrame(3, "c"))
	s.callHub.finish(rec, finalFrame(`{"ok":true}`), false)
	if m := readWS(t, conn); m["type"] != "result" {
		t.Fatal(m)
	}
}
