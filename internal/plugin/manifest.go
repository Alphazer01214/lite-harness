package plugin

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
)

// I18nManifest supplies display strings only. Component resources stay with the plugin.
type I18nManifest struct {
	DefaultLocale string                       `json:"default_locale,omitempty"`
	Locales       []string                     `json:"locales,omitempty"`
	Messages      map[string]map[string]string `json:"messages,omitempty"`
}

type Manifest struct {
	I18n        *I18nManifest `json:"i18n,omitempty"`
	Name        string        `json:"name"`
	Version     string        `json:"version"`
	Protocol    int           `json:"protocol"`
	Description string        `json:"description,omitempty"`
	Autostart   bool          `json:"autostart,omitempty"`
	Entry       string        `json:"entry"`

	Priority int      `json:"priority,omitempty"`
	Provides []string `json:"provides,omitempty"`
	Requires []string `json:"requires,omitempty"`
	Consumes []string `json:"consumes,omitempty"`

	// ToolProviders lists capabilities this plugin exposes through the
	// capability.info tool-catalog contract. The tools plugin discovers these
	// declarations instead of keeping a hardcoded provider list.
	ToolProviders []string `json:"tool_providers,omitempty"`

	Commands []Command         `json:"commands,omitempty"`
	UI       *UIManifest       `json:"ui,omitempty"`
	Settings *SettingsManifest `json:"settings,omitempty"`
}

type UIManifest struct {
	Entry      string        `json:"entry"`
	Components []UIComponent `json:"components,omitempty"`
}

type UIComponent struct {
	Tag     string `json:"tag"`
	MountID string `json:"mount_id"`
	Slot    string `json:"slot"`
}

type SettingsManifest struct {
	Get    SettingsMethod  `json:"get"`
	Save   SettingsMethod  `json:"save"`
	Schema []SettingsField `json:"schema,omitempty"`
	// Component 声明一个自定义设置面板元素标签（如 "llm-providers"）。声明后
	// webui 在插件中心渲染该组件替代通用 schema 表单；组件仍通过
	// settings.get/save 读写数据。未声明或组件加载失败时回退通用表单。
	Component string `json:"component,omitempty"`
}

type SettingsMethod struct {
	Capability string `json:"capability"`
	Method     string `json:"method"`
}

type SettingsField struct {
	Key         string              `json:"key"`
	Label       string              `json:"label,omitempty"`
	Type        SettingsFieldType   `json:"type"`
	Required    bool                `json:"required,omitempty"`
	Description string              `json:"description,omitempty"`
	OptionsFrom string              `json:"options_from,omitempty"`
	OptionValue string              `json:"option_value,omitempty"`
	OptionLabel string              `json:"option_label,omitempty"`
	Options     []SettingsOption    `json:"options,omitempty"`
	ItemFields  []SettingsItemField `json:"item_fields,omitempty"`
}

type SettingsOption struct {
	Value string `json:"value"`
	Label string `json:"label,omitempty"`
}

type SettingsItemField struct {
	Key         string            `json:"key"`
	Label       string            `json:"label,omitempty"`
	Type        SettingsFieldType `json:"type"`
	Required    bool              `json:"required,omitempty"`
	Description string            `json:"description,omitempty"`
	Min         *float64          `json:"min,omitempty"`
	Step        *float64          `json:"step,omitempty"`
	Options     []SettingsOption  `json:"options,omitempty"`
}

type SettingsFieldType string

const (
	SettingsFieldString  SettingsFieldType = "string"
	SettingsFieldSecret  SettingsFieldType = "secret"
	SettingsFieldNumber  SettingsFieldType = "number"
	SettingsFieldBoolean SettingsFieldType = "boolean"
	SettingsFieldSelect  SettingsFieldType = "select"
	SettingsFieldList    SettingsFieldType = "list"
)

type Command struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Usage       string `json:"usage,omitempty"`
}

var manifestFields = map[string]struct{}{
	"name": {}, "version": {}, "protocol": {}, "description": {},
	"autostart": {}, "entry": {}, "priority": {}, "provides": {}, "requires": {},
	"consumes": {}, "commands": {}, "ui": {}, "settings": {},
	"tool_providers": {}, "i18n": {},
}

var (
	uiFields = map[string]struct{}{
		"entry": {}, "components": {},
	}
	settingsFields = map[string]struct{}{
		"get": {}, "save": {}, "schema": {}, "component": {},
	}
	settingsMethodFields = map[string]struct{}{
		"capability": {}, "method": {},
	}
	settingsSchemaFields = map[string]struct{}{
		"key": {}, "label": {}, "type": {}, "required": {}, "description": {},
		"options_from": {}, "option_value": {}, "option_label": {},
		"options": {}, "item_fields": {},
	}
	settingsItemFields = map[string]struct{}{
		"key": {}, "label": {}, "type": {}, "required": {}, "description": {},
		"min": {}, "step": {}, "options": {},
	}
)

func LoadManifest(path string) (Manifest, []Diagnostic) {
	pluginName := filepath.Base(filepath.Dir(filepath.Clean(path)))
	data, err := os.ReadFile(path)
	if err != nil {
		return Manifest{}, []Diagnostic{{
			Plugin: pluginName, Path: path, Code: diagnosticManifestRead, Message: err.Error(),
		}}
	}
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})

	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil || fields == nil {
		message := "manifest must be a JSON object"
		if err != nil {
			message = err.Error()
		}
		return Manifest{}, []Diagnostic{{
			Plugin: pluginName, Path: path, Code: diagnosticManifestJSON, Message: message,
		}}
	}

	diagnostics := unknownFieldDiagnostics(pluginName, path, fields, manifestFields, diagnosticManifestUnknown)
	diagnostics = append(diagnostics, nestedManifestDiagnostics(pluginName, path, fields)...)

	var res Manifest
	if err := json.Unmarshal(data, &res); err != nil {
		return Manifest{}, append(diagnostics, Diagnostic{
			Plugin: pluginName, Path: path, Code: diagnosticManifestJSON, Message: err.Error(),
		})
	}
	return res, diagnostics
}

func nestedManifestDiagnostics(pluginName, path string, fields map[string]json.RawMessage) []Diagnostic {
	var diagnostics []Diagnostic

	if raw, ok := fields["ui"]; ok {
		uiPath := path + "#ui"
		if object, err := objectFields(raw); err == nil && object != nil {
			diagnostics = append(diagnostics, unknownFieldDiagnostics(pluginName, uiPath, object, uiFields, diagnosticUIUnknown)...)
		}
	}

	rawSettings, ok := fields["settings"]
	if !ok {
		return diagnostics
	}
	settingsPath := path + "#settings"
	settings, err := objectFields(rawSettings)
	if err != nil || settings == nil {
		return diagnostics
	}
	diagnostics = append(diagnostics, unknownFieldDiagnostics(pluginName, settingsPath, settings, settingsFields, diagnosticSettingsUnknown)...)

	for _, name := range []string{"get", "save"} {
		rawMethod, ok := settings[name]
		if !ok {
			continue
		}
		methodPath := settingsPath + "." + name
		if method, err := objectFields(rawMethod); err == nil && method != nil {
			diagnostics = append(diagnostics, unknownFieldDiagnostics(
				pluginName, methodPath, method, settingsMethodFields, diagnosticSettingsMethodUnknown,
			)...)
		}
	}

	rawSchema, ok := settings["schema"]
	if !ok {
		return diagnostics
	}
	var entries []json.RawMessage
	if err := json.Unmarshal(rawSchema, &entries); err != nil {
		return diagnostics
	}
	for i, rawEntry := range entries {
		entryPath := settingsPath + ".schema[" + strconv.Itoa(i) + "]"
		entry, err := objectFields(rawEntry)
		if err != nil || entry == nil {
			continue
		}
		diagnostics = append(diagnostics, unknownFieldDiagnostics(
			pluginName, entryPath, entry, settingsSchemaFields, diagnosticSettingsFieldUnknown,
		)...)
		if rawType, ok := entry["type"]; ok {
			var fieldType SettingsFieldType
			if err := json.Unmarshal(rawType, &fieldType); err == nil && !validSettingsFieldType(fieldType) {
				diagnostics = append(diagnostics, Diagnostic{
					Plugin: pluginName, Path: entryPath, Code: diagnosticSettingsType,
					Message: "unknown settings type: " + string(fieldType),
				})
			}
		}
		rawItems, ok := entry["item_fields"]
		if !ok {
			continue
		}
		var items []json.RawMessage
		if err := json.Unmarshal(rawItems, &items); err != nil {
			continue
		}
		for j, rawItem := range items {
			itemPath := entryPath + ".item_fields[" + strconv.Itoa(j) + "]"
			item, err := objectFields(rawItem)
			if err != nil || item == nil {
				continue
			}
			diagnostics = append(diagnostics, unknownFieldDiagnostics(
				pluginName, itemPath, item, settingsItemFields, diagnosticSettingsItemUnknown,
			)...)
			if rawType, ok := item["type"]; ok {
				var fieldType SettingsFieldType
				if err := json.Unmarshal(rawType, &fieldType); err == nil && !validSettingsFieldType(fieldType) {
					diagnostics = append(diagnostics, Diagnostic{
						Plugin: pluginName, Path: itemPath, Code: diagnosticSettingsType,
						Message: "unknown settings type: " + string(fieldType),
					})
				}
			}
		}
	}
	return diagnostics
}

func objectFields(raw json.RawMessage) (map[string]json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	return fields, nil
}

func unknownFieldDiagnostics(
	pluginName, path string,
	fields map[string]json.RawMessage,
	known map[string]struct{},
	code string,
) []Diagnostic {
	keys := make([]string, 0, len(fields))
	for key := range fields {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	var diagnostics []Diagnostic
	for _, key := range keys {
		if _, ok := known[key]; ok {
			continue
		}
		diagnostics = append(diagnostics, Diagnostic{
			Plugin: pluginName, Path: path, Code: code,
			Message: "unknown field: " + key,
		})
	}
	return diagnostics
}

func validSettingsFieldType(fieldType SettingsFieldType) bool {
	switch fieldType {
	case SettingsFieldString, SettingsFieldSecret, SettingsFieldNumber, SettingsFieldBoolean,
		SettingsFieldSelect, SettingsFieldList:
		return true
	default:
		return false
	}
}
