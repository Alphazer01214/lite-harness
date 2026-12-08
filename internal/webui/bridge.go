package webui

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/Alphazer01214/lite-harness/internal/host"
	"github.com/Alphazer01214/lite-harness/internal/plugin"
	"github.com/Alphazer01214/lite-harness/protocol"
)

type CallBackend interface {
	CallWithEvents(
		ctx context.Context,
		from string,
		capability string,
		method string,
		payload json.RawMessage,
		onEvent func(*protocol.Frame),
	) (*protocol.Frame, error)
}

func (s *Server) serveBrowserCall(w http.ResponseWriter, r *http.Request) {
	if s.backend == nil {
		http.Error(w, "call backend unavailable", http.StatusInternalServerError)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, protocol.FrameMaxSize)
	request, err := decodeBrowserCall(r.Body)
	if err != nil {
		http.Error(w, "invalid browser call", http.StatusBadRequest)
		return
	}
	record := s.callHub.begin(request.ID, request.Capability, request.Method, request.Payload, s.onCallStarted)

	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	if err := http.NewResponseController(w).Flush(); err != nil {
		return
	}

	if request.Capability == protocol.HostCapability {
		rejected, err := browserFrame(callErrorResponse(request, host.ErrMethodNotFound), request.ID)
		if err != nil {
			return
		}
		_ = json.NewEncoder(w).Encode(rejected)
		return
	}

	done := make(chan struct{})
	defer close(done)
	queue := make(chan *protocol.Frame, 64)

	// Frames are normalized to browser shape exactly once, here. sendEvent drops
	// under backpressure so a slow browser cannot stall the plugin's read loop:
	// an evt is a progress signal and the final res is what the caller waits for.
	sendEvent := func(frame *protocol.Frame) {
		out, err := browserFrame(frame, request.ID)
		if err != nil {
			return
		}
		// Buffer before the transport decision: a reloaded page can reattach
		// even when the original response is already gone.
		record.appendFrame(out)
		select {
		case queue <- out:
		case <-done:
		default:
		}
	}
	// sendFinal must not drop: it is the only res this request ever gets, so it
	// blocks until the writer takes it or the browser goes away. A frame that
	// cannot be represented becomes a synthetic error res rather than silence.
	sendFinal := func(frame *protocol.Frame, failed bool) {
		out, err := browserFrame(frame, request.ID)
		if err != nil {
			out, err = browserFrame(callErrorResponse(request, err), request.ID)
			if err != nil {
				return
			}
			failed = true
		}
		s.callHub.finish(record, out, failed)
		select {
		case queue <- out:
		case <-done:
		}
	}

	// The browser is only an observer. A refresh or tab close aborts this HTTP
	// response, but the business call must keep running so a reload can recover
	// from persistent state. Host.Close cancels pending calls on shutdown.
	callCtx := context.WithoutCancel(r.Context())
	go func() {
		frame, callErr := s.backend.CallWithEvents(
			callCtx,
			"webui",
			request.Capability,
			request.Method,
			request.Payload,
			sendEvent,
		)
		if callErr != nil {
			if diagnostic, ok := callDiagnostic(request, callErrorCode(callErr), callErr.Error()); ok {
				s.PushDiagnostic(diagnostic)
			}
			sendFinal(callErrorResponse(request, callErr), true)
			return
		}
		if frame != nil && frame.ErrorCode != "" {
			if diagnostic, ok := callDiagnostic(request, frame.ErrorCode, frame.ErrorMsg); ok {
				s.PushDiagnostic(diagnostic)
			}
		}
		sendFinal(frame, frame != nil && frame.ErrorCode != "")
	}()

	for {
		select {
		case frame := <-queue:
			if err := json.NewEncoder(w).Encode(frame); err != nil {
				return
			}
			if err := http.NewResponseController(w).Flush(); err != nil {
				return
			}
			if frame.Type == protocol.FrameResponse {
				return
			}
		case <-r.Context().Done():
			return
		}
	}
}

func callErrorResponse(request browserCall, err error) *protocol.Frame {
	return &protocol.Frame{
		Version:    BrowserVersion,
		ID:         request.ID,
		Type:       protocol.FrameResponse,
		From:       host.FromHost,
		Capability: request.Capability,
		Method:     request.Method,
		ErrorCode:  callErrorCode(err),
		ErrorMsg:   err.Error(),
	}
}

func callErrorCode(err error) string {
	return host.ErrorCode(err, protocol.CodeHandlerError)
}

// callDiagnostic turns a failed browser call into a user-facing diagnostic.
// Only calls the browser asked for reach this path, so tool-call failures the
// agent absorbs mid-turn stay out of the panel, and an explicit stop is not a
// fault the user needs to see.
func callDiagnostic(request browserCall, code, message string) (plugin.Diagnostic, bool) {
	if code == "" || code == protocol.CodeCallCancelled {
		return plugin.Diagnostic{}, false
	}
	return plugin.Diagnostic{
		Plugin:  request.Capability,
		Path:    request.Capability + "." + request.Method,
		Code:    code,
		Message: message,
	}, true
}
