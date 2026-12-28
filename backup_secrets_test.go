package main

import "testing"

func TestBackupSkipsMCPState(t *testing.T) {
	if !shouldSkipBackupFile("/etc/mihomo/mcp-state.json", "mcp-state.json") {
		t.Fatal("MCP state/token must not be exported in a full backup")
	}
	if shouldSkipBackupFile("/etc/mihomo/config.yaml", "config.yaml") {
		t.Fatal("ordinary Mihomo config must remain in a full backup")
	}
}
