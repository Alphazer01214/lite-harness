package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

type providerRequest struct {
	Arguments json.RawMessage `json:"arguments,omitempty"`
	SessionID string          `json:"session_id,omitempty"`
	Workspace string          `json:"workspace,omitempty"`
	CallID    string          `json:"call_id,omitempty"`
	Meta      json.RawMessage `json:"meta,omitempty"`
}

type toolResult struct {
	Content   string           `json:"content"`
	IsError   bool             `json:"is_error"`
	Truncated bool             `json:"truncated"`
	Meta      json.RawMessage  `json:"meta,omitempty"`
	Files     []pluginsdk.File `json:"files,omitempty"`
}

type toolInfo struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
	Method      string          `json:"method"`
}

type infoResponse struct {
	Capability string     `json:"capability"`
	Tools      []toolInfo `json:"tools"`
}

type regionArg struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

type screenshotArgs struct {
	WindowID *uint64    `json:"window_id,omitempty"`
	Region   *regionArg `json:"region,omitempty"`
	MaxWidth int        `json:"max_width,omitempty"`
	Inline   *bool      `json:"inline,omitempty"`
}

type mouseArgs struct {
	Action         string `json:"action"`
	X              *int   `json:"x,omitempty"`
	Y              *int   `json:"y,omitempty"`
	ToX            *int   `json:"to_x,omitempty"`
	ToY            *int   `json:"to_y,omitempty"`
	Amount         int    `json:"amount,omitempty"`
	Horizontal     bool   `json:"horizontal,omitempty"`
	FromScreenshot bool   `json:"from_screenshot,omitempty"`
}

type keyboardArgs struct {
	Action string `json:"action"`
	Text   string `json:"text,omitempty"`
	Keys   string `json:"keys,omitempty"`
}

type windowListArgs struct {
	IncludeHidden bool `json:"include_hidden,omitempty"`
}

type windowFocusArgs struct {
	WindowID uint64 `json:"window_id"`
}

type browserLaunchArgs struct {
	URL      string `json:"url,omitempty"`
	Headless *bool  `json:"headless,omitempty"`
}

type browserConnectArgs struct {
	Endpoint string `json:"endpoint,omitempty"`
	WSURL    string `json:"ws_url,omitempty"`
	TargetID string `json:"target_id,omitempty"`
	NewTab   *bool  `json:"new_tab,omitempty"`
}

type browserNavigateArgs struct {
	URL       string `json:"url"`
	TimeoutMS int    `json:"timeout_ms,omitempty"`
}

type browserSnapshotArgs struct {
	MaxElements int `json:"max_elements,omitempty"`
}

type browserClickArgs struct {
	Ref        string `json:"ref,omitempty"`
	Selector   string `json:"selector,omitempty"`
	X          *int   `json:"x,omitempty"`
	Y          *int   `json:"y,omitempty"`
	Button     string `json:"button,omitempty"`
	ClickCount int    `json:"click_count,omitempty"`
}

type browserTypeArgs struct {
	Ref      string `json:"ref,omitempty"`
	Selector string `json:"selector,omitempty"`
	Text     string `json:"text"`
	Clear    bool   `json:"clear,omitempty"`
	Submit   bool   `json:"submit,omitempty"`
}

type browserPressArgs struct {
	Keys string `json:"keys"`
}

type browserEvalArgs struct {
	Expression   string `json:"expression"`
	AwaitPromise *bool  `json:"await_promise,omitempty"`
}

type browserScreenshotArgs struct {
	FullPage bool  `json:"full_page,omitempty"`
	Inline   *bool `json:"inline,omitempty"`
}

type browserCloseArgs struct{}

func decodeProviderRequest(req *pluginsdk.Request) (*providerRequest, error) {
	if req == nil || len(req.Payload) == 0 {
		return nil, pluginsdk.ErrCode(pluginsdk.CodeBadArguments, "payload is required")
	}
	var input providerRequest
	if err := json.Unmarshal(req.Payload, &input); err != nil {
		return nil, pluginsdk.ErrCode(pluginsdk.CodeBadArguments, err.Error())
	}
	if len(input.Arguments) == 0 {
		input.Arguments = json.RawMessage(`{}`)
	}
	return &input, nil
}

func decodeArgs(raw json.RawMessage, dst any) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		trimmed = []byte(`{}`)
	}
	if bytes.Equal(trimmed, []byte("null")) {
		return errors.New("arguments must be a JSON object")
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("unexpected trailing JSON")
		}
		return err
	}
	return nil
}

func checkContext(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return pluginsdk.ErrCode(pluginsdk.CodeCallDeadlineExceeded, "call deadline exceeded")
		}
		return pluginsdk.ErrCode(pluginsdk.CodeCallCancelled, "call cancelled")
	}
	return nil
}

func badArguments(format string, args ...any) error {
	return pluginsdk.ErrCode(pluginsdk.CodeBadArguments, fmt.Sprintf(format, args...))
}

func success(content string, meta any) toolResult {
	var raw json.RawMessage
	if meta != nil {
		raw, _ = json.Marshal(meta)
	}
	return toolResult{Content: content, Meta: raw}
}

func failure(code, message string) toolResult {
	meta, _ := json.Marshal(map[string]string{"code": code})
	return toolResult{Content: message, IsError: true, Meta: meta}
}

func marshalResult(result toolResult, err error) (json.RawMessage, error) {
	if err != nil {
		return nil, err
	}
	return json.Marshal(result)
}

func normalizedAction(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}
