package main

import (
	"encoding/json"
	"regexp"
	"testing"
)

func TestToolInfoSchemasAreValid(t *testing.T) {
	namePattern := regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
	methodPattern := regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

	info := (&plugin{}).toolInfo()
	if info.Capability != "computer" {
		t.Fatalf("capability = %q", info.Capability)
	}
	if len(info.Tools) == 0 {
		t.Fatal("no tools declared")
	}
	seen := map[string]bool{}
	for _, tool := range info.Tools {
		if !namePattern.MatchString(tool.Name) {
			t.Fatalf("invalid tool name %q", tool.Name)
		}
		if seen[tool.Name] {
			t.Fatalf("duplicate tool %q", tool.Name)
		}
		seen[tool.Name] = true
		if !methodPattern.MatchString(tool.Method) || tool.Method == "info" {
			t.Fatalf("invalid method %q for %s", tool.Method, tool.Name)
		}
		if tool.Description == "" {
			t.Fatalf("%s has no description", tool.Name)
		}
		var schema map[string]json.RawMessage
		if err := json.Unmarshal(tool.Parameters, &schema); err != nil {
			t.Fatalf("%s parameters: %v", tool.Name, err)
		}
		var kind string
		if err := json.Unmarshal(schema["type"], &kind); err != nil || kind != "object" {
			t.Fatalf("%s parameters.type = %q", tool.Name, kind)
		}
	}
}
