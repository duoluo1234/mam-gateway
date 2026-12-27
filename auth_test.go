package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestPanelAuthFlow(t *testing.T) {
	tmp := t.TempDir()
	authPathOverride = filepath.Join(tmp, "auth.json")
	t.Cleanup(func() { authPathOverride = "" })

	mux := http.NewServeMux()
	mux.HandleFunc("/api/mam/auth/status", handleAuthStatus)
	mux.HandleFunc("/api/mam/auth/setup", handleAuthSetup)
	mux.HandleFunc("/api/mam/auth/login", handleAuthLogin)
	mux.HandleFunc("/api/mam/overview", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"ok": true})
	})
	h := authMiddleware(mux)

	// 1. Initially missing auth.json -> fail-closed (401 setup_required)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/mam/overview", nil))
	if rec.Code != 401 {
		t.Fatalf("expected 401 when auth.json missing, got %d", rec.Code)
	}

	// 2. Setup password -> enabled
	body, _ := json.Marshal(map[string]string{"username": "admin", "password": "secret123"})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/mam/auth/setup", bytes.NewReader(body)))
	if rec.Code != 200 {
		t.Fatalf("setup failed: %d %s", rec.Code, rec.Body.String())
	}

	// 3. Unauthenticated request -> 401
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/mam/overview", nil))
	if rec.Code != 401 {
		t.Fatalf("expected 401 when unauthenticated, got %d", rec.Code)
	}

	// 4. Login -> gets session cookie -> overview returns 200
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/mam/auth/login", bytes.NewReader(body)))
	if rec.Code != 200 {
		t.Fatalf("login failed: %d %s", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("expected session cookie on login")
	}
	req := httptest.NewRequest("GET", "/api/mam/overview", nil)
	req.AddCookie(cookies[0])
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("expected 200 with session cookie, got %d", rec.Code)
	}
}
