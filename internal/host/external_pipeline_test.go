package host

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Alphazer01214/lite-harness/internal/plugin"
)

func TestExternalCallUsesConsumerChain(t *testing.T) {
	th := newTestHost(t, []plugin.Manifest{
		consumerManifest("audit", 20), consumerManifest("guard", 10),
		providerManifest("backend", "x"),
	}, "audit", "guard")
	th.setRoute("x", "y", "backend")
	events := make(chan *Frame, 2)
	done := make(chan *Frame, 1)
	ctx, cancel := context.WithTimeout(t.Context(), pipelineTestTimeout)
	defer cancel()
	go func() {
		reply, err := th.CallWithEvents(ctx, "webui", "x", "y", json.RawMessage(`{"n":1}`), func(ev *Frame) { events <- ev })
		if err != nil {
			t.Errorf("external call: %v", err)
		}
		done <- reply
	}()
	first := th.next(t, "audit")
	if first.From != "webui" || first.Priority != 20 || string(first.Payload) != `{"n":1}` {
		t.Fatalf("first hop: %+v", first)
	}
	th.send("audit", hostProceedRequest("rewrite", first.ID, json.RawMessage(`{"n":2}`)))
	assertProceedAck(t, th.next(t, "audit"), "rewrite")
	second := th.next(t, "guard")
	if second.ID != first.ID || second.Priority != 10 || string(second.Payload) != `{"n":2}` {
		t.Fatalf("second hop: %+v", second)
	}
	th.send("guard", hostProceedRequest("pass", second.ID, nil))
	assertProceedAck(t, th.next(t, "guard"), "pass")
	final := th.next(t, "backend")
	if final.ID != first.ID || string(final.Payload) != `{"n":2}` {
		t.Fatalf("final hop: %+v", final)
	}
	th.send("audit", &Frame{Version: FrameVersion, Type: FrameResponse, ID: first.ID})
	th.send("backend", &Frame{Version: FrameVersion, Type: FrameEvent, ID: final.ID, Capability: "x", Method: "delta", Payload: json.RawMessage(`1`)})
	th.send("backend", &Frame{Version: FrameVersion, Type: FrameResponse, ID: final.ID, Capability: "x", Method: "y", Payload: json.RawMessage(`2`)})
	for _, ch := range []chan *Frame{events, done} {
		select {
		case f := <-ch:
			if f == nil || f.From != "backend" || f.ID != first.ID {
				t.Fatalf("wrong origin: %+v", f)
			}
		case <-time.After(pipelineTestTimeout):
			t.Fatal("missing event or result")
		}
	}
}

func TestExternalConsumerRejectsOnlyMatchingMethod(t *testing.T) {
	th := newTestHost(t, []plugin.Manifest{consumerManifest("guard", 10), providerManifest("backend", "x")}, "guard")
	th.setRoute("x", "y", "backend")
	th.setRoute("x", "z", "backend")
	for _, method := range []string{"y", "z"} {
		done := make(chan *Frame, 1)
		go func() {
			reply, err := th.CallWithEvents(t.Context(), "webui", "x", method, nil, nil)
			if err != nil {
				t.Errorf("call: %v", err)
			}
			done <- reply
		}()
		target, code := "backend", ""
		if method == "y" {
			target, code = "guard", "denied"
		}
		req := th.next(t, target)
		if req.Method != method {
			t.Fatalf("got %s, want %s", req.Method, method)
		}
		th.send(target, &Frame{Version: FrameVersion, Type: FrameResponse, ID: req.ID, Capability: "x", Method: method, ErrorCode: code})
		select {
		case got := <-done:
			if got == nil || got.ErrorCode != code || got.From != target {
				t.Fatalf("result: %+v", got)
			}
		case <-time.After(pipelineTestTimeout):
			t.Fatal("no response")
		}
	}
}

func TestExternalCancelAfterProceed(t *testing.T) {
	th := newTestHost(t, []plugin.Manifest{consumerManifest("filter", 10), providerManifest("replacement", "x")}, "filter")
	th.setRoute("x", "y", "replacement")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan *Frame, 1)
	go func() {
		reply, err := th.CallWithEvents(ctx, "webui", "x", "y", nil, nil)
		if err != nil {
			t.Errorf("external call: %v", err)
		}
		done <- reply
	}()
	first := th.next(t, "filter")
	th.send("filter", hostProceedRequest("pass", first.ID, nil))
	assertProceedAck(t, th.next(t, "filter"), "pass")
	last := th.next(t, "replacement")
	cancel()
	stop := th.next(t, "replacement")
	if stop.Type != FrameCancel || stop.ID != last.ID || stop.ID != first.ID {
		t.Fatalf("cancel did not follow handoff: %+v", stop)
	}
	th.send("replacement", &Frame{Version: FrameVersion, Type: FrameResponse, ID: stop.ID, ErrorCode: CodeCallCancelled})
	select {
	case got := <-done:
		if got == nil || got.ErrorCode != CodeCallCancelled || got.From != "replacement" {
			t.Fatalf("result: %+v", got)
		}
	case <-time.After(pipelineTestTimeout):
		t.Fatal("cancellation timed out")
	}
}
