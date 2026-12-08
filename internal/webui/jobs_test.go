package webui

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Alphazer01214/lite-harness/protocol"
)

type fakeJobBackend struct {
	events []*protocol.Frame
	final  *protocol.Frame
}

func (f *fakeJobBackend) CallWithEvents(
	_ context.Context,
	_, _, _ string,
	_ json.RawMessage,
	onEvent func(*protocol.Frame),
) (*protocol.Frame, error) {
	for _, frame := range f.events {
		onEvent(frame)
	}
	return f.final, nil
}

func readAnySSEEvent(t *testing.T, reader *bufio.Reader) (string, string) {
	t.Helper()
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read sse: %v", err)
		}
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "event: ") {
			continue
		}
		name := strings.TrimPrefix(trimmed, "event: ")
		data, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read sse data: %v", err)
		}
		return name, strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(data), "data:"))
	}
}

func TestCallJobStreamsDeltasAndResult(t *testing.T) {
	backend := &fakeJobBackend{
		events: []*protocol.Frame{eventFrame(1, "a"), eventFrame(2, "b")},
		final:  finalFrame(`{"session_id":"s1"}`),
	}
	server := httptest.NewServer(NewServer(nil, backend).Handler())
	defer server.Close()

	client := &http.Client{Timeout: 5 * time.Second}
	response, err := client.Get(server.URL + "/bridge/events")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	reader := bufio.NewReader(response.Body)
	if name, _ := readAnySSEEvent(t, reader); name != "hello" {
		t.Fatalf("first event = %s, want hello", name)
	}

	body := `{"version":1,"id":"job-1","type":"req","capability":"loop","method":"turn","payload":{}}`
	start, err := client.Post(server.URL+"/bridge/calls", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	var accepted struct {
		CallID string `json:"call_id"`
		Status string `json:"status"`
	}
	if err := json.NewDecoder(start.Body).Decode(&accepted); err != nil {
		t.Fatalf("decode start: %v", err)
	}
	start.Body.Close()
	if start.StatusCode != http.StatusAccepted || accepted.CallID != "job-1" {
		t.Fatalf("unexpected start: %d %+v", start.StatusCode, accepted)
	}

	type delta struct {
		CallID string          `json:"call_id"`
		Seq    uint64          `json:"seq"`
		Frame  protocol.Frame  `json:"frame"`
	}
	var deltas []delta
	var result struct {
		CallID string         `json:"call_id"`
		Status string         `json:"status"`
		Frame  protocol.Frame `json:"frame"`
	}
	seenResult := false
	for i := 0; i < 30 && !seenResult; i++ {
		name, data := readAnySSEEvent(t, reader)
		switch name {
		case "call.delta":
			var item delta
			if err := json.Unmarshal([]byte(data), &item); err != nil {
				t.Fatalf("decode delta: %v", err)
			}
			deltas = append(deltas, item)
		case "call.result":
			if err := json.Unmarshal([]byte(data), &result); err != nil {
				t.Fatalf("decode result: %v", err)
			}
			seenResult = true
		}
	}
	if !seenResult {
		t.Fatal("call.result not seen")
	}
	if len(deltas) != 2 || deltas[0].Seq != 1 || deltas[1].Seq != 2 {
		t.Fatalf("unexpected deltas: %+v", deltas)
	}
	if deltas[0].CallID != "job-1" || deltas[0].Frame.Method != "chunk" {
		t.Fatalf("unexpected delta identity: %+v", deltas[0])
	}
	if result.CallID != "job-1" || result.Status != "finished" {
		t.Fatalf("unexpected result: %+v", result)
	}
	if !strings.Contains(string(result.Frame.Payload), `"session_id":"s1"`) {
		t.Fatalf("unexpected result payload: %s", result.Frame.Payload)
	}

	attach, err := client.Get(server.URL + "/bridge/calls/job-1?after=1")
	if err != nil {
		t.Fatal(err)
	}
	defer attach.Body.Close()
	lines, err := io.ReadAll(attach.Body)
	if err != nil {
		t.Fatal(err)
	}
	text := string(lines)
	if !strings.Contains(text, `"type":"replay"`) || !strings.Contains(text, `"seq":2`) {
		t.Fatalf("attach missing replay tail: %s", text)
	}
	if !strings.Contains(text, `"type":"result"`) {
		t.Fatalf("attach missing result: %s", text)
	}
}
