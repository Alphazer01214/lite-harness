package main

import "testing"

func TestMapScreenshotPoint(t *testing.T) {
	p := &plugin{lastShot: &shotGeometry{
		OriginX:      100,
		OriginY:      50,
		ScreenWidth:  1920,
		ScreenHeight: 1080,
		ImageWidth:   960,
		ImageHeight:  540,
	}}
	x, y, err := p.mapScreenshotPoint(480, 270)
	if err != nil {
		t.Fatalf("map: %v", err)
	}
	if x != 1060 || y != 590 {
		t.Fatalf("mapped to (%d,%d), want (1060,590)", x, y)
	}
}

func TestMapScreenshotPointRejectsOutOfBounds(t *testing.T) {
	p := &plugin{lastShot: &shotGeometry{
		ScreenWidth: 1920, ScreenHeight: 1080,
		ImageWidth: 960, ImageHeight: 540,
	}}
	for _, point := range [][2]int{{-1, 0}, {960, 0}, {0, 540}} {
		if _, _, err := p.mapScreenshotPoint(point[0], point[1]); err == nil {
			t.Fatalf("point %v should be rejected", point)
		}
	}
	if _, _, err := (&plugin{}).mapScreenshotPoint(1, 1); err == nil {
		t.Fatal("missing screenshot should be rejected")
	}
}
