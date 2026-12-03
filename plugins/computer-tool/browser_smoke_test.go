//go:build windows

package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestBrowserHeadlessSmoke(t *testing.T) {
	requireSmoke(t)
	p, err := newPlugin()
	if err != nil {
		t.Fatalf("new plugin: %v", err)
	}
	p.cfg.BrowserHeadless = true
	p.cfg.InlineScreenshots = false
	p.cfg.SaveScreenshots = false
	p.cfg.BrowserProfileDir = t.TempDir()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	headless := true
	result, err := p.browserLaunch(ctx, browserLaunchArgs{Headless: &headless})
	if err != nil {
		t.Fatalf("launch: %v", err)
	}
	if result.IsError {
		t.Fatalf("launch: %s", result.Content)
	}
	defer func() {
		p.browserMu.Lock()
		p.closeBrowserLocked()
		p.browserMu.Unlock()
	}()

	url := "data:text/html,<html><title>Smoke</title><body>" +
		"<input id=q aria-label=Search><button onclick=\"document.title='clicked'\">Go</button>" +
		"</body></html>"
	result, err = p.browserNavigate(ctx, browserNavigateArgs{URL: url})
	if err != nil {
		t.Fatalf("navigate: %v", err)
	}
	if result.IsError {
		t.Fatalf("navigate: %s", result.Content)
	}

	result, err = p.browserSnapshot(ctx, browserSnapshotArgs{})
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if result.IsError {
		t.Fatalf("snapshot: %s", result.Content)
	}
	for _, want := range []string{"Smoke", "[e1]", "input", "button"} {
		if !strings.Contains(result.Content, want) {
			t.Fatalf("snapshot missing %q:\n%s", want, result.Content)
		}
	}

	result, err = p.browserType(ctx, browserTypeArgs{Selector: "#q", Text: "hello"})
	if err != nil || result.IsError {
		t.Fatalf("type: %v %s", err, result.Content)
	}

	result, err = p.browserClick(ctx, browserClickArgs{Selector: "button"})
	if err != nil || result.IsError {
		t.Fatalf("click: %v %s", err, result.Content)
	}

	result, err = p.browserEval(ctx, browserEvalArgs{Expression: "document.title"})
	if err != nil || result.IsError {
		t.Fatalf("eval: %v %s", err, result.Content)
	}
	if !strings.Contains(result.Content, "clicked") {
		t.Fatalf("eval title = %s", result.Content)
	}

	result, err = p.browserScreenshot(ctx, browserScreenshotArgs{})
	if err != nil || result.IsError {
		t.Fatalf("screenshot: %v %s", err, result.Content)
	}
	if len(result.Files) != 0 {
		t.Fatal("inline disabled but files were returned")
	}

	result, err = p.browserClose()
	if err != nil || result.IsError {
		t.Fatalf("close: %v %s", err, result.Content)
	}
}
