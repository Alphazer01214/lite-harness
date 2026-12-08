package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

// 连通检查只探测端点可达性与鉴权，不发真实模型请求、不校验余额。
type probeReq struct {
	ProviderID string `json:"provider_id,omitempty"`
	BaseURL    string `json:"base_url,omitempty"`
	APIKey     string `json:"api_key,omitempty"`
}

type probeResp struct {
	OK        bool   `json:"ok"`
	LatencyMS int64  `json:"latency_ms,omitempty"`
	Status    int    `json:"status,omitempty"`
	Kind      string `json:"kind"`
	Message   string `json:"message,omitempty"`
}

type remoteModel struct {
	ID                  string   `json:"id"`
	Label               string   `json:"label,omitempty"`
	OwnedBy             string   `json:"owned_by,omitempty"`
	ContextWindow       int      `json:"context_window,omitempty"`
	MaxTokens           int      `json:"max_tokens,omitempty"`
	ThinkingEffort      string   `json:"thinking_effort,omitempty"`
	ThinkingEfforts     []string `json:"thinking_efforts,omitempty"`
	Vision              *bool    `json:"vision,omitempty"`
	SupportedParameters []string `json:"supported_parameters,omitempty"`
}

// rawRemoteModel 兼容常见 OpenAI-compatible 与 OpenRouter 模型元数据字段。
// 供应商没有提供某项时保持 0/空，调用方仍可手工调整。
type rawRemoteModel struct {
	ID                        string     `json:"id"`
	Label                     string     `json:"label"`
	Name                      string     `json:"name"`
	OwnedBy                   string     `json:"owned_by"`
	ContextWindow             int        `json:"context_window"`
	ContextLength             int        `json:"context_length"`
	MaxContextLength          int        `json:"max_context_length"`
	MaxTokens                 int        `json:"max_tokens"`
	MaxOutputTokens           int        `json:"max_output_tokens"`
	MaxCompletionTokens       int        `json:"max_completion_tokens"`
	ThinkingEffort            string     `json:"thinking_effort"`
	ReasoningEffort           string     `json:"reasoning_effort"`
	DefaultThinkingEffort     string     `json:"default_thinking_effort"`
	DefaultReasoningEffort    string     `json:"default_reasoning_effort"`
	ThinkingEfforts           stringList `json:"thinking_efforts"`
	ReasoningEfforts          stringList `json:"reasoning_efforts"`
	SupportedThinkingEfforts  stringList `json:"supported_thinking_efforts"`
	SupportedReasoningEfforts stringList `json:"supported_reasoning_efforts"`
	SupportedParameters       stringList `json:"supported_parameters"`
	Vision                    *bool      `json:"vision"`
	SupportsVision            *bool      `json:"supports_vision"`
	SupportsImages            *bool      `json:"supports_images"`
	Capabilities              *struct {
		Vision      *bool `json:"vision"`
		ImageInput  *bool `json:"image_input"`
		ImageUpload *bool `json:"image_upload"`
	} `json:"capabilities"`
	Architecture *struct {
		InputModalities stringList `json:"input_modalities"`
	} `json:"architecture"`
	TopProvider *struct {
		ContextLength       int `json:"context_length"`
		MaxCompletionTokens int `json:"max_completion_tokens"`
	} `json:"top_provider"`
	Reasoning *remoteReasoningMetadata `json:"reasoning"`
	Thinking  *remoteReasoningMetadata `json:"thinking"`
}

type remoteReasoningMetadata struct {
	DefaultEffort    string     `json:"default_effort"`
	Default          string     `json:"default"`
	SupportedEfforts stringList `json:"supported_efforts"`
	Efforts          stringList `json:"efforts"`
	EffortOptions    stringList `json:"effort_options"`
}

type fetchModelsReq struct {
	BaseURL string `json:"base_url,omitempty"`
	APIKey  string `json:"api_key,omitempty"`
}

type fetchModelsResp struct {
	OK      bool          `json:"ok"`
	Kind    string        `json:"kind"`
	Message string        `json:"message,omitempty"`
	Models  []remoteModel `json:"models,omitempty"`
}

const (
	probeKindOK      = "ok"
	probeKindAuth    = "auth"
	probeKindHTTP    = "http"
	probeKindNetwork = "network"
	probeKindParse   = "parse"
)

func (p *plugin) handleProbe(ctx context.Context, req *pluginsdk.Request) (json.RawMessage, error) {
	var input probeReq
	if err := pluginsdk.Decode(req, &input); err != nil {
		return nil, pluginsdk.ErrCode(pluginsdk.CodeBadPayload, err.Error())
	}
	baseURL, apiKey := strings.TrimSpace(input.BaseURL), input.APIKey
	if input.ProviderID != "" {
		cfg := p.snapshotConfig()
		provider, ok := cfg.provider(input.ProviderID)
		if !ok {
			return nil, pluginsdk.ErrCode(pluginsdk.CodeBadArguments, "unknown provider: "+input.ProviderID)
		}
		baseURL, apiKey = provider.BaseURL, provider.APIKey
	}
	if baseURL == "" {
		return nil, pluginsdk.ErrCode(pluginsdk.CodeBadArguments, "base_url is required")
	}
	result := probeEndpoint(ctx, p.client, baseURL, apiKey)
	return json.Marshal(result)
}

func (p *plugin) handleModelsFetch(ctx context.Context, req *pluginsdk.Request) (json.RawMessage, error) {
	var input fetchModelsReq
	if err := pluginsdk.Decode(req, &input); err != nil {
		return nil, pluginsdk.ErrCode(pluginsdk.CodeBadPayload, err.Error())
	}
	baseURL := strings.TrimSpace(input.BaseURL)
	if baseURL == "" {
		return nil, pluginsdk.ErrCode(pluginsdk.CodeBadArguments, "base_url is required")
	}
	models, failure := listRemoteModels(ctx, p.client, baseURL, input.APIKey)
	if failure.Kind != probeKindOK {
		return json.Marshal(fetchModelsResp{OK: false, Kind: failure.Kind, Message: failure.Message})
	}
	return json.Marshal(fetchModelsResp{OK: true, Kind: probeKindOK, Models: models})
}

// probeEndpoint 探测 {base_url}/models：200 且可解析视为连通，
// 401/403 单列为鉴权失败，其余 HTTP 状态、网络错误、解析失败各自归类。
func probeEndpoint(ctx context.Context, client *http.Client, baseURL, apiKey string) probeResp {
	models, failure := listRemoteModels(ctx, client, baseURL, apiKey)
	if failure.Kind == probeKindOK {
		return probeResp{OK: true, LatencyMS: failure.LatencyMS, Status: failure.Status, Kind: probeKindOK,
			Message: fmt.Sprintf("端点可达，发现 %d 个模型", len(models))}
	}
	return *failure
}

// listRemoteModels 请求 {base_url}/models 并解析；失败时返回带分类的 probeResp。
// latency 和 status 挂在失败结果上（成功路径由调用方从返回值取模型列表）。
func listRemoteModels(ctx context.Context, client *http.Client, baseURL, apiKey string) ([]remoteModel, *probeResp) {
	url := strings.TrimRight(baseURL, "/") + "/models"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, &probeResp{Kind: probeKindNetwork, Message: "无效的 Base URL: " + err.Error()}
	}
	httpReq.Header.Set("Accept", "application/json")
	if apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+apiKey)
	}

	start := time.Now()
	resp, err := client.Do(httpReq)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		message := err.Error()
		if ctxErr := ctx.Err(); ctxErr != nil {
			message = ctxErr.Error()
		}
		return nil, &probeResp{LatencyMS: latency, Kind: probeKindNetwork, Message: "无法连接端点: " + message}
	}
	defer resp.Body.Close()

	switch {
	case resp.StatusCode == http.StatusOK:
		var payload struct {
			Data []rawRemoteModel `json:"data"`
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		if err := json.Unmarshal(body, &payload); err != nil {
			return nil, &probeResp{LatencyMS: latency, Status: resp.StatusCode, Kind: probeKindParse,
				Message: "端点返回 200 但响应不是合法 JSON"}
		}
		models := make([]remoteModel, 0, len(payload.Data))
		for _, item := range payload.Data {
			if strings.TrimSpace(item.ID) == "" {
				continue
			}
			models = append(models, normalizeRemoteModel(item))
		}
		return models, &probeResp{OK: true, LatencyMS: latency, Status: resp.StatusCode, Kind: probeKindOK}
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, &probeResp{LatencyMS: latency, Status: resp.StatusCode, Kind: probeKindAuth,
			Message: fmt.Sprintf("端点拒绝鉴权（HTTP %d），请检查 API Key", resp.StatusCode)}
	default:
		return nil, &probeResp{LatencyMS: latency, Status: resp.StatusCode, Kind: probeKindHTTP,
			Message: fmt.Sprintf("端点返回 HTTP %d", resp.StatusCode)}
	}
}

func normalizeRemoteModel(raw rawRemoteModel) remoteModel {
	id := strings.TrimSpace(raw.ID)
	label := strings.TrimSpace(raw.Label)
	if label == "" {
		label = strings.TrimSpace(raw.Name)
	}

	thinkingEfforts := normalizeStringList(append(
		append([]string{}, raw.ReasoningEfforts...),
		append(raw.ThinkingEfforts, append(raw.SupportedReasoningEfforts, raw.SupportedThinkingEfforts...)...)...,
	))
	if raw.Reasoning != nil {
		thinkingEfforts = normalizeStringList(append(
			thinkingEfforts,
			append(raw.Reasoning.SupportedEfforts,
				append(raw.Reasoning.Efforts, raw.Reasoning.EffortOptions...)...)...,
		))
	}
	if raw.Thinking != nil {
		thinkingEfforts = normalizeStringList(append(
			thinkingEfforts,
			append(raw.Thinking.SupportedEfforts,
				append(raw.Thinking.Efforts, raw.Thinking.EffortOptions...)...)...,
		))
	}

	thinkingEffort := strings.TrimSpace(raw.ThinkingEffort)
	if thinkingEffort == "" {
		thinkingEffort = strings.TrimSpace(raw.ReasoningEffort)
	}
	if thinkingEffort == "" {
		thinkingEffort = strings.TrimSpace(raw.DefaultThinkingEffort)
	}
	if thinkingEffort == "" {
		thinkingEffort = strings.TrimSpace(raw.DefaultReasoningEffort)
	}
	if raw.Reasoning != nil && thinkingEffort == "" {
		thinkingEffort = strings.TrimSpace(raw.Reasoning.DefaultEffort)
		if thinkingEffort == "" {
			thinkingEffort = strings.TrimSpace(raw.Reasoning.Default)
		}
	}
	if raw.Thinking != nil && thinkingEffort == "" {
		thinkingEffort = strings.TrimSpace(raw.Thinking.DefaultEffort)
		if thinkingEffort == "" {
			thinkingEffort = strings.TrimSpace(raw.Thinking.Default)
		}
	}

	vision := false
	visionKnown := false
	if raw.Vision != nil {
		vision, visionKnown = *raw.Vision, true
	} else if raw.SupportsVision != nil {
		vision, visionKnown = *raw.SupportsVision, true
	} else if raw.SupportsImages != nil {
		vision, visionKnown = *raw.SupportsImages, true
	} else if raw.Capabilities != nil {
		if value := firstBool(raw.Capabilities.Vision, raw.Capabilities.ImageInput, raw.Capabilities.ImageUpload); value != nil {
			vision, visionKnown = *value, true
		}
	}
	if !visionKnown && raw.Architecture != nil && raw.Architecture.InputModalities != nil {
		visionKnown = true
		for _, modality := range raw.Architecture.InputModalities {
			modality = strings.ToLower(modality)
			if modality == "image" || modality == "images" || modality == "vision" {
				vision = true
				break
			}
		}
	}
	var visionValue *bool
	if visionKnown {
		visionValue = &vision
	}

	contextWindow := firstPositive(raw.ContextWindow, raw.ContextLength, raw.MaxContextLength)
	maxTokens := firstPositive(raw.MaxOutputTokens, raw.MaxCompletionTokens, raw.MaxTokens)
	if raw.TopProvider != nil {
		contextWindow = firstPositive(contextWindow, raw.TopProvider.ContextLength)
		maxTokens = firstPositive(maxTokens, raw.TopProvider.MaxCompletionTokens)
	}

	return remoteModel{
		ID:                  id,
		Label:               label,
		OwnedBy:             strings.TrimSpace(raw.OwnedBy),
		ContextWindow:       contextWindow,
		MaxTokens:           maxTokens,
		ThinkingEffort:      thinkingEffort,
		ThinkingEfforts:     thinkingEfforts,
		Vision:              visionValue,
		SupportedParameters: normalizeStringList(raw.SupportedParameters),
	}
}

func firstPositive(values ...int) int {
	for _, value := range values {
		if value > 0 {
			return value
		}
	}
	return 0
}

func firstBool(values ...*bool) *bool {
	for _, value := range values {
		if value != nil {
			return value
		}
	}
	return nil
}
