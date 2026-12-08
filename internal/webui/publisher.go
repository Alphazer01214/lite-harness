package webui

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/Alphazer01214/lite-harness/internal/host"
	"github.com/Alphazer01214/lite-harness/internal/plugin"
	"github.com/Alphazer01214/lite-harness/protocol"
)

// maxDiagnostics bounds the runtime diagnostic ring. Diagnostics are replayed in
// every bootstrap, so an unbounded slice would grow the payload forever.
const maxDiagnostics = 256

const uiHeartbeatInterval = 15 * time.Second

type uiEnvelope struct {
	Version    int                `json:"version"`
	ID         string             `json:"id"`
	Seq        uint64             `json:"seq,omitempty"`
	Type       string             `json:"type"`
	Mount      *MountRef          `json:"mount,omitempty"`
	Kind       string             `json:"kind,omitempty"`
	Command    string             `json:"command,omitempty"`
	Payload    json.RawMessage    `json:"payload,omitempty"`
	Diagnostic *plugin.Diagnostic `json:"diagnostic,omitempty"`
}

// enqueueUI publishes one envelope on the live UI buses (websocket and SSE).
// UI state is a snapshot (last value wins) while call lifecycle and
// diagnostics are ordered events; delivery succeeds when at least one page
// received it.
func (s *Server) enqueueUI(envelope *uiEnvelope) bool {
	if envelope.Seq == 0 {
		envelope.Seq = s.envelopeSeq.Add(1)
	}
	if s.events == nil && s.ws == nil {
		return false
	}
	event := sseEventFor(envelope)
	if event == nil {
		return false
	}
	delivered := false
	if s.events != nil && s.events.broadcast(event) {
		delivered = true
	}
	if s.ws != nil && s.ws.broadcast(event) {
		delivered = true
	}
	return delivered
}

// PushDiagnostic stores a runtime diagnostic in the snapshot and publishes it.
func (s *Server) PushDiagnostic(diagnostic plugin.Diagnostic) {
	s.mu.Lock()
	s.runtime = append(s.runtime, diagnostic)
	if len(s.runtime) > maxDiagnostics {
		s.runtime = s.runtime[len(s.runtime)-maxDiagnostics:]
	}
	s.diagnostics = combineDiagnostics(s.discovery, s.runtime)
	s.mu.Unlock()

	id := fmt.Sprintf("diag-%d", s.sequence.Add(1))
	s.enqueueUI(&uiEnvelope{
		Version:    protocol.FrameVersion,
		ID:         id,
		Type:       "diagnostic",
		Diagnostic: &diagnostic,
	})
}

// PublishState implements host.UIPublisher.
func (s *Server) PublishState(from string, payload json.RawMessage) (json.RawMessage, error) {
	var input struct {
		MountID string          `json:"mount_id"`
		State   json.RawMessage `json:"state"`
	}
	if err := decodeSingleJSON(payload, &input); err != nil {
		return nil, fmt.Errorf("%w: %v", host.ErrBadPayload, err)
	}
	if input.MountID == "" || len(bytes.TrimSpace(input.State)) == 0 {
		return nil, fmt.Errorf("%w: mount_id and state are required", host.ErrBadPayload)
	}
	mount, err := s.resolveMount(from, input.MountID)
	if err != nil {
		return nil, err
	}
	state := append(json.RawMessage(nil), input.State...)
	if !s.enqueueUI(&uiEnvelope{
		Version: protocol.FrameVersion,
		ID:      s.nextUIID(),
		Type:    "ui",
		Mount:   mount,
		Kind:    "state",
		Payload: state,
	}) {
		// No browser attached or the connection is saturated. The plugin is told
		// so instead of being handed a success it cannot observe.
		return nil, fmt.Errorf("%w: no ui connection for mount %s", protocol.ErrUINotMounted, input.MountID)
	}
	return json.RawMessage(`{}`), nil
}

// PublishCommand implements host.UIPublisher.
func (s *Server) PublishCommand(from string, payload json.RawMessage) (json.RawMessage, error) {
	var input struct {
		MountID string          `json:"mount_id"`
		Command string          `json:"command"`
		Payload json.RawMessage `json:"payload"`
	}
	if err := decodeSingleJSON(payload, &input); err != nil {
		return nil, fmt.Errorf("%w: %v", host.ErrBadPayload, err)
	}
	if input.MountID == "" || input.Command == "" {
		return nil, fmt.Errorf("%w: mount_id and command are required", host.ErrBadPayload)
	}
	mount, err := s.resolveMount(from, input.MountID)
	if err != nil {
		return nil, err
	}
	commandPayload := append(json.RawMessage(nil), input.Payload...)
	if len(bytes.TrimSpace(commandPayload)) == 0 || bytes.Equal(bytes.TrimSpace(commandPayload), []byte("null")) {
		commandPayload = json.RawMessage(`{}`)
	}
	if !s.enqueueUI(&uiEnvelope{
		Version: protocol.FrameVersion,
		ID:      s.nextUIID(),
		Type:    "ui",
		Mount:   mount,
		Kind:    "command",
		Command: input.Command,
		Payload: commandPayload,
	}) {
		return nil, fmt.Errorf("%w: no ui connection for mount %s", protocol.ErrUINotMounted, input.MountID)
	}
	return json.RawMessage(`{}`), nil
}

func (s *Server) resolveMount(from, mountID string) (*MountRef, error) {
	key := MountKey{Plugin: from, ID: mountID}
	registry := s.currentRegistry()
	if spec, ok := registry.Lookup(key); ok {
		return &MountRef{Plugin: spec.Key.Plugin, ID: spec.Key.ID}, nil
	}
	for _, spec := range registry.Mounts() {
		if spec.Key.ID == mountID {
			return nil, fmt.Errorf("%w: mount %s is owned by %s", protocol.ErrUIOwnerMismatch, mountID, spec.Key.Plugin)
		}
	}
	return nil, fmt.Errorf("%w: mount %s:%s", protocol.ErrUINotMounted, from, mountID)
}

func (s *Server) nextUIID() string {
	return fmt.Sprintf("ui-push-%d", s.sequence.Add(1))
}

// onCallStarted announces the first observed event of a browser call. Calls
// that never emit an event are unary work with nothing to recover.
func (s *Server) onCallStarted(record *callRecord) {
	s.publishCallPhase(record, "started")
}

// onCallFinished announces the terminal state so a refreshed page can drop its
// recovered draft and reload durable messages.
func (s *Server) onCallFinished(record *callRecord) {
	s.publishCallPhase(record, "finished")
}

func (s *Server) publishCallPhase(record *callRecord, phase string) {
	summary := record.summary()
	payload, err := json.Marshal(map[string]any{
		"call_id":     summary.CallID,
		"phase":       phase,
		"status":      summary.Status,
		"capability":  summary.Capability,
		"method":      summary.Method,
		"started_at":  summary.StartedAt,
		"finished_at": summary.FinishedAt,
	})
	if err != nil {
		return
	}
	s.enqueueUI(&uiEnvelope{
		Version: protocol.FrameVersion,
		ID:      s.nextUIID(),
		Type:    "call",
		Payload: payload,
	})
}

func decodeSingleJSON(payload []byte, out any) error {
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(out); err != nil {
		return err
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("payload must contain one JSON object")
		}
		return err
	}
	return nil
}
