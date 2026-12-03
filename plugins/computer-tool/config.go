package main

import (
	"encoding/json"
	"errors"
	"os"
	"time"
)

const configPath = "config.json"

const (
	defaultScreenshotMaxWidth      = 1600
	minScreenshotMaxWidth          = 64
	maxScreenshotMaxWidth          = 4096
	defaultScreenshotRetention     = 100
	maxScreenshotRetention         = 10000
	defaultBrowserLaunchTimeoutMS  = 20000
	maxBrowserLaunchTimeoutMS      = 120000
	defaultBrowserCommandTimeoutMS = 30000
	maxBrowserCommandTimeoutMS     = 300000

	maxScreenshotBytes = 4 << 20
)

type config struct {
	InlineScreenshots bool `json:"inline_screenshots"`
	SaveScreenshots   bool `json:"save_screenshots"`

	ScreenshotMaxWidth  int `json:"screenshot_max_width"`
	ScreenshotRetention int `json:"screenshot_retention"`

	BrowserPath             string `json:"browser_path"`
	BrowserProfileDir       string `json:"browser_profile_dir"`
	BrowserHeadless         bool   `json:"browser_headless"`
	BrowserLaunchTimeoutMS  int    `json:"browser_launch_timeout_ms"`
	BrowserCommandTimeoutMS int    `json:"browser_command_timeout_ms"`
}

func defaultConfig() config {
	return config{
		InlineScreenshots:       true,
		SaveScreenshots:         true,
		ScreenshotMaxWidth:      defaultScreenshotMaxWidth,
		ScreenshotRetention:     defaultScreenshotRetention,
		BrowserLaunchTimeoutMS:  defaultBrowserLaunchTimeoutMS,
		BrowserCommandTimeoutMS: defaultBrowserCommandTimeoutMS,
	}
}

func loadConfig(path string) (config, error) {
	cfg := defaultConfig()
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		cfg.normalize()
		return cfg, nil
	}
	if err != nil {
		return config{}, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return config{}, err
	}
	cfg.normalize()
	return cfg, nil
}

func (c *config) normalize() {
	if c.ScreenshotMaxWidth == 0 {
		c.ScreenshotMaxWidth = defaultScreenshotMaxWidth
	}
	c.ScreenshotMaxWidth = clampInt(c.ScreenshotMaxWidth, minScreenshotMaxWidth, maxScreenshotMaxWidth)

	if c.ScreenshotRetention == 0 {
		c.ScreenshotRetention = defaultScreenshotRetention
	}
	c.ScreenshotRetention = clampInt(c.ScreenshotRetention, 1, maxScreenshotRetention)

	if c.BrowserLaunchTimeoutMS == 0 {
		c.BrowserLaunchTimeoutMS = defaultBrowserLaunchTimeoutMS
	}
	c.BrowserLaunchTimeoutMS = clampInt(c.BrowserLaunchTimeoutMS, 1000, maxBrowserLaunchTimeoutMS)

	if c.BrowserCommandTimeoutMS == 0 {
		c.BrowserCommandTimeoutMS = defaultBrowserCommandTimeoutMS
	}
	c.BrowserCommandTimeoutMS = clampInt(c.BrowserCommandTimeoutMS, 1000, maxBrowserCommandTimeoutMS)
}

func (c config) launchTimeout() time.Duration {
	return time.Duration(c.BrowserLaunchTimeoutMS) * time.Millisecond
}

func (c config) commandTimeout() time.Duration {
	return time.Duration(c.BrowserCommandTimeoutMS) * time.Millisecond
}

func clampInt(value, min, max int) int {
	if value < min {
		return min
	}
	if value > max {
		return max
	}
	return value
}
