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

func TestGitHubAssetDigestVerification(t *testing.T) {
	data := []byte("upstream-binary")
	sum := sha256.Sum256(data)
	good := hex.EncodeToString(sum[:])
	if got := githubAssetDigestSHA256("sha256:" + strings.ToUpper(good)); got != good {
		t.Fatalf("normalized digest = %q, want %q", got, good)
	}
	if got := githubAssetDigestSHA256(""); got != "" {
		t.Fatalf("empty digest normalized to %q", got)
	}
	if err := verifyGitHubAssetDigest("sha256:"+good, data); err != nil {
		t.Fatalf("valid digest rejected: %v", err)
	}
	if err := verifyGitHubAssetDigest("", data); err == nil {
		t.Fatal("missing upstream digest accepted")
	}
	if err := verifyGitHubAssetDigest("sha256:"+strings.Repeat("0", 64), data); err == nil {
		t.Fatal("mismatched upstream digest accepted")
	}
}

func TestAcmeScriptGitBlobDigest(t *testing.T) {
	if got := gitBlobSHA1(nil); got != "e69de29bb2d1d6434b8b29ae775ad8c2e48c5391" {
		t.Fatalf("empty blob digest = %q", got)
	}
	if got := gitBlobSHA1([]byte("hello\n")); got != "ce013625030ba8dba906f756967f9e9ca394464a" {
		t.Fatalf("hello blob digest = %q", got)
	}
	raw := []byte("#!/bin/sh\necho acme\n")
	response, err := json.Marshal(map[string]any{
		"sha":      gitBlobSHA1(raw),
		"size":     len(raw),
		"encoding": "base64",
		"content":  base64.StdEncoding.EncodeToString(raw) + "\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := decodeVerifiedAcmeFile(response)
	if err != nil {
		t.Fatalf("valid acme contents response rejected: %v", err)
	}
	if string(got) != string(raw) {
		t.Fatalf("decoded acme file = %q", string(got))
	}
	var tampered map[string]any
	if err := json.Unmarshal(response, &tampered); err != nil {
		t.Fatal(err)
	}
	tampered["sha"] = strings.Repeat("0", 40)
	badResponse, _ := json.Marshal(tampered)
	if _, err := decodeVerifiedAcmeFile(badResponse); err == nil {
		t.Fatal("tampered acme contents response accepted")
	}
}

func TestForwardAllowRules(t *testing.T) {
	rules := forwardAllowRules("eth0")
	if len(rules) != 6 {
		t.Fatalf("allow rule count = %d, want 6", len(rules))
	}
	seen := map[string]bool{}
	for _, rule := range rules {
		seen[strings.Join(rule, " ")] = true
	}
	for _, want := range []string{
		"-m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT",
		"-i eth0 -o eth0 -j ACCEPT",
		"-i eth0 -o utun -j ACCEPT",
		"-i utun -o eth0 -j ACCEPT",
		"-i wg0 -j ACCEPT",
		"-o wg0 -j ACCEPT",
	} {
		if !seen[want] {
			t.Fatalf("missing expected allow rule %q", want)
		}
	}
	unit := forwardPolicyUnit("/usr/local/bin/mam-panel")
	for _, want := range []string{
		"ExecStart=\"/usr/local/bin/mam-panel\" -harden-forward",
		"After=network-online.target",
		"WantedBy=multi-user.target",
	} {
		if !strings.Contains(unit, want) {
			t.Fatalf("unit missing %q", want)
		}
	}
}

func TestStateRevision(t *testing.T) {
	type sample struct {
		Name string `json:"name"`
		IDs  []int  `json:"ids"`
	}
	a := sample{Name: "gateway", IDs: []int{1, 2, 3}}
	a2 := sample{Name: "gateway", IDs: []int{1, 2, 3}}
	if stateRevision(a) != stateRevision(a2) {
		t.Fatal("state revision is not deterministic")
	}
	b := sample{Name: "gateway", IDs: []int{1, 2, 4}}
	if stateRevision(a) == stateRevision(b) {
		t.Fatal("different state produced the same revision")
	}
	if staleStateRevision(a, "") {
		t.Fatal("missing base revision should preserve legacy compatibility")
	}
	if staleStateRevision(a, stateRevision(a)) {
		t.Fatal("matching revision reported stale")
	}
	if !staleStateRevision(a, stateRevision(b)) {
		t.Fatal("mismatched revision not reported stale")
	}
	if !staleStateRevision(a, "short") {
		t.Fatal("malformed revision not reported stale")
	}
}

func TestEnvWithHome(t *testing.T) {
	env := envWithHome([]string{"PATH=/usr/bin", "HOME=/nonexistent"}, "/root")
	homes := 0
	for _, kv := range env {
		if strings.HasPrefix(kv, "HOME=") {
			homes++
			if kv != "HOME=/root" {
				t.Fatalf("HOME entry = %q", kv)
			}
		}
	}
	if homes != 1 {
		t.Fatalf("HOME entry count = %d, want 1", homes)
	}
	env = envWithHome([]string{"PATH=/usr/bin"}, "/root")
	found := false
	for _, kv := range env {
		if kv == "HOME=/root" {
			found = true
		}
	}
	if !found {
		t.Fatal("missing HOME was not added")
	}
}

func TestCustomKernelURLRequiresSHA256(t *testing.T) {
	for name, handler := range map[string]http.HandlerFunc{
		"mihomo":  handleKernelUpgrade,
		"singbox": handleSingBoxKernelUpgrade,
	} {
		t.Run(name, func(t *testing.T) {
			for _, payload := range []string{
				`{"url":"https://example.com/kernel.gz"}`,
				`{"url":"https://example.com/kernel.gz","sha256":"abc"}`,
			} {
				rec := httptest.NewRecorder()
				req := httptest.NewRequest(http.MethodPost, "/upgrade", strings.NewReader(payload))
				handler(rec, req)
				if rec.Code != http.StatusBadRequest {
					t.Fatalf("payload %s: status = %d, want 400 (body %s)", payload, rec.Code, rec.Body.String())
				}
			}
		})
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
