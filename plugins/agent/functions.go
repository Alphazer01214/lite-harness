package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

func (p *plugin) turn(ctx context.Context, r *pluginsdk.Request, in *fromWebUI) (resp *turnResp, err error) {
	input := strings.TrimSpace(in.UserInput)
	if input == "" {
		return nil, pluginsdk.ErrCode(pluginsdk.CodeBadArguments, "user_input is required")
	}

	attachments, err := normalizeImageFiles(in.Files)
	if err != nil {
		return nil, err
	}

	turnCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	session, err := p.ensureSession(turnCtx, in, input)
	if err != nil {
		return nil, err
	}

	sessionID, model := session.SessionId, session.Model
	workspace := in.Workspace
	if strings.TrimSpace(workspace) == "" {
		workspace = session.Workspace
	}
	turnID := p.newTurnID()
	if err := p.registerTurn(sessionID, turnID, cancel); err != nil {
		return nil, err
	}
	defer p.unregisterTurn(sessionID, turnID)

	// 忙碌会话拒绝新回合后，不允许该请求改变正在执行的模型。
	model, err = p.syncSessionModel(turnCtx, sessionID, model, in.Model)
	if err != nil {
		return nil, err
	}

	// 就地回退：丢弃边界 user message 之后的事实，再以本次输入继续。
	if in.RollbackSeq > 0 {
		payload, err := json.Marshal(sessionTruncateReq{SessionId: sessionID, AfterSeq: in.RollbackSeq})
		if err != nil {
			return nil, err
		}
		if _, err := p.sdk.Call(turnCtx, "session", "truncate", payload); err != nil {
			return nil, err
		}
		p.clearPlan(sessionID)
	}

	if !in.FinalOnly {
		started, err := json.Marshal(loopStartedEvent{SessionId: sessionID, TurnId: turnID, RequestID: in.RequestID})
		if err != nil {
			return nil, err
		}
		_ = p.sdk.EmitWithID(r.ID, "loop", "started", started)
	}

	startedAt := time.Now()
	startMeta, err := json.Marshal(turnStartMeta{
		TurnId:    turnID,
		RequestID: in.RequestID,
		Workspace: workspace,
		Model:     model,
	})
	if err != nil {
		return nil, err
	}
	if _, err := p.appendFacts(turnCtx, sessionID, []sessionFact{{
		Type: factTypeTurnStart,
		Role: "host",
		Meta: startMeta,
	}}); err != nil {
		return nil, err
	}
	defer func() {
		status := "ok"
		if err != nil {
			if isCancelled(err) {
				status = "cancelled"
			} else {
				status = "error"
			}
		}
		p.finishTurn(sessionID, turnID, status, err, time.Since(startedAt))
	}()

	userMeta, err := json.Marshal(turnMessageMeta{TurnID: turnID, RequestID: in.RequestID})
	if err != nil {
		return nil, err
	}
	userSeqs, err := p.appendFacts(turnCtx, sessionID, []sessionFact{{
		Type:        factTypeMessage,
		Role:        pluginsdk.RoleUser,
		TextContent: input,
		Files:       attachments,
		Meta:        userMeta,
	}})
	if err != nil {
		return nil, err
	}

	seqs := append([]int(nil), userSeqs...)
	user := pluginsdk.ChatMessage{Role: pluginsdk.RoleUser, Text: input, Files: attachments}
	modelMessages := make([]pluginsdk.ChatMessage, 0)
	assistantCount := 0
	cfg := p.currentConfig()
	maxSteps := cfg.MaxSteps
	checkpoints := newCheckpointTracker()
	repeats := newToolCheckpoints(cfg)
	planSeq, planStep := 0, 0
	planGateUsed := false
	pendingGate := ""
	for step := 1; step <= maxSteps; step++ {
		elapsed := time.Since(startedAt)
		budget := llmBudgetMeta{
			Step:      step,
			MaxSteps:  maxSteps,
			ElapsedMS: elapsed.Milliseconds(),
		}
		checkpoint := checkpoints.next(step, maxSteps, elapsed)
		exists, seq, total, unfinished := p.planTurnProgress(sessionID, turnID)
		if exists {
			if seq != planSeq {
				planSeq = seq
				planStep = step
			}
			if checkpoint != "" {
				checkpoint = joinHints(checkpoint, planCheckpointHint(step, planStep, total, unfinished))
			}
		}
		if pendingGate != "" {
			checkpoint = joinHints(checkpoint, pendingGate)
			pendingGate = ""
		}
		budget.Checkpoint = joinHints(checkpoint, repeats.next())

		progress := loopProgressEvent{
			Step:      step,
			MaxSteps:  maxSteps,
			ElapsedMS: elapsed.Milliseconds(),
		}
		if exists {
			progress.PlanTotal = total
			progress.PlanDone = total - unfinished
		}
		if !in.FinalOnly {
			if encoded, err := json.Marshal(progress); err == nil {
				_ = p.sdk.EmitWithID(r.ID, "loop", "progress", encoded)
			}
		}

		reply, err := p.callLLM(turnCtx, r.ID, sessionID, turnID, workspace, model, user, budget, in.FinalOnly)
		if err != nil {
			return nil, err
		}
		if err := normalizeToolCalls(reply.Messages, turnID, step); err != nil {
			return nil, err
		}
		if !hasAssistantOutput(reply.Messages) {
			if _, usageErr := p.appendUsage(turnCtx, sessionID, turnID, step, reply); usageErr != nil {
				return nil, usageErr
			}
			return nil, pluginsdk.ErrCode("llm_upstream_error", "model returned no assistant content or tool calls")
		}

		toolCalls := collectToolCalls(reply.Messages)
		// 最终回答前的一次性计划门：计划里还有未完成项时，先让模型
		// 更新计划或完成工作；同一 turn 只拦截一次，避免死循环。
		// 在写消息之前检查，避免被拦截的草稿进入历史和子代理结果。
		if len(toolCalls) == 0 && !planGateUsed && step < maxSteps {
			if exists, _, total, unfinished := p.planTurnProgress(sessionID, turnID); exists && unfinished > 0 {
				usageSeqs, err := p.appendUsage(turnCtx, sessionID, turnID, step, reply)
				if err != nil {
					return nil, err
				}
				seqs = append(seqs, usageSeqs...)
				planGateUsed = true
				// 被计划门拦截的模型步没有工具调用，打断连续重复步骤。
				repeats.steps.count = 0
				pendingGate = fmt.Sprintf(
					"final answer blocked: the plan still has %d of %d items unfinished; check the results, complete what remains or explain specific blockers, and keep the plan accurate",
					unfinished, total)
				continue
			}
		}

		messageMeta, metaErr := json.Marshal(turnMessageMeta{
			TurnID:    turnID,
			RequestID: in.RequestID,
			Step:      step,
		})
		if metaErr != nil {
			return nil, metaErr
		}
		assistantSeqs, err := p.appendMessages(turnCtx, sessionID, reply.Messages, messageMeta)
		if err != nil {
			return nil, err
		}
		seqs = append(seqs, assistantSeqs...)
		usageSeqs, err := p.appendUsage(turnCtx, sessionID, turnID, step, reply)
		if err != nil {
			return nil, err
		}
		seqs = append(seqs, usageSeqs...)
		if in.FinalOnly || in.CompactResult {
			// All steps remain in the session log. Retain only the final answer.
			for _, m := range reply.Messages {
				if m.Role == pluginsdk.RoleAssistant {
					assistantCount++
				}
			}
			if len(toolCalls) == 0 {
				modelMessages = compactAnswer(reply.Messages, in.FinalOnly)
			}
		} else {
			modelMessages = append(modelMessages, reply.Messages...)
		}

		if len(toolCalls) == 0 {
			return &turnResp{
				SessionId:      sessionID,
				Model:          reply.Model,
				Messages:       modelMessages,
				AssistantCount: assistantCount,
				Seqs:           seqs,
			}, nil
		}
		if step == maxSteps {
			return nil, pluginsdk.ErrCode(
				codeMaxStepsExceeded,
				fmt.Sprintf("agent reached max_steps=%d before the tool loop completed", maxSteps),
			)
		}

		resultSeqs, execErr := p.executeToolCalls(turnCtx, sessionID, workspace, toolCalls, repeats)
		seqs = append(seqs, resultSeqs...)
		if execErr != nil {
			return nil, execErr
		}
	}

	return nil, pluginsdk.ErrCode(
		codeMaxStepsExceeded,
		fmt.Sprintf("agent reached max_steps=%d before the tool loop completed", maxSteps),
	)
}

func (p *plugin) ensureSession(ctx context.Context, in *fromWebUI, input string) (sessionMeta, error) {
	id := strings.TrimSpace(in.SessionId)
	if id != "" {
		payload, err := json.Marshal(sessionInfoReq{SessionId: id})
		if err != nil {
			return sessionMeta{}, err
		}
		raw, err := p.sdk.Call(ctx, "session", "info", payload)
		if err == nil {
			var info sessionInfoResp
			if err := json.Unmarshal(raw, &info); err != nil {
				return sessionMeta{}, err
			}
			return info.sessionMeta, nil
		}
		if pluginsdk.Code(err) != codeSessionNotFound || in.RollbackSeq > 0 {
			return sessionMeta{}, err
		}
	}

	if in.RollbackSeq > 0 {
		return sessionMeta{}, pluginsdk.ErrCode(pluginsdk.CodeBadArguments, "rollback requires an existing session")
	}
	payload, err := json.Marshal(sessionCreateReq{
		Title:     titleFromInput(input),
		Workspace: in.Workspace,
		Origin:    "agent",
		Model:     strings.TrimSpace(in.Model),
	})
	if err != nil {
		return sessionMeta{}, err
	}
	raw, err := p.sdk.Call(ctx, "session", "create", payload)
	if err != nil {
		return sessionMeta{}, err
	}
	var meta sessionMeta
	if err := json.Unmarshal(raw, &meta); err != nil {
		return sessionMeta{}, err
	}
	return meta, nil
}

// syncSessionModel 实现会话内切换模型：请求里带了不同模型时写回 session meta，
// 之后的 turn、prompter 装配与 compact 都跟随新模型。
func (p *plugin) syncSessionModel(ctx context.Context, sessionID, metaModel, requestModel string) (string, error) {
	requested := strings.TrimSpace(requestModel)
	meta := strings.TrimSpace(metaModel)
	if requested == "" || requested == meta {
		if meta != "" {
			return meta, nil
		}
		return requested, nil
	}
	payload, err := json.Marshal(sessionUpdateReq{SessionId: sessionID, Model: &requested})
	if err != nil {
		return "", err
	}
	if _, err := p.sdk.Call(ctx, "session", "update", payload); err != nil {
		return "", err
	}
	return requested, nil
}

func (p *plugin) appendFacts(ctx context.Context, sessionID string, facts []sessionFact) ([]int, error) {
	payload, err := json.Marshal(sessionAppendReq{SessionId: sessionID, Facts: facts})
	if err != nil {
		return nil, err
	}
	raw, err := p.sdk.Call(ctx, "session", "append", payload)
	if err != nil {
		return nil, err
	}
	var out sessionAppendResp
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out.Seqs, nil
}

func compactAnswer(messages []pluginsdk.ChatMessage, finalOnly bool) []pluginsdk.ChatMessage {
	for i := len(messages) - 1; i >= 0; i-- {
		m := messages[i]
		if finalOnly {
			// Delegates accept only a completed last message.
			if m.Role != pluginsdk.RoleAssistant || len(m.ToolCalls) > 0 {
				return nil
			}
			return []pluginsdk.ChatMessage{{Role: m.Role, Text: m.Text}}
		}
		if m.Role == pluginsdk.RoleAssistant && (m.Text != "" || m.Reasoning != "") {
			return []pluginsdk.ChatMessage{{Role: m.Role, Text: m.Text, Reasoning: m.Reasoning}}
		}
	}
	return nil
}

func (p *plugin) callLLM(
	ctx context.Context,
	callerID, sessionID, turnID, workspace, model string,
	user pluginsdk.ChatMessage, budget llmBudgetMeta, finalOnly bool,
) (*llmStreamResp, error) {
	messages, err := p.baseMessages(ctx, sessionID, user)
	if err != nil {
		return nil, err
	}
	var tools []pluginsdk.Tool
	if budget.Step < budget.MaxSteps {
		tools, err = p.baseTools(ctx)
		if err != nil {
			return nil, err
		}
	}
	payload, err := json.Marshal(llmStreamReq{
		Model:    model,
		Messages: messages,
		Tools:    tools,
		Meta: llmStreamMeta{
			FinalOnly: finalOnly,
			SessionId: sessionID,
			TurnId:    turnID,
			Workspace: workspace,
			Model:     model,
			Budget:    &budget,
		},
	})
	if err != nil {
		return nil, err
	}
	var callback func(*pluginsdk.Event)
	if !finalOnly {
		callback = func(ev *pluginsdk.Event) {
			if ev.Method != "chunk" {
				return
			}
			_ = p.sdk.EmitWithID(callerID, "loop", "chunk", ev.Payload)
		}
	}
	raw, err := p.sdk.CallWithCallback(ctx, "llm", "stream", payload, callback)
	if err != nil {
		return nil, err
	}
	var out llmStreamResp
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func joinHints(parts ...string) string {
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return strings.Join(out, "; ")
}

const checkpointStepInterval = 10

var checkpointTimeouts = []time.Duration{10 * time.Minute, 20 * time.Minute, 30 * time.Minute}

// checkpointTracker 生成软预算检查点：只产出简短的触发原因，
// 具体提示措辞由 prompter 决定，agent 不感知 prompt 结构。
type checkpointTracker struct {
	seen map[string]bool
}

func newCheckpointTracker() *checkpointTracker {
	return &checkpointTracker{seen: make(map[string]bool)}
}

func (c *checkpointTracker) next(step, maxSteps int, elapsed time.Duration) string {
	reasons := make([]string, 0, 2)
	if step > 0 {
		if step%checkpointStepInterval == 0 {
			reasons = append(reasons, fmt.Sprintf("step %d/%d", step, maxSteps))
		}
		if maxSteps > 0 {
			if step*2 >= maxSteps && !c.seen["p50"] {
				c.seen["p50"] = true
				reasons = append(reasons, "half of the step budget is used")
			}
			if step*10 >= maxSteps*9 && !c.seen["p90"] {
				c.seen["p90"] = true
				reasons = append(reasons, "90% of the step budget is used")
			}
			if remaining := maxSteps - step; remaining >= 0 && remaining <= 3 && !c.seen["final"] {
				c.seen["final"] = true
				reasons = append(reasons, fmt.Sprintf("final approach: %d step(s) left", remaining))
			}
		}
	}
	for i := len(checkpointTimeouts) - 1; i >= 0; i-- {
		if elapsed < checkpointTimeouts[i] {
			continue
		}
		if !c.seen[fmt.Sprintf("time-%d", i)] {
			for j := 0; j <= i; j++ {
				c.seen[fmt.Sprintf("time-%d", j)] = true
			}
			reasons = append(reasons, fmt.Sprintf("%d+ minutes elapsed", int(checkpointTimeouts[i].Minutes())))
		}
		break
	}
	return strings.Join(reasons, "; ")
}

func (p *plugin) appendUsage(
	ctx context.Context,
	sessionID, turnID string,
	step int,
	reply *llmStreamResp,
) ([]int, error) {
	if reply == nil || reply.Usage == nil {
		return nil, nil
	}
	meta, err := json.Marshal(usageMeta{
		TurnId:           turnID,
		Step:             step,
		Model:            reply.Model,
		PromptTokens:     reply.Usage.PromptTokens,
		CompletionTokens: reply.Usage.CompletionTokens,
		TotalTokens:      reply.Usage.TotalTokens,
		CachedTokens:     reply.Usage.CachedTokens,
	})
	if err != nil {
		return nil, err
	}
	return p.appendFacts(ctx, sessionID, []sessionFact{{
		Type: factTypeUsage,
		Role: "host",
		Meta: meta,
	}})
}

func normalizeToolCalls(messages []pluginsdk.ChatMessage, turnID string, step int) error {
	seen := make(map[string]struct{})
	for messageIndex := range messages {
		for callIndex := range messages[messageIndex].ToolCalls {
			call := &messages[messageIndex].ToolCalls[callIndex]
			call.ID = strings.TrimSpace(call.ID)
			if call.ID == "" {
				call.ID = fmt.Sprintf("%s-tool-%d-%d", turnID, step, len(seen)+1)
			}
			if _, exists := seen[call.ID]; exists {
				return pluginsdk.ErrCode(codeToolCallInvalid, "duplicate tool call id: "+call.ID)
			}
			seen[call.ID] = struct{}{}
			call.Type = strings.TrimSpace(call.Type)
			if call.Type == "" {
				call.Type = "function"
			}
			call.FunctionCall.Name = strings.TrimSpace(call.FunctionCall.Name)
			if call.FunctionCall.Name == "" {
				return pluginsdk.ErrCode(codeToolCallInvalid, "tool call function name is required")
			}
			arguments := bytes.TrimSpace(call.FunctionCall.Arguments)
			if len(arguments) == 0 || bytes.Equal(arguments, []byte("null")) {
				arguments = json.RawMessage(`{}`)
			}
			if bytes.Equal(arguments[:1], []byte(`"`)) {
				var encoded string
				if err := json.Unmarshal(arguments, &encoded); err != nil {
					return pluginsdk.ErrCode(codeToolCallInvalid, "tool call arguments must be a JSON object")
				}
				arguments = json.RawMessage(encoded)
			}
			var object map[string]json.RawMessage
			if err := json.Unmarshal(arguments, &object); err != nil || object == nil {
				return pluginsdk.ErrCode(codeToolCallInvalid, "tool call arguments must be a JSON object")
			}
			call.FunctionCall.Arguments = arguments
		}
	}
	return nil
}

func hasAssistantOutput(messages []pluginsdk.ChatMessage) bool {
	for _, m := range messages {
		if m.Role == pluginsdk.RoleAssistant && (strings.TrimSpace(m.Text) != "" || len(m.ToolCalls) > 0 || len(m.Files) > 0) {
			return true
		}
	}
	return false
}

func collectToolCalls(messages []pluginsdk.ChatMessage) []pluginsdk.ToolCall {
	var calls []pluginsdk.ToolCall
	for _, message := range messages {
		calls = append(calls, message.ToolCalls...)
	}
	return calls
}

type toolExecutor func(context.Context, pluginsdk.ToolCall) (sessionFact, error)

// planToolBatches keeps the model's order. Consecutive parallel-safe calls form
// one batch; every unsafe call is a barrier and runs alone.
func planToolBatches(calls []pluginsdk.ToolCall, safe map[string]bool) [][]pluginsdk.ToolCall {
	batches := make([][]pluginsdk.ToolCall, 0, len(calls))
	run := make([]pluginsdk.ToolCall, 0, len(calls))
	flush := func() {
		if len(run) == 0 {
			return
		}
		batches = append(batches, run)
		run = nil
	}
	for _, call := range calls {
		if safe[call.FunctionCall.Name] {
			run = append(run, call)
			continue
		}
		flush()
		batches = append(batches, []pluginsdk.ToolCall{call})
	}
	flush()
	return batches
}

func (p *plugin) executeToolCalls(
	ctx context.Context,
	sessionID, workspace string,
	calls []pluginsdk.ToolCall,
	repeats *toolCheckpoints,
) ([]int, error) {
	cfg := p.currentConfig()
	var safe map[string]bool
	if cfg.parallelEnabled() {
		safe = cfg.safeToolSet()
	}
	execute := func(callCtx context.Context, call pluginsdk.ToolCall) (sessionFact, error) {
		return p.executeToolCall(callCtx, sessionID, workspace, call)
	}
	var seqs []int
	for _, batch := range planToolBatches(calls, safe) {
		if ctx.Err() != nil {
			return seqs, batchContextError(ctx)
		}
		facts, execErr := runToolBatch(ctx, batch, cfg.MaxParallelTools, execute)
		if len(facts) > 0 {
			// 取消只停止后续执行，已经返回的结果仍需按顺序保存。
			saved, err := p.persistToolResults(ctx, sessionID, facts)
			seqs = append(seqs, saved...)
			if err != nil {
				return seqs, err
			}
		}
		if execErr != nil {
			return seqs, execErr
		}
		repeats.observe(batch, facts)
	}
	repeats.finishStep()
	return seqs, nil
}

func (p *plugin) persistToolResults(ctx context.Context, sessionID string, facts []sessionFact) ([]int, error) {
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	// 分开提交，避免并行返回多张截图或长文本时合并超过 Frame 上限。
	var seqs []int
	for i := range facts {
		saved, err := p.appendFacts(saveCtx, sessionID, facts[i:i+1])
		if err != nil {
			return seqs, err
		}
		seqs = append(seqs, saved...)
	}
	return seqs, nil
}

// runToolBatch executes one contiguous safe batch with bounded concurrency.
// Results stay in call order even when completion order differs.
func runToolBatch(
	ctx context.Context,
	calls []pluginsdk.ToolCall,
	limit int,
	execute toolExecutor,
) ([]sessionFact, error) {
	if limit < 1 {
		limit = 1
	}
	if ctx.Err() != nil {
		return nil, batchContextError(ctx)
	}
	if len(calls) == 1 {
		fact, err := execute(ctx, calls[0])
		if err != nil {
			return nil, err
		}
		return []sessionFact{fact}, nil
	}
	batchCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	facts := make([]sessionFact, len(calls))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range min(limit, len(calls)) {
		wg.Go(func() {
			for i := range jobs {
				if batchCtx.Err() != nil {
					return
				}
				fact, err := execute(batchCtx, calls[i])
				if err != nil {
					cancel(err)
					return
				}
				facts[i] = fact
			}
		})
	}
dispatch:
	for i := range calls {
		select {
		case jobs <- i:
		case <-batchCtx.Done():
			break dispatch
		}
	}
	close(jobs)
	wg.Wait()
	if ctx.Err() != nil {
		return compactToolFacts(facts), batchContextError(ctx)
	}
	if err := context.Cause(batchCtx); err != nil {
		return compactToolFacts(facts), err
	}
	return facts, nil
}

func compactToolFacts(facts []sessionFact) []sessionFact {
	out := make([]sessionFact, 0, len(facts))
	for _, fact := range facts {
		if fact.ToolCallID == "" {
			continue
		}
		out = append(out, fact)
	}
	return out
}

func batchContextError(ctx context.Context) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return pluginsdk.ErrCode(pluginsdk.CodeCallDeadlineExceeded, "call deadline exceeded")
	}
	return pluginsdk.ErrCode(pluginsdk.CodeCallCancelled, "call cancelled")
}

func (p *plugin) executeToolCall(
	ctx context.Context,
	sessionID, workspace string,
	call pluginsdk.ToolCall,
) (sessionFact, error) {
	// Delegation owns a separate budget. Never hold a tool slot while
	// waiting for a child that needs that same pool to make progress.
	if call.FunctionCall.Name != "subagent" {
		release, err := p.toolSlots.Acquire(ctx, "tools", p.currentConfig().concurrentTools())
		if err != nil {
			return sessionFact{}, err
		}
		defer release()
	}
	payload, err := json.Marshal(toolCallReq{
		Name:      call.FunctionCall.Name,
		Arguments: call.FunctionCall.Arguments,
		SessionID: sessionID,
		Workspace: workspace,
		CallID:    call.ID,
	})
	if err != nil {
		return sessionFact{}, err
	}
	raw, err := p.sdk.Call(ctx, "tool", "call", payload)
	if err != nil {
		if isCancelled(err) || pluginsdk.Code(err) == pluginsdk.CodeCallDeadlineExceeded {
			return sessionFact{}, err
		}
		return toolErrorFact(call.ID, err), nil
	}

	var result toolCallResp
	if err := json.Unmarshal(raw, &result); err != nil {
		return toolErrorFact(call.ID, err), nil
	}
	content := strings.TrimSpace(result.Content)
	if content == "" {
		content = "(no output)"
	}
	return sessionFact{
		Type:        factTypeMessage,
		Role:        pluginsdk.RoleTool,
		TextContent: content,
		Files:       normalizeToolResultFiles(result.Files),
		ToolCallID:  call.ID,
		Meta:        toolResultMeta(result),
	}, nil
}

const (
	maxToolResultFiles      = 4
	maxToolResultImageBytes = 5 << 20
)

// normalizeToolResultFiles keeps tool-produced images that the session store
// and LLM request path can carry. Invalid or oversized entries are dropped.
func normalizeToolResultFiles(files []pluginsdk.File) []pluginsdk.File {
	if len(files) == 0 {
		return nil
	}
	out := make([]pluginsdk.File, 0, len(files))
	for _, file := range files {
		if len(out) >= maxToolResultFiles {
			break
		}
		mime := strings.ToLower(strings.TrimSpace(file.Mime))
		if !strings.HasPrefix(mime, "image/") {
			continue
		}
		if len(file.Data) == 0 && strings.TrimSpace(file.URL) == "" {
			continue
		}
		if len(file.Data) > maxToolResultImageBytes {
			continue
		}
		out = append(out, file)
	}
	return out
}

func toolResultMeta(result toolCallResp) json.RawMessage {
	meta := map[string]json.RawMessage{}
	if len(bytes.TrimSpace(result.Meta)) > 0 {
		var extra map[string]json.RawMessage
		if err := json.Unmarshal(result.Meta, &extra); err == nil {
			for key, value := range extra {
				meta[key] = value
			}
		}
	}
	meta["is_error"], _ = json.Marshal(result.IsError)
	meta["truncated"], _ = json.Marshal(result.Truncated)
	encoded, err := json.Marshal(meta)
	if err != nil {
		return result.Meta
	}
	return encoded
}

func toolErrorFact(callID string, err error) sessionFact {
	code := pluginsdk.Code(err)
	if code == "" {
		code = pluginsdk.CodeHandlerError
	}
	meta, _ := json.Marshal(map[string]any{"error_code": code, "is_error": true, "truncated": false})
	return sessionFact{
		Type:        factTypeMessage,
		Role:        pluginsdk.RoleTool,
		TextContent: fmt.Sprintf("tool_error[%s]: %s", code, err.Error()),
		ToolCallID:  callID,
		Meta:        meta,
	}
}

func (p *plugin) appendMessages(ctx context.Context, sessionID string, messages []pluginsdk.ChatMessage, meta json.RawMessage) ([]int, error) {
	if len(messages) == 0 {
		return nil, nil
	}
	facts := make([]sessionFact, 0, len(messages))
	for _, m := range messages {
		facts = append(facts, sessionFact{
			Type:        factTypeMessage,
			Role:        m.Role,
			TextContent: m.Text,
			Reasoning:   m.Reasoning,
			Files:       m.Files,
			ToolCalls:   m.ToolCalls,
			ToolCallID:  m.ToolCallID,
			Meta:        meta,
		})
	}
	return p.appendFacts(ctx, sessionID, facts)
}

func (p *plugin) cancel(ctx context.Context, req *cancelReq) (*cancelResp, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	sessionID := strings.TrimSpace(req.SessionId)
	if sessionID == "" {
		return nil, pluginsdk.ErrCode(pluginsdk.CodeBadArguments, "session_id is required")
	}
	p.mu.Lock()
	turn := p.turns[sessionID]
	p.mu.Unlock()
	if turn == nil {
		return &cancelResp{SessionId: sessionID, Cancelled: false}, nil
	}
	turn.cancel()
	return &cancelResp{SessionId: sessionID, Cancelled: true}, nil
}

func (p *plugin) newTurnID() string {
	return fmt.Sprintf("t-%d-%d", time.Now().UnixMilli(), p.seq.Add(1))
}

func (p *plugin) registerTurn(sessionID, turnID string, cancel context.CancelFunc) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.turns[sessionID] != nil {
		return pluginsdk.ErrCode(codeTurnBusy, "a turn is already running for session "+sessionID)
	}
	p.turns[sessionID] = &activeTurn{id: turnID, cancel: cancel}
	return nil
}

func (p *plugin) unregisterTurn(sessionID, turnID string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if turn := p.turns[sessionID]; turn != nil && turn.id == turnID {
		delete(p.turns, sessionID)
	}
}

func (p *plugin) finishTurn(sessionID, turnID, status string, cause error, elapsed time.Duration) {
	meta := turnEndMeta{TurnId: turnID, Status: status, DurationMs: elapsed.Milliseconds()}
	if cause != nil {
		meta.Error = cause.Error()
		meta.ErrorCode = pluginsdk.Code(cause)
	}
	raw, err := json.Marshal(meta)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := p.appendFacts(ctx, sessionID, []sessionFact{{
		Type: factTypeTurnEnd,
		Role: "host",
		Meta: raw,
	}}); err != nil {
		fmt.Fprintf(os.Stderr, "agent: failed to persist turn_end for %s/%s: %v\n", sessionID, turnID, err)
	}
}

func isCancelled(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) {
		return true
	}
	return pluginsdk.Code(err) == pluginsdk.CodeCallCancelled
}

// maxImageBytes 限制单张附件体积；base64 会同时进入会话 JSONL 与 LLM 请求体。
const maxImageBytes = 5 << 20

// normalizeImageFiles 校验附件：仅图片、必须有 data 或 url、单张不超上限。
func normalizeImageFiles(files []pluginsdk.File) ([]pluginsdk.File, error) {
	if len(files) == 0 {
		return nil, nil
	}
	out := make([]pluginsdk.File, 0, len(files))
	for _, f := range files {
		mime := strings.ToLower(strings.TrimSpace(f.Mime))
		if !strings.HasPrefix(mime, "image/") {
			return nil, pluginsdk.ErrCode(pluginsdk.CodeBadArguments,
				fmt.Sprintf("attachment %q is not an image (mime %q)", f.Name, f.Mime))
		}
		if len(f.Data) == 0 && strings.TrimSpace(f.URL) == "" {
			return nil, pluginsdk.ErrCode(pluginsdk.CodeBadArguments,
				fmt.Sprintf("attachment %q carries neither data nor url", f.Name))
		}
		if len(f.Data) > maxImageBytes {
			return nil, pluginsdk.ErrCode(pluginsdk.CodeBadArguments,
				fmt.Sprintf("attachment %q exceeds %d bytes", f.Name, maxImageBytes))
		}
		out = append(out, f)
	}
	return out, nil
}

func titleFromInput(input string) string {
	compact := strings.Join(strings.Fields(input), " ")
	if compact == "" {
		return "New Session"
	}
	runes := []rune(compact)
	if len(runes) > 30 {
		return string(runes[:30]) + "…"
	}
	return compact
}
