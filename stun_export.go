package main

import (
	"fmt"
	"net"
	"strconv"
	"strings"
)

// normalizeSTUNPublicHost validates the optional host/domain associated with a
// STUN tunnel rule. It is only used for client config export, never for the
// tunnel's network identity.
func normalizeSTUNPublicHost(raw string) (string, error) {
	host := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(raw), "."))
	if host == "" {
		return "", nil
	}
	if len(host) > 253 || hasUnsafeLineChars(host) {
		return "", fmt.Errorf("STUN 对外域名格式不合法")
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.To4() == nil {
			return "", fmt.Errorf("STUN 对外域名仅支持域名或 IPv4（IPv6 请使用 DDNS 域名）")
		}
		return host, nil
	}
	if !isSafeHostsDomain(host) {
		return "", fmt.Errorf("STUN 对外域名仅支持域名或 IPv4（如 home.example.com）")
	}
	return strings.ToLower(host), nil
}

// stunRuleMatchesInbound reports whether the STUN rule forwards TCP traffic to
// the same local port as the given home-access inbound.
func stunRuleMatchesInbound(rule STUNTunnelRule, inbound InboundItem) bool {
	if strings.ToLower(strings.TrimSpace(rule.Protocol)) != "tcp" {
		return false
	}
	_, portStr, err := net.SplitHostPort(strings.TrimSpace(rule.TargetAddr))
	if err != nil {
		return false
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return false
	}
	return port == inbound.Port
}

// resolveSTUNExportHost prefers the host explicitly associated with the STUN
// rule. Without one, it uses an enabled DDNS domain whose last resolved IP
// matches the current STUN public IP, and finally falls back to the public IP.
func resolveSTUNExportHost(rule STUNTunnelRule, status STUNTunnelStatus, ddns []DDNSTask) string {
	if host := strings.TrimSpace(rule.PublicHost); host != "" {
		return host
	}
	publicIP := strings.TrimSpace(status.PublicIP)
	if publicIP == "" {
		return ""
	}
	for _, d := range ddns {
		domain := strings.TrimSpace(d.Domain)
		if !d.Enabled || domain == "" {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(d.LastIP), publicIP) {
			return domain
		}
	}
	return publicIP
}

func resolveSTUNExportEndpoint(rule STUNTunnelRule, status STUNTunnelStatus, ddns []DDNSTask) (string, int, error) {
	if !rule.Enabled {
		return "", 0, fmt.Errorf("STUN 规则未启用")
	}
	if !status.Running || status.PublicPort < 1 || status.PublicPort > 65535 || strings.TrimSpace(status.PublicIP) == "" {
		return "", 0, fmt.Errorf("STUN 尚未获得公网映射地址，请确认穿透规则已启用并打洞成功")
	}
	host := resolveSTUNExportHost(rule, status, ddns)
	if host == "" {
		return "", 0, fmt.Errorf("无法确定 STUN 公网地址")
	}
	return host, status.PublicPort, nil
}
