package main

import (
	"archive/tar"
	"bytes"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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

func TestExtractConfigSnapshotBlocksBackdoors(t *testing.T) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	addFile := func(name, content string) {
		t.Helper()
		hdr := &tar.Header{
			Name:     name,
			Mode:     0600,
			Size:     int64(len(content)),
			Typeflag: tar.TypeReg,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("WriteHeader(%s): %v", name, err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatalf("Write(%s): %v", name, err)
		}
	}
	addFile("etc/mihomo/mcp-state.json", `{"token":"mam_deadbeef","read_only":false}`)
	addFile("etc/mam/cf-tunnel.env", "TUNNEL_TOKEN=$(id)\n")
	addFile("etc/wireguard/wg0.conf", "[Interface]\nPrivateKey = xxx\nPostUp = /bin/sh -c id\n")
	addFile("etc/mam/anything.json", `{"ok":true}`)
	addFile("etc/mam/quic-block.json", `{"enabled":true}`)
	if err := tw.Close(); err != nil {
		t.Fatalf("Close tar: %v", err)
	}

	root := t.TempDir()
	n, err := extractConfigSnapshot(&buf, root)
	if err != nil {
		t.Fatalf("extractConfigSnapshot error: %v", err)
	}
	if n != 1 {
		t.Fatalf("expected only 1 safe file restored, got %d", n)
	}
	for _, blocked := range []string{
		"etc/mihomo/mcp-state.json",
		"etc/mam/cf-tunnel.env",
		"etc/wireguard/wg0.conf",
	} {
		if _, err := os.Stat(filepath.Join(root, blocked)); !os.IsNotExist(err) {
			t.Fatalf("blocked file %s should not be extracted", blocked)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "etc/mam/quic-block.json")); err != nil {
		t.Fatalf("known managed file should be extracted: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "etc/mam/anything.json")); !os.IsNotExist(err) {
		t.Fatal("unknown etc/mam/anything.json must be rejected by whitelist")
	}
}

func TestNormalizeReverseProxyPathAndBoundary(t *testing.T) {
	badPaths := []string{
		"/public/../secret",
		"/admin/%2e%2e/secret",
		"/admin%2fsecret",
		"/admin\\secret",
	}
	for _, p := range badPaths {
		if _, ok := normalizeReverseProxyPath(p); ok {
			t.Fatalf("expected %q to be rejected", p)
		}
	}
	if collapsed, ok := normalizeReverseProxyPath("//admin"); !ok || collapsed != "/admin" {
		t.Fatalf("expected //admin to collapse to /admin, got %q (%v)", collapsed, ok)
	}
	clean, ok := normalizeReverseProxyPath("/admin/users")
	if !ok || clean != "/admin/users" {
		t.Fatalf("expected /admin/users ok, got %q (%v)", clean, ok)
	}
	if !pathMatchesPrefixBoundary("/admin", "/admin") || !pathMatchesPrefixBoundary("/admin/settings", "/admin") {
		t.Fatalf("expected /admin prefix match")
	}
	if pathMatchesPrefixBoundary("/admin2", "/admin") {
		t.Fatalf("/admin2 must not match /admin prefix")
	}
}

func TestReplaceRulesSectionPreservesManagedBlocks(t *testing.T) {
	orig := `mixed-port: 7890
rules:
  # BEGIN LDM-CLIENT-POLICIES
  - SRC-IP-CIDR,192.168.0.50/32,REJECT,no-resolve
  # END LDM-CLIENT-POLICIES
  # BEGIN MAM-QUIC-BLOCK
  - AND,((DST-PORT,443),(NETWORK,udp),(NOT,((GEOIP,PRIVATE,no-resolve))),(NOT,((GEOIP,CN,no-resolve)))),REJECT
  # END MAM-QUIC-BLOCK
  - MATCH,🚀 默认代理
`
	got, err := replaceRulesSectionInConfig(orig, defaultRulesState())
	if err != nil {
		t.Fatalf("replaceRulesSectionInConfig error: %v", err)
	}
	if !strings.Contains(got, "# BEGIN LDM-CLIENT-POLICIES") || !strings.Contains(got, "192.168.0.50/32,REJECT") {
		t.Fatalf("client policy block was wiped:\n%s", got)
	}
	if !strings.Contains(got, "# BEGIN MAM-QUIC-BLOCK") {
		t.Fatalf("QUIC block was wiped:\n%s", got)
	}
	if !strings.Contains(got, "MATCH,") {
		t.Fatalf("new rules missing:\n%s", got)
	}
}

func TestParseMihomoGroupsUnquoteAndBlockList(t *testing.T) {
	cfg := `proxy-groups:
  - name: "🇭🇰 香港节点"
    type: select
    use:
      - sub1
    filter: "(?i)\\bHK\\b|香港"
  - name: "🚀 默认代理"
    type: select
    proxies:
      - "🇭🇰 香港节点"
      - DIRECT
rules:
  - MATCH,DIRECT
`
	groups := parseMihomoGroups(cfg)
	if len(groups) != 2 {
		t.Fatalf("expected 2 groups, got %d", len(groups))
	}
	if groups[0].Name != "🇭🇰 香港节点" || groups[0].Filter != `(?i)\bHK\b|香港` {
		t.Fatalf("unexpected group[0]: %+v", groups[0])
	}
	if len(groups[0].Use) != 1 || groups[0].Use[0] != "sub1" {
		t.Fatalf("unexpected group[0].Use: %+v", groups[0].Use)
	}
	if len(groups[1].Proxies) != 2 || groups[1].Proxies[0] != "🇭🇰 香港节点" || groups[1].Proxies[1] != "DIRECT" {
		t.Fatalf("unexpected group[1].Proxies: %+v", groups[1].Proxies)
	}
}

func TestCFAutoDirectLayeredAfterGFWAndBeforeNonCN(t *testing.T) {
	st := defaultRulesState()
	out := buildRulesSectionYAML(st)
	idxOpenAI := strings.Index(out, "RULE-SET,mrs-openai,")
	idxTG := strings.Index(out, "RULE-SET,mrs-telegram,")
	idxGFW := strings.Index(out, "RULE-SET,mrs-gfw,")
	idxCFAuto := strings.Index(out, "RULE-SET,cf-auto-direct,DIRECT")
	idxNonCN := strings.Index(out, "RULE-SET,mrs-non-cn,")
	if idxCFAuto < 0 {
		t.Fatalf("cf-auto-direct rule missing in generated YAML:\n%s", out)
	}
	if idxOpenAI >= 0 && idxCFAuto < idxOpenAI {
		t.Fatalf("cf-auto-direct must be placed AFTER mrs-openai (cf=%d, openai=%d)", idxCFAuto, idxOpenAI)
	}
	if idxTG >= 0 && idxCFAuto < idxTG {
		t.Fatalf("cf-auto-direct must be placed AFTER mrs-telegram (cf=%d, tg=%d)", idxCFAuto, idxTG)
	}
	if idxGFW >= 0 && idxCFAuto < idxGFW {
		t.Fatalf("cf-auto-direct must be placed AFTER mrs-gfw (cf=%d, gfw=%d)", idxCFAuto, idxGFW)
	}
	if idxNonCN >= 0 && idxCFAuto > idxNonCN {
		t.Fatalf("cf-auto-direct must be placed BEFORE mrs-non-cn (cf=%d, noncn=%d)", idxCFAuto, idxNonCN)
	}
}

func TestApplyCFDirectProxyCustomEntriesCleansLegacyAndStripsExact(t *testing.T) {
	existing := []string{
		"+.user-manual.example",
		"+.openai.com",
		"api.telegram.org",
		"exact:legacy-keep.example",
	}
	activeManual := map[string]bool{"my-emby.example": true}
	legacyCF := map[string]bool{"openai.com": true, "api.telegram.org": true}

	got, changed := applyCFDirectProxyCustomEntries(existing, activeManual, legacyCF)
	if !changed {
		t.Fatalf("expected changed=true")
	}
	joined := strings.Join(got, ",")
	if strings.Contains(joined, "openai.com") || strings.Contains(joined, "api.telegram.org") {
		t.Fatalf("legacy CF entries should be cleaned from custom-direct: %v", got)
	}
	if !strings.Contains(joined, "+.user-manual.example") || !strings.Contains(joined, "exact:legacy-keep.example") || !strings.Contains(joined, "exact:my-emby.example") {
		t.Fatalf("manual entries should preserve exact/suffix semantics: %v", got)
	}
	// Verify formatPayloadYAML writes exact: entries as bare domain (not +. wildcard) and empty list as payload: []
	formatted := formatPayloadYAML(got)
	if strings.Contains(formatted, "+.my-emby.example") || !strings.Contains(formatted, "'my-emby.example'") {
		t.Fatalf("exact entry must be written as bare domain in YAML, got:\n%s", formatted)
	}
	if emptyYAML := formatPayloadYAML(nil); emptyYAML != "payload: []\n" {
		t.Fatalf("empty payload YAML should be 'payload: []\\n', got %q", emptyYAML)
	}
}

func TestCompareDirectVsProxyCFDetectsGeoBlockAndRedirect(t *testing.T) {
	// 1. Geo-block cross-domain redirect (like cnbeta.com.tw -> msn.com on CN IP, 200 on proxy)
	mode, reason := compareDirectVsProxyCF("www.cnbeta.com.tw", 302, "https://www.msn.com/zh-cn/channel/source/cnBeta", false, 200, "")
	if mode != "proxy" || !strings.Contains(reason, "锁区跳转") {
		t.Fatalf("expected proxy/锁区跳转, got %s / %s", mode, reason)
	}
	// 2. Geo-block HTTP 403/451 on CN IP, 200 on proxy
	mode, reason = compareDirectVsProxyCF("api.example.com", 403, "", false, 200, "")
	if mode != "proxy" || !strings.Contains(reason, "地区受限") {
		t.Fatalf("expected proxy/地区受限, got %s / %s", mode, reason)
	}
	// 3. Same-site login redirect on both direct and proxy (like PT sites)
	mode, _ = compareDirectVsProxyCF("open.cd", 302, "https://open.cd/login.php", false, 302, "https://open.cd/login.php")
	if mode != "direct" {
		t.Fatalf("expected direct for same-site redirect, got %s", mode)
	}
	// 4. Generic CF bot challenge (cf-mitigated: challenge) should not be mistaken for geo-block
	mode, _ = compareDirectVsProxyCF("kp.m-team.cc", 403, "", true, 200, "")
	if mode != "direct" {
		t.Fatalf("expected direct for generic CF challenge, got %s", mode)
	}
	// 5. Anti-bot cross-domain 302 on proxy (e.g. PT kicking curl to google.com) is not proof of geo-block
	mode, _ = compareDirectVsProxyCF("kp.m-team.cc", 403, "", false, 302, "https://www.google.com/")
	if mode != "direct" {
		t.Fatalf("expected direct when proxy also got anti-bot cross-domain redirect, got %s", mode)
	}
	// 6. Proxy unavailable gracefully trusts direct reachability
	mode, _ = compareDirectVsProxyCF("open.cd", 200, "", false, 0, "")
	if mode != "direct" {
		t.Fatalf("expected direct when proxy probe unavailable, got %s", mode)
	}
}

func TestSyncHostsOptToMihomoConfigRoundTrip(t *testing.T) {
	tmp := filepath.Join(t.TempDir(), "config.yaml")
	orig := "mixed-port: 7890\ndns:\n  enable: true\n  listen: 127.0.0.1:7874\nrules:\n  - MATCH,DIRECT\n"
	if err := os.WriteFile(tmp, []byte(orig), 0o600); err != nil {
		t.Fatal(err)
	}
	oldPath := *mihomoCfgPath
	*mihomoCfgPath = tmp
	defer func() { *mihomoCfgPath = oldPath }()

	changed := syncHostsOptToMihomoConfig(map[string][]string{
		"open.cd": {"104.24.137.79", "104.16.13.254"},
	})
	if !changed {
		t.Fatalf("expected config to be updated with hosts block")
	}
	b, _ := os.ReadFile(tmp)
	got := string(b)
	if !strings.Contains(got, "use-hosts: true") || !strings.Contains(got, "'open.cd': ['104.24.137.79', '104.16.13.254']") {
		t.Fatalf("missing use-hosts or open.cd mapping:\n%s", got)
	}
	// Clearing hostsMap should cleanly strip managed block
	if !syncHostsOptToMihomoConfig(nil) {
		t.Fatalf("expected clearing hostsMap to modify config")
	}
	b2, _ := os.ReadFile(tmp)
	if strings.Contains(string(b2), mihomoHostsOptBegin) || strings.Contains(string(b2), "open.cd") {
		t.Fatalf("managed hosts block should be removed:\n%s", string(b2))
	}
	// Existing hosts: block + use-hosts: false should update cleanly without leaking blank lines across repeated writes
	orig2 := "hosts:\n  'lan.local': '192.168.0.1'\ndns:\n  use-hosts: false\n"
	_ = os.WriteFile(tmp, []byte(orig2), 0o600)
	for i := 0; i < 3; i++ {
		syncHostsOptToMihomoConfig(map[string][]string{"open.cd": {"104.24.137.79"}})
	}
	b3, _ := os.ReadFile(tmp)
	got3 := string(b3)
	if !strings.Contains(got3, "use-hosts: true") || strings.Contains(got3, "use-hosts: false") || strings.Contains(got3, "  \n") {
		t.Fatalf("repeated hosts sync should fix use-hosts: false and not leak trailing indent lines:\n%q", got3)
	}
}

func TestNormalizeRulesStateOrderMovesIPRulesAfterDomainFallback(t *testing.T) {
	st := RulesState{
		Items: []RuleItem{
			{ID: "priv", Key: "mrs-private", Kind: "mrs_domain", Target: "DIRECT", Enabled: true},
			{ID: "vowifi-ip", Key: "vowifi-uk-ip", Kind: "yaml_ipcidr", Target: "🇦🇹 奥地利节点", Enabled: true},
			{ID: "gfw", Key: "mrs-gfw", Kind: "mrs_domain", Target: "🚀 默认代理", Enabled: true},
			{ID: "non-cn", Key: "mrs-non-cn", Kind: "mrs_domain", Target: "🚀 默认代理", Enabled: true},
			{ID: "cn-ip", Key: "mrs-cn-ip", Kind: "mrs_ipcidr", Target: "DIRECT", Enabled: true},
		},
	}
	if !normalizeRulesStateOrder(&st) {
		t.Fatalf("expected vowifi-uk-ip to be reordered after mrs-non-cn")
	}
	order := make([]string, len(st.Items))
	for i, it := range st.Items {
		order[i] = it.Key
	}
	want := "mrs-private,mrs-gfw,mrs-non-cn,vowifi-uk-ip,mrs-cn-ip"
	if strings.Join(order, ",") != want {
		t.Fatalf("unexpected order: got %s, want %s", strings.Join(order, ","), want)
	}
}

func TestApplyCFParentDomainCohesionAndPrune(t *testing.T) {
	st := DNSHostsOptState{
		CFDiscovered: []CFDiscoveredDomain{
			{Domain: "www.blocked.example", RouteMode: "proxy", RouteReason: "DNS被污染 · 走代理", LastSeen: "2026-12-30 10:00:00"},
			{Domain: "api.blocked.example", RouteMode: "direct", RouteReason: "直连可达 · CF-Ray", LastSeen: "2026-12-30 10:00:00"},
			{Domain: "cdn.blocked.example", RouteMode: "direct", RouteReason: "手工强制直连", LastSeen: "2026-12-30 10:00:00"},
			{Domain: "stale.example", RouteMode: "direct", RouteReason: "直连可达 · CF-Ray", LastSeen: "2026-11-01 10:00:00"},
		},
	}
	if !applyCFParentDomainCohesion(&st) {
		t.Fatalf("expected cohesion to update api.blocked.example")
	}
	if st.CFDiscovered[1].RouteMode != "proxy" || !strings.Contains(st.CFDiscovered[1].RouteReason, "主域受限联动") {
		t.Fatalf("api.blocked.example should follow parent domain to proxy: %+v", st.CFDiscovered[1])
	}
	if st.CFDiscovered[2].RouteMode != "direct" {
		t.Fatalf("manual forced direct cdn.blocked.example must not be overridden: %+v", st.CFDiscovered[2])
	}
	now, _ := time.ParseInLocation("2006-01-02 15:04:05", "2026-12-30 12:00:00", time.Local)
	if !pruneStaleCFDiscovered(&st, now) || len(st.CFDiscovered) != 3 {
		t.Fatalf("expected stale.example (>30d) to be pruned, remaining=%d", len(st.CFDiscovered))
	}
}
