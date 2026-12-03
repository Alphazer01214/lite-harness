package main

import (
	"image"
	"math/rand"
	"testing"
)

func TestScaleImageKeepsAspectRatio(t *testing.T) {
	source := image.NewNRGBA(image.Rect(0, 0, 200, 100))
	scaled := scaleImage(source, 100)
	bounds := scaled.Bounds()
	if bounds.Dx() != 100 || bounds.Dy() != 50 {
		t.Fatalf("scaled to %dx%d, want 100x50", bounds.Dx(), bounds.Dy())
	}
}

func TestRememberShotDetectsDuplicates(t *testing.T) {
	p := &plugin{}
	if p.rememberShot([]byte("a"), true) {
		t.Fatal("first capture marked duplicate")
	}
	if !p.rememberShot([]byte("a"), true) {
		t.Fatal("identical attached capture not marked duplicate")
	}
	if p.rememberShot([]byte("b"), true) {
		t.Fatal("changed capture marked duplicate")
	}
	if p.rememberShot([]byte("c"), false) {
		t.Fatal("non-inline capture marked duplicate")
	}
	if p.rememberShot([]byte("c"), true) {
		t.Fatal("inline capture was suppressed because an earlier non-inline capture matched")
	}
}

func TestScaleImageKeepsSmallImages(t *testing.T) {
	source := image.NewNRGBA(image.Rect(0, 0, 80, 40))
	if got := scaleImage(source, 100); got != source {
		t.Fatal("image within the limit should be returned unchanged")
	}
}

func TestEncodePNGWithinDownscalesNoise(t *testing.T) {
	source := image.NewNRGBA(image.Rect(0, 0, 512, 512))
	random := rand.New(rand.NewSource(7))
	for index := range source.Pix {
		source.Pix[index] = byte(random.Intn(256))
	}
	data, final, err := encodePNGWithin(source, 32*1024)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	if len(data) > 32*1024 {
		t.Fatalf("encoded %d bytes, want <= 32768", len(data))
	}
	if final.Bounds().Dx() >= source.Bounds().Dx() {
		t.Fatal("noise image should have been downscaled")
	}
}
