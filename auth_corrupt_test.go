package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAuthFileNeedsBootstrap(t *testing.T) {
	tmp := t.TempDir()
	authPathOverride = filepath.Join(tmp, "auth.json")
	t.Cleanup(func() { authPathOverride = "" })

	if err := os.WriteFile(authPathOverride, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !isAuthFileMissingLocked() {
		t.Fatal("corrupt auth.json should require bootstrap setup")
	}
	if err := os.WriteFile(authPathOverride, []byte(`{"enabled":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if !isAuthFileMissingLocked() {
		t.Fatal("enabled auth.json without credentials should require bootstrap setup")
	}
	if err := os.WriteFile(authPathOverride, []byte(`{"enabled":true,"username":"admin","password_salt":"salt","password_hash":"hash","session_secret":"secret"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if isAuthFileMissingLocked() {
		t.Fatal("valid enabled auth.json must not require bootstrap setup")
	}
	if err := os.WriteFile(authPathOverride, []byte(`{"enabled":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if isAuthFileMissingLocked() {
		t.Fatal("explicitly disabled auth.json must remain a valid disabled state")
	}
}
