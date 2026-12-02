package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadConfigMigratesLegacyFlatModels(t *testing.T) {
	dir := t.TempDir()
	legacy := `{
		"models": [
			{
				"id": "deepseek-chat",
				"label": "DeepSeek Chat",
				"context_window": 65536,
				"base_url": "https://api.deepseek.com/v1",
				"api_key": "sk-legacy",
				"max_tokens": 0,
				"capabilities": {"vision": false}
			},
			{
				"id": "deepseek-reasoner",
				"base_url": "https://api.deepseek.com/v1",
				"api_key": "sk-legacy",
				"vision": true
			},
			{
				"id": "gpt-4o",
				"label": "GPT-4o",
				"context_window": 128000,
				"base_url": "https://api.openai.com/v1",
				"api_key": "sk-openai"
			}
		],
		"default_model": "deepseek-reasoner",
		"request_timeout_ms": 123456
	}`
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatalf("write legacy config: %v", err)
	}

	cfg, err := loadConfig(path)
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	// 同 base_url + key 的两条旧模型归并进同一个 provider。
	if len(cfg.Providers) != 2 {
		t.Fatalf("providers = %d, want 2", len(cfg.Providers))
	}
	if cfg.Providers[0].ID != "api.deepseek.com" || cfg.Providers[0].APIKey != "sk-legacy" {
		t.Fatalf("provider[0] = %+v", cfg.Providers[0])
	}
	if cfg.Providers[1].ID != "api.openai.com" || cfg.Providers[1].APIKey != "sk-openai" {
		t.Fatalf("provider[1] = %+v", cfg.Providers[1])
	}
	if len(cfg.Models) != 3 {
		t.Fatalf("models = %d, want 3", len(cfg.Models))
	}
	if cfg.Models[0].ProviderID != "api.deepseek.com" || cfg.Models[1].ProviderID != "api.deepseek.com" {
		t.Fatalf("deepseek models lost provider link: %+v %+v", cfg.Models[0], cfg.Models[1])
	}
	if cfg.Models[1].Capabilities.Vision != true {
		t.Fatalf("legacy flat vision flag lost: %+v", cfg.Models[1])
	}
	if cfg.Models[0].ContextWindow != 65536 || cfg.Models[0].Label != "DeepSeek Chat" {
		t.Fatalf("legacy fields lost: %+v", cfg.Models[0])
	}
	if cfg.DefaultModel != "deepseek-reasoner" || cfg.RequestTimeoutMS != 123456 {
		t.Fatalf("top-level settings lost: %+v", cfg)
	}
	// 迁移只在内存进行：读配置不写盘。
	data, _ := os.ReadFile(path)
	if strings.Contains(string(data), `"providers"`) {
		t.Fatal("loadConfig should not rewrite the file")
	}
}

func TestLoadConfigMigratesDuplicateHostsWithSuffix(t *testing.T) {
	dir := t.TempDir()
	legacy := `{
		"models": [
			{"id": "a", "base_url": "https://relay.test/v1", "api_key": "key-1"},
			{"id": "b", "base_url": "https://relay.test/v1", "api_key": "key-2"}
		],
		"default_model": "b"
	}`
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatalf("write legacy config: %v", err)
	}
	cfg, err := loadConfig(path)
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if len(cfg.Providers) != 2 {
		t.Fatalf("providers = %d, want 2 (different keys)", len(cfg.Providers))
	}
	if cfg.Providers[0].ID != "relay.test" || cfg.Providers[1].ID != "relay.test-2" {
		t.Fatalf("provider ids = %q %q", cfg.Providers[0].ID, cfg.Providers[1].ID)
	}
	if cfg.Models[1].ProviderID != "relay.test-2" {
		t.Fatalf("model b provider = %q", cfg.Models[1].ProviderID)
	}
}

func TestLoadConfigAcceptsProviderCentricFormat(t *testing.T) {
	dir := t.TempDir()
	modern := `{
		"providers": [{"id": "p1", "label": "Relay", "base_url": "https://relay.test/v1", "api_key": "k"}],
		"models": [{"id": "model-a", "provider_id": "p1", "context_window": 4096}],
		"default_model": "model-a"
	}`
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(modern), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	cfg, err := loadConfig(path)
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if cfg.Providers[0].Label != "Relay" || cfg.Models[0].ContextWindow != 4096 {
		t.Fatalf("modern format parsed wrong: %+v", cfg)
	}
}

func TestModelResolvesProvider(t *testing.T) {
	cfg := config{
		Providers: []ProviderConfig{
			{ID: "p1", BaseURL: "https://one.test/v1", APIKey: "key-1"},
			{ID: "p2", BaseURL: "https://two.test/v1"},
		},
		Models: []ModelConfig{
			{ID: "model-a", ProviderID: "p1"},
			{ID: "model-b", ProviderID: "p2"},
		},
		DefaultModel: "model-a",
	}
	model, provider, err := cfg.model("")
	if err != nil {
		t.Fatalf("model(): %v", err)
	}
	if model.ID != "model-a" || provider.ID != "p1" || provider.APIKey != "key-1" {
		t.Fatalf("resolved model=%+v provider=%+v", model, provider)
	}
	model, provider, err = cfg.model("model-b")
	if err != nil {
		t.Fatalf("model(b): %v", err)
	}
	if model.ID != "model-b" || provider.BaseURL != "https://two.test/v1" {
		t.Fatalf("resolved model=%+v provider=%+v", model, provider)
	}
	if _, _, err := cfg.model("missing"); err == nil {
		t.Fatal("expected unknown model error")
	}
}

func TestLoadConfigMigratesSingleEndpointFormat(t *testing.T) {
	dir := t.TempDir()
	oldest := `{
		"base_url": "https://api.stepfun.com/step_plan/v1",
		"api_key": "sk-single",
		"model": "step-5-preview"
	}`
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(oldest), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	cfg, err := loadConfig(path)
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if len(cfg.Providers) != 1 || cfg.Providers[0].ID != "api.stepfun.com" {
		t.Fatalf("providers = %+v", cfg.Providers)
	}
	if cfg.Providers[0].APIKey != "sk-single" {
		t.Fatal("api key lost in migration")
	}
	if len(cfg.Models) != 1 || cfg.Models[0].ID != "step-5-preview" ||
		cfg.Models[0].ProviderID != "api.stepfun.com" {
		t.Fatalf("models = %+v", cfg.Models)
	}
	if cfg.DefaultModel != "step-5-preview" {
		t.Fatalf("default_model = %q", cfg.DefaultModel)
	}
}

func TestDecodeConfigRejectsUnrecognizedShape(t *testing.T) {
	if _, err := decodeConfig([]byte(`{"foo": 1}`)); err == nil {
		t.Fatal("expected unrecognized shape error")
	}
}

func TestDecodeConfigRejectsMalformedJSON(t *testing.T) {
	if _, err := decodeConfig([]byte("not json")); err == nil {
		t.Fatal("expected unmarshal error")
	}
}

func TestSaveConfigRoundTripProviderCentric(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	cfg := config{
		Providers: []ProviderConfig{{ID: "p1", BaseURL: "https://one.test/v1", APIKey: "k"}},
		Models:    []ModelConfig{{ID: "model-a", ProviderID: "p1", ContextWindow: 8192}},
		DefaultModel: "model-a",
	}
	if err := saveConfig(path, cfg); err != nil {
		t.Fatalf("saveConfig: %v", err)
	}
	reloaded, err := loadConfig(path)
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	raw, _ := json.Marshal(reloaded)
	if strings.Contains(string(raw), "model-a") == false {
		t.Fatalf("round trip lost model: %s", raw)
	}
	if reloaded.Providers[0].APIKey != "k" || reloaded.Models[0].ProviderID != "p1" {
		t.Fatalf("round trip mismatch: %+v", reloaded)
	}
}
