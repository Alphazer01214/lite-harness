package host

import (
	"encoding/json"
	"fmt"
)

type pipelineCandidate struct {
	instanceID string
	pluginName string
	priority   int
	generation int
}

func hasConsumeRegistration(p *proc, capability, method string) bool {
	for _, registration := range p.registrations {
		if registration.Capability == capability && registration.Method == method &&
			registration.Kind == RegisterKindConsume {
			return true
		}
	}
	return false
}

// nextHop 是唯一的选路函数，入口与 Proceed 共用。
// 下一跳 = 持有 consume 注册、优先级不高于 below 的最高活跃实例；消费者耗尽后
// 回退到路由表属主。输入只来自参数与静态表，函数不读写任何链路状态。
func (h *Host) nextHop(capability, method, contextID string, below int) (pipelineCandidate, error) {
	var best pipelineCandidate
	found := false
	conflict := false
	h.mu.RLock()
	for _, p := range h.plugins {
		if p == nil || p.state != ProviderStateActive {
			continue
		}
		if !hasConsumeRegistration(p, capability, method) {
			continue
		}
		priority := p.discovery.Manifest.Priority
		if priority > below {
			continue
		}
		if !found || priority > best.priority {
			best = pipelineCandidate{instanceID: p.instanceID, pluginName: p.pluginName, priority: priority, generation: p.gen}
			found = true
			conflict = false
			continue
		}
		if priority == best.priority {
			conflict = true
		}
	}
	h.mu.RUnlock()
	if conflict {
		return pipelineCandidate{}, fmt.Errorf("duplicate Consumer Priority for %s.%s: %w", capability, method, ErrConsumePriority)
	}
	if found {
		return best, nil
	}
	return h.ownerCandidate(capability, method, contextID)
}

// ownerCandidate 解析路由表属主，作为链路的终点（消费者耗尽后才会用到）。
func (h *Host) ownerCandidate(capability, method, contextID string) (pipelineCandidate, error) {
	ownerPlugin := h.routeOwner(capability, method)
	if ownerPlugin == "" {
		return pipelineCandidate{}, fmt.Errorf("no owner for %s.%s: %w", capability, method, ErrMethodNotFound)
	}
	owner, err := h.resolveInstance(contextID, capability, method, ownerPlugin)
	if err != nil {
		return pipelineCandidate{}, err
	}
	h.mu.RLock()
	priority := 0
	generation := 0
	if p := h.plugins[owner]; p != nil {
		generation = p.gen
		priority = p.discovery.Manifest.Priority
	}
	h.mu.RUnlock()
	return pipelineCandidate{instanceID: owner, pluginName: ownerPlugin, priority: priority, generation: generation}, nil
}

// instancePriority 返回实例所属 Manifest 的链位置。Proceed 的当前优先级由
// 帧的 from 身份推导，不在 Host 里缓存链路进度。
func (h *Host) instancePriority(instanceID string) int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if p := h.plugins[instanceID]; p != nil {
		return p.discovery.Manifest.Priority
	}
	return 0
}

// isRouteOwner reports whether instanceID belongs to the owning plugin of
// (capability, method). The owner is the terminal hop and has no next hop.
func (h *Host) isRouteOwner(instanceID, capability, method string) bool {
	owner := h.routeOwner(capability, method)
	return owner != "" && owner == h.pluginNameForInstance(instanceID)
}

// proceedAck is the internal control Response to host.proceed. It only
// confirms the handoff and never carries a business result.
var proceedAck = json.RawMessage(`{"accepted":true}`)

// hostProceed 把在途请求推进到下一跳。pending 键全程不变，同一个 host-N 或 fwd-N
// 从入口活到终点。旧跳迟到的帧由 handleResponse/handleEvent 的来源校验丢弃，
// 不靠换键规避。
func (h *Host) hostProceed(from string, frame *Frame) error {
	var in struct {
		CallID  string          `json:"call_id"`
		Payload json.RawMessage `json:"payload"`
	}
	if err := json.Unmarshal(frame.Payload, &in); err != nil {
		err = fmt.Errorf("bad proceed payload: %w", err)
		h.replyError(from, frame.ID, frame.Capability, frame.Method, CodeBadPayload, err.Error())
		return err
	}

	h.mu.RLock()
	current := h.pending[in.CallID]
	if current == nil || current.target != from {
		h.mu.RUnlock()
		err := fmt.Errorf("proceed call %s is not pending: %w", in.CallID, ErrMethodNotFound)
		h.replyError(from, frame.ID, frame.Capability, frame.Method, CodeMethodNotFound, err.Error())
		return err
	}
	contextID := current.contextID
	capability := current.capability
	method := current.method
	payload := in.Payload
	if len(payload) == 0 {
		payload = current.payload
	}
	payload = append(json.RawMessage(nil), payload...)
	h.mu.RUnlock()

	if h.isRouteOwner(from, capability, method) {
		err := fmt.Errorf("call %s already reached the route owner: %w", in.CallID, ErrMethodNotFound)
		h.failProceedAck(from, frame, err)
		return nil
	}

	candidate, err := h.nextHop(capability, method, contextID, h.instancePriority(from)-1)
	if err != nil {
		h.failProceedAck(from, frame, err)
		return nil
	}
	if err := h.acceptingNewCall(candidate.instanceID); err != nil {
		h.failProceedAck(from, frame, err)
		return nil
	}
	if err := h.joinExecutionContext(contextID, candidate.instanceID); err != nil {
		h.failProceedAck(from, frame, err)
		return nil
	}

	h.mu.Lock()
	if h.pending[in.CallID] != current || current.target != from {
		h.mu.Unlock()
		h.failProceedAck(from, frame, fmt.Errorf("proceed call %s is no longer pending: %w", in.CallID, ErrMethodNotFound))
		return nil
	}
	oldTarget, oldPlugin, oldGeneration := current.target, current.targetPlugin, current.targetGeneration
	oldPayload := current.payload
	current.target = candidate.instanceID
	current.targetPlugin = candidate.pluginName
	current.targetGeneration = candidate.generation
	current.payload = payload
	cancelReason := current.cancelReason
	h.mu.Unlock()

	request := &Frame{
		Version:    FrameVersion,
		ID:         in.CallID,
		Type:       FrameRequest,
		From:       h.pluginNameForInstance(from),
		ContextID:  contextID,
		Capability: capability,
		Method:     method,
		Payload:    append(json.RawMessage(nil), payload...),
		Priority:   candidate.priority,
	}
	if err := h.write(candidate.instanceID, request); err != nil {
		// Hand the request back to the Consumer so its error Response still
		// reaches the original caller.
		h.mu.Lock()
		if h.pending[in.CallID] == current {
			current.target, current.targetPlugin, current.targetGeneration = oldTarget, oldPlugin, oldGeneration
			current.payload = oldPayload
		}
		h.mu.Unlock()
		h.failProceedAck(from, frame, err)
		return err
	}
	// A cancel may have landed between the Proceed and this handoff; it must
	// follow the request to the new hop instead of dying with the old target.
	if cancelReason != "" {
		_ = h.cancelPending(in.CallID, cancelReason)
	}
	h.replyOK(from, frame.ID, frame.Capability, frame.Method, proceedAck)
	return nil
}

// failProceedAck reports a refused Proceed to the Consumer. The original
// pending stays in place, so the Consumer's error Response still completes the
// request through the normal dispatch path.
func (h *Host) failProceedAck(from string, frame *Frame, err error) {
	code := ErrorCode(err, CodeRouteFailed)
	h.replyError(from, frame.ID, frame.Capability, frame.Method, code, err.Error())
}
