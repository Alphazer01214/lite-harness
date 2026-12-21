package host

import (
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/Alphazer01214/lite-harness/internal/plugin"
)

func TestCloseReapsMultipleUnresponsivePlugins(t *testing.T) {
	if os.Getenv("LITEHARNESS_TEST_IGNORE_EOF") == "1" {
		time.Sleep(30 * time.Second)
		return
	}
	h := New(plugin.Discoveries{}, nil)
	for _, name := range []string{"first", "second"} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestCloseReapsMultipleUnresponsivePlugins$")
		cmd.Env = append(os.Environ(), "LITEHARNESS_TEST_IGNORE_EOF=1")
		stdin, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Kill() })
		done := make(chan struct{})
		h.plugins[name] = &proc{cmd: cmd, stdin: stdin, done: done}
		go func() {
			_ = cmd.Wait()
			close(done)
		}()
	}
	closed := make(chan struct{})
	go func() {
		h.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(3 * DefaultShutdownGrace):
		t.Fatal("shutdown stalled with multiple plugins ignoring EOF")
	}
	for name, p := range h.plugins {
		select {
		case <-p.done:
		default:
			t.Errorf("plugin %s still running", name)
		}
	}
}
