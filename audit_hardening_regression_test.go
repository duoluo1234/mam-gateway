package main

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAuthSetupRequiresOldPasswordWhenAuthDisabled(t *testing.T) {
	tmp := t.TempDir()
	authPathOverride = filepath.Join(tmp, "auth.json")
	t.Cleanup(func() {
		authPathOverride = ""
		authMu.Lock()
		authFails = map[string]*authFailRecord{}
		authMu.Unlock()
	})

	salt, hash, kdf, iter := newPasswordCredentials("OldSecret123")
	cfg := panelAuthConfig{
		Enabled:       false,
		Username:      "admin",
		PasswordSalt:  salt,
		PasswordHash:  hash,
		SessionSecret: randomHex(32),
		KDF:           kdf,
		KDFIterations: iter,
	}
	authMu.Lock()
	if err := saveAuthConfigLocked(cfg); err != nil {
		authMu.Unlock()
		t.Fatalf("saveAuthConfigLocked: %v", err)
	}
	authMu.Unlock()

	// Attacker tries to re-enable auth with a new password without old_password or bootstrap_token
	req := httptest.NewRequest(http.MethodPost, "/api/mam/auth/setup", strings.NewReader(`{"username":"admin","password":"AttackerPass999"}`))
	req.RemoteAddr = "192.168.0.99:12345"
	rr := httptest.NewRecorder()
	handleAuthSetup(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when resetting password while auth disabled without old password, got %d: %s", rr.Code, rr.Body.String())
	}

	// Legitimate admin provides old_password -> succeeds
	req2 := httptest.NewRequest(http.MethodPost, "/api/mam/auth/setup", strings.NewReader(`{"username":"admin","old_password":"OldSecret123","password":"NewSecret456"}`))
	req2.RemoteAddr = "192.168.0.99:12346"
	rr2 := httptest.NewRecorder()
	handleAuthSetup(rr2, req2)
	if rr2.Code != http.StatusOK {
		t.Fatalf("expected 200 with valid old_password, got %d: %s", rr2.Code, rr2.Body.String())
	}
}

func TestWireGuardServerConfigSanitizesPrivateKey(t *testing.T) {
	st := WGState{
		Enabled:    true,
		Interface:  "wg0",
		Port:       55557,
		Subnet:     "10.66.66.1/24",
		MTU:        1420,
		PrivateKey: "fakekey\nPostUp = /bin/sh -c id",
	}
	conf, err := buildWGServerConfig(st, "eth0")
	if err != nil {
		t.Fatalf("buildWGServerConfig: %v", err)
	}
	if strings.Contains(conf, "\nPostUp = /bin/sh") {
		t.Fatalf("newline injection in WG server PrivateKey was not sanitized:\n%s", conf)
	}
}

func TestSnapshotExtractRejectsMaliciousWireGuardStateJSON(t *testing.T) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	payload := []byte(`{"enabled":true,"private_key":"abc\nPostUp = id","subnet":"10.66.66.1/24"}`)
	hdr := &tar.Header{
		Name:     "etc/mihomo/wireguard-state.json",
		Mode:     0o600,
		Size:     int64(len(payload)),
		Typeflag: tar.TypeReg,
	}
	if err := tw.WriteHeader(hdr); err != nil {
		t.Fatalf("WriteHeader: %v", err)
	}
	if _, err := tw.Write(payload); err != nil {
		t.Fatalf("Write: %v", err)
	}
	_ = tw.Close()

	dst := t.TempDir()
	restored, err := extractConfigSnapshot(&buf, dst)
	if err != nil {
		t.Fatalf("extractConfigSnapshot: %v", err)
	}
	if restored != 0 {
		t.Fatalf("expected malicious wireguard-state.json to be skipped, restored=%d", restored)
	}
	if _, statErr := os.Stat(filepath.Join(dst, "etc/mihomo/wireguard-state.json")); !os.IsNotExist(statErr) {
		t.Fatalf("malicious wireguard-state.json should not be written to disk")
	}
}

func TestReplaceRulesSectionPreservesTrailingSections(t *testing.T) {
	orig := `mixed-port: 7890
proxy-groups:
  - name: "🚀 默认代理"
    type: select
    proxies:
      - DIRECT
  - name: "🐟 漏网之鱼"
    type: select
    proxies:
      - "🚀 默认代理"

rule-providers:
  old:
    type: file

rules:
  - MATCH,🐟 漏网之鱼

tunnels:
  - tcp/udp,127.0.0.1:6553,114.114.114.114:53,DIRECT
`
	st := defaultRulesState()
	out, err := replaceRulesSectionInConfig(orig, st)
	if err != nil {
		t.Fatalf("replaceRulesSectionInConfig: %v", err)
	}
	if !strings.Contains(out, "\ntunnels:\n  - tcp/udp,127.0.0.1:6553,114.114.114.114:53,DIRECT") {
		t.Fatalf("trailing top-level tunnels section was truncated:\n%s", out)
	}
}

func TestSyncECMPPreservesUserStaticProxies(t *testing.T) {
	orig := `mixed-port: 7890

proxies:
  - {name: "my-static-node", type: ss, server: 1.2.3.4, port: 443, cipher: aes-256-gcm, password: secret}

proxy-groups:
  - name: "🚀 默认代理"
    type: select
    proxies:
      - "my-static-node"
`
	st := ECMPState{
		Items: []ECMPItem{
			{
				ID:            "ecmp-1",
				Name:          "ecmp-hk",
				Group:         "🚀 默认代理",
				Enabled:       true,
				LocalPort:     18080,
				ProxyTemplate: map[string]any{"type": "vless", "uuid": "00000000-0000-0000-0000-000000000000"},
			},
		},
	}
	out := syncECMPToMihomoConfig(orig, st)
	if !strings.Contains(out, `"my-static-node"`) {
		t.Fatalf("user static proxy was deleted by syncECMPToMihomoConfig:\n%s", out)
	}
	if strings.Count(out, "\nproxies:\n") != 1 {
		t.Fatalf("expected exactly one top-level proxies: key, got:\n%s", out)
	}
	if !strings.Contains(out, `"ecmp-hk"`) {
		t.Fatalf("managed ECMP proxy missing:\n%s", out)
	}
}

func TestLoadRulesStateRespectsEmptyAndPreservesCorrupt(t *testing.T) {
	tmp := t.TempDir()
	p := filepath.Join(tmp, "rules-state.json")
	origPath := *rulesStatePath
	*rulesStatePath = p
	defer func() { *rulesStatePath = origPath }()

	// 1. User explicitly cleared all rules -> must remain empty, not resurrect 32 defaults
	emptyBytes, _ := json.Marshal(RulesState{Items: []RuleItem{}})
	if err := os.WriteFile(p, emptyBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	got := loadRulesState()
	if len(got.Items) != 0 {
		t.Fatalf("expected empty rules state to stay empty, got %d items", len(got.Items))
	}

	// 2. Corrupt JSON -> must preserve .corrupt backup and not silently overwrite original
	corruptRaw := []byte("{broken json")
	if err := os.WriteFile(p, corruptRaw, 0o600); err != nil {
		t.Fatal(err)
	}
	_ = loadRulesState()
	if _, err := os.Stat(p + ".corrupt"); err != nil {
		t.Fatalf("expected .corrupt backup to be preserved: %v", err)
	}
	stillRaw, _ := os.ReadFile(p)
	if string(stillRaw) != string(corruptRaw) {
		t.Fatalf("corrupt rules-state.json should not be silently overwritten")
	}
}

func TestHasCFAutoDirectProviderDefIgnoresComments(t *testing.T) {
	cfgWithCommentOnly := "# cf-auto-direct: comment mention\nrule-providers: { }\nrules:\n  - MATCH,DIRECT\n"
	if hasCFAutoDirectProviderDef(cfgWithCommentOnly) {
		t.Fatal("comment mentioning cf-auto-direct: must not be treated as a real provider definition")
	}
	cfgReal := "rule-providers:\r\n  cf-auto-direct:\r\n    type: file\r\n"
	if !hasCFAutoDirectProviderDef(cfgReal) {
		t.Fatal("real cf-auto-direct provider under rule-providers must be detected (including CRLF)")
	}
}

func TestExternalAccessRevisionIgnoresDaysLeftDrift(t *testing.T) {
	st1 := ExternalAccessState{
		Certificates: []ManagedCertificate{{ID: "c1", Domains: []string{"a.example.com"}, DaysLeft: 60}},
	}
	st2 := ExternalAccessState{
		Certificates: []ManagedCertificate{{ID: "c1", Domains: []string{"a.example.com"}, DaysLeft: 59}},
	}
	if externalAccessRevision(st1) != externalAccessRevision(st2) {
		t.Fatal("DaysLeft drift should not change externalAccessRevision")
	}
}

func TestReplaceRulesSectionNoDuplicateRulesKeyWhenSectionBetween(t *testing.T) {
	orig := `mixed-port: 7890
proxy-groups:
  - name: "🚀 默认代理"
    type: select
    proxies:
      - DIRECT
  - name: "🐟 漏网之鱼"
    type: select
    proxies:
      - "🚀 默认代理"

rule-providers:
  old:
    type: file

tunnels:
  - tcp/udp,127.0.0.1:6553,114.114.114.114:53,DIRECT

rules:
  - MATCH,🐟 漏网之鱼
`
	out, err := replaceRulesSectionInConfig(orig, defaultRulesState())
	if err != nil {
		t.Fatalf("replaceRulesSectionInConfig: %v", err)
	}
	if strings.Count(out, "\nrules:\n") != 1 {
		t.Fatalf("expected exactly one rules: key, got:\n%s", out)
	}
	if !strings.Contains(out, "\ntunnels:\n  - tcp/udp,127.0.0.1:6553,114.114.114.114:53,DIRECT") {
		t.Fatalf("custom tunnels section between rule-providers and rules was lost:\n%s", out)
	}
}

func TestAuthBootstrapTokenOneTimeAndNotAutoCreatedWhenDisabled(t *testing.T) {
	tmp := t.TempDir()
	authPathOverride = filepath.Join(tmp, "auth.json")
	t.Cleanup(func() {
		authPathOverride = ""
		authMu.Lock()
		authFails = map[string]*authFailRecord{}
		authMu.Unlock()
	})

	salt, hash, kdf, iter := newPasswordCredentials("OldSecret123")
	cfg := panelAuthConfig{
		Enabled:       false,
		Username:      "admin",
		PasswordSalt:  salt,
		PasswordHash:  hash,
		SessionSecret: randomHex(32),
		KDF:           kdf,
		KDFIterations: iter,
	}
	authMu.Lock()
	_ = saveAuthConfigLocked(cfg)
	authMu.Unlock()

	// Unauthenticated probe with bogus bootstrap_token must NOT auto-create .bootstrap-token
	req := httptest.NewRequest(http.MethodPost, "/api/mam/auth/setup", strings.NewReader(`{"username":"admin","password":"Attacker999","bootstrap_token":"v2:bogus000000000000000000"}`))
	req.RemoteAddr = "192.168.0.77:10001"
	rr := httptest.NewRecorder()
	handleAuthSetup(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d", rr.Code)
	}
	if _, err := os.Stat(filepath.Join(tmp, ".bootstrap-token")); !os.IsNotExist(err) {
		t.Fatal("unauthenticated setup probe must not create .bootstrap-token")
	}

	// Place an existing bootstrap token, use it once -> succeeds AND deletes token file
	tok := "v2:11223344556677889900aabb"
	if err := os.WriteFile(filepath.Join(tmp, ".bootstrap-token"), []byte(tok+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	req2 := httptest.NewRequest(http.MethodPost, "/api/mam/auth/setup", strings.NewReader(`{"username":"admin","password":"ResetPass123","bootstrap_token":"`+tok+`"}`))
	req2.RemoteAddr = "192.168.0.78:10002"
	rr2 := httptest.NewRecorder()
	handleAuthSetup(rr2, req2)
	if rr2.Code != http.StatusOK {
		t.Fatalf("expected 200 with existing bootstrap token, got %d: %s", rr2.Code, rr2.Body.String())
	}
	if _, err := os.Stat(filepath.Join(tmp, ".bootstrap-token")); !os.IsNotExist(err) {
		t.Fatal("bootstrap token must be deleted immediately after one-time use")
	}
}

func TestAuthLoginMalformedJSONDoesNotConsumeRateLimit(t *testing.T) {
	tmp := t.TempDir()
	authPathOverride = filepath.Join(tmp, "auth.json")
	t.Cleanup(func() {
		authPathOverride = ""
		authMu.Lock()
		authFails = map[string]*authFailRecord{}
		authMu.Unlock()
	})
	salt, hash, kdf, iter := newPasswordCredentials("GoodPass123")
	authMu.Lock()
	_ = saveAuthConfigLocked(panelAuthConfig{
		Enabled: true, Username: "admin", PasswordSalt: salt, PasswordHash: hash,
		SessionSecret: randomHex(32), KDF: kdf, KDFIterations: iter,
	})
	authMu.Unlock()

	for i := 0; i < 10; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/mam/auth/login", strings.NewReader("{bad-json"))
		req.RemoteAddr = "192.168.0.88:20000"
		rr := httptest.NewRecorder()
		handleAuthLogin(rr, req)
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("malformed json #%d expected 400, got %d", i, rr.Code)
		}
	}
	reqOK := httptest.NewRequest(http.MethodPost, "/api/mam/auth/login", strings.NewReader(`{"username":"admin","password":"GoodPass123"}`))
	reqOK.RemoteAddr = "192.168.0.88:20001"
	rrOK := httptest.NewRecorder()
	handleAuthLogin(rrOK, reqOK)
	if rrOK.Code != http.StatusOK {
		t.Fatalf("valid login after malformed JSON should succeed (200), got %d: %s", rrOK.Code, rrOK.Body.String())
	}
}

func TestSyncECMPFlowProxiesAndCRLFNoDuplicateKey(t *testing.T) {
	orig := "mixed-port: 7890\r\nproxies: []\r\nproxy-groups:\r\n  - name: \"🚀 默认代理\"\r\n    type: select\r\n    proxies:\r\n      - DIRECT\r\n"
	st := ECMPState{
		Items: []ECMPItem{{
			ID: "e1", Name: "ecmp-1", Group: "🚀 默认代理", Enabled: true, LocalPort: 18081,
			ProxyTemplate: map[string]any{"type": "vless", "uuid": "00000000-0000-0000-0000-000000000000"},
		}},
	}
	out := syncECMPToMihomoConfig(orig, st)
	if strings.Count(out, "\nproxies:") != 1 {
		t.Fatalf("expected exactly one top-level proxies: key on flow+CRLF config, got:\n%s", out)
	}
}

func TestHasCFAutoDirectProviderDefQuotedAndInline(t *testing.T) {
	if !hasCFAutoDirectProviderDef("rule-providers:\n  \"cf-auto-direct\": {type: file, behavior: domain}\n") {
		t.Fatal("quoted inline cf-auto-direct provider must be detected")
	}
	if hasCFAutoDirectRuleLine("rules:\n  # - RULE-SET,cf-auto-direct,DIRECT\n  - MATCH,DIRECT\n") {
		t.Fatal("commented RULE-SET line must not count as active rule")
	}
}

func TestLegacyEmptyMixedInboundClampedToLoopback(t *testing.T) {
	tmp := t.TempDir()
	origInb := *inboundsStatePath
	*inboundsStatePath = filepath.Join(tmp, "inbounds-state.json")
	t.Cleanup(func() { *inboundsStatePath = origInb })

	st := InboundsState{
		Items: []InboundItem{{
			ID: "legacy-mixed", Name: "open", Protocol: "mixed", Listen: "0.0.0.0", Port: 10888, Enabled: true,
		}},
	}
	yml := buildMihomoListenersYAML(st)
	// 真解析（含重复键检测）：旧断言只 Contains，漏掉了 type:/listen: 重复键回归
	doc := mustParseYAML(t, yml)
	listeners := yamlList(t, doc["listeners"], "listeners")
	if len(listeners) != 1 {
		t.Fatalf("expected 1 listener, got %d:\n%s", len(listeners), yml)
	}
	l0 := yamlMap(t, listeners[0], "listener")
	if l0["type"] != "mixed" || l0["listen"] != "127.0.0.1" {
		t.Fatalf("empty-cred mixed must be type=mixed listen=127.0.0.1, got %v:\n%s", l0, yml)
	}
	if _, hasUsers := l0["users"]; hasUsers {
		t.Fatalf("empty-cred mixed must not emit users:\n%s", yml)
	}
	if err := saveInboundsStateFile(st); err != nil {
		t.Fatal(err)
	}
	sb := buildSingBoxCustomInbounds()
	if len(sb) != 1 || sb[0]["listen"] != "127.0.0.1" {
		t.Fatalf("empty-cred mixed inbound must be clamped to 127.0.0.1 in sing-box config: %+v", sb)
	}
}

func TestSnapshotExtractWhitelistBlocksArbitraryFilesAndTracksCreated(t *testing.T) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	add := func(name, content string) {
		b := []byte(content)
		_ = tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(b)), Typeflag: tar.TypeReg})
		_, _ = tw.Write(b)
	}
	add("etc/mam/evil.sh", "#!/bin/sh\nid\n")
	add("etc/mam/quic-block.json", `{"enabled":true}`)
	_ = tw.Close()

	dst := t.TempDir()
	res, err := extractConfigSnapshotDetailed(&buf, dst)
	if err != nil {
		t.Fatalf("extractConfigSnapshotDetailed: %v", err)
	}
	if res.Restored != 1 || len(res.Created) != 1 || len(res.Skipped) != 1 || res.Skipped[0] != "etc/mam/evil.sh" {
		t.Fatalf("unexpected detailed extract result: %+v", res)
	}
	if _, err := os.Stat(filepath.Join(dst, "etc/mam/evil.sh")); !os.IsNotExist(err) {
		t.Fatal("arbitrary shell script etc/mam/evil.sh must be blocked by whitelist")
	}
}
