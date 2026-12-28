package main

import (
	"strings"
	"testing"
)

func TestValidateCFTunnelToken(t *testing.T) {
	if err := validateCFTunnelToken(""); err != nil {
		t.Fatalf("empty token should be allowed when disabled: %v", err)
	}
	if err := validateCFTunnelToken("short"); err == nil {
		t.Fatal("too-short token must be rejected")
	}
	if err := validateCFTunnelToken("eyJhIjoiMTIzNDU2Nzg5MCIsInQiOiJhYmNkZWZnIn0=\nEvil=1"); err == nil {
		t.Fatal("newline injection in token must be rejected")
	}
	if err := validateCFTunnelToken("eyJhIjoiMTIzNDU2Nzg5MCIsInQiOiJhYmNkZWZnIn0="); err != nil {
		t.Fatalf("valid base64 tunnel token rejected: %v", err)
	}
}

func TestBuildCFTunnelUnit(t *testing.T) {
	u := buildCFTunnelUnit(CFTunnelConfig{Enabled: true, Token: "SECRET_SHOULD_NOT_APPEAR", Protocol: "http2", EdgeIP: "4"})
	if strings.Contains(u, "SECRET_SHOULD_NOT_APPEAR") {
		t.Fatal("tunnel token must never appear in systemd unit file")
	}
	if !strings.Contains(u, "EnvironmentFile=/etc/mam/cf-tunnel.env") {
		t.Fatalf("missing EnvironmentFile in unit:\n%s", u)
	}
	if !strings.Contains(u, "--protocol http2") || !strings.Contains(u, "--edge-ip-version 4") {
		t.Fatalf("missing protocol/edge-ip flags in unit:\n%s", u)
	}
}
