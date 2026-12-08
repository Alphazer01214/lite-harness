package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

const (
	maxTypedTextBytes = 64 * 1024
	maxScrollNotches  = 50
)

func (p *plugin) handleInfo(_ context.Context, _ *pluginsdk.Request) (json.RawMessage, error) {
	return json.Marshal(p.toolInfo())
}

func (p *plugin) handleScreenshot(ctx context.Context, req *pluginsdk.Request) (json.RawMessage, error) {
	input, err := decodeProviderRequest(req)
	if err != nil {
		return nil, err
	}
	var args screenshotArgs
	if err := decodeArgs(input.Arguments, &args); err != nil {
		return nil, badArguments("invalid arguments: %v", err)
	}
	if err := checkContext(ctx); err != nil {
		return nil, err
	}
	return marshalResult(p.screenshot(args))
}

func (p *plugin) screenshot(args screenshotArgs) (toolResult, error) {
	if args.WindowID != nil && args.Region != nil {
		return toolResult{}, badArguments("window_id and region are mutually exclusive")
	}

	var rect *screenRect
	source := "screen"
	switch {
	case args.Region != nil:
		if args.Region.Width <= 0 || args.Region.Height <= 0 {
			return toolResult{}, badArguments("region width and height must be positive")
		}
		rect = &screenRect{
			X:      args.Region.X,
			Y:      args.Region.Y,
			Width:  args.Region.Width,
			Height: args.Region.Height,
		}
		source = fmt.Sprintf("region %d,%d %dx%d", rect.X, rect.Y, rect.Width, rect.Height)
	case args.WindowID != nil:
		windowRect, title, minimized, err := windowScreenRect(*args.WindowID)
		if err != nil {
			if errors.Is(err, errPermissionDenied) {
				return failure(codePermissionDenied, err.Error()), nil
			}
			return failure(codeWindowNotFound, err.Error()), nil
		}
		if minimized {
			return failure(codeWindowMinimized, "window is minimized; call computer_window_focus first"), nil
		}
		rect = &windowRect
		source = "window " + title
	}

	img, captureRect, err := captureScreenImage(rect)
	if err != nil {
		if errors.Is(err, errPlatformUnsupported) {
			return failure(codePlatformUnsupported, err.Error()), nil
		}
		if errors.Is(err, errPermissionDenied) {
			return failure(codePermissionDenied, err.Error()), nil
		}
		return failure(codeScreenshotFailed, err.Error()), nil
	}

	maxWidth := args.MaxWidth
	if maxWidth == 0 {
		maxWidth = p.cfg.ScreenshotMaxWidth
	}
	if maxWidth < minScreenshotMaxWidth || maxWidth > maxScreenshotMaxWidth {
		return toolResult{}, badArguments("max_width must be between %d and %d",
			minScreenshotMaxWidth, maxScreenshotMaxWidth)
	}
	img = scaleImage(img, maxWidth)
	data, final, err := encodePNGWithin(img, maxScreenshotBytes)
	if err != nil {
		return failure(codeScreenshotFailed, err.Error()), nil
	}

	mapping := &shotGeometry{
		OriginX:      captureRect.X,
		OriginY:      captureRect.Y,
		ScreenWidth:  captureRect.Width,
		ScreenHeight: captureRect.Height,
		ImageWidth:   final.Bounds().Dx(),
		ImageHeight:  final.Bounds().Dy(),
	}
	if mapping.ScreenWidth <= 0 || mapping.ScreenHeight <= 0 {
		mapping = nil
	} else {
		p.desktopMu.Lock()
		p.lastShot = mapping
		p.desktopMu.Unlock()
	}

	inline := p.cfg.InlineScreenshots
	if args.Inline != nil {
		inline = *args.Inline
	}
	imageWidth := final.Bounds().Dx()
	imageHeight := final.Bounds().Dy()
	return p.screenshotResult(data, imageWidth, imageHeight, source, inline, mapping), nil
}

// mapScreenshotPoint converts coordinates in the last screenshot image to
// virtual-screen pixels.
func (p *plugin) mapScreenshotPoint(x, y int) (int, int, error) {
	p.desktopMu.Lock()
	geometry := p.lastShot
	p.desktopMu.Unlock()
	if geometry == nil {
		return 0, 0, badArguments("from_screenshot requires a previous computer_screenshot")
	}
	if x < 0 || y < 0 || x >= geometry.ImageWidth || y >= geometry.ImageHeight {
		return 0, 0, badArguments("screenshot coordinates (%d,%d) are outside %dx%d",
			x, y, geometry.ImageWidth, geometry.ImageHeight)
	}
	mappedX := geometry.OriginX + x*geometry.ScreenWidth/geometry.ImageWidth
	mappedY := geometry.OriginY + y*geometry.ScreenHeight/geometry.ImageHeight
	return mappedX, mappedY, nil
}

func (p *plugin) handleScreenInfo(ctx context.Context, req *pluginsdk.Request) (json.RawMessage, error) {
	if err := checkContext(ctx); err != nil {
		return nil, err
	}
	info, err := getScreenInfo()
	if err != nil {
		if errors.Is(err, errPlatformUnsupported) {
			return json.Marshal(failure(codePlatformUnsupported, err.Error()))
		}
		return json.Marshal(failure(codeDesktopActionFailed, err.Error()))
	}
	content := fmt.Sprintf(
		"screen: %dx%d\nvirtual desktop: (%d,%d) %dx%d\ncursor: (%d,%d)\nmonitors: %d\ndpi: %d",
		info.ScreenWidth, info.ScreenHeight,
		info.VirtualX, info.VirtualY, info.VirtualWidth, info.VirtualHeight,
		info.CursorX, info.CursorY,
		info.Monitors, info.DPI,
	)
	return json.Marshal(success(content, info))
}

func (p *plugin) handleMouse(ctx context.Context, req *pluginsdk.Request) (json.RawMessage, error) {
	input, err := decodeProviderRequest(req)
	if err != nil {
		return nil, err
	}
	var args mouseArgs
	if err := decodeArgs(input.Arguments, &args); err != nil {
		return nil, badArguments("invalid arguments: %v", err)
	}
	if err := checkContext(ctx); err != nil {
		return nil, err
	}

	action := normalizedAction(args.Action)
	switch action {
	case "move", "click", "double_click", "right_click", "middle_click", "drag", "scroll", "down", "up":
	default:
		return nil, badArguments("unsupported mouse action %q", args.Action)
	}
	if (args.X == nil) != (args.Y == nil) {
		return nil, badArguments("x and y must be given together")
	}
	x, y := 0, 0
	hasXY := args.X != nil
	if hasXY {
		x, y = *args.X, *args.Y
	}
	switch action {
	case "move", "click", "double_click", "right_click", "middle_click", "drag":
		if !hasXY {
			return nil, badArguments("action=%s requires x and y", action)
		}
	}
	toX, toY := 0, 0
	if action == "drag" {
		if args.ToX == nil || args.ToY == nil {
			return nil, badArguments("action=drag requires to_x and to_y")
		}
		toX, toY = *args.ToX, *args.ToY
	}

	if args.FromScreenshot {
		if !hasXY {
			return nil, badArguments("from_screenshot requires x and y")
		}
		mappedX, mappedY, mapErr := p.mapScreenshotPoint(x, y)
		if mapErr != nil {
			return nil, mapErr
		}
		x, y = mappedX, mappedY
		if action == "drag" {
			toX, toY, mapErr = p.mapScreenshotPoint(toX, toY)
			if mapErr != nil {
				return nil, mapErr
			}
		}
	}

	amount := args.Amount
	if action == "scroll" {
		if amount == 0 {
			amount = 1
		}
		if amount > maxScrollNotches {
			amount = maxScrollNotches
		}
		if amount < -maxScrollNotches {
			amount = -maxScrollNotches
		}
	}

	if err := mouseAction(action, x, y, hasXY, toX, toY, amount, args.Horizontal); err != nil {
		if errors.Is(err, errPlatformUnsupported) {
			return json.Marshal(failure(codePlatformUnsupported, err.Error()))
		}
		if errors.Is(err, errPermissionDenied) {
			return json.Marshal(failure(codePermissionDenied, err.Error()))
		}
		return json.Marshal(failure(codeDesktopActionFailed, err.Error()))
	}
	meta := map[string]any{"action": action}
	if hasXY {
		meta["x"] = x
		meta["y"] = y
	}
	return json.Marshal(success("Mouse "+action+" completed.", meta))
}

func (p *plugin) handleKeyboard(ctx context.Context, req *pluginsdk.Request) (json.RawMessage, error) {
	input, err := decodeProviderRequest(req)
	if err != nil {
		return nil, err
	}
	var args keyboardArgs
	if err := decodeArgs(input.Arguments, &args); err != nil {
		return nil, badArguments("invalid arguments: %v", err)
	}
	if err := checkContext(ctx); err != nil {
		return nil, err
	}

	switch normalizedAction(args.Action) {
	case "type":
		if args.Text == "" {
			return nil, badArguments("action=type requires text")
		}
		if len(args.Text) > maxTypedTextBytes {
			return nil, badArguments("text exceeds %d bytes", maxTypedTextBytes)
		}
		if !utf8.ValidString(args.Text) {
			return nil, badArguments("text must be valid UTF-8")
		}
		if err := typeText(args.Text); err != nil {
			if errors.Is(err, errPlatformUnsupported) {
				return json.Marshal(failure(codePlatformUnsupported, err.Error()))
			}
			if errors.Is(err, errPermissionDenied) {
				return json.Marshal(failure(codePermissionDenied, err.Error()))
			}
			return json.Marshal(failure(codeDesktopActionFailed, err.Error()))
		}
		return json.Marshal(success(fmt.Sprintf("Typed %d character(s).", utf8.RuneCountInString(args.Text)),
			map[string]any{"action": "type", "characters": utf8.RuneCountInString(args.Text)}))
	case "press":
		chord, err := parseKeyChord(args.Keys)
		if err != nil {
			return nil, badArguments("%v", err)
		}
		if err := sendKeyChord(chord); err != nil {
			if errors.Is(err, errPlatformUnsupported) {
				return json.Marshal(failure(codePlatformUnsupported, err.Error()))
			}
			if errors.Is(err, errPermissionDenied) {
				return json.Marshal(failure(codePermissionDenied, err.Error()))
			}
			return json.Marshal(failure(codeDesktopActionFailed, err.Error()))
		}
		return json.Marshal(success("Pressed "+chord.String()+".", map[string]any{"action": "press", "keys": chord.String()}))
	default:
		return nil, badArguments("unsupported keyboard action %q", args.Action)
	}
}

func (p *plugin) handleWindowList(ctx context.Context, req *pluginsdk.Request) (json.RawMessage, error) {
	input, err := decodeProviderRequest(req)
	if err != nil {
		return nil, err
	}
	var args windowListArgs
	if err := decodeArgs(input.Arguments, &args); err != nil {
		return nil, badArguments("invalid arguments: %v", err)
	}
	if err := checkContext(ctx); err != nil {
		return nil, err
	}
	windows, err := listWindows(args.IncludeHidden)
	if err != nil {
		if errors.Is(err, errPlatformUnsupported) {
			return json.Marshal(failure(codePlatformUnsupported, err.Error()))
		}
		return json.Marshal(failure(codeDesktopActionFailed, err.Error()))
	}

	var builder strings.Builder
	for index, window := range windows {
		if index > 0 {
			builder.WriteByte('\n')
		}
		fmt.Fprintf(&builder, "id=%d title=%q class=%q rect=(%d,%d) %dx%d minimized=%t foreground=%t",
			window.ID, window.Title, window.Class,
			window.Rect.X, window.Rect.Y, window.Rect.Width, window.Rect.Height,
			window.Minimized, window.Foreground)
	}
	content := strings.TrimSpace(builder.String())
	if content == "" {
		content = "No matching windows."
	}
	return json.Marshal(success(content, map[string]any{"count": len(windows)}))
}

func (p *plugin) handleWindowFocus(ctx context.Context, req *pluginsdk.Request) (json.RawMessage, error) {
	input, err := decodeProviderRequest(req)
	if err != nil {
		return nil, err
	}
	var args windowFocusArgs
	if err := decodeArgs(input.Arguments, &args); err != nil {
		return nil, badArguments("invalid arguments: %v", err)
	}
	if args.WindowID == 0 {
		return nil, badArguments("window_id is required")
	}
	if err := checkContext(ctx); err != nil {
		return nil, err
	}
	if err := focusWindow(args.WindowID); err != nil {
		if errors.Is(err, errPlatformUnsupported) {
			return json.Marshal(failure(codePlatformUnsupported, err.Error()))
		}
		if errors.Is(err, errPermissionDenied) {
			return json.Marshal(failure(codePermissionDenied, err.Error()))
		}
		return json.Marshal(failure(codeWindowNotFound, err.Error()))
	}
	return json.Marshal(success(fmt.Sprintf("Window %d is now in the foreground.", args.WindowID),
		map[string]any{"window_id": args.WindowID}))
}

func (p *plugin) handleBrowserLaunch(ctx context.Context, req *pluginsdk.Request) (json.RawMessage, error) {
	input, err := decodeProviderRequest(req)
	if err != nil {
		return nil, err
	}
	var args browserLaunchArgs
	if err := decodeArgs(input.Arguments, &args); err != nil {
		return nil, badArguments("invalid arguments: %v", err)
	}
	if args.URL != "" {
		if err := validateBrowserURL(args.URL); err != nil {
			return nil, err
		}
	}
	if err := checkContext(ctx); err != nil {
		return nil, err
	}
	return marshalResult(p.browserLaunch(ctx, args))
}

func (p *plugin) handleBrowserConnect(ctx context.Context, req *pluginsdk.Request) (json.RawMessage, error) {
	input, err := decodeProviderRequest(req)
	if err != nil {
		return nil, err
	}
	var args browserConnectArgs
	if err := decodeArgs(input.Arguments, &args); err != nil {
		return nil, badArguments("invalid arguments: %v", err)
	}
	if err := checkContext(ctx); err != nil {
		return nil, err
	}
	return marshalResult(p.browserConnect(ctx, args))
}

func (p *plugin) handleBrowserNavigate(ctx context.Context, req *pluginsdk.Request) (json.RawMessage, error) {
	input, err := decodeProviderRequest(req)
	if err != nil {
		return nil, err
	}
	var args browserNavigateArgs
	if err := decodeArgs(input.Arguments, &args); err != nil {
		return nil, badArguments("invalid arguments: %v", err)
	}
	if err := validateBrowserURL(args.URL); err != nil {
		return nil, err
	}
	if err := checkContext(ctx); err != nil {
		return nil, err
	}
	return marshalResult(p.browserNavigate(ctx, args))
}

func (p *plugin) handleBrowserSnapshot(ctx context.Context, req *pluginsdk.Request) (json.RawMessage, error) {
	input, err := decodeProviderRequest(req)
	if err != nil {
		return nil, err
	}
	var args browserSnapshotArgs
	if err := decodeArgs(input.Arguments, &args); err != nil {
		return nil, badArguments("invalid arguments: %v", err)
	}
	if err := checkContext(ctx); err != nil {
		return nil, err
	}
	return marshalResult(p.browserSnapshot(ctx, args))
}

func (p *plugin) handleBrowserClick(ctx context.Context, req *pluginsdk.Request) (json.RawMessage, error) {
	input, err := decodeProviderRequest(req)
	if err != nil {
		return nil, err
	}
	var args browserClickArgs
	if err := decodeArgs(input.Arguments, &args); err != nil {
		return nil, badArguments("invalid arguments: %v", err)
	}
	hasXY := args.X != nil && args.Y != nil
	if args.Ref == "" && args.Selector == "" && !hasXY {
		return nil, badArguments("ref, selector or x/y is required")
	}
	if (args.X == nil) != (args.Y == nil) {
		return nil, badArguments("x and y must be given together")
	}
	if err := checkContext(ctx); err != nil {
		return nil, err
	}
	return marshalResult(p.browserClick(ctx, args))
}

func (p *plugin) handleBrowserType(ctx context.Context, req *pluginsdk.Request) (json.RawMessage, error) {
	input, err := decodeProviderRequest(req)
	if err != nil {
		return nil, err
	}
	var args browserTypeArgs
	if err := decodeArgs(input.Arguments, &args); err != nil {
		return nil, badArguments("invalid arguments: %v", err)
	}
	if args.Text == "" {
		return nil, badArguments("text is required")
	}
	if len(args.Text) > maxTypedTextBytes {
		return nil, badArguments("text exceeds %d bytes", maxTypedTextBytes)
	}
	if err := checkContext(ctx); err != nil {
		return nil, err
	}
	return marshalResult(p.browserType(ctx, args))
}

func (p *plugin) handleBrowserPress(ctx context.Context, req *pluginsdk.Request) (json.RawMessage, error) {
	input, err := decodeProviderRequest(req)
	if err != nil {
		return nil, err
	}
	var args browserPressArgs
	if err := decodeArgs(input.Arguments, &args); err != nil {
		return nil, badArguments("invalid arguments: %v", err)
	}
	chord, err := parseKeyChord(args.Keys)
	if err != nil {
		return nil, badArguments("%v", err)
	}
	if err := checkContext(ctx); err != nil {
		return nil, err
	}
	return marshalResult(p.browserPress(ctx, args, chord))
}

func (p *plugin) handleBrowserEval(ctx context.Context, req *pluginsdk.Request) (json.RawMessage, error) {
	input, err := decodeProviderRequest(req)
	if err != nil {
		return nil, err
	}
	var args browserEvalArgs
	if err := decodeArgs(input.Arguments, &args); err != nil {
		return nil, badArguments("invalid arguments: %v", err)
	}
	if strings.TrimSpace(args.Expression) == "" {
		return nil, badArguments("expression is required")
	}
	if err := checkContext(ctx); err != nil {
		return nil, err
	}
	return marshalResult(p.browserEval(ctx, args))
}

func (p *plugin) handleBrowserScreenshot(ctx context.Context, req *pluginsdk.Request) (json.RawMessage, error) {
	input, err := decodeProviderRequest(req)
	if err != nil {
		return nil, err
	}
	var args browserScreenshotArgs
	if err := decodeArgs(input.Arguments, &args); err != nil {
		return nil, badArguments("invalid arguments: %v", err)
	}
	if err := checkContext(ctx); err != nil {
		return nil, err
	}
	return marshalResult(p.browserScreenshot(ctx, args))
}

func (p *plugin) handleBrowserClose(ctx context.Context, req *pluginsdk.Request) (json.RawMessage, error) {
	input, err := decodeProviderRequest(req)
	if err != nil {
		return nil, err
	}
	var args browserCloseArgs
	if err := decodeArgs(input.Arguments, &args); err != nil {
		return nil, badArguments("invalid arguments: %v", err)
	}
	if err := checkContext(ctx); err != nil {
		return nil, err
	}
	return marshalResult(p.browserClose())
}
