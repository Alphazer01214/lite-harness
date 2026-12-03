package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
)

type cdpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    string `json:"data,omitempty"`
}

type cdpMessage struct {
	ID        int64           `json:"id,omitempty"`
	Method    string          `json:"method,omitempty"`
	Params    json.RawMessage `json:"params,omitempty"`
	Result    json.RawMessage `json:"result,omitempty"`
	Error     *cdpError       `json:"error,omitempty"`
	SessionID string          `json:"sessionId,omitempty"`
}

type cdpClient struct {
	ws *wsConn

	mu      sync.Mutex
	nextID  int64
	pending map[int64]chan cdpMessage
	closed  bool
	err     error
}

func newCDPClient(ws *wsConn) *cdpClient {
	client := &cdpClient{
		ws:      ws,
		pending: make(map[int64]chan cdpMessage),
	}
	go client.readLoop()
	return client
}

func (c *cdpClient) readLoop() {
	for {
		_, data, err := c.ws.ReadMessage()
		if err != nil {
			c.fail(err)
			return
		}
		var message cdpMessage
		if err := json.Unmarshal(data, &message); err != nil {
			continue
		}
		if message.ID == 0 {
			continue
		}
		c.mu.Lock()
		waiter := c.pending[message.ID]
		delete(c.pending, message.ID)
		c.mu.Unlock()
		if waiter != nil {
			select {
			case waiter <- message:
			default:
			}
		}
	}
}

func (c *cdpClient) call(ctx context.Context, sessionID, method string, params any, out any) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	var encodedParams json.RawMessage
	if params != nil {
		encoded, err := json.Marshal(params)
		if err != nil {
			return err
		}
		encodedParams = encoded
	}

	c.mu.Lock()
	if c.closed {
		err := c.err
		c.mu.Unlock()
		if err != nil {
			return fmt.Errorf("browser connection is closed: %v", err)
		}
		return errors.New("browser connection is closed")
	}
	c.nextID++
	id := c.nextID
	waiter := make(chan cdpMessage, 1)
	c.pending[id] = waiter
	c.mu.Unlock()

	message := map[string]any{
		"id":     id,
		"method": method,
	}
	if sessionID != "" {
		message["sessionId"] = sessionID
	}
	if len(encodedParams) > 0 {
		message["params"] = encodedParams
	}
	payload, err := json.Marshal(message)
	if err != nil {
		c.remove(id)
		return err
	}
	if err := c.ws.WriteText(payload); err != nil {
		c.remove(id)
		return err
	}

	select {
	case response, ok := <-waiter:
		if !ok {
			return errors.New("browser connection is closed")
		}
		if response.Error != nil {
			return fmt.Errorf("cdp %s: %s (code %d)", method, response.Error.Message, response.Error.Code)
		}
		if out != nil && len(response.Result) > 0 {
			if err := json.Unmarshal(response.Result, out); err != nil {
				return fmt.Errorf("decode cdp %s result: %w", method, err)
			}
		}
		return nil
	case <-ctx.Done():
		c.remove(id)
		return ctx.Err()
	}
}

func (c *cdpClient) remove(id int64) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}

func (c *cdpClient) fail(err error) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	c.err = err
	pending := c.pending
	c.pending = make(map[int64]chan cdpMessage)
	c.mu.Unlock()

	for _, waiter := range pending {
		close(waiter)
	}
}

func (c *cdpClient) close() {
	_ = c.ws.Close()
	c.fail(errors.New("browser connection closed"))
}
