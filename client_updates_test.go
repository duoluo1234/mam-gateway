package main

import "testing"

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
