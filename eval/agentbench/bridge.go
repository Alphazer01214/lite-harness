// Package agentbench 是 A 线 Agent 评测的驱动与采集库。
// 它经 Web Bridge 驱动 loop.turn；平台包不得引用本包。
package agentbench

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Alphazer01214/lite-harness/protocol"
)

// Bridge 是 Web Bridge 的任务式调用客户端。
type Bridge struct {
	// BaseURL 形如 http://127.0.0.1:2333。
	BaseURL string
	Client  *http.Client
}

func (b *Bridge) httpc() *http.Client {
	if b.Client != nil {
		return b.Client
	}
	return &http.Client{}
}

// StartCall 发起一次任务式调用（POST /bridge/calls）。
// 调用由 Host 持有，客户端断开不影响执行，可随时 attach 补收。
func (b *Bridge) StartCall(ctx context.Context, callID, capability, method string, payload json.RawMessage) error {
	if callID == "" || capability == "" || method == "" {
		return fmt.Errorf("call id, capability and method are required")
	}
	body, err := json.Marshal(map[string]any{
		"version":    1,
		"id":         callID,
		"type":       protocol.FrameRequest,
		"capability": capability,
		"method":     method,
		"payload":    payload,
	})
	if err != nil {
		return err
	}
	url := strings.TrimRight(b.BaseURL, "/") + "/bridge/calls"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := b.httpc().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("start call: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return nil
}

// StreamEvent 是附着流里的一条事件。
type StreamEvent struct {
	Seq   uint64
	Frame *protocol.Frame
}

// StreamResult 是附着流的终态。
type StreamResult struct {
	SessionID   string
	Status      string
	Truncated   bool
	StartedAt   time.Time
	FinishedAt  time.Time
	Response    *protocol.Frame
	EventCount  int
	EventMethod map[string]int
}

// Attach 附着到调用事件流（GET /bridge/calls/{id}），先重放后实时，
// 直到 result 信封。onEvent 可为 nil。
func (b *Bridge) Attach(ctx context.Context, callID string, after uint64, onEvent func(StreamEvent)) (*StreamResult, error) {
	url := fmt.Sprintf("%s/bridge/calls/%s?after=%s",
		strings.TrimRight(b.BaseURL, "/"), callID, strconv.FormatUint(after, 10))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := b.httpc().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("attach: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}

	result := &StreamResult{EventMethod: map[string]int{}}
	decoder := json.NewDecoder(resp.Body)
	for {
		var envelope struct {
			Version   int             `json:"version"`
			Type      string          `json:"type"`
			CallID    string          `json:"call_id"`
			SessionID string          `json:"session_id"`
			Status    string          `json:"status"`
			Seq       uint64          `json:"seq"`
			Event     *protocol.Frame `json:"event"`
			Response  *protocol.Frame `json:"response"`
			Truncated bool            `json:"truncated"`
			StartedAt int64           `json:"started_at"`
			FinishedAt int64          `json:"finished_at"`
		}
		if err := decoder.Decode(&envelope); err != nil {
			if err == io.EOF {
				return nil, fmt.Errorf("attach: stream ended without result")
			}
			return nil, err
		}
		switch envelope.Type {
		case "replay":
			result.SessionID = envelope.SessionID
			result.Truncated = envelope.Truncated
			if envelope.StartedAt > 0 {
				result.StartedAt = time.UnixMilli(envelope.StartedAt)
			}
		case "event":
			result.EventCount++
			if envelope.Event != nil {
				result.EventMethod[envelope.Event.Method]++
			}
			if onEvent != nil {
				onEvent(StreamEvent{Seq: envelope.Seq, Frame: envelope.Event})
			}
		case "result":
			result.Status = envelope.Status
			result.Response = envelope.Response
			if envelope.FinishedAt > 0 {
				result.FinishedAt = time.UnixMilli(envelope.FinishedAt)
			}
			return result, nil
		}
	}
}

// Call 发起并附着到结束，返回事件流终态。
func (b *Bridge) Call(ctx context.Context, callID, capability, method string, payload json.RawMessage, onEvent func(StreamEvent)) (*StreamResult, error) {
	if err := b.StartCall(ctx, callID, capability, method, payload); err != nil {
		return nil, err
	}
	return b.Attach(ctx, callID, 0, onEvent)
}
