package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

func TestEffectiveDisabledUsesLegacyAllowlist(t *testing.T) {
	cfg := config{Capabilities: []string{"file", "shell"}}
	providers := descriptorsFromCapabilities([]string{"file", "shell", "python", "computer"})
	disabled := effectiveDisabled(cfg, providers)
	want := map[string]bool{"python": true, "computer": true}
	if !reflect.DeepEqual(disabled, want) {
		t.Fatalf("disabled = %v, want %v", disabled, want)
	}

	cfg = config{DisabledCapabilities: []string{"computer"}}
	disabled = effectiveDisabled(cfg, providers)
	want = map[string]bool{"computer": true}
	if !reflect.DeepEqual(disabled, want) {
		t.Fatalf("disabled = %v, want %v", disabled, want)
	}
}

func TestSelectProviders(t *testing.T) {
	providers := descriptorsFromCapabilities([]string{"file", "shell", "python"})
	selected := selectProviders(config{DisabledCapabilities: []string{"shell"}}, providers)
	if !reflect.DeepEqual(selected, []providerDescriptor{
		{Capability: "file"},
		{Capability: "python"},
	}) {
		t.Fatalf("selected = %+v", selected)
	}
}

func TestSettingsSavePersistsDisabledAndInvalidatesCatalog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	p := &plugin{
		cfg: config{
			Capabilities:  []string{"file", "shell", "python"},
			RefreshTTLMS:  defaultRefreshTTLMS,
			InfoTimeoutMS: defaultInfoTimeoutMS,
		},
		configPath: path,
		catalog:    &catalog{Generation: 1},
	}

	payload := json.RawMessage(`{"values":{
		"providers":[
			{"capability":"file","enabled":true},
			{"capability":"shell","enabled":false},
			{"capability":"python","enabled":true},
			{"capability":"computer","enabled":true}
		],
		"refresh_ttl_ms": 2500,
		"info_timeout_ms": 900
	}}`)
	if _, err := p.handleSettingsSave(context.Background(), &pluginsdk.Request{Payload: payload}); err != nil {
		t.Fatalf("save: %v", err)
	}
	if p.catalog != nil {
		t.Fatal("catalog should be invalidated")
	}
	if p.configRevision != 1 {
		t.Fatalf("config revision = %d, want 1", p.configRevision)
	}

	saved, diagnostics, err := loadConfig(path)
	if err != nil {
		t.Fatalf("load saved config: %v", err)
	}
	if len(diagnostics) != 0 {
		t.Fatalf("diagnostics = %+v", diagnostics)
	}
	if len(saved.Capabilities) != 0 {
		t.Fatalf("legacy allowlist should be cleared: %v", saved.Capabilities)
	}
	if !reflect.DeepEqual(saved.DisabledCapabilities, []string{"shell"}) {
		t.Fatalf("disabled = %v", saved.DisabledCapabilities)
	}
	if saved.RefreshTTLMS != 2500 || saved.InfoTimeoutMS != 900 {
		t.Fatalf("timings = %d/%d", saved.RefreshTTLMS, saved.InfoTimeoutMS)
	}
}

func TestSettingsSaveTimingsOnlyKeepsSelection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	p := &plugin{
		cfg: config{
			Capabilities:  []string{"file"},
			RefreshTTLMS:  defaultRefreshTTLMS,
			InfoTimeoutMS: defaultInfoTimeoutMS,
		},
		configPath: path,
	}

	payload := json.RawMessage(`{"values":{"refresh_ttl_ms":3000,"info_timeout_ms":1000}}`)
	if _, err := p.handleSettingsSave(context.Background(), &pluginsdk.Request{Payload: payload}); err != nil {
		t.Fatalf("save: %v", err)
	}
	if !reflect.DeepEqual(p.currentConfig().Capabilities, []string{"file"}) {
		t.Fatalf("legacy allowlist = %v, want [file]", p.currentConfig().Capabilities)
	}
}

func TestSettingsSaveRejectsNonPositiveTimings(t *testing.T) {
	p := &plugin{cfg: defaultConfig(), configPath: filepath.Join(t.TempDir(), "config.json")}
	payload := json.RawMessage(`{"values":{"refresh_ttl_ms":0,"info_timeout_ms":900}}`)
	if _, err := p.handleSettingsSave(context.Background(), &pluginsdk.Request{Payload: payload}); err == nil {
		t.Fatal("zero refresh_ttl_ms should be rejected")
	}
}
