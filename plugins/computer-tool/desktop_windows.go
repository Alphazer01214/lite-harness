//go:build windows

package main

import (
	"fmt"
	"image"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	smCXScreen        = 0
	smCYScreen        = 1
	smXVirtualScreen  = 76
	smYVirtualScreen  = 77
	smCXVirtualScreen = 78
	smCYVirtualScreen = 79
	smCMonitors       = 80

	srcCopy      = 0x00CC0020
	biRGB        = 0
	dibRGBColors = 0

	swRestore = 9

	inputMouse    = 0
	inputKeyboard = 1

	mouseMove       = 0x0001
	mouseLeftDown   = 0x0002
	mouseLeftUp     = 0x0004
	mouseRightDown  = 0x0008
	mouseRightUp    = 0x0010
	mouseMiddleDown = 0x0020
	mouseMiddleUp   = 0x0040
	mouseWheel      = 0x0800
	mouseHWheel     = 0x1000

	keyExtended = 0x0001
	keyUpFlag   = 0x0002
	keyUnicode  = 0x0004

	maxWindowEntries = 200
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procGetSystemMetrics       = user32.NewProc("GetSystemMetrics")
	procGetDC                  = user32.NewProc("GetDC")
	procReleaseDC              = user32.NewProc("ReleaseDC")
	procGetCursorPos           = user32.NewProc("GetCursorPos")
	procSetCursorPos           = user32.NewProc("SetCursorPos")
	procSendInput              = user32.NewProc("SendInput")
	procEnumWindows            = user32.NewProc("EnumWindows")
	procIsWindow               = user32.NewProc("IsWindow")
	procIsWindowVisible        = user32.NewProc("IsWindowVisible")
	procIsIconic               = user32.NewProc("IsIconic")
	procGetWindowTextLengthW   = user32.NewProc("GetWindowTextLengthW")
	procGetWindowTextW         = user32.NewProc("GetWindowTextW")
	procGetClassNameW          = user32.NewProc("GetClassNameW")
	procGetWindowRect          = user32.NewProc("GetWindowRect")
	procGetForegroundWindow    = user32.NewProc("GetForegroundWindow")
	procSetForegroundWindow    = user32.NewProc("SetForegroundWindow")
	procShowWindow             = user32.NewProc("ShowWindow")
	procBringWindowToTop       = user32.NewProc("BringWindowToTop")
	procAttachThreadInput      = user32.NewProc("AttachThreadInput")
	procGetWindowThreadProcess = user32.NewProc("GetWindowThreadProcessId")
	procGetCurrentThreadID     = kernel32.NewProc("GetCurrentThreadId")
	procSetProcessDPIAware     = user32.NewProc("SetProcessDPIAware")
	procGetDpiForSystem        = user32.NewProc("GetDpiForSystem")

	procCreateCompatibleDC     = gdi32.NewProc("CreateCompatibleDC")
	procCreateCompatibleBitmap = gdi32.NewProc("CreateCompatibleBitmap")
	procSelectObject           = gdi32.NewProc("SelectObject")
	procBitBlt                 = gdi32.NewProc("BitBlt")
	procGetDIBits              = gdi32.NewProc("GetDIBits")
	procDeleteObject           = gdi32.NewProc("DeleteObject")
	procDeleteDC               = gdi32.NewProc("DeleteDC")
)

type winPoint struct {
	X int32
	Y int32
}

type winRect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type bitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

type bitmapInfo struct {
	Header bitmapInfoHeader
	Colors [1]uint32
}

type mouseInput struct {
	Dx        int32
	Dy        int32
	MouseData uint32
	Flags     uint32
	Time      uint32
	ExtraInfo uintptr
}

type keyboardInput struct {
	VK        uint16
	Scan      uint16
	Flags     uint32
	Time      uint32
	ExtraInfo uintptr
}

// input mirrors the Windows INPUT struct on 64-bit targets: a 4-byte type,
// 4 bytes of padding and a 32-byte union.
type input struct {
	Type uint32
	_    uint32
	Data [32]byte
}

func preparePlatform() {
	_, _, _ = procSetProcessDPIAware.Call()
}

func newInput(kind uint32, value unsafe.Pointer, size uintptr) input {
	in := input{Type: kind}
	if size > uintptr(len(in.Data)) {
		size = uintptr(len(in.Data))
	}
	copy(in.Data[:size], unsafe.Slice((*byte)(value), size))
	return in
}

func sendInputs(inputs []input) error {
	if len(inputs) == 0 {
		return nil
	}
	result, _, err := procSendInput.Call(
		uintptr(len(inputs)),
		uintptr(unsafe.Pointer(&inputs[0])),
		unsafe.Sizeof(inputs[0]),
	)
	if result != uintptr(len(inputs)) {
		if err != nil && err.Error() != "The operation completed successfully." {
			return fmt.Errorf("SendInput failed: %v", err)
		}
		return fmt.Errorf("SendInput injected %d of %d events", result, len(inputs))
	}
	return nil
}

func mouseInputEvent(flags uint32, data uint32) input {
	mi := mouseInput{MouseData: data, Flags: flags}
	return newInput(inputMouse, unsafe.Pointer(&mi), unsafe.Sizeof(mi))
}

func keyInputEvent(vk uint16, flags uint32) input {
	ki := keyboardInput{VK: vk, Flags: flags}
	return newInput(inputKeyboard, unsafe.Pointer(&ki), unsafe.Sizeof(ki))
}

func unicodeInputEvent(unit uint16, flags uint32) input {
	ki := keyboardInput{Scan: unit, Flags: flags | keyUnicode}
	return newInput(inputKeyboard, unsafe.Pointer(&ki), unsafe.Sizeof(ki))
}

func systemMetric(index int) int {
	value, _, _ := procGetSystemMetrics.Call(uintptr(index))
	return int(int32(value))
}

func getScreenInfo() (screenInfoResult, error) {
	info := screenInfoResult{
		ScreenWidth:   systemMetric(smCXScreen),
		ScreenHeight:  systemMetric(smCYScreen),
		VirtualX:      systemMetric(smXVirtualScreen),
		VirtualY:      systemMetric(smYVirtualScreen),
		VirtualWidth:  systemMetric(smCXVirtualScreen),
		VirtualHeight: systemMetric(smCYVirtualScreen),
		Monitors:      systemMetric(smCMonitors),
		DPI:           96,
	}
	var cursor winPoint
	if result, _, _ := procGetCursorPos.Call(uintptr(unsafe.Pointer(&cursor))); result != 0 {
		info.CursorX = int(cursor.X)
		info.CursorY = int(cursor.Y)
	}
	if procGetDpiForSystem.Find() == nil {
		if dpi, _, _ := procGetDpiForSystem.Call(); dpi > 0 {
			info.DPI = int(dpi)
		}
	}
	return info, nil
}

func captureScreenImage(region *screenRect) (image.Image, screenRect, error) {
	virtual := screenRect{
		X:      systemMetric(smXVirtualScreen),
		Y:      systemMetric(smYVirtualScreen),
		Width:  systemMetric(smCXVirtualScreen),
		Height: systemMetric(smCYVirtualScreen),
	}
	if virtual.Width <= 0 || virtual.Height <= 0 {
		return nil, screenRect{}, fmt.Errorf("screen metrics are unavailable")
	}
	target := virtual
	if region != nil {
		target = intersectRect(*region, virtual)
		if target.Width <= 0 || target.Height <= 0 {
			return nil, screenRect{}, fmt.Errorf("capture region does not intersect the virtual screen")
		}
	}

	screenDC, _, _ := procGetDC.Call(0)
	if screenDC == 0 {
		return nil, screenRect{}, fmt.Errorf("GetDC failed")
	}
	defer procReleaseDC.Call(0, screenDC)

	memDC, _, _ := procCreateCompatibleDC.Call(screenDC)
	if memDC == 0 {
		return nil, screenRect{}, fmt.Errorf("CreateCompatibleDC failed")
	}
	defer procDeleteDC.Call(memDC)

	bitmap, _, _ := procCreateCompatibleBitmap.Call(screenDC, uintptr(target.Width), uintptr(target.Height))
	if bitmap == 0 {
		return nil, screenRect{}, fmt.Errorf("CreateCompatibleBitmap failed")
	}
	defer procDeleteObject.Call(bitmap)

	previous, _, _ := procSelectObject.Call(memDC, bitmap)
	defer procSelectObject.Call(memDC, previous)

	result, _, _ := procBitBlt.Call(
		memDC, 0, 0,
		uintptr(target.Width), uintptr(target.Height),
		screenDC,
		uintptr(int64(target.X)), uintptr(int64(target.Y)),
		srcCopy,
	)
	if result == 0 {
		return nil, screenRect{}, fmt.Errorf("BitBlt failed")
	}

	info := bitmapInfo{Header: bitmapInfoHeader{
		Size:        uint32(unsafe.Sizeof(bitmapInfoHeader{})),
		Width:       int32(target.Width),
		Height:      -int32(target.Height),
		Planes:      1,
		BitCount:    32,
		Compression: biRGB,
	}}
	pixels := make([]byte, target.Width*target.Height*4)
	lines, _, _ := procGetDIBits.Call(
		memDC, bitmap, 0, uintptr(target.Height),
		uintptr(unsafe.Pointer(&pixels[0])),
		uintptr(unsafe.Pointer(&info)),
		dibRGBColors,
	)
	if lines == 0 {
		return nil, screenRect{}, fmt.Errorf("GetDIBits failed")
	}

	img := image.NewNRGBA(image.Rect(0, 0, target.Width, target.Height))
	for index := 0; index < target.Width*target.Height; index++ {
		blue := pixels[index*4]
		green := pixels[index*4+1]
		red := pixels[index*4+2]
		alpha := pixels[index*4+3]
		if alpha == 0 {
			alpha = 255
		}
		img.Pix[index*4] = red
		img.Pix[index*4+1] = green
		img.Pix[index*4+2] = blue
		img.Pix[index*4+3] = alpha
	}
	return img, target, nil
}

func intersectRect(value, bounds screenRect) screenRect {
	left := maxInt(value.X, bounds.X)
	top := maxInt(value.Y, bounds.Y)
	right := minInt(value.X+value.Width, bounds.X+bounds.Width)
	bottom := minInt(value.Y+value.Height, bounds.Y+bounds.Height)
	return screenRect{X: left, Y: top, Width: right - left, Height: bottom - top}
}

func moveCursor(x, y int) error {
	if result, _, _ := procSetCursorPos.Call(uintptr(int64(x)), uintptr(int64(y))); result == 0 {
		return fmt.Errorf("SetCursorPos(%d,%d) failed", x, y)
	}
	return nil
}

func mouseAction(action string, x, y int, hasXY bool, toX, toY, amount int, horizontal bool) error {
	position := func() error {
		if !hasXY {
			return nil
		}
		if err := moveCursor(x, y); err != nil {
			return err
		}
		time.Sleep(15 * time.Millisecond)
		return nil
	}

	switch action {
	case "move":
		return position()
	case "down":
		if err := position(); err != nil {
			return err
		}
		return sendInputs([]input{mouseInputEvent(mouseLeftDown, 0)})
	case "up":
		if err := position(); err != nil {
			return err
		}
		return sendInputs([]input{mouseInputEvent(mouseLeftUp, 0)})
	case "click", "double_click":
		if err := position(); err != nil {
			return err
		}
		count := 1
		if action == "double_click" {
			count = 2
		}
		events := make([]input, 0, count*2)
		for index := 0; index < count; index++ {
			events = append(events, mouseInputEvent(mouseLeftDown, 0), mouseInputEvent(mouseLeftUp, 0))
		}
		return sendInputs(events)
	case "right_click":
		if err := position(); err != nil {
			return err
		}
		return sendInputs([]input{
			mouseInputEvent(mouseRightDown, 0),
			mouseInputEvent(mouseRightUp, 0),
		})
	case "middle_click":
		if err := position(); err != nil {
			return err
		}
		return sendInputs([]input{
			mouseInputEvent(mouseMiddleDown, 0),
			mouseInputEvent(mouseMiddleUp, 0),
		})
	case "drag":
		if err := position(); err != nil {
			return err
		}
		if err := sendInputs([]input{mouseInputEvent(mouseLeftDown, 0)}); err != nil {
			return err
		}
		time.Sleep(30 * time.Millisecond)
		steps := 12
		for step := 1; step <= steps; step++ {
			nextX := x + (toX-x)*step/steps
			nextY := y + (toY-y)*step/steps
			_ = moveCursor(nextX, nextY)
			time.Sleep(12 * time.Millisecond)
		}
		return sendInputs([]input{mouseInputEvent(mouseLeftUp, 0)})
	case "scroll":
		if err := position(); err != nil {
			return err
		}
		flag := uint32(mouseWheel)
		if horizontal {
			flag = mouseHWheel
		}
		notches := amount
		if notches == 0 {
			notches = 1
		}
		delta := int32(120)
		if notches < 0 {
			delta = -120
			notches = -notches
		}
		for index := 0; index < notches; index++ {
			if err := sendInputs([]input{mouseInputEvent(flag, uint32(delta))}); err != nil {
				return err
			}
			time.Sleep(10 * time.Millisecond)
		}
		return nil
	default:
		return fmt.Errorf("unsupported mouse action %q", action)
	}
}

func typeText(text string) error {
	for _, char := range text {
		switch char {
		case '\n':
			if err := sendKeyChord(mustKeyChord("enter")); err != nil {
				return err
			}
			continue
		case '\t':
			if err := sendKeyChord(mustKeyChord("tab")); err != nil {
				return err
			}
			continue
		}
		for _, unit := range utf16.Encode([]rune{char}) {
			if err := sendInputs([]input{
				unicodeInputEvent(unit, 0),
				unicodeInputEvent(unit, keyUpFlag),
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

func sendKeyChord(chord keyChord) error {
	events := make([]input, 0, len(chord.Modifiers)*2+2)
	for _, modifier := range chord.Modifiers {
		events = append(events, keyInputEvent(modifier, 0))
	}
	flags := uint32(0)
	if chord.Extended {
		flags |= keyExtended
	}
	events = append(events, keyInputEvent(chord.Key, flags))
	events = append(events, keyInputEvent(chord.Key, flags|keyUpFlag))
	for index := len(chord.Modifiers) - 1; index >= 0; index-- {
		events = append(events, keyInputEvent(chord.Modifiers[index], keyUpFlag))
	}
	return sendInputs(events)
}

func listWindows(includeHidden bool) ([]windowInfo, error) {
	foreground, _, _ := procGetForegroundWindow.Call()
	windows := make([]windowInfo, 0, 32)
	callback := syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		visible, _, _ := procIsWindowVisible.Call(hwnd)
		if visible == 0 && !includeHidden {
			return 1
		}
		title := windowText(hwnd)
		if title == "" && !includeHidden {
			return 1
		}
		var bounds winRect
		if result, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&bounds))); result == 0 {
			return 1
		}
		width := int(bounds.Right - bounds.Left)
		height := int(bounds.Bottom - bounds.Top)
		if width <= 0 || height <= 0 {
			return 1
		}
		iconic, _, _ := procIsIconic.Call(hwnd)
		windows = append(windows, windowInfo{
			ID:    uint64(hwnd),
			Title: title,
			Class: windowClass(hwnd),
			Rect: screenRect{
				X:      int(bounds.Left),
				Y:      int(bounds.Top),
				Width:  width,
				Height: height,
			},
			Visible:    visible != 0,
			Minimized:  iconic != 0,
			Foreground: hwnd == foreground,
		})
		if len(windows) >= maxWindowEntries {
			return 0
		}
		return 1
	})
	if result, _, err := procEnumWindows.Call(callback, 0); result == 0 {
		if len(windows) == 0 {
			return nil, fmt.Errorf("EnumWindows failed: %v", err)
		}
	}
	return windows, nil
}

func windowText(hwnd uintptr) string {
	length, _, _ := procGetWindowTextLengthW.Call(hwnd)
	if length == 0 {
		return ""
	}
	buffer := make([]uint16, length+1)
	if result, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buffer[0])), uintptr(len(buffer))); result == 0 {
		return ""
	}
	return windows.UTF16ToString(buffer)
}

func windowClass(hwnd uintptr) string {
	buffer := make([]uint16, 256)
	if result, _, _ := procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&buffer[0])), uintptr(len(buffer))); result == 0 {
		return ""
	}
	return windows.UTF16ToString(buffer)
}

func windowScreenRect(id uint64) (screenRect, string, bool, error) {
	hwnd := uintptr(id)
	if result, _, _ := procIsWindow.Call(hwnd); result == 0 {
		return screenRect{}, "", false, fmt.Errorf("window %d does not exist", id)
	}
	var bounds winRect
	if result, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&bounds))); result == 0 {
		return screenRect{}, "", false, fmt.Errorf("GetWindowRect failed for window %d", id)
	}
	iconic, _, _ := procIsIconic.Call(hwnd)
	rect := screenRect{
		X:      int(bounds.Left),
		Y:      int(bounds.Top),
		Width:  int(bounds.Right - bounds.Left),
		Height: int(bounds.Bottom - bounds.Top),
	}
	return rect, windowText(hwnd), iconic != 0, nil
}

func focusWindow(id uint64) error {
	hwnd := uintptr(id)
	if result, _, _ := procIsWindow.Call(hwnd); result == 0 {
		return fmt.Errorf("window %d does not exist", id)
	}
	if iconic, _, _ := procIsIconic.Call(hwnd); iconic != 0 {
		procShowWindow.Call(hwnd, swRestore)
	}
	procBringWindowToTop.Call(hwnd)
	procSetForegroundWindow.Call(hwnd)

	foreground, _, _ := procGetForegroundWindow.Call()
	if foreground == hwnd {
		return nil
	}

	foregroundThread, _, _ := procGetWindowThreadProcess.Call(foreground, 0)
	currentThread, _, _ := procGetCurrentThreadID.Call()
	if foregroundThread != 0 && foregroundThread != currentThread {
		procAttachThreadInput.Call(currentThread, foregroundThread, 1)
		procSetForegroundWindow.Call(hwnd)
		procBringWindowToTop.Call(hwnd)
		procAttachThreadInput.Call(currentThread, foregroundThread, 0)
	}
	time.Sleep(60 * time.Millisecond)
	if updated, _, _ := procGetForegroundWindow.Call(); updated != hwnd {
		return fmt.Errorf("Windows refused to bring window %d to the foreground", id)
	}
	return nil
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
