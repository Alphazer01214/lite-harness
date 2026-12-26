package webui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Alphazer01214/lite-harness/internal/host"
	"github.com/Alphazer01214/lite-harness/internal/plugin"
)

func TestManifestRolesSurviveDiscoveryAndRuntimeMerge(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plugin.json")
	const manifest = `{"name":"composer","version":"1","protocol":1,"entry":"composer","autostart":true,
		"i18n":{"default_locale":"en","locales":["en","zh-CN"],"messages":{"zh-CN":{"description":"编辑器"}}},
		"provides":["editor"],"requires":["records"],"consumes":["inference"]}`
	if err := os.WriteFile(path, []byte(manifest), 0600); err != nil {
		t.Fatal(err)
	}
	m, diagnostics := plugin.LoadManifest(path)
	if len(diagnostics) != 0 {
		t.Fatalf("manifest diagnostics: %v", diagnostics)
	}
	discs := plugin.Discoveries{Plugins: []plugin.Discovery{
		{Manifest: m},
		{Manifest: plugin.Manifest{Name: "records"}},
		{Manifest: plugin.Manifest{Name: "inference"}},
		{Manifest: plugin.Manifest{Name: "bootstrap"}},
	}}
	order, warnings := plugin.AutostartPlugins(discs)
	if len(warnings) != 0 || len(order) != 1 || order[0].Manifest.Name != "composer" {
		t.Fatalf("only explicitly enabled plugins should start: %+v, %v", order, warnings)
	}
	h := host.New(discs, nil)
	defer h.Close()
	registry, _ := NewRegistry(discs)
	before := registry.Bootstrap().Plugins
	for _, items := range [][]BootstrapPlugin{before, mergePluginSnapshots(before, h.PluginSnapshot())} {
		found := false
		for _, p := range items {
			if p.Name != "composer" {
				continue
			}
			found = true
			if p.I18n == nil || p.I18n.DefaultLocale != "en" || p.I18n.Messages["zh-CN"]["description"] != "编辑器" {
				t.Fatalf("lost manifest translations: %+v", p.I18n)
			}
			if strings.Join(p.Provides, ",") != "editor" || strings.Join(p.Requires, ",") != "records" ||
				strings.Join(p.Consumes, ",") != "inference" {
				t.Fatalf("lost plugin roles: %+v", p.PluginSnapshot)
			}
		}
		if !found {
			t.Fatal("missing plugin snapshot")
		}
	}
}

func TestPluginAutostart(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "sample")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "plugin.json")
	const original = "\ufeff{\r\n  " + `"name":"sample","protocol":1,"entry":"sample","version":"1","private":{"autostart":false}}` + "\r\n"
	write := func(content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write(original)
	discoveries := plugin.ScanRoot(root)
	h := host.New(discoveries, nil)
	defer h.Close()
	h.SetPluginDir(root)
	registry, _ := NewRegistry(discoveries)
	s := NewServer(registry, h)
	defer s.Close()
	s.SetPluginManager(h)
	handler := s.Handler()
	post := func(name, body, origin string, status int) Bootstrap {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/bridge/plugins/"+name+"/autostart", strings.NewReader(body))
		req.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("status = %d, want %d: %s", w.Code, status, w.Body)
		}
		var result Bootstrap
		if status == http.StatusOK {
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
		}
		return result
	}
	const enable = `{"autostart":true}`
	post("sample", enable, "https://elsewhere.example", http.StatusForbidden)
	post("unknown", enable, "", http.StatusNotFound)
	for _, bad := range []string{`{}`, `{"autostart":null}`, `{"autostart":"false"}`, enable + "{}"} {
		post("sample", bad, "", http.StatusBadRequest)
	}
	result := post("sample", enable, "", http.StatusOK)
	if len(result.Plugins) != 1 || !result.Plugins[0].Autostart || result.Plugins[0].State != host.ProviderStateInactive {
		t.Fatalf("unexpected snapshot: %+v", result.Plugins)
	}
	scan, err := h.RescanPlugins()
	if err != nil {
		t.Fatal(err)
	}
	if ordered, _ := plugin.AutostartPlugins(scan); len(ordered) != 1 {
		t.Fatal("autostart was not persisted")
	}
	result = post("sample", `{"autostart":false}`, "", http.StatusOK)
	if result.Plugins[0].Autostart {
		t.Fatal("autostart still enabled")
	}
	want := strings.Replace(original, "{", "{\r\n  \"autostart\": false,", 1)
	if got, err := os.ReadFile(path); err != nil || string(got) != want {
		t.Fatalf("manifest = %q, %v", got, err)
	}
	write(strings.Replace(original, "sample", "other", 1))
	post("sample", enable, "", http.StatusBadRequest)
	if s.Bootstrap().Plugins[0].Autostart {
		t.Fatal("failed save changed snapshot")
	}
}
