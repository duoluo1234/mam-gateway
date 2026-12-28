package main

import (
	"strings"
	"testing"
)

func TestSyncECMPToMihomoPreservesGroupProxies(t *testing.T) {
	cfg := `proxy-groups:
  - name: "🇺🇸 美国节点"
    type: select
    use: [manual-yaml, sub222]
    proxies:
      - DIRECT
  - name: "Other"
    type: select
    proxies: ["A"]
rule-providers:
  custom-direct:
    type: file
`
	item := ECMPItem{
		ID:        "ecmp-test",
		Name:      "⚡ node-ECMP",
		Group:     "🇺🇸 美国节点",
		Enabled:   true,
		LocalPort: 55588,
		ProxyTemplate: map[string]any{
			"name":   "template",
			"type":   "trojan",
			"server": "example.com",
			"port":   443,
		},
	}
	out := syncECMPToMihomoConfig(cfg, ECMPState{Items: []ECMPItem{item}})
	if !strings.Contains(out, ecmpManagedProxiesBegin) || !strings.Contains(out, `"name":"⚡ node-ECMP"`) {
		t.Fatalf("managed ECMP proxy block missing:\n%s", out)
	}
	if strings.Contains(out, "    proxies:\n      - DIRECT") {
		t.Fatalf("multiline proxies list was left in place, creating a duplicate key:\n%s", out)
	}
	if !strings.Contains(out, `    proxies: ["DIRECT", "⚡ node-ECMP"]`) {
		t.Fatalf("ECMP proxy was not merged with existing DIRECT fallback:\n%s", out)
	}
	if strings.Count(out, `    proxies: ["DIRECT", "⚡ node-ECMP"]`) != 1 {
		t.Fatalf("unexpected duplicate group proxies entries:\n%s", out)
	}
	usStart := strings.Index(out, `  - name: "🇺🇸 美国节点"`)
	otherStart := strings.Index(out, `  - name: "Other"`)
	if usStart < 0 || otherStart <= usStart {
		t.Fatalf("group sections missing:\n%s", out)
	}
	if got := strings.Count(out[usStart:otherStart], "    proxies:"); got != 1 {
		t.Fatalf("US group has %d proxies keys, want 1:\n%s", got, out[usStart:otherStart])
	}
	if !strings.Contains(out[otherStart:], `    proxies: ["A"]`) {
		t.Fatalf("unrelated group was modified:\n%s", out[otherStart:])
	}

	// Deleting the ECMP item must remove its proxy from the group while
	// preserving the pre-existing DIRECT fallback.
	cleaned := syncECMPToMihomoConfig(out, ECMPState{})
	if strings.Contains(cleaned, ecmpManagedProxiesBegin) || strings.Contains(cleaned, "node-ECMP") {
		t.Fatalf("ECMP item was not fully removed:\n%s", cleaned)
	}
	if !strings.Contains(cleaned, `    proxies: ["DIRECT"]`) {
		t.Fatalf("pre-existing DIRECT fallback was lost:\n%s", cleaned)
	}
	usStart = strings.Index(cleaned, `  - name: "🇺🇸 美国节点"`)
	otherStart = strings.Index(cleaned, `  - name: "Other"`)
	if got := strings.Count(cleaned[usStart:otherStart], "    proxies:"); got != 1 {
		t.Fatalf("US group has %d proxies keys after cleanup, want 1:\n%s", got, cleaned[usStart:otherStart])
	}
}

func TestSyncECMPToMihomoHandlesInlineAndNoGroupEntry(t *testing.T) {
	cfg := `proxy-groups:
  - name: "🇭🇰 香港节点"
    type: select
    proxies: ["DIRECT"]
  - name: "🇯🇵 日本节点"
    type: select
    use: [sub]
rule-providers:
  x:
    type: file
`
	item := ECMPItem{
		ID:      "ecmp-test-2",
		Name:    "⚡ hk-ECMP",
		Group:   "🇭🇰 香港节点",
		Enabled: true, LocalPort: 55588,
		ProxyTemplate: map[string]any{"type": "trojan", "server": "example.com", "port": 443},
	}
	out := syncECMPToMihomoConfig(cfg, ECMPState{Items: []ECMPItem{item}})
	if !strings.Contains(out, `    proxies: ["DIRECT", "⚡ hk-ECMP"]`) {
		t.Fatalf("inline proxies list was not merged:\n%s", out)
	}
	if strings.Count(out, "    proxies:") != 1 {
		t.Fatalf("unexpected proxies keys in groups:\n%s", out)
	}
}
