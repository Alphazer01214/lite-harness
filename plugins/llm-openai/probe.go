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
	ID      string `json:"id"`
	OwnedBy string `json:"owned_by,omitempty"`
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
			Data []remoteModel `json:"data"`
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
			models = append(models, remoteModel{ID: strings.TrimSpace(item.ID), OwnedBy: item.OwnedBy})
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
