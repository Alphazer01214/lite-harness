package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

const (
	codeLLMUpstreamError     = "llm_upstream_error"
	codeLLMTimeout           = "llm_timeout"
	codeLLMOutputLimit       = "llm_output_limit_exceeded"
	codeLLMVisionUnsupported = "llm_vision_unsupported"
)

var errResponseTooLarge = errors.New("llm response exceeds max_response_bytes")
var errTokenLimit = errors.New("model stopped at the output token limit")

type idleReader struct {
	reader io.Reader
	touch  func()
}

func (r idleReader) Read(p []byte) (int, error) {
	r.touch()
	return r.reader.Read(p)
}

type cappedReader struct {
	reader    io.Reader
	remaining int64
}

func (r *cappedReader) Read(p []byte) (int, error) {
	if r.remaining <= 0 {
		var probe [1]byte
		n, err := r.reader.Read(probe[:])
		if n > 0 {
			return 0, errResponseTooLarge
		}
		return 0, err
	}
	if int64(len(p)) > r.remaining {
		p = p[:r.remaining]
	}
	n, err := r.reader.Read(p)
	r.remaining -= int64(n)
	return n, err
}

func (p *plugin) stream(ctx context.Context, req *pluginsdk.Request, in *streamReq) (*streamResp, error) {
	if len(in.Messages) == 0 {
		return nil, pluginsdk.ErrCode(pluginsdk.CodeBadArguments, "messages is required")
	}
	cfg := p.snapshotConfig()
	model, provider, err := cfg.model(in.Model)
	if err != nil {
		return nil, err
	}
	endpoint := strings.TrimRight(provider.BaseURL, "/")
	release, err := p.slots.Acquire(ctx, endpoint, positiveOrDefault(cfg.MaxConcurrentRequests, defaultConcurrentRequests))
	if err != nil {
		return nil, err
	}
	defer release()
	messages := in.Messages
	if !model.Capabilities.Vision {
		// Tool results may carry screenshots. Drop them so a non-vision model
		// can continue the turn; explicit user attachments still fail loudly.
		messages = stripToolImages(messages)
		if messagesHaveFiles(messages) {
			return nil, pluginsdk.ErrCode(codeLLMVisionUnsupported,
				fmt.Sprintf("model %s does not support image input", model.ID))
		}
	}

	thinkingEffort := strings.TrimSpace(in.ThinkingEffort)
	if thinkingEffort == "" {
		thinkingEffort = strings.TrimSpace(in.ReasoningEffort)
	}
	if thinkingEffort == "" {
		thinkingEffort = strings.TrimSpace(model.ThinkingEffort)
	}
	body, err := json.Marshal(buildChatRequest(model.ID, messages, in.Tools, model.MaxTokens, thinkingEffort))
	if err != nil {
		return nil, err
	}

	requestTimeout := cfg.requestTimeout()
	if in.RequestTimeoutMS > 0 {
		requestTimeout = time.Duration(in.RequestTimeoutMS) * time.Millisecond
	}
	idleTimeout := cfg.streamIdleTimeout()
	if in.StreamIdleTimeoutMS > 0 {
		idleTimeout = time.Duration(in.StreamIdleTimeoutMS) * time.Millisecond
	}

	streamCtx, streamCancel := context.WithCancel(ctx)
	defer streamCancel()
	totalCtx, totalCancel := context.WithTimeout(streamCtx, requestTimeout)
	defer totalCancel()

	var idleExpired atomic.Bool
	idleTimer := time.AfterFunc(idleTimeout, func() {
		idleExpired.Store(true)
		streamCancel()
	})
	defer idleTimer.Stop()
	touch := func() { idleTimer.Reset(idleTimeout) }

	url := endpoint + "/chat/completions"
	httpReq, err := http.NewRequestWithContext(totalCtx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")
	if provider.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+provider.APIKey)
	}

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return nil, p.streamFailure(ctx, totalCtx, &idleExpired, url, err, idleTimeout)
	}
	defer resp.Body.Close()
	touch()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		if trimmed := strings.TrimSpace(string(detail)); trimmed != "" {
			fmt.Fprintf(os.Stderr, "llm-openai: upstream %d: %s\n", resp.StatusCode, trimmed)
		}
		return nil, pluginsdk.ErrCode(codeLLMUpstreamError,
			fmt.Sprintf("model endpoint returned HTTP %d", resp.StatusCode))
	}

	reader := io.Reader(idleReader{reader: resp.Body, touch: touch})
	reader = &cappedReader{reader: reader, remaining: cfg.maxResponseBytes()}

	var text, reasoning strings.Builder
	var pendingThinking, pendingContent strings.Builder
	flush := func() error {
		if pendingThinking.Len() > 0 {
			payload, _ := json.Marshal(chunkEvent{Channel: "thinking", Delta: pendingThinking.String()})
			pendingThinking.Reset()
			if err := p.sdk.EmitWithID(req.ID, "llm", "chunk", payload); err != nil {
				return err
			}
		}
		if pendingContent.Len() > 0 {
			payload, _ := json.Marshal(chunkEvent{Channel: "content", Delta: pendingContent.String()})
			pendingContent.Reset()
			if err := p.sdk.EmitWithID(req.ID, "llm", "chunk", payload); err != nil {
				return err
			}
		}
		return nil
	}
	// Coalescing deltas keeps the transport and the browser reactive loop from
	// running once per token; ordering inside a channel is preserved.
	lastFlush := time.Now()
	toolCalls, usage, err := readSSE(reader, func(channel, delta string) error {
		if channel == "thinking" {
			reasoning.WriteString(delta)
			if !in.Meta.FinalOnly {
				pendingThinking.WriteString(delta)
			}
		} else {
			text.WriteString(delta)
			if !in.Meta.FinalOnly {
				pendingContent.WriteString(delta)
			}
		}
		if in.Meta.FinalOnly || time.Since(lastFlush) < 25*time.Millisecond {
			return nil
		}
		lastFlush = time.Now()
		return flush()
	})
	if err == nil {
		err = flush()
	}
	if err != nil {
		return nil, p.streamFailure(ctx, totalCtx, &idleExpired, url, err, idleTimeout)
	}

	out := &streamResp{
		Model: model.ID,
		Messages: []pluginsdk.ChatMessage{{
			Role:      pluginsdk.RoleAssistant,
			Text:      text.String(),
			Reasoning: reasoning.String(),
			ToolCalls: toolCalls,
		}},
	}
	if !usage.empty() {
		out.Usage = &usage
	}
	return out, nil
}

func (p *plugin) streamFailure(
	parent, total context.Context,
	idleExpired *atomic.Bool,
	url string,
	err error,
	idleTimeout time.Duration,
) error {
	if err := parent.Err(); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return pluginsdk.ErrCode(codeLLMTimeout, "model request timed out")
		}
		return err
	}
	if idleExpired.Load() {
		return pluginsdk.ErrCode(codeLLMTimeout,
			fmt.Sprintf("model stream idle for %s", idleTimeout))
	}
	if total.Err() != nil {
		return pluginsdk.ErrCode(codeLLMTimeout, "model request timed out")
	}
	if errors.Is(err, errResponseTooLarge) {
		return pluginsdk.ErrCode(codeLLMOutputLimit, "model response exceeded max_response_bytes")
	}
	if errors.Is(err, errTokenLimit) {
		return pluginsdk.ErrCode(codeLLMOutputLimit, errTokenLimit.Error())
	}
	fmt.Fprintf(os.Stderr, "llm-openai: %s: %v\n", url, err)
	return pluginsdk.ErrCode(codeLLMUpstreamError, "model endpoint request failed")
}

// buildChatRequest 的最后一个参数兼容旧四参数调用；非空时下发
// OpenAI-compatible 的 reasoning_effort，空值不携带该字段。
func buildChatRequest(model string, messages []pluginsdk.ChatMessage, tools []pluginsdk.Tool, maxTokens int, thinkingEfforts ...string) chatRequest {
	thinkingEffort := ""
	if len(thinkingEfforts) > 0 {
		thinkingEffort = strings.TrimSpace(thinkingEfforts[0])
	}
	outTools := make([]wireTool, 0, len(tools))
	for _, tool := range tools {
		outTools = append(outTools, wireTool{
			Type:     "function",
			Function: tool,
		})
	}
	return chatRequest{
		Model:           model,
		Stream:          true,
		StreamOptions:   &streamOptions{IncludeUsage: true},
		MaxTokens:       maxTokens,
		ReasoningEffort: thinkingEffort,
		Messages:        wireMessages(messages),
		Tools:           outTools,
	}
}

func readSSE(r io.Reader, onDelta func(channel, delta string) error) ([]pluginsdk.ToolCall, usage, error) {
	// OpenAI sends the usage chunk last, with empty choices.
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	calls := make(map[int]*toolCallAccumulator)
	order := make([]int, 0)
	var lastUsage usage
	complete := false
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			complete = true
			break
		}
		if data == "" {
			continue
		}
		var chunk chatChunk
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			return nil, usage{}, fmt.Errorf("invalid model stream chunk: %w", err)
		}
		if chunk.Error != nil {
			return nil, usage{}, fmt.Errorf("llm stream error: %s", chunk.Error.Message)
		}
		if !chunk.Usage.empty() {
			lastUsage = chunk.Usage.usage
			if cached := chunk.Usage.PromptTokensDetails.CachedTokens; cached != nil {
				lastUsage.CachedTokens = cached
			} else if cached := chunk.Usage.PromptCacheHitTokens; cached != nil {
				lastUsage.CachedTokens = cached
			}
			if cached := lastUsage.CachedTokens; cached != nil && (*cached < 0 || *cached > lastUsage.PromptTokens) {
				lastUsage.CachedTokens = nil
			}
			if lastUsage.TotalTokens == 0 {
				lastUsage.TotalTokens = lastUsage.PromptTokens + lastUsage.CompletionTokens
			}
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		switch chunk.Choices[0].FinishReason {
		case "length", "max_tokens":
			return nil, usage{}, errTokenLimit
		case "content_filter", "error":
			return nil, usage{}, fmt.Errorf("model stream ended with %s", chunk.Choices[0].FinishReason)
		case "stop", "tool_calls", "function_call":
			// Some compatible endpoints close after the finish reason. Still read trailing usage.
			complete = true
		}
		delta := chunk.Choices[0].Delta
		reasoning := delta.ReasoningContent
		if reasoning == "" {
			reasoning = delta.Reasoning
		}
		if reasoning != "" {
			if err := onDelta("thinking", reasoning); err != nil {
				return nil, usage{}, err
			}
		}
		if delta.Content != "" {
			if err := onDelta("content", delta.Content); err != nil {
				return nil, usage{}, err
			}
		}
		for _, item := range delta.ToolCalls {
			index := len(calls)
			if item.Index != nil {
				index = *item.Index
			}
			call := calls[index]
			if call == nil {
				call = &toolCallAccumulator{index: index}
				calls[index] = call
				order = append(order, index)
			}
			if item.ID != "" {
				call.id = item.ID
			}
			if item.Type != "" {
				call.kind = item.Type
			}
			if item.Function.Name != "" {
				call.name = item.Function.Name
			}
			call.arguments.WriteString(item.Function.Arguments)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, usage{}, err
	}
	if !complete {
		return nil, usage{}, io.ErrUnexpectedEOF
	}
	toolCalls, err := finalizeToolCalls(calls, order)
	if err != nil {
		return nil, usage{}, err
	}
	return toolCalls, lastUsage, nil
}

func finalizeToolCalls(calls map[int]*toolCallAccumulator, order []int) ([]pluginsdk.ToolCall, error) {
	sort.Ints(order)
	out := make([]pluginsdk.ToolCall, 0, len(calls))
	for _, index := range order {
		call := calls[index]
		if call == nil {
			continue
		}
		if strings.TrimSpace(call.name) == "" {
			return nil, fmt.Errorf("llm tool call %d has no function name", index)
		}
		rawArguments := strings.TrimSpace(call.arguments.String())
		if rawArguments == "" {
			rawArguments = "{}"
		}
		var object map[string]json.RawMessage
		if err := json.Unmarshal([]byte(rawArguments), &object); err != nil || object == nil {
			return nil, fmt.Errorf("llm tool call %s has invalid arguments: %s", call.id, rawArguments)
		}
		kind := call.kind
		if kind == "" {
			kind = "function"
		}
		id := call.id
		if id == "" {
			id = fmt.Sprintf("call-%d", index+1)
		}
		out = append(out, pluginsdk.ToolCall{
			Index: intPointer(index),
			ID:    id,
			Type:  kind,
			FunctionCall: pluginsdk.FunctionCall{
				Name:      call.name,
				Arguments: json.RawMessage(rawArguments),
			},
		})
	}
	return out, nil
}

func intPointer(value int) *int {
	return &value
}

func wireMessages(in []pluginsdk.ChatMessage) []wireMessage {
	out := make([]wireMessage, 0, len(in))
	for _, m := range in {
		message := wireMessage{
			Role:       m.Role,
			Content:    wireContent(m),
			ToolCallID: m.ToolCallID,
		}
		for _, call := range m.ToolCalls {
			arguments := toolArgumentsText(call.FunctionCall.Arguments)
			if arguments == "" {
				arguments = "{}"
			}
			kind := call.Type
			if kind == "" {
				kind = "function"
			}
			message.ToolCalls = append(message.ToolCalls, wireToolCall{
				ID:   call.ID,
				Type: kind,
				Function: wireFunctionCall{
					Name:      call.FunctionCall.Name,
					Arguments: arguments,
				},
			})
		}
		out = append(out, message)
	}
	return out
}

// wireContent 纯文本消息保持 string content；带附件时展开为
// text + image_url 的多模态 parts（vision 校验已在 stream 入口完成）。
func wireContent(m pluginsdk.ChatMessage) any {
	if len(m.Files) == 0 {
		return m.Text
	}
	parts := make([]contentPart, 0, len(m.Files)+1)
	if strings.TrimSpace(m.Text) != "" {
		parts = append(parts, contentPart{Type: "text", Text: m.Text})
	}
	for _, f := range m.Files {
		parts = append(parts, imageContentPart(f))
	}
	return parts
}

// imageContentPart 优先 data URL（base64 内联）；已有 http(s) URL 时直接透传。
func imageContentPart(f pluginsdk.File) contentPart {
	url := strings.TrimSpace(f.URL)
	if len(f.Data) > 0 {
		mime := strings.ToLower(strings.TrimSpace(f.Mime))
		if mime == "" {
			mime = "image/png"
		}
		url = "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(f.Data)
	}
	return contentPart{Type: "image_url", ImageURL: &imageURL{URL: url}}
}

func messagesHaveFiles(messages []pluginsdk.ChatMessage) bool {
	for _, m := range messages {
		if len(m.Files) > 0 {
			return true
		}
	}
	return false
}

// stripToolImages removes image attachments from tool messages. The note keeps
// the model aware that the tool produced an image it cannot inspect.
func stripToolImages(messages []pluginsdk.ChatMessage) []pluginsdk.ChatMessage {
	out := make([]pluginsdk.ChatMessage, len(messages))
	copy(out, messages)
	for index := range out {
		if out[index].Role != pluginsdk.RoleTool || len(out[index].Files) == 0 {
			continue
		}
		out[index].Files = nil
		note := "[image attachment omitted: the selected model has no vision capability. Do not try to view it through a browser or HTML; use text or state checks instead.]"
		if strings.TrimSpace(out[index].Text) == "" {
			out[index].Text = note
		} else {
			out[index].Text += "\n" + note
		}
	}
	return out
}

func toolArgumentsText(raw json.RawMessage) string {
	arguments := strings.TrimSpace(string(raw))
	if strings.HasPrefix(arguments, `"`) {
		var encoded string
		if err := json.Unmarshal(raw, &encoded); err == nil {
			return encoded
		}
	}
	return arguments
}
