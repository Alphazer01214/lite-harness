//go:build darwin

package main

import (
	"os"
	"testing"
)

func requireDarwinSmoke(t *testing.T) {
	if os.Getenv("COMPUTER_TOOL_SMOKE") != "1" {
		t.Skip("set COMPUTER_TOOL_SMOKE=1 to run macOS desktop smoke tests")
	}
}

func TestDarwinScreenInfoSmoke(t *testing.T) {
	requireDarwinSmoke(t)
	info, err := getScreenInfo()
	if err != nil {
		t.Fatalf("screen info: %v", err)
	}
	if info.ScreenWidth <= 0 || info.ScreenHeight <= 0 {
		t.Fatalf("screen size = %dx%d", info.ScreenWidth, info.ScreenHeight)
	}
	if info.VirtualWidth <= 0 || info.VirtualHeight <= 0 {
		t.Fatalf("virtual size = %dx%d", info.VirtualWidth, info.VirtualHeight)
	}
	if info.Monitors <= 0 {
		t.Fatalf("monitors = %d", info.Monitors)
	}
	t.Logf("screen=%dx%d virtual=(%d,%d) %dx%d monitors=%d dpi=%d cursor=(%d,%d)",
		info.ScreenWidth, info.ScreenHeight,
		info.VirtualX, info.VirtualY, info.VirtualWidth, info.VirtualHeight,
		info.Monitors, info.DPI, info.CursorX, info.CursorY)
}

func TestDarwinCaptureSmoke(t *testing.T) {
	requireDarwinSmoke(t)
	img, captured, err := captureScreenImage(&screenRect{X: 0, Y: 0, Width: 64, Height: 64})
	if err != nil {
		t.Fatalf("capture screen: %v", err)
	}
	if captured.Width != 64 || captured.Height != 64 {
		t.Fatalf("captured rect = %+v", captured)
	}
	if img.Bounds().Dx() <= 0 || img.Bounds().Dy() <= 0 {
		t.Fatalf("capture size = %v", img.Bounds())
	}
	t.Logf("captured rect=%+v image=%v", captured, img.Bounds())
}

func TestDarwinWindowListSmoke(t *testing.T) {
	requireDarwinSmoke(t)
	windows, err := listWindows(false)
	if err != nil {
		t.Fatalf("list windows: %v", err)
	}
	t.Logf("visible windows: %d", len(windows))
	for index, window := range windows {
		if index >= 5 {
			break
		}
		t.Logf("id=%d title=%q class=%q rect=%+v minimized=%t foreground=%t",
			window.ID, window.Title, window.Class, window.Rect, window.Minimized, window.Foreground)
	}
}
