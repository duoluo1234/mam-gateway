package main

import (
	"net"
	"net/http"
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

func TestCFEdgeScoreAndSelectBestBindingIPs(t *testing.T) {
	fastHighBW := CFOptRankedIP{IP: "172.64.85.223", Family: "v4", LatencyMs: 80, SpeedMBps: 35.0}
	lowLatSlowBW := CFOptRankedIP{IP: "104.16.1.1", Family: "v4", LatencyMs: 35, SpeedMBps: 2.0}
	if cfEdgeScore(fastHighBW) <= cfEdgeScore(lowLatSlowBW) {
		t.Fatalf("expected high-throughput node to beat low-latency throttled node")
	}

	ranked := []CFOptRankedIP{
		fastHighBW,
		{IP: "104.16.132.229", Family: "v4", LatencyMs: 90, SpeedMBps: 28.0},
		{IP: "2606:4700::6810:84e5", Family: "v6", LatencyMs: 95, SpeedMBps: 25.0},
		{IP: "104.17.112.188", Family: "v4", LatencyMs: 110, SpeedMBps: 15.0},
	}
	dual := selectBestCFBindingIPs(ranked, "dual")
	if len(dual) != 3 || dual[0] != "172.64.85.223" || dual[1] != "104.16.132.229" || dual[2] != "2606:4700::6810:84e5" {
		t.Fatalf("unexpected dual binding IPs: %v", dual)
	}
	v4only := selectBestCFBindingIPs(ranked, "ipv4")
	if len(v4only) != 2 || v4only[0] != "172.64.85.223" || v4only[1] != "104.16.132.229" {
		t.Fatalf("unexpected ipv4 binding IPs: %v", v4only)
	}
}

func TestCFEdgeRestrictedErrorDetection(t *testing.T) {
	if !isCFEdgeRestrictedError(403, "error code: 1034") {
		t.Fatal("expected HTTP 403 + error code: 1034 to be detected as restricted")
	}
	if !isCFEdgeRestrictedError(403, "error code: 1003") {
		t.Fatal("expected HTTP 403 + error code: 1003 to be detected as restricted")
	}
	if isCFEdgeRestrictedError(403, "<html><title>Just a moment...</title></html>") {
		t.Fatal("normal CF challenge page must not be flagged as 1034 restricted")
	}
	if isCFEdgeRestrictedError(200, "error code: 1034") {
		t.Fatal("HTTP 200 body must not be flagged as 1034 restricted")
	}

	restrictedHead := &http.Response{
		StatusCode:    http.StatusForbidden,
		ContentLength: 17,
		Header:        http.Header{"Content-Type": []string{"text/plain; charset=UTF-8"}},
	}
	if !isCFHeadLikelyEdgeRestricted(restrictedHead) {
		t.Fatal("expected 403 text/plain len=17 without challenge to be detected as likely 1034")
	}

	challengeHead := &http.Response{
		StatusCode:    http.StatusForbidden,
		ContentLength: 4890,
		Header: http.Header{
			"Content-Type": []string{"text/html; charset=UTF-8"},
			"Cf-Mitigated": []string{"challenge"},
		},
	}
	if isCFHeadLikelyEdgeRestricted(challengeHead) {
		t.Fatal("CF challenge response must not be detected as 1034")
	}
}

func TestClassifyCNDNSForCFGeoDNSVsPoisoned(t *testing.T) {
	isCN := func(ip net.IP) bool {
		return ip.String() == "223.5.5.5" || ip.String() == "119.29.29.29"
	}
	if got := classifyCNDNSForCF([]net.IP{net.ParseIP("104.21.92.161")}, isCN); got != "cf" {
		t.Fatalf("expected cf, got %s", got)
	}
	if got := classifyCNDNSForCF([]net.IP{net.ParseIP("119.29.29.29")}, isCN); got != "cn_geodns" {
		t.Fatalf("expected cn_geodns for China public CDN IP, got %s", got)
	}
	if got := classifyCNDNSForCF([]net.IP{net.ParseIP("157.240.7.8")}, isCN); got != "poisoned" {
		t.Fatalf("expected poisoned for overseas GFW fake IP, got %s", got)
	}
	if got := classifyCNDNSForCF([]net.IP{net.ParseIP("127.0.0.1")}, func(net.IP) bool { return true }); got != "poisoned" {
		t.Fatalf("loopback IP 127.0.0.1 must be treated as poisoned, not cn_geodns; got %s", got)
	}
}

func TestCFParentDomainCohesionMultiTenantAndRelease(t *testing.T) {
	if r := cfRegistrableRoot("a.workers.dev"); r != "a.workers.dev" {
		t.Fatalf("expected isolated multi-tenant root a.workers.dev, got %s", r)
	}
	if r := cfRegistrableRoot("foo.bar.pages.dev"); r != "bar.pages.dev" {
		t.Fatalf("expected isolated multi-tenant root bar.pages.dev, got %s", r)
	}

	st := DNSHostsOptState{
		CFDiscovered: []CFDiscoveredDomain{
			{Domain: "bad.workers.dev", RouteMode: "proxy", RouteReason: "DNS被污染 · 走代理"},
			{Domain: "good.workers.dev", RouteMode: "direct", RouteReason: "直连可达 · CF-Ray"},
			{Domain: "api.recovered.example", RouteMode: "proxy", RouteReason: "主域受限联动 · 走代理"},
		},
	}
	changed := applyCFParentDomainCohesion(&st)
	if !changed {
		t.Fatal("expected stale cohesion entry to be released")
	}
	if st.CFDiscovered[1].RouteMode != "direct" {
		t.Fatalf("unrelated workers.dev tenant must stay direct, got %+v", st.CFDiscovered[1])
	}
	if st.CFDiscovered[2].RouteMode != "" || st.CFDiscovered[2].RouteReason != "" {
		t.Fatalf("stale cohesion entry should be cleared for recheck, got %+v", st.CFDiscovered[2])
	}
}

func TestCompareDirectVsProxyCFTransient429And5xx(t *testing.T) {
	mode429, reason429 := compareDirectVsProxyCF("api.example.com", 429, "", false, 200, "")
	if mode429 != "proxy" || !strings.Contains(reason429, "响应异常") || strings.Contains(reason429, "地区受限") {
		t.Fatalf("HTTP 429 should be transient 响应异常, got mode=%s reason=%s", mode429, reason429)
	}
	mode503, reason503 := compareDirectVsProxyCF("api.example.com", 503, "", false, 200, "")
	if mode503 != "proxy" || !strings.Contains(reason503, "响应异常") || strings.Contains(reason503, "地区受限") {
		t.Fatalf("HTTP 503 should be transient 响应异常, got mode=%s reason=%s", mode503, reason503)
	}
	mode451, reason451 := compareDirectVsProxyCF("geo.example.com", 451, "", false, 200, "")
	if mode451 != "proxy" || reason451 != "地区受限 · 走代理" {
		t.Fatalf("HTTP 451 should remain 地区受限, got mode=%s reason=%s", mode451, reason451)
	}
}

func TestCollectEffectiveHostsOptMapAlignsCFChallengeDomain(t *testing.T) {
	st := DNSHostsOptState{
		CFAutoBind: true,
		CFFamily:   "ipv4",
		CFRanked: []CFOptRankedIP{
			{IP: "190.93.247.8", Family: "v4", LatencyMs: 80, SpeedMBps: 30},
			{IP: "104.24.142.232", Family: "v4", LatencyMs: 82, SpeedMBps: 28},
		},
		CFDiscovered: []CFDiscoveredDomain{
			{Domain: "site.example.com", RouteMode: "direct", RouteReason: "直连可达 · CF-Ray"},
		},
	}
	m := collectEffectiveHostsOptMap(st)
	if len(m["challenges.cloudflare.com"]) != 2 {
		t.Fatalf("expected challenges.cloudflare.com to auto-align with direct CF hosts, got %v", m["challenges.cloudflare.com"])
	}

	st.CFExcluded = []string{"challenges.cloudflare.com"}
	mExcl := collectEffectiveHostsOptMap(st)
	if _, ok := mExcl["challenges.cloudflare.com"]; ok {
		t.Fatalf("excluded challenges.cloudflare.com must not be injected: %v", mExcl)
	}
}
