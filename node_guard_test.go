package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNodeMatchesGuardAndClaudeFailClosed(t *testing.T) {
	now := time.Now().Unix()
	unlock := map[string]NodeUnlockInfo{
		"HK-fast": {
			Node:      "HK-fast",
			Country:   "HK",
			IPScore:   90,
			Services:  map[string]string{"claude": "blocked", "chatgpt": "blocked", "netflix": "unlocked"},
			CheckedAt: now,
		},
		"SG-clean": {
			Node:      "SG-clean",
			Country:   "SG",
			IPScore:   85,
			Services:  map[string]string{"claude": "unlocked", "chatgpt": "unlocked", "netflix": "unlocked"},
			CheckedAt: now,
		},
		"US-dirty": {
			Node:      "US-dirty",
			Country:   "US",
			IPScore:   35,
			Services:  map[string]string{"claude": "unlocked", "chatgpt": "unlocked"},
			CheckedAt: now,
		},
		"JP-clean": {
			Node:      "JP-clean",
			Country:   "JP",
			IPScore:   78,
			Services:  map[string]string{"claude": "unlocked", "chatgpt": "unlocked"},
			CheckedAt: now,
		},
	}

	gp := &GroupPolicy{
		Mode:            "fallback",
		Disabled:        map[string]bool{},
		Priority:        map[string]int{"HK-fast": 1, "US-dirty": 1, "SG-clean": 2, "JP-clean": 2},
		RequireUnlock:   []string{"claude", "chatgpt"},
		AllowedRegions:  []string{"US", "SG", "JP"},
		MinIPScore:      60,
		StrictFailClose: true,
	}

	nodes := []string{"HK-fast", "US-dirty", "SG-clean", "JP-clean"}
	delays := map[string]int{"HK-fast": 25, "US-dirty": 120, "SG-clean": 75, "JP-clean": 55}

	// 1. HK-fast 被地区+Claude 拦截，US-dirty 被纯净度拦截 -> 即使两者是 P1，也必须选 SG-clean
	got, reason := pickFallbackNodeWithGuard(nodes, "SG-clean", delays, gp, unlock, nil, nil)
	if got != "SG-clean" || !strings.Contains(reason, "解锁达标") {
		t.Fatalf("fallback guard pick = (%q, %q), want SG-clean with 解锁达标", got, reason)
	}

	// 2. 即使 JP-clean 延迟更低，fallback 仍坚守当前达标 SG-clean（防 Claude IP 漂移）
	got, _ = pickFallbackNodeWithGuard(nodes, "SG-clean", delays, gp, unlock, nil, nil)
	if got != "SG-clean" {
		t.Fatalf("fallback must stick to current clean node: got %q, want SG-clean", got)
	}

	// 3. SG-clean 触发软死熔断 -> 自动切到同样干净达标的 JP-clean
	got, _ = pickFallbackNodeWithGuard(nodes, "SG-clean", delays, gp, unlock, map[string]bool{"SG-clean": true}, nil)
	if got != "JP-clean" {
		t.Fatalf("breaker open on SG-clean should fail over to JP-clean: got %q", got)
	}

	// 4. 严格防封保护（StrictFailClose=true）：所有干净节点全挂时，绝不能回退到 HK-fast 或 US-dirty
	delays["SG-clean"] = 0
	delays["JP-clean"] = 0
	got, reason = pickFallbackNodeWithGuard(nodes, "SG-clean", delays, gp, unlock, map[string]bool{"SG-clean": true, "JP-clean": true}, nil)
	if got != "" || !strings.Contains(reason, "防封保护") {
		t.Fatalf("strict fail-closed must refuse fallback to blocked/dirty nodes: got (%q, %q)", got, reason)
	}

	// 5. 关闭防封保护（StrictFailClose=false）时，允许降级到在线节点
	gp.StrictFailClose = false
	got, reason = pickFallbackNodeWithGuard(nodes, "SG-clean", delays, gp, unlock, map[string]bool{"SG-clean": true, "JP-clean": true}, nil)
	if got != "HK-fast" || !strings.Contains(reason, "已降级") {
		t.Fatalf("non-strict guard should degrade when all clean nodes dead: got (%q, %q)", got, reason)
	}
}

func TestCircuitBreakerLifecycle(t *testing.T) {
	mgr := newNodeGuardManager(filepath.Join(t.TempDir(), "unlock.json"))

	// AI 严格组：第 1 次失败不熔断，第 2 次失败触发熔断
	if tripped := mgr.RecordProbeFailure("SG-1", "stalled", breakerStrictAIFailLimit); tripped {
		t.Fatalf("first failure should not trip strict AI breaker")
	}
	if mgr.IsBreakerOpen("SG-1") {
		t.Fatalf("breaker should still be closed after 1/2 failure")
	}
	if tripped := mgr.RecordProbeFailure("SG-1", "stalled", breakerStrictAIFailLimit); !tripped {
		t.Fatalf("second failure should trip strict AI breaker")
	}
	if !mgr.IsBreakerOpen("SG-1") {
		t.Fatalf("breaker should be open after tripping")
	}
	snaps := mgr.SnapshotBreakers()
	if _, ok := snaps["SG-1"]; !ok {
		t.Fatalf("expected SG-1 in SnapshotBreakers")
	}

	// 手动解除熔断
	mgr.ResetBreaker("SG-1")
	if mgr.IsBreakerOpen("SG-1") {
		t.Fatalf("breaker should be closed after ResetBreaker")
	}
}
