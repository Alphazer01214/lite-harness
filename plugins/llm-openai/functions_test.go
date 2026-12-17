package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

func TestReadSSEDispatchesReasoningAndContentDeltas(t *testing.T) {
	stream := strings.Join([]string{
		`data: {"choices":[{"delta":{"role":"assistant"}}]}`,
		``,
		`data: {"choices":[{"delta":{"reasoning_content":"先分析"}}]}`,
		``,
		`: keep-alive`,
		`data: {"choices":[{"delta":{"reasoning":"再判断"}}]}`,
		``,
		`data: {"choices":[{"delta":{"content":"你"}}]}`,
		``,
		`data: {"choices":[],"usage":{"prompt_tokens":1}}`,
		``,
		`data: {"choices":[{"delta":{"content":"好"}}]}`,
		``,
		`data: [DONE]`,
		``,
	}, "\n")

	var got []string
	calls, used, err := readSSE(strings.NewReader(stream), func(channel, delta string) error {
		got = append(got, channel+":"+delta)
		return nil
	})
	if err != nil {
		t.Fatalf("readSSE: %v", err)
	}
	want := []string{"thinking:先分析", "thinking:再判断", "content:你", "content:好"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("chunks = %q, want %q", got, want)
	}
	if len(calls) != 0 {
		t.Fatalf("tool calls = %+v, want none", calls)
	}
	if used.PromptTokens != 1 {
		t.Fatalf("usage = %+v, want prompt_tokens 1", used)
	}
}

func TestReadSSERejectsIncompleteResults(t *testing.T) {
	fragment := `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"partial","function":{"name":"example","arguments":"{}"}}]}}]}` + "\n"
	for _, tc := range []struct {
		name, tail string
		want       error
	}{
		{"eof", "", io.ErrUnexpectedEOF},
		{"broken chunk", "data: {\n\ndata: [DONE]\n", nil},
		{"length", `data: {"choices":[{"delta":{},"finish_reason":"length"}]}` + "\ndata: [DONE]\n", errTokenLimit},
		{"filter", `data: {"choices":[{"delta":{},"finish_reason":"content_filter"}]}` + "\ndata: [DONE]\n", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls, _, err := readSSE(strings.NewReader(fragment+tc.tail), func(string, string) error { return nil })
			if err == nil || len(calls) != 0 || tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatalf("calls=%v err=%v", calls, err)
			}
		})
	}
}

func TestReadSSEFinishReasonWithoutDoneIncludesUsage(t *testing.T) {
	stream := `data: {"choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}]}
data: {"choices":[],"usage":{"total_tokens":7}}
`
	_, usage, err := readSSE(strings.NewReader(stream), func(string, string) error { return nil })
	if err != nil || usage.TotalTokens != 7 {
		t.Fatalf("usage=%+v err=%v", usage, err)
	}
}

func TestReadSSEStopsOnErrorChunk(t *testing.T) {
	stream := `data: {"error":{"message":"bad key"}}` + "\n"
	_, _, err := readSSE(strings.NewReader(stream), func(string, string) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "bad key") {
		t.Fatalf("err = %v, want upstream error", err)
	}
}

func TestWireMessagesOmitsReasoningFromUpstreamContent(t *testing.T) {
	messages := wireMessages([]pluginsdk.ChatMessage{{
		Role:      pluginsdk.RoleAssistant,
		Text:      "答案",
		Reasoning: "内部推理",
	}})
	if len(messages) != 1 || messages[0].Content != "答案" {
		t.Fatalf("wire messages = %+v, want content 答案", messages)
	}
}

func TestBuildChatRequestIncludesTools(t *testing.T) {
	request := buildChatRequest("model-a", []pluginsdk.ChatMessage{
		{Role: pluginsdk.RoleUser, Text: "列出文件"},
	}, []pluginsdk.Tool{{
		Name:        "file_glob",
		Description: "List files.",
		Parameters:  json.RawMessage(`{"type":"object"}`),
	}}, 0)

	raw, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	if request.Tools == nil || len(request.Tools) != 1 || request.Tools[0].Function.Name != "file_glob" {
		t.Fatalf("request tools = %+v", request.Tools)
	}
	if !strings.Contains(string(raw), `"tools"`) || !strings.Contains(string(raw), "file_glob") {
		t.Fatalf("request omitted tools: %s", raw)
	}
	if !strings.Contains(string(raw), `"stream_options":{"include_usage":true}`) {
		t.Fatalf("request omitted include_usage: %s", raw)
	}
}

func TestWireMessagesPreservesToolCallsAndResults(t *testing.T) {
	messages := wireMessages([]pluginsdk.ChatMessage{
		{
			Role: pluginsdk.RoleAssistant,
			ToolCalls: []pluginsdk.ToolCall{{
				ID:   "call-1",
				Type: "function",
				FunctionCall: pluginsdk.FunctionCall{
					Name:      "file_glob",
					Arguments: json.RawMessage(`{"pattern":"*.go"}`),
				},
			}},
		},
		{
			Role:       pluginsdk.RoleTool,
			ToolCallID: "call-1",
			Text:       "main.go",
		},
	})

	if len(messages) != 2 {
		t.Fatalf("messages = %+v", messages)
	}
	if len(messages[0].ToolCalls) != 1 || messages[0].ToolCalls[0].Function.Arguments != `{"pattern":"*.go"}` {
		t.Fatalf("assistant tool calls = %+v", messages[0])
	}
	if messages[1].Role != pluginsdk.RoleTool || messages[1].ToolCallID != "call-1" || messages[1].Content != "main.go" {
		t.Fatalf("tool result = %+v", messages[1])
	}
}

func TestBuildChatRequestIncludesThinkingEffort(t *testing.T) {
	messages := []pluginsdk.ChatMessage{{Role: pluginsdk.RoleUser, Text: "hi"}}
	raw, err := json.Marshal(buildChatRequest("model-a", messages, nil, 0, "high"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"reasoning_effort":"high"`) {
		t.Fatalf("reasoning_effort missing: %s", raw)
	}

	raw, err = json.Marshal(buildChatRequest("model-a", messages, nil, 0, ""))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "reasoning_effort") {
		t.Fatalf("empty thinking effort must be omitted: %s", raw)
	}
}

func TestBuildChatRequestIncludesMaxTokens(t *testing.T) {
	messages := []pluginsdk.ChatMessage{{Role: pluginsdk.RoleUser, Text: "hi"}}
	raw, err := json.Marshal(buildChatRequest("model-a", messages, nil, 123))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"max_tokens":123`) {
		t.Fatalf("max_tokens missing: %s", raw)
	}
	raw, err = json.Marshal(buildChatRequest("model-a", messages, nil, 0))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "max_tokens") {
		t.Fatalf("zero max_tokens must be omitted: %s", raw)
	}
}

func TestConfigTimeoutsHaveDefaults(t *testing.T) {
	cfg := config{}
	if got := cfg.requestTimeout(); got != 15*time.Minute {
		t.Fatalf("request timeout = %s, want 15m", got)
	}
	if got := cfg.streamIdleTimeout(); got != 2*time.Minute {
		t.Fatalf("idle timeout = %s, want 2m", got)
	}
	if got := cfg.maxResponseBytes(); got != 4*1024*1024 {
		t.Fatalf("max response bytes = %d, want 4 MiB", got)
	}
}

func TestCappedReaderStopsOversizedResponse(t *testing.T) {
	_, err := io.ReadAll(&cappedReader{reader: strings.NewReader("abcde"), remaining: 3})
	if !errors.Is(err, errResponseTooLarge) {
		t.Fatalf("err = %v, want errResponseTooLarge", err)
	}
	data, err := io.ReadAll(&cappedReader{reader: strings.NewReader("abcde"), remaining: 5})
	if err != nil || string(data) != "abcde" {
		t.Fatalf("exact fit data = %q err = %v", data, err)
	}
}

func TestStreamUpstreamStatusHidesDetail(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "upstream secret detail", http.StatusBadGateway)
	}))
	defer server.Close()

	p := &plugin{
		cfg: config{
			DefaultModel: "model-a",
			Providers:    []ProviderConfig{{ID: "p1", BaseURL: server.URL}},
			Models:       []ModelConfig{{ID: "model-a", ProviderID: "p1"}},
		},
		client: server.Client(),
	}
	_, err := p.stream(context.Background(), &pluginsdk.Request{ID: "test"}, &streamReq{
		Model:    "model-a",
		Messages: []pluginsdk.ChatMessage{{Role: pluginsdk.RoleUser, Text: "hi"}},
	})
	if pluginsdk.Code(err) != codeLLMUpstreamError {
		t.Fatalf("code = %q err = %v, want %s", pluginsdk.Code(err), err, codeLLMUpstreamError)
	}
	if strings.Contains(err.Error(), "secret detail") {
		t.Fatalf("upstream detail leaked to caller: %v", err)
	}
}

func TestStreamReturnsProviderUsage(t *testing.T) {
	var requestBody []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestBody, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		stream := strings.Join([]string{
			`data: {"choices":[{"delta":{}}]}`,
			``,
			`data: {"choices":[],"usage":{"prompt_tokens":120,"completion_tokens":30,"total_tokens":150,"prompt_tokens_details":{"cached_tokens":90}}}`,
			``,
			`data: [DONE]`,
			``,
		}, "\n")
		_, _ = io.WriteString(w, stream)
	}))
	defer server.Close()

	p := &plugin{
		cfg: config{
			DefaultModel: "model-a",
			Providers:    []ProviderConfig{{ID: "p1", BaseURL: server.URL}},
			Models:       []ModelConfig{{ID: "model-a", ProviderID: "p1"}},
		},
		client: server.Client(),
	}
	resp, err := p.stream(context.Background(), &pluginsdk.Request{ID: "test"}, &streamReq{
		Model:    "model-a",
		Messages: []pluginsdk.ChatMessage{{Role: pluginsdk.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	if resp.Usage == nil {
		t.Fatal("usage missing from stream response")
	}
	if resp.Usage.PromptTokens != 120 || resp.Usage.CompletionTokens != 30 || resp.Usage.TotalTokens != 150 || resp.Usage.CachedTokens == nil || *resp.Usage.CachedTokens != 90 {
		t.Fatalf("usage = %+v", resp.Usage)
	}
	if !strings.Contains(string(requestBody), `"stream_options":{"include_usage":true}`) {
		t.Fatalf("request omitted include_usage: %s", requestBody)
	}
}

func TestStreamIdleTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		<-r.Context().Done()
	}))
	defer server.Close()

	p := &plugin{
		cfg: config{
			DefaultModel:        "model-a",
			Providers:           []ProviderConfig{{ID: "p1", BaseURL: server.URL}},
			Models:              []ModelConfig{{ID: "model-a", ProviderID: "p1"}},
			RequestTimeoutMS:    60000,
			StreamIdleTimeoutMS: 50,
		},
		client: server.Client(),
	}
	_, err := p.stream(context.Background(), &pluginsdk.Request{ID: "test"}, &streamReq{
		Model:    "model-a",
		Messages: []pluginsdk.ChatMessage{{Role: pluginsdk.RoleUser, Text: "hi"}},
	})
	if pluginsdk.Code(err) != codeLLMTimeout {
		t.Fatalf("code = %q err = %v, want %s", pluginsdk.Code(err), err, codeLLMTimeout)
	}
}

func TestStreamRequestTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		<-r.Context().Done()
	}))
	defer server.Close()

	p := &plugin{
		cfg: config{
			DefaultModel:        "model-a",
			Providers:           []ProviderConfig{{ID: "p1", BaseURL: server.URL}},
			Models:              []ModelConfig{{ID: "model-a", ProviderID: "p1"}},
			RequestTimeoutMS:    50,
			StreamIdleTimeoutMS: 600000,
		},
		client: server.Client(),
	}
	_, err := p.stream(context.Background(), &pluginsdk.Request{ID: "test"}, &streamReq{
		Model:    "model-a",
		Messages: []pluginsdk.ChatMessage{{Role: pluginsdk.RoleUser, Text: "hi"}},
	})
	if pluginsdk.Code(err) != codeLLMTimeout {
		t.Fatalf("code = %q err = %v, want %s", pluginsdk.Code(err), err, codeLLMTimeout)
	}
}

func TestReadSSEAccumulatesToolCallDeltas(t *testing.T) {
	stream := strings.Join([]string{
		`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call-1","type":"function","function":{"name":"file_glob","arguments":"{\"pattern\":"}}]}}]}`,
		``,
		`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"*.go\"}"}}]}}]}`,
		``,
		`data: [DONE]`,
		``,
	}, "\n")

	toolCalls, _, err := readSSE(strings.NewReader(stream), func(string, string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if len(toolCalls) != 1 {
		t.Fatalf("tool calls = %+v", toolCalls)
	}
	call := toolCalls[0]
	if call.ID != "call-1" || call.FunctionCall.Name != "file_glob" {
		t.Fatalf("tool call = %+v", call)
	}
	var args map[string]string
	if err := json.Unmarshal(call.FunctionCall.Arguments, &args); err != nil || args["pattern"] != "*.go" {
		t.Fatalf("arguments = %s err = %v", call.FunctionCall.Arguments, err)
	}
}

func TestWireContentExpandsFilesIntoImageParts(t *testing.T) {
	messages := []pluginsdk.ChatMessage{{
		Role: pluginsdk.RoleUser,
		Text: "看这张图",
		Files: []pluginsdk.File{
			{Name: "a.png", Mime: "image/png", Data: []byte("hello")},
			{Name: "b.png", Mime: "image/png", URL: "https://example.com/b.png"},
		},
	}}
	wire := wireMessages(messages)
	encoded, err := json.Marshal(wire[0].Content)
	if err != nil {
		t.Fatalf("marshal content: %v", err)
	}
	var parts []contentPart
	if err := json.Unmarshal(encoded, &parts); err != nil {
		t.Fatalf("content is not a parts array: %s", encoded)
	}
	if len(parts) != 3 {
		t.Fatalf("parts = %d, want 3", len(parts))
	}
	if parts[0].Type != "text" || parts[0].Text != "看这张图" {
		t.Fatalf("text part = %+v", parts[0])
	}
	if parts[1].Type != "image_url" || parts[1].ImageURL.URL != "data:image/png;base64,"+base64.StdEncoding.EncodeToString([]byte("hello")) {
		t.Fatalf("inline image part = %+v", parts[1])
	}
	if parts[2].Type != "image_url" || parts[2].ImageURL.URL != "https://example.com/b.png" {
		t.Fatalf("url image part = %+v", parts[2])
	}

	// 纯文本消息保持 string content，线上格式不变。
	plain := wireMessages([]pluginsdk.ChatMessage{{Role: pluginsdk.RoleUser, Text: "hi"}})
	encoded, err = json.Marshal(plain[0].Content)
	if err != nil {
		t.Fatalf("marshal plain content: %v", err)
	}
	if string(encoded) != `"hi"` {
		t.Fatalf("plain content = %s, want string", encoded)
	}
}

func TestStreamRejectsImagesOnNonVisionModel(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		<-r.Context().Done()
	}))
	defer server.Close()

	p := &plugin{
		cfg: config{
			DefaultModel: "model-a",
			Providers:    []ProviderConfig{{ID: "p1", BaseURL: server.URL}},
			Models:       []ModelConfig{{ID: "model-a", ProviderID: "p1"}},
		},
		client: server.Client(),
	}
	_, err := p.stream(context.Background(), &pluginsdk.Request{ID: "test"}, &streamReq{
		Model: "model-a",
		Messages: []pluginsdk.ChatMessage{{
			Role:  pluginsdk.RoleUser,
			Text:  "hi",
			Files: []pluginsdk.File{{Name: "a.png", Mime: "image/png", Data: []byte("x")}},
		}},
	})
	if pluginsdk.Code(err) != codeLLMVisionUnsupported {
		t.Fatalf("code = %q err = %v, want %s", pluginsdk.Code(err), err, codeLLMVisionUnsupported)
	}

	// vision 模型放行（后续会因上游挂起而超时，但错误码不是 vision）。
	p.cfg.Models[0].Capabilities.Vision = true
	idleCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err = p.stream(idleCtx, &pluginsdk.Request{ID: "test"}, &streamReq{
		Model: "model-a",
		Messages: []pluginsdk.ChatMessage{{
			Role:  pluginsdk.RoleUser,
			Text:  "hi",
			Files: []pluginsdk.File{{Name: "a.png", Mime: "image/png", Data: []byte("x")}},
		}},
	})
	if pluginsdk.Code(err) == codeLLMVisionUnsupported {
		t.Fatal("vision model must accept images")
	}
}

func TestStripToolImagesKeepsUserAttachments(t *testing.T) {
	messages := []pluginsdk.ChatMessage{
		{
			Role:  pluginsdk.RoleUser,
			Text:  "look",
			Files: []pluginsdk.File{{Name: "user.png", Mime: "image/png", Data: []byte("x")}},
		},
		{
			Role:  pluginsdk.RoleTool,
			Text:  "Screenshot captured.",
			Files: []pluginsdk.File{{Name: "shot.png", Mime: "image/png", Data: []byte("y")}},
		},
	}
	out := stripToolImages(messages)
	if len(out[0].Files) != 1 {
		t.Fatal("user attachments must be preserved")
	}
	if len(out[1].Files) != 0 {
		t.Fatal("tool attachments must be dropped")
	}
	if !strings.Contains(out[1].Text, "no vision capability") {
		t.Fatalf("tool text = %q, want an omission note", out[1].Text)
	}
	if len(messages[1].Files) != 1 {
		t.Fatal("stripToolImages must not mutate its input")
	}
}

func TestStreamPerRequestThinkingEffortOverride(t *testing.T) {
	var requestBody []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestBody, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer server.Close()

	p := newTestPlugin(t, config{
		DefaultModel: "model-a",
		Providers:    []ProviderConfig{{ID: "p1", BaseURL: server.URL}},
		Models: []ModelConfig{{
			ID:             "model-a",
			ProviderID:     "p1",
			ThinkingEffort: "high",
		}},
	})
	p.client = server.Client()
	if _, err := p.stream(context.Background(), &pluginsdk.Request{ID: "test"}, &streamReq{
		Model:          "model-a",
		ThinkingEffort: "low",
		Messages:       []pluginsdk.ChatMessage{{Role: pluginsdk.RoleUser, Text: "hi"}},
	}); err != nil {
		t.Fatalf("stream: %v", err)
	}
	if !strings.Contains(string(requestBody), `"reasoning_effort":"low"`) ||
		strings.Contains(string(requestBody), `"reasoning_effort":"high"`) {
		t.Fatalf("request body = %s, want low override", requestBody)
	}
}

func TestStreamPerRequestTimeoutOverride(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		<-r.Context().Done()
	}))
	defer server.Close()

	// 全局 request_timeout=60s，请求覆盖为 50ms：应快速超时而不是等 60s。
	p := &plugin{
		cfg: config{
			DefaultModel:        "model-a",
			Providers:           []ProviderConfig{{ID: "p1", BaseURL: server.URL}},
			Models:              []ModelConfig{{ID: "model-a", ProviderID: "p1"}},
			RequestTimeoutMS:    60000,
			StreamIdleTimeoutMS: 600000,
		},
		client: server.Client(),
	}
	start := time.Now()
	_, err := p.stream(context.Background(), &pluginsdk.Request{ID: "test"}, &streamReq{
		Model:            "model-a",
		Messages:         []pluginsdk.ChatMessage{{Role: pluginsdk.RoleUser, Text: "hi"}},
		RequestTimeoutMS: 50,
	})
	if pluginsdk.Code(err) != codeLLMTimeout {
		t.Fatalf("code = %q err = %v, want %s", pluginsdk.Code(err), err, codeLLMTimeout)
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Fatalf("override not applied, stream took %s", elapsed)
	}

	// 全局 idle=600s，请求覆盖为 50ms：空闲超时同样快速生效。
	p.cfg.StreamIdleTimeoutMS = 600000
	p.cfg.RequestTimeoutMS = 60000
	_, err = p.stream(context.Background(), &pluginsdk.Request{ID: "test"}, &streamReq{
		Model:               "model-a",
		Messages:            []pluginsdk.ChatMessage{{Role: pluginsdk.RoleUser, Text: "hi"}},
		StreamIdleTimeoutMS: 50,
	})
	if pluginsdk.Code(err) != codeLLMTimeout {
		t.Fatalf("idle override code = %q err = %v, want %s", pluginsdk.Code(err), err, codeLLMTimeout)
	}
}

func TestCacheUsageCompatibility(t *testing.T) {
	for _, tc := range []struct {
		extra string
		want  int
	}{
		{`"prompt_cache_hit_tokens":12`, 12},
		{`"prompt_cache_hit_tokens":9,"prompt_tokens_details":{"cached_tokens":0}`, 0},
		{`"prompt_tokens_details":{}`, -1},
		{`"prompt_cache_hit_tokens":21`, -1},
	} {
		stream := `data: {"choices":[],"usage":{"prompt_tokens":20,"completion_tokens":3,` + tc.extra + "}}\n\ndata: [DONE]\n\n"
		_, u, err := readSSE(strings.NewReader(stream), func(string, string) error { return nil })
		if err != nil || u.TotalTokens != 23 || (tc.want < 0) != (u.CachedTokens == nil) || (u.CachedTokens != nil && *u.CachedTokens != tc.want) {
			t.Errorf("%s got %+v, err=%v", tc.extra, u, err)
		}
	}
}

func TestFinalOnlyStreamHasNoChunkPublisher(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, `data: {"choices":[{"delta":{"content":"answer","reasoning":"thought"}}]}

data: [DONE]

`)
	}))
	defer server.Close()
	// No SDK is attached. A single attempt to emit a chunk fails this test.
	p := &plugin{cfg: config{DefaultModel: "m", Providers: []ProviderConfig{{ID: "p", BaseURL: server.URL}}, Models: []ModelConfig{{ID: "m", ProviderID: "p"}}}, client: server.Client()}
	var req streamReq
	if err := json.Unmarshal([]byte(`{"model":"m","meta":{"final_only":true},"messages":[{"role":"user","text":"question"}]}`), &req); err != nil {
		t.Fatal(err)
	}
	out, err := p.stream(context.Background(), &pluginsdk.Request{ID: "test"}, &req)
	if err != nil || len(out.Messages) != 1 || out.Messages[0].Text != "answer" || out.Messages[0].Reasoning != "thought" {
		t.Fatalf("output %+v %v", out, err)
	}
}
