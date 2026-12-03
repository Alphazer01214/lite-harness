package main

import (
	"strings"
	"testing"
)

func TestFormatSnapshotListsRefsAndValues(t *testing.T) {
	checked := true
	snapshot := pageSnapshot{
		URL:   "https://example.com",
		Title: "Example",
		Text:  "Hello world",
		Elements: []pageElement{{
			Ref: "e1", Tag: "input", Type: "text", Name: "Search",
			Value: "query", X: 120, Y: 40, Checked: &checked,
		}},
		Total: 3, Truncated: true,
	}
	content := formatSnapshot(snapshot)
	for _, want := range []string{
		"URL: https://example.com",
		"Title: Example",
		"Hello world",
		`[e1] input[type=text] "Search" at (120,40) value="query" checked=true`,
		"snapshot truncated",
	} {
		if !strings.Contains(content, want) {
			t.Fatalf("snapshot content missing %q:\n%s", want, content)
		}
	}
}

func TestElementLookupExpression(t *testing.T) {
	expression, err := elementLookupExpression("e12", "")
	if err != nil {
		t.Fatalf("ref lookup: %v", err)
	}
	if !strings.Contains(expression, `data-computer-ref="e12"`) {
		t.Fatalf("ref lookup = %s", expression)
	}

	expression, err = elementLookupExpression("", `button[type="submit"]`)
	if err != nil {
		t.Fatalf("selector lookup: %v", err)
	}
	if !strings.Contains(expression, `document.querySelector("button`) {
		t.Fatalf("selector lookup = %s", expression)
	}

	if _, err := elementLookupExpression("e1; alert(1)", ""); err == nil {
		t.Fatal("invalid ref should be rejected")
	}
}
