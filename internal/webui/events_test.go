package webui

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Alphazer01214/lite-harness/internal/plugin"
)

func TestSSEEventForMapsEnvelopes(t *testing.T) {
	state := sseEventFor(&uiEnvelope{
		Seq:     7,
		Type:    "ui",
		Kind:    "state",
		Mount:   &MountRef{Plugin: "session", ID: "chat"},
		Payload: json.RawMessage("{\n \"text\": \"hi\"\n}"),
	})
	if state == nil || state.Name != "ui.state" || state.ID != 7 {
		t.Fatalf("unexpected state event: %+v", state)
	}
	var stateData struct {
		Mount   MountRef        `json:"mount"`
		Payload json.RawMessage `json:"payload"`
	}
	if err := json.Unmarshal(state.Data, &stateData); err != nil {
		t.Fatal(err)
	}
	if stateData.Mount.Plugin != "session" || stateData.Mount.ID != "chat" {
		t.Fatalf("unexpected mount: %+v", stateData.Mount)
	}
	if string(stateData.Payload) != `{"text":"hi"}` {
		t.Fatalf("payload not compacted: %s", stateData.Payload)
	}

	command := sseEventFor(&uiEnvelope{
		Seq:     8,
		Type:    "ui",
		Kind:    "command",
		Mount:   &MountRef{Plugin: "p", ID: "m"},
		Command: "focus",
		Payload: json.RawMessage(`{}`),
	})
	if command == nil || command.Name != "ui.command" || !strings.Contains(string(command.Data), `"command":"focus"`) {
		t.Fatalf("unexpected command event: %+v", command)
	}

	phase := sseEventFor(&uiEnvelope{
		Seq:     9,
		Type:    "call",
		Payload: json.RawMessage(`{"call_id":"c1","phase":"started"}`),
	})
	if phase == nil || phase.Name != "call.phase" || !strings.Contains(string(phase.Data), `"call_id":"c1"`) {
		t.Fatalf("unexpected call event: %+v", phase)
	}

	diagnostic := sseEventFor(&uiEnvelope{
		Seq:        10,
		Type:       "diagnostic",
		Diagnostic: &plugin.Diagnostic{Plugin: "p", Code: "x"},
	})
	if diagnostic == nil || diagnostic.Name != "diagnostic" {
		t.Fatalf("unexpected diagnostic event: %+v", diagnostic)
	}

	if sseEventFor(&uiEnvelope{Type: "ui", Kind: "state"}) != nil {
		t.Fatal("mount-less ui envelope must be skipped")
	}
	if sseEventFor(&uiEnvelope{Seq: 1, Type: "unknown"}) != nil {
		t.Fatal("unknown envelope type must be skipped")
	}
}

func TestServeEventsStreamsHelloAndState(t *testing.T) {
	s := NewServer(nil, nil)
	server := httptest.NewServer(s.Handler())
	defer server.Close()

	client := &http.Client{Timeout: 5 * time.Second}
	response, err := client.Get(server.URL + "/bridge/events")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if contentType := response.Header.Get("Content-Type"); !strings.HasPrefix(contentType, "text/event-stream") {
		t.Fatalf("content type = %q", contentType)
	}

	reader := bufio.NewReader(response.Body)
	readEvent := func(name string) string {
		t.Helper()
		for i := 0; i < 40; i++ {
			line, err := reader.ReadString('\n')
			if err != nil {
				t.Fatalf("read %s: %v", name, err)
			}
			if strings.TrimSpace(line) != "event: "+name {
				continue
			}
			data, err := reader.ReadString('\n')
			if err != nil {
				t.Fatalf("read %s data: %v", name, err)
			}
			return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(data), "data:"))
		}
		t.Fatalf("event %s not seen", name)
		return ""
	}

	if hello := readEvent("hello"); !strings.Contains(hello, `"type":"hello"`) {
		t.Fatalf("unexpected hello: %s", hello)
	}

	s.enqueueUI(&uiEnvelope{
		Type:    "ui",
		Kind:    "state",
		Mount:   &MountRef{Plugin: "session", ID: "chat"},
		Payload: json.RawMessage(`{"ready":true}`),
	})
	state := readEvent("ui.state")
	if !strings.Contains(state, `"ready":true`) || !strings.Contains(state, `"plugin":"session"`) {
		t.Fatalf("unexpected state: %s", state)
	}
}

// A live EventSource connection keeps http.Server.Shutdown waiting until its
// deadline; Close must end the stream so shutdown is immediate.
func TestServerCloseEndsSSEStream(t *testing.T) {
	s := NewServer(nil, nil)
	server := httptest.NewServer(s.Handler())
	defer server.Close()

	client := &http.Client{Timeout: 5 * time.Second}
	response, err := client.Get(server.URL + "/bridge/events")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()

	reader := bufio.NewReader(response.Body)
	if line, err := reader.ReadString('\n'); err != nil || !strings.Contains(line, "retry") {
		t.Fatalf("unexpected first line %q: %v", line, err)
	}

	s.Close()

	done := make(chan error, 1)
	go func() {
		for {
			if _, err := reader.ReadString('\n'); err != nil {
				done <- err
				return
			}
		}
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("SSE stream stayed open after Server.Close")
	}
}

func TestWebAssetsServed(t *testing.T) {
	s := NewServer(nil, nil)
	server := httptest.NewServer(s.Handler())
	defer server.Close()

	client := &http.Client{Timeout: 5 * time.Second}
	cases := []struct {
		path    string
		want    string
		content string
	}{
		{"/", "la-app", "text/html"},
		{"/app/main.js", "installFacade", "text/javascript"},
		{"/platform/ui/vendor/lit.js", "Lit 3.3.3", "text/javascript"},
		{"/platform/ui/base.js", "PluginElement", "text/javascript"},
	}
	for _, tc := range cases {
		response, err := client.Get(server.URL + tc.path)
		if err != nil {
			t.Fatalf("%s: %v", tc.path, err)
		}
		body, _ := io.ReadAll(response.Body)
		response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Fatalf("%s: status %d", tc.path, response.StatusCode)
		}
		if contentType := response.Header.Get("Content-Type"); !strings.HasPrefix(contentType, tc.content) {
			t.Fatalf("%s: content type %q", tc.path, contentType)
		}
		if !strings.Contains(string(body), tc.want) {
			t.Fatalf("%s: body does not contain %q", tc.path, tc.want)
		}
	}
}
