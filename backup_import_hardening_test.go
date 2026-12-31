package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func tarEntries(t *testing.T, entries [][3]any) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, e := range entries {
		name, content, mode := e[0].(string), e[1].(string), e[2].(int64)
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: mode, Size: int64(len(content)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return &buf
}

func TestBackupExportExcludesSecrets(t *testing.T) {
	secrets := []string{
		"/etc/mam/cf-tunnel.json", "/etc/mam/router-adapter.json",
		"/etc/mam/external-access.json", "/etc/mam/ros.json",
		"/etc/mam/manual-nodes.json", "/etc/mam/certs/site.pem",
		"/etc/mam/certs/site.key", "/etc/mihomo/config.yaml",
		"/etc/mihomo/inbounds-state.json", "/etc/mihomo/wireguard-state.json",
		"/etc/mihomo/ecmp-state.json", "/etc/mihomo/mcp-state.json",
		"/etc/mihomo/providers/sub.yaml", "/etc/sing-box/config.json",
		"/etc/wireguard/wg0.conf", "/etc/wireguard/wg1.conf",
		"/etc/mam/auth.json", "/etc/mam/.bootstrap-token",
	}
	for _, p := range secrets {
		if !shouldSkipBackupFile(p, filepath.Base(p)) {
			t.Errorf("export must exclude secret file %s", p)
		}
	}
	keep := []string{
		"/etc/mihomo/rules-state.json", "/etc/mihomo/node-policy.json",
		"/etc/mam/device-groups.json", "/etc/mam/certs/site.crt",
		"/etc/mosdns/config.yaml", "/etc/mosdns/rules/hosts.txt",
	}
	for _, p := range keep {
		if shouldSkipBackupFile(p, filepath.Base(p)) {
			t.Errorf("export must keep non-secret file %s", p)
		}
	}
	// Local snapshot keeps secrets for rollback, never auth/mcp.
	if shouldSkipBackupFileMode("/etc/mihomo/config.yaml", "config.yaml", true) {
		t.Error("local snapshot must keep config.yaml")
	}
	if !shouldSkipBackupFileMode("/etc/mam/auth.json", "auth.json", true) {
		t.Error("local snapshot must never carry auth.json")
	}
}

// A secure export built from a fixture tree must not contain sample
// credential strings anywhere in the decompressed archive, while
// non-secret config round-trips through import intact.
func TestBackupExportNoPlaintextCredentialsAndRestore(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const sampleSecret = "SAMPLE-SECRET-9f8e7d6c"
	write("etc/mam/cf-tunnel.json", `{"enabled":true,"token":"`+sampleSecret+`"}`)
	write("etc/mam/router-adapter.json", `{"type":"routeros","password":"`+sampleSecret+`"}`)
	write("etc/mihomo/config.yaml", "secret: "+sampleSecret+"\nproxy-providers:\n  sub:\n    url: https://example.com/sub?token="+sampleSecret+"\n")
	write("etc/wireguard/wg0.conf", "[Interface]\nPrivateKey = "+sampleSecret+"\n")
	write("etc/mam/certs/site.key", "-----BEGIN PRIVATE KEY-----\n"+sampleSecret+"\n-----END PRIVATE KEY-----\n")
	write("etc/mam/certs/site.crt", "-----BEGIN CERTIFICATE-----\nMIIB\n-----END CERTIFICATE-----\n")
	write("etc/mihomo/rules-state.json", `{"items":[{"id":"x","url":"https://example.com/r.mrs?token=`+sampleSecret+`"}]}`)
	write("etc/mam/device-groups.json", `{"groups":[]}`)
	write("etc/mosdns/config.yaml", "log:\n  level: info\n")

	sources := []string{
		filepath.Join(root, "etc/mam"),
		filepath.Join(root, "etc/mihomo"),
		filepath.Join(root, "etc/wireguard"),
		filepath.Join(root, "etc/mosdns"),
	}
	var buf bytes.Buffer
	res, err := writeBackupArchiveFromSources(&buf, sources, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Excluded) == 0 {
		t.Fatal("expected excluded secret files to be reported")
	}
	gz, err := gzip.NewReader(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(gz)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte(sampleSecret)) {
		t.Fatal("export archive contains plaintext sample credential")
	}
	if !bytes.Contains(raw, []byte("secrets_excluded")) || !bytes.Contains(raw, []byte("excluded_files")) {
		t.Fatal("manifest must carry secrets_excluded/excluded_files warning fields")
	}

	// Restore the export: non-secret files land, secrets do not.
	dst := t.TempDir()
	gz2, err := gzip.NewReader(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	ex, err := extractConfigSnapshotDetailed(gz2, dst)
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"etc/mam/device-groups.json", "etc/mosdns/config.yaml", "etc/mam/certs/site.crt", "etc/mihomo/rules-state.json"} {
		if _, err := os.Stat(filepath.Join(dst, rel)); err != nil {
			t.Errorf("legit file %s not restored: %v (skipped=%v)", rel, err, ex.Skipped)
		}
	}
	for _, rel := range []string{"etc/mam/cf-tunnel.json", "etc/mihomo/config.yaml", "etc/wireguard/wg0.conf"} {
		if _, err := os.Stat(filepath.Join(dst, rel)); !os.IsNotExist(err) {
			t.Errorf("secret file %s must not be in export/restore", rel)
		}
	}
	if len(ex.Recognized) != 1 {
		t.Errorf("manifest should be recognized, got %v", ex.Recognized)
	}
}

func TestImportRejectsMaliciousContent(t *testing.T) {
	buf := tarEntries(t, [][3]any{
		{"etc/sing-box/config.json", `{"inbounds":[{"type":"mixed","listen":"0.0.0.0","listen_port":1080}]}`, int64(0o600)},
		{"etc/mihomo/config.yaml", "mixed-port: 7890\nallow-lan: true\n", int64(0o600)},
		{"etc/mam/external-access.json", `{"port_forwards":[{"id":"x","enabled":true,"protocol":"tcp","listen_port":8080,"target_ip":"127.0.0.1","target_port":80}]}`, int64(0o600)},
		{"etc/mam/anything.json", `{"evil":true}`, int64(0o600)},
		{"etc/mihomo/inbounds-state.json", `{"items":[{"name":"open","protocol":"mixed","listen":"0.0.0.0","port":1080,"enabled":true}]}`, int64(0o600)},
		{"etc/mam/quic-block.json", `{"enabled":true}`, int64(0o600)},
	})
	dst := t.TempDir()
	res, err := extractConfigSnapshotDetailed(buf, dst)
	if err != nil {
		t.Fatal(err)
	}
	if res.Restored != 1 || res.SkippedTotal != 5 {
		t.Fatalf("restored=%d skipped=%d (%v), want 1/5", res.Restored, res.SkippedTotal, res.Skipped)
	}
	for _, rel := range []string{"etc/sing-box/config.json", "etc/mihomo/config.yaml", "etc/mam/external-access.json", "etc/mam/anything.json", "etc/mihomo/inbounds-state.json"} {
		if _, err := os.Stat(filepath.Join(dst, rel)); !os.IsNotExist(err) {
			t.Errorf("malicious %s was written", rel)
		}
	}
}

func TestImportAcceptsLegitFiles(t *testing.T) {
	buf := tarEntries(t, [][3]any{
		{"mam-backup-manifest.json", `{"product":"m@m Gateway","secrets_excluded":true}`, int64(0o600)},
		{"etc/wireguard/wg0.conf", "[Interface]\nPrivateKey = abc\nAddress = 10.66.66.1/24\n", int64(0o600)},
		{"etc/wireguard/wg1.conf", "[Interface]\nPrivateKey = def\nAddress = 10.66.67.1/24\n", int64(0o600)},
		{"etc/mam/certs/site.crt", "-----BEGIN CERTIFICATE-----\nMIIB\n-----END CERTIFICATE-----\n", int64(0o644)},
		{"etc/mosdns/config.yaml", "log:\n  level: info\n", int64(0o644)},
		{"etc/mosdns/extra.yaml", "plugins: []\n", int64(0o644)},
		{"etc/mosdns/rules/hosts.txt", "example.com 1.2.3.4\n", int64(0o644)},
		{"etc/mihomo/config.yaml", "mixed-port: 7890\nallow-lan: true\nauthentication:\n  - \"user:pass1234\"\nexternal-controller: 127.0.0.1:9090\nsecret: abc\n", int64(0o600)},
		{"etc/sing-box/config.json", `{"inbounds":[{"type":"mixed","listen":"127.0.0.1","listen_port":7890},{"type":"tun","tag":"tun-in"}],"experimental":{"clash_api":{"external_controller":"127.0.0.1:9090","secret":"x"}}}`, int64(0o600)},
		{"etc/mam/external-access.json", `{"port_forwards":[{"id":"x","enabled":true,"protocol":"tcp","listen_port":8080,"target_ip":"192.168.0.10","target_port":80}],"reverse_rules":[],"ddns":[],"certificates":[]}`, int64(0o600)},
		{"etc/mihomo/inbounds-state.json", `{"items":[{"name":"home","protocol":"mixed","listen":"0.0.0.0","port":10447,"username":"u","secret":"longsecret","enabled":true}]}`, int64(0o600)},
	})
	dst := t.TempDir()
	res, err := extractConfigSnapshotDetailed(buf, dst)
	if err != nil {
		t.Fatal(err)
	}
	if res.SkippedTotal != 0 {
		t.Fatalf("legit files skipped: %v", res.Skipped)
	}
	if res.Restored != 10 || len(res.Recognized) != 1 {
		t.Fatalf("restored=%d recognized=%v, want 10/[manifest]", res.Restored, res.Recognized)
	}
}

func TestImportDuplicatesSkippedCapModeAndSymlinkParent(t *testing.T) {
	entries := [][3]any{
		{"etc/mam/quic-block.json", `{"enabled":false}`, int64(0o644)},
		{"etc/mam/quic-block.json", `{"enabled":true}`, int64(0o755)},
	}
	for i := 0; i < 150; i++ {
		entries = append(entries, [3]any{fmt.Sprintf("etc/mam/evil-%d.json", i), `{}`, int64(0o600)})
	}
	dst := t.TempDir()
	res, err := extractConfigSnapshotDetailed(tarEntries(t, entries), dst)
	if err != nil {
		t.Fatal(err)
	}
	if res.Restored != 1 || res.Duplicates != 1 {
		t.Fatalf("restored=%d duplicates=%d, want 1/1", res.Restored, res.Duplicates)
	}
	if res.SkippedTotal != 150 || len(res.Skipped) != maxSkippedListed {
		t.Fatalf("skipped total=%d listed=%d, want 150/%d", res.SkippedTotal, len(res.Skipped), maxSkippedListed)
	}
	fi, err := os.Stat(filepath.Join(dst, "etc/mam/quic-block.json"))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm()&0o111 == 0 {
		t.Fatalf("exec bits not preserved, mode=%o", fi.Mode().Perm())
	}
	b, _ := os.ReadFile(filepath.Join(dst, "etc/mam/quic-block.json"))
	if !strings.Contains(string(b), "true") {
		t.Fatal("duplicate entry: last should win")
	}

	// Symlink parent must be rejected.
	dst2 := t.TempDir()
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dst2, "etc"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dst2, "etc/mam")); err != nil {
		t.Fatal(err)
	}
	buf := tarEntries(t, [][3]any{{"etc/mam/quic-block.json", `{"enabled":true}`, int64(0o600)}})
	if _, err := extractConfigSnapshotDetailed(buf, dst2); err == nil {
		t.Fatal("symlink parent chain must be rejected")
	}
	if _, err := os.Stat(filepath.Join(outside, "quic-block.json")); !os.IsNotExist(err) {
		t.Fatal("file escaped through symlink parent")
	}
}

func TestSnapshotFileNameUnique(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		n := snapshotFileName("pre-import")
		if seen[n] {
			t.Fatalf("duplicate snapshot name %s", n)
		}
		seen[n] = true
		if !isValidSnapshotName(n) {
			t.Fatalf("invalid snapshot name %s", n)
		}
	}
}

func authSetupRequest(t *testing.T, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	b, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/api/mam/auth/setup", bytes.NewReader(b))
	req.RemoteAddr = "192.168.0.99:12345"
	rec := httptest.NewRecorder()
	handleAuthSetup(rec, req)
	return rec
}

func TestBootstrapEnvTokenOneTime(t *testing.T) {
	dir := t.TempDir()
	authMu.Lock()
	oldOverride, oldConsumed := authPathOverride, bootstrapEnvConsumed
	authPathOverride = filepath.Join(dir, "auth.json")
	bootstrapEnvConsumed = false
	authFails = map[string]*authFailRecord{}
	authMu.Unlock()
	defer func() {
		authMu.Lock()
		authPathOverride, bootstrapEnvConsumed = oldOverride, oldConsumed
		authFails = map[string]*authFailRecord{}
		authMu.Unlock()
	}()
	t.Setenv("MAM_BOOTSTRAP_TOKEN", "env-bootstrap-token-123")

	// First setup with env bootstrap succeeds and consumes it.
	rec := authSetupRequest(t, map[string]any{"password": "password-123", "bootstrap_token": "env-bootstrap-token-123"})
	if rec.Code != 200 {
		t.Fatalf("first setup = %d %s", rec.Code, rec.Body.String())
	}
	if os.Getenv("MAM_BOOTSTRAP_TOKEN") != "" {
		t.Fatal("env bootstrap token should be unset after use")
	}
	// Disable auth on disk, then try to reuse the same env token: must fail.
	authMu.Lock()
	cfg := loadAuthConfigLocked()
	cfg.Enabled = false
	if err := saveAuthConfigLocked(cfg); err != nil {
		t.Fatal(err)
	}
	authMu.Unlock()
	// Even if the operator re-exports the same value, process-level
	// consumption marker must keep it burned.
	t.Setenv("MAM_BOOTSTRAP_TOKEN", "env-bootstrap-token-123")
	rec = authSetupRequest(t, map[string]any{"password": "password-456", "bootstrap_token": "env-bootstrap-token-123"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("bootstrap reuse = %d %s, want 403", rec.Code, rec.Body.String())
	}
	// Old password still works (legit path unaffected).
	rec = authSetupRequest(t, map[string]any{"password": "password-456", "old_password": "password-123"})
	if rec.Code != 200 {
		t.Fatalf("old-password setup = %d %s", rec.Code, rec.Body.String())
	}
}

func TestBootstrapConsumedWhenGivenWithOldPassword(t *testing.T) {
	dir := t.TempDir()
	authMu.Lock()
	oldOverride, oldConsumed := authPathOverride, bootstrapEnvConsumed
	authPathOverride = filepath.Join(dir, "auth.json")
	bootstrapEnvConsumed = false
	authFails = map[string]*authFailRecord{}
	// Pre-seed a disabled config with a known password.
	salt, hash, kdf, iter := newPasswordCredentials("old-password-1")
	seed := panelAuthConfig{Enabled: false, Username: "admin", PasswordSalt: salt, PasswordHash: hash, SessionSecret: randomHex(16), KDF: kdf, KDFIterations: iter}
	if err := saveAuthConfigLocked(seed); err != nil {
		t.Fatal(err)
	}
	authMu.Unlock()
	defer func() {
		authMu.Lock()
		authPathOverride, bootstrapEnvConsumed = oldOverride, oldConsumed
		authFails = map[string]*authFailRecord{}
		authMu.Unlock()
	}()
	t.Setenv("MAM_BOOTSTRAP_TOKEN", "env-bootstrap-token-xyz")

	rec := authSetupRequest(t, map[string]any{
		"password": "new-password-1", "old_password": "old-password-1",
		"bootstrap_token": "env-bootstrap-token-xyz",
	})
	if rec.Code != 200 {
		t.Fatalf("setup = %d %s", rec.Code, rec.Body.String())
	}
	// Disable again and try bootstrap alone: must be burned.
	authMu.Lock()
	cfg := loadAuthConfigLocked()
	cfg.Enabled = false
	_ = saveAuthConfigLocked(cfg)
	authMu.Unlock()
	t.Setenv("MAM_BOOTSTRAP_TOKEN", "env-bootstrap-token-xyz")
	rec = authSetupRequest(t, map[string]any{"password": "new-password-2", "bootstrap_token": "env-bootstrap-token-xyz"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("bootstrap after old+bootstrap setup = %d, want 403", rec.Code)
	}
}

func TestLogin429RetryAfterAndAuthFailsCleanup(t *testing.T) {
	authMu.Lock()
	oldFails := authFails
	authFails = map[string]*authFailRecord{
		"192.168.0.77": {Count: authMaxFailCount, Until: time.Now().Add(5 * time.Minute)},
		"192.168.0.78": {Count: 3, Until: time.Now().Add(-time.Minute)}, // expired
	}
	authMu.Unlock()
	defer func() {
		authMu.Lock()
		authFails = oldFails
		authMu.Unlock()
	}()

	req := httptest.NewRequest(http.MethodPost, "/api/mam/auth/login", strings.NewReader(`{"username":"admin","password":"x"}`))
	req.RemoteAddr = "192.168.0.77:12345"
	rec := httptest.NewRecorder()
	handleAuthLogin(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("login = %d, want 429", rec.Code)
	}
	ra := rec.Header().Get("Retry-After")
	if ra == "" {
		t.Fatal("429 must carry Retry-After header")
	}
	var secs int
	if _, err := fmt.Sscanf(ra, "%d", &secs); err != nil || secs <= 0 || secs > 600 {
		t.Fatalf("Retry-After = %q, want 1..600", ra)
	}
	// Expired record for another IP is pruned on check.
	authMu.Lock()
	_ = checkAuthRateLimitLocked("192.168.0.78")
	_, stillThere := authFails["192.168.0.78"]
	authMu.Unlock()
	if stillThere {
		t.Fatal("expired authFails entry should be cleaned up")
	}
}
