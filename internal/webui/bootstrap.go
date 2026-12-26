package webui

import (
	"github.com/Alphazer01214/lite-harness/internal/host"
	"github.com/Alphazer01214/lite-harness/internal/plugin"
)

var slots = []string{"top", "left", "center", "right", "bottom"}

type MountKey struct {
	Plugin string
	ID     string
}

type MountSpec struct {
	Key      MountKey
	Tag      string
	Slot     string
	EntryURL string
}

type MountRef struct {
	Plugin string `json:"plugin"`
	ID     string `json:"id"`
}

type BootstrapMount struct {
	Mount MountRef `json:"mount"`
	Tag   string   `json:"tag"`
	Slot  string   `json:"slot"`
	Entry string   `json:"entry"`
}

type BootstrapPlugin struct {
	host.PluginSnapshot
	I18n     *plugin.I18nManifest     `json:"i18n,omitempty"`
	Settings *plugin.SettingsManifest `json:"settings,omitempty"`
	// UI 透传 ui.entry 等声明，供自定义设置面板（settings.component）定位插件
	// 前端模块；slot mount 的入口由 Mounts 单独描述。
	UI     *plugin.UIManifest `json:"ui,omitempty"`
	Mounts []MountRef         `json:"mounts,omitempty"`
}

// AppInfo 是 Host 注入的应用元信息，WebUI 只负责展示。
type AppInfo struct {
	Desktop     *InterfacePreferences `json:"desktop,omitempty"`
	Version     string                `json:"version"`
	ReleasesURL string                `json:"releases_url"`
}

type Bootstrap struct {
	Version     int                 `json:"version"`
	App         AppInfo             `json:"app"`
	Slots       []string            `json:"slots"`
	Plugins     []BootstrapPlugin   `json:"plugins"`
	Mounts      []BootstrapMount    `json:"mounts"`
	Diagnostics []plugin.Diagnostic `json:"diagnostics"`
}
