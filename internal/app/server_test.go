package app

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestServerLifecycle(t *testing.T) {
	t.Setenv("LITEHARNESS_LOG_FILE", "")
	dir := t.TempDir()
	s, err := start("127.0.0.1:0", "test", dir, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)

	client := http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(s.URL + "bridge/bootstrap")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var bootstrap struct{ Version int }
	if err := json.NewDecoder(resp.Body).Decode(&bootstrap); err != nil || bootstrap.Version != 1 {
		t.Fatalf("bootstrap = %+v, err = %v", bootstrap, err)
	}
	address := resp.Request.URL.Host
	if duplicate, err := start(address, "test", dir, ""); err == nil {
		duplicate.Close()
		t.Fatal("second server started on an occupied port")
	}

	ws, _, err := websocket.DefaultDialer.Dial("ws://"+address+"/bridge/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	s.Close()
	s.Close()
	select {
	case err, ok := <-s.Errors:
		if ok {
			t.Fatalf("unexpected Serve error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Serve did not finish")
	}
	if err := ws.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ws.ReadMessage(); err == nil || os.IsTimeout(err) {
		t.Fatalf("expected a closed WebSocket, got %v", err)
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		t.Fatalf("listener not released: %v", err)
	}
	listener.Close()
}
