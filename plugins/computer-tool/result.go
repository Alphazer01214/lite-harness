package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

const (
	codePlatformUnsupported = "platform_unsupported"
	codeScreenshotFailed    = "screenshot_failed"
	codeWindowNotFound      = "window_not_found"
	codeWindowMinimized     = "window_minimized"
	codeDesktopActionFailed = "desktop_action_failed"
	codePermissionDenied    = "permission_denied"

	codeBrowserNotConnected  = "browser_not_connected"
	codeBrowserLaunchFailed  = "browser_launch_failed"
	codeBrowserCommandFailed = "browser_command_failed"
	codeElementNotFound      = "element_not_found"
	codeJavaScriptError      = "javascript_error"
)

// screenshotResult saves the PNG, optionally attaches it as an image, and
// reports both destinations in meta.
func (p *plugin) screenshotResult(png []byte, width, height int, source string, inline bool, mapping *shotGeometry) toolResult {
	meta := map[string]any{
		"width":  width,
		"height": height,
		"bytes":  len(png),
		"source": source,
		"inline": inline,
	}
	content := fmt.Sprintf("Screenshot captured (%dx%d, %s) from %s.",
		width, height, formatBytes(len(png)), source)

	if mapping != nil && mapping.ImageWidth > 0 && mapping.ImageHeight > 0 {
		meta["origin_x"] = mapping.OriginX
		meta["origin_y"] = mapping.OriginY
		meta["screen_width"] = mapping.ScreenWidth
		meta["screen_height"] = mapping.ScreenHeight
		content += fmt.Sprintf(
			" Image %dx%d maps to screen area (%d,%d) %dx%d; pass mouse coordinates from this image with from_screenshot=true.",
			mapping.ImageWidth, mapping.ImageHeight,
			mapping.OriginX, mapping.OriginY, mapping.ScreenWidth, mapping.ScreenHeight)
	}

	if p.cfg.SaveScreenshots {
		path, err := p.saveScreenshot(png)
		if err != nil {
			meta["save_error"] = err.Error()
		} else {
			meta["path"] = path
			content += " Saved to " + path + "."
		}
	}

	duplicate := p.rememberShot(png, inline)
	if duplicate {
		meta["duplicate"] = true
	}
	result := success(content, meta)
	if inline {
		if duplicate {
			result.Content += " The capture is identical to the previous screenshot, so it was not attached again."
		} else {
			result.Files = []pluginsdk.File{{
				Name: fmt.Sprintf("screenshot-%d.png", p.nextSeq()),
				Mime: "image/png",
				Data: png,
			}}
			result.Content += " The PNG is attached as an image."
		}
	} else {
		result.Content += " Image attachment is disabled."
	}
	return result
}

// rememberShot reports whether png is identical to the previous capture. An
// unchanged full-screen screenshot is not attached again, which keeps repeated
// visual polling from inflating the model context.
func (p *plugin) rememberShot(png []byte, inline bool) bool {
	sum := sha256.Sum256(png)
	key := string(sum[:])
	p.desktopMu.Lock()
	defer p.desktopMu.Unlock()
	duplicate := inline && p.lastShotHash == key && p.lastShotAttached
	p.lastShotHash = key
	p.lastShotAttached = inline && !duplicate
	return duplicate
}

func (p *plugin) saveScreenshot(data []byte) (string, error) {
	dir := filepath.Join("data", "screenshots")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	name := fmt.Sprintf("shot-%s-%d.png", time.Now().Format("20060102-150405"), p.nextSeq())
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return "", err
	}
	p.pruneScreenshots(dir, p.cfg.ScreenshotRetention)
	return path, nil
}

func (p *plugin) pruneScreenshots(dir string, keep int) {
	if keep <= 0 {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type shot struct {
		name    string
		modTime time.Time
	}
	shots := make([]shot, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".png") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		shots = append(shots, shot{name: entry.Name(), modTime: info.ModTime()})
	}
	if len(shots) <= keep {
		return
	}
	sort.Slice(shots, func(i, j int) bool { return shots[i].modTime.After(shots[j].modTime) })
	for _, old := range shots[keep:] {
		_ = os.Remove(filepath.Join(dir, old.name))
	}
}

func formatBytes(value int) string {
	const unit = 1024
	if value < unit {
		return fmt.Sprintf("%d B", value)
	}
	div, exp := int64(unit), 0
	for n := int64(value) / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(value)/float64(div), "KMGT"[exp])
}
