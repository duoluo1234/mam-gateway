package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDNSLearnerRecordPruneAndFlush(t *testing.T) {
	tmp := t.TempDir()
	oldState := dnsLearnerStatePath
	oldRules := dnsLearnerRulesDir
	dnsLearnerStatePath = filepath.Join(tmp, "dns-learner.json")
	dnsLearnerRulesDir = filepath.Join(tmp, "rules")
	t.Cleanup(func() {
		dnsLearnerStatePath = oldState
		dnsLearnerRulesDir = oldRules
	})

	st := defaultDNSLearnerState()
	st.TTLSeconds = 3600
	st.MaxEntries = 2
	now := int64(100000)

	// Record direct, proxy, override
	if added, _ := recordLearnedDomain(st, "a.cn-test.com.", learnerCatDirect, "learn_cn", now-4000); !added {
		t.Fatal("expected a.cn-test.com added")
	}
	recordLearnedDomain(st, "b.cn-test.com", learnerCatDirect, "learn_cn", now-100)
	recordLearnedDomain(st, "c.cn-test.com", learnerCatDirect, "learn_cn", now-50)
	recordLearnedDomain(st, "d.cn-test.com", learnerCatDirect, "learn_cn", now-10)
	recordLearnedDomain(st, "p.global-test.com", learnerCatProxy, "learn_proxy", now)
	// First learn_override hit should stay in candidates and NOT promote yet
	if added, changed := recordLearnedDomain(st, "ov.cn-broken.com", learnerCatOverride, "learn_override", now); added || changed {
		t.Fatal("single learn_override hit must not immediately promote to override table")
	}
	if _, exists := st.Entries["ov.cn-broken.com"]; exists {
		t.Fatal("ov.cn-broken.com should wait for threshold=2 before entering Entries")
	}
	// Second learn_override hit reaches threshold=2 and promotes
	if added, _ := recordLearnedDomain(st, "ov.cn-broken.com", learnerCatOverride, "learn_override", now+5); !added {
		t.Fatal("second learn_override hit should promote ov.cn-broken.com to override table")
	}

	// Pin an old entry so TTL/LRU never evicts it
	st.Entries["b.cn-test.com"].Pinned = true
	st.Entries["b.cn-test.com"].LastHit = now - 99999

	// Automatic observation must not overwrite pinned entry category
	recordLearnedDomain(st, "b.cn-test.com", learnerCatProxy, "learn_proxy", now)
	if st.Entries["b.cn-test.com"].Category != learnerCatDirect {
		t.Fatalf("pinned entry should keep direct category, got %s", st.Entries["b.cn-test.com"].Category)
	}

	// Prune: a.cn-test.com expires by TTL; unpinned direct has c & d (<= MaxEntries=2)
	pruned := pruneDNSLearnerState(st, now)
	if pruned != 1 {
		t.Fatalf("expected 1 pruned (TTL), got %d", pruned)
	}
	if _, ok := st.Entries["a.cn-test.com"]; ok {
		t.Fatal("expired a.cn-test.com should have been pruned")
	}
	if _, ok := st.Entries["b.cn-test.com"]; !ok {
		t.Fatal("pinned b.cn-test.com must survive TTL/LRU")
	}

	// Add one more unpinned direct to trigger LRU eviction of oldest unpinned (c.cn-test.com)
	recordLearnedDomain(st, "e.cn-test.com", learnerCatDirect, "learn_cn", now)
	if p2 := pruneDNSLearnerState(st, now); p2 != 1 {
		t.Fatalf("expected 1 LRU eviction, got %d", p2)
	}
	if _, ok := st.Entries["c.cn-test.com"]; ok {
		t.Fatal("oldest unpinned c.cn-test.com should have been LRU-evicted")
	}

	// Flush rule files and verify contents
	changed, err := flushDNSLearnerRuleFiles(st)
	if err != nil || !changed {
		t.Fatalf("flush failed: changed=%v err=%v", changed, err)
	}
	// Second flush with same state should report no change
	if changed2, err := flushDNSLearnerRuleFiles(st); err != nil || changed2 {
		t.Fatalf("expected idempotent flush, got changed=%v err=%v", changed2, err)
	}

	ovBytes, _ := os.ReadFile(filepath.Join(dnsLearnerRulesDir, "learned_override.txt"))
	if !strings.Contains(string(ovBytes), "full:ov.cn-broken.com") {
		t.Fatalf("missing override domain in learned_override.txt: %s", string(ovBytes))
	}
	prxBytes, _ := os.ReadFile(filepath.Join(dnsLearnerRulesDir, "learned_proxy.txt"))
	if !strings.Contains(string(prxBytes), "full:p.global-test.com") {
		t.Fatalf("missing proxy domain in learned_proxy.txt: %s", string(prxBytes))
	}
}

func TestParseLearnerSummaryLogs(t *testing.T) {
	sample := `
2026-12-31T12:00:01Z	INFO	learn_cn	{"qname": "api.example.cn.", "qtype": 1}
{"level":"info","msg":"learn_proxy","qname":"app.foreign.io."}
2026-12-31T12:00:03Z	INFO	learn_override	qname="broken.cn-site.com." rcode=3
Jan 01 02:46:04 mam-gw mosdns[97603]: 2027-01-01T02:46:04.774+0800	INFO	main_sequence.r15	learn_override	{"uqid": 3008, "client": "::ffff:192.168.0.58", "qname": "probe.example.cn.", "qtype": 1, "qclass": 1, "rcode": 3, "elapsed": "15.027128ms"}
`
	obs := parseLearnerSummaryLogs(sample)
	if len(obs) != 4 {
		t.Fatalf("expected 4 parsed observations, got %d: %+v", len(obs), obs)
	}
	if obs[0].Tag != "learn_cn" || obs[0].Domain != "api.example.cn" {
		t.Fatalf("unexpected obs[0]: %+v", obs[0])
	}
	if obs[1].Tag != "learn_proxy" || obs[1].Domain != "app.foreign.io" {
		t.Fatalf("unexpected obs[1]: %+v", obs[1])
	}
	if obs[2].Tag != "learn_override" || obs[2].Domain != "broken.cn-site.com" {
		t.Fatalf("unexpected obs[2]: %+v", obs[2])
	}
	if obs[3].Tag != "learn_override" || obs[3].Domain != "probe.example.cn" || obs[3].EventTS == 0 {
		t.Fatalf("expected real MosDNS v5 zap +0800 log parsed with EventTS, got %+v", obs[3])
	}
}

func TestDNSLearnerLogDedupPreventsFalseOverride(t *testing.T) {
	tmp := t.TempDir()
	oldState := dnsLearnerStatePath
	dnsLearnerStatePath = filepath.Join(tmp, "dns-learner.json")
	t.Cleanup(func() { dnsLearnerStatePath = oldState })

	st := defaultDNSLearnerState()
	now := int64(1798768860) // 2027-01-01T02:01:00Z
	staleLog := `2026-12-25T02:00:01Z	INFO	learn_override	{"qname": "stale.cn-site.com.", "rcode": 3}`
	log1 := `2027-01-01T02:00:01Z	INFO	learn_override	{"qname": "flaky.cn-site.com.", "rcode": 3}`

	// Stale log lines older than 24h from file-tail fallback must be ignored
	ingestLearnerLogText(st, st.SeenLogHashes, staleLog, now)
	if _, exists := st.OverrideCandidates["stale.cn-site.com"]; exists {
		t.Fatal("stale >24h log line must be ignored")
	}

	// Re-polling the exact same log line 3 times must NOT bypass threshold=2
	for i := int64(0); i < 3; i++ {
		ingestLearnerLogText(st, st.SeenLogHashes, log1, now+i*30)
	}
	if err := saveDNSLearnerStateLocked(st); err != nil {
		t.Fatalf("save failed: %v", err)
	}

	// Simulate panel restart: reload from disk and re-read the exact same log tail (Docker/OpenWrt)
	stReloaded := loadDNSLearnerStateLocked()
	ingestLearnerLogText(stReloaded, stReloaded.SeenLogHashes, log1, now+200)
	if _, promoted := stReloaded.Entries["flaky.cn-site.com"]; promoted {
		t.Fatal("re-reading same log line after restart must not promote to override")
	}
	if c := stReloaded.OverrideCandidates["flaky.cn-site.com"]; c == nil || c.Hits != 1 {
		t.Fatalf("expected candidate hits=1 after restart dedup, got %+v", c)
	}

	// A genuinely new second NXDOMAIN event (different timestamp) promotes to override
	log2 := `2027-01-01T02:01:05Z	INFO	learn_override	{"qname": "flaky.cn-site.com.", "rcode": 3}`
	ingestLearnerLogText(stReloaded, stReloaded.SeenLogHashes, log1+"\n"+log2, now+300)
	if e := stReloaded.Entries["flaky.cn-site.com"]; e == nil || e.Category != learnerCatOverride {
		t.Fatalf("expected promotion after 2 distinct NXDOMAIN events, got %+v", e)
	}
}
