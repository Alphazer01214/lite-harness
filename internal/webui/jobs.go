package webui

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/Alphazer01214/lite-harness/protocol"
)

type callStartResponse struct {
	Version int    `json:"version"`
	Type    string `json:"type"`
	CallID  string `json:"call_id"`
	Status  string `json:"status"`
}

// serveCallStart accepts a streaming call and returns immediately. Events and
// the final result are delivered over the SSE bus; a refreshed page can still
// attach to the host-side buffer with GET /bridge/calls/{call}.
func (s *Server) serveCallStart(w http.ResponseWriter, r *http.Request) {
	if s.backend == nil {
		writeJSONError(w, http.StatusInternalServerError, "backend_unavailable", "call backend unavailable")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, protocol.FrameMaxSize)
	request, err := decodeBrowserCall(r.Body)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid_call", err.Error())
		return
	}
	if request.Capability == protocol.HostCapability {
		writeJSONError(w, http.StatusBadRequest, "host_capability", "host capability is not callable from the browser")
		return
	}

	record := s.callHub.begin(request.ID, request.Capability, request.Method, request.Payload, s.onCallStarted)
	record.retain = true

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(callStartResponse{
		Version: BrowserVersion,
		Type:    "accepted",
		CallID:  request.ID,
		Status:  "running",
	})

	// The job is owned by the Host process, not the request, so closing the
	// page only stops delivery; the call keeps running and stays attachable.
	go s.runJob(request, record)
}

func (s *Server) runJob(request browserCall, record *callRecord) {
	sendEvent := func(frame *protocol.Frame) {
		out, err := browserFrame(frame, request.ID)
		if err != nil {
			return
		}
		seq := record.appendFrame(out)
		if seq == 0 {
			return
		}
		s.broadcastSSE("call.delta", map[string]any{
			"call_id": request.ID,
			"seq":     seq,
			"frame":   out,
		})
	}

	frame, callErr := s.backend.CallWithEvents(
		context.Background(),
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
		s.finishJob(request, record, callErrorResponse(request, callErr), true)
		return
	}
	if frame != nil && frame.ErrorCode != "" {
		if diagnostic, ok := callDiagnostic(request, frame.ErrorCode, frame.ErrorMsg); ok {
			s.PushDiagnostic(diagnostic)
		}
	}
	s.finishJob(request, record, frame, frame != nil && frame.ErrorCode != "")
}

func (s *Server) finishJob(request browserCall, record *callRecord, frame *protocol.Frame, failed bool) {
	out, err := browserFrame(frame, request.ID)
	if err != nil {
		out, err = browserFrame(callErrorResponse(request, err), request.ID)
		failed = true
		if err != nil {
			return
		}
	}
	s.callHub.finish(record, out, failed)
	s.broadcastSSE("call.result", map[string]any{
		"call_id": request.ID,
		"status":  record.summary().Status,
		"frame":   out,
	})
}
