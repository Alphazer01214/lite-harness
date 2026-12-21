package main

import (
	"encoding/json"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

// legacyModel 是 provider-centric 之前的扁平模型条目。
type legacyModel struct {
	ID              string             `json:"id"`
	Label           string             `json:"label"`
	ContextWindow   int                `json:"context_window"`
	BaseURL         string             `json:"base_url"`
	APIKey          string             `json:"api_key"`
	MaxTokens       int                `json:"max_tokens"`
	ThinkingEffort  string             `json:"thinking_effort"`
	ThinkingEfforts []string           `json:"thinking_efforts"`
	Vision          bool               `json:"vision"`
	Capabilities    *ModelCapabilities `json:"capabilities"`
}

const codeLLMConfigInvalid = "llm_config_invalid"

const (
	defaultRequestTimeoutMS   = 25 * 60 * 1000
	defaultStreamIdleTimeout  = 2 * 60 * 1000
	defaultConcurrentRequests = 16
	defaultMaxResponseBytes   = 4 * 1024 * 1024
)

// ProviderConfig 是一个 OpenAI-compatible 端点：base_url 与 api_key 归它管，
// 旗下模型通过 provider_id 引用，避免同一供应商的多个模型重复存 key。
type ProviderConfig struct {
	ID      string `json:"id"`
	Label   string `json:"label,omitempty"`
	BaseURL string `json:"base_url"`
	APIKey  string `json:"api_key,omitempty"`
}

type ModelConfig struct {
	ID              string            `json:"id"`
	ProviderID      string            `json:"provider_id"`
	Label           string            `json:"label,omitempty"`
	ContextWindow   int               `json:"context_window,omitempty"`
	MaxTokens       int               `json:"max_tokens,omitempty"`
	ThinkingEffort  string            `json:"thinking_effort,omitempty"`
	ThinkingEfforts []string          `json:"thinking_efforts,omitempty"`
	Capabilities    ModelCapabilities `json:"capabilities"`
}

type ModelCapabilities struct {
	Vision bool `json:"vision"`
}

type config struct {
	Providers             []ProviderConfig `json:"providers"`
	Models                []ModelConfig    `json:"models"`
	DefaultModel          string           `json:"default_model"`
	RequestTimeoutMS      int              `json:"request_timeout_ms,omitempty"`
	StreamIdleTimeoutMS   int              `json:"stream_idle_timeout_ms,omitempty"`
	MaxConcurrentRequests int              `json:"max_concurrent_requests,omitempty"`
	MaxResponseBytes      int              `json:"max_response_bytes,omitempty"`
}

func (c config) requestTimeout() time.Duration {
	ms := c.RequestTimeoutMS
	if ms <= 0 {
		ms = defaultRequestTimeoutMS
	}
	return time.Duration(ms) * time.Millisecond
}

func (c config) streamIdleTimeout() time.Duration {
	ms := c.StreamIdleTimeoutMS
	if ms <= 0 {
		ms = defaultStreamIdleTimeout
	}
	return time.Duration(ms) * time.Millisecond
}

func (c config) maxResponseBytes() int64 {
	value := c.MaxResponseBytes
	if value <= 0 {
		value = defaultMaxResponseBytes
	}
	return int64(value)
}

func (c config) provider(id string) (ProviderConfig, bool) {
	for _, provider := range c.Providers {
		if provider.ID == id {
			return provider, true
		}
	}
	return ProviderConfig{}, false
}

func (c config) validate() error {
	if len(c.Models) == 0 {
		return pluginsdk.ErrCode(codeLLMConfigInvalid, "models must be non-empty")
	}
	providerIDs := make(map[string]bool, len(c.Providers))
	for _, provider := range c.Providers {
		id := strings.TrimSpace(provider.ID)
		if id == "" {
			return pluginsdk.ErrCode(codeLLMConfigInvalid, "provider id is required")
		}
		if providerIDs[id] {
			return pluginsdk.ErrCode(codeLLMConfigInvalid, "duplicate provider id: "+id)
		}
		providerIDs[id] = true
		if strings.TrimSpace(provider.BaseURL) == "" {
			return pluginsdk.ErrCode(codeLLMConfigInvalid, "provider "+id+" has no base_url")
		}
	}
	seen := make(map[string]bool, len(c.Models))
	for _, model := range c.Models {
		id := strings.TrimSpace(model.ID)
		if id == "" {
			return pluginsdk.ErrCode(codeLLMConfigInvalid, "model id is required")
		}
		if seen[id] {
			return pluginsdk.ErrCode(codeLLMConfigInvalid, "duplicate model id: "+id)
		}
		seen[id] = true
		if !providerIDs[model.ProviderID] {
			return pluginsdk.ErrCode(codeLLMConfigInvalid,
				"model "+id+" references unknown provider: "+model.ProviderID)
		}
		if model.ContextWindow < 0 {
			return pluginsdk.ErrCode(codeLLMConfigInvalid, "model "+id+" has negative context_window")
		}
		if model.MaxTokens < 0 {
			return pluginsdk.ErrCode(codeLLMConfigInvalid, "model "+id+" has negative max_tokens")
		}
	}
	if c.RequestTimeoutMS < 0 {
		return pluginsdk.ErrCode(codeLLMConfigInvalid, "request_timeout_ms must be non-negative")
	}
	if c.StreamIdleTimeoutMS < 0 {
		return pluginsdk.ErrCode(codeLLMConfigInvalid, "stream_idle_timeout_ms must be non-negative")
	}
	if c.MaxConcurrentRequests < 0 {
		return pluginsdk.ErrCode(codeLLMConfigInvalid, "max_concurrent_requests must be non-negative")
	}
	if c.MaxResponseBytes < 0 {
		return pluginsdk.ErrCode(codeLLMConfigInvalid, "max_response_bytes must be non-negative")
	}
	if strings.TrimSpace(c.DefaultModel) == "" {
		return pluginsdk.ErrCode(codeLLMConfigInvalid, "default_model is required")
	}
	if !seen[c.DefaultModel] {
		return pluginsdk.ErrCode(codeLLMConfigInvalid, "unknown default_model: "+c.DefaultModel)
	}
	return nil
}

// loadConfig 读取 config.json。旧的扁平格式（顶层 models[] 且无 providers[]）
// 在内存中自动迁移为 provider-centric；落盘留给下一次 saveConfig，避免读时写。
func loadConfig(path string) (config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return config{}, err
	}
	cfg, err := decodeConfig(data)
	if err != nil {
		return config{}, err
	}
	if err := cfg.validate(); err != nil {
		return config{}, err
	}
	return cfg, nil
}

func decodeConfig(data []byte) (config, error) {
	var probe struct {
		Providers []json.RawMessage `json:"providers"`
	}
	if err := json.Unmarshal(data, &probe); err == nil && len(probe.Providers) > 0 {
		var cfg config
		if err := json.Unmarshal(data, &cfg); err != nil {
			return config{}, err
		}
		return cfg, nil
	}
	var legacy struct {
		Models              []legacyModel `json:"models"`
		DefaultModel        string        `json:"default_model"`
		RequestTimeoutMS    int           `json:"request_timeout_ms"`
		StreamIdleTimeoutMS int           `json:"stream_idle_timeout_ms"`
		MaxResponseBytes    int           `json:"max_response_bytes"`
	}
	if err := json.Unmarshal(data, &legacy); err == nil && len(legacy.Models) > 0 {
		return migrateLegacyConfig(legacy.Models, legacy.DefaultModel,
			legacy.RequestTimeoutMS, legacy.StreamIdleTimeoutMS, legacy.MaxResponseBytes), nil
	}
	// 最早的格式：顶层 base_url + api_key + model 的单端点配置。
	var single struct {
		BaseURL string `json:"base_url"`
		APIKey  string `json:"api_key"`
		Model   string `json:"model"`
	}
	if err := json.Unmarshal(data, &single); err == nil && strings.TrimSpace(single.BaseURL) != "" {
		return migrateSingleConfig(single.BaseURL, single.APIKey, single.Model), nil
	}
	return config{}, pluginsdk.ErrCode(codeLLMConfigInvalid, "unrecognized config.json shape")
}

// 同一 base_url + api_key 的旧模型归并为一个 provider；id 取 URL host，冲突时追加序号。
func migrateLegacyConfig(legacyModels []legacyModel, defaultModel string,
	requestTimeoutMS, streamIdleTimeoutMS, maxResponseBytes int) config {
	providers := make([]ProviderConfig, 0, len(legacyModels))
	byKey := make(map[string]string, len(legacyModels))
	models := make([]ModelConfig, 0, len(legacyModels))
	for _, item := range legacyModels {
		baseURL := strings.TrimSpace(item.BaseURL)
		key := baseURL + "\x00" + item.APIKey
		providerID, ok := byKey[key]
		if !ok {
			providerID = uniqueProviderID(providerIDFromURL(baseURL), providers)
			byKey[key] = providerID
			providers = append(providers, ProviderConfig{
				ID:      providerID,
				Label:   providerLabelFromURL(baseURL),
				BaseURL: baseURL,
				APIKey:  item.APIKey,
			})
		}
		capabilities := ModelCapabilities{Vision: item.Vision}
		if item.Capabilities != nil {
			capabilities = *item.Capabilities
		}
		models = append(models, ModelConfig{
			ID:              strings.TrimSpace(item.ID),
			ProviderID:      providerID,
			Label:           item.Label,
			ContextWindow:   item.ContextWindow,
			MaxTokens:       item.MaxTokens,
			ThinkingEffort:  strings.TrimSpace(item.ThinkingEffort),
			ThinkingEfforts: normalizeStringList(item.ThinkingEfforts),
			Capabilities:    capabilities,
		})
	}
	return config{
		Providers:           providers,
		Models:              models,
		DefaultModel:        defaultModel,
		RequestTimeoutMS:    requestTimeoutMS,
		StreamIdleTimeoutMS: streamIdleTimeoutMS,
		MaxResponseBytes:    maxResponseBytes,
	}
}

// migrateSingleConfig 迁移最早的单端点格式：一个 provider + 一个模型。
func migrateSingleConfig(baseURL, apiKey, model string) config {
	baseURL = strings.TrimSpace(baseURL)
	providerID := providerIDFromURL(baseURL)
	modelID := strings.TrimSpace(model)
	return config{
		Providers: []ProviderConfig{{
			ID:      providerID,
			Label:   providerLabelFromURL(baseURL),
			BaseURL: baseURL,
			APIKey:  apiKey,
		}},
		Models: []ModelConfig{{
			ID:         modelID,
			ProviderID: providerID,
		}},
		DefaultModel: modelID,
	}
}

func providerIDFromURL(baseURL string) string {
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Host == "" {
		return "provider"
	}
	return strings.ToLower(parsed.Host)
}

func providerLabelFromURL(baseURL string) string {
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Host == "" {
		return "provider"
	}
	return parsed.Host
}

func uniqueProviderID(base string, providers []ProviderConfig) string {
	taken := make(map[string]bool, len(providers))
	for _, provider := range providers {
		taken[provider.ID] = true
	}
	if !taken[base] {
		return base
	}
	for index := 2; ; index++ {
		candidate := base + "-" + strconv.Itoa(index)
		if !taken[candidate] {
			return candidate
		}
	}
}

// model 解析模型并连带其 provider；provider 持有 base_url 与 api_key。
func (c config) model(id string) (ModelConfig, ProviderConfig, error) {
	if id == "" {
		id = c.DefaultModel
	}
	if id == "" && len(c.Models) > 0 {
		id = c.Models[0].ID
	}
	for _, m := range c.Models {
		if m.ID != id {
			continue
		}
		provider, ok := c.provider(m.ProviderID)
		if !ok {
			return ModelConfig{}, ProviderConfig{}, pluginsdk.ErrCode(codeLLMConfigInvalid,
				"model "+id+" references unknown provider: "+m.ProviderID)
		}
		if strings.TrimSpace(provider.BaseURL) == "" {
			return ModelConfig{}, ProviderConfig{}, pluginsdk.ErrCode(codeLLMConfigInvalid,
				"provider "+provider.ID+" has no base_url")
		}
		return m, provider, nil
	}
	if len(c.Models) == 0 {
		return ModelConfig{}, ProviderConfig{}, pluginsdk.ErrCode(codeLLMConfigInvalid,
			"no models configured; edit config.json")
	}
	return ModelConfig{}, ProviderConfig{}, pluginsdk.ErrCode(pluginsdk.CodeBadArguments, "unknown model: "+id)
}
