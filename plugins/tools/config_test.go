package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestConfigNormalize(t *testing.T) {
	cfg := config{
		Capabilities:         []string{"file", " file ", "bad Cap", "host", "tool", "file", ""},
		DisabledCapabilities: []string{"shell", " shell ", "mcp"},
		RefreshTTLMS:         -1,
		InfoTimeoutMS:        0,
	}
	cfg.normalize()

	if !reflect.DeepEqual(cfg.Capabilities, []string{"file"}) {
		t.Fatalf("capabilities = %v, want [file]", cfg.Capabilities)
	}
	if !reflect.DeepEqual(cfg.DisabledCapabilities, []string{"shell", "mcp"}) {
		t.Fatalf("disabled = %v, want [shell mcp]", cfg.DisabledCapabilities)
	}
	if cfg.RefreshTTLMS != defaultRefreshTTLMS {
		t.Fatalf("refresh ttl = %d, want %d", cfg.RefreshTTLMS, defaultRefreshTTLMS)
	}
	if cfg.InfoTimeoutMS != defaultInfoTimeoutMS {
		t.Fatalf("info timeout = %d, want %d", cfg.InfoTimeoutMS, defaultInfoTimeoutMS)
	}
}

func TestLoadConfigMissing(t *testing.T) {
	cfg, diagnostics, err := loadConfig(filepath.Join(t.TempDir(), "missing.json"))
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if len(cfg.Capabilities) != 0 || len(cfg.DisabledCapabilities) != 0 {
		t.Fatalf("capabilities = %v/%v, want empty", cfg.Capabilities, cfg.DisabledCapabilities)
	}
	if len(diagnostics) != 1 || diagnostics[0].Code != "config_missing" {
		t.Fatalf("diagnostics = %+v, want config_missing", diagnostics)
	}
}

func TestLoadConfigKeepsLegacyAllowlist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	legacy := `{
  "capabilities": ["file"],
  "refresh_ttl_ms": 1234,
  "info_timeout_ms": 1500
}`
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	cfg, diagnostics, err := loadConfig(path)
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if len(diagnostics) != 0 {
		t.Fatalf("diagnostics = %+v, want none", diagnostics)
	}
	if !reflect.DeepEqual(cfg.Capabilities, []string{"file"}) {
		t.Fatalf("capabilities = %v, want [file]", cfg.Capabilities)
	}
	if cfg.RefreshTTLMS != 1234 {
		t.Fatalf("refresh ttl = %d, want 1234", cfg.RefreshTTLMS)
	}
}

func TestLoadConfigReportsInvalidCapabilities(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	invalid := `{
  "capabilities": ["host"],
  "disabled_capabilities": ["Bad Cap"],
  "refresh_ttl_ms": 2000,
  "info_timeout_ms": 1500
}`
	if err := os.WriteFile(path, []byte(invalid), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	cfg, diagnostics, err := loadConfig(path)
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if len(cfg.Capabilities) != 0 || len(cfg.DisabledCapabilities) != 0 {
		t.Fatalf("invalid entries were kept: %v/%v", cfg.Capabilities, cfg.DisabledCapabilities)
	}
	if len(diagnostics) != 2 {
		t.Fatalf("diagnostics = %+v, want 2", diagnostics)
	}
}
