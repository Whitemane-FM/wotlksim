package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAppHealthz(t *testing.T) {
	cfg, err := LoadConfig(envMap(map[string]string{}))
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	app := NewApp(cfg, nil, nil, nil)
	mux := http.NewServeMux()
	app.RegisterRoutes(mux)

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := rec.Body.String(); got != "ok" {
		t.Errorf("body = %q, want %q", got, "ok")
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/plain; charset=utf-8" && ct != "text/plain" {
		t.Errorf("Content-Type = %q, want text/plain", ct)
	}
}
