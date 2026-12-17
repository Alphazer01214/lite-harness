package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

const llmConfigPath = "config.json"

// settings 值形状与 config.json 同构；api_key 明文往返（本地单用户工具，用户已确认）。
type providerSettings struct {
	ID      string `json:"id"`
	Label   string `json:"label,omitempty"`
	BaseURL string `json:"base_url"`
	APIKey  string `json:"api_key,omitempty"`
}

// stringList 在 settings 协议里始终序列化为数组，但兼容通用设置表单传入
// 逗号/空格分隔字符串，避免供应商返回的 thinking effort 选项被表单回退丢失。
type stringList []string

func (s *stringList) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || string(data) == "null" {
		*s = nil
		return nil
	}
	var values []string
	if data[0] == '[' {
		if err := json.Unmarshal(data, &values); err != nil {
			return err
		}
		*s = normalizeStringList(values)
		return nil
	}
	var text string
	if err := json.Unmarshal(data, &text); err != nil {
		return err
	}
	*s = normalizeStringList(strings.FieldsFunc(text, func(r rune) bool {
		return r == ',' || r == '\n' || r == '\r' || r == '\t' || r == ' '
	}))
	return nil
}

func (s stringList) MarshalJSON() ([]byte, error) {
	if s == nil {
		return []byte("[]"), nil
	}
	return json.Marshal([]string(s))
}

type modelSettings struct {
	ID              string     `json:"id"`
	ProviderID      string     `json:"provider_id"`
	Label           string     `json:"label,omitempty"`
	ContextWindow   int        `json:"context_window,omitempty"`
	MaxTokens       int        `json:"max_tokens,omitempty"`
	ThinkingEffort  string     `json:"thinking_effort,omitempty"`
	ThinkingEfforts stringList `json:"thinking_efforts,omitempty"`
	Vision          bool       `json:"vision"`
}

type llmSettingsValues struct {
	Providers             []providerSettings `json:"providers"`
	Models                []modelSettings    `json:"models"`
	DefaultModel          string             `json:"default_model"`
	RequestTimeoutMS      int                `json:"request_timeout_ms,omitempty"`
	StreamIdleTimeoutMS   int                `json:"stream_idle_timeout_ms,omitempty"`
	MaxConcurrentRequests int                `json:"max_concurrent_requests,omitempty"`
	MaxResponseBytes      int                `json:"max_response_bytes,omitempty"`
}

type llmSettingsSaveReq struct {
	Values llmSettingsValues `json:"values"`
}

type settingsSaveResp struct {
	Saved bool `json:"saved"`
}

type modelCatalogEntry struct {
	ID              string            `json:"id"`
	Label           string            `json:"label,omitempty"`
	ContextWindow   int               `json:"context_window,omitempty"`
	ThinkingEffort  string            `json:"thinking_effort,omitempty"`
	ThinkingEfforts []string          `json:"thinking_efforts,omitempty"`
	Capabilities    ModelCapabilities `json:"capabilities"`
}

type modelListResp struct {
	DefaultModel string              `json:"default_model,omitempty"`
	Models       []modelCatalogEntry `json:"models"`
}

func saveConfig(path string, cfg config) error {
	if err := cfg.validate(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	dir := filepath.Dir(path)
	temp, err := os.CreateTemp(dir, ".config-*.json")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)

	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(tempPath, path)
}

func (p *plugin) snapshotConfig() config {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cfg
}

func positiveOrDefault(value, fallback int) int {
	if value <= 0 {
		return fallback
	}
	return value
}

func normalizeStringList(values []string) []string {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func settingsValuesFromConfig(cfg config) llmSettingsValues {
	providers := make([]providerSettings, 0, len(cfg.Providers))
	for _, provider := range cfg.Providers {
		providers = append(providers, providerSettings{
			ID:      provider.ID,
			Label:   provider.Label,
			BaseURL: provider.BaseURL,
			APIKey:  provider.APIKey,
		})
	}
	models := make([]modelSettings, 0, len(cfg.Models))
	for _, model := range cfg.Models {
		models = append(models, modelSettings{
			ID:              model.ID,
			ProviderID:      model.ProviderID,
			Label:           model.Label,
			ContextWindow:   model.ContextWindow,
			MaxTokens:       model.MaxTokens,
			ThinkingEffort:  strings.TrimSpace(model.ThinkingEffort),
			ThinkingEfforts: stringList(normalizeStringList(model.ThinkingEfforts)),
			Vision:          model.Capabilities.Vision,
		})
	}
	return llmSettingsValues{
		Providers:             providers,
		Models:                models,
		DefaultModel:          cfg.DefaultModel,
		RequestTimeoutMS:      positiveOrDefault(cfg.RequestTimeoutMS, defaultRequestTimeoutMS),
		StreamIdleTimeoutMS:   positiveOrDefault(cfg.StreamIdleTimeoutMS, defaultStreamIdleTimeout),
		MaxConcurrentRequests: positiveOrDefault(cfg.MaxConcurrentRequests, defaultConcurrentRequests),
		MaxResponseBytes:      positiveOrDefault(cfg.MaxResponseBytes, defaultMaxResponseBytes),
	}
}

func configFromSettingsValues(values llmSettingsValues) config {
	providers := make([]ProviderConfig, 0, len(values.Providers))
	for _, item := range values.Providers {
		providers = append(providers, ProviderConfig{
			ID:      strings.TrimSpace(item.ID),
			Label:   strings.TrimSpace(item.Label),
			BaseURL: strings.TrimSpace(item.BaseURL),
			APIKey:  strings.TrimSpace(item.APIKey),
		})
	}
	models := make([]ModelConfig, 0, len(values.Models))
	for _, item := range values.Models {
		models = append(models, ModelConfig{
			ID:              strings.TrimSpace(item.ID),
			ProviderID:      strings.TrimSpace(item.ProviderID),
			Label:           strings.TrimSpace(item.Label),
			ContextWindow:   item.ContextWindow,
			MaxTokens:       item.MaxTokens,
			ThinkingEffort:  strings.TrimSpace(item.ThinkingEffort),
			ThinkingEfforts: normalizeStringList(item.ThinkingEfforts),
			Capabilities:    ModelCapabilities{Vision: item.Vision},
		})
	}
	return config{
		Providers:             providers,
		Models:                models,
		DefaultModel:          strings.TrimSpace(values.DefaultModel),
		RequestTimeoutMS:      values.RequestTimeoutMS,
		StreamIdleTimeoutMS:   values.StreamIdleTimeoutMS,
		MaxResponseBytes:      values.MaxResponseBytes,
		MaxConcurrentRequests: values.MaxConcurrentRequests,
	}
}

func (p *plugin) handleSettingsGet(_ context.Context, _ *pluginsdk.Request) (json.RawMessage, error) {
	cfg := p.snapshotConfig()
	return json.Marshal(map[string]any{"values": settingsValuesFromConfig(cfg)})
}

func (p *plugin) handleSettingsSave(_ context.Context, req *pluginsdk.Request) (json.RawMessage, error) {
	var input llmSettingsSaveReq
	if err := pluginsdk.Decode(req, &input); err != nil {
		return nil, pluginsdk.ErrCode(pluginsdk.CodeBadPayload, err.Error())
	}
	cfg := configFromSettingsValues(input.Values)
	if err := cfg.validate(); err != nil {
		return nil, pluginsdk.ErrCode(pluginsdk.CodeBadArguments, err.Error())
	}
	if err := saveConfig(llmConfigPath, cfg); err != nil {
		return nil, pluginsdk.ErrCode(pluginsdk.CodeHandlerError, err.Error())
	}

	p.mu.Lock()
	p.cfg = cfg
	p.mu.Unlock()
	return json.Marshal(settingsSaveResp{Saved: true})
}

func (p *plugin) handleModelsList(_ context.Context, _ *pluginsdk.Request) (json.RawMessage, error) {
	cfg := p.snapshotConfig()
	models := make([]modelCatalogEntry, 0, len(cfg.Models))
	for _, model := range cfg.Models {
		models = append(models, modelCatalogEntry{
			ID:              model.ID,
			Label:           model.Label,
			ContextWindow:   model.ContextWindow,
			ThinkingEffort:  model.ThinkingEffort,
			ThinkingEfforts: normalizeStringList(model.ThinkingEfforts),
			Capabilities:    model.Capabilities,
		})
	}
	return json.Marshal(modelListResp{DefaultModel: cfg.DefaultModel, Models: models})
}
