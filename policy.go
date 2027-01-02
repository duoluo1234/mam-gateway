package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var policyFilePath = flag.String("policy", "/etc/mihomo/node-policy.json", "node policy file path")

type GroupPolicy struct {
	Mode        string          `json:"mode"`         // "manual" | "fallback" | "smart"
	ToleranceMS int             `json:"tolerance_ms"` // default 15
	Disabled    map[string]bool `json:"disabled"`     // node -> disabled
	Priority    map[string]int  `json:"priority"`     // node -> 1(P1首选) / 2(P2常规) / 3(P3兜底)
}

func isAutoMode(mode string) bool {
	return mode == "smart" || mode == "fallback"
}

type PolicyConfig struct {
	Groups     map[string]*GroupPolicy `json:"groups"`
	GroupOrder []string                `json:"group_order,omitempty"`
}

type PolicyManager struct {
	mu   sync.RWMutex
	path string
	cfg  PolicyConfig
}

var policyMgr *PolicyManager

func defaultPolicyConfig() PolicyConfig {
	return PolicyConfig{
		Groups: map[string]*GroupPolicy{
			"🇯🇵 日本节点": {
				Mode:        "smart",
				ToleranceMS: 50,
				Disabled:    map[string]bool{},
				Priority:    map[string]int{},
			},
			"🇭🇰 香港节点": {
				Mode:        "smart",
				ToleranceMS: 50,
				Disabled:    map[string]bool{},
				Priority:    map[string]int{},
			},
			"🇸🇬 新加坡节点": {
				Mode:        "manual",
				ToleranceMS: 50,
				Disabled:    map[string]bool{},
				Priority:    map[string]int{},
			},
			"🇹🇼 台湾节点": {
				Mode:        "smart",
				ToleranceMS: 50,
				Disabled:    map[string]bool{},
				Priority:    map[string]int{},
			},
			"🇺🇸 美国节点": {
				Mode:        "smart",
				ToleranceMS: 50,
				Disabled:    map[string]bool{},
				Priority:    map[string]int{},
			},
		},
	}
}

func newPolicyManager(path string) *PolicyManager {
	pm := &PolicyManager{path: path, cfg: defaultPolicyConfig()}
	if b, err := os.ReadFile(path); err == nil {
		var loaded PolicyConfig
		if json.Unmarshal(b, &loaded) == nil && loaded.Groups != nil {
			for _, gp := range loaded.Groups {
				normalizeGroupPolicy(gp)
			}
			pm.cfg = loaded
			return pm
		}
	}
	_ = pm.saveLocked()
	return pm
}

func normalizeGroupPolicy(gp *GroupPolicy) {
	if gp.Mode != "smart" && gp.Mode != "fallback" && gp.Mode != "manual" {
		gp.Mode = "manual"
	}
	if gp.ToleranceMS <= 0 || gp.ToleranceMS == 50 {
		gp.ToleranceMS = 15
	}
	if gp.Disabled == nil {
		gp.Disabled = map[string]bool{}
	}
	if gp.Priority == nil {
		gp.Priority = map[string]int{}
	}
}

func (pm *PolicyManager) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(pm.path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(pm.cfg, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(pm.path, b, 0o644)
}

func (pm *PolicyManager) snapshot() PolicyConfig {
	pm.mu.RLock()
	defer pm.mu.RUnlock()
	b, _ := json.Marshal(pm.cfg)
	var cp PolicyConfig
	_ = json.Unmarshal(b, &cp)
	if cp.Groups == nil {
		cp.Groups = map[string]*GroupPolicy{}
	}
	return cp
}

func (pm *PolicyManager) getOrCreateLocked(group string) *GroupPolicy {
	if pm.cfg.Groups == nil {
		pm.cfg.Groups = map[string]*GroupPolicy{}
	}
	gp, ok := pm.cfg.Groups[group]
	if !ok {
		gp = &GroupPolicy{
			Mode:        "manual",
			ToleranceMS: 50,
			Disabled:    map[string]bool{},
			Priority:    map[string]int{},
		}
		pm.cfg.Groups[group] = gp
	}
	normalizeGroupPolicy(gp)
	return gp
}

func nodePriority(gp *GroupPolicy, node string) int {
	if gp == nil {
		return 2
	}
	p := gp.Priority[node]
	if p < 1 || p > 3 {
		return 2
	}
	return p
}

func isNodeDisabled(gp *GroupPolicy, node string) bool {
	return gp != nil && gp.Disabled[node]
}

// skipBuiltinInAuto skips REJECT unconditionally and skips DIRECT unless the user explicitly marked DIRECT as P1.
func skipBuiltinInAuto(node string, gp *GroupPolicy) bool {
	if node == "REJECT" {
		return true
	}
	if node == "DIRECT" {
		return gp == nil || gp.Priority[node] != 1
	}
	return false
}

// pickBestNode selects the optimal enabled node by priority tier (P1 > P2 > P3),
// then lowest delay within the highest available tier, keeping `current` if within tolerance.
func pickBestNode(nodes []string, current string, delays map[string]int, gp *GroupPolicy) (string, string) {
	tol := 15
	if gp != nil && gp.ToleranceMS >= 0 {
		tol = gp.ToleranceMS
	}

	// Pass 1: tiers with live delay > 0
	for tier := 1; tier <= 3; tier++ {
		best := ""
		bestDelay := 0
		curAlive := false
		curDelay := 0
		for _, n := range nodes {
			if isNodeDisabled(gp, n) || skipBuiltinInAuto(n, gp) || nodePriority(gp, n) != tier {
				continue
			}
			d := delays[n]
			if d <= 0 {
				continue
			}
			if n == current {
				curAlive = true
				curDelay = d
			}
			if best == "" || d < bestDelay {
				best = n
				bestDelay = d
			}
		}
		if best != "" {
			if curAlive && curDelay-bestDelay <= tol {
				return current, fmt.Sprintf("P%d 保持当前 (%dms, 容差 %dms)", tier, curDelay, tol)
			}
			return best, fmt.Sprintf("P%d 最优 (%dms)", tier, bestDelay)
		}
	}

	// Pass 2: no delay info available yet -> pick highest-priority enabled node (prefer current)
	for tier := 1; tier <= 3; tier++ {
		first := ""
		for _, n := range nodes {
			if isNodeDisabled(gp, n) || skipBuiltinInAuto(n, gp) || nodePriority(gp, n) != tier {
				continue
			}
			if n == current {
				return current, fmt.Sprintf("P%d 保持当前 (待测速)", tier)
			}
			if first == "" {
				first = n
			}
		}
		if first != "" {
			return first, fmt.Sprintf("P%d 顺位兜底 (待测速)", tier)
		}
	}
	return "", "无可用启用节点"
}

// pickFallbackNode selects an enabled node strictly by priority tier (P1 > P2 > P3)
// without latency-driven flapping: within the highest live tier, it sticks to `current`
// as long as `current` is alive (delay > 0), and fails over to the first alive peer only
// when `current` becomes unreachable/disabled or a higher priority tier recovers.
func pickFallbackNode(nodes []string, current string, delays map[string]int, gp *GroupPolicy) (string, string) {
	// Pass 1: highest priority tier with at least one alive node (delay > 0)
	for tier := 1; tier <= 3; tier++ {
		firstAlive := ""
		firstDelay := 0
		for _, n := range nodes {
			if isNodeDisabled(gp, n) || skipBuiltinInAuto(n, gp) || nodePriority(gp, n) != tier {
				continue
			}
			d := delays[n]
			if d <= 0 {
				continue
			}
			if n == current {
				return current, fmt.Sprintf("P%d 故障转移保持 (%dms)", tier, d)
			}
			if firstAlive == "" {
				firstAlive = n
				firstDelay = d
			}
		}
		if firstAlive != "" {
			return firstAlive, fmt.Sprintf("P%d 故障转移接管 (%dms)", tier, firstDelay)
		}
	}

	// Pass 2: no live delay info available yet -> stick to current if in highest enabled tier, else first enabled
	for tier := 1; tier <= 3; tier++ {
		first := ""
		for _, n := range nodes {
			if isNodeDisabled(gp, n) || skipBuiltinInAuto(n, gp) || nodePriority(gp, n) != tier {
				continue
			}
			if n == current {
				return current, fmt.Sprintf("P%d 保持当前 (待测速)", tier)
			}
			if first == "" {
				first = n
			}
		}
		if first != "" {
			return first, fmt.Sprintf("P%d 顺位兜底 (待测速)", tier)
		}
	}
	return "", "无可用启用节点"
}

type mihomoProxyInfo struct {
	Name    string   `json:"name"`
	Type    string   `json:"type"`
	Now     string   `json:"now"`
	All     []string `json:"all"`
	History []struct {
		Delay int `json:"delay"`
	} `json:"history"`
}

func fetchMihomoProxies() (map[string]mihomoProxyInfo, error) {
	b, code, err := mihomoReq("GET", "/proxies", nil)
	if err != nil || code != 200 {
		return nil, fmt.Errorf("fetch proxies failed: code=%d err=%v", code, err)
	}
	var resp struct {
		Proxies map[string]mihomoProxyInfo `json:"proxies"`
	}
	if err := json.Unmarshal(b, &resp); err != nil {
		return nil, err
	}
	if resp.Proxies == nil {
		resp.Proxies = map[string]mihomoProxyInfo{}
	}
	if pb, pcode, perr := mihomoReq("GET", "/providers/proxies", nil); perr == nil && pcode == 200 {
		var provResp struct {
			Providers map[string]struct {
				Proxies []mihomoProxyInfo `json:"proxies"`
			} `json:"providers"`
		}
		if json.Unmarshal(pb, &provResp) == nil {
			for _, prov := range provResp.Providers {
				for _, node := range prov.Proxies {
					if node.Name != "" {
						if _, exists := resp.Proxies[node.Name]; !exists {
							resp.Proxies[node.Name] = node
						}
					}
				}
			}
		}
	}
	return resp.Proxies, nil
}

func effectiveProxyDelay(all map[string]mihomoProxyInfo, fresh map[string]int, name string, depth int) int {
	if depth > 5 {
		return 0
	}
	if d, ok := fresh[name]; ok {
		return d
	}
	info, ok := all[name]
	if !ok {
		return 0
	}
	// Nested proxy group (e.g. "🇯🇵 日本节点" inside "🚀 默认代理"): resolve its active leaf delay recursively.
	if info.Now != "" && info.Now != name {
		if d := effectiveProxyDelay(all, fresh, info.Now, depth+1); d > 0 {
			return d
		}
	}
	if len(info.History) > 0 {
		return info.History[len(info.History)-1].Delay
	}
	return 0
}

func delayMapFromProxies(all map[string]mihomoProxyInfo, fresh map[string]int) map[string]int {
	res := map[string]int{}
	for name := range all {
		res[name] = effectiveProxyDelay(all, fresh, name, 0)
	}
	for name, d := range fresh {
		res[name] = d
	}
	return res
}

type EvalResult struct {
	Group    string `json:"group"`
	Selected string `json:"selected"`
	Previous string `json:"previous"`
	Changed  bool   `json:"changed"`
	Reason   string `json:"reason"`
}

func (pm *PolicyManager) evaluateGroup(group string, runDelayTest bool, forceSwitch bool) (*EvalResult, error) {
	return pm.evaluateGroupStrict(group, runDelayTest, forceSwitch, false)
}

func (pm *PolicyManager) evaluateGroupStrict(group string, runDelayTest bool, forceSwitch bool, strictMin bool) (*EvalResult, error) {
	proxies, err := fetchMihomoProxies()
	if err != nil {
		return nil, err
	}
	g, ok := proxies[group]
	if !ok || len(g.All) == 0 {
		return nil, fmt.Errorf("group %q not found", group)
	}

	pm.mu.RLock()
	gpCopy := &GroupPolicy{}
	if existing, ok := pm.cfg.Groups[group]; ok {
		b, _ := json.Marshal(existing)
		_ = json.Unmarshal(b, gpCopy)
	}
	normalizeGroupPolicy(gpCopy)
	pm.mu.RUnlock()

	if !isAutoMode(gpCopy.Mode) && !forceSwitch {
		return &EvalResult{Group: group, Selected: g.Now, Previous: g.Now, Reason: "手动锁定模式"}, nil
	}
	if strictMin {
		gpCopy.ToleranceMS = 0
	}

	fresh := map[string]int{}
	if runDelayTest {
		testURL := url.QueryEscape("http://cp.cloudflare.com/generate_204")
		ep := fmt.Sprintf("/group/%s/delay?timeout=5000&url=%s", url.PathEscape(group), testURL)
		if b, code, err := mihomoReq("GET", ep, nil); err == nil && code == 200 {
			_ = json.Unmarshal(b, &fresh)
		}
		if refreshed, err := fetchMihomoProxies(); err == nil {
			proxies = refreshed
			if rg, ok := proxies[group]; ok {
				g = rg
			}
		}
	}

	delays := delayMapFromProxies(proxies, fresh)
	// When a live delay test succeeded for at least one node in the group,
	// any leaf member missing from `fresh` timed out in this probe and must not reuse stale history.
	// Nested sub-groups (info.Now != "") keep their recursively resolved active delay.
	if runDelayTest && len(fresh) > 0 {
		for _, n := range g.All {
			if _, ok := fresh[n]; ok {
				continue
			}
			if info, exists := proxies[n]; exists && info.Now != "" && info.Now != n {
				continue
			}
			delays[n] = 0
		}
	}
	var best, reason string
	if gpCopy.Mode == "fallback" {
		best, reason = pickFallbackNode(g.All, g.Now, delays, gpCopy)
	} else {
		best, reason = pickBestNode(g.All, g.Now, delays, gpCopy)
	}
	res := &EvalResult{
		Group:    group,
		Selected: best,
		Previous: g.Now,
		Reason:   reason,
	}
	if best != "" && best != g.Now {
		payload, _ := json.Marshal(map[string]string{"name": best})
		if _, code, err := mihomoReq("PUT", "/proxies/"+url.PathEscape(group), payload); err == nil && code < 400 {
			res.Changed = true
			flushProxyConnectionsAsync()
		}
	}
	return res, nil
}

func (pm *PolicyManager) startAutoLoop() {
	go func() {
		time.Sleep(8 * time.Second)
		pm.evalAutoGroups(true, true, true)
		tk := time.NewTicker(1 * time.Minute)
		defer tk.Stop()
		tickCount := 0
		for range tk.C {
			tickCount++
			// Fallback groups probe every 60s for rapid failover; smart groups probe every 3m to avoid flapping.
			pm.evalAutoGroups(true, true, tickCount%3 == 0)
		}
	}()
}

func (pm *PolicyManager) evalAllSmart(runDelayTest bool) []EvalResult {
	return pm.evalAutoGroups(runDelayTest, true, true)
}

func (pm *PolicyManager) evalAutoGroups(runDelayTest, includeFallback, includeSmart bool) []EvalResult {
	snap := pm.snapshot()
	var out []EvalResult
	for group, gp := range snap.Groups {
		if gp.Mode == "fallback" && !includeFallback {
			continue
		}
		if gp.Mode == "smart" && !includeSmart {
			continue
		}
		if !isAutoMode(gp.Mode) {
			continue
		}
		if r, err := pm.evaluateGroup(group, runDelayTest, false); err == nil && r != nil {
			if r.Changed {
				log.Printf("[policy] %s (%s): %s -> %s (%s)", r.Group, gp.Mode, r.Previous, r.Selected, r.Reason)
			}
			out = append(out, *r)
		}
	}
	return out
}

func handlePolicyGet(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"ok": true, "policy": policyMgr.snapshot()})
}

func handlePolicyGroup(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	var body struct {
		Group       string `json:"group"`
		Mode        string `json:"mode"`
		ToleranceMS int    `json:"tolerance_ms"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Group == "" {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "group required"})
		return
	}
	policyMgr.mu.Lock()
	gp := policyMgr.getOrCreateLocked(body.Group)
	if body.Mode == "smart" || body.Mode == "fallback" || body.Mode == "manual" {
		gp.Mode = body.Mode
	}
	if body.ToleranceMS > 0 {
		gp.ToleranceMS = body.ToleranceMS
	}
	err := policyMgr.saveLocked()
	mode := gp.Mode
	policyMgr.mu.Unlock()
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	var eval *EvalResult
	if isAutoMode(mode) {
		eval, _ = policyMgr.evaluateGroupStrict(body.Group, false, false, mode == "smart")
	}
	writeJSON(w, 200, map[string]any{"ok": true, "policy": policyMgr.snapshot(), "eval": eval})
}

func handlePolicyNode(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	var body struct {
		Group    string `json:"group"`
		Node     string `json:"node"`
		Disabled *bool  `json:"disabled"`
		Priority *int   `json:"priority"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Group == "" || body.Node == "" {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "group and node required"})
		return
	}
	policyMgr.mu.Lock()
	gp := policyMgr.getOrCreateLocked(body.Group)
	if body.Disabled != nil {
		if *body.Disabled {
			gp.Disabled[body.Node] = true
		} else {
			delete(gp.Disabled, body.Node)
		}
	}
	if body.Priority != nil {
		p := *body.Priority
		if p < 1 || p > 3 {
			p = 2
		}
		if p == 2 {
			delete(gp.Priority, body.Node)
		} else {
			gp.Priority[body.Node] = p
		}
	}
	err := policyMgr.saveLocked()
	mode := gp.Mode
	policyMgr.mu.Unlock()
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}

	var eval *EvalResult
	if isAutoMode(mode) {
		eval, _ = policyMgr.evaluateGroupStrict(body.Group, false, false, mode == "smart")
	} else if body.Disabled != nil && *body.Disabled {
		// In manual mode, if the currently active node was disabled, fail over to best remaining enabled node.
		if proxies, err := fetchMihomoProxies(); err == nil {
			if g, ok := proxies[body.Group]; ok && g.Now == body.Node {
				eval, _ = policyMgr.evaluateGroup(body.Group, false, true)
			}
		}
	}
	writeJSON(w, 200, map[string]any{"ok": true, "policy": policyMgr.snapshot(), "eval": eval})
}

func handlePolicyEval(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	var body struct {
		Group string `json:"group"`
		Test  bool   `json:"test"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if body.Group != "" {
		res, err := policyMgr.evaluateGroupStrict(body.Group, body.Test, false, true)
		if err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "result": res})
		return
	}
	snap := policyMgr.snapshot()
	var results []EvalResult
	for group, gp := range snap.Groups {
		if !isAutoMode(gp.Mode) {
			continue
		}
		if res, err := policyMgr.evaluateGroupStrict(group, body.Test, false, gp.Mode == "smart"); err == nil && res != nil {
			results = append(results, *res)
		}
	}
	writeJSON(w, 200, map[string]any{"ok": true, "results": results})
}

func handlePolicyOrder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	var body struct {
		Order []string `json:"order"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "invalid json"})
		return
	}
	seen := map[string]bool{}
	cleaned := make([]string, 0, len(body.Order))
	for _, g := range body.Order {
		g = strings.TrimSpace(g)
		if g == "" || seen[g] {
			continue
		}
		seen[g] = true
		cleaned = append(cleaned, g)
	}
	policyMgr.mu.Lock()
	policyMgr.cfg.GroupOrder = cleaned
	err := policyMgr.saveLocked()
	policyMgr.mu.Unlock()
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "policy": policyMgr.snapshot()})
}
