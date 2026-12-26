package main

import (
	"math/rand"
	"net"
	"strings"
	"testing"
	"time"
)

func TestScheduleWindowCrossMidnight(t *testing.T) {
	tNight := time.Date(2026, 12, 26, 23, 15, 0, 0, time.Local)
	tEarly := time.Date(2026, 12, 27, 6, 30, 0, 0, time.Local)
	tNoon := time.Date(2026, 12, 26, 13, 0, 0, 0, time.Local)

	if !isWithinScheduleWindow(tNight, "22:30-07:00", nil) {
		t.Fatalf("expected 23:15 to match 22:30-07:00")
	}
	if !isWithinScheduleWindow(tEarly, "22:30-07:00", nil) {
		t.Fatalf("expected 06:30 to match 22:30-07:00")
	}
	if isWithinScheduleWindow(tNoon, "22:30-07:00", nil) {
		t.Fatalf("expected 13:00 not to match 22:30-07:00")
	}
	if !isWithinScheduleWindow(tNoon, "12:00-14:00", []int{int(tNoon.Weekday())}) {
		t.Fatalf("expected 13:00 on matching weekday to match 12:00-14:00")
	}
	if isWithinScheduleWindow(tNoon, "12:00-14:00", []int{(int(tNoon.Weekday()) + 1) % 7}) {
		t.Fatalf("expected mismatched weekday not to match")
	}
}

func TestRouterIntegrationScriptGenerators(t *testing.T) {
	for _, tp := range []string{"routeros", "openwrt", "ikuai", "opnsense"} {
		cfg := RouterAdapterConfig{
			Type:          tp,
			GatewayIP:     "192.168.0.251",
			SplitMode:     "fasttrack_minimal",
			ExtraCIDRApps: []string{"telegram"},
			SetDHCPDNS:    true,
			LANInterface:  "bridge-lan",
		}
		title, script := generateRouterIntegrationScript(cfg)
		if title == "" || !strings.Contains(script, "198.18.0.0/15") && !strings.Contains(script, "198.18.0.0") {
			t.Fatalf("unexpected script for %s: %s", tp, script)
		}
	}
}

func TestSampleRandomIPFromCIDR(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	ip4 := sampleRandomIPFromCIDR("104.16.0.0/13", rng)
	if p := net.ParseIP(ip4); p == nil || p.To4() == nil {
		t.Fatalf("invalid sampled ipv4: %q", ip4)
	}
	ip6 := sampleRandomIPFromCIDR("2606:4700::/32", rng)
	if p := net.ParseIP(ip6); p == nil || p.To4() != nil {
		t.Fatalf("invalid sampled ipv6: %q", ip6)
	}
}

func TestSelfSignedCertAndHostMatching(t *testing.T) {
	cp, kp, err := generateSelfSignedCertPEM([]string{"*.example.com", "example.com"}, 365)
	if err != nil {
		t.Fatalf("generateSelfSignedCertPEM failed: %v", err)
	}
	doms, _, notAfter, err := parseCertMetadata(cp, kp)
	if err != nil || len(doms) < 2 || time.Until(notAfter) < 300*24*time.Hour {
		t.Fatalf("parseCertMetadata unexpected: doms=%v notAfter=%v err=%v", doms, notAfter, err)
	}
	if !matchHostPattern("*.example.com", "nas.example.com:8443") {
		t.Fatalf("expected wildcard host match")
	}
	if matchHostPattern("*.example.com", "example.com") {
		t.Fatalf("root domain should not match *.example.com")
	}
}
