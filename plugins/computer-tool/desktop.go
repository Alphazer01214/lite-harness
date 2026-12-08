package main

import "errors"

// errPlatformUnsupported marks desktop operations that this build platform
// cannot perform. Handlers map it to the platform_unsupported tool error.
var (
	errPlatformUnsupported = errors.New("desktop control is not implemented on this platform")
	errPermissionDenied    = errors.New("desktop permission denied")
)

type screenRect struct {
	X      int
	Y      int
	Width  int
	Height int
}

type windowInfo struct {
	ID         uint64     `json:"id"`
	Title      string     `json:"title"`
	Class      string     `json:"class"`
	Rect       screenRect `json:"rect"`
	Visible    bool       `json:"visible"`
	Minimized  bool       `json:"minimized"`
	Foreground bool       `json:"foreground"`
}

// shotGeometry maps coordinates in the last screenshot back to virtual-screen
// pixels. Handlers use it when the model passes from_screenshot=true.
type shotGeometry struct {
	OriginX      int
	OriginY      int
	ScreenWidth  int
	ScreenHeight int
	ImageWidth   int
	ImageHeight  int
}

type screenInfoResult struct {
	ScreenWidth   int `json:"screen_width"`
	ScreenHeight  int `json:"screen_height"`
	VirtualX      int `json:"virtual_x"`
	VirtualY      int `json:"virtual_y"`
	VirtualWidth  int `json:"virtual_width"`
	VirtualHeight int `json:"virtual_height"`
	CursorX       int `json:"cursor_x"`
	CursorY       int `json:"cursor_y"`
	Monitors      int `json:"monitors"`
	DPI           int `json:"dpi"`
}

func intersectRect(value, bounds screenRect) screenRect {
	left := maxInt(value.X, bounds.X)
	top := maxInt(value.Y, bounds.Y)
	right := minInt(value.X+value.Width, bounds.X+bounds.Width)
	bottom := minInt(value.Y+value.Height, bounds.Y+bounds.Height)
	return screenRect{X: left, Y: top, Width: right - left, Height: bottom - top}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
