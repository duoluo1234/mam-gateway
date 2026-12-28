package main

import (
	"net/http"
	"testing"
)

func TestIsSameOriginRequest(t *testing.T) {
	reqSame, _ := http.NewRequest("POST", "http://192.168.0.250/api/mam/updates/check", nil)
	reqSame.Host = "192.168.0.250"
	reqSame.Header.Set("Origin", "http://192.168.0.250")
	if !isSameOriginRequest(reqSame) {
		t.Fatal("expected same-origin request to pass")
	}

	reqEvil, _ := http.NewRequest("POST", "http://192.168.0.250/api/mam/updates/check", nil)
	reqEvil.Host = "192.168.0.250"
	reqEvil.Header.Set("Origin", "http://evil.example")
	if isSameOriginRequest(reqEvil) {
		t.Fatal("expected cross-origin Origin header to be rejected")
	}

	reqRefEvil, _ := http.NewRequest("POST", "http://192.168.0.250/api/mam/updates/check", nil)
	reqRefEvil.Host = "192.168.0.250"
	reqRefEvil.Header.Set("Referer", "https://attacker.test/phish")
	if isSameOriginRequest(reqRefEvil) {
		t.Fatal("expected cross-origin Referer header to be rejected")
	}

	reqCLI, _ := http.NewRequest("POST", "http://192.168.0.250/api/mam/updates/check", nil)
	reqCLI.Host = "192.168.0.250"
	if !isSameOriginRequest(reqCLI) {
		t.Fatal("expected local CLI request without Origin/Referer to pass")
	}
}

func TestFormatChineseISPName(t *testing.T) {
	if got := formatChineseISPName("Chinanet", "China Telecom"); got != "电信" {
		t.Fatalf("got %s want 电信", got)
	}
	if got := formatChineseISPName("China Unicom", ""); got != "联通" {
		t.Fatalf("got %s want 联通", got)
	}
	if got := formatChineseISPName("China Mobile", ""); got != "移动" {
		t.Fatalf("got %s want 移动", got)
	}
}

func TestClassifyConnectionChains(t *testing.T) {
	cases := []struct {
		chains     []string
		wantProxy  bool
		wantDirect bool
	}{
		{[]string{"SG-VQv6", "🇸🇬 新加坡节点", "🤖 AI 服务"}, true, false},
		{[]string{"JP-VLESS", "🚀 默认代理"}, true, false},
		{[]string{"DIRECT"}, false, true},
		{[]string{"DIRECT", "🐟 漏网之鱼"}, false, true},
		{[]string{"REJECT"}, false, false},
		{[]string{"REJECT-DROP", "🛑 广告拦截"}, false, false},
		{[]string{}, false, false},
	}
	for _, tc := range cases {
		gp, gd := classifyConnectionChains(tc.chains)
		if gp != tc.wantProxy || gd != tc.wantDirect {
			t.Fatalf("chains=%v: got (proxy=%v,direct=%v), want (%v,%v)", tc.chains, gp, gd, tc.wantProxy, tc.wantDirect)
		}
	}
}

func TestCompareCoreVersion(t *testing.T) {
	// Git describe exact tag must NOT trigger false update
	if cur, lat, up := compareCoreVersion("v5.3.4-0-gb732318", "v5.3.4"); up || cur != "v5.3.4" || lat != "v5.3.4" {
		t.Fatalf("unexpected mosdns same-version result: cur=%s lat=%s up=%v", cur, lat, up)
	}
	// Newer patch version must trigger update
	if _, _, up := compareCoreVersion("v5.3.3-0-gabcdef", "v5.3.4"); !up {
		t.Fatalf("expected mosdns update from v5.3.3 to v5.3.4")
	}
	// Mihomo full banner parsing
	if cur, lat, up := compareCoreVersion("Mihomo Meta v1.19.35 linux amd64 with go1.26.12", "v1.19.35"); up || cur != "v1.19.35" || lat != "v1.19.35" {
		t.Fatalf("unexpected mihomo same-version result: cur=%s lat=%s up=%v", cur, lat, up)
	}
	if _, _, up := compareCoreVersion("Mihomo Meta v1.19.20 linux amd64", "v1.19.35"); !up {
		t.Fatalf("expected mihomo update from 1.19.20 to 1.19.35")
	}
	// sing-box version comparison
	if _, _, up := compareCoreVersion("v1.14.9", "v1.15.0"); !up {
		t.Fatalf("expected sing-box update from 1.14.9 to 1.15.0")
	}
	if _, _, up := compareCoreVersion("v1.14.9", "v1.14.8"); up {
		t.Fatalf("downgrade must not report has_update")
	}
}
