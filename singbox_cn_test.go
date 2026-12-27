package main

import "testing"

func TestParseCNRouteLists(t *testing.T) {
	suffixes, exact := parseCNRouteLists(`
# comment
Example.COM
example.com
domain:suffix.cn
full:exact.example
full:exact.example
.dot.example
+.plus.example
bad domain
bad/domain
inline.example # trailing comment
full:Bad.Entry
`)
	wantSuffix := []string{"example.com", "suffix.cn", "dot.example", "plus.example", "inline.example"}
	if len(suffixes) != len(wantSuffix) {
		t.Fatalf("suffixes = %v, want %v", suffixes, wantSuffix)
	}
	for i, want := range wantSuffix {
		if suffixes[i] != want {
			t.Fatalf("suffixes[%d] = %q, want %q", i, suffixes[i], want)
		}
	}
	if len(exact) != 2 || exact[0] != "exact.example" || exact[1] != "bad.entry" {
		t.Fatalf("exact = %v", exact)
	}
}

func TestMRSURLToSRS(t *testing.T) {
	cases := map[string]string{
		"https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/meta/geo/geosite/cn.mrs": "https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/sing/geo/geosite/cn.srs",
		"https://example.com/custom.mrs": "https://example.com/custom.mrs",
		"https://example.com/rules.yaml": "https://example.com/rules.yaml",
	}
	for in, want := range cases {
		if got := mrsURLToSRS(in); got != want {
			t.Errorf("mrsURLToSRS(%q) = %q, want %q", in, got, want)
		}
	}
}
