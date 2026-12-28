package main

import "testing"

func TestNormalizeSTUNPublicHost(t *testing.T) {
	cases := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"", "", false},
		{"  Home.Example.COM. ", "home.example.com", false},
		{"203.0.113.10", "203.0.113.10", false},
		{"home.example.com:443", "", true},
		{"https://home.example.com", "", true},
		{"2001:db8::1", "", true},
		{"home example.com", "", true},
	}
	for _, tc := range cases {
		got, err := normalizeSTUNPublicHost(tc.in)
		if (err != nil) != tc.wantErr {
			t.Fatalf("normalizeSTUNPublicHost(%q) err=%v, wantErr=%v", tc.in, err, tc.wantErr)
		}
		if !tc.wantErr && got != tc.want {
			t.Fatalf("normalizeSTUNPublicHost(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestSTUNRuleMatchesInbound(t *testing.T) {
	inbound := InboundItem{Protocol: "shadowsocks", Port: 10443}
	cases := []struct {
		name string
		rule STUNTunnelRule
		want bool
	}{
		{"tcp matching port", STUNTunnelRule{Protocol: "tcp", TargetAddr: "127.0.0.1:10443"}, true},
		{"tcp loopback with host", STUNTunnelRule{Protocol: "TCP", TargetAddr: "app.local:10443"}, true},
		{"different port", STUNTunnelRule{Protocol: "tcp", TargetAddr: "127.0.0.1:10444"}, false},
		{"udp", STUNTunnelRule{Protocol: "udp", TargetAddr: "127.0.0.1:10443"}, false},
		{"bad target", STUNTunnelRule{Protocol: "tcp", TargetAddr: "127.0.0.1"}, false},
	}
	for _, tc := range cases {
		if got := stunRuleMatchesInbound(tc.rule, inbound); got != tc.want {
			t.Fatalf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestResolveSTUNExportEndpoint(t *testing.T) {
	rule := STUNTunnelRule{ID: "stun-1", Enabled: true, Protocol: "tcp", TargetAddr: "127.0.0.1:10443"}
	status := STUNTunnelStatus{Running: true, PublicIP: "203.0.113.10", PublicPort: 54321}
	ddns := []DDNSTask{
		{Enabled: true, Domain: "ipv6.example.com", LastIP: "2001:db8::1"},
		{Enabled: true, Domain: "home.example.com", LastIP: "203.0.113.10"},
	}

	host, port, err := resolveSTUNExportEndpoint(rule, status, ddns)
	if err != nil || host != "home.example.com" || port != 54321 {
		t.Fatalf("DDNS fallback got %q:%d err=%v", host, port, err)
	}

	rule.PublicHost = "stun.example.com"
	host, port, err = resolveSTUNExportEndpoint(rule, status, ddns)
	if err != nil || host != "stun.example.com" || port != 54321 {
		t.Fatalf("public_host preference got %q:%d err=%v", host, port, err)
	}

	rule.PublicHost = ""
	noDDNS := []DDNSTask{{Enabled: false, Domain: "disabled.example.com", LastIP: "203.0.113.10"}}
	host, port, err = resolveSTUNExportEndpoint(rule, status, noDDNS)
	if err != nil || host != "203.0.113.10" || port != 54321 {
		t.Fatalf("public IP fallback got %q:%d err=%v", host, port, err)
	}

	rule.Enabled = false
	if _, _, err := resolveSTUNExportEndpoint(rule, status, ddns); err == nil {
		t.Fatal("expected disabled STUN rule to be rejected")
	}
	rule.Enabled = true
	notRunning := STUNTunnelStatus{Running: false, PublicIP: "203.0.113.10", PublicPort: 54321}
	if _, _, err := resolveSTUNExportEndpoint(rule, notRunning, ddns); err == nil {
		t.Fatal("expected non-running STUN tunnel to be rejected")
	}
	noPort := STUNTunnelStatus{Running: true, PublicIP: "203.0.113.10"}
	if _, _, err := resolveSTUNExportEndpoint(rule, noPort, ddns); err == nil {
		t.Fatal("expected missing public port to be rejected")
	}
}
