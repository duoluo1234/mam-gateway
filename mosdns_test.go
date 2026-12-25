package main

import (
	"strings"
	"testing"
)

func TestRenderMosDNSYAML_FakeIP(t *testing.T) {
	cfg := defaultMosDNSConfig()
	cfg.Mode = "fakeip"
	cfg.DropForeignAAAA = true
	y := renderMosDNSYAML(cfg)

	mustContain := []string{
		"http: \"127.0.0.1:9099\"",
		"type: domain_set",
		"type: ip_set",
		"type: cache",
		"exec: metrics_collector main",
		"udp://127.0.0.1:7874",
		"matches: qtype 28",
		"exec: $forward_fakeip",
		"listen: \":53\"",
	}
	for _, s := range mustContain {
		if !strings.Contains(y, s) {
			t.Fatalf("Fake-IP YAML missing %q", s)
		}
	}
}

func TestRenderMosDNSYAML_RealIP(t *testing.T) {
	cfg := defaultMosDNSConfig()
	cfg.Mode = "realip"
	cfg.IPv6Policy = "allow_all"
	cfg.DropForeignAAAA = false
	y := renderMosDNSYAML(cfg)

	if strings.Contains(y, "matches: qtype 28") {
		t.Fatalf("Real-IP YAML with IPv6Policy=allow_all should not contain qtype 28 drop")
	}
	if !strings.Contains(y, "exec: goto query_foreign") {
		t.Fatalf("Real-IP YAML should route unknown domains directly to query_foreign to prevent DNS leak")
	}
	if !strings.Contains(y, "socks5: \"127.0.0.1:7890\"") {
		t.Fatalf("Real-IP YAML missing foreign upstream socks5 proxy")
	}
}

func TestRenderMosDNSYAML_RulesAndSwitches(t *testing.T) {
	cfg := defaultMosDNSConfig()
	cfg.EnableAdBlock = true
	cfg.EnableMicrosoftCN = true
	cfg.EnableAppleCN = true
	cfg.EnableGoogleCN = true
	cfg.BlockSpecialQTypes = true
	cfg.CacheEnabled = false
	cfg.IPv6Policy = "drop_all"
	y := renderMosDNSYAML(cfg)

	mustContain := []string{
		"tag: ad_block",
		"qname $ad_block",
		"tag: microsoft_cn",
		"qname $microsoft_cn",
		"tag: apple_cn",
		"tag: google_cn",
		"tag: geosite_non_cn",
		"tag: realip_domains",
		"tag: pcdn_domains",
		"matches: qtype 64 65",
		"matches: qtype 28",
	}
	for _, s := range mustContain {
		if !strings.Contains(y, s) {
			t.Fatalf("RulesAndSwitches YAML missing %q", s)
		}
	}
	if strings.Contains(y, "type: cache") {
		t.Fatalf("YAML with CacheEnabled=false should not declare cache plugin")
	}
}

func TestRenderMosDNSYAML_RealIPGeoIPAndCustom(t *testing.T) {
	cfg := defaultMosDNSConfig()
	cfg.Mode = "realip-geoip"
	cfg.ForeignUpstreams[0].ProxyNode = "🇯🇵 日本节点"
	cfg.CustomRuleSets = []MosDNSRemoteRuleSet{
		{ID: "my_direct", Name: "自定义直连", Action: "direct", URL: "https://example.com/list.txt", Enabled: true},
	}
	y := renderMosDNSYAML(cfg)

	mustContain := []string{
		"exec: $forward_remote",
		"matches: \"!resp_ip $geoip_cn\"",
		"exec: query_summary learn_cn",
		"tag: learned_cn",
		"socks5: \"127.0.0.1:17891\"",
		"tag: custom_rs_my_direct",
		"qname $custom_rs_my_direct",
	}
	for _, s := range mustContain {
		if !strings.Contains(y, s) {
			t.Fatalf("RealIPGeoIP/Custom YAML missing %q", s)
		}
	}
	got := extractLearnCNDomains(`2026-12-25T23:00:00+0800 INFO learn_cn {"query": "new-cn-site.example.cn. IN A"}`)
	if len(got) != 1 || got[0] != "new-cn-site.example.cn" {
		t.Fatalf("extractLearnCNDomains got %v, want [new-cn-site.example.cn]", got)
	}

	// 验证关闭 BlockSpecialQTypes 时，query_foreign 仍强制屏蔽 Type64/65
	cfg2 := defaultMosDNSConfig()
	cfg2.BlockSpecialQTypes = false
	y2 := renderMosDNSYAML(cfg2)
	if !strings.Contains(y2, "matches: qtype 64 65") {
		t.Fatalf("query_foreign must always block qtype 64 65 even when BlockSpecialQTypes=false")
	}
}
