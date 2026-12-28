package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestSanitizeTraceTargetRejectsInternalAddresses(t *testing.T) {
	blocked := []string{
		"127.0.0.1", "10.0.0.1", "192.168.0.1", "169.254.169.254",
		"100.64.0.1", "0.0.0.0", "::1", "fe80::1", "fc00::1", "ff02::1",
	}
	for _, raw := range blocked {
		if got, err := sanitizeTraceTarget(raw); err == nil {
			t.Errorf("sanitizeTraceTarget(%q) accepted %q, want rejection", raw, got)
		}
	}
	for _, raw := range []string{"1.1.1.1", "2606:4700:4700::1111", "example.com", "https://example.com/a"} {
		if _, err := sanitizeTraceTarget(raw); err != nil {
			t.Errorf("sanitizeTraceTarget(%q) unexpected error: %v", raw, err)
		}
	}
}

func TestTraceTargetURLBracketsIPv6(t *testing.T) {
	got := traceTargetURL("2606:4700:4700::1111")
	want := "https://[2606:4700:4700::1111]/"
	if got != want {
		t.Fatalf("traceTargetURL = %q, want %q", got, want)
	}
	if _, err := http.NewRequest(http.MethodHead, got, nil); err != nil {
		t.Fatalf("IPv6 trace URL must parse: %v", err)
	}
}

func TestRunTrafficTraceRejectsPrivateLiteral(t *testing.T) {
	if _, err := runTrafficTrace("127.0.0.1", ""); err == nil || !strings.Contains(err.Error(), "公网") {
		t.Fatalf("expected public-address rejection, got %v", err)
	}
}
