package main

import (
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

type plugin struct {
	sdk *pluginsdk.Plugin
	cfg config

	seq atomic.Int64

	desktopMu        sync.Mutex
	lastShot         *shotGeometry
	lastShotHash     string
	lastShotAttached bool

	browserMu sync.Mutex
	browser   *browserSession
}

func newPlugin() (*plugin, error) {
	cfg, err := loadConfig(configPath)
	if err != nil {
		return nil, fmt.Errorf("load %s: %w", configPath, err)
	}
	return &plugin{
		sdk: pluginsdk.NewPlugin("computer-tool"),
		cfg: cfg,
	}, nil
}

func (p *plugin) registerHandlers() {
	p.sdk.Register("computer", "info", p.handleInfo)

	p.sdk.Register("computer", "screenshot", p.handleScreenshot)
	p.sdk.Register("computer", "screen_info", p.handleScreenInfo)
	p.sdk.Register("computer", "mouse", p.handleMouse)
	p.sdk.Register("computer", "keyboard", p.handleKeyboard)
	p.sdk.Register("computer", "window_list", p.handleWindowList)
	p.sdk.Register("computer", "window_focus", p.handleWindowFocus)

	p.sdk.Register("computer", "browser_launch", p.handleBrowserLaunch)
	p.sdk.Register("computer", "browser_connect", p.handleBrowserConnect)
	p.sdk.Register("computer", "browser_navigate", p.handleBrowserNavigate)
	p.sdk.Register("computer", "browser_snapshot", p.handleBrowserSnapshot)
	p.sdk.Register("computer", "browser_click", p.handleBrowserClick)
	p.sdk.Register("computer", "browser_type", p.handleBrowserType)
	p.sdk.Register("computer", "browser_press", p.handleBrowserPress)
	p.sdk.Register("computer", "browser_eval", p.handleBrowserEval)
	p.sdk.Register("computer", "browser_screenshot", p.handleBrowserScreenshot)
	p.sdk.Register("computer", "browser_close", p.handleBrowserClose)
}

func (p *plugin) shutdown() {
	p.browserMu.Lock()
	defer p.browserMu.Unlock()
	p.closeBrowserLocked()
}

func (p *plugin) nextSeq() int64 {
	return p.seq.Add(1)
}
