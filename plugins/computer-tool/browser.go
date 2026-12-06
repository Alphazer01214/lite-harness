package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type browserJob interface {
	Close()
}

type browserSession struct {
	cdp         *cdpClient
	launched    bool
	ownsTarget  bool
	browserName string
	endpoint    string
	cmd         *exec.Cmd
	job         browserJob
	targetID    string
	sessionID   string
	url         string
}

type devToolsVersion struct {
	Browser              string `json:"Browser"`
	WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
}

type limitedBuffer struct {
	mu    sync.Mutex
	buf   bytes.Buffer
	limit int
}

func (b *limitedBuffer) Write(data []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if remaining := b.limit - b.buf.Len(); remaining > 0 {
		if len(data) > remaining {
			b.buf.Write(data[:remaining])
		} else {
			b.buf.Write(data)
		}
	}
	return len(data), nil
}

func (b *limitedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (p *plugin) closeBrowserLocked() {
	session := p.browser
	p.browser = nil
	if session != nil {
		session.close()
	}
}

func (s *browserSession) call(ctx context.Context, method string, params any, out any) error {
	return s.cdp.call(ctx, s.sessionID, method, params, out)
}

func (s *browserSession) browserCall(ctx context.Context, method string, params any, out any) error {
	return s.cdp.call(ctx, "", method, params, out)
}

func (s *browserSession) close() {
	if s == nil {
		return
	}
	if s.cdp != nil {
		if s.ownsTarget && s.targetID != "" {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = s.cdp.call(ctx, "", "Target.closeTarget", map[string]any{"targetId": s.targetID}, nil)
			cancel()
		}
		if s.launched {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = s.cdp.call(ctx, "", "Browser.close", nil, nil)
			cancel()
		}
		s.cdp.close()
	}
	if s.job != nil {
		s.job.Close()
	}
	if s.cmd != nil && s.cmd.Process != nil {
		_ = s.cmd.Process.Kill()
	}
}

func (p *plugin) browserLaunch(ctx context.Context, args browserLaunchArgs) (toolResult, error) {
	p.browserMu.Lock()
	defer p.browserMu.Unlock()
	p.closeBrowserLocked()

	executable, err := findBrowserExecutable(p.cfg.BrowserPath)
	if err != nil {
		return failure(codeBrowserLaunchFailed, err.Error()), nil
	}

	profileDir := strings.TrimSpace(p.cfg.BrowserProfileDir)
	if profileDir == "" {
		profileDir = filepath.Join("data", "browser-profile")
	}
	profileDir, err = filepath.Abs(profileDir)
	if err != nil {
		return failure(codeBrowserLaunchFailed, err.Error()), nil
	}
	if err := os.MkdirAll(profileDir, 0o755); err != nil {
		return failure(codeBrowserLaunchFailed, "create browser profile: "+err.Error()), nil
	}
	portFile := filepath.Join(profileDir, "DevToolsActivePort")
	_ = os.Remove(portFile)

	headless := p.cfg.BrowserHeadless
	if args.Headless != nil {
		headless = *args.Headless
	}
	commandArgs := []string{
		"--remote-debugging-port=0",
		"--user-data-dir=" + profileDir,
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-background-networking",
		"--disable-features=Translate,MediaRouter",
		"--disable-sync",
		"--disable-background-timer-throttling",
		"--disable-backgrounding-occluded-windows",
		"--disable-renderer-backgrounding",
	}
	if headless {
		commandArgs = append(commandArgs, "--headless=new", "--disable-gpu", "--window-size=1440,900")
	}

	command := exec.Command(executable, commandArgs...)
	stderr := &limitedBuffer{limit: 32 * 1024}
	command.Stderr = stderr
	if err := command.Start(); err != nil {
		return failure(codeBrowserLaunchFailed, "start browser: "+err.Error()), nil
	}
	job, err := assignBrowserProcess(command)
	if err != nil {
		_ = command.Process.Kill()
		return failure(codeBrowserLaunchFailed, "assign browser process: "+err.Error()), nil
	}
	go func() { _ = command.Wait() }()

	launchCtx, cancel := context.WithTimeout(ctx, p.cfg.launchTimeout())
	defer cancel()

	port, err := waitDevToolsPort(launchCtx, portFile)
	if err != nil {
		job.Close()
		_ = command.Process.Kill()
		return failure(codeBrowserLaunchFailed, launchError(err, stderr.String())), nil
	}
	endpoint := fmt.Sprintf("http://127.0.0.1:%d", port)
	version, err := waitDevToolsVersion(launchCtx, endpoint)
	if err != nil {
		job.Close()
		_ = command.Process.Kill()
		return failure(codeBrowserLaunchFailed, launchError(err, stderr.String())), nil
	}

	session, err := openBrowserSession(launchCtx, version.WebSocketDebuggerURL, "", true)
	if err != nil {
		job.Close()
		_ = command.Process.Kill()
		return failure(codeBrowserLaunchFailed, err.Error()), nil
	}
	session.launched = true
	session.browserName = version.Browser
	session.endpoint = endpoint
	session.cmd = command
	session.job = job

	if args.URL != "" {
		if err := p.navigateLocked(launchCtx, session, args.URL, 0); err != nil {
			session.close()
			return failure(codeBrowserLaunchFailed, err.Error()), nil
		}
	}

	p.browser = session
	name := version.Browser
	if name == "" {
		name = filepath.Base(executable)
	}
	content := fmt.Sprintf("Launched %s at %s and opened a new tab.", name, endpoint)
	if args.URL != "" {
		content += " Navigated to " + args.URL + "."
	}
	return success(content, map[string]any{
		"browser":   name,
		"endpoint":  endpoint,
		"target_id": session.targetID,
		"headless":  headless,
	}), nil
}

func launchError(err error, stderr string) string {
	detail := strings.TrimSpace(stderr)
	if detail == "" {
		return err.Error()
	}
	if len(detail) > 2000 {
		detail = detail[:2000]
	}
	return err.Error() + ": " + detail
}

func (p *plugin) browserConnect(ctx context.Context, args browserConnectArgs) (toolResult, error) {
	p.browserMu.Lock()
	defer p.browserMu.Unlock()
	p.closeBrowserLocked()

	callCtx, cancel := context.WithTimeout(ctx, p.cfg.launchTimeout())
	defer cancel()

	var version devToolsVersion
	wsURL := strings.TrimSpace(args.WSURL)
	endpoint := ""
	if wsURL == "" {
		endpoint = normalizeHTTPEndpoint(args.Endpoint)
		var err error
		version, err = waitDevToolsVersion(callCtx, endpoint)
		if err != nil {
			return failure(codeBrowserLaunchFailed, err.Error()), nil
		}
		wsURL = version.WebSocketDebuggerURL
	}

	newTab := true
	if args.NewTab != nil {
		newTab = *args.NewTab
	}
	session, err := openBrowserSession(callCtx, wsURL, strings.TrimSpace(args.TargetID), newTab)
	if err != nil {
		return failure(codeBrowserLaunchFailed, err.Error()), nil
	}
	session.browserName = version.Browser
	session.endpoint = endpoint

	p.browser = session
	name := version.Browser
	if name == "" {
		name = "browser"
	}
	content := fmt.Sprintf("Connected to %s.", name)
	if endpoint != "" {
		content += " Endpoint: " + endpoint + "."
	}
	return success(content, map[string]any{
		"browser":   name,
		"endpoint":  endpoint,
		"target_id": session.targetID,
	}), nil
}

func (p *plugin) browserNavigate(ctx context.Context, args browserNavigateArgs) (toolResult, error) {
	p.browserMu.Lock()
	defer p.browserMu.Unlock()
	session := p.browser
	if session == nil {
		return failure(codeBrowserNotConnected, "No browser session is open. Call browser_launch or browser_connect first."), nil
	}

	timeout := 15 * time.Second
	if args.TimeoutMS > 0 {
		timeout = time.Duration(args.TimeoutMS) * time.Millisecond
	}
	commandTimeout := p.cfg.commandTimeout()
	if budget := timeout + 5*time.Second; budget > commandTimeout {
		commandTimeout = budget
	}
	callCtx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	if err := p.navigateLocked(callCtx, session, args.URL, timeout); err != nil {
		return failure(codeBrowserCommandFailed, err.Error()), nil
	}
	url, title := pageIdentity(callCtx, session)
	session.url = url
	content := "Navigated to " + url
	if title != "" {
		content += " (" + title + ")"
	}
	content += "."
	return success(content, map[string]any{"url": url, "title": title}), nil
}

func (p *plugin) navigateLocked(ctx context.Context, session *browserSession, url string, timeout time.Duration) error {
	var result struct {
		ErrorText string `json:"errorText"`
	}
	if err := session.call(ctx, "Page.navigate", map[string]any{"url": url}, &result); err != nil {
		return err
	}
	if result.ErrorText != "" {
		return fmt.Errorf("navigate to %s: %s", url, result.ErrorText)
	}
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	return waitPageReady(ctx, session, timeout)
}

func waitPageReady(ctx context.Context, session *browserSession, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		raw, err := session.evaluate(ctx, "document.readyState", false)
		if err == nil {
			var state string
			if json.Unmarshal(raw, &state) == nil && state == "complete" {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(150 * time.Millisecond):
				}
				return nil
			}
		}
		if time.Now().After(deadline) {
			return errors.New("page did not reach readyState=complete in time")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(150 * time.Millisecond):
		}
	}
}

func pageIdentity(ctx context.Context, session *browserSession) (string, string) {
	raw, err := session.evaluate(ctx, "({url: location.href, title: document.title})", false)
	if err != nil {
		return session.url, ""
	}
	var info struct {
		URL   string `json:"url"`
		Title string `json:"title"`
	}
	if err := json.Unmarshal(raw, &info); err != nil {
		return session.url, ""
	}
	return info.URL, info.Title
}

func (p *plugin) browserSnapshot(ctx context.Context, args browserSnapshotArgs) (toolResult, error) {
	p.browserMu.Lock()
	defer p.browserMu.Unlock()
	session := p.browser
	if session == nil {
		return failure(codeBrowserNotConnected, "No browser session is open. Call browser_launch or browser_connect first."), nil
	}

	maxElements := args.MaxElements
	if maxElements == 0 {
		maxElements = 120
	}
	maxElements = clampInt(maxElements, 1, 300)

	callCtx, cancel := context.WithTimeout(ctx, p.cfg.commandTimeout())
	defer cancel()
	raw, err := session.evaluate(callCtx, snapshotExpression(maxElements), false)
	if err != nil {
		return failure(codeBrowserCommandFailed, err.Error()), nil
	}
	var snapshot pageSnapshot
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		return failure(codeBrowserCommandFailed, "decode page snapshot: "+err.Error()), nil
	}
	session.url = snapshot.URL
	return success(formatSnapshot(snapshot), map[string]any{
		"url":       snapshot.URL,
		"title":     snapshot.Title,
		"elements":  len(snapshot.Elements),
		"total":     snapshot.Total,
		"truncated": snapshot.Truncated,
	}), nil
}

func (p *plugin) browserClick(ctx context.Context, args browserClickArgs) (toolResult, error) {
	p.browserMu.Lock()
	defer p.browserMu.Unlock()
	session := p.browser
	if session == nil {
		return failure(codeBrowserNotConnected, "No browser session is open. Call browser_launch or browser_connect first."), nil
	}

	callCtx, cancel := context.WithTimeout(ctx, p.cfg.commandTimeout())
	defer cancel()

	x, y := 0, 0
	description := ""
	if args.Ref != "" || args.Selector != "" {
		rect, err := resolveElementRect(callCtx, session, args.Ref, args.Selector)
		if err != nil {
			return failure(codeElementNotFound, err.Error()), nil
		}
		x, y = rect.X, rect.Y
		description = rect.Tag
		if args.Ref != "" {
			description += " " + args.Ref
		}
	} else {
		x, y = *args.X, *args.Y
		description = fmt.Sprintf("(%d,%d)", x, y)
	}

	button := strings.ToLower(strings.TrimSpace(args.Button))
	switch button {
	case "":
		button = "left"
	case "left", "right", "middle":
	default:
		return toolResult{}, badArguments("button must be left, right or middle")
	}
	clickCount := args.ClickCount
	if clickCount == 0 {
		clickCount = 1
	}
	clickCount = clampInt(clickCount, 1, 3)

	if err := dispatchClick(callCtx, session, x, y, button, clickCount); err != nil {
		return failure(codeBrowserCommandFailed, err.Error()), nil
	}
	time.Sleep(150 * time.Millisecond)
	return success(fmt.Sprintf("Clicked %s at (%d,%d).", description, x, y), map[string]any{
		"x": x, "y": y, "button": button, "click_count": clickCount,
	}), nil
}

func (p *plugin) browserType(ctx context.Context, args browserTypeArgs) (toolResult, error) {
	p.browserMu.Lock()
	defer p.browserMu.Unlock()
	session := p.browser
	if session == nil {
		return failure(codeBrowserNotConnected, "No browser session is open. Call browser_launch or browser_connect first."), nil
	}
	if args.Ref == "" && args.Selector == "" {
		return toolResult{}, badArguments("ref or selector is required")
	}

	callCtx, cancel := context.WithTimeout(ctx, p.cfg.commandTimeout())
	defer cancel()

	tag, err := focusElement(callCtx, session, args.Ref, args.Selector)
	if err != nil {
		return failure(codeElementNotFound, err.Error()), nil
	}
	if args.Clear {
		if err := sendCDPKey(callCtx, session, mustKeyChord("ctrl+a")); err != nil {
			return failure(codeBrowserCommandFailed, err.Error()), nil
		}
	}
	if err := session.call(callCtx, "Input.insertText", map[string]any{"text": args.Text}, nil); err != nil {
		return failure(codeBrowserCommandFailed, err.Error()), nil
	}
	if args.Submit {
		if err := sendCDPKey(callCtx, session, mustKeyChord("enter")); err != nil {
			return failure(codeBrowserCommandFailed, err.Error()), nil
		}
	}
	content := fmt.Sprintf("Typed %d character(s) into %s.", len([]rune(args.Text)), tag)
	if args.Submit {
		content += " Pressed Enter."
	}
	return success(content, map[string]any{"tag": tag, "characters": len([]rune(args.Text))}), nil
}

func (p *plugin) browserPress(ctx context.Context, args browserPressArgs, chord keyChord) (toolResult, error) {
	p.browserMu.Lock()
	defer p.browserMu.Unlock()
	session := p.browser
	if session == nil {
		return failure(codeBrowserNotConnected, "No browser session is open. Call browser_launch or browser_connect first."), nil
	}

	callCtx, cancel := context.WithTimeout(ctx, p.cfg.commandTimeout())
	defer cancel()
	if err := sendCDPKey(callCtx, session, chord); err != nil {
		return failure(codeBrowserCommandFailed, err.Error()), nil
	}
	return success("Pressed "+chord.String()+".", map[string]any{"keys": chord.String()}), nil
}

func (p *plugin) browserEval(ctx context.Context, args browserEvalArgs) (toolResult, error) {
	p.browserMu.Lock()
	defer p.browserMu.Unlock()
	session := p.browser
	if session == nil {
		return failure(codeBrowserNotConnected, "No browser session is open. Call browser_launch or browser_connect first."), nil
	}

	awaitPromise := true
	if args.AwaitPromise != nil {
		awaitPromise = *args.AwaitPromise
	}
	callCtx, cancel := context.WithTimeout(ctx, p.cfg.commandTimeout())
	defer cancel()
	raw, err := session.evaluate(callCtx, args.Expression, awaitPromise)
	if err != nil {
		return failure(codeJavaScriptError, err.Error()), nil
	}

	content := string(raw)
	var pretty bytes.Buffer
	if json.Indent(&pretty, raw, "", "  ") == nil {
		content = pretty.String()
	}
	truncated := false
	if len(content) > 32*1024 {
		content = content[:32*1024]
		truncated = true
		content += "\n... (truncated)"
	}
	result := success(content, map[string]any{"truncated": truncated})
	result.Truncated = truncated
	return result, nil
}

func (p *plugin) browserScreenshot(ctx context.Context, args browserScreenshotArgs) (toolResult, error) {
	p.browserMu.Lock()
	defer p.browserMu.Unlock()
	session := p.browser
	if session == nil {
		return failure(codeBrowserNotConnected, "No browser session is open. Call browser_launch or browser_connect first."), nil
	}

	callCtx, cancel := context.WithTimeout(ctx, p.cfg.commandTimeout())
	defer cancel()

	capture := map[string]any{
		"format":      "png",
		"fromSurface": true,
	}
	source := "browser viewport"
	if args.FullPage {
		var metrics struct {
			ContentSize struct {
				Width  float64 `json:"width"`
				Height float64 `json:"height"`
			} `json:"cssContentSize"`
		}
		if err := session.call(callCtx, "Page.getLayoutMetrics", nil, &metrics); err == nil &&
			metrics.ContentSize.Width > 0 && metrics.ContentSize.Height > 0 {
			height := metrics.ContentSize.Height
			if height > 10000 {
				height = 10000
			}
			capture["clip"] = map[string]any{
				"x": 0, "y": 0,
				"width":  metrics.ContentSize.Width,
				"height": height,
				"scale":  1,
			}
			capture["captureBeyondViewport"] = true
			source = "browser full page"
		}
	}

	var shot struct {
		Data string `json:"data"`
	}
	if err := session.call(callCtx, "Page.captureScreenshot", capture, &shot); err != nil {
		return failure(codeBrowserCommandFailed, err.Error()), nil
	}
	data, err := base64.StdEncoding.DecodeString(shot.Data)
	if err != nil {
		return failure(codeBrowserCommandFailed, "decode screenshot: "+err.Error()), nil
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return failure(codeBrowserCommandFailed, "decode screenshot PNG: "+err.Error()), nil
	}
	img = scaleImage(img, p.cfg.ScreenshotMaxWidth)
	data, img, err = encodePNGWithin(img, maxScreenshotBytes)
	if err != nil {
		return failure(codeScreenshotFailed, err.Error()), nil
	}

	inline := p.cfg.InlineScreenshots
	if args.Inline != nil {
		inline = *args.Inline
	}
	return p.screenshotResult(data, img.Bounds().Dx(), img.Bounds().Dy(), source, inline, nil), nil
}

func (p *plugin) browserClose() (toolResult, error) {
	p.browserMu.Lock()
	defer p.browserMu.Unlock()
	session := p.browser
	if session == nil {
		return success("No browser session is open.", nil), nil
	}
	launched := session.launched
	name := session.browserName
	p.closeBrowserLocked()
	if launched {
		if name == "" {
			name = "browser"
		}
		return success("Closed "+name+" and ended the browser session.", map[string]any{"closed_browser": true}), nil
	}
	return success("Detached from the external browser and closed the controlled tab.",
		map[string]any{"closed_browser": false}), nil
}

func openBrowserSession(ctx context.Context, wsURL, targetID string, newTab bool) (*browserSession, error) {
	ws, err := wsDial(ctx, wsURL)
	if err != nil {
		return nil, fmt.Errorf("connect DevTools WebSocket: %w", err)
	}
	session := &browserSession{
		cdp:      newCDPClient(ws),
		targetID: targetID,
	}

	if session.targetID == "" {
		if !newTab {
			var targets struct {
				TargetInfos []struct {
					TargetID string `json:"targetId"`
					Type     string `json:"type"`
				} `json:"targetInfos"`
			}
			if err := session.browserCall(ctx, "Target.getTargets", nil, &targets); err == nil {
				for _, target := range targets.TargetInfos {
					if target.Type == "page" {
						session.targetID = target.TargetID
						break
					}
				}
			}
		}
		if session.targetID == "" {
			var created struct {
				TargetID string `json:"targetId"`
			}
			if err := session.browserCall(ctx, "Target.createTarget", map[string]any{"url": "about:blank"}, &created); err != nil {
				session.close()
				return nil, fmt.Errorf("create browser tab: %w", err)
			}
			session.targetID = created.TargetID
			session.ownsTarget = true
		}
	}

	var attached struct {
		SessionID string `json:"sessionId"`
	}
	if err := session.browserCall(ctx, "Target.attachToTarget", map[string]any{
		"targetId": session.targetID,
		"flatten":  true,
	}, &attached); err != nil {
		session.close()
		return nil, fmt.Errorf("attach to browser tab: %w", err)
	}
	session.sessionID = attached.SessionID

	_ = session.call(ctx, "Page.enable", nil, nil)
	_ = session.call(ctx, "Runtime.enable", nil, nil)
	return session, nil
}

type evaluateResponse struct {
	Result struct {
		Type        string          `json:"type"`
		Subtype     string          `json:"subtype"`
		Description string          `json:"description"`
		Value       json.RawMessage `json:"value"`
	} `json:"result"`
	ExceptionDetails *struct {
		Text      string `json:"text"`
		Exception *struct {
			Description string `json:"description"`
		} `json:"exception"`
	} `json:"exceptionDetails"`
}

func (s *browserSession) evaluate(ctx context.Context, expression string, awaitPromise bool) (json.RawMessage, error) {
	params := map[string]any{
		"expression":    expression,
		"returnByValue": true,
		"awaitPromise":  awaitPromise,
		"userGesture":   true,
	}
	var response evaluateResponse
	if err := s.call(ctx, "Runtime.evaluate", params, &response); err != nil {
		return nil, err
	}
	if response.ExceptionDetails != nil {
		message := response.ExceptionDetails.Text
		if exception := response.ExceptionDetails.Exception; exception != nil && exception.Description != "" {
			message = exception.Description
		}
		if message == "" {
			message = "JavaScript evaluation failed"
		}
		return nil, errors.New(message)
	}
	if len(response.Result.Value) == 0 {
		return json.RawMessage("null"), nil
	}
	return response.Result.Value, nil
}

func dispatchClick(ctx context.Context, session *browserSession, x, y int, button string, clickCount int) error {
	mask := 0
	switch button {
	case "left":
		mask = 1
	case "right":
		mask = 2
	case "middle":
		mask = 4
	}
	if err := session.call(ctx, "Input.dispatchMouseEvent", map[string]any{
		"type": "mouseMoved", "x": x, "y": y,
	}, nil); err != nil {
		return err
	}
	for index := 1; index <= clickCount; index++ {
		if err := session.call(ctx, "Input.dispatchMouseEvent", map[string]any{
			"type":       "mousePressed",
			"x":          x,
			"y":          y,
			"button":     button,
			"buttons":    mask,
			"clickCount": index,
		}, nil); err != nil {
			return err
		}
		if err := session.call(ctx, "Input.dispatchMouseEvent", map[string]any{
			"type":       "mouseReleased",
			"x":          x,
			"y":          y,
			"button":     button,
			"buttons":    0,
			"clickCount": index,
		}, nil); err != nil {
			return err
		}
	}
	return nil
}

func sendCDPKey(ctx context.Context, session *browserSession, chord keyChord) error {
	descriptor := cdpKeyFor(chord)
	modifiers := modifierMask(chord)
	text := ""
	keyDownType := "rawKeyDown"
	if !chord.HasCommandModifier() {
		keyDownType = "keyDown"
		text = chord.Text
		if hasModifier(chord, "shift") && len(text) == 1 && text[0] >= 'a' && text[0] <= 'z' {
			text = strings.ToUpper(text)
		}
	}
	down := map[string]any{
		"type":                  keyDownType,
		"modifiers":             modifiers,
		"key":                   descriptor.Key,
		"code":                  descriptor.Code,
		"windowsVirtualKeyCode": descriptor.VK,
		"nativeVirtualKeyCode":  descriptor.VK,
	}
	if text != "" {
		down["text"] = text
		down["unmodifiedText"] = text
	}
	if err := session.call(ctx, "Input.dispatchKeyEvent", down, nil); err != nil {
		return err
	}
	up := map[string]any{
		"type":                  "keyUp",
		"modifiers":             modifiers,
		"key":                   descriptor.Key,
		"code":                  descriptor.Code,
		"windowsVirtualKeyCode": descriptor.VK,
		"nativeVirtualKeyCode":  descriptor.VK,
	}
	return session.call(ctx, "Input.dispatchKeyEvent", up, nil)
}

type cdpKeyDescriptor struct {
	Key  string
	Code string
	VK   int
}

func cdpKeyFor(chord keyChord) cdpKeyDescriptor {
	switch chord.KeyName {
	case "enter":
		return cdpKeyDescriptor{Key: "Enter", Code: "Enter", VK: 13}
	case "tab":
		return cdpKeyDescriptor{Key: "Tab", Code: "Tab", VK: 9}
	case "escape":
		return cdpKeyDescriptor{Key: "Escape", Code: "Escape", VK: 27}
	case "space":
		return cdpKeyDescriptor{Key: " ", Code: "Space", VK: 32}
	case "backspace":
		return cdpKeyDescriptor{Key: "Backspace", Code: "Backspace", VK: 8}
	case "delete":
		return cdpKeyDescriptor{Key: "Delete", Code: "Delete", VK: 46}
	case "insert":
		return cdpKeyDescriptor{Key: "Insert", Code: "Insert", VK: 45}
	case "home":
		return cdpKeyDescriptor{Key: "Home", Code: "Home", VK: 36}
	case "end":
		return cdpKeyDescriptor{Key: "End", Code: "End", VK: 35}
	case "pageup":
		return cdpKeyDescriptor{Key: "PageUp", Code: "PageUp", VK: 33}
	case "pagedown":
		return cdpKeyDescriptor{Key: "PageDown", Code: "PageDown", VK: 34}
	case "arrowup":
		return cdpKeyDescriptor{Key: "ArrowUp", Code: "ArrowUp", VK: 38}
	case "arrowdown":
		return cdpKeyDescriptor{Key: "ArrowDown", Code: "ArrowDown", VK: 40}
	case "arrowleft":
		return cdpKeyDescriptor{Key: "ArrowLeft", Code: "ArrowLeft", VK: 37}
	case "arrowright":
		return cdpKeyDescriptor{Key: "ArrowRight", Code: "ArrowRight", VK: 39}
	case "capslock":
		return cdpKeyDescriptor{Key: "CapsLock", Code: "CapsLock", VK: 20}
	case "printscreen":
		return cdpKeyDescriptor{Key: "PrintScreen", Code: "PrintScreen", VK: 44}
	case "pause":
		return cdpKeyDescriptor{Key: "Pause", Code: "Pause", VK: 19}
	}
	if len(chord.KeyName) == 1 {
		character := chord.KeyName
		upper := strings.ToUpper(character)
		switch {
		case character >= "a" && character <= "z":
			key := character
			if hasModifier(chord, "shift") {
				key = upper
			}
			return cdpKeyDescriptor{Key: key, Code: "Key" + upper, VK: int(upper[0])}
		case character >= "0" && character <= "9":
			return cdpKeyDescriptor{Key: character, Code: "Digit" + character, VK: int(character[0])}
		}
		if code, ok := punctuationCodes[character]; ok {
			return cdpKeyDescriptor{Key: character, Code: code, VK: int(chord.Key)}
		}
	}
	return cdpKeyDescriptor{Key: chord.KeyName, Code: "", VK: int(chord.Key)}
}

var punctuationCodes = map[string]string{
	"-": "Minus", "=": "Equal", "[": "BracketLeft", "]": "BracketRight",
	";": "Semicolon", "'": "Quote", ",": "Comma", ".": "Period",
	"/": "Slash", "\\": "Backslash", "`": "Backquote",
}

func modifierMask(chord keyChord) int {
	mask := 0
	for _, name := range chord.ModNames {
		switch name {
		case "alt":
			mask |= 1
		case "ctrl":
			mask |= 2
		case "win":
			mask |= 4
		case "shift":
			mask |= 8
		}
	}
	return mask
}

func hasModifier(chord keyChord, name string) bool {
	for _, item := range chord.ModNames {
		if item == name {
			return true
		}
	}
	return false
}

func validateBrowserURL(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return badArguments("url is required")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return badArguments("invalid url: %v", err)
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https", "file", "about", "data":
		return nil
	default:
		return badArguments("unsupported url scheme %q; use http, https, file, about or data", parsed.Scheme)
	}
}

func normalizeHTTPEndpoint(endpoint string) string {
	endpoint = strings.TrimSpace(endpoint)
	if endpoint == "" {
		return "http://127.0.0.1:9222"
	}
	if !strings.HasPrefix(endpoint, "http://") && !strings.HasPrefix(endpoint, "https://") {
		endpoint = "http://" + endpoint
	}
	return strings.TrimRight(endpoint, "/")
}

func fetchDevToolsVersion(ctx context.Context, endpoint string) (devToolsVersion, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet,
		normalizeHTTPEndpoint(endpoint)+"/json/version", nil)
	if err != nil {
		return devToolsVersion{}, err
	}
	client := http.Client{Timeout: 5 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		return devToolsVersion{}, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return devToolsVersion{}, err
	}
	if response.StatusCode != http.StatusOK {
		return devToolsVersion{}, fmt.Errorf("DevTools endpoint returned %s", response.Status)
	}
	var version devToolsVersion
	if err := json.Unmarshal(body, &version); err != nil {
		return devToolsVersion{}, err
	}
	if version.WebSocketDebuggerURL == "" {
		return devToolsVersion{}, errors.New("DevTools endpoint did not return a WebSocket URL")
	}
	return version, nil
}

func waitDevToolsVersion(ctx context.Context, endpoint string) (devToolsVersion, error) {
	var lastErr error
	for {
		version, err := fetchDevToolsVersion(ctx, endpoint)
		if err == nil {
			return version, nil
		}
		lastErr = err
		select {
		case <-ctx.Done():
			if lastErr != nil {
				return devToolsVersion{}, fmt.Errorf("DevTools endpoint did not become ready: %w", lastErr)
			}
			return devToolsVersion{}, ctx.Err()
		case <-time.After(150 * time.Millisecond):
		}
	}
}

func waitDevToolsPort(ctx context.Context, path string) (int, error) {
	for {
		if data, err := os.ReadFile(path); err == nil {
			line := strings.SplitN(strings.TrimSpace(string(data)), "\n", 2)[0]
			if port, convErr := strconv.Atoi(strings.TrimSpace(line)); convErr == nil && port > 0 {
				return port, nil
			}
		}
		select {
		case <-ctx.Done():
			return 0, fmt.Errorf("browser did not write its DevTools port: %w", ctx.Err())
		case <-time.After(100 * time.Millisecond):
		}
	}
}

type elementRect struct {
	X   int
	Y   int
	Tag string
}

func resolveElementRect(ctx context.Context, session *browserSession, ref, selector string) (elementRect, error) {
	lookup, err := elementLookupExpression(ref, selector)
	if err != nil {
		return elementRect{}, err
	}
	expression := fmt.Sprintf(`(() => {
  const el = %s;
  if (!el) return {found: false};
  el.scrollIntoView({block: "center", inline: "center"});
  const rect = el.getBoundingClientRect();
  if (rect.width <= 0 || rect.height <= 0) return {found: false, hidden: true};
  return {found: true, x: rect.left + rect.width / 2, y: rect.top + rect.height / 2, tag: el.tagName.toLowerCase()};
})()`, lookup)
	raw, err := session.evaluate(ctx, expression, false)
	if err != nil {
		return elementRect{}, err
	}
	var result struct {
		Found  bool    `json:"found"`
		Hidden bool    `json:"hidden"`
		X      float64 `json:"x"`
		Y      float64 `json:"y"`
		Tag    string  `json:"tag"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return elementRect{}, err
	}
	if !result.Found {
		if result.Hidden {
			return elementRect{}, errors.New("element exists but is not visible")
		}
		return elementRect{}, errors.New("element was not found; call browser_snapshot again")
	}
	return elementRect{
		X:   int(math.Round(result.X)),
		Y:   int(math.Round(result.Y)),
		Tag: result.Tag,
	}, nil
}

func focusElement(ctx context.Context, session *browserSession, ref, selector string) (string, error) {
	lookup, err := elementLookupExpression(ref, selector)
	if err != nil {
		return "", err
	}
	expression := fmt.Sprintf(`(() => {
  const el = %s;
  if (!el) return {found: false};
  el.scrollIntoView({block: "center", inline: "center"});
  el.focus();
  return {found: true, tag: el.tagName.toLowerCase()};
})()`, lookup)
	raw, err := session.evaluate(ctx, expression, false)
	if err != nil {
		return "", err
	}
	var result struct {
		Found bool   `json:"found"`
		Tag   string `json:"tag"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return "", err
	}
	if !result.Found {
		return "", errors.New("element was not found; call browser_snapshot again")
	}
	return result.Tag, nil
}
