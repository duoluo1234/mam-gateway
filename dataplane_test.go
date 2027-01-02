package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestApplyDataPlaneToMihomoConfigRoundTrip(t *testing.T) {
	base := `mixed-port: 7890
allow-lan: false
mode: rule
tun:
  enable: true
  stack: system
  device: utun
  mtu: 9000
proxy-groups:
  - name: "🚀 默认代理"
    type: select
    proxies: [DIRECT]
`
	tpCfg := defaultDataPlaneConfig()
	tpCfg.Mode = "tproxy"
	tpCfg.TProxyPort = 7893
	tpCfg.RoutingMark = 255

	toTP := applyDataPlaneToMihomoConfig(base, tpCfg)
	if strings.Contains(toTP, "tproxy-port:") {
		t.Fatalf("top-level tproxy-port should not be written (handled via listeners):\n%s", toTP)
	}
	if !strings.Contains(toTP, "routing-mark: 255\n") {
		t.Fatalf("expected routing-mark in config:\n%s", toTP)
	}
	if !strings.Contains(toTP, "  enable: false\n") {
		t.Fatalf("expected tun.enable: false in config:\n%s", toTP)
	}

	// Idempotent re-apply must not duplicate keys
	toTP2 := applyDataPlaneToMihomoConfig(toTP, tpCfg)
	if strings.Count(toTP2, "routing-mark:") != 1 {
		t.Fatalf("duplicate routing-mark key detected:\n%s", toTP2)
	}

	// Switch back to TUN
	tunCfg := defaultDataPlaneConfig()
	tunCfg.Mode = "tun"
	back := applyDataPlaneToMihomoConfig(toTP2, tunCfg)
	if strings.Contains(back, "tproxy-port:") || strings.Contains(back, "routing-mark:") {
		t.Fatalf("tproxy keys should be stripped on TUN switch:\n%s", back)
	}
	if !strings.Contains(back, "  enable: true\n") {
		t.Fatalf("expected tun.enable: true restored:\n%s", back)
	}
}

func TestRenderTProxyNftRules(t *testing.T) {
	cfg := defaultDataPlaneConfig()
	cfg.Mode = "tproxy"
	rules := renderTProxyNftRules(cfg, 8080)

	mustHave := []string{
		"table inet mam_tproxy",
		"delete table inet mam_tproxy",
		"socket transparent 1 meta mark set 0x1 accept",
		"fib daddr type local return",
		"meta mark 0xff return",
		"th dport 53 return",
		"tcp dport { 22, 8080 } return",
		"tproxy ip to 127.0.0.1:7893 meta mark set 0x1 accept",
		"tproxy ip6 to [::1]:7894 meta mark set 0x1 accept",
		"chain input {",
		"meta mark 0x1 accept",
		"meta l4proto { tcp, udp } th dport { 7893, 7894 } drop",
	}
	for _, m := range mustHave {
		if !strings.Contains(rules, m) {
			t.Fatalf("missing %q in nft rules:\n%s", m, rules)
		}
	}
	if strings.Contains(rules, "hook output") {
		t.Fatalf("output hook must not hijack host-local daemons like mam-ecmp:\n%s", rules)
	}
	// Fake-IP 198.18.0.0/15 must NOT be in bypass_v4 (only UDP/443 QUIC block return is permitted)
	if idx := strings.Index(rules, "set bypass_v4"); idx >= 0 {
		end := strings.Index(rules[idx:], "}")
		if end > 0 && strings.Contains(rules[idx:idx+end], "198.18.") {
			t.Fatalf("Fake-IP range must not be in bypass_v4:\n%s", rules)
		}
	}
	// Disable IPv6 should omit ip6 tproxy rule
	cfg.EnableIPv6 = false
	rulesV4 := renderTProxyNftRules(cfg, 80)
	if strings.Contains(rulesV4, "tproxy ip6 to") {
		t.Fatalf("unexpected ip6 tproxy rule when EnableIPv6=false:\n%s", rulesV4)
	}
	if !strings.Contains(rulesV4, "tcp dport { 22, 80 } return") {
		t.Fatalf("expected panel port 80 protected:\n%s", rulesV4)
	}
}

func TestSaveLoadDataPlaneConfig(t *testing.T) {
	oldPath := dataPlaneStatePath
	dataPlaneStatePath = filepath.Join(t.TempDir(), "dataplane.json")
	t.Cleanup(func() { dataPlaneStatePath = oldPath })

	// Default when missing
	if got := loadDataPlaneConfig(); got.Mode != "tun" || got.TProxyPort != 7893 {
		t.Fatalf("unexpected default config: %+v", got)
	}

	cfg := defaultDataPlaneConfig()
	cfg.Mode = "tproxy"
	cfg.TProxyPort = 7895
	if err := saveDataPlaneConfig(cfg); err != nil {
		t.Fatalf("save failed: %v", err)
	}
	got := loadDataPlaneConfig()
	if got.Mode != "tproxy" || got.TProxyPort != 7895 || got.RoutingMark != 255 {
		t.Fatalf("loaded mismatch: %+v", got)
	}
}

func TestValidateTProxyPortConflicts(t *testing.T) {
	for _, bad := range []int{0, 80, 22, 53, 7874, 7890, 9090, 9099, 8080, 70000} {
		if err := validateTProxyPort(bad, 8080); err == nil {
			t.Fatalf("expected conflict/range error for port %d with panelPort=8080", bad)
		}
	}
	if err := validateTProxyPort(7893, 8080); err != nil {
		t.Fatalf("expected port 7893 valid, got: %v", err)
	}
}

func TestRenderIptablesTProxyCmds(t *testing.T) {
	cfg := defaultDataPlaneConfig()
	cfg.Mode = "tproxy"
	joined := ""
	for _, c := range renderIptablesTProxyCmds(cfg, 8080, false) {
		joined += strings.Join(c, " ") + "\n"
	}
	for _, want := range []string{"MAM_TPROXY", "MAM_DIVERT", "-m addrtype --dst-type LOCAL -j RETURN", "-m socket --transparent", "-j TPROXY --on-ip 127.0.0.1 --on-port 7893", "192.168.0.0/16", "--dport 53", "--dport 8080", "-I INPUT 1 -p tcp --dport 7893", "-I INPUT 1 -p udp --dport 7893"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("iptables cmds missing %q:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "-d 198.18.0.0/15 -j RETURN") {
		t.Fatalf("fake-ip TCP range must not be unconditionally bypassed:\n%s", joined)
	}
}
