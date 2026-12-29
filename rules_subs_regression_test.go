package main

import (
	"net"
	"strings"
	"testing"
)

func TestDeleteLastProviderPrunesEmptyAutoGroupsAndNoDuplicateProxies(t *testing.T) {
	cfg := `mixed-port: 7890
proxy-providers:
  sub1:
    type: http
    url: "https://example.com/sub.yaml"
    path: ./providers/sub1.yaml
    interval: 3600
proxy-groups:
  - name: "🚀 默认代理"
    type: select
    proxies: ["🇯🇵 日本节点", "🇳🇱 荷兰节点", "DIRECT"]
    use: [sub1]
  - name: "🇯🇵 日本节点"
    type: select
    use: [sub1]
    filter: "(?i)JP|日本"
  - name: "🇳🇱 荷兰节点"
    type: select
    use: [sub1]
    filter: "(?i)NL|荷兰"
  - name: "🐟 漏网之鱼"
    type: select
    proxies: ["🚀 默认代理", "🇯🇵 日本节点", "🇳🇱 荷兰节点", "DIRECT"]
    use: [sub1]
rule-providers: {}
rules:
  - MATCH,🐟 漏网之鱼
`
	out, err := deleteProviderFromConfig(cfg, "sub1")
	if err != nil {
		t.Fatalf("deleteProviderFromConfig failed: %v", err)
	}
	if !strings.Contains(out, "proxy-providers: {}") {
		t.Fatalf("expected empty proxy-providers: {}, got:\n%s", out)
	}
	if strings.Contains(out, "🇯🇵 日本节点") || strings.Contains(out, "🇳🇱 荷兰节点") {
		t.Fatalf("expected empty auto-region groups and dangling refs to be pruned, got:\n%s", out)
	}
	// Ensure no group has duplicate `proxies:` keys
	for _, grp := range strings.Split(out, "  - name:")[1:] {
		if strings.Count(grp, "proxies:") > 1 {
			t.Fatalf("duplicate proxies key found in group:\n%s", grp)
		}
	}
}

func TestAddAutoRegionGroupsGlobalWithoutDirect(t *testing.T) {
	cfg := `mixed-port: 7890
proxy-providers:
  sub1:
    type: http
    url: "https://example.com/sub.yaml"
    path: ./providers/sub1.yaml
    interval: 3600
proxy-groups:
  - name: "🚀 默认代理"
    type: select
    use: [sub1]
    proxies:
      - DIRECT
  - name: "🐟 漏网之鱼"
    type: select
    proxies:
      - "🚀 默认代理"
      - DIRECT
rule-providers: {}
rules:
  - MATCH,🐟 漏网之鱼
`
	nodes := []string{"NL-Amsterdam-01", "🇳🇴 挪威-Oslo", "AT-维也纳-eos", "HK-专线"}
	out, added, err := addAutoRegionGroupsToConfig(cfg, nodes)
	if err != nil {
		t.Fatalf("addAutoRegionGroupsToConfig failed: %v", err)
	}
	want := []string{"🇭🇰 香港节点", "🇳🇱 荷兰节点", "🇳🇴 挪威节点", "🇦🇹 奥地利节点"}
	if len(added) != len(want) {
		t.Fatalf("added=%v, want=%v", added, want)
	}
	for _, name := range want {
		if !strings.Contains(out, `name: "`+name+`"`) {
			t.Fatalf("missing region group %s in output:\n%s", name, out)
		}
	}
	// Ensure auto-generated region groups do NOT contain DIRECT
	for _, name := range want {
		idx := strings.Index(out, `name: "`+name+`"`)
		seg := out[idx:]
		if next := strings.Index(seg[1:], "  - name:"); next > 0 {
			seg = seg[:next+1]
		}
		if strings.Contains(seg, "DIRECT") {
			t.Fatalf("region group %s should not contain DIRECT:\n%s", name, seg)
		}
	}
	// Idempotency: running again should add 0 groups
	_, added2, err := addAutoRegionGroupsToConfig(out, nodes)
	if err != nil || len(added2) != 0 {
		t.Fatalf("expected 0 added on second run, got added=%v err=%v", added2, err)
	}
}

func TestIsFakeIPv4AndDefaultFivePlusFiveUpstreams(t *testing.T) {
	if !isFakeIPv4(net.ParseIP("198.18.0.39")) || !isFakeIPv4(net.ParseIP("198.19.255.1")) {
		t.Fatalf("expected 198.18.0.0/15 to be detected as Fake-IP")
	}
	if isFakeIPv4(net.ParseIP("104.168.229.59")) || isFakeIPv4(net.ParseIP("198.20.0.1")) {
		t.Fatalf("unexpected Fake-IP match on public IP")
	}

	cfg := defaultMosDNSConfig()
	if len(cfg.CNUpstreams) != 5 || len(cfg.ForeignUpstreams) != 5 {
		t.Fatalf("expected 5+5 default DNS upstreams, got CN=%d Foreign=%d", len(cfg.CNUpstreams), len(cfg.ForeignUpstreams))
	}
	countEnabled := func(list []MosDNSUpstream) int {
		n := 0
		for _, u := range list {
			if u.Enabled {
				n++
			}
		}
		return n
	}
	if countEnabled(cfg.CNUpstreams) != 2 || countEnabled(cfg.ForeignUpstreams) != 2 {
		t.Fatalf("expected 2 enabled per side (3 disabled), got CN=%d Foreign=%d",
			countEnabled(cfg.CNUpstreams), countEnabled(cfg.ForeignUpstreams))
	}
}

func TestFindCloudflareCredsForHost(t *testing.T) {
	tasks := []DDNSTask{
		{Provider: "alidns", Domain: "a.example.com", Token: "ali-tok"},
		{Provider: "cloudflare", Domain: "home.demo.org", Token: "tok-demo", ZoneID: "z-demo"},
		{Provider: "cloudflare", Domain: "main.example.com", Token: "tok-ex", ZoneID: "z-ex"},
	}
	tok, zid := findCloudflareCredsForHost("stun.example.com", tasks)
	if tok != "tok-ex" || zid != "z-ex" {
		t.Fatalf("expected root-domain match tok-ex/z-ex, got %q/%q", tok, zid)
	}
	tok2, zid2 := findCloudflareCredsForHost("other.net", tasks)
	if tok2 != "tok-demo" || zid2 != "" {
		t.Fatalf("expected fallback tok-demo with empty zoneID, got %q/%q", tok2, zid2)
	}
}

func TestUpsertSTUNRedirectRulesPreservesUserRules(t *testing.T) {
	existing := []any{
		map[string]any{
			"action":      "redirect",
			"expression":  `(http.host eq "blog.example.com")`,
			"description": "user custom redirect",
			"enabled":     true,
		},
		map[string]any{
			"action":      "redirect",
			"expression":  `(http.host eq "go.example.com")`,
			"description": "[mam-stun:stun-1] speed -> http://stun.example.com:9999",
			"enabled":     true,
		},
	}
	rule := STUNTunnelRule{
		ID:           "stun-1",
		Name:         "speed",
		RedirectHost: "go.example.com",
	}
	merged := upsertSTUNRedirectRules(existing, rule, "http://stun.example.com:8888")
	if len(merged) != 2 {
		t.Fatalf("expected 2 rules after in-place update, got %d", len(merged))
	}
	r0 := merged[0].(map[string]any)
	if r0["description"] != "user custom redirect" {
		t.Fatalf("user rule should be preserved untouched, got %v", r0)
	}
	r1 := merged[1].(map[string]any)
	ap := r1["action_parameters"].(map[string]any)
	fv := ap["from_value"].(map[string]any)
	tu := fv["target_url"].(map[string]any)
	if tu["value"] != "http://stun.example.com:8888" {
		t.Fatalf("expected updated target url http://stun.example.com:8888, got %v", tu["value"])
	}
}

func TestRemoveSTUNRedirectRulePreservesOtherRules(t *testing.T) {
	existing := []any{
		map[string]any{
			"action":      "redirect",
			"expression":  `(http.host eq "blog.example.com")`,
			"description": "user custom redirect",
			"enabled":     true,
		},
		map[string]any{
			"action":      "redirect",
			"expression":  `(http.host eq "go1.example.com")`,
			"description": "[mam-stun:stun-1] speed -> http://stun.example.com:8888",
			"enabled":     true,
		},
		map[string]any{
			"action":      "redirect",
			"expression":  `(http.host eq "go2.example.com")`,
			"description": "[mam-stun:stun-2] nas -> http://stun.example.com:7777",
			"enabled":     true,
		},
	}
	kept, removed := removeSTUNRedirectRules(existing, STUNTunnelRule{ID: "stun-1", RedirectHost: "go1.example.com"})
	if !removed {
		t.Fatalf("expected stun-1 rule to be removed")
	}
	if len(kept) != 2 {
		t.Fatalf("expected 2 remaining rules, got %d", len(kept))
	}
	if kept[0].(map[string]any)["description"] != "user custom redirect" {
		t.Fatalf("user rule was not preserved")
	}
	if kept[1].(map[string]any)["description"] != "[mam-stun:stun-2] nas -> http://stun.example.com:7777" {
		t.Fatalf("sibling STUN rule was not preserved")
	}
}
