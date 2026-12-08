//go:build !windows && !darwin

package main

import "image"

func preparePlatform() {}

func captureScreenImage(region *screenRect) (image.Image, screenRect, error) {
	return nil, screenRect{}, errPlatformUnsupported
}

func getScreenInfo() (screenInfoResult, error) {
	return screenInfoResult{}, errPlatformUnsupported
}

func mouseAction(action string, x, y int, hasXY bool, toX, toY, amount int, horizontal bool) error {
	return errPlatformUnsupported
}

func typeText(text string) error {
	return errPlatformUnsupported
}

func sendKeyChord(chord keyChord) error {
	return errPlatformUnsupported
}

func listWindows(includeHidden bool) ([]windowInfo, error) {
	return nil, errPlatformUnsupported
}

func windowScreenRect(id uint64) (screenRect, string, bool, error) {
	return screenRect{}, "", false, errPlatformUnsupported
}

func focusWindow(id uint64) error {
	return errPlatformUnsupported
}
