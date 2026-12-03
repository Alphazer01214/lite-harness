package main

import (
	"reflect"
	"testing"
)

func TestParseKeyChord(t *testing.T) {
	cases := []struct {
		raw       string
		keyName   string
		vk        uint16
		modifiers []string
		text      string
	}{
		{raw: "enter", keyName: "enter", vk: 13, text: "\r"},
		{raw: "Ctrl+c", keyName: "c", vk: 67, modifiers: []string{"ctrl"}, text: "c"},
		{raw: "ctrl+shift+s", keyName: "s", vk: 83, modifiers: []string{"ctrl", "shift"}, text: "S"},
		{raw: "alt+arrowleft", keyName: "arrowleft", vk: 37, modifiers: []string{"alt"}},
		{raw: "A", keyName: "a", vk: 65, modifiers: []string{"shift"}, text: "A"},
		{raw: "f5", keyName: "f5", vk: 0x74},
	}
	for _, testCase := range cases {
		chord, err := parseKeyChord(testCase.raw)
		if err != nil {
			t.Fatalf("parse %q: %v", testCase.raw, err)
		}
		if chord.KeyName != testCase.keyName || chord.Key != testCase.vk {
			t.Fatalf("parse %q = key %q vk %#x, want %q %#x",
				testCase.raw, chord.KeyName, chord.Key, testCase.keyName, testCase.vk)
		}
		if !reflect.DeepEqual(chord.ModNames, testCase.modifiers) {
			t.Fatalf("parse %q modifiers = %v, want %v", testCase.raw, chord.ModNames, testCase.modifiers)
		}
		if chord.Text != testCase.text {
			t.Fatalf("parse %q text = %q, want %q", testCase.raw, chord.Text, testCase.text)
		}
	}
}

func TestParseKeyChordRejectsInvalidInput(t *testing.T) {
	for _, raw := range []string{"", "ctrl", "ctrl+unknown", "hyper+a", "ctrl+"} {
		if _, err := parseKeyChord(raw); err == nil {
			t.Fatalf("parse %q should fail", raw)
		}
	}
}
