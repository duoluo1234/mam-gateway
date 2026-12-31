package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	learnerCatDirect   = "direct"
	learnerCatProxy    = "proxy"
	learnerCatOverride = "override"

	defaultLearnerTTLSeconds       = 7 * 24 * 3600 // 7 天自动过期
	defaultLearnerMaxEntries       = 5000          // 每类最多 5000 条（LRU 淘汰）
	defaultLearnerOverrideMinHits  = 2             // override 纠偏晋升阈值：至少命中 2 次防单次抖动误判
	defaultLearnerCandidateTTLSecs = 24 * 3600     // 候选观察窗 24 小时
	maxLearnerSeenLogHashes        = 10000         // 持久化日志去重指纹上限
)

var (
	dnsLearnerStatePath  = "/etc/mam/dns-learner.json"
	dnsLearnerRulesDir   = mosdnsRulesDir
	dnsLearnerMu         sync.Mutex
	dnsLearnerLastReload time.Time
)

type LearnedEntry struct {
	Domain    string `json:"domain"`
	Category  string `json:"category"` // "direct" | "proxy" | "override"
	Source    string `json:"source"`   // "learn_cn" | "learn_proxy" | "learn_override" | "legacy_cn" | "manual"
	FirstSeen int64  `json:"first_seen"`
	LastHit   int64  `json:"last_hit"`
	Hits      int    `json:"hits"`
	Pinned    bool   `json:"pinned"`
}

type OverrideCandidate struct {
	Hits     int   `json:"hits"`
	LastSeen int64 `json:"last_seen"`
}

type DNSLearnerState struct {
	TTLSeconds         int                           `json:"ttl_seconds"`
	MaxEntries         int                           `json:"max_entries"`
	OverrideMinHits    int                           `json:"override_min_hits"`
	UpdatedAt          int64                         `json:"updated_at"`
	Entries            map[string]*LearnedEntry      `json:"entries"` // key: lower-case domain
	OverrideCandidates map[string]*OverrideCandidate `json:"override_candidates,omitempty"`
	SeenLogHashes      map[string]int64              `json:"seen_log_hashes,omitempty"` // 持久化日志行指纹水位（24h 滑动窗，防重启/文件日志尾重复计数）
}

func defaultDNSLearnerState() *DNSLearnerState {
	return &DNSLearnerState{
		TTLSeconds:         defaultLearnerTTLSeconds,
		MaxEntries:         defaultLearnerMaxEntries,
		OverrideMinHits:    defaultLearnerOverrideMinHits,
		Entries:            map[string]*LearnedEntry{},
		OverrideCandidates: map[string]*OverrideCandidate{},
		SeenLogHashes:      map[string]int64{},
	}
}

func normalizeLearnerDomain(d string) string {
	d = strings.ToLower(strings.TrimSpace(d))
	d = strings.TrimPrefix(d, "full:")
	d = strings.TrimSuffix(d, ".")
	if d == "" || len(d) > 253 || !strings.Contains(d, ".") {
		return ""
	}
	if strings.ContainsAny(d, " \t\r\n/\\:;\"'`<>|&") {
		return ""
	}
	if strings.HasSuffix(d, ".local") || strings.HasSuffix(d, ".lan") || strings.HasSuffix(d, ".arpa") {
		return ""
	}
	return d
}

func loadDNSLearnerStateLocked() *DNSLearnerState {
	st := defaultDNSLearnerState()
	b, err := os.ReadFile(dnsLearnerStatePath)
	if err == nil && len(b) > 0 {
		var parsed DNSLearnerState
		if json.Unmarshal(b, &parsed) == nil {
			if parsed.TTLSeconds >= 3600 && parsed.TTLSeconds <= 90*86400 {
				st.TTLSeconds = parsed.TTLSeconds
			}
			if parsed.MaxEntries >= 100 && parsed.MaxEntries <= 50000 {
				st.MaxEntries = parsed.MaxEntries
			}
			if parsed.OverrideMinHits >= 1 && parsed.OverrideMinHits <= 10 {
				st.OverrideMinHits = parsed.OverrideMinHits
			}
			st.UpdatedAt = parsed.UpdatedAt
			if parsed.Entries != nil {
				st.Entries = parsed.Entries
			}
			if parsed.OverrideCandidates != nil {
				st.OverrideCandidates = parsed.OverrideCandidates
			}
			if parsed.SeenLogHashes != nil {
				st.SeenLogHashes = parsed.SeenLogHashes
			}
			return st
		}
	}
	// 首次初始化时兼容迁移旧版 /etc/mosdns/rules/learned_cn.txt
	legacyPath := filepath.Join(dnsLearnerRulesDir, "learned_cn.txt")
	if raw, err := os.ReadFile(legacyPath); err == nil && len(raw) > 0 {
		now := time.Now().Unix()
		for _, ln := range strings.Split(string(raw), "\n") {
			if dom := normalizeLearnerDomain(ln); dom != "" {
				st.Entries[dom] = &LearnedEntry{
					Domain:    dom,
					Category:  learnerCatDirect,
					Source:    "legacy_cn",
					FirstSeen: now,
					LastHit:   now,
					Hits:      1,
				}
			}
		}
	}
	return st
}

func saveDNSLearnerStateLocked(st *DNSLearnerState) error {
	st.UpdatedAt = time.Now().Unix()
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(dnsLearnerStatePath, append(b, '\n'), 0600)
}

// recordLearnedDomain records or updates a domain observation in memory state.
// Pinned entries are never overwritten by automatic observations (only their hit counter updates if category matches).
func recordLearnedDomain(st *DNSLearnerState, domain, category, source string, now int64) (added bool, changed bool) {
	dom := normalizeLearnerDomain(domain)
	if dom == "" {
		return false, false
	}
	if category != learnerCatDirect && category != learnerCatProxy && category != learnerCatOverride {
		return false, false
	}
	// 自动观测到的 override (NXDOMAIN) 需达到确认阈值（默认 2 次），防单次网络抖动误判 7 天走代理
	if category == learnerCatOverride && source == "learn_override" {
		minHits := st.OverrideMinHits
		if minHits <= 0 {
			minHits = defaultLearnerOverrideMinHits
		}
		if cur, exists := st.Entries[dom]; !exists || cur == nil || cur.Category != learnerCatOverride {
			if st.OverrideCandidates == nil {
				st.OverrideCandidates = map[string]*OverrideCandidate{}
			}
			cand := st.OverrideCandidates[dom]
			if cand == nil || now-cand.LastSeen > defaultLearnerCandidateTTLSecs {
				cand = &OverrideCandidate{Hits: 1, LastSeen: now}
				st.OverrideCandidates[dom] = cand
			} else {
				cand.Hits++
				cand.LastSeen = now
			}
			if cand.Hits < minHits {
				return false, false
			}
			delete(st.OverrideCandidates, dom)
		}
	}
	if cur, ok := st.Entries[dom]; ok && cur != nil {
		if cur.Pinned {
			if cur.Category == category {
				cur.LastHit = now
				cur.Hits++
			}
			return false, false
		}
		// override 纠偏层优先级高于普通 direct/proxy
		if cur.Category == learnerCatOverride && category != learnerCatOverride {
			return false, false
		}
		prevCat := cur.Category
		cur.Category = category
		cur.Source = source
		cur.LastHit = now
		cur.Hits++
		return false, prevCat != category
	}
	st.Entries[dom] = &LearnedEntry{
		Domain:    dom,
		Category:  category,
		Source:    source,
		FirstSeen: now,
		LastHit:   now,
		Hits:      1,
	}
	return true, true
}

// pruneDNSLearnerState removes expired (TTL) and excess (LRU per category) unpinned entries.
func pruneDNSLearnerState(st *DNSLearnerState, now int64) int {
	removed := 0
	ttl := int64(st.TTLSeconds)
	if ttl <= 0 {
		ttl = defaultLearnerTTLSeconds
	}
	maxPerCat := st.MaxEntries
	if maxPerCat <= 0 {
		maxPerCat = defaultLearnerMaxEntries
	}

	// 0. Prune stale override candidates (>24h)
	for dom, c := range st.OverrideCandidates {
		if c == nil || now-c.LastSeen > defaultLearnerCandidateTTLSecs {
			delete(st.OverrideCandidates, dom)
		}
	}

	// 1. TTL expiry for unpinned entries
	for dom, e := range st.Entries {
		if e == nil {
			delete(st.Entries, dom)
			continue
		}
		if e.Pinned {
			continue
		}
		if now-e.LastHit > ttl {
			delete(st.Entries, dom)
			removed++
		}
	}

	// 2. Per-category LRU cap (evict oldest LastHit among unpinned)
	byCat := map[string][]*LearnedEntry{}
	for _, e := range st.Entries {
		if e != nil && !e.Pinned {
			byCat[e.Category] = append(byCat[e.Category], e)
		}
	}
	for _, list := range byCat {
		if len(list) <= maxPerCat {
			continue
		}
		sort.Slice(list, func(i, j int) bool {
			if list[i].LastHit != list[j].LastHit {
				return list[i].LastHit < list[j].LastHit
			}
			return list[i].Hits < list[j].Hits
		})
		evict := len(list) - maxPerCat
		for i := 0; i < evict; i++ {
			delete(st.Entries, list[i].Domain)
			removed++
		}
	}
	return removed
}

// flushDNSLearnerRuleFiles writes learned_cn.txt, learned_proxy.txt, and learned_override.txt
// only when their content actually changes, returning whether any file changed.
func flushDNSLearnerRuleFiles(st *DNSLearnerState) (bool, error) {
	buckets := map[string][]string{
		learnerCatDirect:   nil,
		learnerCatProxy:    nil,
		learnerCatOverride: nil,
	}
	for _, e := range st.Entries {
		if e == nil {
			continue
		}
		if _, ok := buckets[e.Category]; ok {
			buckets[e.Category] = append(buckets[e.Category], "full:"+e.Domain)
		}
	}
	fileMap := map[string]string{
		learnerCatDirect:   filepath.Join(dnsLearnerRulesDir, "learned_cn.txt"),
		learnerCatProxy:    filepath.Join(dnsLearnerRulesDir, "learned_proxy.txt"),
		learnerCatOverride: filepath.Join(dnsLearnerRulesDir, "learned_override.txt"),
	}
	anyChanged := false
	for cat, path := range fileMap {
		lines := buckets[cat]
		sort.Strings(lines)
		content := ""
		if len(lines) > 0 {
			content = strings.Join(lines, "\n") + "\n"
		}
		oldBytes, _ := os.ReadFile(path)
		if string(oldBytes) == content {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return anyChanged, err
		}
		if err := atomicWriteFile(path, []byte(content), 0644); err != nil {
			return anyChanged, err
		}
		anyChanged = true
	}
	return anyChanged, nil
}

var (
	reLearnerLogLine = regexp.MustCompile(`\b(learn_cn|learn_proxy|learn_override)\b.*?(?:qname|query)"?\s*[=:]\s*"?([A-Za-z0-9._-]+)"?`)
	reLearnerJSONQ   = regexp.MustCompile(`"msg"\s*:\s*"(learn_cn|learn_proxy|learn_override)".*?"(?:qname|query)"\s*:\s*"([A-Za-z0-9._-]+)"`)
)

type learnerObs struct {
	Tag      string
	Domain   string
	LineHash string // sha256 prefix of raw log line for idempotent watermark deduplication
	EventTS  int64  // parsed RFC3339 timestamp from log line if present (0 when unavailable)
}

var reLogRFC3339 = regexp.MustCompile(`\b(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:?\d{2}))\b`)

func parseLogLineTimestamp(raw string) int64 {
	if m := reLogRFC3339.FindStringSubmatch(raw); len(m) == 2 {
		for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999-0700"} {
			if t, err := time.Parse(layout, m[1]); err == nil {
				return t.Unix()
			}
		}
	}
	return 0
}

func hashLogLine(raw string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(raw)))
	return hex.EncodeToString(sum[:8])
}

// parseLearnerSummaryLogs extracts (tag, domain, lineHash, eventTS) observations from MosDNS query_summary output.
func parseLearnerSummaryLogs(logText string) []learnerObs {
	var out []learnerObs
	for _, raw := range strings.Split(logText, "\n") {
		if !strings.Contains(raw, "learn_") {
			continue
		}
		if m := reLearnerJSONQ.FindStringSubmatch(raw); len(m) == 3 {
			if dom := normalizeLearnerDomain(m[2]); dom != "" {
				out = append(out, learnerObs{Tag: m[1], Domain: dom, LineHash: hashLogLine(raw), EventTS: parseLogLineTimestamp(raw)})
			}
			continue
		}
		if m := reLearnerLogLine.FindStringSubmatch(raw); len(m) == 3 {
			if dom := normalizeLearnerDomain(m[2]); dom != "" {
				out = append(out, learnerObs{Tag: m[1], Domain: dom, LineHash: hashLogLine(raw), EventTS: parseLogLineTimestamp(raw)})
			}
		}
	}
	return out
}

// ingestLearnerLogText parses MosDNS logs and records only unseen log lines (persisted watermark dedup),
// preventing repeated 30s polls, panel restarts, or stale Docker/OpenWrt file-tail lines from double-counting.
func ingestLearnerLogText(st *DNSLearnerState, seenLines map[string]int64, logText string, now int64) (added []string, mutated bool) {
	if seenLines == nil {
		if st.SeenLogHashes == nil {
			st.SeenLogHashes = map[string]int64{}
		}
		seenLines = st.SeenLogHashes
	}
	// Evict seen line hashes older than 24 hours (covers Docker/OpenWrt log-tail retention)
	for h, ts := range seenLines {
		if now-ts > defaultLearnerCandidateTTLSecs {
			delete(seenLines, h)
		}
	}
	obs := parseLearnerSummaryLogs(logText)
	seenAdded := map[string]bool{}
	for _, o := range obs {
		// Skip stale file-tail log lines older than 24h so multi-day old entries never re-promote
		if o.EventTS > 0 && now-o.EventTS > defaultLearnerCandidateTTLSecs {
			continue
		}
		if o.LineHash != "" {
			if _, dup := seenLines[o.LineHash]; dup {
				continue
			}
			seenLines[o.LineHash] = now
			mutated = true
		}
		cat := learnerSourceToCategory(o.Tag)
		if cat == "" {
			continue
		}
		isNew, changed := recordLearnedDomain(st, o.Domain, cat, o.Tag, now)
		if isNew && !seenAdded[o.Domain] {
			seenAdded[o.Domain] = true
			added = append(added, o.Domain)
		}
		if isNew || changed {
			mutated = true
		}
	}
	// Cap persisted seen hashes to 10000 most recent entries
	if len(seenLines) > maxLearnerSeenLogHashes {
		type kv struct {
			k string
			t int64
		}
		arr := make([]kv, 0, len(seenLines))
		for k, t := range seenLines {
			arr = append(arr, kv{k, t})
		}
		sort.Slice(arr, func(i, j int) bool { return arr[i].t < arr[j].t })
		for i := 0; i < len(arr)-maxLearnerSeenLogHashes; i++ {
			delete(seenLines, arr[i].k)
		}
	}
	return added, mutated
}

func learnerSourceToCategory(tag string) string {
	switch tag {
	case "learn_cn":
		return learnerCatDirect
	case "learn_proxy":
		return learnerCatProxy
	case "learn_override":
		return learnerCatOverride
	default:
		return ""
	}
}

func fetchRecentMosDNSLogs() string {
	out, err := exec.Command("journalctl", "-u", "mosdns", "-n", "600", "--no-pager", "--since", "-5 minutes").CombinedOutput()
	if err == nil && len(out) > 0 {
		return string(out)
	}
	// Docker / OpenWrt fallback log path
	for _, p := range []string{"/var/log/mam/mosdns.log", "/var/log/mosdns.log"} {
		if b, err := os.ReadFile(p); err == nil && len(b) > 0 {
			if len(b) > 256*1024 {
				b = b[len(b)-256*1024:]
			}
			return string(b)
		}
	}
	return ""
}

// syncRouteLearner ingests recent MosDNS query_summary tags, prunes expired/LRU entries,
// updates rule files atomically, and reloads MosDNS with cooldown throttling.
func syncRouteLearner(forceReload bool) (added []string, counts map[string]int, pruned int, reloaded bool) {
	dnsLearnerMu.Lock()
	defer dnsLearnerMu.Unlock()

	st := loadDNSLearnerStateLocked()
	now := time.Now().Unix()

	logs := fetchRecentMosDNSLogs()
	var anyMutated bool
	added, anyMutated = ingestLearnerLogText(st, st.SeenLogHashes, logs, now)

	pruned = pruneDNSLearnerState(st, now)
	if pruned > 0 {
		anyMutated = true
	}

	filesChanged, err := flushDNSLearnerRuleFiles(st)
	if err == nil && (anyMutated || filesChanged) {
		_ = saveDNSLearnerStateLocked(st)
	}

	counts = map[string]int{learnerCatDirect: 0, learnerCatProxy: 0, learnerCatOverride: 0, "pinned": 0}
	for _, e := range st.Entries {
		if e == nil {
			continue
		}
		counts[e.Category]++
		if e.Pinned {
			counts["pinned"]++
		}
	}

	// Throttle MosDNS restarts to at most once every 2 minutes unless manually forced
	if filesChanged && (forceReload || time.Since(dnsLearnerLastReload) >= 2*time.Minute) {
		if exec.Command("systemctl", "restart", "mosdns").Run() == nil {
			dnsLearnerLastReload = time.Now()
			reloaded = true
		}
	}
	return added, counts, pruned, reloaded
}

func handleDNSLearnerAPI(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/mam/dns/learner")
	path = strings.Trim(path, "/")

	switch {
	case path == "" && r.Method == http.MethodGet:
		dnsLearnerMu.Lock()
		st := loadDNSLearnerStateLocked()
		now := time.Now().Unix()
		q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
		catFilter := strings.TrimSpace(r.URL.Query().Get("category"))

		counts := map[string]int{learnerCatDirect: 0, learnerCatProxy: 0, learnerCatOverride: 0, "pinned": 0}
		list := make([]*LearnedEntry, 0, len(st.Entries))
		for _, e := range st.Entries {
			if e == nil {
				continue
			}
			counts[e.Category]++
			if e.Pinned {
				counts["pinned"]++
			}
			if catFilter != "" && catFilter != "all" {
				if catFilter == "pinned" && !e.Pinned {
					continue
				} else if catFilter != "pinned" && e.Category != catFilter {
					continue
				}
			}
			if q != "" && !strings.Contains(e.Domain, q) {
				continue
			}
			cp := *e
			list = append(list, &cp)
		}
		ttlSec := st.TTLSeconds
		maxEnt := st.MaxEntries
		updatedAt := st.UpdatedAt
		dnsLearnerMu.Unlock()

		sort.Slice(list, func(i, j int) bool {
			if list[i].Pinned != list[j].Pinned {
				return list[i].Pinned
			}
			if list[i].LastHit != list[j].LastHit {
				return list[i].LastHit > list[j].LastHit
			}
			return list[i].Domain < list[j].Domain
		})
		if len(list) > 500 {
			list = list[:500]
		}
		writeJSON(w, 200, map[string]any{
			"ok":          true,
			"counts":      counts,
			"total":       counts[learnerCatDirect] + counts[learnerCatProxy] + counts[learnerCatOverride],
			"ttl_seconds": ttlSec,
			"max_entries": maxEnt,
			"updated_at":  updatedAt,
			"now":         now,
			"entries":     list,
		})

	case path == "sync" && r.Method == http.MethodPost:
		added, counts, pruned, reloaded := syncRouteLearner(true)
		total := counts[learnerCatDirect] + counts[learnerCatProxy] + counts[learnerCatOverride]
		msg := fmt.Sprintf("同步完成：新学入 %d 条，清理过期 %d 条，累计 %d 条（直连 %d · 代理 %d · 纠偏 %d）",
			len(added), pruned, total, counts[learnerCatDirect], counts[learnerCatProxy], counts[learnerCatOverride])
		if reloaded {
			msg += "，已重载 MosDNS 生效"
		}
		writeJSON(w, 200, map[string]any{
			"ok":       true,
			"added":    added,
			"pruned":   pruned,
			"counts":   counts,
			"total":    total,
			"reloaded": reloaded,
			"message":  msg,
		})

	case path == "upsert" && r.Method == http.MethodPost:
		var body struct {
			Domain   string `json:"domain"`
			Category string `json:"category"`
			Pinned   *bool  `json:"pinned,omitempty"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "invalid json"})
			return
		}
		dom := normalizeLearnerDomain(body.Domain)
		if dom == "" {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "请输入合法域名"})
			return
		}
		dnsLearnerMu.Lock()
		st := loadDNSLearnerStateLocked()
		now := time.Now().Unix()
		cur, exists := st.Entries[dom]
		if !exists || cur == nil {
			cat := body.Category
			if cat != learnerCatDirect && cat != learnerCatProxy && cat != learnerCatOverride {
				cat = learnerCatDirect
			}
			cur = &LearnedEntry{
				Domain:    dom,
				Category:  cat,
				Source:    "manual",
				FirstSeen: now,
				LastHit:   now,
				Hits:      1,
				Pinned:    false,
			}
			st.Entries[dom] = cur
		} else {
			if body.Category == learnerCatDirect || body.Category == learnerCatProxy || body.Category == learnerCatOverride {
				cur.Category = body.Category
			}
			cur.LastHit = now
		}
		if body.Pinned != nil {
			cur.Pinned = *body.Pinned
		}
		filesChanged, _ := flushDNSLearnerRuleFiles(st)
		_ = saveDNSLearnerStateLocked(st)
		dnsLearnerMu.Unlock()
		if filesChanged {
			_ = exec.Command("systemctl", "restart", "mosdns").Run()
		}
		writeJSON(w, 200, map[string]any{"ok": true, "entry": cur, "reloaded": filesChanged})

	case path == "delete" && r.Method == http.MethodPost:
		var body struct {
			Domain string `json:"domain"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "invalid json"})
			return
		}
		dom := normalizeLearnerDomain(body.Domain)
		dnsLearnerMu.Lock()
		st := loadDNSLearnerStateLocked()
		delete(st.Entries, dom)
		filesChanged, _ := flushDNSLearnerRuleFiles(st)
		_ = saveDNSLearnerStateLocked(st)
		dnsLearnerMu.Unlock()
		if filesChanged {
			_ = exec.Command("systemctl", "restart", "mosdns").Run()
		}
		writeJSON(w, 200, map[string]any{"ok": true, "reloaded": filesChanged})

	case path == "clear" && r.Method == http.MethodPost:
		var body struct {
			Category      string `json:"category"` // "" / "all" / "direct" / "proxy" / "override"
			IncludePinned bool   `json:"include_pinned"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		dnsLearnerMu.Lock()
		st := loadDNSLearnerStateLocked()
		removed := 0
		for dom, e := range st.Entries {
			if e == nil {
				delete(st.Entries, dom)
				continue
			}
			if e.Pinned && !body.IncludePinned {
				continue
			}
			if body.Category != "" && body.Category != "all" && e.Category != body.Category {
				continue
			}
			delete(st.Entries, dom)
			removed++
		}
		filesChanged, _ := flushDNSLearnerRuleFiles(st)
		_ = saveDNSLearnerStateLocked(st)
		dnsLearnerMu.Unlock()
		if filesChanged {
			_ = exec.Command("systemctl", "restart", "mosdns").Run()
		}
		writeJSON(w, 200, map[string]any{"ok": true, "removed": removed, "reloaded": filesChanged})

	default:
		writeJSON(w, 404, map[string]any{"ok": false, "error": "not found"})
	}
}
