package host

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
)

// CallWithEvents starts one Host-initiated request and streams attributed events
// to onEvent until the final response. The callback is called from the plugin
// read loop and must be fast and non-blocking.
func (h *Host) CallWithEvents(
	ctx context.Context,
	from string,
	capability string,
	method string,
	payload json.RawMessage,
	onEvent func(*Frame),
) (*Frame, error) {
	return h.CallWithEventsInContext(ctx, "", from, capability, method, payload, onEvent)
}

// CallWithEventsInContext binds a Host-initiated call to one execution context.
func (h *Host) CallWithEventsInContext(
	ctx context.Context,
	contextID string,
	from string,
	capability string,
	method string,
	payload json.RawMessage,
	onEvent func(*Frame),
) (*Frame, error) {
	if ctx == nil {
		return nil, fmt.Errorf("context is required: %w", ErrBadArguments)
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("call %s.%s: %w", capability, method, err)
	}
	if contextID != "" {
		if _, err := h.useExecutionContext(contextID, from); err != nil {
			return nil, err
		}
	}
	if h.isClosed() {
		return nil, fmt.Errorf("host is closed: %w", ErrHostClosed)
	}
	if from == "" || capability == "" || method == "" {
		return nil, fmt.Errorf("from, capability, and method are required: %w", ErrBadArguments)
	}
	if capability == HostCapability {
		return nil, fmt.Errorf("external call cannot invoke %s.%s: %w", capability, method, ErrMethodNotFound)
	}

	candidate, err := h.nextHop(capability, method, contextID, FramePriorityMax)
	if err != nil {
		return nil, err
	}
	owner := candidate.instanceID
	if err := h.acceptingNewCall(owner); err != nil {
		return nil, err
	}
	if err := h.joinExecutionContext(contextID, owner); err != nil {
		return nil, err
	}

	h.mu.Lock()
	if p := h.plugins[owner]; p == nil || p.gen != candidate.generation {
		h.mu.Unlock()
		return nil, fmt.Errorf("call %s.%s: %w", capability, method, ErrPluginNotMounted)
	}
	h.seq++
	callID := HostCallIDPrefix + strconv.Itoa(h.seq)
	response := make(chan *Frame, 1)
	pendingWait := &wait{
		kind:             WaitHost,
		caller:           from,
		callerPlugin:     from,
		target:           owner,
		targetPlugin:     candidate.pluginName,
		targetGeneration: candidate.generation,
		contextID:        contextID,
		frameID:          callID,
		capability:       capability,
		method:           method,
		payload:          append(json.RawMessage(nil), payload...),
		resCh:            response,
		onEvent:          onEvent,
	}
	h.pending[callID] = pendingWait
	h.mu.Unlock()

	request := &Frame{
		Version:    FrameVersion,
		ID:         callID,
		Type:       FrameRequest,
		From:       from,
		Priority:   candidate.priority,
		ContextID:  contextID,
		Capability: capability,
		Method:     method,
		Payload:    append(json.RawMessage(nil), payload...),
	}
	if err := h.write(owner, request); err != nil {
		h.mu.Lock()
		delete(h.pending, callID)
		h.mu.Unlock()
		return nil, fmt.Errorf("call %s.%s: %w", capability, method, err)
	}

	select {
	case result := <-response:
		return result, nil
	case <-ctx.Done():
		if err := h.cancelPending(callID, cancelReason(ctx.Err())); err != nil {
			select {
			case result := <-response:
				return result, nil
			default:
				return nil, fmt.Errorf("call %s.%s: %w", capability, method, err)
			}
		}
		return <-response, nil
	}
}
