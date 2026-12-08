package main

import (
	"context"
	"encoding/json"
	"sort"
	"strings"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

type providerSetting struct {
	Capability string `json:"capability"`
	Plugin     string `json:"plugin,omitempty"`
	Enabled    bool   `json:"enabled"`
}

type toolsSettingsValues struct {
	Providers []providerSetting `json:"providers"`

	RefreshTTLMS  int `json:"refresh_ttl_ms"`
	InfoTimeoutMS int `json:"info_timeout_ms"`

	// DiscoveryError is returned by settings.get so the panel can explain why
	// the provider list is empty. It is ignored on save.
	DiscoveryError string `json:"discovery_error,omitempty"`
}

type settingsGetResp struct {
	Values toolsSettingsValues `json:"values"`
}

type settingsSaveReq struct {
	Values toolsSettingsValues `json:"values"`
}

type settingsSaveResp struct {
	Saved bool `json:"saved"`
}

func (p *plugin) handleSettingsGet(ctx context.Context, _ *pluginsdk.Request) (json.RawMessage, error) {
	cfg := p.currentConfig()
	providers, err := p.discoverProviders(ctx)
	values := toolsSettingsValues{
		RefreshTTLMS:  cfg.RefreshTTLMS,
		InfoTimeoutMS: cfg.InfoTimeoutMS,
	}
	if err != nil {
		values.DiscoveryError = err.Error()
		if len(providers) == 0 {
			providers = descriptorsFromCapabilities(cfg.Capabilities)
		}
	}
	providers = mergeLegacyProviders(providers, cfg.Capabilities)

	disabled := effectiveDisabled(cfg, providers)
	values.Providers = make([]providerSetting, 0, len(providers))
	for _, provider := range providers {
		values.Providers = append(values.Providers, providerSetting{
			Capability: provider.Capability,
			Plugin:     provider.Plugin,
			Enabled:    !disabled[provider.Capability],
		})
	}
	return json.Marshal(settingsGetResp{Values: values})
}

func (p *plugin) handleSettingsSave(_ context.Context, req *pluginsdk.Request) (json.RawMessage, error) {
	var input settingsSaveReq
	if err := pluginsdk.Decode(req, &input); err != nil {
		return nil, pluginsdk.ErrCode(pluginsdk.CodeBadPayload, err.Error())
	}
	if input.Values.RefreshTTLMS <= 0 {
		return nil, pluginsdk.ErrCode(pluginsdk.CodeBadArguments, "refresh_ttl_ms must be positive")
	}
	if input.Values.InfoTimeoutMS <= 0 {
		return nil, pluginsdk.ErrCode(pluginsdk.CodeBadArguments, "info_timeout_ms must be positive")
	}

	current := p.currentConfig()
	next := config{
		RefreshTTLMS:  input.Values.RefreshTTLMS,
		InfoTimeoutMS: input.Values.InfoTimeoutMS,
	}

	if len(input.Values.Providers) == 0 {
		// Only timings were submitted: keep the existing provider selection.
		next.Capabilities = append([]string(nil), current.Capabilities...)
		next.DisabledCapabilities = append([]string(nil), current.DisabledCapabilities...)
	} else {
		disabled := make(map[string]bool, len(current.DisabledCapabilities))
		for _, capability := range current.DisabledCapabilities {
			disabled[capability] = true
		}
		// Convert the legacy allowlist for the submitted provider set.
		if len(current.Capabilities) > 0 {
			allow := make(map[string]bool, len(current.Capabilities))
			for _, capability := range current.Capabilities {
				allow[capability] = true
			}
			for _, provider := range input.Values.Providers {
				capability := strings.TrimSpace(provider.Capability)
				if !allow[capability] {
					disabled[capability] = true
				}
			}
		}
		for _, provider := range input.Values.Providers {
			capability := strings.TrimSpace(provider.Capability)
			if !capabilityPattern.MatchString(capability) || reservedCapability(capability) {
				return nil, pluginsdk.ErrCode(pluginsdk.CodeBadArguments, "invalid provider capability: "+capability)
			}
			if provider.Enabled {
				delete(disabled, capability)
				continue
			}
			disabled[capability] = true
		}
		next.DisabledCapabilities = sortedDisabledCapabilities(disabled)
	}

	next.normalize()
	path := p.configPath
	if path == "" {
		path = configPath
	}
	if err := saveConfig(path, next); err != nil {
		return nil, pluginsdk.ErrCode(pluginsdk.CodeHandlerError, err.Error())
	}
	p.replaceConfig(next)
	p.invalidateCatalog()
	return json.Marshal(settingsSaveResp{Saved: true})
}

func mergeLegacyProviders(providers []providerDescriptor, legacy []string) []providerDescriptor {
	if len(legacy) == 0 {
		return providers
	}
	seen := make(map[string]bool, len(providers))
	for _, provider := range providers {
		seen[provider.Capability] = true
	}
	merged := append([]providerDescriptor(nil), providers...)
	for _, capability := range legacy {
		if seen[capability] {
			continue
		}
		seen[capability] = true
		merged = append(merged, providerDescriptor{Capability: capability})
	}
	sort.Slice(merged, func(i, j int) bool {
		return merged[i].Capability < merged[j].Capability
	})
	return merged
}

func sortedDisabledCapabilities(disabled map[string]bool) []string {
	out := make([]string, 0, len(disabled))
	for capability, value := range disabled {
		if value {
			out = append(out, capability)
		}
	}
	sort.Strings(out)
	return out
}
