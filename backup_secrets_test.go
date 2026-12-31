package main

import "testing"

func TestBackupSkipsMCPState(t *testing.T) {
	if !shouldSkipBackupFile("/etc/mihomo/mcp-state.json", "mcp-state.json") {
		t.Fatal("MCP state/token must not be exported in a full backup")
	}
	// config.yaml carries subscription URLs + controller secret: it must
	// be excluded from exports (local snapshots keep it for rollback).
	if !shouldSkipBackupFile("/etc/mihomo/config.yaml", "config.yaml") {
		t.Fatal("Mihomo config.yaml (subscription/secret) must be excluded from export backup")
	}
	if shouldSkipBackupFileMode("/etc/mihomo/config.yaml", "config.yaml", true) {
		t.Fatal("local full snapshot must keep config.yaml for rollback")
	}
}
