package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAnyTLSAndMuxRendering(t *testing.T) {
	tmp := t.TempDir()
	origInbPath := *inboundsStatePath
	*inboundsStatePath = filepath.Join(tmp, "inbounds-state.json")
	defer func() { *inboundsStatePath = origInbPath }()

	st := InboundsState{
		Items: []InboundItem{
			{
				ID:       "inb-any1",
				Name:     "回家-AnyTLS",
				Protocol: "anytls",
				Listen:   "::",
				Port:     10448,
				Secret:   "anytls-pass-123",
				SNI:      "home.example.com",
				CertPath: "/etc/mihomo/certs/inb-any1.crt",
				KeyPath:  "/etc/mihomo/certs/inb-any1.key",
				Enabled:  true,
			},
			{
				ID:         "inb-ss1",
				Name:       "回家-SS-Mux",
				Protocol:   "shadowsocks",
				Listen:     "0.0.0.0",
				Port:       10443,
				Cipher:     "aes-256-gcm",
				Secret:     "ss-pass-123",
				MuxEnabled: true,
				Enabled:    true,
			},
			{
				ID:         "inb-real1",
				Name:       "回家-REALITY-Mux",
				Protocol:   "vless-reality",
				Listen:     "::",
				Port:       55556,
				Secret:     "11111111-1111-4111-8111-111111111111",
				SNI:        "www.apple.com",
				Dest:       "www.apple.com:443",
				PrivateKey: "privkey",
				PublicKey:  "pubkey",
				ShortID:    "a1b2c3d4",
				Flow:       "xtls-rprx-vision",
				MuxEnabled: true,
				Enabled:    true,
			},
		},
	}
	if err := saveInboundsStateFile(st); err != nil {
		t.Fatalf("saveInboundsStateFile: %v", err)
	}

	yamlOut := buildMihomoListenersYAML(st)
	for _, want := range []string{
		`type: "anytls"`,
		`home: "anytls-pass-123"`,
		`certificate: "/etc/mihomo/certs/inb-any1.crt"`,
		`smux:`,
	} {
		if !strings.Contains(yamlOut, want) {
			t.Fatalf("Mihomo listeners YAML missing %q:\n%s", want, yamlOut)
		}
	}
	if strings.Contains(yamlOut, `flow: "xtls-rprx-vision"`) {
		t.Fatalf("vless-reality with mux enabled should omit flow:\n%s", yamlOut)
	}

	sbInbs := buildSingBoxCustomInbounds()
	sbBytes, _ := json.Marshal(sbInbs)
	sbStr := string(sbBytes)
	for _, want := range []string{
		`"type":"anytls"`,
		`"tag":"home-inb-any1"`,
		`"multiplex":{"enabled":true,"padding":true}`,
	} {
		if !strings.Contains(sbStr, want) {
			t.Fatalf("sing-box inbounds JSON missing %q:\n%s", want, sbStr)
		}
	}

	uri, clash, sing := buildHomeExportConfigs(st.Items[0], "home.example.com", 10448, "192.168.0.0/24", "home_only")
	if !strings.HasPrefix(uri, "anytls://anytls-pass-123@home.example.com:10448/") || !strings.Contains(uri, "insecure=1") {
		t.Fatalf("unexpected AnyTLS share URI: %s", uri)
	}
	if !strings.Contains(clash, "type: anytls") || !strings.Contains(sing, `"type": "anytls"`) {
		t.Fatalf("unexpected AnyTLS export configs:\nclash=%s\nsing=%s", clash, sing)
	}

	_, ssClash, ssSing := buildHomeExportConfigs(st.Items[1], "home.example.com", 10443, "192.168.0.0/24", "home_proxy")
	if !strings.Contains(ssClash, "smux:") || !strings.Contains(ssSing, `"protocol": "h2mux"`) {
		t.Fatalf("expected mux in SS export:\nclash=%s\nsing=%s", ssClash, ssSing)
	}
}

func TestInboundLinkedRulesAndPinnedRuleOrder(t *testing.T) {
	items := []InboundItem{
		{ID: "inb-a1", Name: "回家-AnyTLS", Protocol: "anytls", Port: 10448, Enabled: true},
		{ID: "inb-b2", Name: "回家-SS", Protocol: "shadowsocks", Port: 10443, Enabled: true},
	}
	rs := RulesState{
		Items: []RuleItem{
			{ID: "r1", Name: "普通IP", Kind: "mrs_ipcidr", Key: "mrs-cn-ip", Target: "DIRECT", Enabled: true},
			{ID: "r2", Name: "AnyTLS 走直连", Kind: "custom", Key: "IN-NAME,inb-a1", Target: "DIRECT", Enabled: true, Pinned: true},
			{ID: "r3", Name: "普通域名", Kind: "mrs_domain", Key: "mrs-google", Target: "🚀 默认代理", Enabled: true},
			{ID: "r4", Name: "置顶铁律", Kind: "custom", Key: "DOMAIN-SUFFIX,corp.internal", Target: "DIRECT", Enabled: true, Pinned: true},
		},
	}

	linked := collectInboundLinkedRules(items, rs)
	if len(linked["inb-a1"]) != 1 || linked["inb-a1"][0].ID != "r2" || !linked["inb-a1"][0].Pinned {
		t.Fatalf("unexpected linked rules for inb-a1: %+v", linked["inb-a1"])
	}
	if len(linked["inb-b2"]) != 0 {
		t.Fatalf("expected 0 linked rules for inb-b2, got %+v", linked["inb-b2"])
	}

	enforced := enforcePinnedRuleOrder(rs.Items)
	if enforced[0].ID != "r2" || enforced[1].ID != "r4" || enforced[2].ID != "r1" || enforced[3].ID != "r3" {
		t.Fatalf("enforcePinnedRuleOrder wrong order: %+v", []string{enforced[0].ID, enforced[1].ID, enforced[2].ID, enforced[3].ID})
	}

	changed := normalizeRulesStateOrder(&rs)
	if !changed {
		t.Fatalf("expected normalizeRulesStateOrder to report change")
	}
	if rs.Items[0].ID != "r2" || rs.Items[1].ID != "r4" || rs.Items[2].ID != "r3" || rs.Items[3].ID != "r1" {
		t.Fatalf("normalizeRulesStateOrder must keep pinned first and sort normal L1->L5: %+v", []string{rs.Items[0].ID, rs.Items[1].ID, rs.Items[2].ID, rs.Items[3].ID})
	}

	// Verify rules_subs.go file exists (sanity)
	if _, err := os.Stat("rules_subs.go"); err != nil {
		t.Fatalf("rules_subs.go stat: %v", err)
	}
}

func TestCouplingFixesPortConflictAndBackupSkip(t *testing.T) {
	tmp := t.TempDir()
	origDP := dataPlaneStatePath
	dataPlaneStatePath = filepath.Join(tmp, "dataplane.json")
	defer func() { dataPlaneStatePath = origDP }()

	dp := defaultDataPlaneConfig()
	dp.Mode = "tproxy"
	dp.TProxyPort = 7893
	dp.EnableIPv6 = true
	if err := saveDataPlaneConfig(dp); err != nil {
		t.Fatalf("saveDataPlaneConfig: %v", err)
	}

	// Inbound port must reject both IPv4 (7893) and IPv6 (7894) TPROXY ports
	if err := validateInboundPortConflict(InboundsState{}, "", 7893); err == nil {
		t.Fatalf("expected conflict for IPv4 TPROXY port 7893")
	}
	if err := validateInboundPortConflict(InboundsState{}, "", 7894); err == nil {
		t.Fatalf("expected conflict for IPv6 TPROXY port 7894")
	}
	if err := validateInboundPortConflict(InboundsState{}, "", 10443); err != nil {
		t.Fatalf("unexpected conflict for port 10443: %v", err)
	}

	// Backup skip rules must exclude runtime sysctl snapshots, panel binaries, and upgrade logs
	for _, skipPath := range []string{
		"/etc/mam/tproxy-sysctl.prev",
		"/etc/mam/bridge-nf-call.prev",
		"/etc/mam/bin/mam-panel",
		"/etc/mam/mam-panel-upgrade.log",
		"/etc/mihomo/rules-state.json.corrupt",
	} {
		if !shouldSkipBackupFileMode2(skipPath, filepath.Base(skipPath), true, true) {
			t.Fatalf("expected backup skip for %s", skipPath)
		}
	}
}

func TestMosDNSClientCacheIsolationAndWhitelist(t *testing.T) {
	cfg := defaultMosDNSConfig()
	cfg.ProxyClientMode = "all"
	yAll := renderMosDNSYAML(cfg)
	if !strings.Contains(yAll, "tag: direct_clients") || !strings.Contains(yAll, "matches: client_ip $direct_clients") {
		t.Fatalf("expected direct_clients cache isolation in MosDNS YAML:\n%s", yAll)
	}
	if strings.Contains(yAll, "proxy_whitelist") {
		t.Fatalf("unexpected proxy_whitelist in all mode")
	}

	cfg.ProxyClientMode = "whitelist"
	cfg.ProxyWhitelistIPs = []string{"192.168.0.40", "192.168.0.100/32", "bad-ip"}
	yWL := renderMosDNSYAML(cfg)
	for _, want := range []string{
		"tag: proxy_whitelist",
		`matches: "!client_ip $proxy_whitelist"`,
	} {
		if !strings.Contains(yWL, want) {
			t.Fatalf("expected %q in whitelist MosDNS YAML:\n%s", want, yWL)
		}
	}
	norm := normalizeClientIPList(cfg.ProxyWhitelistIPs)
	if len(norm) != 2 || norm[0] != "192.168.0.100/32" || norm[1] != "192.168.0.40" {
		t.Fatalf("unexpected normalized whitelist: %+v", norm)
	}
}
