package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPanelAuthFlow(t *testing.T) {
	tmp := t.TempDir()
	authPathOverride = filepath.Join(tmp, "auth.json")
	t.Cleanup(func() { authPathOverride = "" })

	mux := http.NewServeMux()
	mux.HandleFunc("/api/mam/auth/status", handleAuthStatus)
	mux.HandleFunc("/api/mam/auth/setup", handleAuthSetup)
	mux.HandleFunc("/api/mam/auth/disable", handleAuthDisable)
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

	// 1b. Auth status must report setup_required=true and logged_in=false
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/mam/auth/status", nil))
	var st map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &st)
	if st["setup_required"] != true || st["logged_in"] != false {
		t.Fatalf("expected setup_required=true logged_in=false, got %v", st)
	}

	// 1c. Critical regression: unauthenticated /auth/disable when auth.json missing MUST be rejected
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/mam/auth/disable", bytes.NewReader([]byte(`{}`))))
	if rec.Code != 403 {
		t.Fatalf("expected 403 on /auth/disable when auth.json missing, got %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/mam/overview", nil))
	if rec.Code != 401 {
		t.Fatalf("overview must remain 401 after rejected disable, got %d", rec.Code)
	}

	// 2a. Setup without bootstrap token must be rejected (403)
	badSetup, _ := json.Marshal(map[string]string{"username": "admin", "password": "secret123"})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/mam/auth/setup", bytes.NewReader(badSetup)))
	if rec.Code != 403 {
		t.Fatalf("expected 403 on setup without bootstrap token, got %d", rec.Code)
	}

	// 2b. Setup with generated bootstrap token -> enabled & token file removed
	tokBytes, err := os.ReadFile(filepath.Join(tmp, ".bootstrap-token"))
	if err != nil {
		t.Fatalf("expected .bootstrap-token to be generated: %v", err)
	}
	bootTok := strings.TrimSpace(string(tokBytes))
	setupBody, _ := json.Marshal(map[string]string{"username": "admin", "password": "secret123", "bootstrap_token": bootTok})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/mam/auth/setup", bytes.NewReader(setupBody)))
	if rec.Code != 200 {
		t.Fatalf("setup failed: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(tmp, ".bootstrap-token")); !os.IsNotExist(err) {
		t.Fatalf("expected .bootstrap-token to be deleted after setup")
	}

	// 3. Unauthenticated request -> 401
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/mam/overview", nil))
	if rec.Code != 401 {
		t.Fatalf("expected 401 when unauthenticated, got %d", rec.Code)
	}

	// 4. Login -> gets session cookie -> overview returns 200
	body, _ := json.Marshal(map[string]string{"username": "admin", "password": "secret123"})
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
