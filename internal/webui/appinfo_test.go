package webui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestBootstrapAppInfo(t *testing.T) {
	s := NewServer(nil, nil)
	defer s.Close()
	want := AppInfo{
		Version:     "0.0.4",
		ReleasesURL: "https://github.com/Alphazer01214/lite-harness/releases",
	}
	s.SetAppInfo(want)

	req := httptest.NewRequest(http.MethodGet, "/bridge/bootstrap", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	var got Bootstrap
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.App != want {
		t.Fatalf("app = %+v, want %+v", got.App, want)
	}
}
