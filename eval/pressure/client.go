// Package main 是 B 线压测客户端（BENCHMARK.md 4.2）。
// 走真实 /bridge/call 与 /bridge/events，输出 summary.json 与 monitor.csv。
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Alphazer01214/lite-harness/protocol"
)

// Client 是 Host Web Bridge 的压测客户端。
type Client struct {
	Base string
	HTTP *http.Client
}

func (c *Client) httpc() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{}
}

// CallResult 是一次同步调用（POST /bridge/call）的结果。
type CallResult struct {
	Response   *protocol.Frame
	EventCount int
}

// Unary 一次同步调用，读完整条 NDJSON 流后返回最终 res。
func (c *Client) Unary(ctx context.Context, id, capability, method string, payload json.RawMessage) (*CallResult, error) {
	body, err := json.Marshal(map[string]any{
		"version":    1,
		"id":         id,
		"type":       protocol.FrameRequest,
		"capability": capability,
		"method":     method,
		"payload":    payload,
	})
	if err != nil {
		return nil, err
	}
	url := strings.TrimRight(c.Base, "/") + "/bridge/call"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.httpc().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	result := &CallResult{}
	decoder := json.NewDecoder(resp.Body)
	for {
		var frame protocol.Frame
		if err := decoder.Decode(&frame); err != nil {
			if err == io.EOF {
				break
			}
			return nil, err
		}
		if frame.Type == protocol.FrameEvent {
			result.EventCount++
			continue
		}
		if frame.Type == protocol.FrameResponse {
			result.Response = &frame
			break
		}
	}
	if result.Response == nil {
		return nil, fmt.Errorf("stream ended without response")
	}
	return result, nil
}

// SessionCreate 建会话，返回会话 ID。
func (c *Client) SessionCreate(ctx context.Context, title, workspace string) (string, error) {
	payload, _ := json.Marshal(map[string]any{
		"title":     title,
		"workspace": workspace,
		"origin":    "agent",
	})
	res, err := c.Unary(ctx, fmt.Sprintf("pressure-create-%d", time.Now().UnixNano()), "session", "create", payload)
	if err != nil {
		return "", err
	}
	if res.Response.ErrorCode != "" {
		return "", fmt.Errorf("session.create: %s", res.Response.ErrorMsg)
	}
	var out struct {
		SessionId string `json:"session_id"`
	}
	if err := json.Unmarshal(res.Response.Payload, &out); err != nil {
		return "", err
	}
	if out.SessionId == "" {
		return "", fmt.Errorf("session.create returned no session_id")
	}
	return out.SessionId, nil
}

// AppendResult 是一次 session.append 的结果。
type AppendResult struct {
	Seqs    []int
	NextSeq int
}

// Append 追加一批 Facts，返回序号。
func (c *Client) Append(ctx context.Context, sessionID, factType, role, text string) (*AppendResult, error) {
	return c.AppendFacts(ctx, sessionID, []map[string]any{
		{"type": factType, "role": role, "text_content": text},
	})
}

// AppendFacts 追加任意形状的一批 Facts，返回序号。
func (c *Client) AppendFacts(ctx context.Context, sessionID string, facts []map[string]any) (*AppendResult, error) {
	payload, err := json.Marshal(map[string]any{
		"session_id": sessionID,
		"facts":      facts,
	})
	if err != nil {
		return nil, err
	}
	res, err := c.Unary(ctx, fmt.Sprintf("pressure-append-%d", time.Now().UnixNano()), "session", "append", payload)
	if err != nil {
		return nil, err
	}
	if res.Response.ErrorCode != "" {
		return nil, fmt.Errorf("session.append: %s", res.Response.ErrorMsg)
	}
	var out AppendResult
	if err := json.Unmarshal(res.Response.Payload, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// EventSub 是一条 SSE 订阅（GET /bridge/events）。
type EventSub struct {
	names  chan string
	cancel context.CancelFunc
	closed atomic.Bool
	count  atomic.Int64
	wg     sync.WaitGroup
}

// Events 返回事件名通道（尽力计数，消费者跟不上只丢观察，不丢计数）。
func (s *EventSub) Events() <-chan string { return s.names }

// Count 返回累计收到的事件数。
func (s *EventSub) Count() int64 { return s.count.Load() }

// Close 取消订阅并等待读循环退出。
func (s *EventSub) Close() {
	if s.closed.CompareAndSwap(false, true) {
		s.cancel()
		s.wg.Wait()
	}
}

// Subscribe 开一条 SSE 订阅。stopReads 为 true 时挂起读取，模拟慢客户端。
func (c *Client) Subscribe(ctx context.Context, stopReads bool) (*EventSub, error) {
	subCtx, cancel := context.WithCancel(ctx)
	url := strings.TrimRight(c.Base, "/") + "/bridge/events"
	req, err := http.NewRequestWithContext(subCtx, http.MethodGet, url, nil)
	if err != nil {
		cancel()
		return nil, err
	}
	resp, err := c.httpc().Do(req)
	if err != nil {
		cancel()
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		cancel()
		resp.Body.Close()
		return nil, fmt.Errorf("subscribe: HTTP %d", resp.StatusCode)
	}
	sub := &EventSub{names: make(chan string, 4096), cancel: cancel}
	sub.wg.Add(1)
	go func() {
		defer sub.wg.Done()
		defer resp.Body.Close()
		if stopReads {
			// 模拟慢客户端：连上但不读，直到取消。
			<-subCtx.Done()
			return
		}
		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 0, 1<<16), 1<<22)
		for scanner.Scan() {
			line := scanner.Text()
			if !strings.HasPrefix(line, "event:") {
				continue
			}
			name := strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			sub.count.Add(1)
			select {
			case sub.names <- name:
			default:
			}
		}
	}()
	return sub, nil
}
