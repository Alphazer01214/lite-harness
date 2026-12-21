package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

func newTestPlugin(t *testing.T, cfg config) *plugin {
	t.Helper()
	p := &plugin{cfg: cfg, client: &http.Client{}}
	p.sdk = pluginsdk.NewPlugin("llm-openai")
	p.registerHandlers()
	return p
}

func TestTimeoutSettingsRoundTrip(t *testing.T) {
	t.Chdir(t.TempDir())
	cfg := config{
		Providers:    []ProviderConfig{{ID: "p", BaseURL: "https://example.test/v1"}},
		Models:       []ModelConfig{{ID: "m", ProviderID: "p"}},
		DefaultModel: "m",
	}
	p := newTestPlugin(t, cfg)
	values := settingsValuesFromConfig(cfg)
	if values.RequestTimeoutMS != defaultRequestTimeoutMS || values.StreamIdleTimeoutMS != defaultStreamIdleTimeout {
		t.Fatal("settings defaults differ from runtime defaults")
	}
	values.RequestTimeoutMS, values.StreamIdleTimeoutMS = 900000, 75000
	payload, err := json.Marshal(map[string]any{"values": values})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.handleSettingsSave(t.Context(), &pluginsdk.Request{Payload: payload}); err != nil {
		t.Fatal(err)
	}
	reloaded, err := loadConfig(llmConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, got := range []config{p.snapshotConfig(), reloaded} {
		if got.requestTimeout() != 15*time.Minute || got.streamIdleTimeout() != 75*time.Second {
			t.Fatal("explicit request and idle timeouts must survive save and reload")
		}
	}
}

func TestSettingsRoundTripPlaintextKey(t *testing.T) {
	oldDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	defer os.Chdir(oldDir)

	p := newTestPlugin(t, config{
		Providers: []ProviderConfig{{
			ID:      "example.test",
			BaseURL: "https://example.test/v1",
			APIKey:  "plain-key",
		}},
		Models: []ModelConfig{{
			ID:              "model-a",
			ProviderID:      "example.test",
			Label:           "Model A",
			ThinkingEffort:  "high",
			ThinkingEfforts: []string{"low", "medium", "high"},
			Capabilities:    ModelCapabilities{Vision: true},
		}},
		DefaultModel: "model-a",
	})

	raw, err := p.handleSettingsGet(context.Background(), &pluginsdk.Request{})
	if err != nil {
		t.Fatalf("settings.get: %v", err)
	}
	// 明文协议：settings.get 直接返回 api_key，供面板显示与导出。
	if !strings.Contains(string(raw), `"plain-key"`) {
		t.Fatalf("settings.get missing plaintext api_key: %s", raw)
	}

	payload := `{"values":{
		"providers":[{"id":"example.test","base_url":"https://example.test/v1","api_key":"plain-key"}],
		"models":[{"id":"model-a","provider_id":"example.test","label":"Model A","thinking_effort":"high","thinking_efforts":["low","medium","high"],"vision":true}],
		"default_model":"model-a"}}`
	raw, err = p.handleSettingsSave(context.Background(), &pluginsdk.Request{Payload: json.RawMessage(payload)})
	if err != nil {
		t.Fatalf("settings.save: %v", err)
	}
	var saved settingsSaveResp
	if err := json.Unmarshal(raw, &saved); err != nil || !saved.Saved {
		t.Fatalf("save response = %s err = %v", raw, err)
	}
	if p.cfg.Providers[0].APIKey != "plain-key" {
		t.Fatalf("api key = %q, want plaintext preserved", p.cfg.Providers[0].APIKey)
	}
	if !p.cfg.Models[0].Capabilities.Vision {
		t.Fatal("vision capability was not saved")
	}
	if p.cfg.Models[0].ThinkingEffort != "high" ||
		strings.Join(p.cfg.Models[0].ThinkingEfforts, ",") != "low,medium,high" {
		t.Fatalf("thinking settings were not saved: %+v", p.cfg.Models[0])
	}

	reloaded, err := loadConfig(llmConfigPath)
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if reloaded.Providers[0].APIKey != "plain-key" {
		t.Fatalf("persisted api key = %q, want plaintext", reloaded.Providers[0].APIKey)
	}

	// models.list 是 session 模型目录的数据源：形状不变，且永远不含 key。
	raw, err = p.handleModelsList(context.Background(), &pluginsdk.Request{})
	if err != nil {
		t.Fatalf("models.list: %v", err)
	}
	if strings.Contains(string(raw), "plain-key") || strings.Contains(string(raw), "api_key") ||
		strings.Contains(string(raw), "base_url") {
		t.Fatalf("models.list leaked provider fields: %s", raw)
	}
	if !strings.Contains(string(raw), `"vision":true`) ||
		!strings.Contains(string(raw), `"thinking_effort":"high"`) ||
		!strings.Contains(string(raw), `"thinking_efforts":["low","medium","high"]`) {
		t.Fatalf("models.list missing model parameters: %s", raw)
	}
}

func TestSettingsAcceptsCommaSeparatedThinkingEfforts(t *testing.T) {
	payload := `{"values":{
		"providers":[{"id":"p1","base_url":"https://example.test/v1"}],
		"models":[{"id":"model-a","provider_id":"p1","thinking_effort":"low","thinking_efforts":"low, medium, high"}],
		"default_model":"model-a"}}`
	var input llmSettingsSaveReq
	if err := json.Unmarshal([]byte(payload), &input); err != nil {
		t.Fatalf("decode settings: %v", err)
	}
	cfg := configFromSettingsValues(input.Values)
	if got := strings.Join(cfg.Models[0].ThinkingEfforts, ","); got != "low,medium,high" {
		t.Fatalf("thinking_efforts = %q, want low,medium,high", got)
	}
}

func TestSettingsSaveRejectsUnknownProvider(t *testing.T) {
	p := newTestPlugin(t, config{
		Providers:    []ProviderConfig{{ID: "p1", BaseURL: "https://example.test/v1"}},
		Models:       []ModelConfig{{ID: "model-a", ProviderID: "p1"}},
		DefaultModel: "model-a",
	})
	payload := `{"values":{
		"providers":[{"id":"p1","base_url":"https://example.test/v1"}],
		"models":[{"id":"model-a","provider_id":"missing"}],
		"default_model":"model-a"}}`
	_, err := p.handleSettingsSave(context.Background(), &pluginsdk.Request{Payload: json.RawMessage(payload)})
	if err == nil {
		t.Fatal("expected unknown provider error")
	}
	if !strings.Contains(err.Error(), "unknown provider") {
		t.Fatalf("error = %v, want unknown provider", err)
	}
}

func TestBuildChatRequestUsesSelectedModelAtTopLevel(t *testing.T) {
	request := buildChatRequest("selected-model", []pluginsdk.ChatMessage{{
		Role: pluginsdk.RoleUser,
		Text: "hello",
	}}, nil, 0)
	if request.Model != "selected-model" {
		t.Fatalf("model = %q, want selected-model", request.Model)
	}
	raw, err := json.Marshal(request)
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	if strings.Contains(string(raw), "model=selected-model") {
		t.Fatalf("model leaked into messages: %s", raw)
	}
}

func TestConfigRejectsDuplicateModelIDs(t *testing.T) {
	cfg := config{
		Providers: []ProviderConfig{{ID: "p1", BaseURL: "https://example.test/v1"}},
		Models: []ModelConfig{
			{ID: "model-a", ProviderID: "p1"},
			{ID: "model-a", ProviderID: "p1"},
		},
		DefaultModel: "model-a",
	}
	if err := cfg.validate(); err == nil {
		t.Fatal("expected duplicate model id error")
	}
}

func TestConfigRejectsDuplicateProviderIDs(t *testing.T) {
	cfg := config{
		Providers: []ProviderConfig{
			{ID: "p1", BaseURL: "https://example.test/v1"},
			{ID: "p1", BaseURL: "https://other.test/v1"},
		},
		Models:       []ModelConfig{{ID: "model-a", ProviderID: "p1"}},
		DefaultModel: "model-a",
	}
	if err := cfg.validate(); err == nil {
		t.Fatal("expected duplicate provider id error")
	}
}

func TestConfigRejectsUnknownModelProvider(t *testing.T) {
	cfg := config{
		Providers:    []ProviderConfig{{ID: "p1", BaseURL: "https://example.test/v1"}},
		Models:       []ModelConfig{{ID: "model-a", ProviderID: "ghost"}},
		DefaultModel: "model-a",
	}
	if err := cfg.validate(); err == nil {
		t.Fatal("expected unknown provider error")
	}
}

func TestConfigRequiresDefaultModel(t *testing.T) {
	cfg := config{
		Providers: []ProviderConfig{{ID: "p1", BaseURL: "https://example.test/v1"}},
		Models:    []ModelConfig{{ID: "model-a", ProviderID: "p1"}},
	}
	if err := cfg.validate(); err == nil {
		t.Fatal("expected missing default_model error")
	}
}
