package webui

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
)

// InterfacePreferences is local to a desktop installation. Standalone servers
// leave storage to each browser.
type InterfacePreferences struct {
	Locale string `json:"locale"`
	Theme  string `json:"theme"`
}

func (p InterfacePreferences) valid() bool {
	return (p.Locale == "auto" || p.Locale == "zh-CN" || p.Locale == "en") &&
		(p.Theme == "auto" || p.Theme == "light" || p.Theme == "dark")
}

// SetDesktopPreferences is called before Handler is constructed.
func (s *Server) SetDesktopPreferences(path string) {
	var prefs InterfacePreferences
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &prefs) != nil || !prefs.valid() {
		prefs = InterfacePreferences{Locale: "auto", Theme: "auto"}
	}
	s.preferencesPath = path
	s.appInfo.Desktop = &prefs
}

func (s *Server) saveInterface(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Origin") != "http://"+r.Host {
		http.Error(w, "Invalid origin", http.StatusForbidden)
		return
	}
	var prefs InterfacePreferences
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1024))
	if err != nil || json.Unmarshal(data, &prefs) != nil || !prefs.valid() {
		http.Error(w, "Invalid preferences", http.StatusBadRequest)
		return
	}
	data, _ = json.Marshal(prefs)
	s.preferenceMu.Lock()
	defer s.preferenceMu.Unlock()
	if err := writePreferences(s.preferencesPath, data); err != nil {
		http.Error(w, "Could not save preferences", http.StatusInternalServerError)
		return
	}
	s.mu.Lock()
	s.appInfo.Desktop = &prefs
	s.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

func writePreferences(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".interface-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(data)
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(file.Name(), path)
}
