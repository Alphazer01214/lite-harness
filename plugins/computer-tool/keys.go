package main

import (
	"fmt"
	"strings"
	"unicode"
)

type keyChord struct {
	Modifiers []uint16
	ModNames  []string
	Key       uint16
	KeyName   string
	Extended  bool
	Text      string
}

func (c keyChord) String() string {
	parts := append([]string{}, c.ModNames...)
	parts = append(parts, c.KeyName)
	return strings.Join(parts, "+")
}

func (c keyChord) HasCommandModifier() bool {
	for _, name := range c.ModNames {
		switch name {
		case "ctrl", "alt", "win":
			return true
		}
	}
	return false
}

type namedKey struct {
	VK       uint16
	Name     string
	Extended bool
	Text     string
}

var namedKeys = map[string]namedKey{
	"enter":       {VK: 0x0D, Name: "enter", Text: "\r"},
	"return":      {VK: 0x0D, Name: "enter", Text: "\r"},
	"tab":         {VK: 0x09, Name: "tab", Text: "\t"},
	"esc":         {VK: 0x1B, Name: "escape"},
	"escape":      {VK: 0x1B, Name: "escape"},
	"space":       {VK: 0x20, Name: "space", Text: " "},
	"backspace":   {VK: 0x08, Name: "backspace"},
	"delete":      {VK: 0x2E, Name: "delete", Extended: true},
	"del":         {VK: 0x2E, Name: "delete", Extended: true},
	"insert":      {VK: 0x2D, Name: "insert", Extended: true},
	"home":        {VK: 0x24, Name: "home", Extended: true},
	"end":         {VK: 0x23, Name: "end", Extended: true},
	"pageup":      {VK: 0x21, Name: "pageup", Extended: true},
	"pgup":        {VK: 0x21, Name: "pageup", Extended: true},
	"pagedown":    {VK: 0x22, Name: "pagedown", Extended: true},
	"pgdn":        {VK: 0x22, Name: "pagedown", Extended: true},
	"up":          {VK: 0x26, Name: "arrowup", Extended: true},
	"arrowup":     {VK: 0x26, Name: "arrowup", Extended: true},
	"down":        {VK: 0x28, Name: "arrowdown", Extended: true},
	"arrowdown":   {VK: 0x28, Name: "arrowdown", Extended: true},
	"left":        {VK: 0x25, Name: "arrowleft", Extended: true},
	"arrowleft":   {VK: 0x25, Name: "arrowleft", Extended: true},
	"right":       {VK: 0x27, Name: "arrowright", Extended: true},
	"arrowright":  {VK: 0x27, Name: "arrowright", Extended: true},
	"capslock":    {VK: 0x14, Name: "capslock"},
	"printscreen": {VK: 0x2C, Name: "printscreen"},
	"pause":       {VK: 0x13, Name: "pause"},
	"-":           {VK: 0xBD, Name: "-", Text: "-"},
	"=":           {VK: 0xBB, Name: "=", Text: "="},
	"[":           {VK: 0xDB, Name: "[", Text: "["},
	"]":           {VK: 0xDD, Name: "]", Text: "]"},
	";":           {VK: 0xBA, Name: ";", Text: ";"},
	"'":           {VK: 0xDE, Name: "'", Text: "'"},
	",":           {VK: 0xBC, Name: ",", Text: ","},
	".":           {VK: 0xBE, Name: ".", Text: "."},
	"/":           {VK: 0xBF, Name: "/", Text: "/"},
	"\\":          {VK: 0xDC, Name: "\\", Text: "\\"},
	"`":           {VK: 0xC0, Name: "`", Text: "`"},
}

func init() {
	for index := 1; index <= 12; index++ {
		name := fmt.Sprintf("f%d", index)
		namedKeys[name] = namedKey{VK: uint16(0x6F + index), Name: name}
	}
}

var modifierKeys = map[string]namedKey{
	"ctrl":    {VK: 0x11, Name: "ctrl"},
	"control": {VK: 0x11, Name: "ctrl"},
	"shift":   {VK: 0x10, Name: "shift"},
	"alt":     {VK: 0x12, Name: "alt"},
	"option":  {VK: 0x12, Name: "alt"},
	"win":     {VK: 0x5B, Name: "win"},
	"meta":    {VK: 0x5B, Name: "win"},
	"cmd":     {VK: 0x5B, Name: "win"},
	"command": {VK: 0x5B, Name: "win"},
	"super":   {VK: 0x5B, Name: "win"},
}

// parseKeyChord accepts "enter", "a", "ctrl+c" and "alt+arrowleft". The last
// token is the key; earlier tokens are modifiers.
func mustKeyChord(raw string) keyChord {
	chord, err := parseKeyChord(raw)
	if err != nil {
		return keyChord{Key: 0x0D, KeyName: "enter"}
	}
	return chord
}

func parseKeyChord(raw string) (keyChord, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return keyChord{}, fmt.Errorf("keys is required")
	}
	tokens := strings.Split(trimmed, "+")
	for index := range tokens {
		tokens[index] = strings.TrimSpace(tokens[index])
	}
	if len(tokens) == 0 || tokens[len(tokens)-1] == "" {
		return keyChord{}, fmt.Errorf("keys %q does not name a key", raw)
	}

	chord := keyChord{}
	seen := map[string]bool{}
	for _, token := range tokens[:len(tokens)-1] {
		modifier, ok := modifierKeys[strings.ToLower(token)]
		if !ok {
			return keyChord{}, fmt.Errorf("unknown modifier %q in %q", token, raw)
		}
		if seen[modifier.Name] {
			continue
		}
		seen[modifier.Name] = true
		chord.Modifiers = append(chord.Modifiers, modifier.VK)
		chord.ModNames = append(chord.ModNames, modifier.Name)
	}

	keyToken := tokens[len(tokens)-1]
	lower := strings.ToLower(keyToken)
	if _, ok := modifierKeys[lower]; ok {
		return keyChord{}, fmt.Errorf("keys %q contains only modifiers", raw)
	}
	if key, ok := namedKeys[lower]; ok {
		chord.Key = key.VK
		chord.KeyName = key.Name
		chord.Extended = key.Extended
		chord.Text = key.Text
		return chord, nil
	}
	if len([]rune(keyToken)) == 1 {
		r := []rune(keyToken)[0]
		chord.KeyName = string(unicode.ToLower(r))
		if unicode.IsUpper(r) && !seen["shift"] {
			chord.Modifiers = append(chord.Modifiers, modifierKeys["shift"].VK)
			chord.ModNames = append(chord.ModNames, "shift")
			seen["shift"] = true
		}
		chord.Text = string(r)
		if seen["shift"] && r >= 'a' && r <= 'z' {
			chord.Text = string(unicode.ToUpper(r))
		}
		switch {
		case r >= 'a' && r <= 'z':
			chord.Key = uint16(unicode.ToUpper(r))
		case r >= 'A' && r <= 'Z':
			chord.Key = uint16(r)
		case r >= '0' && r <= '9':
			chord.Key = uint16(r)
		default:
			return keyChord{}, fmt.Errorf("unsupported key %q", keyToken)
		}
		return chord, nil
	}
	return keyChord{}, fmt.Errorf("unknown key %q", keyToken)
}
