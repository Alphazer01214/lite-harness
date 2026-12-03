package main

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestParseProviderSnapshot(t *testing.T) {
	raw := json.RawMessage(`{
		"plugins": [
			{"name": "file-tools", "state": "active", "tool_providers": ["file"]},
			{"name": "shell-tools", "state": "inactive", "tool_providers": ["shell"]},
			{"name": "prompter", "state": "active", "tool_providers": ["skill", "mcp", "tool"]},
			{"name": "computer-tool", "state": "active", "tool_providers": ["computer"]},
			{"name": "agent", "state": "active"}
		]
	}`)
	providers, err := parseProviderSnapshot(raw)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	want := []providerDescriptor{
		{Capability: "computer", Plugin: "computer-tool"},
		{Capability: "file", Plugin: "file-tools"},
		{Capability: "mcp", Plugin: "prompter"},
		{Capability: "skill", Plugin: "prompter"},
	}
	if !reflect.DeepEqual(providers, want) {
		t.Fatalf("providers = %+v, want %+v", providers, want)
	}
}

func TestMergeLegacyProviders(t *testing.T) {
	merged := mergeLegacyProviders(
		[]providerDescriptor{{Capability: "computer", Plugin: "computer-tool"}},
		[]string{"file", "computer"},
	)
	want := []providerDescriptor{
		{Capability: "computer", Plugin: "computer-tool"},
		{Capability: "file"},
	}
	if !reflect.DeepEqual(merged, want) {
		t.Fatalf("merged = %+v, want %+v", merged, want)
	}
}

func TestDescriptorsFromCapabilitiesSorts(t *testing.T) {
	providers := descriptorsFromCapabilities([]string{"shell", "file"})
	want := []providerDescriptor{{Capability: "file"}, {Capability: "shell"}}
	if !reflect.DeepEqual(providers, want) {
		t.Fatalf("providers = %+v", providers)
	}
}
