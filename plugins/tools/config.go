package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func loadConfig(path string) (config, []diagnostic, error) {
	cfg := defaultConfig()
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, []diagnostic{{
				Code:    "config_missing",
				Message: fmt.Sprintf("%s not found; provider discovery uses defaults", path),
			}}, nil
		}
		return cfg, []diagnostic{{
			Code:    "config_invalid",
			Message: err.Error(),
		}}, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return defaultConfig(), []diagnostic{{
			Code:    "config_invalid",
			Message: err.Error(),
		}}, err
	}
	diagnostics := cfg.normalizeDiagnostics()
	cfg.normalize()
	return cfg, diagnostics, nil
}

func saveConfig(path string, cfg config) error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	temp, err := os.CreateTemp(filepath.Dir(path), ".config-*.json")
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

// normalize clamps timings and drops malformed capability names. The
// diagnostics are recomputed by normalizeDiagnostics so normalize can run
// without allocating them on every refresh path.
func (c *config) normalize() {
	if c.RefreshTTLMS <= 0 {
		c.RefreshTTLMS = defaultRefreshTTLMS
	}
	if c.InfoTimeoutMS <= 0 {
		c.InfoTimeoutMS = defaultInfoTimeoutMS
	}
	c.Capabilities = validCapabilities(c.Capabilities)
	c.DisabledCapabilities = validCapabilities(c.DisabledCapabilities)
	if c.DisabledCapabilities == nil {
		c.DisabledCapabilities = []string{}
	}
}

func (c *config) normalizeDiagnostics() []diagnostic {
	var diagnostics []diagnostic
	for _, field := range []struct {
		name   string
		values []string
	}{
		{"capabilities", c.Capabilities},
		{"disabled_capabilities", c.DisabledCapabilities},
	} {
		for _, capability := range field.values {
			if !capabilityPattern.MatchString(capability) {
				diagnostics = append(diagnostics, diagnostic{
					Capability: capability,
					Code:       "config_invalid",
					Message:    field.name + ": capability must match ^[a-z][a-z0-9-]{0,63}$",
				})
				continue
			}
			if reservedCapability(capability) {
				diagnostics = append(diagnostics, diagnostic{
					Capability: capability,
					Code:       "config_invalid",
					Message:    field.name + ": reserved capability is not a tool provider",
				})
			}
		}
	}
	return diagnostics
}

func validCapabilities(values []string) []string {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, raw := range values {
		capability := strings.TrimSpace(raw)
		if capability == "" || !capabilityPattern.MatchString(capability) || reservedCapability(capability) {
			continue
		}
		if seen[capability] {
			continue
		}
		seen[capability] = true
		out = append(out, capability)
	}
	return out
}
