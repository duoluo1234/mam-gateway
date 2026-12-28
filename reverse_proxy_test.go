package main

import "testing"

func TestStripHostPortIPv4AndIPv6(t *testing.T) {
	cases := map[string]string{
		"nas.example.com:11111":       "nas.example.com",
		"NAS.EXAMPLE.COM":             "nas.example.com",
		"[2408:820c::1]:11111":        "2408:820c::1",
		"[2408:820c::1]":              "2408:820c::1",
		"192.168.0.250:8443":          "192.168.0.250",
	}
	for in, want := range cases {
		if got := stripHostPort(in); got != want {
			t.Fatalf("stripHostPort(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSelectReverseProxyRulePriority(t *testing.T) {
	rules := []ReverseProxyRule{
		{ID: "catchall", Enabled: true, Domain: "*", PathPrefix: "/", TargetURL: "http://127.0.0.1:8000"},
		{ID: "wild", Enabled: true, Domain: "*.example.com", PathPrefix: "/", TargetURL: "http://127.0.0.1:8001"},
		{ID: "exact-root", Enabled: true, Domain: "nas.example.com", PathPrefix: "/", TargetURL: "http://127.0.0.1:8002"},
		{ID: "exact-api", Enabled: true, Domain: "nas.example.com", PathPrefix: "/api", TargetURL: "http://127.0.0.1:8003"},
	}

	if got := selectReverseProxyRule(rules, "nas.example.com:11111", "/"); got == nil || got.ID != "exact-root" {
		t.Fatalf("exact domain should beat wildcard even when listed later, got %+v", got)
	}
	if got := selectReverseProxyRule(rules, "nas.example.com:11111", "/api/v1"); got == nil || got.ID != "exact-api" {
		t.Fatalf("longer path on exact domain should win, got %+v", got)
	}
	if got := selectReverseProxyRule(rules, "pve.example.com:11111", "/"); got == nil || got.ID != "wild" {
		t.Fatalf("wildcard domain should beat catch-all *, got %+v", got)
	}
	if got := selectReverseProxyRule(rules, "other.org:11111", "/"); got == nil || got.ID != "catchall" {
		t.Fatalf("catch-all * should match unmatched domain, got %+v", got)
	}
}
