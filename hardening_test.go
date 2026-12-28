package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMCPTokenTTL(t *testing.T) {
	if got := normalizeMCPTokenTTL(0); got != defaultMCPTokenTTL {
		t.Fatalf("zero TTL normalized to %d, want %d", got, defaultMCPTokenTTL)
	}
	if got := normalizeMCPTokenTTL(maxMCPTokenTTL + 1); got != maxMCPTokenTTL {
		t.Fatalf("huge TTL normalized to %d", got)
	}
	cfg := MCPConfig{TokenIssuedAt: 1000, TokenTTLHours: 1}
	if got := mcpTokenExpiresAt(cfg); got != 4600 {
		t.Fatalf("expiresAt = %d, want 4600", got)
	}
}

func TestPasswordHashingPBKDF2AndLegacy(t *testing.T) {
	salt, hash, kdf, iterations := newPasswordCredentials("secret123")
	cfg := panelAuthConfig{Enabled: true, PasswordSalt: salt, PasswordHash: hash, KDF: kdf, KDFIterations: iterations}
	if !verifyPanelPassword(cfg, "secret123") {
		t.Fatal("new PBKDF2 credential did not verify")
	}
	if verifyPanelPassword(cfg, "wrong-password") {
		t.Fatal("wrong password verified")
	}
	legacy := panelAuthConfig{Enabled: true, PasswordSalt: "legacy-salt", PasswordHash: derivePasswordHash("secret123", "legacy-salt")}
	if !verifyPanelPassword(legacy, "secret123") {
		t.Fatal("legacy password hash did not verify")
	}
}

func TestReleaseSignatureVerification(t *testing.T) {
	if decoded, err := base64.StdEncoding.DecodeString(releaseSigningPublicKeyBase64); err != nil || len(decoded) != ed25519.PublicKeySize {
		t.Fatalf("embedded release public key is invalid: %v", err)
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	manifest := []byte("abc123  mam-gateway-v1.8.0-linux-amd64.tar.gz\n")
	sig := ed25519.Sign(priv, manifest)
	pubB64 := base64.StdEncoding.EncodeToString(pub)
	if err := verifyReleaseManifestSignature(manifest, sig, pubB64); err != nil {
		t.Fatalf("valid signature rejected: %v", err)
	}
	tampered := append([]byte{}, manifest...)
	tampered[0] = 'X'
	if err := verifyReleaseManifestSignature(tampered, sig, pubB64); err == nil {
		t.Fatal("tampered manifest accepted")
	}
	if err := verifyReleaseManifestSignature(manifest, sig, "not-base64"); err == nil {
		t.Fatal("invalid public key accepted")
	}
}

func TestArtifactSHA256(t *testing.T) {
	data := []byte("payload")
	sum := sha256.Sum256(data)
	good := hex.EncodeToString(sum[:])
	if err := verifyArtifactSHA256(data, good); err != nil {
		t.Fatalf("valid hash rejected: %v", err)
	}
	if err := verifyArtifactSHA256(data, strings.Repeat("0", 64)); err == nil {
		t.Fatal("wrong hash accepted")
	}
	if err := verifyArtifactSHA256(data, "short"); err == nil {
		t.Fatal("short hash accepted")
	}
}

func TestTrustedProxyClientIP(t *testing.T) {
	req := httptest.NewRequest("GET", "http://panel.example/", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	req.Header.Set("CF-Connecting-IP", "203.0.113.9")
	if got := clientRemoteIP(req); got != "203.0.113.9" {
		t.Fatalf("trusted proxy client IP = %q", got)
	}
	req.RemoteAddr = "192.168.0.50:12345"
	if got := clientRemoteIP(req); got != "192.168.0.50" {
		t.Fatalf("untrusted peer spoofed client IP: %q", got)
	}
}

func TestLegacyPasswordMigratesOnLogin(t *testing.T) {
	tmp := t.TempDir()
	authPathOverride = filepath.Join(tmp, "auth.json")
	t.Cleanup(func() { authPathOverride = "" })
	legacy := panelAuthConfig{
		Enabled:       true,
		Username:      "admin",
		PasswordSalt:  "legacy-salt",
		PasswordHash:  derivePasswordHash("secret123", "legacy-salt"),
		SessionSecret: "session-secret",
	}
	raw, _ := json.MarshalIndent(legacy, "", "  ")
	if err := os.WriteFile(authPathOverride, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]string{"username": "admin", "password": "secret123"})
	rec := httptest.NewRecorder()
	handleAuthLogin(rec, httptest.NewRequest(http.MethodPost, "/api/mam/auth/login", bytes.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("legacy login failed: %d %s", rec.Code, rec.Body.String())
	}
	migratedBytes, err := os.ReadFile(authPathOverride)
	if err != nil {
		t.Fatal(err)
	}
	var migrated panelAuthConfig
	if err := json.Unmarshal(migratedBytes, &migrated); err != nil {
		t.Fatal(err)
	}
	if migrated.KDF != authKDFPBKDF2 || migrated.KDFIterations != authPBKDF2Iter || !verifyPanelPassword(migrated, "secret123") {
		t.Fatalf("legacy hash was not migrated to PBKDF2: kdf=%q iterations=%d", migrated.KDF, migrated.KDFIterations)
	}
}
