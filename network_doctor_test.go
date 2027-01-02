package main

import (
	"bytes"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestComputeDoctorScore(t *testing.T) {
	items := []DoctorCheckItem{
		{ID: "a", Status: "ok"},
		{ID: "b", Status: "warn", FixAction: "heal_netopt"},
		{ID: "c", Status: "error", FixAction: "restart_mosdns"},
	}
	score, grade, okC, warnC, errC, fixC := computeDoctorScore(items)
	if score != 72 || grade != "B" {
		t.Fatalf("expected score=72 grade=B, got score=%d grade=%s", score, grade)
	}
	if okC != 1 || warnC != 1 || errC != 1 || fixC != 2 {
		t.Fatalf("unexpected counts ok=%d warn=%d err=%d fix=%d", okC, warnC, errC, fixC)
	}
}

func TestSanitizeTraceTarget(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"https://www.YouTube.com/watch?v=1", "www.youtube.com", true},
		{"http://example.com:8443/path", "example.com", true},
		{"1.1.1.1", "1.1.1.1", true},
		{"[2606:4700:4700::1111]:443", "2606:4700:4700::1111", true},
		{"", "", false},
		{"bad host\nnewline", "", false},
		{"bad;cmd", "", false},
	}
	for _, tc := range cases {
		got, err := sanitizeTraceTarget(tc.in)
		if tc.ok && (err != nil || got != tc.want) {
			t.Fatalf("sanitizeTraceTarget(%q) = (%q, %v), want (%q, nil)", tc.in, got, err, tc.want)
		}
		if !tc.ok && err == nil {
			t.Fatalf("sanitizeTraceTarget(%q) expected error, got %q", tc.in, got)
		}
	}
}

func TestIsFakeIPAddr(t *testing.T) {
	if !isFakeIPAddr("198.18.0.5") || !isFakeIPAddr("198.19.255.1") {
		t.Fatal("expected 198.18/15 to be recognized as Fake-IP")
	}
	if isFakeIPAddr("192.168.0.1") || isFakeIPAddr("8.8.8.8") || isFakeIPAddr("not-ip") {
		t.Fatal("unexpected Fake-IP positive")
	}
}

func TestResolveProxyChainFromMap(t *testing.T) {
	proxies := map[string]struct {
		Type string   `json:"type"`
		Now  string   `json:"now"`
		All  []string `json:"all"`
	}{
		"🚀 默认代理":   {Type: "Selector", Now: "🇯🇵 日本节点"},
		"🇯🇵 日本节点":  {Type: "URLTest", Now: "Tokyo-01"},
		"Tokyo-01": {Type: "Vless"},
	}
	chain := resolveProxyChainFromMap(proxies, "🚀 默认代理")
	if len(chain) != 3 || chain[0] != "🚀 默认代理" || chain[2] != "Tokyo-01" {
		t.Fatalf("unexpected chain: %v", chain)
	}
}

func TestHandleNetworkDoctorTraceValidation(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/mam/doctor/trace", bytes.NewReader([]byte(`{"target":"bad;host"}`)))
	handleNetworkDoctorTrace(rec, req)
	if rec.Code != 400 {
		t.Fatalf("expected 400 for invalid trace target, got %d", rec.Code)
	}

	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodPost, "/api/mam/doctor/trace", bytes.NewReader([]byte(`{"target":"example.com","client_ip":"not-an-ip"}`)))
	handleNetworkDoctorTrace(rec2, req2)
	if rec2.Code != 400 {
		t.Fatalf("expected 400 for invalid client_ip, got %d", rec2.Code)
	}
}

func TestParseDNSLeakTXTAndCNCheck(t *testing.T) {
	gIP, gECS := parseDNSLeakTXT("Google", []string{"172.64.212.11"})
	if gIP != "172.64.212.11" || gECS != "" {
		t.Fatalf("unexpected Google TXT parse: ip=%q ecs=%q", gIP, gECS)
	}
	aIP, aECS := parseDNSLeakTXT("Akamai", []string{`"ns" "172.64.212.61"`, `"ecs" "45.129.8.0/24/24"`, `"ip" "45.129.8.163"`})
	if aIP != "172.64.212.61" || aECS != "45.129.8.0/24" {
		t.Fatalf("unexpected Akamai TXT parse: ip=%q ecs=%q", aIP, aECS)
	}
	_, cnNet, _ := net.ParseCIDR("122.192.0.0/16")
	nets := []*net.IPNet{cnNet}
	if !isCNIPInNets("122.192.18.214", nets) {
		t.Fatal("expected 122.192.18.214 to match CN net")
	}
	if isCNIPInNets("172.64.212.11", nets) {
		t.Fatal("expected 172.64.212.11 not to match CN net")
	}
}
