package main

import (
	"strings"
	"testing"
	"time"
)

func TestMCPToolsAndDiagnostics(t *testing.T) {
	roTools := visibleMCPTools(false)
	rwTools := visibleMCPTools(true)
	if len(rwTools) <= len(roTools) {
		t.Fatalf("expected write tools to expand visible list: ro=%d rw=%d", len(roTools), len(rwTools))
	}
	wantRO := map[string]bool{
		"mam_query_dns_logs":     false,
		"mam_get_dns_rankings":   false,
		"mam_dataplane_status":   false,
		"mam_dns_learner_status": false,
		"mam_get_service_logs":   false,
		"mam_diagnose_bundle":    false,
	}
	for _, td := range roTools {
		if _, ok := wantRO[td.Name]; ok {
			wantRO[td.Name] = true
		}
		if td.WriteOp {
			t.Fatalf("write tool %q must not be visible when allowWrite=false", td.Name)
		}
	}
	for name, seen := range wantRO {
		if !seen {
			t.Fatalf("missing read-only MCP tool %q", name)
		}
	}

	// Verify write guard on new write tools
	if _, isErr := executeMCPTool("mam_flush_dns_cache", nil, false); !isErr {
		t.Fatal("mam_flush_dns_cache must reject when allowWrite=false")
	}
	if _, isErr := executeMCPTool("mam_restart_core", map[string]any{"service": "mosdns"}, false); !isErr {
		t.Fatal("mam_restart_core must reject when allowWrite=false")
	}
	// Verify forbidden service rejected even when allowWrite=true
	if _, isErr := executeMCPTool("mam_restart_core", map[string]any{"service": "mam-panel"}, true); !isErr {
		t.Fatal("mam_restart_core must forbid restarting mam-panel")
	}
	// Verify log reader rejects non-whitelisted / traversal service names
	if _, err := readMCPServiceLogs("../../etc/passwd", 20, ""); err == nil {
		t.Fatal("readMCPServiceLogs must reject path traversal service name")
	}

	// Verify DNS ranking aggregation from live ring buffer entries
	entries := []DNSQueryLogEntry{
		{Domain: "a.example.com", ClientIP: "192.168.0.10", RCode: "NOERROR", ElapsedMs: 0.5, Timestamp: time.Now().UnixMilli()},
		{Domain: "a.example.com", ClientIP: "192.168.0.10", RCode: "NOERROR", ElapsedMs: 1.5, Timestamp: time.Now().UnixMilli()},
		{Domain: "slow.example.com", ClientIP: "192.168.0.20", RCode: "NXDOMAIN", ElapsedMs: 120.0, Timestamp: time.Now().UnixMilli()},
	}
	domRank := buildMCPDNSRanking(entries, "domain", 5)
	if len(domRank) != 2 || domRank[0]["key"] != "a.example.com" || domRank[0]["count"] != 2 {
		t.Fatalf("unexpected domain ranking: %+v", domRank)
	}
	errRank := buildMCPDNSRanking(entries, "errors", 5)
	if len(errRank) != 1 || !strings.Contains(errRank[0]["key"].(string), "slow.example.com") {
		t.Fatalf("unexpected error ranking: %+v", errRank)
	}
	slowRank := buildMCPDNSRanking(entries, "slowest", 5)
	if len(slowRank) != 3 || slowRank[0]["domain"] != "slow.example.com" {
		t.Fatalf("unexpected slowest ranking: %+v", slowRank)
	}
}
