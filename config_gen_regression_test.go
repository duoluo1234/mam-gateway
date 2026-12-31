package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A 组配置生成回归：mixed 重复键 / H4 硬编码组名 / H5 地区组 use /
// cf·ECMP 重复键盲区 / H6 转义 / S6 空状态复活。
// 所有生成结果都经严格 YAML 解析（含重复键检测）断言，不用 Contains 代替解析。

func TestMixedInboundNoDuplicateKeysAndLoopbackClamp(t *testing.T) {
	cases := []struct {
		name       string
		item       InboundItem
		wantListen string
		wantUsers  bool
	}{
		{"with creds", InboundItem{ID: "m1", Protocol: "mixed", Listen: "0.0.0.0", Port: 10801, Username: "u", Secret: "p", Enabled: true}, "0.0.0.0", true},
		{"empty both", InboundItem{ID: "m2", Protocol: "mixed", Listen: "0.0.0.0", Port: 10802, Enabled: true}, "127.0.0.1", false},
		{"empty secret", InboundItem{ID: "m3", Protocol: "mixed", Listen: "::", Port: 10803, Username: "u", Enabled: true}, "127.0.0.1", false},
		{"whitespace creds", InboundItem{ID: "m4", Protocol: "mixed", Listen: "0.0.0.0", Port: 10804, Username: " ", Secret: " ", Enabled: true}, "127.0.0.1", false},
		{"empty listen with creds", InboundItem{ID: "m5", Protocol: "mixed", Port: 10805, Username: "u", Secret: "p", Enabled: true}, "0.0.0.0", true},
	}
	for _, tc := range cases {
		yml := buildMihomoListenersYAML(InboundsState{Items: []InboundItem{tc.item}})
		doc := mustParseYAML(t, yml)
		l0 := yamlMap(t, yamlList(t, doc["listeners"], "listeners")[0], "listener")
		if l0["type"] != "mixed" || l0["listen"] != tc.wantListen {
			t.Fatalf("%s: got type=%v listen=%v\n%s", tc.name, l0["type"], l0["listen"], yml)
		}
		_, hasUsers := l0["users"]
		if hasUsers != tc.wantUsers {
			t.Fatalf("%s: users presence=%v want %v\n%s", tc.name, hasUsers, tc.wantUsers, yml)
		}
	}
	// 全部协议一起生成也必须可解析、无重复键、凭据转义往返
	st := InboundsState{Items: []InboundItem{
		{ID: "ss1", Protocol: "shadowsocks", Listen: "0.0.0.0", Port: 10811, Cipher: "aes-256-gcm", Secret: `p"a\s`, Enabled: true},
		{ID: "tj1", Protocol: "trojan", Listen: "0.0.0.0", Port: 10812, Secret: "s3cret", CertPath: "/etc/mihomo/certs/tj1.crt", KeyPath: "/etc/mihomo/certs/tj1.key", Enabled: true},
		{ID: "vl1", Protocol: "vless", Listen: "0.0.0.0", Port: 10813, Secret: "uuid-1", CertPath: "c", KeyPath: "k", Enabled: true},
		{ID: "ws1", Protocol: "vless-ws", Listen: "0.0.0.0", Port: 10814, Secret: "uuid-2", WSPath: "/ws", Enabled: true},
		{ID: "re1", Protocol: "vless-reality", Listen: "0.0.0.0", Port: 10815, Secret: "uuid-3", SNI: "www.apple.com", PrivateKey: "priv", ShortID: "abcd", Enabled: true},
		{ID: "mx1", Protocol: "mixed", Listen: "0.0.0.0", Port: 10816, Username: `u"x`, Secret: `p\y`, Enabled: true},
	}}
	yml := buildMihomoListenersYAML(st)
	doc := mustParseYAML(t, yml)
	listeners := yamlList(t, doc["listeners"], "listeners")
	// mosdns socks 绑定可能额外生成 listener，只校验自定义入站齐全
	byName := map[string]map[string]any{}
	for _, l := range listeners {
		lm := yamlMap(t, l, "listener")
		if n, ok := lm["name"].(string); ok {
			byName[n] = lm
		}
	}
	for _, id := range []string{"ss1", "tj1", "vl1", "ws1", "re1", "mx1"} {
		if byName[id] == nil {
			t.Fatalf("listener %s missing:\n%s", id, yml)
		}
	}
	if byName["ss1"]["password"] != `p"a\s` {
		t.Fatalf("ss password escaping round-trip failed: %v", byName["ss1"]["password"])
	}
	users := yamlList(t, byName["mx1"]["users"], "mixed users")
	u0 := yamlMap(t, users[0], "mixed user")
	if u0["username"] != `u"x` || u0["password"] != `p\y` {
		t.Fatalf("mixed cred escaping round-trip failed: %v", u0)
	}
}

func TestReplaceRulesHardcodedCoreGroupFallback(t *testing.T) {
	st := RulesState{Items: []RuleItem{
		{ID: "yt", Kind: "mrs_domain", Key: "mrs-youtube", URL: "https://example.com/youtube.mrs", Target: "🚀 默认代理", Enabled: true},
		{ID: "tg", Kind: "mrs_ipcidr", Key: "mrs-telegram-ip", URL: "https://example.com/telegram.mrs", Target: "🇭🇰 香港节点", Enabled: true},
	}}
	cases := []struct {
		name       string
		cfg        string
		wantMatch  string
		wantCustom string
		wantProxy  string // rule-provider proxy 字段，"" 表示应省略
	}{
		{
			name: "no core groups, region only",
			cfg: `proxy-providers:
  sub1:
    type: http
    url: "https://example.com/sub"
proxy-groups:
  - name: "🇯🇵 日本节点"
    type: select
    use: [sub1]
    filter: "JP"
`,
			wantMatch: "🇯🇵 日本节点", wantCustom: "🇯🇵 日本节点", wantProxy: "🇯🇵 日本节点",
		},
		{
			name: "only final group",
			cfg: `proxy-groups:
  - name: "🐟 漏网之鱼"
    type: select
    proxies: [DIRECT]
`,
			wantMatch: "🐟 漏网之鱼", wantCustom: "🐟 漏网之鱼", wantProxy: "🐟 漏网之鱼",
		},
		{
			name: "only default group",
			cfg: `proxy-groups:
  - name: "🚀 默认代理"
    type: select
    proxies: [DIRECT]
`,
			wantMatch: "🚀 默认代理", wantCustom: "🚀 默认代理", wantProxy: "🚀 默认代理",
		},
		{
			name: "no groups at all",
			cfg: `mixed-port: 7890
proxy-groups: []
`,
			wantMatch: "DIRECT", wantCustom: "DIRECT", wantProxy: "",
		},
		{
			name: "renamed core groups",
			cfg: `proxy-groups:
  - name: "主代理"
    type: select
    proxies: [DIRECT]
  - name: "兜底"
    type: select
    proxies: ["主代理"]
`,
			wantMatch: "主代理", wantCustom: "主代理", wantProxy: "主代理",
		},
	}
	for _, tc := range cases {
		out, err := replaceRulesSectionInConfig(tc.cfg, st)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		doc := mustParseYAML(t, out)
		rules := yamlStrList(t, doc["rules"], "rules")
		last := rules[len(rules)-1]
		if last != "MATCH,"+tc.wantMatch {
			t.Fatalf("%s: MATCH = %q, want MATCH,%s\n%s", tc.name, last, tc.wantMatch, out)
		}
		foundCustom := false
		for _, r := range rules {
			if strings.HasPrefix(r, "RULE-SET,custom-proxy,") {
				foundCustom = true
				if r != "RULE-SET,custom-proxy,"+tc.wantCustom {
					t.Fatalf("%s: custom-proxy rule = %q\n%s", tc.name, r, out)
				}
			}
			// 指向已删核心/地区组的规则不得悬空
			if strings.Contains(r, "🚀 默认代理") && tc.wantCustom != "🚀 默认代理" {
				t.Fatalf("%s: dangling 🚀 默认代理 reference in rule %q\n%s", tc.name, r, out)
			}
			if strings.Contains(r, "🇭🇰 香港节点") {
				t.Fatalf("%s: dangling 🇭🇰 香港节点 reference in rule %q\n%s", tc.name, r, out)
			}
			if strings.Contains(r, "🐟 漏网之鱼") && tc.wantMatch != "🐟 漏网之鱼" {
				t.Fatalf("%s: dangling 🐟 漏网之鱼 reference in rule %q\n%s", tc.name, r, out)
			}
		}
		if !foundCustom {
			t.Fatalf("%s: custom-proxy rule missing\n%s", tc.name, out)
		}
		rp := yamlMap(t, doc["rule-providers"], "rule-providers")
		yt := yamlMap(t, rp["mrs-youtube"], "mrs-youtube provider")
		proxyVal, hasProxy := yt["proxy"]
		if tc.wantProxy == "" && hasProxy {
			t.Fatalf("%s: provider proxy should be omitted for DIRECT, got %v", tc.name, proxyVal)
		}
		if tc.wantProxy != "" && proxyVal != tc.wantProxy {
			t.Fatalf("%s: provider proxy = %v, want %s", tc.name, proxyVal, tc.wantProxy)
		}
	}
}

func TestUpdateRegionUseListBlockInlineAndScope(t *testing.T) {
	cfg := `proxy-providers:
  sub1:
    type: http
    url: "https://example.com/1"
  sub2:
    type: http
    url: "https://example.com/2"
proxy-groups:
  - name: "🚀 默认代理"
    type: select
    proxies: [DIRECT]
    use: [sub1]
  - name: "🇯🇵 日本节点"
    type: select
    use:
      - sub1
    filter: "JP"
  - name: "🇭🇰 香港节点"
    type: select
    use: ["sub1"]
    filter: "HK"
  - name: "业务组"
    type: select
    use: [sub1]
    proxies: [DIRECT]
  - name: "🎯 node-x"
    type: select
    hidden: true
    use: [sub1]
    filter: "^node-x$"
  - name: "自选地区"
    type: select
    use: [sub1]
    filter: "SG"
  - {name: "🇸🇬 新加坡节点", type: select, use: [sub1], filter: "SG"}
  - name: "🐟 漏网之鱼"
    type: select
    proxies: ["🚀 默认代理"]
`
	// add：仅核心/地区组追加，业务组与 🎯 组不误伤；block 写法不产生重复 use
	out := updateRegionUseList(cfg, "sub2", true, "")
	doc := mustParseYAML(t, out)
	for _, name := range []string{"🚀 默认代理", "🇯🇵 日本节点", "🇭🇰 香港节点", "自选地区", "🇸🇬 新加坡节点", "🐟 漏网之鱼"} {
		use := yamlStrList(t, groupByName(t, doc, name)["use"], name+" use")
		if len(use) != 2 && name != "🐟 漏网之鱼" {
			t.Fatalf("add: group %s use=%v, want [sub1 sub2]\n%s", name, use, out)
		}
		if name == "🐟 漏网之鱼" && (len(use) != 1 || use[0] != "sub2") {
			t.Fatalf("add: 🐟 use=%v, want [sub2] (新建 use)\n%s", use, out)
		}
	}
	for _, name := range []string{"业务组", "🎯 node-x"} {
		use := yamlStrList(t, groupByName(t, doc, name)["use"], name+" use")
		if len(use) != 1 || use[0] != "sub1" {
			t.Fatalf("add must not touch non-region group %s, use=%v\n%s", name, use, out)
		}
	}
	// 幂等：重复 add 不重复
	out2 := updateRegionUseList(out, "sub2", true, "")
	doc2 := mustParseYAML(t, out2)
	if use := yamlStrList(t, groupByName(t, doc2, "🇯🇵 日本节点")["use"], "use"); len(use) != 2 {
		t.Fatalf("add not idempotent: %v", use)
	}
	// remove：所有组都删（防悬空），删空回退 fallback
	out3 := updateRegionUseList(cfg, "sub1", false, "sub2")
	doc3 := mustParseYAML(t, out3)
	for _, name := range []string{"🚀 默认代理", "🇯🇵 日本节点", "业务组", "🎯 node-x", "🇸🇬 新加坡节点"} {
		use := yamlStrList(t, groupByName(t, doc3, name)["use"], name+" use")
		if len(use) != 1 || use[0] != "sub2" {
			t.Fatalf("remove: group %s use=%v, want [sub2] fallback\n%s", name, use, out3)
		}
	}
	// remove 无 fallback：use 变 []，不悬空
	out4 := updateRegionUseList(cfg, "sub1", false, "")
	doc4 := mustParseYAML(t, out4)
	if use := yamlStrList(t, groupByName(t, doc4, "🇯🇵 日本节点")["use"], "use"); len(use) != 0 {
		t.Fatalf("remove without fallback: use=%v, want []", use)
	}
}

func TestUpdateRegionUseListDuplicateUseAndFlowSection(t *testing.T) {
	// 预存重复 use 键：改写后合并为一份
	cfg := `proxy-groups:
  - name: "🇯🇵 日本节点"
    type: select
    use: [sub1]
    use:
      - sub9
    filter: "JP"
`
	out := updateRegionUseList(cfg, "sub2", true, "")
	doc := mustParseYAML(t, out) // 重复键会在此报错
	use := yamlStrList(t, groupByName(t, doc, "🇯🇵 日本节点")["use"], "use")
	if len(use) != 3 {
		t.Fatalf("duplicate use keys must merge, got %v\n%s", use, out)
	}
	// 整段 flow + 引号键
	flowCfg := `"proxy-groups": [{name: "🇯🇵 日本节点", type: select, use: [sub1], filter: "JP"}, {name: "业务组", type: select, use: [sub1], proxies: [DIRECT]}]
rules:
  - MATCH,DIRECT
`
	outF := updateRegionUseList(flowCfg, "sub2", true, "")
	docF := mustParseYAML(t, outF)
	if use := yamlStrList(t, groupByName(t, docF, "🇯🇵 日本节点")["use"], "use"); len(use) != 2 {
		t.Fatalf("flow section region use=%v\n%s", use, outF)
	}
	if use := yamlStrList(t, groupByName(t, docF, "业务组")["use"], "use"); len(use) != 1 {
		t.Fatalf("flow section business use must be untouched, got %v", use)
	}
	outR := updateRegionUseList(flowCfg, "sub1", false, "")
	docR := mustParseYAML(t, outR)
	if use := yamlStrList(t, groupByName(t, docR, "业务组")["use"], "use"); len(use) != 0 {
		t.Fatalf("flow section remove must clean business group too, got %v", use)
	}
	// provider 名转义往返
	outQ := updateRegionUseList(cfg, `sub"x`, true, "")
	docQ := mustParseYAML(t, outQ)
	useQ := yamlStrList(t, groupByName(t, docQ, "🇯🇵 日本节点")["use"], "use")
	found := false
	for _, u := range useQ {
		if u == `sub"x` {
			found = true
		}
	}
	if !found {
		t.Fatalf("quoted provider name must round-trip, use=%v\n%s", useQ, outQ)
	}
}

func TestProviderAddDeleteFlowAndQuoted(t *testing.T) {
	// flow 父级加订阅 + 挂载地区组
	cfg := `proxy-providers: {sub1: {type: http, url: "https://example.com/1"}}
proxy-groups:
  - name: "🇯🇵 日本节点"
    type: select
    use: [sub1]
    filter: "JP"
  - name: "业务组"
    type: select
    use: [sub1]
    proxies: [DIRECT]
`
	out, err := addProviderToConfig(cfg, "sub2", "https://example.com/2", 3600, true)
	if err != nil {
		t.Fatal(err)
	}
	doc := mustParseYAML(t, out)
	pp := yamlMap(t, doc["proxy-providers"], "proxy-providers")
	if pp["sub1"] == nil || pp["sub2"] == nil {
		t.Fatalf("flow parent add lost provider: %v\n%s", pp, out)
	}
	if use := yamlStrList(t, groupByName(t, doc, "🇯🇵 日本节点")["use"], "use"); len(use) != 2 {
		t.Fatalf("region use after add=%v", use)
	}
	if use := yamlStrList(t, groupByName(t, doc, "业务组")["use"], "use"); len(use) != 1 {
		t.Fatalf("business use after add must be untouched: %v", use)
	}
	if _, err := addProviderToConfig(out, "sub1", "https://example.com/x", 3600, false); err == nil {
		t.Fatal("adding existing flow provider must error")
	}
	// flow 父级删订阅：use 不悬空
	outD, err := deleteProviderFromConfig(out, "sub1")
	if err != nil {
		t.Fatal(err)
	}
	docD := mustParseYAML(t, outD)
	ppD := yamlMap(t, docD["proxy-providers"], "proxy-providers")
	if ppD["sub1"] != nil || ppD["sub2"] == nil {
		t.Fatalf("flow parent delete wrong: %v\n%s", ppD, outD)
	}
	for _, name := range []string{"🇯🇵 日本节点", "业务组"} {
		use := yamlStrList(t, groupByName(t, docD, name)["use"], "use")
		for _, u := range use {
			if u == "sub1" {
				t.Fatalf("dangling use sub1 in %s after delete\n%s", name, outD)
			}
		}
	}
	// 引号键 block + providers 与 groups 之间夹其它段：条目必须落在 providers 段内
	cfg2 := `"proxy-providers":
  "sub1":
    type: http
    url: "https://example.com/1"
sniffer:
  enable: true
"proxy-groups":
  - name: "🇯🇵 日本节点"
    type: select
    use:
      - sub1
    filter: "JP"
`
	out2, err := addProviderToConfig(cfg2, "sub2", "https://example.com/2", 3600, true)
	if err != nil {
		t.Fatal(err)
	}
	doc2 := mustParseYAML(t, out2)
	pp2 := yamlMap(t, doc2["proxy-providers"], "proxy-providers")
	if pp2["sub1"] == nil || pp2["sub2"] == nil {
		t.Fatalf("quoted block add wrong: %v\n%s", pp2, out2)
	}
	if doc2["sniffer"] == nil {
		t.Fatalf("sniffer section lost\n%s", out2)
	}
	out2D, err := deleteProviderFromConfig(out2, "sub1")
	if err != nil {
		t.Fatal(err)
	}
	doc2D := mustParseYAML(t, out2D)
	if yamlMap(t, doc2D["proxy-providers"], "pp")["sub1"] != nil {
		t.Fatalf("quoted child delete failed\n%s", out2D)
	}
	// 删光订阅：proxy-providers: {} + 空壳地区组清理 + 核心组不悬空
	cfg3 := `proxy-providers:
  sub1:
    type: http
    url: "https://example.com/1"
proxy-groups:
  - name: "🚀 默认代理"
    type: select
    proxies: [DIRECT]
    use: [sub1]
  - name: "🇯🇵 日本节点"
    type: select
    use: [sub1]
    filter: "JP"
  - name: "🐟 漏网之鱼"
    type: select
    proxies: ["🚀 默认代理"]
    use: [sub1]
`
	out3, err := deleteProviderFromConfig(cfg3, "sub1")
	if err != nil {
		t.Fatal(err)
	}
	doc3 := mustParseYAML(t, out3)
	if pp3 := yamlMap(t, doc3["proxy-providers"], "pp"); len(pp3) != 0 {
		t.Fatalf("expected empty proxy-providers, got %v\n%s", pp3, out3)
	}
	for _, g := range yamlList(t, doc3["proxy-groups"], "groups") {
		gm := yamlMap(t, g, "group")
		if gm["name"] == "🇯🇵 日本节点" {
			t.Fatalf("empty region group must be pruned\n%s", out3)
		}
		if use, ok := gm["use"]; ok {
			for _, u := range yamlStrList(t, use, "use") {
				if u == "sub1" {
					t.Fatalf("dangling sub1 in group %v\n%s", gm["name"], out3)
				}
			}
		}
	}
}

func TestReplaceRulesQuotedKeysAndTrailingComments(t *testing.T) {
	cfg := `mixed-port: 7890
proxy-groups:
  - name: "🚀 默认代理"
    type: select
    proxies: [DIRECT]
  - name: "🐟 漏网之鱼"
    type: select
    proxies: ["🚀 默认代理"]
"rule-providers": {old: {type: file, behavior: domain, path: ./old.yaml}}
# 隧道段注释保留
tunnels:
  - tcp/udp,127.0.0.1:6553,114.114.114.114:53,DIRECT
"rules": ["MATCH,🐟 漏网之鱼"]
# 文末注释保留
`
	out, err := replaceRulesSectionInConfig(cfg, defaultRulesState())
	if err != nil {
		t.Fatal(err)
	}
	doc := mustParseYAML(t, out) // 引号键漏检会生成重复 rules: 在此报错
	if doc["tunnels"] == nil {
		t.Fatalf("tunnels section lost\n%s", out)
	}
	if !strings.Contains(out, "# 隧道段注释保留") {
		t.Fatalf("trailing section comment lost\n%s", out)
	}
	if !strings.Contains(out, "# 文末注释保留") {
		t.Fatalf("end-of-file comment lost\n%s", out)
	}
	rules := yamlStrList(t, doc["rules"], "rules")
	if rules[len(rules)-1] != "MATCH,🐟 漏网之鱼" {
		t.Fatalf("unexpected final rule %q", rules[len(rules)-1])
	}
}

func TestCFAutoDirectFlowParentAndNestedFalsePositive(t *testing.T) {
	// 嵌套同名键不算定义
	nested := "rule-providers:\n  other:\n    type: file\n    cf-auto-direct: nested-value\nrules:\n  - MATCH,DIRECT\n"
	if hasCFAutoDirectProviderDef(nested) {
		t.Fatal("nested cf-auto-direct key must not count as provider definition")
	}
	// flow 父级真定义
	flow := "rule-providers: {cf-auto-direct: {type: file, behavior: domain, path: ./rules/cf-auto-direct.yaml}, other: {type: file}}\nrules:\n  - MATCH,DIRECT\n"
	if !hasCFAutoDirectProviderDef(flow) {
		t.Fatal("flow parent cf-auto-direct definition must be detected")
	}
	// 引号父级
	quoted := "\"rule-providers\":\n  cf-auto-direct:\n    type: file\n"
	if !hasCFAutoDirectProviderDef(quoted) {
		t.Fatal("quoted parent cf-auto-direct must be detected")
	}
	// 其它段中的 RULE-SET 字样不算规则行
	other := "sniffer:\n  skip-domain:\n    - \"RULE-SET,cf-auto-direct,DIRECT\"\nrules:\n  - MATCH,DIRECT\n"
	if hasCFAutoDirectRuleLine(other) {
		t.Fatal("RULE-SET mention outside rules section must not count")
	}

	// ensure：flow 父级无 cf 时注入且不重复、幂等
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.yaml")
	orig := *mihomoCfgPath
	*mihomoCfgPath = cfgPath
	t.Cleanup(func() { *mihomoCfgPath = orig })
	cases := map[string]string{
		"flow parent":  "rule-providers: {other: {type: file, behavior: domain, path: ./other.yaml}}\nrules:\n  - RULE-SET,mrs-gfw,DIRECT\n  - MATCH,DIRECT\n",
		"quoted keys":  "\"rule-providers\":\n  other:\n    type: file\n\"rules\":\n  - MATCH,DIRECT\n",
		"no providers": "mixed-port: 7890\nrules:\n  - MATCH,DIRECT\n",
		"flow rules":   "rule-providers:\n  other:\n    type: file\nrules: [\"RULE-SET,mrs-gfw,DIRECT\", \"MATCH,DIRECT\"]\n",
		"nested false": nested,
	}
	for name, cfg := range cases {
		if err := os.WriteFile(cfgPath, []byte(cfg), 0o600); err != nil {
			t.Fatal(err)
		}
		if !ensureCFAutoDirectInMihomoConfig() {
			t.Fatalf("%s: ensure should report change", name)
		}
		b, _ := os.ReadFile(cfgPath)
		doc := mustParseYAML(t, string(b))
		rp := yamlMap(t, doc["rule-providers"], "rule-providers")
		if rp["cf-auto-direct"] == nil {
			t.Fatalf("%s: cf-auto-direct provider not injected\n%s", name, b)
		}
		if !hasCFAutoDirectRuleLine(string(b)) {
			t.Fatalf("%s: cf-auto-direct rule not injected\n%s", name, b)
		}
		if ensureCFAutoDirectInMihomoConfig() {
			t.Fatalf("%s: ensure must be idempotent", name)
		}
	}
}

func TestSyncECMPFlowProxiesQuotedAndRemoval(t *testing.T) {
	st := ECMPState{Items: []ECMPItem{{
		ID: "e1", Name: "ecmp-1", Group: "🚀 默认代理", Enabled: true, LocalPort: 18081,
		ProxyTemplate: map[string]any{"type": "vless", "uuid": "00000000-0000-0000-0000-000000000000"},
	}}}
	cases := map[string]string{
		"flow non-empty": `mixed-port: 7890
proxies: [{name: "my-static", type: ss, server: 1.2.3.4, port: 443, cipher: aes-256-gcm, password: secret}]
proxy-groups:
  - name: "🚀 默认代理"
    type: select
    proxies: ["my-static"]
`,
		"quoted flow": `mixed-port: 7890
"proxies": [{name: "my-static", type: ss, server: 1.2.3.4, port: 443, cipher: aes-256-gcm, password: secret}]
"proxy-groups":
  - name: "🚀 默认代理"
    type: select
    proxies: ["my-static"]
`,
		"quoted block": `mixed-port: 7890
"proxies":
  - name: "my-static"
    type: ss
    server: 1.2.3.4
    port: 443
    cipher: aes-256-gcm
    password: secret
proxy-groups:
  - {name: "🚀 默认代理", type: select, proxies: ["my-static"]}
`,
		"flow groups": `mixed-port: 7890
proxies:
  - name: "my-static"
    type: ss
    server: 1.2.3.4
    port: 443
    cipher: aes-256-gcm
    password: secret
proxy-groups: [{name: "🚀 默认代理", type: select, proxies: ["my-static"]}]
`,
	}
	for name, cfg := range cases {
		out := syncECMPToMihomoConfig(cfg, st)
		doc := mustParseYAML(t, out) // 重复 proxies: 键在此报错
		var proxyNames []string
		for _, p := range yamlList(t, doc["proxies"], "proxies") {
			proxyNames = append(proxyNames, yamlMap(t, p, "proxy")["name"].(string))
		}
		if len(proxyNames) != 2 || proxyNames[0] != "my-static" || proxyNames[1] != "ecmp-1" {
			t.Fatalf("%s: proxies=%v\n%s", name, proxyNames, out)
		}
		members := yamlStrList(t, groupByName(t, doc, "🚀 默认代理")["proxies"], "group proxies")
		if len(members) != 2 || members[1] != "ecmp-1" {
			t.Fatalf("%s: group members=%v\n%s", name, members, out)
		}
		// 二次同步幂等
		out2 := syncECMPToMihomoConfig(out, st)
		doc2 := mustParseYAML(t, out2)
		if got := len(yamlList(t, doc2["proxies"], "proxies")); got != 2 {
			t.Fatalf("%s: second sync proxies=%d\n%s", name, got, out2)
		}
		// 全部禁用后托管条目与组成员都移除，用户节点保留
		out3 := syncECMPToMihomoConfig(out, ECMPState{})
		doc3 := mustParseYAML(t, out3)
		if got := len(yamlList(t, doc3["proxies"], "proxies")); got != 1 {
			t.Fatalf("%s: after removal proxies=%d\n%s", name, got, out3)
		}
		members3 := yamlStrList(t, groupByName(t, doc3, "🚀 默认代理")["proxies"], "group proxies")
		if len(members3) != 1 || members3[0] != "my-static" {
			t.Fatalf("%s: after removal members=%v\n%s", name, members3, out3)
		}
	}
}

func TestSyncCoreSelectorGroupsFlowAndMissingDefault(t *testing.T) {
	// flow 核心组同步 + use block 残留清理
	cfg := `proxy-providers:
  sub1:
    type: http
    url: "https://example.com/1"
proxy-groups:
  - {name: "🚀 默认代理", type: select, proxies: [DIRECT], use: [oldsub]}
  - name: "🇯🇵 日本节点"
    type: select
    use: [sub1]
    filter: "JP"
  - name: "🐟 漏网之鱼"
    type: select
    use:
      - oldsub
    proxies:
      - DIRECT
`
	out := syncCoreSelectorGroups(cfg)
	doc := mustParseYAML(t, out)
	def := groupByName(t, doc, "🚀 默认代理")
	if use := yamlStrList(t, def["use"], "use"); len(use) != 1 || use[0] != "sub1" {
		t.Fatalf("flow core group use=%v\n%s", use, out)
	}
	members := yamlStrList(t, def["proxies"], "proxies")
	if len(members) != 2 || members[0] != "🇯🇵 日本节点" || members[1] != "DIRECT" {
		t.Fatalf("flow core group members=%v (DIRECT must be last)\n%s", members, out)
	}
	fin := groupByName(t, doc, "🐟 漏网之鱼")
	if use := yamlStrList(t, fin["use"], "use"); len(use) != 1 || use[0] != "sub1" {
		t.Fatalf("block use residual not cleaned: %v\n%s", use, out)
	}
	// 缺 🚀 时 🐟 成员不引用它
	cfg2 := `proxy-groups:
  - name: "🇯🇵 日本节点"
    type: select
    proxies: [DIRECT]
  - name: "🐟 漏网之鱼"
    type: select
    proxies: ["🚀 默认代理", DIRECT]
`
	out2 := syncCoreSelectorGroups(cfg2)
	doc2 := mustParseYAML(t, out2)
	for _, m := range yamlStrList(t, groupByName(t, doc2, "🐟 漏网之鱼")["proxies"], "proxies") {
		if m == "🚀 默认代理" {
			t.Fatalf("dangling 🚀 默认代理 in final members\n%s", out2)
		}
	}
}

func TestLoadRulesStateCorruptEmptyNoResurrect(t *testing.T) {
	tmp := t.TempDir()
	p := filepath.Join(tmp, "rules-state.json")
	origPath := *rulesStatePath
	*rulesStatePath = p
	t.Cleanup(func() { *rulesStatePath = origPath })

	for _, raw := range []string{"{broken", "", "[]", "null", `{"items":null}`, `{"items":[]}`} {
		if err := os.WriteFile(p, []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		_ = os.Remove(p + ".corrupt")
		got := loadRulesState()
		if len(got.Items) != 0 {
			t.Fatalf("state %q must load empty, got %d items (default resurrection)", raw, len(got.Items))
		}
		after, _ := os.ReadFile(p)
		if string(after) != raw {
			t.Fatalf("state %q must not be overwritten with defaults on load, now %q", raw, after)
		}
	}
	// .corrupt 只保留首次原件
	if err := os.WriteFile(p, []byte("{first"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(p + ".corrupt")
	_ = loadRulesState()
	if err := os.WriteFile(p, []byte("{second"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = loadRulesState()
	corrupt, _ := os.ReadFile(p + ".corrupt")
	if string(corrupt) != "{first" {
		t.Fatalf(".corrupt must keep first original, got %q", corrupt)
	}
	// 文件不存在（全新安装）才播种默认并落盘
	_ = os.Remove(p)
	got := loadRulesState()
	if len(got.Items) == 0 {
		t.Fatal("fresh install must seed default rules")
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("fresh install defaults must be persisted: %v", err)
	}
}

func TestBusinessGroupAddDeleteQuotedAndNoFinal(t *testing.T) {
	cfg := `proxy-providers: {sub1: {type: http, url: "https://example.com/1"}}
proxy-groups:
  - name: 业务组甲
    type: select
    proxies: [DIRECT]
  - name: "🚀 默认代理"
    type: select
    proxies: [DIRECT]
`
	if _, err := addBusinessGroupToConfig(cfg, "业务组甲", nil); err == nil {
		t.Fatal("adding existing unquoted group must error")
	}
	out, err := addBusinessGroupToConfig(cfg, "新业务组", nil)
	if err != nil {
		t.Fatal(err)
	}
	doc := mustParseYAML(t, out)
	ng := groupByName(t, doc, "新业务组")
	if use := yamlStrList(t, ng["use"], "use"); len(use) != 1 || use[0] != "sub1" {
		t.Fatalf("business group use=%v\n%s", use, out)
	}
	outD, err := deleteBusinessGroupFromConfig(out, "业务组甲")
	if err != nil {
		t.Fatal(err)
	}
	docD := mustParseYAML(t, outD)
	for _, g := range yamlList(t, docD["proxy-groups"], "groups") {
		if yamlMap(t, g, "group")["name"] == "业务组甲" {
			t.Fatalf("unquoted group delete failed\n%s", outD)
		}
	}
	// flow 条目组删除
	flowCfg := "proxy-groups: [{name: \"业务组乙\", type: select, proxies: [DIRECT]}, {name: \"🚀 默认代理\", type: select, proxies: [DIRECT]}]\n"
	outF, err := deleteBusinessGroupFromConfig(flowCfg, "业务组乙")
	if err != nil {
		t.Fatal(err)
	}
	docF := mustParseYAML(t, outF)
	if len(yamlList(t, docF["proxy-groups"], "groups")) != 1 {
		t.Fatalf("flow group delete failed\n%s", outF)
	}
}

func TestManualFileProviderFlowParent(t *testing.T) {
	cfg := `proxy-providers: {sub1: {type: http, url: "https://example.com/1"}}
proxy-groups:
  - name: "🇯🇵 日本节点"
    type: select
    use: [sub1]
    filter: "JP"
`
	out, err := ensureFileProviderInConfig(cfg, "manual-nodes", "./providers/manual-nodes.yaml", true)
	if err != nil {
		t.Fatal(err)
	}
	doc := mustParseYAML(t, out)
	if yamlMap(t, doc["proxy-providers"], "pp")["manual-nodes"] == nil {
		t.Fatalf("manual provider not added to flow parent\n%s", out)
	}
	if use := yamlStrList(t, groupByName(t, doc, "🇯🇵 日本节点")["use"], "use"); len(use) != 2 {
		t.Fatalf("region use after manual add=%v", use)
	}
	out2, err := ensureFileProviderInConfig(out, "manual-nodes", "./providers/manual-nodes.yaml", false)
	if err != nil {
		t.Fatal(err)
	}
	doc2 := mustParseYAML(t, out2)
	if yamlMap(t, doc2["proxy-providers"], "pp")["manual-nodes"] != nil {
		t.Fatalf("manual provider not removed\n%s", out2)
	}
	if use := yamlStrList(t, groupByName(t, doc2, "🇯🇵 日本节点")["use"], "use"); len(use) != 1 || use[0] != "sub1" {
		t.Fatalf("region use after manual remove=%v", use)
	}
}

func TestInboundExportYAMLEscaping(t *testing.T) {
	it := InboundItem{Name: `回家 "通道"`, Protocol: "mixed", Username: `u"x`, Secret: `p\y`, Port: 10888}
	_, clashYAML, _ := buildHomeExportConfigs(it, "example.com", 10888, "192.168.0.0/24", "home_proxy")
	doc := mustParseYAML(t, clashYAML)
	proxies := yamlList(t, doc["proxies"], "proxies")
	p0 := yamlMap(t, proxies[0], "proxy")
	if p0["name"] != `🏠 回家 "通道"` || p0["username"] != `u"x` || p0["password"] != `p\y` {
		t.Fatalf("export escaping round-trip failed: %v\n%s", p0, clashYAML)
	}
}

func TestConfigGenEdgeLayouts(t *testing.T) {
	// name 非首键 + use 在 name 前
	cfg := `proxy-groups:
  - type: select
    use: [sub1]
    filter: "JP"
    name: "🇯🇵 日本节点"
`
	out := updateRegionUseList(cfg, "sub2", true, "")
	doc := mustParseYAML(t, out)
	if use := yamlStrList(t, groupByName(t, doc, "🇯🇵 日本节点")["use"], "use"); len(use) != 2 {
		t.Fatalf("name-not-first region use=%v\n%s", use, out)
	}
	// rule-providers 在文件首行
	cfg2 := "rule-providers:\n  old:\n    type: file\nrules:\n  - MATCH,DIRECT\n"
	out2, err := replaceRulesSectionInConfig(cfg2, RulesState{Items: []RuleItem{}})
	if err != nil {
		t.Fatal(err)
	}
	doc2 := mustParseYAML(t, out2)
	rules2 := yamlStrList(t, doc2["rules"], "rules")
	if rules2[len(rules2)-1] != "MATCH,DIRECT" {
		t.Fatalf("head-of-file rules section: %v\n%s", rules2, out2)
	}
	// ECMP 跨行 flow proxies
	cfg3 := `proxies: [
  {name: "a-node", type: ss, server: 1.2.3.4, port: 443, cipher: aes-256-gcm, password: secret},
  {name: "b-node", type: ss, server: 5.6.7.8, port: 443, cipher: aes-256-gcm, password: secret}
]
proxy-groups:
  - name: "🚀 默认代理"
    type: select
    proxies: ["a-node"]
`
	st := ECMPState{Items: []ECMPItem{{
		ID: "e1", Name: "ecmp-1", Group: "🚀 默认代理", Enabled: true, LocalPort: 18081,
		ProxyTemplate: map[string]any{"type": "vless", "uuid": "00000000-0000-0000-0000-000000000000"},
	}}}
	out3 := syncECMPToMihomoConfig(cfg3, st)
	doc3 := mustParseYAML(t, out3)
	if got := len(yamlList(t, doc3["proxies"], "proxies")); got != 3 {
		t.Fatalf("multi-line flow proxies=%d\n%s", got, out3)
	}
	// 无 proxy-providers 段时加订阅新建整段
	cfg4 := "proxy-groups:\n  - name: \"🇯🇵 日本节点\"\n    type: select\n    proxies: [DIRECT]\n    filter: \"JP\"\n"
	out4, err := addProviderToConfig(cfg4, "sub1", "https://example.com/1", 3600, true)
	if err != nil {
		t.Fatal(err)
	}
	doc4 := mustParseYAML(t, out4)
	if yamlMap(t, doc4["proxy-providers"], "pp")["sub1"] == nil {
		t.Fatalf("provider section not created\n%s", out4)
	}
	if use := yamlStrList(t, groupByName(t, doc4, "🇯🇵 日本节点")["use"], "use"); len(use) != 1 || use[0] != "sub1" {
		t.Fatalf("region use after create=%v\n%s", use, out4)
	}
}
