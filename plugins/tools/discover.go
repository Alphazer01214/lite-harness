package main

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

// providerDescriptor is one capability that exposes a tool catalog through its
// info method. Discovery reads Host snapshots instead of a hardcoded list.
type providerDescriptor struct {
	Capability string `json:"capability"`
	Plugin     string `json:"plugin,omitempty"`
}

type hostPluginsResponse struct {
	Plugins []hostPluginEntry `json:"plugins"`
}

type hostPluginEntry struct {
	Name          string   `json:"name"`
	State         string   `json:"state"`
	ToolProviders []string `json:"tool_providers"`
}

const (
	hostPluginsMethod   = "plugins"
	providerStateActive = "active"
)

func (p *plugin) discoverProviders(ctx context.Context) ([]providerDescriptor, error) {
	raw, err := p.sdk.Call(ctx, pluginsdk.HostCapability, hostPluginsMethod, json.RawMessage(`{}`))
	if err != nil {
		return nil, fmt.Errorf("host.%s: %w", hostPluginsMethod, err)
	}
	return parseProviderSnapshot(raw)
}

// parseProviderSnapshot reads tool_providers from active plugin manifests.
// Providers declare their own catalog capabilities, so tools does not carry a
// hardcoded list.
func parseProviderSnapshot(raw json.RawMessage) ([]providerDescriptor, error) {
	var response hostPluginsResponse
	if err := json.Unmarshal(raw, &response); err != nil {
		return nil, fmt.Errorf("decode host.%s: %w", hostPluginsMethod, err)
	}

	byCapability := make(map[string]string)
	for _, plugin := range response.Plugins {
		if plugin.State != providerStateActive {
			continue
		}
		for _, capability := range plugin.ToolProviders {
			if capability == "" || reservedCapability(capability) || !capabilityPattern.MatchString(capability) {
				continue
			}
			byCapability[capability] = plugin.Name
		}
	}

	providers := make([]providerDescriptor, 0, len(byCapability))
	for capability, pluginName := range byCapability {
		providers = append(providers, providerDescriptor{Capability: capability, Plugin: pluginName})
	}
	sort.Slice(providers, func(i, j int) bool {
		return providers[i].Capability < providers[j].Capability
	})
	return providers, nil
}

func descriptorsFromCapabilities(capabilities []string) []providerDescriptor {
	providers := make([]providerDescriptor, 0, len(capabilities))
	for _, capability := range capabilities {
		providers = append(providers, providerDescriptor{Capability: capability})
	}
	sort.Slice(providers, func(i, j int) bool {
		return providers[i].Capability < providers[j].Capability
	})
	return providers
}

// resolveProviders discovers providers, falls back to the legacy allowlist when
// discovery is unavailable, and applies the persisted enable/disable choice.
func (p *plugin) resolveProviders(ctx context.Context, cfg config) ([]providerDescriptor, []diagnostic) {
	providers, err := p.discoverProviders(ctx)
	var diagnostics []diagnostic
	if err != nil {
		diagnostics = append(diagnostics, diagnostic{
			Code:    "provider_discovery_failed",
			Message: err.Error(),
		})
	}
	if len(providers) == 0 && len(cfg.Capabilities) > 0 {
		providers = descriptorsFromCapabilities(cfg.Capabilities)
	}
	if len(providers) == 0 && len(cfg.Capabilities) == 0 && err == nil {
		diagnostics = append(diagnostics, diagnostic{
			Code:    "no_providers",
			Message: "no active tool providers were discovered",
		})
	}
	return selectProviders(cfg, providers), diagnostics
}

func selectProviders(cfg config, providers []providerDescriptor) []providerDescriptor {
	disabled := effectiveDisabled(cfg, providers)
	selected := make([]providerDescriptor, 0, len(providers))
	for _, provider := range providers {
		if disabled[provider.Capability] {
			continue
		}
		selected = append(selected, provider)
	}
	return selected
}

// effectiveDisabled combines the new denylist with the legacy allowlist. The
// legacy list is interpreted against the currently discovered providers, so a
// config written before dynamic discovery keeps its intent without hardcoding
// provider names in code.
func effectiveDisabled(cfg config, providers []providerDescriptor) map[string]bool {
	disabled := make(map[string]bool, len(cfg.DisabledCapabilities)+len(providers))
	for _, capability := range cfg.DisabledCapabilities {
		disabled[capability] = true
	}
	if len(cfg.Capabilities) == 0 {
		return disabled
	}
	allow := make(map[string]bool, len(cfg.Capabilities))
	for _, capability := range cfg.Capabilities {
		allow[capability] = true
	}
	for _, provider := range providers {
		if !allow[provider.Capability] {
			disabled[provider.Capability] = true
		}
	}
	return disabled
}
