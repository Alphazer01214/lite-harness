package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

func TestProbeOKReportsModelCount(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"model-a"},{"id":"model-b","owned_by":"org"}]}`))
	}))
	defer server.Close()

	result := probeEndpoint(context.Background(), server.Client(), server.URL+"/v1", "sk-test")
	if !result.OK || result.Kind != probeKindOK {
		t.Fatalf("probe = %+v, want ok", result)
	}
	if !strings.Contains(result.Message, "2") {
		t.Fatalf("message should report model count: %s", result.Message)
	}
}

func TestProbeClassifiesAuthFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"bad key"}}`))
	}))
	defer server.Close()

	result := probeEndpoint(context.Background(), server.Client(), server.URL, "")
	if result.OK || result.Kind != probeKindAuth || result.Status != http.StatusUnauthorized {
		t.Fatalf("probe = %+v, want auth failure", result)
	}
}

func TestProbeClassifiesHTTPOtherThanAuth(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	result := probeEndpoint(context.Background(), server.Client(), server.URL, "")
	if result.OK || result.Kind != probeKindHTTP || result.Status != http.StatusNotFound {
		t.Fatalf("probe = %+v, want http failure", result)
	}
}

func TestProbeClassifiesParseFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html>proxy error</html>"))
	}))
	defer server.Close()

	result := probeEndpoint(context.Background(), server.Client(), server.URL, "")
	if result.OK || result.Kind != probeKindParse {
		t.Fatalf("probe = %+v, want parse failure", result)
	}
}

func TestProbeClassifiesNetworkFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	url := server.URL
	server.Close()

	result := probeEndpoint(context.Background(), http.DefaultClient, url, "")
	if result.OK || result.Kind != probeKindNetwork {
		t.Fatalf("probe = %+v, want network failure", result)
	}
}

func TestProbeSendsBearerAndFallsBackToStoredKey(t *testing.T) {
	var gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	defer server.Close()

	p := newTestPlugin(t, config{
		Providers:    []ProviderConfig{{ID: "p1", BaseURL: server.URL, APIKey: "stored-key"}},
		Models:       []ModelConfig{{ID: "model-a", ProviderID: "p1"}},
		DefaultModel: "model-a",
	})
	raw, err := p.handleProbe(context.Background(), &pluginsdk.Request{Payload: json.RawMessage(`{"provider_id":"p1"}`)})
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	var result probeResp
	if err := json.Unmarshal(raw, &result); err != nil || !result.OK {
		t.Fatalf("probe result = %s err = %v", raw, err)
	}
	if gotAuth != "Bearer stored-key" {
		t.Fatalf("Authorization = %q", gotAuth)
	}
}

func TestProbeRejectsUnknownProviderAndEmptyBaseURL(t *testing.T) {
	p := newTestPlugin(t, config{
		Providers:    []ProviderConfig{{ID: "p1", BaseURL: "https://one.test/v1"}},
		Models:       []ModelConfig{{ID: "model-a", ProviderID: "p1"}},
		DefaultModel: "model-a",
	})
	if _, err := p.handleProbe(context.Background(), &pluginsdk.Request{Payload: json.RawMessage(`{"provider_id":"ghost"}`)}); err == nil {
		t.Fatal("expected unknown provider error")
	}
	if _, err := p.handleProbe(context.Background(), &pluginsdk.Request{Payload: json.RawMessage(`{}`)}); err == nil {
		t.Fatal("expected base_url required error")
	}
}

func TestModelsFetchReturnsRemoteModels(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"data":[
			{"id":"deepseek-chat"},
			{"id":""},
			{"id":"deepseek-reasoner","owned_by":"deepseek"},
			{"id":"qwen/reasoner","name":"Qwen Reasoner","context_length":1048576,
			 "top_provider":{"context_length":1048576,"max_completion_tokens":65536},
			 "architecture":{"input_modalities":["text","image"]},
			 "supported_parameters":["reasoning_effort","tools"],
			 "reasoning":{"default_effort":"high","supported_efforts":["low","high","xhigh"]}}
		]}`))
	}))
	defer server.Close()

	p := newTestPlugin(t, config{
		Providers:    []ProviderConfig{{ID: "p1", BaseURL: server.URL}},
		Models:       []ModelConfig{{ID: "model-a", ProviderID: "p1"}},
		DefaultModel: "model-a",
	})
	raw, err := p.handleModelsFetch(context.Background(), &pluginsdk.Request{
		Payload: json.RawMessage(`{"base_url":"` + server.URL + `","api_key":"k"}`),
	})
	if err != nil {
		t.Fatalf("models.fetch: %v", err)
	}
	var resp fetchModelsResp
	if err := json.Unmarshal(raw, &resp); err != nil || !resp.OK {
		t.Fatalf("fetch response = %s err = %v", raw, err)
	}
	if len(resp.Models) != 3 {
		t.Fatalf("models = %+v, want 3 (blank id dropped)", resp.Models)
	}
	if resp.Models[1].OwnedBy != "deepseek" {
		t.Fatalf("owned_by lost: %+v", resp.Models[1])
	}
	remote := resp.Models[2]
	if remote.Label != "Qwen Reasoner" || remote.ContextWindow != 1048576 || remote.MaxTokens != 65536 {
		t.Fatalf("remote limits lost: %+v", remote)
	}
	if remote.ThinkingEffort != "high" || strings.Join(remote.ThinkingEfforts, ",") != "low,high,xhigh" {
		t.Fatalf("thinking metadata lost: %+v", remote)
	}
	if remote.Vision == nil || !*remote.Vision || strings.Join(remote.SupportedParameters, ",") != "reasoning_effort,tools" {
		t.Fatalf("remote capabilities lost: %+v", remote)
	}
}

func TestModelsFetchFailureCarriesKind(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()

	p := newTestPlugin(t, config{
		Providers:    []ProviderConfig{{ID: "p1", BaseURL: server.URL}},
		Models:       []ModelConfig{{ID: "model-a", ProviderID: "p1"}},
		DefaultModel: "model-a",
	})
	raw, err := p.handleModelsFetch(context.Background(), &pluginsdk.Request{
		Payload: json.RawMessage(`{"base_url":"` + server.URL + `"}`),
	})
	if err != nil {
		t.Fatalf("models.fetch: %v", err)
	}
	var resp fetchModelsResp
	if err := json.Unmarshal(raw, &resp); err != nil || resp.OK || resp.Kind != probeKindAuth {
		t.Fatalf("fetch response = %s err = %v", raw, err)
	}
}

func TestListRemoteModelsReportsLatency(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(10 * time.Millisecond)
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	defer server.Close()

	_, failure := listRemoteModels(context.Background(), server.Client(), server.URL, "")
	if failure == nil || failure.Kind != probeKindOK || failure.LatencyMS <= 0 {
		t.Fatalf("failure metadata = %+v", failure)
	}
}
