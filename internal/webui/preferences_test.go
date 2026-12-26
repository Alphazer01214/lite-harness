package webui

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesktopPreferences(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings", "interface.json")
	const origin = "http://127.0.0.1:32788"
	const good = `{"locale":"en","theme":"dark"}`
	put := func(s *Server, from, body string, want int) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPut, origin+"/bridge/interface", strings.NewReader(body))
		req.Header.Set("Origin", from)
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("status = %d, want %d", rec.Code, want)
		}
	}
	s := NewServer(nil, nil)
	defer s.Close()
	if s.Bootstrap().App.Desktop != nil {
		t.Fatal("desktop preferences exposed on server")
	}
	put(s, origin, good, http.StatusNotFound)
	s.SetDesktopPreferences(path)
	if p := s.Bootstrap().App.Desktop; p.Locale != "auto" || p.Theme != "auto" {
		t.Fatal(p)
	}
	put(s, origin, `{"locale":"zh-CN","theme":"light"}`, http.StatusNoContent)
	put(s, origin, good, http.StatusNoContent)
	put(s, "http://127.0.0.1:1234", good, http.StatusForbidden)
	put(s, origin, `{"locale":"de","theme":"dark"}`, http.StatusBadRequest)
	put(s, origin, `{"locale":"en","theme":"invalid"}`, http.StatusBadRequest)
	next := NewServer(nil, nil)
	defer next.Close()
	next.SetDesktopPreferences(path)
	for _, server := range []*Server{s, next} {
		if p := server.Bootstrap().App.Desktop; p.Locale != "en" || p.Theme != "dark" {
			t.Fatal(p)
		}
	}
}
