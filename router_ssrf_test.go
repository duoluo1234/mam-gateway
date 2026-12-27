package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAdapterClientRejectsLoopback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("must not be reached"))
	}))
	defer srv.Close()

	cli := newAdapterHTTPClient(true, time.Second)
	resp, err := cli.Get(srv.URL)
	if err == nil {
		_ = resp.Body.Close()
		t.Fatal("adapter client reached a loopback test server")
	}
	if !strings.Contains(err.Error(), "禁止") && !strings.Contains(err.Error(), "resolve") {
		t.Fatalf("unexpected loopback rejection error: %v", err)
	}
}

func TestForbiddenRouterIP(t *testing.T) {
	for _, s := range []string{"127.0.0.1", "::1", "169.254.169.254", "fe80::1", "224.0.0.1", "0.0.0.0"} {
		ip := net.ParseIP(s)
		if ip == nil {
			t.Fatalf("bad test IP %q", s)
		}
		if !isForbiddenRouterIP(ip) {
			t.Errorf("%s should be forbidden", s)
		}
	}
	for _, s := range []string{"192.168.0.1", "10.0.0.1", "8.8.8.8", "2606:4700:4700::1111"} {
		ip := net.ParseIP(s)
		if ip == nil {
			t.Fatalf("bad test IP %q", s)
		}
		if isForbiddenRouterIP(ip) {
			t.Errorf("%s should remain allowed for LAN router access", s)
		}
	}
}
