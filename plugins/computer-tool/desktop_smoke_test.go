//go:build windows

package main

import (
	"bytes"
	"image/png"
	"os"
	"testing"
)

func requireSmoke(t *testing.T) {
	if os.Getenv("COMPUTER_TOOL_SMOKE") != "1" {
		t.Skip("set COMPUTER_TOOL_SMOKE=1 to run desktop smoke tests")
	}
}

func TestCaptureScreenSmoke(t *testing.T) {
	requireSmoke(t)
	img, captured, err := captureScreenImage(&screenRect{X: 0, Y: 0, Width: 64, Height: 64})
	if err != nil {
		t.Fatalf("capture screen: %v", err)
	}
	if captured.Width != 64 || captured.Height != 64 {
		t.Fatalf("captured rect = %+v", captured)
	}
	if img.Bounds().Dx() != 64 || img.Bounds().Dy() != 64 {
		t.Fatalf("capture size = %v", img.Bounds())
	}
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	if buffer.Len() == 0 {
		t.Fatal("empty png")
	}
}

func TestListWindowsSmoke(t *testing.T) {
	requireSmoke(t)
	windows, err := listWindows(false)
	if err != nil {
		t.Fatalf("list windows: %v", err)
	}
	t.Logf("visible windows: %d", len(windows))
	for index, window := range windows {
		if index >= 5 {
			break
		}
		t.Logf("id=%d title=%q class=%q", window.ID, window.Title, window.Class)
	}
}
