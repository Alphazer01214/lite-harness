//go:build darwin

package main

/*
#cgo LDFLAGS: -framework CoreGraphics -framework ApplicationServices -framework CoreFoundation

#include <stdint.h>

typedef struct {
	int32_t x;
	int32_t y;
	int32_t width;
	int32_t height;
} lite_rect_t;

typedef struct {
	int32_t screen_width;
	int32_t screen_height;
	int32_t virtual_x;
	int32_t virtual_y;
	int32_t virtual_width;
	int32_t virtual_height;
	int32_t cursor_x;
	int32_t cursor_y;
	int32_t monitors;
	int32_t dpi;
} lite_screen_info_t;

typedef struct {
	uint64_t id;
	char title[512];
	char class_name[256];
	lite_rect_t rect;
	int32_t visible;
	int32_t minimized;
	int32_t foreground;
} lite_window_t;

int lite_get_screen_info(lite_screen_info_t *out);
int lite_mouse_move(double x, double y);
int lite_mouse_button(int32_t button, int32_t down, double x, double y, int32_t has_position);
int lite_mouse_scroll(int32_t amount, int32_t horizontal);
int lite_type_unicode(const uint16_t *units, int32_t count);
int lite_key_event(uint16_t key, int32_t down, uint64_t flags);
int lite_list_windows(int32_t include_hidden, lite_window_t *out, int32_t capacity);
int lite_get_window(uint64_t id, lite_window_t *out);
int lite_focus_window(uint64_t id);
int lite_check_accessibility(void);
int lite_check_screen_recording(void);
void lite_free(void *ptr);
*/
import "C"

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"strings"
	"time"
	"unicode/utf16"
	"unsafe"
)

func preparePlatform() {}

func platformError(code C.int, fallback error) error {
	switch code {
	case -2:
		return errPermissionDenied
	case 0:
		return nil
	default:
		if fallback != nil {
			return fallback
		}
		return fmt.Errorf("macOS desktop operation failed (%d)", int(code))
	}
}

func cString(value []C.char) string {
	if len(value) == 0 {
		return ""
	}
	return C.GoString(&value[0])
}

func fromCRect(rect C.lite_rect_t) screenRect {
	return screenRect{
		X:      int(rect.x),
		Y:      int(rect.y),
		Width:  int(rect.width),
		Height: int(rect.height),
	}
}

func toCRect(rect screenRect) C.lite_rect_t {
	return C.lite_rect_t{
		x:      C.int32_t(rect.X),
		y:      C.int32_t(rect.Y),
		width:  C.int32_t(rect.Width),
		height: C.int32_t(rect.Height),
	}
}

func fromCWindow(window C.lite_window_t) windowInfo {
	return windowInfo{
		ID:         uint64(window.id),
		Title:      cString(window.title[:]),
		Class:      cString(window.class_name[:]),
		Rect:       fromCRect(window.rect),
		Visible:    window.visible != 0,
		Minimized:  window.minimized != 0,
		Foreground: window.foreground != 0,
	}
}

func getScreenInfo() (screenInfoResult, error) {
	var native C.lite_screen_info_t
	if err := platformError(C.lite_get_screen_info(&native), nil); err != nil {
		return screenInfoResult{}, err
	}
	return screenInfoResult{
		ScreenWidth:   int(native.screen_width),
		ScreenHeight:  int(native.screen_height),
		VirtualX:      int(native.virtual_x),
		VirtualY:      int(native.virtual_y),
		VirtualWidth:  int(native.virtual_width),
		VirtualHeight: int(native.virtual_height),
		CursorX:       int(native.cursor_x),
		CursorY:       int(native.cursor_y),
		Monitors:      int(native.monitors),
		DPI:           int(native.dpi),
	}, nil
}

func captureScreenImage(region *screenRect) (image.Image, screenRect, error) {
	info, err := getScreenInfo()
	if err != nil {
		return nil, screenRect{}, err
	}
	target := screenRect{
		X:      info.VirtualX,
		Y:      info.VirtualY,
		Width:  info.VirtualWidth,
		Height: info.VirtualHeight,
	}
	if region != nil {
		target = intersectRect(*region, target)
		if target.Width <= 0 || target.Height <= 0 {
			return nil, screenRect{}, fmt.Errorf("capture region does not intersect the virtual screen")
		}
	}

	if code := C.lite_check_screen_recording(); code != 0 {
		return nil, screenRect{}, platformError(code, fmt.Errorf("screen recording permission is required"))
	}

	file, err := os.CreateTemp("", "lite-harness-screenshot-*.png")
	if err != nil {
		return nil, screenRect{}, err
	}
	path := file.Name()
	if err := file.Close(); err != nil {
		_ = os.Remove(path)
		return nil, screenRect{}, err
	}
	defer os.Remove(path)

	rectangle := fmt.Sprintf("%d,%d,%d,%d", target.X, target.Y, target.Width, target.Height)
	command := exec.Command("/usr/sbin/screencapture", "-x", "-R", rectangle, "-t", "png", path)
	output, err := command.CombinedOutput()
	if err != nil {
		message := strings.TrimSpace(string(output))
		if message == "" {
			message = err.Error()
		}
		if strings.Contains(strings.ToLower(message), "permission") || strings.Contains(strings.ToLower(message), "not authorized") {
			return nil, screenRect{}, errPermissionDenied
		}
		return nil, screenRect{}, fmt.Errorf("screen capture failed: %s", message)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, screenRect{}, err
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, screenRect{}, fmt.Errorf("decode screen capture: %w", err)
	}
	return img, target, nil
}

func mouseAction(action string, x, y int, hasXY bool, toX, toY, amount int, horizontal bool) error {
	if code := C.lite_check_accessibility(); code != 0 {
		return platformError(code, fmt.Errorf("accessibility permission is required for mouse input"))
	}

	position := func(x, y int) error {
		if !hasXY {
			return nil
		}
		if err := platformError(C.lite_mouse_move(C.double(x), C.double(y)), nil); err != nil {
			return err
		}
		time.Sleep(15 * time.Millisecond)
		return nil
	}
	button := func(button C.int32_t, down bool) error {
		value := C.int32_t(0)
		if down {
			value = 1
		}
		return platformError(C.lite_mouse_button(button, value, C.double(x), C.double(y), C.int32_t(boolToInt(hasXY))), nil)
	}

	switch action {
	case "move":
		return position(x, y)
	case "down":
		if err := position(x, y); err != nil {
			return err
		}
		return button(0, true)
	case "up":
		if err := position(x, y); err != nil {
			return err
		}
		return button(0, false)
	case "click", "double_click":
		if err := position(x, y); err != nil {
			return err
		}
		count := 1
		if action == "double_click" {
			count = 2
		}
		for index := 0; index < count; index++ {
			if err := button(0, true); err != nil {
				return err
			}
			if err := button(0, false); err != nil {
				return err
			}
		}
		return nil
	case "right_click":
		if err := position(x, y); err != nil {
			return err
		}
		if err := button(1, true); err != nil {
			return err
		}
		return button(1, false)
	case "middle_click":
		if err := position(x, y); err != nil {
			return err
		}
		if err := button(2, true); err != nil {
			return err
		}
		return button(2, false)
	case "drag":
		if err := position(x, y); err != nil {
			return err
		}
		if err := button(0, true); err != nil {
			return err
		}
		time.Sleep(30 * time.Millisecond)
		steps := 12
		for step := 1; step <= steps; step++ {
			nextX := x + (toX-x)*step/steps
			nextY := y + (toY-y)*step/steps
			if err := platformError(C.lite_mouse_move(C.double(nextX), C.double(nextY)), nil); err != nil {
				return err
			}
			time.Sleep(12 * time.Millisecond)
		}
		return button(0, false)
	case "scroll":
		if err := position(x, y); err != nil {
			return err
		}
		return platformError(C.lite_mouse_scroll(C.int32_t(amount), C.int32_t(boolToInt(horizontal))), nil)
	default:
		return fmt.Errorf("unsupported mouse action %q", action)
	}
}

func boolToInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func typeText(text string) error {
	if code := C.lite_check_accessibility(); code != 0 {
		return platformError(code, fmt.Errorf("accessibility permission is required for keyboard input"))
	}
	for _, char := range text {
		switch char {
		case '\n', '\r':
			if err := sendKeyChord(mustKeyChord("enter")); err != nil {
				return err
			}
		case '\t':
			if err := sendKeyChord(mustKeyChord("tab")); err != nil {
				return err
			}
		default:
			units := utf16.Encode([]rune{char})
			if len(units) == 0 {
				continue
			}
			if err := platformError(C.lite_type_unicode((*C.uint16_t)(unsafe.Pointer(&units[0])), C.int32_t(len(units))), nil); err != nil {
				return err
			}
		}
	}
	return nil
}

func sendKeyChord(chord keyChord) error {
	if code := C.lite_check_accessibility(); code != 0 {
		return platformError(code, fmt.Errorf("accessibility permission is required for keyboard input"))
	}
	key, ok := darwinKeyCode(chord)
	if !ok {
		return fmt.Errorf("key %q is not supported on macOS", chord.KeyName)
	}
	flags := darwinModifierFlags(chord.ModNames)
	for _, modifier := range chord.ModNames {
		modifierKey, ok := darwinModifierCode(modifier)
		if !ok {
			continue
		}
		if err := platformError(C.lite_key_event(C.uint16_t(modifierKey), 1, flags), nil); err != nil {
			return err
		}
	}
	if err := platformError(C.lite_key_event(C.uint16_t(key), 1, flags), nil); err != nil {
		return err
	}
	if err := platformError(C.lite_key_event(C.uint16_t(key), 0, flags), nil); err != nil {
		return err
	}
	for index := len(chord.ModNames) - 1; index >= 0; index-- {
		modifierKey, ok := darwinModifierCode(chord.ModNames[index])
		if !ok {
			continue
		}
		if err := platformError(C.lite_key_event(C.uint16_t(modifierKey), 0, flags), nil); err != nil {
			return err
		}
	}
	return nil
}

func darwinModifierFlags(modifiers []string) C.uint64_t {
	var flags C.uint64_t
	for _, modifier := range modifiers {
		switch modifier {
		case "ctrl":
			flags |= C.uint64_t(0x00000001 << 18) // kCGEventFlagMaskControl
		case "alt":
			flags |= C.uint64_t(0x00000001 << 19) // kCGEventFlagMaskAlternate
		case "win":
			flags |= C.uint64_t(0x00000001 << 20) // kCGEventFlagMaskCommand
		case "shift":
			flags |= C.uint64_t(0x00000001 << 17) // kCGEventFlagMaskShift
		}
	}
	return flags
}

func darwinModifierCode(name string) (uint16, bool) {
	switch name {
	case "ctrl":
		return 59, true
	case "alt":
		return 58, true
	case "win":
		return 55, true
	case "shift":
		return 56, true
	default:
		return 0, false
	}
}

func darwinKeyCode(chord keyChord) (uint16, bool) {
	switch chord.KeyName {
	case "enter":
		return 36, true
	case "tab":
		return 48, true
	case "escape":
		return 53, true
	case "space":
		return 49, true
	case "backspace":
		return 51, true
	case "delete":
		return 117, true
	case "insert":
		return 114, true
	case "home":
		return 115, true
	case "end":
		return 119, true
	case "pageup":
		return 116, true
	case "pagedown":
		return 121, true
	case "arrowup":
		return 126, true
	case "arrowdown":
		return 125, true
	case "arrowleft":
		return 123, true
	case "arrowright":
		return 124, true
	case "capslock":
		return 57, true
	case "-":
		return 27, true
	case "=":
		return 24, true
	case "[":
		return 33, true
	case "]":
		return 30, true
	case ";":
		return 41, true
	case "'":
		return 39, true
	case ",":
		return 43, true
	case ".":
		return 47, true
	case "/":
		return 44, true
	case "\\":
		return 42, true
	case "`":
		return 50, true
	}
	if len(chord.KeyName) == 1 {
		char := chord.KeyName[0]
		switch {
		case char >= 'a' && char <= 'z':
			return macLetterCodes[char], true
		case char >= 'A' && char <= 'Z':
			return macLetterCodes[char+32], true
		case char >= '0' && char <= '9':
			return macDigitCodes[char], true
		}
	}
	if len(chord.KeyName) == 2 && chord.KeyName[0] == 'f' {
		var number int
		if _, err := fmt.Sscanf(chord.KeyName, "f%d", &number); err == nil && number >= 1 && number <= 12 {
			return macFunctionCodes[number], true
		}
	}
	return 0, false
}

var macLetterCodes = map[byte]uint16{
	'a': 0, 'b': 11, 'c': 8, 'd': 2, 'e': 14, 'f': 3, 'g': 5, 'h': 4,
	'i': 34, 'j': 38, 'k': 40, 'l': 37, 'm': 46, 'n': 45, 'o': 31, 'p': 35,
	'q': 12, 'r': 15, 's': 1, 't': 17, 'u': 32, 'v': 9, 'w': 13, 'x': 7,
	'y': 16, 'z': 6,
}

var macDigitCodes = map[byte]uint16{
	'0': 29, '1': 18, '2': 19, '3': 20, '4': 21, '5': 23,
	'6': 22, '7': 26, '8': 28, '9': 25,
}

var macFunctionCodes = map[int]uint16{
	1: 122, 2: 120, 3: 99, 4: 118, 5: 96, 6: 97,
	7: 98, 8: 100, 9: 101, 10: 109, 11: 103, 12: 111,
}

func listWindows(includeHidden bool) ([]windowInfo, error) {
	var native [200]C.lite_window_t
	count := C.lite_list_windows(C.int32_t(boolToInt(includeHidden)), &native[0], C.int32_t(len(native)))
	if count < 0 {
		return nil, platformError(count, fmt.Errorf("window enumeration failed"))
	}
	result := make([]windowInfo, 0, int(count))
	for index := 0; index < int(count); index++ {
		result = append(result, fromCWindow(native[index]))
	}
	return result, nil
}

func windowScreenRect(id uint64) (screenRect, string, bool, error) {
	var native C.lite_window_t
	if code := C.lite_get_window(C.uint64_t(id), &native); code != 0 {
		if code == -3 {
			return screenRect{}, "", false, fmt.Errorf("window %d does not exist", id)
		}
		return screenRect{}, "", false, platformError(code, fmt.Errorf("window lookup failed"))
	}
	window := fromCWindow(native)
	return window.Rect, window.Title, window.Minimized, nil
}

func focusWindow(id uint64) error {
	if code := C.lite_focus_window(C.uint64_t(id)); code != 0 {
		if code == -3 {
			return fmt.Errorf("window %d does not exist", id)
		}
		return platformError(code, fmt.Errorf("window focus failed"))
	}
	return nil
}
