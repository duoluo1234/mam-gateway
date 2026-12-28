package main

import (
	"net"
	"strings"
	"testing"
)

func TestIsCloudflareIP(t *testing.T) {
	if !isCloudflareIP(net.ParseIP("104.21.91.195")) {
		t.Fatal("104.21.91.195 should match Cloudflare IPv4 CIDR")
	}
	if !isCloudflareIP(net.ParseIP("172.67.150.10")) {
		t.Fatal("172.67.150.10 should match Cloudflare IPv4 CIDR")
	}
	if !isCloudflareIP(net.ParseIP("2606:4700:3030::ac43:960a")) {
		t.Fatal("2606:4700:: should match Cloudflare IPv6 CIDR")
	}
	if isCloudflareIP(net.ParseIP("8.8.8.8")) || isCloudflareIP(net.ParseIP("192.168.0.1")) {
		t.Fatal("non-Cloudflare IPs must not match")
	}
}

func TestReplaceManagedTextBlockPreservesUserRules(t *testing.T) {
	orig := "# user rules\nfull:custom.example.com\n"
	out := replaceManagedTextBlock(orig, mosdnsCFDirectBegin, mosdnsCFDirectEnd, []string{"full:cf1.example.com", "full:cf2.example.com"})
	if !strings.Contains(out, "full:custom.example.com") {
		t.Fatalf("user rule lost: %s", out)
	}
	if !strings.Contains(out, mosdnsCFDirectBegin) || !strings.Contains(out, "full:cf1.example.com") {
		t.Fatalf("managed block missing: %s", out)
	}
	cleared := replaceManagedTextBlock(out, mosdnsCFDirectBegin, mosdnsCFDirectEnd, nil)
	if strings.Contains(cleared, "cf1.example.com") || strings.Contains(cleared, mosdnsCFDirectBegin) {
		t.Fatalf("managed block not cleared cleanly: %s", cleared)
	}
	if !strings.Contains(cleared, "full:custom.example.com") {
		t.Fatalf("user rule lost after clearing managed block: %s", cleared)
	}
}

func TestApplyCFDirectProxyCustomEntriesReversible(t *testing.T) {
	existing := []string{"+.user-manual.com", "exact:keep.me"}
	managed := map[string]bool{"opencode.ai": true, "hcfy.ai": true}
	active := map[string]bool{"opencode.ai": true, "hcfy.ai": true}

	added, changed := applyCFDirectProxyCustomEntries(existing, active, managed)
	if !changed || len(added) != 4 {
		t.Fatalf("expected 4 entries after add, got changed=%v %v", changed, added)
	}

	active2 := map[string]bool{"opencode.ai": true}
	removed, changed2 := applyCFDirectProxyCustomEntries(added, active2, managed)
	if !changed2 || len(removed) != 3 {
		t.Fatalf("expected 3 entries after excluding one, got changed=%v %v", changed2, removed)
	}
	for _, x := range removed {
		if x == "exact:hcfy.ai" {
			t.Fatalf("excluded domain was not removed: %v", removed)
		}
	}

	cleared, changed3 := applyCFDirectProxyCustomEntries(removed, map[string]bool{}, managed)
	if !changed3 || len(cleared) != 2 {
		t.Fatalf("expected only 2 user entries left, got changed=%v %v", changed3, cleared)
	}
}
