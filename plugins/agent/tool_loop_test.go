package main

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
	"github.com/Alphazer01214/lite-harness/protocol"
)

type toolLoopHost struct {
	reader         *os.File
	writer         *os.File
	mu             sync.Mutex
	calls          []string
	appends        []json.RawMessage
	updates        []json.RawMessage
	truncates      []json.RawMessage
	llmReq         []json.RawMessage
	toolWorkspaces []string
	noTools        bool
	llm            int
	reply          func(int) json.RawMessage
}

func (h *toolLoopHost) record(call string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.calls = append(h.calls, call)
}

func (h *toolLoopHost) count(call string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	count := 0
	for _, item := range h.calls {
		if item == call {
			count++
		}
	}
	return count
}

func (h *toolLoopHost) llmRequest(index int) json.RawMessage {
	h.mu.Lock()
	defer h.mu.Unlock()
	if index < 0 || index >= len(h.llmReq) {
		return nil
	}
	return append(json.RawMessage(nil), h.llmReq[index]...)
}

func (h *toolLoopHost) hasAppend(fragment string) bool {
	return h.appendCount(fragment) > 0
}

func (h *toolLoopHost) appendCount(fragment string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	count := 0
	for _, payload := range h.appends {
		if strings.Contains(string(payload), fragment) {
			count++
		}
	}
	return count
}

func (h *toolLoopHost) run(t *testing.T) {
	t.Helper()
	for {
		frame, err := protocol.ReadFrame(h.reader)
		if err != nil {
			return
		}
		if frame.Type == protocol.FrameEvent && frame.Method == "progress" {
			h.record("loop.progress")
		}
		if frame.Type != protocol.FrameRequest {
			continue
		}
		call := frame.Capability + "." + frame.Method
		h.record(call)
		var payload json.RawMessage
		var errorCode string
		switch call {
		case "session.create":
			payload = json.RawMessage(`{"session_id":"s-test","workspace":"/tmp","origin":"agent","model":"model-a","created_at":1}`)
		case "session.info":
			payload = json.RawMessage(`{"session_id":"s-test","workspace":"/tmp","model":"model-a","fact_count":0,"next_seq":1}`)
		case "session.append":
			h.mu.Lock()
			h.appends = append(h.appends, append(json.RawMessage(nil), frame.Payload...))
			h.mu.Unlock()
			payload = json.RawMessage(`{"session_id":"s-test","seqs":[1],"next_seq":2}`)
		case "session.update":
			h.mu.Lock()
			h.updates = append(h.updates, append(json.RawMessage(nil), frame.Payload...))
			h.mu.Unlock()
			payload = json.RawMessage(`{"session_id":"s-test","model":"model-b"}`)
		case "session.truncate":
			h.mu.Lock()
			h.truncates = append(h.truncates, append(json.RawMessage(nil), frame.Payload...))
			h.mu.Unlock()
			payload = json.RawMessage(`{"session_id":"s-test","truncated":true,"boundary":3,"next_seq":4}`)
		case "session.messages":
			h.mu.Lock()
			var messages []pluginsdk.ChatMessage
			for _, data := range h.appends {
				var appendReq sessionAppendReq
				if err := json.Unmarshal(data, &appendReq); err != nil {
					t.Error(err)
				}
				for _, f := range appendReq.Facts {
					if f.Type == factTypeMessage {
						messages = append(messages, pluginsdk.ChatMessage{
							Role: f.Role, Text: f.TextContent, Files: f.Files, Reasoning: f.Reasoning,
							ToolCalls: f.ToolCalls, ToolCallID: f.ToolCallID,
						})
					}
				}
			}
			h.mu.Unlock()
			payload, _ = json.Marshal(map[string]any{"messages": messages})
		case "tool.list":
			h.mu.Lock()
			if h.noTools {
				errorCode = pluginsdk.CodeMethodNotFound
			}
			h.mu.Unlock()
			payload = json.RawMessage(`{"tools":[{"name":"file_glob","description":"List files","parameters":{"type":"object"},"capability":"file","method":"glob"}]}`)
		case "tool.call":
			var in struct {
				Workspace string `json:"workspace"`
			}
			if err := json.Unmarshal(frame.Payload, &in); err != nil {
				t.Error(err)
			}
			h.mu.Lock()
			h.toolWorkspaces = append(h.toolWorkspaces, in.Workspace)
			h.mu.Unlock()
			payload = json.RawMessage(`{"content":"listing","is_error":false,"truncated":true,"meta":{"count":2}}`)
		case "llm.stream":
			h.mu.Lock()
			h.llmReq = append(h.llmReq, append(json.RawMessage(nil), frame.Payload...))
			h.llm++
			llmCall := h.llm
			reply := h.reply
			h.mu.Unlock()
			if reply != nil {
				payload = reply(llmCall)
			} else if llmCall == 1 {
				payload = json.RawMessage(`{"model":"model-a","usage":{"prompt_tokens":10,"completion_tokens":2,"total_tokens":12,"cached_tokens":0},"messages":[{"role":"assistant","text":"","tool_calls":[{"id":"call-1","type":"function","function_call":{"name":"file_glob","arguments":"{\"pattern\":\"*.go\"}"}}]}]}`)
			} else {
				payload = json.RawMessage(`{"model":"model-a","usage":{"prompt_tokens":20,"completion_tokens":3,"total_tokens":23,"cached_tokens":16},"messages":[{"role":"assistant","text":"done"}]}`)
			}
		default:
			t.Errorf("unexpected call %s", call)
			payload = json.RawMessage(`{}`)
		}
		response := &protocol.Frame{
			Version:    protocol.FrameVersion,
			ID:         frame.ID,
			Type:       protocol.FrameResponse,
			Capability: frame.Capability,
			Method:     frame.Method,
			ErrorCode:  errorCode,
			Payload:    payload,
		}
		if err := protocol.WriteFrame(h.writer, response); err != nil {
			return
		}
	}
}

func newToolLoopPlugin(t *testing.T, maxSteps int) (*plugin, *toolLoopHost) {
	t.Helper()
	pluginStdoutReader, pluginStdoutWriter, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	pluginStdinReader, pluginStdinWriter, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldStdin, oldStdout := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = pluginStdinReader, pluginStdoutWriter
	sdk := pluginsdk.NewPlugin("agent")
	os.Stdin, os.Stdout = oldStdin, oldStdout

	host := &toolLoopHost{reader: pluginStdoutReader, writer: pluginStdinWriter}
	go host.run(t)
	go func() { _ = sdk.Listen() }()
	t.Cleanup(func() {
		// Windows 上阻塞的管道读可能让 Close 等待，先关闭写端唤醒两条读循环。
		_ = pluginStdinWriter.Close()
		_ = pluginStdoutWriter.Close()
		_ = pluginStdinReader.Close()
		_ = pluginStdoutReader.Close()
	})

	p := &plugin{
		sdk:   sdk,
		cfg:   config{MaxSteps: maxSteps},
		turns: make(map[string]*activeTurn),
	}
	return p, host
}

func TestAgentLoopExecutesToolCallsAndContinues(t *testing.T) {
	p, host := newToolLoopPlugin(t, 3)
	resp, err := p.turn(context.Background(), &pluginsdk.Request{ID: "call-1"}, &fromWebUI{
		Workspace: "/tmp",
		UserInput: "call a tool",
		Model:     "model-a",
	})
	if err != nil {
		t.Fatalf("turn: %v", err)
	}
	if got := host.count("tool.call"); got != 1 {
		t.Fatalf("tool.call count = %d, want 1; calls=%v", got, host.calls)
	}
	if got := host.count("llm.stream"); got != 2 {
		t.Fatalf("llm.stream count = %d, want 2; calls=%v", got, host.calls)
	}
	if !host.hasAppend(`"role":"tool"`) || !host.hasAppend(`"tool_call_id":"call-1"`) || !host.hasAppend(`"text_content":"listing"`) || !host.hasAppend(`"meta":{"count":2,"is_error":false,"truncated":true}`) {
		t.Fatalf("tool result fact not appended; appends=%v", host.appends)
	}
	if len(resp.Messages) == 0 || !strings.Contains(resp.Messages[len(resp.Messages)-1].Text, "done") {
		t.Fatalf("response messages = %+v, want final answer", resp.Messages)
	}
	if got := host.appendCount(`"type":"usage"`); got != 2 {
		t.Fatalf("usage fact count = %d, want 2; appends=%v", got, host.appends)
	}
	if !host.hasAppend(`"cached_tokens":16`) || !host.hasAppend(`"cached_tokens":0`) || !host.hasAppend(`"type":"usage","role":"host","meta":{"turn_id"`) || !host.hasAppend(`"total_tokens":23`) {
		t.Fatalf("usage meta not recorded; appends=%v", host.appends)
	}

	var request llmStreamReq
	if err := json.Unmarshal(host.llmRequest(0), &request); err != nil {
		t.Fatal(err)
	}
	if len(request.Messages) != 1 || request.Messages[0].Text != "call a tool" || request.Meta.SessionId != "s-test" {
		t.Fatalf("incomplete initial request: %+v", request)
	}
	if len(request.Tools) != 1 || request.Tools[0].Name != "file_glob" || strings.Contains(string(host.llmRequest(0)), `"capability":"file"`) {
		t.Fatalf("incorrect provider-facing tools: %+v", request.Tools)
	}
	if err := json.Unmarshal(host.llmRequest(1), &request); err != nil {
		t.Fatal(err)
	}
	m := request.Messages
	if len(m) != 3 || len(m[1].ToolCalls) != 1 || m[2].Role != "tool" || m[2].Text != "listing" || m[1].ToolCalls[0].ID != m[2].ToolCallID {
		t.Fatalf("missing tool round trip: %+v", m)
	}
}

func TestBasicChatWithoutToolProvider(t *testing.T) {
	p, h := newToolLoopPlugin(t, 4)
	h.mu.Lock()
	h.noTools = true
	h.reply = func(int) json.RawMessage {
		return json.RawMessage(`{"model":"model-a","messages":[{"role":"assistant","text":"ok"}]}`)
	}
	h.mu.Unlock()
	_, err := p.turn(t.Context(), &pluginsdk.Request{ID: "text"}, &fromWebUI{UserInput: "hello"})
	if err != nil || h.count("tool.list") != 1 || strings.Contains(string(h.llmRequest(0)), `"tools"`) {
		t.Fatalf("unexpected text-only result %v %s", err, h.llmRequest(0))
	}
}

func TestLastStepDoesNotOfferTools(t *testing.T) {
	p, h := newToolLoopPlugin(t, 2)
	_, err := p.turn(t.Context(), &pluginsdk.Request{ID: "last"}, &fromWebUI{UserInput: "hello"})
	if err != nil || h.count("tool.list") != 1 || strings.Contains(string(h.llmRequest(1)), `"tools"`) {
		t.Fatalf("unexpected last step %v %s", err, h.llmRequest(1))
	}
}

func TestBasicHistorySkipsOrphansAndUnansweredCalls(t *testing.T) {
	user := pluginsdk.ChatMessage{Role: "user", Text: "request"}
	page := []pluginsdk.ChatMessage{
		{Role: "tool", ToolCallID: "old", Text: "orphan"},
		{Role: "assistant", Reasoning: "private", ToolCalls: []pluginsdk.ToolCall{testToolCall("a", "read"), testToolCall("b", "read")}},
		{Role: "tool", ToolCallID: "b", Text: "matched", Files: []pluginsdk.File{{Omitted: true}}},
		{Role: "assistant", ToolCalls: []pluginsdk.ToolCall{testToolCall("b", "read")}},
	}
	got := basicHistory(page, user)
	if len(got) != 3 || got[0].Text != "request" || got[1].Reasoning != "" || len(got[1].ToolCalls) != 1 || got[1].ToolCalls[0].ID != "b" || got[2].Text != "matched" || len(got[2].Files) > 0 {
		t.Fatalf("unpaired history: %+v", got)
	}
}

func TestPlanGateDiscardsOnlyPrematureAnswerAndKeepsUsage(t *testing.T) {
	p, host := newToolLoopPlugin(t, 4)
	host.mu.Lock()
	host.reply = func(step int) json.RawMessage {
		if step == 1 {
			p.mu.Lock()
			p.plans = map[string]planSnapshot{"s-test": {
				TurnID: p.turns["s-test"].id, Seq: 3, Items: []planItem{{Status: planItemPending}},
			}}
			p.mu.Unlock()
			return json.RawMessage(`{"usage":{"total_tokens":5},"messages":[{"role":"assistant","text":"premature"}]}`)
		}
		return json.RawMessage(`{"usage":{"total_tokens":8},"messages":[{"role":"assistant","text":"blocked on input"}]}`)
	}
	host.mu.Unlock()
	resp, err := p.turn(context.Background(), &pluginsdk.Request{ID: "gate"}, &fromWebUI{Workspace: "/tmp", UserInput: "task"})
	if err != nil {
		t.Fatal(err)
	}
	if host.count("llm.stream") != 2 || !strings.Contains(string(host.llmRequest(1)), "final answer blocked") {
		t.Fatalf("gate missing or repeated: %s", host.llmRequest(1))
	}
	if host.hasAppend("premature") || host.appendCount(`"role":"assistant"`) != 1 || host.appendCount(`"type":"usage"`) != 2 {
		t.Fatal("expected only the accepted answer and both usage facts")
	}
	if len(resp.Messages) != 1 || resp.Messages[0].Text != "blocked on input" {
		t.Fatalf("response leaked rejected answer: %+v", resp.Messages)
	}
}

func TestRejectedTurnCannotSwitchModel(t *testing.T) {
	p, host := newToolLoopPlugin(t, 8)
	if err := p.registerTurn("s-test", "running", func() {}); err != nil {
		t.Fatal(err)
	}
	_, err := p.turn(context.Background(), &pluginsdk.Request{ID: "second"}, &fromWebUI{
		SessionId: "s-test", Model: "model-b", UserInput: "next",
	})
	if pluginsdk.Code(err) != codeTurnBusy || host.count("session.update") != 0 {
		t.Fatalf("busy turn changed session, err=%v", err)
	}
}

func TestProgressBeforeFirstBudgetCheckpoint(t *testing.T) {
	p, host := newToolLoopPlugin(t, 50)
	_, err := p.turn(context.Background(), &pluginsdk.Request{ID: "progress"}, &fromWebUI{UserInput: "go", Model: "model-a"})
	if err != nil || host.count("loop.progress") != 2 {
		t.Fatalf("progress count %d, err=%v", host.count("loop.progress"), err)
	}
}

func TestToolResultsPersistBeforeNextBarrier(t *testing.T) {
	p, h := newToolLoopPlugin(t, 5)
	_, err := p.executeToolCalls(context.Background(), "s-test", "/tmp", []pluginsdk.ToolCall{testToolCall("first", "a"), testToolCall("second", "b")}, newToolCheckpoints(p.cfg))
	if err != nil {
		t.Fatal(err)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if got := strings.Join(h.calls, " "); got != "tool.call session.append tool.call session.append" {
		t.Fatalf("call order %s", got)
	}
}

func TestCompletedToolCanPersistAfterStop(t *testing.T) {
	p, h := newToolLoopPlugin(t, 5)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := p.persistToolResults(ctx, "s-test", []sessionFact{testToolFact("done")})
	if err != nil || !h.hasAppend(`"tool_call_id":"done"`) {
		t.Fatalf("not persisted: %v", err)
	}
}

func TestAssistantOutputExcludesReasoningOnly(t *testing.T) {
	if hasAssistantOutput(nil) || hasAssistantOutput([]pluginsdk.ChatMessage{{Role: "assistant", Text: " ", Reasoning: "thinking"}}) {
		t.Fatal("empty response marked complete")
	}
	if !hasAssistantOutput([]pluginsdk.ChatMessage{{Role: "assistant", ToolCalls: []pluginsdk.ToolCall{testToolCall("t", "read")}}}) {
		t.Fatal("missing tool call")
	}
}

func TestAgentLoopStopsAtMaxSteps(t *testing.T) {
	p, host := newToolLoopPlugin(t, 1)
	_, err := p.turn(context.Background(), &pluginsdk.Request{ID: "call-1"}, &fromWebUI{
		Workspace: "/tmp",
		UserInput: "call a tool",
		Model:     "model-a",
	})
	if err == nil || pluginsdk.Code(err) != "max_steps_exceeded" {
		t.Fatalf("turn error = %v, want max_steps_exceeded", err)
	}
	if got := host.count("llm.stream"); got != 1 {
		t.Fatalf("llm.stream count = %d, want 1", got)
	}
	if got := host.count("tool.call"); got != 0 {
		t.Fatalf("tool.call count = %d, want 0 after max steps", got)
	}
}

func TestAgentTurnSyncsModelSwitchToSessionMeta(t *testing.T) {
	p, host := newToolLoopPlugin(t, 2)
	// host 的 session.info 返回 model-a；请求要求切到 model-b。
	if _, err := p.turn(context.Background(), &pluginsdk.Request{ID: "call-1"}, &fromWebUI{
		Workspace: "/tmp",
		SessionId: "s-test",
		UserInput: "切换模型",
		Model:     "model-b",
	}); err != nil {
		t.Fatalf("turn: %v", err)
	}
	if got := host.count("session.update"); got != 1 {
		t.Fatalf("session.update count = %d, want 1; calls=%v", got, host.calls)
	}
	if len(host.updates) != 1 || !strings.Contains(string(host.updates[0]), `"model":"model-b"`) {
		t.Fatalf("session.update payload = %s, want model-b", host.updates)
	}
	if !strings.Contains(string(host.llmReq[0]), `"model":"model-b"`) {
		t.Fatalf("llm request model = %s, want model-b", host.llmReq[0])
	}
}

func TestAgentTurnKeepsMetaModelWhenRequestMatches(t *testing.T) {
	p, host := newToolLoopPlugin(t, 2)
	_, err := p.turn(context.Background(), &pluginsdk.Request{ID: "call-1"}, &fromWebUI{
		Workspace: "/tmp",
		SessionId: "s-test",
		UserInput: "不变",
		Model:     "model-a",
	})
	if err != nil {
		t.Fatalf("turn: %v", err)
	}
	if got := host.count("session.update"); got != 0 {
		t.Fatalf("session.update count = %d, want 0", got)
	}
}

func TestAgentTurnTruncatesBeforeUserAppend(t *testing.T) {
	p, host := newToolLoopPlugin(t, 2)
	_, err := p.turn(context.Background(), &pluginsdk.Request{ID: "call-1"}, &fromWebUI{
		Workspace:   "/tmp",
		SessionId:   "s-test",
		UserInput:   "重来",
		Model:       "model-a",
		RollbackSeq: 3,
	})
	if err != nil {
		t.Fatalf("turn: %v", err)
	}
	if got := host.count("session.truncate"); got != 1 {
		t.Fatalf("session.truncate count = %d, want 1", got)
	}
	host.mu.Lock()
	calls := strings.Join(host.calls, " ")
	host.mu.Unlock()
	if strings.Index(calls, "session.truncate") > strings.Index(calls, "session.append") {
		t.Fatalf("turn_start would be truncated: %s", calls)
	}
	if len(host.truncates) != 1 || !strings.Contains(string(host.truncates[0]), `"after_seq":3`) {
		t.Fatalf("session.truncate payload = %s, want after_seq 3", host.truncates)
	}
	// 本轮 user fact 落盘：turn_start 之后、紧随 truncate。
	secondAppend := host.appends[1]
	if !strings.Contains(string(secondAppend), `"role":"user"`) {
		t.Fatalf("append after truncate = %s, want user message", secondAppend)
	}
}

func TestInvalidAttachmentCannotTruncate(t *testing.T) {
	p, host := newToolLoopPlugin(t, 2)
	_, err := p.turn(context.Background(), &pluginsdk.Request{ID: "bad"}, &fromWebUI{
		SessionId: "s-test", UserInput: "retry", RollbackSeq: 3,
		Files: []pluginsdk.File{{Mime: "text/plain"}},
	})
	if err == nil || host.count("session.truncate") != 0 || host.count("session.append") != 0 {
		t.Fatalf("invalid turn modified session, err=%v", err)
	}
}

func TestNormalizeImageFiles(t *testing.T) {
	files, err := normalizeImageFiles(nil)
	if err != nil || files != nil {
		t.Fatalf("nil files = %v, %v", files, err)
	}
	ok := []pluginsdk.File{{Name: "a.png", Mime: "image/png", Data: []byte("x")}}
	out, err := normalizeImageFiles(ok)
	if err != nil || len(out) != 1 {
		t.Fatalf("image file rejected: %v, %v", out, err)
	}
	if _, err := normalizeImageFiles([]pluginsdk.File{{Name: "a.txt", Mime: "text/plain", Data: []byte("x")}}); err == nil {
		t.Fatal("non-image mime must be rejected")
	}
	if _, err := normalizeImageFiles([]pluginsdk.File{{Name: "a.png", Mime: "image/png"}}); err == nil {
		t.Fatal("image without data and url must be rejected")
	}
	big := &pluginsdk.File{Name: "big.png", Mime: "image/png", Data: make([]byte, maxImageBytes+1)}
	if _, err := normalizeImageFiles([]pluginsdk.File{*big}); err == nil {
		t.Fatal("oversized image must be rejected")
	}
	url := []pluginsdk.File{{Name: "a.png", Mime: "image/png", URL: "https://example.com/a.png"}}
	if out, err = normalizeImageFiles(url); err != nil || len(out) != 1 {
		t.Fatalf("url image rejected: %v, %v", out, err)
	}
}

func TestTurnUsesSessionWorkspaceWhenOmitted(t *testing.T) {
	for _, id := range []string{"", "s-test"} {
		p, h := newToolLoopPlugin(t, 3)
		_, err := p.turn(context.Background(), &pluginsdk.Request{ID: "workspace"}, &fromWebUI{SessionId: id, UserInput: "read"})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(h.llmRequest(0)), `"workspace":"/tmp"`) || !h.hasAppend(`"workspace":"/tmp"`) {
			t.Fatalf("session %q: workspace missing from model or turn metadata", id)
		}
		h.mu.Lock()
		got := strings.Join(h.toolWorkspaces, ",")
		h.mu.Unlock()
		if got != "/tmp" {
			t.Fatalf("session %q: tool workspace = %q", id, got)
		}
	}
}

func TestFinalOnlyKeepsDurableSteps(t *testing.T) {
	p, h := newToolLoopPlugin(t, 3)
	resp, err := p.turn(context.Background(), &pluginsdk.Request{ID: "child"}, &fromWebUI{Workspace: "/tmp", UserInput: "work", FinalOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Messages) != 1 || resp.Messages[0].Text != "done" || resp.AssistantCount != 2 || h.count("loop.progress") != 0 {
		t.Fatalf("response %+v", resp)
	}
	if !h.hasAppend(`"role":"tool"`) || !strings.Contains(string(h.llmRequest(0)), `"final_only":true`) {
		t.Fatal("missing durable tool result or upstream flag")
	}
}
