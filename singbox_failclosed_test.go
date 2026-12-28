package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseProviderProxiesRejectsBlockYAML(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "providers"), 0o755); err != nil {
		t.Fatal(err)
	}
	body := "proxies:\n  - name: node1\n    type: trojan\n    server: example.com\n    port: 443\n"
	if err := os.WriteFile(filepath.Join(dir, "providers", "p.yaml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := parseProviderProxies(dir, []string{"p"}); err == nil || !strings.Contains(err.Error(), "块式 YAML") {
		t.Fatalf("block YAML must be rejected, got %v", err)
	}
}

func TestParseProviderProxiesRejectsMissingAndEmpty(t *testing.T) {
	dir := t.TempDir()
	if _, _, err := parseProviderProxies(dir, []string{"missing"}); err == nil {
		t.Fatal("missing provider cache must fail")
	}
	if err := os.MkdirAll(filepath.Join(dir, "providers"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "providers", "empty.yaml"), []byte("proxies:\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := parseProviderProxies(dir, []string{"empty"}); err == nil {
		t.Fatal("empty provider must fail closed")
	}
}

func TestParseProviderProxiesAcceptsInlineJSON(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "providers"), 0o755); err != nil {
		t.Fatal(err)
	}
	body := "proxies:\n  - {\"name\":\"n1\",\"type\":\"trojan\",\"server\":\"example.com\",\"port\":443,\"password\":\"secret\"}\n"
	if err := os.WriteFile(filepath.Join(dir, "providers", "p.yaml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	byProv, all, err := parseProviderProxies(dir, []string{"p"})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 || len(byProv["p"]) != 1 {
		t.Fatalf("all=%d byProv=%d, want 1/1", len(all), len(byProv["p"]))
	}
}

func writeSingBoxFixture(t *testing.T, nodeJSON string, groupBody string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "providers"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "providers", "p.yaml"), []byte("proxies:\n  - "+nodeJSON+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := `mixed-port: 7890
proxy-providers:
  p:
    type: http
    url: https://example.com/sub.yaml
    path: ./providers/p.yaml
proxy-groups:
  - name: "🚀 默认代理"
    type: select
` + groupBody + `
rules:
  - MATCH,🚀 默认代理
`
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	oldMihomo, oldCustom, oldState := *mihomoCfgPath, *customDir, *rulesStatePath
	*mihomoCfgPath = filepath.Join(dir, "config.yaml")
	*customDir = filepath.Join(dir, "rules")
	*rulesStatePath = filepath.Join(dir, "rules-state.json")
	t.Cleanup(func() {
		*mihomoCfgPath, *customDir, *rulesStatePath = oldMihomo, oldCustom, oldState
	})
}

func TestCompileSingBoxConfigFailsClosed(t *testing.T) {
	validNode := `{"name":"n1","type":"trojan","server":"example.com","port":443,"password":"secret"}`

	writeSingBoxFixture(t, validNode, "    use: [p]")
	if _, _, err := compileSingBoxConfig(); err != nil {
		t.Fatalf("valid fixture should compile, got %v", err)
	}

	writeSingBoxFixture(t, `{"name":"n1","type":"unsupported-protocol","server":"example.com","port":443}`, "    use: [p]")
	if _, _, err := compileSingBoxConfig(); err == nil || !strings.Contains(err.Error(), "无法转换") {
		t.Fatalf("unsupported node must fail closed, got %v", err)
	}

	writeSingBoxFixture(t, validNode, "")
	if _, _, err := compileSingBoxConfig(); err == nil || !strings.Contains(err.Error(), "没有可用节点") {
		t.Fatalf("empty group must fail closed, got %v", err)
	}
}
