package main

import (
	"strings"
	"testing"
)

func TestBuildClientPolicyBlockIPv4AndIPv6(t *testing.T) {
	block := buildClientPolicyBlock(map[string]string{
		"192.168.1.10": "DIRECT",
		"2001:db8::1":  "REJECT",
		"not-an-ip":    "DIRECT",
		"192.168.1.11": "bad,target",
	})
	if !strings.Contains(block, `SRC-IP-CIDR,192.168.1.10/32,DIRECT`) {
		t.Fatalf("missing IPv4 policy: %s", block)
	}
	if !strings.Contains(block, `SRC-IP-CIDR,2001:db8::1/128,REJECT`) {
		t.Fatalf("missing IPv6 policy: %s", block)
	}
	if strings.Contains(block, "not-an-ip") || strings.Contains(block, "bad,target") {
		t.Fatalf("invalid policy leaked into block: %s", block)
	}
}
