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

func TestParseCFTunnelRoutesFromLogs(t *testing.T) {
	sample := `2026-12-28T06:22:34Z INF Registered tunnel connection connIndex=0 location=sjc11 protocol=http2
2026-12-28T06:22:37Z INF Updated to new configuration config="{\"ingress\":[{\"hostname\":\"app.example.com\", \"service\":\"http://192.168.1.10:8080\"}, {\"hostname\":\"nas.example.com\", \"service\":\"https://192.168.1.20:5001\"}, {\"service\":\"http_status:404\"}], \"warp-routing\":{\"enabled\":false}}" version=1`
	routes := parseCFTunnelRoutesFromLogs(sample)
	if len(routes) != 2 {
		t.Fatalf("expected 2 routes, got %d: %+v", len(routes), routes)
	}
	if routes[0].Hostname != "app.example.com" || routes[0].Service != "http://192.168.1.10:8080" {
		t.Fatalf("unexpected route[0]: %+v", routes[0])
	}
	if routes[1].Hostname != "nas.example.com" || routes[1].Service != "https://192.168.1.20:5001" {
		t.Fatalf("unexpected route[1]: %+v", routes[1])
	}
}

func TestParseCFTunnelTokenMeta(t *testing.T) {
	// {"a":"1234567890","t":"abcdefg"}
	acc, tun, err := parseCFTunnelTokenMeta("eyJhIjoiMTIzNDU2Nzg5MCIsInQiOiJhYmNkZWZnIn0=")
	if err != nil {
		t.Fatalf("parseCFTunnelTokenMeta failed: %v", err)
	}
	if acc != "1234567890" || tun != "abcdefg" {
		t.Fatalf("unexpected meta: acc=%s tun=%s", acc, tun)
	}
	if _, _, err := parseCFTunnelTokenMeta("not-valid-base64!!!"); err == nil {
		t.Fatal("invalid token must fail")
	}
}

func TestValidateCFTunnelRouteInput(t *testing.T) {
	h, svc, err := validateCFTunnelRouteInput("https://App.Example.com/", "192.168.1.10:8080")
	if err != nil {
		t.Fatalf("valid route failed: %v", err)
	}
	if h != "app.example.com" || svc != "http://192.168.1.10:8080" {
		t.Fatalf("unexpected normalized route: h=%s svc=%s", h, svc)
	}
	if _, _, err := validateCFTunnelRouteInput("badhost", "http://127.0.0.1:80"); err == nil {
		t.Fatal("invalid hostname must fail")
	}
	if _, _, err := validateCFTunnelRouteInput("a.example.com", "ftp://127.0.0.1:21"); err == nil {
		t.Fatal("unsupported protocol must fail")
	}
}
