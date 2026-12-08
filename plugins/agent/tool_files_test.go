package main

import (
	"testing"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

func TestNormalizeToolResultFiles(t *testing.T) {
	files := []pluginsdk.File{
		{Name: "shot.png", Mime: "image/png", Data: []byte("png")},
		{Name: "notes.txt", Mime: "text/plain", Data: []byte("text")},
		{Name: "empty.png", Mime: "image/png"},
		{Name: "big.png", Mime: "image/png", Data: make([]byte, maxToolResultImageBytes+1)},
		{Name: "remote.png", Mime: "image/png", URL: "https://example.com/a.png"},
	}
	out := normalizeToolResultFiles(files)
	if len(out) != 2 {
		t.Fatalf("kept %d files, want 2", len(out))
	}
	if out[0].Name != "shot.png" || out[1].Name != "remote.png" {
		t.Fatalf("unexpected files: %+v", out)
	}
}
