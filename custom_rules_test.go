package main

import (
	"reflect"
	"testing"
)

func TestCustomDomainRoundTripPreservesExact(t *testing.T) {
	formatted := formatPayloadYAML([]string{"exact:example.com", "+.example.org", "plain.example"})
	got := parsePayloadYAML(formatted)
	want := []string{"exact:example.com", "+.example.org", "+.plain.example"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("round-trip = %v, want %v\n%s", got, want, formatted)
	}

	rewritten := formatPayloadYAML(got)
	again := parsePayloadYAML(rewritten)
	if !reflect.DeepEqual(again, want) {
		t.Fatalf("second round-trip = %v, want %v\n%s", again, want, rewritten)
	}
}

func TestExactEntryDoesNotMatchSubdomain(t *testing.T) {
	if !customEntryMatches("example.com", "exact:example.com") {
		t.Fatal("exact entry should match its own host")
	}
	if customEntryMatches("www.example.com", "exact:example.com") {
		t.Fatal("exact entry must not match a subdomain")
	}
	if !customEntryMatches("www.example.com", "+.example.com") {
		t.Fatal("suffix entry should match a subdomain")
	}
}

func TestExtractPureDomainRuleExact(t *testing.T) {
	cases := map[string]string{
		"exact:example.com":         "full:example.com",
		"full:example.com":          "full:example.com",
		"domain:example.com":        "domain:example.com",
		"+.example.com":             "domain:example.com",
		"DOMAIN,example.com":        "full:example.com",
		"DOMAIN-SUFFIX,example.com": "domain:example.com",
		"example.com":               "domain:example.com",
	}
	for in, want := range cases {
		got, ok := extractPureDomainRule(in)
		if !ok || got != want {
			t.Errorf("extractPureDomainRule(%q) = %q, %v; want %q, true", in, got, ok, want)
		}
	}
}

func TestMergeProxyCustomEntriesRemovesAndPreservesManual(t *testing.T) {
	existing := []string{"+.manual.com", "+.old.com", "exact:keep.com", "+.keep.org"}
	oldContent := "domain:old.com\ndomain:keep.com\ndomain:keep.org\nfull:gone.com\n"
	newContent := "domain:keep.com\ndomain:keep.org\ndomain:new.com\n"
	got, changed := mergeProxyCustomEntries(existing, oldContent, newContent)
	want := []string{"+.manual.com", "exact:keep.com", "+.keep.org", "+.keep.com", "+.new.com"}
	if !changed {
		t.Fatal("expected entries to change")
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("merged = %v, want %v", got, want)
	}
}

func TestSplitCustomDomains(t *testing.T) {
	suffixes, exact := splitCustomDomains([]string{"exact:a.example", "+.b.example", "c.example"})
	if !reflect.DeepEqual(suffixes, []string{"b.example", "c.example"}) {
		t.Fatalf("suffixes = %v", suffixes)
	}
	if !reflect.DeepEqual(exact, []string{"a.example"}) {
		t.Fatalf("exact = %v", exact)
	}
}
