package main

import "testing"

func TestNormalizeGroupPolicyModes(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want string
	}{
		{"manual", "manual"},
		{"fallback", "fallback"},
		{"smart", "smart"},
		{"unknown", "manual"},
		{"", "manual"},
	} {
		gp := &GroupPolicy{Mode: tc.in}
		normalizeGroupPolicy(gp)
		if gp.Mode != tc.want {
			t.Fatalf("mode %q normalized to %q, want %q", tc.in, gp.Mode, tc.want)
		}
	}
}

func TestPickFallbackNode(t *testing.T) {
	nodes := []string{"jp-a", "jp-b", "jp-c", "jp-bak"}
	gp := &GroupPolicy{
		Mode:     "fallback",
		Disabled: map[string]bool{},
		Priority: map[string]int{
			"jp-a":   1,
			"jp-b":   1,
			"jp-c":   2,
			"jp-bak": 3,
		},
	}

	// 1. 同级当前节点在线，即使另一 P1 节点延迟低得多也不切换（防 IP 漂移）
	delays := map[string]int{"jp-a": 40, "jp-b": 110, "jp-c": 30, "jp-bak": 25}
	got, _ := pickFallbackNode(nodes, "jp-b", delays, gp)
	if got != "jp-b" {
		t.Fatalf("same-tier alive node should stick: got %q, want jp-b", got)
	}

	// 2. 同级当前节点不可达（delay=0），自动切到同级下一个可用节点
	delays["jp-b"] = 0
	got, _ = pickFallbackNode(nodes, "jp-b", delays, gp)
	if got != "jp-a" {
		t.Fatalf("failed P1 node should fail over to alive P1 peer: got %q, want jp-a", got)
	}

	// 3. P1 全部挂了，自动降级到 P2
	delays["jp-a"] = 0
	got, _ = pickFallbackNode(nodes, "jp-a", delays, gp)
	if got != "jp-c" {
		t.Fatalf("all P1 dead should degrade to P2: got %q, want jp-c", got)
	}

	// 4. 当前在 P2 运行，P1 恢复在线后自动回切 P1
	delays["jp-a"] = 65
	got, _ = pickFallbackNode(nodes, "jp-c", delays, gp)
	if got != "jp-a" {
		t.Fatalf("recovered P1 should preempt P2: got %q, want jp-a", got)
	}

	// 5. 被禁用的 P1 节点即使延迟最低也跳过
	gp.Disabled["jp-a"] = true
	delays["jp-a"] = 10
	got, _ = pickFallbackNode(nodes, "jp-a", delays, gp)
	if got != "jp-c" {
		t.Fatalf("disabled P1 node must be skipped: got %q, want jp-c", got)
	}
}
