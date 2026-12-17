//go:build integration

package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Alphazer01214/lite-harness/internal/host"
	discovery "github.com/Alphazer01214/lite-harness/internal/plugin"
	"github.com/Alphazer01214/lite-harness/internal/webui"
	"github.com/gorilla/websocket"
)

// Run with the built Session plugin, a selected workspace and no other Host.
// This checks the real plugin pipe, mount ownership and browser wire together.
func TestDistSessionPush(t *testing.T) {
	root, err := filepath.Abs("../../dist/plugins")
	if err != nil {
		t.Fatal(err)
	}
	var found discovery.Discoveries
	for _, d := range discovery.ScanRoot(root).Plugins {
		if d.Manifest.Name == "session" {
			found.Plugins = append(found.Plugins, d)
		}
	}
	if len(found.Plugins) != 1 {
		t.Fatal("build the session plugin first")
	}
	registry, _ := webui.NewRegistry(found)
	h := host.New(found, nil)
	defer h.Close()
	h.SetPluginDir(root)
	bridge := webui.NewServer(registry, h)
	h.SetUIPublisher(bridge)
	h.Start()
	server := httptest.NewServer(bridge.Handler())
	defer server.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/bridge/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.WriteJSON(map[string]string{"type": "subscribe", "channel": "ui"}); err != nil {
		t.Fatal(err)
	}
	read := func(kind string) sessionChanges {
		t.Helper()
		if err := conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
			t.Fatal(err)
		}
		for {
			var frame struct {
				Type, Name string
				Data       struct {
					Mount   webui.MountRef
					Payload sessionChanges
				}
			}
			if err := conn.ReadJSON(&frame); err != nil {
				t.Fatal(err)
			}
			if frame.Type != kind {
				continue
			}
			if kind == "event" && (frame.Name != "ui.state" || frame.Data.Mount.ID != "chat") {
				continue
			}
			return frame.Data.Payload
		}
	}
	read("subscribed")
	call := func(method string, in any) json.RawMessage {
		t.Helper()
		body, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		res, err := h.CallWithEvents(ctx, "webui", "session", method, body, nil)
		// Startup returns before host.register completes. No handler has
		// executed while the route is missing.
		for errors.Is(err, host.ErrMethodNotFound) && ctx.Err() == nil {
			time.Sleep(20 * time.Millisecond)
			res, err = h.CallWithEvents(ctx, "webui", "session", method, body, nil)
		}
		if err != nil {
			t.Fatal(err)
		}
		if res.ErrorCode != "" {
			t.Fatalf("%s: %s", method, res.ErrorCode)
		}
		return res.Payload
	}
	var created Meta
	if err := json.Unmarshal(call("create", createReq{Title: "Session push integration check"}), &created); err != nil || created.SessionId == "" {
		t.Fatal("no session created", err)
	}
	id := created.SessionId
	defer func() {
		call("delete", deleteReq{SessionId: id})
		if !t.Failed() {
			batch := read("event")
			if len(batch.Deleted) != 1 || batch.Deleted[0] != id {
				t.Error("missing delete")
			}
		}
	}()
	call("append", appendReq{SessionId: id, Facts: []factIn{{Type: TypeMessage, Role: "user", TextContent: "first"}, {Type: TypeMessage, Role: "assistant", TextContent: "reply"}}})
	var history string
	for {
		b := read("event")
		if len(b.Sessions) == 1 && b.Sessions[0].SessionId == id && b.Sessions[0].MessageCnt == 2 {
			history = b.Sessions[0].HistoryID
			break
		}
	}
	call("truncate", truncateReq{SessionId: id, AfterSeq: 1})
	changed := read("event")
	if len(changed.Sessions) != 1 || changed.Sessions[0].HistoryID == history || changed.Sessions[0].MessageCnt != 1 {
		t.Fatal("missing rollback")
	}
}
