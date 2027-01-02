package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	mosdnsRootDir    = "/etc/mosdns"
	mosdnsRulesDir   = "/etc/mosdns/rules"
	mosdnsCfgYAML    = "/etc/mosdns/config.yaml"
	mosdnsStateJSON  = "/etc/mosdns/mam-dns.json"
	mosdnsCacheDump  = "/var/lib/mam/mosdns-cache.dump"
	mosdnsSocksProxy = "socks5://127.0.0.1:7890"
	mosdnsSocksAddr  = "127.0.0.1:7890"
	mosdnsFakeIPAddr = "127.0.0.1:7874"
)

// MosDNSUpstream 描述一个 MosDNS 上游服务器
type MosDNSUpstream struct {
	Tag       string `json:"tag"`
	Addr      string `json:"addr"`
	Label     string `json:"label"`
	Enabled   bool   `json:"enabled"`
	UseProxy  bool   `json:"use_proxy,omitempty"`
	ProxyNode string `json:"proxy_node,omitempty"` // 空=默认出口(7890)，非空=指定国家策略组或具体代理节点
}

// MosDNSRemoteRuleSet 描述一条用户自定义远程规则集
type MosDNSRemoteRuleSet struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Action  string `json:"action"` // direct | proxy | realip | block
	URL     string `json:"url"`
	Enabled bool   `json:"enabled"`
}

// MosDNSConfig 结构化配置（用于渲染 /etc/mosdns/config.yaml）
type MosDNSConfig struct {
	Mode               string                `json:"mode"`                  // "fakeip" | "realip" | "realip-geoip"
	ListenPort         int                   `json:"listen_port"`           // 默认 53
	APIPort            int                   `json:"api_port"`              // 默认 9099
	CacheEnabled       bool                  `json:"cache_enabled"`         // 缓存总开关
	LazyCacheEnabled   bool                  `json:"lazy_cache_enabled"`    // 乐观缓存开关
	CacheDumpEnabled   bool                  `json:"cache_dump_enabled"`    // 缓存落盘持久化开关
	CacheSize          int                   `json:"cache_size"`            // 默认 20000
	LazyCacheTTL       int                   `json:"lazy_cache_ttl"`        // 默认 86400
	BlockSpecialQTypes bool                  `json:"block_special_qtypes"`  // 屏蔽 Type64/65 (SVCB/HTTPS/ECH)
	IPv6Policy         string                `json:"ipv6_policy"`           // "drop_foreign" | "allow_all" | "drop_all"
	DropForeignAAAA    bool                  `json:"drop_foreign_aaaa"`     // 兼容字段，与 ipv6_policy 联动
	EnableCN           bool                  `json:"enable_cn"`             // 国内直连 (geosite_cn)
	EnableAppleCN      bool                  `json:"enable_apple_cn"`       // 苹果国内直连
	EnableMicrosoftCN  bool                  `json:"enable_microsoft_cn"`   // 微软国内直连
	EnableGoogleCN     bool                  `json:"enable_google_cn"`      // Google 国内直连
	EnableNonCN        bool                  `json:"enable_non_cn"`         // 海外非国内代理
	EnableAdBlock      bool                  `json:"enable_ad_block"`       // 广告拦截 (21万+)
	EnablePCDNBlock    bool                  `json:"enable_pcdn_block"`     // PCDN 屏蔽
	EnableAutoLearn    bool                  `json:"enable_auto_learn"`             // 国内域名自学习 (Real-IP 智能分流命中 CN IP 自动收录)
	ProxyClientMode    string                `json:"proxy_client_mode,omitempty"`   // "all"(默认全屋，排除DIRECT设备) | "whitelist"(仅白名单IP走代理与海外缓存)
	ProxyWhitelistIPs  []string              `json:"proxy_whitelist_ips,omitempty"` // 白名单设备 IP/CIDR 列表
	AutoUpdateGeo      bool                  `json:"auto_update_geo"`               // 定时自动更新 DNS 规则库开关
	AutoUpdateGeoHours int                   `json:"auto_update_geo_hours"` // 自动更新周期（小时，默认 168 = 1 星期）
	LastGeoUpdateAt    int64                 `json:"last_geo_update_at,omitempty"`
	RuleURLs           map[string]string     `json:"rule_urls,omitempty"` // 自定义覆盖内置规则集的获取链接
	CustomRuleSets     []MosDNSRemoteRuleSet `json:"custom_rulesets,omitempty"`
	CNUpstreams        []MosDNSUpstream      `json:"cn_upstreams"`
	ForeignUpstreams   []MosDNSUpstream      `json:"foreign_upstreams"`
	BootstrapDNS       string                `json:"bootstrap_dns"`
	LogLevel           string                `json:"log_level"`
	UpdatedAt          int64                 `json:"updated_at"`
}

type mosdnsSocksBinding struct {
	Tag       string
	Port      int
	ProxyNode string
}

// mosdnsSocksBindings 为需要指定国家组或代理节点的上游分配稳定本地 SOCKS5 端口 (17891+)
func mosdnsSocksBindings(cfg MosDNSConfig) []mosdnsSocksBinding {
	seen := map[string]bool{}
	var out []mosdnsSocksBinding
	add := func(list []MosDNSUpstream) {
		for _, u := range list {
			if !u.Enabled || !u.UseProxy {
				continue
			}
			node := strings.TrimSpace(u.ProxyNode)
			if node == "" || node == "default" || seen[node] {
				continue
			}
			seen[node] = true
			port := 17891 + len(out)
			out = append(out, mosdnsSocksBinding{
				Tag:       fmt.Sprintf("mam-dns-socks-%d", len(out)+1),
				Port:      port,
				ProxyNode: node,
			})
		}
	}
	add(cfg.CNUpstreams)
	add(cfg.ForeignUpstreams)
	return out
}

func mosdnsSocksAddrForUpstream(u MosDNSUpstream, bindings []mosdnsSocksBinding) string {
	node := strings.TrimSpace(u.ProxyNode)
	if node != "" && node != "default" {
		for _, b := range bindings {
			if b.ProxyNode == node {
				return fmt.Sprintf("127.0.0.1:%d", b.Port)
			}
		}
	}
	return mosdnsSocksAddr
}

func sanitizeMosRuleID(id string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(id)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "custom"
	}
	s := b.String()
	if len(s) > 32 {
		s = s[:32]
	}
	return s
}

func defaultMosDNSRuleURLs() map[string]string {
	return map[string]string{
		"geosite_cn":     "https://raw.githubusercontent.com/Loyalsoldier/v2ray-rules-dat/release/direct-list.txt",
		"geosite_non_cn": "https://raw.githubusercontent.com/Loyalsoldier/v2ray-rules-dat/release/proxy-list.txt",
		"apple_cn":       "https://raw.githubusercontent.com/Loyalsoldier/v2ray-rules-dat/release/apple-cn.txt",
		"google_cn":      "https://raw.githubusercontent.com/Loyalsoldier/v2ray-rules-dat/release/google-cn.txt",
		"microsoft_cn":   "https://raw.githubusercontent.com/v2fly/domain-list-community/master/data/microsoft",
		"ad_block":       "https://raw.githubusercontent.com/Loyalsoldier/v2ray-rules-dat/release/reject-list.txt",
		"geoip_cn":       "https://raw.githubusercontent.com/17mon/china_ip_list/master/china_ip_list.txt",
	}
}

// MosDNSMetrics 从 MosDNS /metrics 解析出的实时指标
type MosDNSMetrics struct {
	QueryTotal   int64   `json:"query_total"`
	ErrTotal     int64   `json:"err_total"`
	CacheQuery   int64   `json:"cache_query"`
	CacheHit     int64   `json:"cache_hit"`
	CacheLazyHit int64   `json:"cache_lazy_hit"`
	CacheSize    int64   `json:"cache_size"`
	CacheHitRate float64 `json:"cache_hit_rate"`
	AvgLatencyMs float64 `json:"avg_latency_ms"`
	P50LatencyMs float64 `json:"p50_latency_ms"`
	Goroutines   int64   `json:"goroutines"`
	MemAllocMB   float64 `json:"mem_alloc_mb"`
	SampledAt    int64   `json:"sampled_at"`
}

var (
	mosdnsMu sync.Mutex

	mosdnsProbeCache struct {
		mu   sync.Mutex
		at   time.Time
		data map[string]any
	}
)

func defaultMosDNSConfig() MosDNSConfig {
	return MosDNSConfig{
		Mode:               "fakeip",
		ListenPort:         53,
		APIPort:            9099,
		CacheEnabled:       true,
		LazyCacheEnabled:   true,
		CacheDumpEnabled:   true,
		CacheSize:          20000,
		LazyCacheTTL:       86400,
		BlockSpecialQTypes: true,
		IPv6Policy:         "drop_foreign",
		DropForeignAAAA:    true,
		EnableCN:           true,
		EnableAppleCN:      true,
		EnableMicrosoftCN:  true,
		EnableGoogleCN:     true,
		EnableNonCN:        true,
		EnableAdBlock:      false,
		EnablePCDNBlock:    true,
		EnableAutoLearn:    true,
		AutoUpdateGeo:      true,
		AutoUpdateGeoHours: 168,
		BootstrapDNS:       "223.5.5.5",
		LogLevel:           "warn",
		CNUpstreams: []MosDNSUpstream{
			{Tag: "alidns-doh", Addr: "https://223.5.5.5/dns-query", Label: "阿里 DoH（防53劫持）", Enabled: true},
			{Tag: "dnspod-doh", Addr: "https://1.12.12.12/dns-query", Label: "腾讯 DoH（防53劫持）", Enabled: true},
			{Tag: "alidns-dot", Addr: "tls://223.6.6.6:853", Label: "阿里 DoT（备用加密）", Enabled: false},
			{Tag: "dnspod-dot", Addr: "tls://120.53.53.53:853", Label: "腾讯 DoT（备用加密）", Enabled: false},
			{Tag: "360-doh", Addr: "https://doh.360.cn/dns-query", Label: "360 DoH（备用加密）", Enabled: false},
		},
		ForeignUpstreams: []MosDNSUpstream{
			{Tag: "cloudflare-doh", Addr: "https://1.1.1.1/dns-query", Label: "Cloudflare DoH", Enabled: true, UseProxy: true},
			{Tag: "google-doh", Addr: "https://8.8.8.8/dns-query", Label: "Google DoH", Enabled: true, UseProxy: true},
			{Tag: "quad9-dot", Addr: "tls://9.9.9.9:853", Label: "Quad9 DoT", Enabled: false, UseProxy: true},
			{Tag: "adguard-doh", Addr: "https://dns.adguard-dns.com/dns-query", Label: "AdGuard DoH", Enabled: false, UseProxy: true},
			{Tag: "opendns-doh", Addr: "https://doh.opendns.com/dns-query", Label: "OpenDNS DoH", Enabled: false, UseProxy: true},
		},
		UpdatedAt: time.Now().Unix(),
	}
}

func loadMosDNSConfig() MosDNSConfig {
	raw, err := os.ReadFile(mosdnsStateJSON)
	if err != nil {
		return defaultMosDNSConfig()
	}
	cfg := defaultMosDNSConfig()
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return defaultMosDNSConfig()
	}
	if cfg.Mode != "fakeip" && cfg.Mode != "realip" && cfg.Mode != "realip-geoip" {
		cfg.Mode = "fakeip"
	}
	if cfg.IPv6Policy != "drop_foreign" && cfg.IPv6Policy != "allow_all" && cfg.IPv6Policy != "drop_all" {
		if cfg.DropForeignAAAA {
			cfg.IPv6Policy = "drop_foreign"
		} else {
			cfg.IPv6Policy = "allow_all"
		}
	}
	cfg.DropForeignAAAA = cfg.IPv6Policy == "drop_foreign" || cfg.IPv6Policy == "drop_all"
	if cfg.ListenPort <= 0 || cfg.ListenPort > 65535 {
		cfg.ListenPort = 53
	}
	if cfg.APIPort <= 0 || cfg.APIPort > 65535 {
		cfg.APIPort = 9099
	}
	if cfg.CacheSize <= 0 {
		cfg.CacheSize = 20000
	}
	if cfg.LazyCacheTTL < 0 {
		cfg.LazyCacheTTL = 86400
	}
	if cfg.BootstrapDNS == "" || net.ParseIP(strings.TrimSpace(cfg.BootstrapDNS)) == nil {
		cfg.BootstrapDNS = "223.5.5.5"
	} else {
		cfg.BootstrapDNS = strings.TrimSpace(cfg.BootstrapDNS)
	}
	switch cfg.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		cfg.LogLevel = "warn"
	}
	if len(cfg.CNUpstreams) == 0 {
		cfg.CNUpstreams = defaultMosDNSConfig().CNUpstreams
	}
	if len(cfg.ForeignUpstreams) == 0 {
		cfg.ForeignUpstreams = defaultMosDNSConfig().ForeignUpstreams
	}
	return cfg
}

func ensureMosDNSRuleFiles() {
	_ = os.MkdirAll(mosdnsRulesDir, 0o755)
	_ = os.MkdirAll(filepath.Dir(mosdnsCacheDump), 0o755)
	for _, f := range []string{
		"direct_domains.txt",
		"proxy_domains.txt",
		"realip_domains.txt",
		"block_domains.txt",
		"pcdn_domains.txt",
		"learned_cn.txt",
		"learned_proxy.txt",
		"learned_override.txt",
		"direct_clients.txt",
		"proxy_whitelist.txt",
		"hosts.txt",
		"geosite_cn.txt",
		"geosite_non_cn.txt",
		"apple_cn.txt",
		"microsoft_cn.txt",
		"google_cn.txt",
		"ad_block.txt",
		"geoip_cn.txt",
	} {
		p := filepath.Join(mosdnsRulesDir, f)
		if _, err := os.Stat(p); err != nil {
			_ = os.WriteFile(p, []byte(""), 0o644)
		}
	}
}

// normalizeClientIPList cleans, validates, deduplicates, and sorts IP/CIDR entries
// for MosDNS ip_set and nftables/iptables whitelist sets.
func normalizeClientIPList(raw []string) []string {
	seen := make(map[string]bool, len(raw))
	out := make([]string, 0, len(raw))
	for _, entry := range raw {
		for _, tok := range strings.FieldsFunc(entry, func(r rune) bool {
			return r == ',' || r == ';' || r == ' ' || r == '\t' || r == '\n' || r == '\r'
		}) {
			s := strings.TrimSpace(tok)
			if s == "" {
				continue
			}
			var norm string
			if strings.Contains(s, "/") {
				if _, ipNet, err := net.ParseCIDR(s); err == nil && ipNet != nil {
					norm = ipNet.String()
				}
			} else if ip := net.ParseIP(s); ip != nil {
				norm = ip.String()
			}
			if norm != "" && !seen[norm] {
				seen[norm] = true
				out = append(out, norm)
			}
		}
	}
	sort.Strings(out)
	return out
}

// collectDirectClientIPs extracts all client IPs currently routed to DIRECT
// (from manual client-policies.json + MAC device groups) so MosDNS routes them
// straight to local cache without touching Fake-IP or remote_cache.
func collectDirectClientIPs() []string {
	merged := collectEffectiveClientPoliciesForSingBox()
	if len(merged) == 0 {
		return nil
	}
	var raw []string
	for ip, tgt := range merged {
		if strings.EqualFold(strings.TrimSpace(tgt), "DIRECT") {
			raw = append(raw, ip)
		}
	}
	return normalizeClientIPList(raw)
}

func writeMosDNSClientScopeFiles(cfg MosDNSConfig) bool {
	_ = os.MkdirAll(mosdnsRulesDir, 0o755)
	changed := false
	writeIfChanged := func(path string, lines []string) {
		want := ""
		if len(lines) > 0 {
			want = strings.Join(lines, "\n") + "\n"
		}
		if cur, err := os.ReadFile(path); err == nil && string(cur) == want {
			return
		}
		if atomicWriteFile(path, []byte(want), 0o644) == nil {
			changed = true
		}
	}
	writeIfChanged(filepath.Join(mosdnsRulesDir, "direct_clients.txt"), collectDirectClientIPs())
	writeIfChanged(filepath.Join(mosdnsRulesDir, "proxy_whitelist.txt"), normalizeClientIPList(cfg.ProxyWhitelistIPs))
	return changed
}

// syncDirectClientsToMosDNS keeps /etc/mosdns/rules/direct_clients.txt aligned
// with client DIRECT policies and reloads MosDNS only when the IP set changes.
func syncDirectClientsToMosDNS() {
	cfg := loadMosDNSConfig()
	if !writeMosDNSClientScopeFiles(cfg) {
		return
	}
	_ = saveAndApplyMosDNSConfig(cfg, true)
}

// renderMosDNSYAML 根据结构化配置生成标准 MosDNS v5 config.yaml
func renderMosDNSYAML(cfg MosDNSConfig) string {
	var b strings.Builder
	b.WriteString("# Auto-generated by m@m (MosDNS @ Mihomo/sing-box) Control Panel\n")
	b.WriteString(fmt.Sprintf("# Mode: %s | Updated: %s\n\n", cfg.Mode, time.Now().Format("2006-01-02 15:04:05")))

	b.WriteString("log:\n")
	effLogLevel := cfg.LogLevel
	if cfg.EnableAutoLearn && (effLogLevel == "warn" || effLogLevel == "error" || effLogLevel == "") {
		// 自学习模式下仅对未知域名探测与纠偏分支输出 query_summary 摘要（常规命中零日志，不影响 QPS）
		effLogLevel = "info"
	}
	b.WriteString(fmt.Sprintf("  level: %s\n", effLogLevel))
	b.WriteString("\napi:\n")
	b.WriteString(fmt.Sprintf("  http: \"127.0.0.1:%d\"\n", cfg.APIPort))
	b.WriteString("\nplugins:\n")

	// 1. 规则集插件（按开关按需加载大规则集，关闭时不占内存）
	writeDomainSet := func(tag, file string) {
		b.WriteString(fmt.Sprintf("  - tag: %s\n", tag))
		b.WriteString("    type: domain_set\n")
		b.WriteString("    args:\n")
		b.WriteString("      files:\n")
		b.WriteString(fmt.Sprintf("        - \"/etc/mosdns/rules/%s\"\n\n", file))
	}

	if cfg.EnableCN {
		writeDomainSet("geosite_cn", "geosite_cn.txt")
	}
	if cfg.EnableAppleCN {
		writeDomainSet("apple_cn", "apple_cn.txt")
	}
	if cfg.EnableMicrosoftCN {
		writeDomainSet("microsoft_cn", "microsoft_cn.txt")
	}
	if cfg.EnableGoogleCN {
		writeDomainSet("google_cn", "google_cn.txt")
	}
	if cfg.EnableNonCN {
		writeDomainSet("geosite_non_cn", "geosite_non_cn.txt")
	}
	if cfg.EnableAdBlock {
		writeDomainSet("ad_block", "ad_block.txt")
	}
	if cfg.EnablePCDNBlock {
		writeDomainSet("pcdn_domains", "pcdn_domains.txt")
	}
	if cfg.EnableAutoLearn {
		writeDomainSet("learned_cn", "learned_cn.txt")
		writeDomainSet("learned_proxy", "learned_proxy.txt")
		writeDomainSet("learned_override", "learned_override.txt")
	}

	b.WriteString("  - tag: geoip_cn\n")
	b.WriteString("    type: ip_set\n")
	b.WriteString("    args:\n")
	b.WriteString("      files:\n")
	b.WriteString("        - \"/etc/mosdns/rules/geoip_cn.txt\"\n\n")

	b.WriteString("  - tag: direct_clients\n")
	b.WriteString("    type: ip_set\n")
	b.WriteString("    args:\n")
	b.WriteString("      files:\n")
	b.WriteString("        - \"/etc/mosdns/rules/direct_clients.txt\"\n\n")

	whitelistActive := cfg.ProxyClientMode == "whitelist" && len(normalizeClientIPList(cfg.ProxyWhitelistIPs)) > 0
	if whitelistActive {
		b.WriteString("  - tag: proxy_whitelist\n")
		b.WriteString("    type: ip_set\n")
		b.WriteString("    args:\n")
		b.WriteString("      files:\n")
		b.WriteString("        - \"/etc/mosdns/rules/proxy_whitelist.txt\"\n\n")
	}

	writeDomainSet("direct_domains", "direct_domains.txt")
	writeDomainSet("proxy_domains", "proxy_domains.txt")
	writeDomainSet("realip_domains", "realip_domains.txt")
	writeDomainSet("block_domains", "block_domains.txt")

	for _, cr := range cfg.CustomRuleSets {
		if !cr.Enabled {
			continue
		}
		sid := sanitizeMosRuleID(cr.ID)
		writeDomainSet("custom_rs_"+sid, "custom_"+sid+".txt")
	}

	b.WriteString("  - tag: custom_hosts\n")
	b.WriteString("    type: hosts\n")
	b.WriteString("    args:\n")
	b.WriteString("      files:\n")
	b.WriteString("        - \"/etc/mosdns/rules/hosts.txt\"\n\n")

	// 2. 缓存插件（按开关控制：缓存总开关 / 乐观缓存 / 落盘持久化）
	if cfg.CacheEnabled {
		b.WriteString("  - tag: lazy_cache\n")
		b.WriteString("    type: cache\n")
		b.WriteString("    args:\n")
		b.WriteString(fmt.Sprintf("      size: %d\n", cfg.CacheSize))
		if cfg.LazyCacheEnabled && cfg.LazyCacheTTL > 0 {
			b.WriteString(fmt.Sprintf("      lazy_cache_ttl: %d\n", cfg.LazyCacheTTL))
		} else {
			b.WriteString("      lazy_cache_ttl: 0\n")
		}
		if cfg.CacheDumpEnabled {
			b.WriteString(fmt.Sprintf("      dump_file: %q\n", mosdnsCacheDump))
			b.WriteString("      dump_interval: 600\n")
		}
		b.WriteString("\n")
	}

	bindings := mosdnsSocksBindings(cfg)

	// 3. 国内上游转发器（默认启用加密 DoH 防主路由 UDP/53 劫持；223.5.5.5 / 119.29.29.29 明文 UDP 需豁免 53 劫持后按需开启）
	b.WriteString("  # 国内上游转发器：默认使用阿里/腾讯 DoH 防主路由 53 劫持；223/119 明文 UDP 豁免劫持后可在面板一键勾选\n")
	b.WriteString("  - tag: forward_local\n")
	b.WriteString("    type: forward\n")
	b.WriteString("    args:\n")
	b.WriteString("      concurrent: 2\n")
	b.WriteString("      upstreams:\n")
	cnCount := 0
	for _, u := range cfg.CNUpstreams {
		if !u.Enabled || strings.TrimSpace(u.Addr) == "" {
			continue
		}
		cnCount++
		b.WriteString(fmt.Sprintf("        - addr: %q\n", strings.TrimSpace(u.Addr)))
		if u.UseProxy {
			b.WriteString(fmt.Sprintf("          socks5: %q\n", mosdnsSocksAddrForUpstream(u, bindings)))
		}
		if strings.HasPrefix(u.Addr, "https://") || strings.HasPrefix(u.Addr, "tls://") {
			b.WriteString(fmt.Sprintf("          bootstrap: %q\n", cfg.BootstrapDNS))
		}
	}
	if cnCount == 0 {
		b.WriteString("        - addr: \"udp://223.5.5.5:53\"\n")
	}
	b.WriteString("\n")

	// 4. 境外上游转发器（Real-IP 或备用）
	b.WriteString("  - tag: forward_remote\n")
	b.WriteString("    type: forward\n")
	b.WriteString("    args:\n")
	b.WriteString("      concurrent: 2\n")
	b.WriteString("      upstreams:\n")
	remCount := 0
	for _, u := range cfg.ForeignUpstreams {
		if !u.Enabled || strings.TrimSpace(u.Addr) == "" {
			continue
		}
		remCount++
		b.WriteString(fmt.Sprintf("        - addr: %q\n", strings.TrimSpace(u.Addr)))
		if u.UseProxy {
			b.WriteString(fmt.Sprintf("          socks5: %q\n", mosdnsSocksAddrForUpstream(u, bindings)))
		}
		if strings.HasPrefix(u.Addr, "https://") || strings.HasPrefix(u.Addr, "tls://") {
			b.WriteString(fmt.Sprintf("          bootstrap: %q\n", cfg.BootstrapDNS))
		}
	}
	if remCount == 0 {
		b.WriteString("        - addr: \"https://1.1.1.1/dns-query\"\n")
		b.WriteString(fmt.Sprintf("          socks5: %q\n", mosdnsSocksAddr))
	}
	b.WriteString("\n")

	// 5. Fake-IP 转发器（指向 Mihomo / sing-box 的 127.0.0.1:7874）
	b.WriteString("  - tag: forward_fakeip\n")
	b.WriteString("    type: forward\n")
	b.WriteString("    args:\n")
	b.WriteString("      upstreams:\n")
	b.WriteString(fmt.Sprintf("        - addr: \"udp://%s\"\n\n", mosdnsFakeIPAddr))

	// 5.5 国内解析子序列（仅对国内真实 IP 启用 lazy_cache，严禁将 Fake-IP 写入缓存）
	// 精细化 HTTPS/SVCB 策略：国内直连照常解析 HTTPS (Type65) 以保留国内大厂 HTTP/3 加速；
	// 仅在全局丢弃 IPv6 (drop_all) 时屏蔽 64/65（防 ipv6hint 抢跑），或在开启类型屏蔽时仅屏蔽 SVCB (64)
	b.WriteString("  - tag: query_local\n")
	b.WriteString("    type: sequence\n")
	b.WriteString("    args:\n")
	if cfg.IPv6Policy == "drop_all" {
		b.WriteString("      - matches: qtype 64 65\n")
		b.WriteString("        exec: reject 0\n")
	} else if cfg.BlockSpecialQTypes {
		b.WriteString("      - matches: qtype 64\n")
		b.WriteString("        exec: reject 0\n")
	}
	if cfg.CacheEnabled {
		b.WriteString("      - exec: $lazy_cache\n")
		b.WriteString("      - matches: has_resp\n")
		b.WriteString("        exec: accept\n")
	}
	b.WriteString("      - exec: $forward_local\n")
	b.WriteString("      - exec: accept\n\n")

	// 5.6 强制境外真实 IP 子序列（realip_domains 命中时跳过 Fake-IP 直接查境外加密 DoH）
	// 代理/境外域名始终屏蔽 Type64/65 (SVCB/HTTPS/ECH)，即使关闭类型屏蔽也不放行，防真实 IP 泄漏与 ECH 破坏嗅探
	dropForeignV6 := cfg.IPv6Policy == "drop_foreign" || cfg.IPv6Policy == "drop_all" || (cfg.IPv6Policy == "" && cfg.DropForeignAAAA)
	if cfg.CacheEnabled {
		b.WriteString("  - tag: remote_cache\n")
		b.WriteString("    type: cache\n")
		b.WriteString("    args:\n")
		b.WriteString("      size: 10000\n")
		b.WriteString("      lazy_cache_ttl: 3600\n\n")
	}

	b.WriteString("  - tag: query_remote_realip\n")
	b.WriteString("    type: sequence\n")
	b.WriteString("    args:\n")
	b.WriteString("      - matches: qtype 64 65\n")
	b.WriteString("        exec: reject 0\n")
	if dropForeignV6 {
		b.WriteString("      - matches: qtype 28\n")
		b.WriteString("        exec: reject 0\n")
	}
	if cfg.CacheEnabled {
		b.WriteString("      - exec: $remote_cache\n")
		b.WriteString("      - matches: has_resp\n")
		b.WriteString("        exec: accept\n")
	}
	b.WriteString("      - exec: $forward_remote\n")
	b.WriteString("      - exec: accept\n\n")

	// 6. 境外解析子序列（Fake-IP 不入 MosDNS 缓存，防重启/切换内核后旧映射失效；Real-IP 模式走独立 remote_cache 降低海外首包延迟）
	// 始终屏蔽 Type64/65 (SVCB/HTTPS/ECH)，避免客户端拿到真实 IPv4/IPv6 hint 绕过 Fake-IP
	b.WriteString("  - tag: query_foreign\n")
	b.WriteString("    type: sequence\n")
	b.WriteString("    args:\n")
	b.WriteString("      - matches: qtype 64 65\n")
	b.WriteString("        exec: reject 0\n")
	if dropForeignV6 {
		b.WriteString("      - matches: qtype 28\n")
		b.WriteString("        exec: reject 0\n")
	}
	if cfg.Mode == "fakeip" {
		b.WriteString("      - exec: $forward_fakeip\n")
		b.WriteString("      - matches: \"!has_resp\"\n")
		b.WriteString("        exec: $forward_remote\n")
	} else {
		if cfg.CacheEnabled {
			b.WriteString("      - exec: $remote_cache\n")
			b.WriteString("      - matches: has_resp\n")
			b.WriteString("        exec: accept\n")
		}
		b.WriteString("      - exec: $forward_remote\n")
	}
	b.WriteString("\n")

	// 7. 兜底解析子序列
	b.WriteString("  - tag: query_fallback\n")
	b.WriteString("    type: sequence\n")
	b.WriteString("    args:\n")
	if cfg.Mode == "realip-geoip" {
		// Real-IP 智能分流模式（0 泄漏）：先查境外缓存，未命中则查境外加密上游，非 CN IP 直接返回；若返回国内 IP 则切国内 DoH 获取最优 CDN
		b.WriteString("      - matches: qtype 64 65\n")
		b.WriteString("        exec: reject 0\n")
		if dropForeignV6 {
			b.WriteString("      - matches: qtype 28\n")
			b.WriteString("        exec: reject 0\n")
		}
		if cfg.CacheEnabled {
			b.WriteString("      - exec: $remote_cache\n")
			b.WriteString("      - matches: has_resp\n")
			b.WriteString("        exec: accept\n")
		}
		b.WriteString("      - exec: $forward_remote\n")
		b.WriteString("      - matches: \"!resp_ip $geoip_cn\"\n")
		if cfg.EnableAutoLearn {
			b.WriteString("        exec: query_summary learn_proxy\n")
			b.WriteString("      - matches: \"!resp_ip $geoip_cn\"\n")
		}
		b.WriteString("        exec: accept\n")
		if cfg.EnableAutoLearn {
			b.WriteString("      - exec: query_summary learn_cn\n")
		}
		b.WriteString("      - exec: goto query_local\n\n")
	} else {
		// Fake-IP 或 Real-IP 零泄漏模式：未知/境外域名绝不先问国内 DNS，做到 0 DNS 泄漏
		b.WriteString("      - exec: goto query_foreign\n\n")
	}

	// 8. 主处理管线
	b.WriteString("  - tag: main_sequence\n")
	b.WriteString("    type: sequence\n")
	b.WriteString("    args:\n")
	b.WriteString("      - exec: metrics_collector main\n")
	if cfg.IPv6Policy == "drop_all" {
		b.WriteString("      - matches: qtype 28\n")
		b.WriteString("        exec: reject 0\n")
	}
	b.WriteString("      - exec: $custom_hosts\n")
	b.WriteString("      - matches: has_resp\n")
	b.WriteString("        exec: accept\n")
	b.WriteString("      - matches: qname $block_domains\n")
	b.WriteString("        exec: reject 3\n")
	if cfg.EnablePCDNBlock {
		b.WriteString("      - matches: qname $pcdn_domains\n")
		b.WriteString("        exec: reject 3\n")
	}
	if cfg.EnableAdBlock {
		b.WriteString("      - matches: qname $ad_block\n")
		b.WriteString("        exec: reject 3\n")
	}
	// 按源 IP 物理缓存隔离：直连设备（及白名单模式下的非白名单设备）直走本地 lazy_cache，
	// 绝不触碰 remote_cache / Fake-IP，双向零毒化且国内解析秒回。
	b.WriteString("      - matches: client_ip $direct_clients\n")
	b.WriteString("        exec: goto query_local\n")
	if whitelistActive {
		b.WriteString("      - matches: \"!client_ip $proxy_whitelist\"\n")
		b.WriteString("        exec: goto query_local\n")
	}
	b.WriteString("      - matches: qname $direct_domains\n")
	b.WriteString("        exec: goto query_local\n")
	b.WriteString("      - matches: qname $realip_domains\n")
	b.WriteString("        exec: goto query_remote_realip\n")
	b.WriteString("      - matches: qname $proxy_domains\n")
	b.WriteString("        exec: goto query_foreign\n")
	for _, cr := range cfg.CustomRuleSets {
		if !cr.Enabled {
			continue
		}
		sid := sanitizeMosRuleID(cr.ID)
		b.WriteString(fmt.Sprintf("      - matches: qname $custom_rs_%s\n", sid))
		switch cr.Action {
		case "block":
			b.WriteString("        exec: reject 3\n")
		case "direct":
			b.WriteString("        exec: goto query_local\n")
		case "realip":
			b.WriteString("        exec: goto query_remote_realip\n")
		default:
			b.WriteString("        exec: goto query_foreign\n")
		}
	}
	if cfg.EnableAppleCN {
		b.WriteString("      - matches: qname $apple_cn\n")
		b.WriteString("        exec: goto query_local\n")
	}
	if cfg.EnableMicrosoftCN {
		b.WriteString("      - matches: qname $microsoft_cn\n")
		b.WriteString("        exec: goto query_local\n")
	}
	if cfg.EnableGoogleCN {
		b.WriteString("      - matches: qname $google_cn\n")
		b.WriteString("        exec: goto query_local\n")
	}
	if cfg.EnableAutoLearn {
		// 纠偏层优先于 geosite_cn：将国内无解析或异常的域名自动转走代理
		b.WriteString("      - matches: qname $learned_override\n")
		b.WriteString("        exec: goto query_foreign\n")
		b.WriteString("      - matches: qname $learned_cn\n")
		b.WriteString("        exec: goto query_local\n")
		b.WriteString("      - matches: qname $learned_proxy\n")
		b.WriteString("        exec: goto query_foreign\n")
	}
	if cfg.EnableCN {
		b.WriteString("      - matches: qname $geosite_cn\n")
		if cfg.EnableAutoLearn {
			// 国内名单查本地；仅当 A 记录(qtype 1)返回 NXDOMAIN(rcode 3) 时才用海外复核，
			// 且仅在海外确实返回有效非国内 IP 时才收录 learn_override，避免误把国内站点拉走代理
			b.WriteString("        exec: $query_local\n")
			b.WriteString("      - matches:\n")
			b.WriteString("          - qname $geosite_cn\n")
			b.WriteString("          - rcode 3\n")
			b.WriteString("          - qtype 1\n")
			b.WriteString("        exec: $forward_remote\n")
			b.WriteString("      - matches:\n")
			b.WriteString("          - qname $geosite_cn\n")
			b.WriteString("          - qtype 1\n")
			b.WriteString("          - has_resp\n")
			b.WriteString("          - \"!rcode 3\"\n")
			b.WriteString("          - \"!resp_ip $geoip_cn\"\n")
			b.WriteString("        exec: query_summary learn_override\n")
			b.WriteString("      - matches: qname $geosite_cn\n")
			b.WriteString("        exec: accept\n")
		} else {
			b.WriteString("        exec: goto query_local\n")
		}
	}
	if cfg.EnableNonCN {
		b.WriteString("      - matches: qname $geosite_non_cn\n")
		b.WriteString("        exec: goto query_foreign\n")
	}
	b.WriteString("      - exec: goto query_fallback\n\n")

	// 9. UDP / TCP 监听入口
	b.WriteString("  - tag: udp_server\n")
	b.WriteString("    type: udp_server\n")
	b.WriteString("    args:\n")
	b.WriteString("      entry: main_sequence\n")
	b.WriteString(fmt.Sprintf("      listen: \":%d\"\n\n", cfg.ListenPort))

	b.WriteString("  - tag: tcp_server\n")
	b.WriteString("    type: tcp_server\n")
	b.WriteString("    args:\n")
	b.WriteString("      entry: main_sequence\n")
	b.WriteString(fmt.Sprintf("      listen: \":%d\"\n", cfg.ListenPort))

	return b.String()
}

func waitMosDNSActive(timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	// Brief settle delay so Type=simple startup crashes are caught
	time.Sleep(400 * time.Millisecond)
	for time.Now().Before(deadline) {
		out, err := exec.Command("systemctl", "is-active", "mosdns.service").Output()
		if err == nil && strings.TrimSpace(string(out)) == "active" {
			return true
		}
		time.Sleep(250 * time.Millisecond)
	}
	return false
}

func saveAndApplyMosDNSConfig(cfg MosDNSConfig, restart bool) error {
	mosdnsMu.Lock()
	defer mosdnsMu.Unlock()

	ensureMosDNSRuleFiles()
	if cfg.ProxyClientMode != "whitelist" {
		cfg.ProxyClientMode = "all"
	}
	cfg.ProxyWhitelistIPs = normalizeClientIPList(cfg.ProxyWhitelistIPs)
	writeMosDNSClientScopeFiles(cfg)
	for _, cr := range cfg.CustomRuleSets {
		p := filepath.Join(mosdnsRulesDir, "custom_"+sanitizeMosRuleID(cr.ID)+".txt")
		if _, err := os.Stat(p); err != nil {
			_ = os.WriteFile(p, []byte(""), 0o644)
		}
	}
	cfg.UpdatedAt = time.Now().Unix()

	oldState, oldStateErr := os.ReadFile(mosdnsStateJSON)
	if oldStateErr != nil && !os.IsNotExist(oldStateErr) {
		return fmt.Errorf("读取旧 mosdns-state.json 失败，已中止保存: %w", oldStateErr)
	}
	hadOldState := (oldStateErr == nil)
	oldYAML, oldYAMLErr := os.ReadFile(mosdnsCfgYAML)
	if oldYAMLErr != nil && !os.IsNotExist(oldYAMLErr) {
		return fmt.Errorf("读取旧 mosdns.yaml 失败，已中止保存: %w", oldYAMLErr)
	}
	hadOldYAML := (oldYAMLErr == nil)

	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	if err := atomicWriteFile(mosdnsStateJSON, append(b, '\n'), 0o600); err != nil {
		return err
	}

	// 若上游配置绑定了指定国家策略组/节点，自动同步本地专属 SOCKS5 listeners 到代理内核
	syncMosDNSSocksListenersToProxy()

	rollbackAll := func() error {
		var rbErrs []string
		if hadOldState {
			if e := atomicWriteFile(mosdnsStateJSON, oldState, 0o600); e != nil {
				rbErrs = append(rbErrs, "恢复 state 失败: "+e.Error())
			}
		} else {
			_ = os.Remove(mosdnsStateJSON)
		}
		if hadOldYAML {
			if e := atomicWriteFile(mosdnsCfgYAML, oldYAML, 0o644); e != nil {
				rbErrs = append(rbErrs, "恢复 YAML 失败: "+e.Error())
			}
		} else {
			_ = os.Remove(mosdnsCfgYAML)
		}
		syncMosDNSSocksListenersToProxy()
		if len(rbErrs) > 0 {
			return fmt.Errorf("%s", strings.Join(rbErrs, "; "))
		}
		return nil
	}

	yamlText := renderMosDNSYAML(cfg)
	if err := atomicWriteFile(mosdnsCfgYAML, []byte(yamlText), 0o644); err != nil {
		_ = rollbackAll()
		return err
	}

	if restart {
		_ = exec.Command("systemctl", "reset-failed", "mosdns.service").Run()
		out, err := exec.Command("systemctl", "restart", "mosdns.service").CombinedOutput()
		if err != nil || !waitMosDNSActive(4*time.Second) {
			rbErr := rollbackAll()
			_ = exec.Command("systemctl", "reset-failed", "mosdns.service").Run()
			rbOut, rbRestartErr := exec.Command("systemctl", "restart", "mosdns.service").CombinedOutput()
			rbHealthy := (rbRestartErr == nil && waitMosDNSActive(4*time.Second))
			rbNote := "已自动回滚并恢复旧配置"
			if rbErr != nil || !rbHealthy {
				rbNote = fmt.Sprintf("回滚恢复异常(%v / %v %s)", rbErr, rbRestartErr, strings.TrimSpace(string(rbOut)))
			}
			if err != nil {
				return fmt.Errorf("重启 mosdns.service 失败（%s）: %v (%s)", rbNote, err, strings.TrimSpace(string(out)))
			}
			return fmt.Errorf("mosdns.service 启动后未保持存活（%s）", rbNote)
		}
		mosdnsProbeCache.mu.Lock()
		mosdnsProbeCache.at = time.Time{}
		mosdnsProbeCache.mu.Unlock()
	}
	// Keep TPROXY kernel whitelist rules aligned when proxy_client_mode/whitelist changes
	if dpCfg := loadDataPlaneConfig(); dpCfg.Mode == "tproxy" {
		_ = applyTProxyNetRules(dpCfg)
	}
	return nil
}

// mosdnsMetricsClient 复用连接池抓取本机 MosDNS Prometheus 指标，避免高频新建 Client 导致 TIME_WAIT 堆积
var mosdnsMetricsClient = &http.Client{Timeout: 2 * time.Second}

// getMosDNSMetrics 从 http://127.0.0.1:9099/metrics 抓取并解析关键 Prometheus 指标
func getMosDNSMetrics() MosDNSMetrics {
	m := MosDNSMetrics{SampledAt: time.Now().Unix()}
	resp, err := mosdnsMetricsClient.Get(strings.TrimRight(*mosdnsAPI, "/") + "/metrics")
	if err != nil {
		return m
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return m
	}
	var latSum, latCnt float64
	type latBucket struct {
		le  float64
		cnt float64
	}
	var buckets []latBucket
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Fields(line)
		if len(parts) < 2 {
			continue
		}
		key, valStr := parts[0], parts[1]
		val, err := strconv.ParseFloat(valStr, 64)
		if err != nil {
			continue
		}
		switch {
		case strings.HasPrefix(key, "mosdns_metrics_collector_query_total"):
			m.QueryTotal += int64(val)
		case strings.HasPrefix(key, "mosdns_metrics_collector_err_total"):
			m.ErrTotal += int64(val)
		case strings.HasPrefix(key, "mosdns_metrics_collector_response_latency_millisecond_bucket"):
			if idx := strings.Index(key, `le="`); idx >= 0 {
				rest := key[idx+4:]
				if end := strings.Index(rest, `"`); end > 0 {
					leStr := rest[:end]
					if leStr != "+Inf" {
						if leVal, e := strconv.ParseFloat(leStr, 64); e == nil {
							buckets = append(buckets, latBucket{le: leVal, cnt: val})
						}
					}
				}
			}
		case strings.HasPrefix(key, "mosdns_metrics_collector_response_latency_millisecond_sum"):
			latSum += val
		case strings.HasPrefix(key, "mosdns_metrics_collector_response_latency_millisecond_count"):
			latCnt += val
		case strings.HasPrefix(key, "mosdns_cache_query_total"):
			m.CacheQuery += int64(val)
		case strings.HasPrefix(key, "mosdns_cache_hit_total"):
			m.CacheHit += int64(val)
		case strings.HasPrefix(key, "mosdns_cache_lazy_hit_total"):
			m.CacheLazyHit += int64(val)
		case strings.HasPrefix(key, "mosdns_cache_size_current"):
			m.CacheSize = int64(val)
		case key == "go_goroutines":
			m.Goroutines = int64(val)
		case key == "go_memstats_alloc_bytes":
			m.MemAllocMB = float64(int(val/1024/1024*10+0.5)) / 10.0
		}
	}
	if latCnt > 0 {
		m.AvgLatencyMs = float64(int((latSum/latCnt)*10+0.5)) / 10.0
		// 从 Prometheus 直方图分桶线性插值估算 P50 中位延迟
		target := latCnt * 0.5
		prevLe, prevCnt := 0.0, 0.0
		for _, bk := range buckets {
			if bk.cnt >= target {
				span := bk.cnt - prevCnt
				est := bk.le
				if span > 0 {
					est = prevLe + (bk.le-prevLe)*((target-prevCnt)/span)
				}
				m.P50LatencyMs = float64(int(est*10+0.5)) / 10.0
				break
			}
			prevLe, prevCnt = bk.le, bk.cnt
		}
	}
	if m.CacheQuery > 0 {
		// mosdns_cache_hit_total already includes lazy hits; do not double-count CacheLazyHit.
		rate := float64(m.CacheHit) / float64(m.CacheQuery) * 100.0
		if rate > 100 {
			rate = 100
		}
		m.CacheHitRate = float64(int(rate*10+0.5)) / 10.0
	}
	return m
}

func flushMosDNSCache() error {
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(strings.TrimRight(*mosdnsAPI, "/") + "/plugins/lazy_cache/flush")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		b, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return nil
}

func readMosDNSVersionCached() string {
	sysCache.mu.Lock()
	if sysCache.mosdnsVer != "" && time.Since(sysCache.mosdnsVerAt) < 5*time.Minute {
		v := sysCache.mosdnsVer
		sysCache.mu.Unlock()
		return v
	}
	sysCache.mu.Unlock()

	ver := "v5"
	if out := runCmd("mosdns", "version"); out != "" {
		ver = strings.TrimSpace(strings.Split(out, "\n")[0])
	}
	sysCache.mu.Lock()
	sysCache.mosdnsVer = ver
	sysCache.mosdnsVerAt = time.Now()
	sysCache.mu.Unlock()
	return ver
}

func readMosDNSActiveCached() string {
	sysCache.mu.Lock()
	if sysCache.mosdnsState != "" && time.Since(sysCache.mosdnsAt) < 4*time.Second {
		v := sysCache.mosdnsState
		sysCache.mu.Unlock()
		return v
	}
	sysCache.mu.Unlock()
	st := runCmd("systemctl", "is-active", "mosdns.service")
	sysCache.mu.Lock()
	sysCache.mosdnsState = st
	sysCache.mosdnsAt = time.Now()
	sysCache.mu.Unlock()
	return st
}

func countNonEmptyLines(path string) int {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	n := 0
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		s := strings.TrimSpace(sc.Text())
		if s != "" && !strings.HasPrefix(s, "#") {
			n++
		}
	}
	return n
}

func probeSingleMosDNSUpstream(u MosDNSUpstream) (ok bool, rttMs float64, detail string) {
	addr := strings.TrimSpace(u.Addr)
	if addr == "" {
		return false, 0, "空地址"
	}
	start := time.Now()

	// DoH 探测
	if strings.HasPrefix(addr, "https://") {
		tr := &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		}
		if u.UseProxy {
			pxAddr := mosdnsSocksAddrForUpstream(u, mosdnsSocksBindings(loadMosDNSConfig()))
			if pu, err := url.Parse("socks5://" + pxAddr); err == nil {
				tr.Proxy = http.ProxyURL(pu)
			}
		}
		client := &http.Client{Timeout: 3500 * time.Millisecond, Transport: tr}
		req, err := http.NewRequest(http.MethodGet, addr+"?dns=AAABAAABAAAAAAAAA2FwaQR0ZXN0AAABAAE", nil)
		if err != nil {
			return false, 0, "无效的 DoH URL: " + err.Error()
		}
		req.Header.Set("Accept", "application/dns-message")
		resp, err := client.Do(req)
		rttMs = float64(int(float64(time.Since(start).Microseconds())/100.0)) / 10.0
		if err != nil {
			return false, rttMs, err.Error()
		}
		_ = resp.Body.Close()
		if resp.StatusCode == 200 || resp.StatusCode == 400 || resp.StatusCode == 415 {
			return true, rttMs, fmt.Sprintf("HTTPS %d", resp.StatusCode)
		}
		return false, rttMs, fmt.Sprintf("HTTP %d", resp.StatusCode)
	}

	// DoT / TCP / UDP 探测
	target := addr
	network := "udp"
	isTLS := false
	if strings.HasPrefix(addr, "tls://") {
		target = strings.TrimPrefix(addr, "tls://")
		network = "tcp"
		isTLS = true
		if !strings.Contains(target, ":") {
			target += ":853"
		}
	} else if strings.HasPrefix(addr, "tcp://") {
		target = strings.TrimPrefix(addr, "tcp://")
		network = "tcp"
		if !strings.Contains(target, ":") {
			target += ":53"
		}
	} else if strings.HasPrefix(addr, "udp://") {
		target = strings.TrimPrefix(addr, "udp://")
		network = "udp"
		if !strings.Contains(target, ":") {
			target += ":53"
		}
	} else if !strings.Contains(target, ":") {
		target += ":53"
	}

	if isTLS {
		conn, err := tls.DialWithDialer(&net.Dialer{Timeout: 2500 * time.Millisecond}, "tcp", target, &tls.Config{InsecureSkipVerify: true})
		rttMs = float64(int(float64(time.Since(start).Microseconds())/100.0)) / 10.0
		if err != nil {
			return false, rttMs, err.Error()
		}
		_ = conn.Close()
		return true, rttMs, "TLS OK"
	}

	if network == "tcp" {
		conn, err := net.DialTimeout("tcp", target, 2500*time.Millisecond)
		rttMs = float64(int(float64(time.Since(start).Microseconds())/100.0)) / 10.0
		if err != nil {
			return false, rttMs, err.Error()
		}
		_ = conn.Close()
		return true, rttMs, "TCP OK"
	}

	// UDP 真实 DNS 查询（查询 qq.com）
	resolver := &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, "udp", target)
		},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
	defer cancel()
	_, err := resolver.LookupHost(ctx, "qq.com")
	rttMs = float64(int(float64(time.Since(start).Microseconds())/100.0)) / 10.0
	if err != nil {
		return false, rttMs, err.Error()
	}
	return true, rttMs, "UDP DNS OK"
}

// ==================== HTTP Handlers ====================

func handleMosDNSStatus(w http.ResponseWriter, r *http.Request) {
	cfg := loadMosDNSConfig()
	metrics := getMosDNSMetrics()
	active := readMosDNSActiveCached()
	ver := readMosDNSVersionCached()

	ruleStats := map[string]int{
		"geosite_cn":     countNonEmptyLines(filepath.Join(mosdnsRulesDir, "geosite_cn.txt")),
		"geosite_non_cn": countNonEmptyLines(filepath.Join(mosdnsRulesDir, "geosite_non_cn.txt")),
		"apple_cn":       countNonEmptyLines(filepath.Join(mosdnsRulesDir, "apple_cn.txt")),
		"microsoft_cn":   countNonEmptyLines(filepath.Join(mosdnsRulesDir, "microsoft_cn.txt")),
		"google_cn":      countNonEmptyLines(filepath.Join(mosdnsRulesDir, "google_cn.txt")),
		"ad_block":       countNonEmptyLines(filepath.Join(mosdnsRulesDir, "ad_block.txt")),
		"geoip_cn":       countNonEmptyLines(filepath.Join(mosdnsRulesDir, "geoip_cn.txt")),
		"direct_domains": countNonEmptyLines(filepath.Join(mosdnsRulesDir, "direct_domains.txt")),
		"proxy_domains":  countNonEmptyLines(filepath.Join(mosdnsRulesDir, "proxy_domains.txt")),
		"realip_domains": countNonEmptyLines(filepath.Join(mosdnsRulesDir, "realip_domains.txt")),
		"block_domains":  countNonEmptyLines(filepath.Join(mosdnsRulesDir, "block_domains.txt")),
		"pcdn_domains":   countNonEmptyLines(filepath.Join(mosdnsRulesDir, "pcdn_domains.txt")),
		"learned_cn":     countNonEmptyLines(filepath.Join(mosdnsRulesDir, "learned_cn.txt")),
		"hosts":          countNonEmptyLines(filepath.Join(mosdnsRulesDir, "hosts.txt")),
	}
	for _, cr := range cfg.CustomRuleSets {
		sid := sanitizeMosRuleID(cr.ID)
		ruleStats["custom_"+sid] = countNonEmptyLines(filepath.Join(mosdnsRulesDir, "custom_"+sid+".txt"))
	}

	writeJSON(w, 200, map[string]any{
		"ok":                true,
		"active":            active == "active",
		"state":             active,
		"version":           ver,
		"mode":              cfg.Mode,
		"listen":            fmt.Sprintf(":%d", cfg.ListenPort),
		"api_port":          cfg.APIPort,
		"metrics":           metrics,
		"rule_stats":        ruleStats,
		"default_rule_urls": defaultMosDNSRuleURLs(),
		"config":            cfg,
	})
}

func handleMosDNSConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		writeJSON(w, 200, map[string]any{"ok": true, "config": loadMosDNSConfig()})
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	var cfg MosDNSConfig
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&cfg); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "JSON 解析失败: " + err.Error()})
		return
	}
	if cfg.Mode != "fakeip" && cfg.Mode != "realip" && cfg.Mode != "realip-geoip" {
		cfg.Mode = "fakeip"
	}
	if cfg.IPv6Policy != "drop_foreign" && cfg.IPv6Policy != "allow_all" && cfg.IPv6Policy != "drop_all" {
		if cfg.DropForeignAAAA {
			cfg.IPv6Policy = "drop_foreign"
		} else {
			cfg.IPv6Policy = "allow_all"
		}
	}
	cfg.DropForeignAAAA = cfg.IPv6Policy == "drop_foreign" || cfg.IPv6Policy == "drop_all"
	if cfg.ListenPort <= 0 || cfg.ListenPort > 65535 {
		cfg.ListenPort = 53
	}
	if cfg.APIPort <= 0 || cfg.APIPort > 65535 {
		cfg.APIPort = 9099
	}
	if cfg.CacheSize < 1000 || cfg.CacheSize > 500000 {
		cfg.CacheSize = 20000
	}
	if cfg.LazyCacheTTL < 0 || cfg.LazyCacheTTL > 604800 {
		cfg.LazyCacheTTL = 86400
	}
	if cfg.BootstrapDNS == "" || net.ParseIP(strings.TrimSpace(cfg.BootstrapDNS)) == nil {
		cfg.BootstrapDNS = "223.5.5.5"
	} else {
		cfg.BootstrapDNS = strings.TrimSpace(cfg.BootstrapDNS)
	}
	switch cfg.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		cfg.LogLevel = "warn"
	}
	sanitizeUpstreams := func(list []MosDNSUpstream) ([]MosDNSUpstream, error) {
		out := make([]MosDNSUpstream, 0, len(list))
		for _, u := range list {
			u.Addr = strings.TrimSpace(u.Addr)
			if u.Addr == "" {
				continue
			}
			if strings.ContainsAny(u.Addr, "\r\n\x00") || strings.ContainsAny(u.Label, "\r\n\x00") || strings.ContainsAny(u.ProxyNode, "\r\n\x00") {
				return nil, fmt.Errorf("上游地址或代理节点包含非法控制字符")
			}
			u.ProxyNode = strings.TrimSpace(u.ProxyNode)
			if u.ProxyNode == "default" {
				u.ProxyNode = ""
			}
			if !(strings.HasPrefix(u.Addr, "https://") || strings.HasPrefix(u.Addr, "tls://") || strings.HasPrefix(u.Addr, "udp://") || strings.HasPrefix(u.Addr, "tcp://") || strings.HasPrefix(u.Addr, "quic://")) {
				return nil, fmt.Errorf("不支持的上游协议（需 https:// / tls:// / udp:// / tcp:// / quic://）: %s", u.Addr)
			}
			out = append(out, u)
		}
		return out, nil
	}
	var err error
	if cfg.CNUpstreams, err = sanitizeUpstreams(cfg.CNUpstreams); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if cfg.ForeignUpstreams, err = sanitizeUpstreams(cfg.ForeignUpstreams); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if err := saveAndApplyMosDNSConfig(cfg, true); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if cfg.Mode != "fakeip" {
		ensureMihomoOverrideDestination()
	}
	_ = syncQUICBlockToProxyConfig(isProxyQUICBlockConfigured(), cfg.Mode)
	if getBackendInfo().Active == "sing-box" {
		mihomoTxnMu.Lock()
		if cfgBytes, _, cerr := compileSingBoxConfig(); cerr == nil {
			if _, verr := validateSingBoxConfig(cfgBytes); verr == nil {
				prevSB, _ := os.ReadFile(singboxCfgPath)
				if atomicWriteFile(singboxCfgPath, cfgBytes, 0o600) == nil {
					if out, rerr := exec.Command("systemctl", "restart", singboxSvcName).CombinedOutput(); rerr != nil || !waitProxyServiceReady(singboxSvcName, 20*time.Second) {
						if len(prevSB) > 0 {
							_ = atomicWriteFile(singboxCfgPath, prevSB, 0o600)
							_ = exec.Command("systemctl", "restart", singboxSvcName).Run()
						}
						log.Printf("[mosdns] 切换解析模式后同步重启 sing-box 失败（已回滚）: %v (%s)", rerr, strings.TrimSpace(string(out)))
					}
				}
			}
		}
		mihomoTxnMu.Unlock()
	}
	writeJSON(w, 200, map[string]any{
		"ok":      true,
		"config":  cfg,
		"message": "MosDNS 配置已保存并重启生效",
	})
}

func handleMosDNSRules(w http.ResponseWriter, r *http.Request) {
	allowed := map[string]string{
		"direct":  "direct_domains.txt",
		"proxy":   "proxy_domains.txt",
		"realip":  "realip_domains.txt",
		"block":   "block_domains.txt",
		"pcdn":    "pcdn_domains.txt",
		"learned": "learned_cn.txt",
		"hosts":   "hosts.txt",
	}
	ensureMosDNSRuleFiles()

	if r.Method == http.MethodGet {
		out := map[string]string{}
		counts := map[string]int{}
		for k, fn := range allowed {
			p := filepath.Join(mosdnsRulesDir, fn)
			b, _ := os.ReadFile(p)
			out[k] = string(b)
			counts[k] = countNonEmptyLines(p)
		}
		writeJSON(w, 200, map[string]any{"ok": true, "rules": out, "counts": counts})
		return
	}

	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}

	var req struct {
		Kind      string `json:"kind"` // direct | proxy | block | hosts
		Content   string `json:"content"`
		SyncProxy *bool  `json:"sync_proxy"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&req); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	fn, ok := allowed[req.Kind]
	if !ok {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "不支持的规则类型: " + req.Kind})
		return
	}
	p := filepath.Join(mosdnsRulesDir, fn)
	oldRuleBytes, oldRuleErr := os.ReadFile(p)
	if oldRuleErr != nil && !os.IsNotExist(oldRuleErr) {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "读取旧规则文件失败: " + oldRuleErr.Error()})
		return
	}
	hadOldRule := (oldRuleErr == nil)
	if err := atomicWriteFile(p, []byte(strings.ReplaceAll(req.Content, "\r\n", "\n")), 0o644); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	_ = exec.Command("systemctl", "reset-failed", "mosdns.service").Run()
	if out, rerr := exec.Command("systemctl", "restart", "mosdns.service").CombinedOutput(); rerr != nil || !waitMosDNSActive(4*time.Second) {
		var restoreErr error
		if hadOldRule {
			restoreErr = atomicWriteFile(p, oldRuleBytes, 0o644)
		} else {
			restoreErr = os.Remove(p)
			if os.IsNotExist(restoreErr) {
				restoreErr = nil
			}
		}
		_ = exec.Command("systemctl", "reset-failed", "mosdns.service").Run()
		rbErr := exec.Command("systemctl", "restart", "mosdns.service").Run()
		rbStatus := "已回滚"
		if restoreErr != nil || rbErr != nil || !waitMosDNSActive(3*time.Second) {
			rbStatus = fmt.Sprintf("回滚异常（文件错误: %v，重启错误: %v），请检查 mosdns 状态", restoreErr, rbErr)
		}
		writeJSON(w, 500, map[string]any{"ok": false, "error": fmt.Sprintf("规则写入后重启 mosdns 失败（%s）: %v %s", rbStatus, rerr, strings.TrimSpace(string(out)))})
		return
	}

	syncedProxy := false
	syncProxy := true
	if req.SyncProxy != nil {
		syncProxy = *req.SyncProxy
	}
	if syncProxy && (req.Kind == "direct" || req.Kind == "proxy") {
		var proxyErr error
		oldRuleContent := ""
		if hadOldRule {
			oldRuleContent = string(oldRuleBytes)
		}
		syncedProxy, proxyErr = syncMosDNSListToProxyCustom(req.Kind, oldRuleContent, req.Content)
		if proxyErr != nil {
			writeJSON(w, 500, map[string]any{
				"ok":           false,
				"kind":         req.Kind,
				"lines":        countNonEmptyLines(p),
				"synced_proxy": syncedProxy,
				"error":        "DNS 规则已保存，但同步到代理内核失败: " + proxyErr.Error(),
			})
			return
		}
	}
	msg := "DNS 规则已保存并重载 MosDNS"
	if syncedProxy {
		msg = "DNS 规则已保存并自动联动同步至代理分流规则（两边已对齐）"
	}
	writeJSON(w, 200, map[string]any{
		"ok":           true,
		"kind":         req.Kind,
		"lines":        countNonEmptyLines(p),
		"synced_proxy": syncedProxy,
		"message":      msg,
	})
}

const (
	mamSyncStartMark = "# --- m@m-proxy-sync-start ---"
	mamSyncEndMark   = "# --- m@m-proxy-sync-end ---"
)

func extractPureDomainRule(raw string) (mosLine string, ok bool) {
	s := strings.TrimSpace(raw)
	if s == "" || strings.HasPrefix(s, "#") || hasUnsafeLineChars(s) {
		return "", false
	}
	lower := strings.ToLower(s)
	for _, item := range []struct{ in, out string }{
		{"exact:", "full:"},
		{"full:", "full:"},
		{"domain:", "domain:"},
	} {
		if strings.HasPrefix(lower, item.in) {
			d, valid := normalizeCustomDomainValue(s[len(item.in):])
			if !valid || !strings.Contains(d, ".") {
				return "", false
			}
			return item.out + d, true
		}
	}
	// Strip Clash/Mihomo prefixes like DOMAIN-SUFFIX,example.com or +.example.com
	upper := strings.ToUpper(s)
	if strings.HasPrefix(upper, "DOMAIN-SUFFIX,") {
		d := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(s[len("DOMAIN-SUFFIX,"):], ".")))
		if d != "" && strings.Contains(d, ".") && !strings.ContainsAny(d, " /:,\"'\\") {
			return "domain:" + d, true
		}
		return "", false
	}
	if strings.HasPrefix(upper, "DOMAIN,") {
		d := strings.ToLower(strings.TrimSpace(s[len("DOMAIN,"):]))
		if d != "" && strings.Contains(d, ".") && !strings.ContainsAny(d, " /:,\"'\\") {
			return "full:" + d, true
		}
		return "", false
	}
	if strings.HasPrefix(s, "+.") || strings.HasPrefix(s, ".") {
		d := strings.ToLower(strings.TrimLeft(s, "+."))
		if d != "" && strings.Contains(d, ".") && !strings.ContainsAny(d, " /:,\"'\\") {
			return "domain:" + d, true
		}
		return "", false
	}
	// Plain domain (reject IP / CIDR / keyword / MosDNS rule prefixes with ':')
	if strings.ContainsAny(s, "/,: \"'\\") || net.ParseIP(s) != nil {
		return "", false
	}
	if strings.Contains(s, ".") {
		return "domain:" + strings.ToLower(s), true
	}
	return "", false
}

func restoreMosDNSFile(path string, oldBytes []byte) error {
	if oldBytes != nil {
		return atomicWriteFile(path, oldBytes, 0o644)
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func writeSyncedMosDNSBlock(filePath string, entries []string) (changed bool, oldBytes []byte, err error) {
	existingBytes, readErr := os.ReadFile(filePath)
	if readErr != nil {
		if !os.IsNotExist(readErr) {
			return false, nil, readErr
		}
	} else {
		oldBytes = existingBytes
	}
	lines := strings.Split(strings.ReplaceAll(string(existingBytes), "\r\n", "\n"), "\n")
	var kept []string
	inBlock := false
	manualSet := map[string]bool{}
	for _, ln := range lines {
		t := strings.TrimSpace(ln)
		if t == mamSyncStartMark {
			inBlock = true
			continue
		}
		if t == mamSyncEndMark {
			inBlock = false
			continue
		}
		if !inBlock {
			kept = append(kept, ln)
			if t != "" && !strings.HasPrefix(t, "#") {
				manualSet[strings.ToLower(t)] = true
			}
		}
	}
	// Trim trailing empty lines
	for len(kept) > 0 && strings.TrimSpace(kept[len(kept)-1]) == "" {
		kept = kept[:len(kept)-1]
	}
	var addLines []string
	seen := map[string]bool{}
	for _, e := range entries {
		if ml, ok := extractPureDomainRule(e); ok && !manualSet[ml] && !seen[ml] {
			seen[ml] = true
			addLines = append(addLines, ml)
		}
	}
	if len(addLines) > 0 {
		kept = append(kept, mamSyncStartMark)
		kept = append(kept, addLines...)
		kept = append(kept, mamSyncEndMark)
	}
	out := strings.Join(kept, "\n")
	if out != "" {
		out += "\n"
	}
	if out == string(existingBytes) {
		return false, oldBytes, nil
	}
	if err := os.MkdirAll(filepath.Dir(filePath), 0o755); err != nil {
		return false, oldBytes, err
	}
	if err := atomicWriteFile(filePath, []byte(out), 0o644); err != nil {
		return false, oldBytes, err
	}
	return true, oldBytes, nil
}

func syncProxyCustomDomainsToMosDNS(directList, proxyList []string) (bool, error) {
	ensureMosDNSRuleFiles()
	directPath := filepath.Join(mosdnsRulesDir, "direct_domains.txt")
	proxyPath := filepath.Join(mosdnsRulesDir, "proxy_domains.txt")
	c1, oldDirect, err := writeSyncedMosDNSBlock(directPath, directList)
	if err != nil {
		return false, err
	}
	c2, oldProxy, err := writeSyncedMosDNSBlock(proxyPath, proxyList)
	if err != nil {
		if c1 {
			_ = restoreMosDNSFile(directPath, oldDirect)
		}
		return false, err
	}
	if !c1 && !c2 {
		return false, nil
	}
	_ = exec.Command("systemctl", "reset-failed", "mosdns.service").Run()
	out, rerr := exec.Command("systemctl", "restart", "mosdns.service").CombinedOutput()
	if rerr != nil || !waitMosDNSActive(4*time.Second) {
		rollback := func() error {
			var firstErr error
			if c1 {
				if e := restoreMosDNSFile(directPath, oldDirect); e != nil && firstErr == nil {
					firstErr = e
				}
			}
			if c2 {
				if e := restoreMosDNSFile(proxyPath, oldProxy); e != nil && firstErr == nil {
					firstErr = e
				}
			}
			return firstErr
		}
		rbErr := rollback()
		_ = exec.Command("systemctl", "reset-failed", "mosdns.service").Run()
		rbOut, rbRestartErr := exec.Command("systemctl", "restart", "mosdns.service").CombinedOutput()
		rbHealthy := rbRestartErr == nil && waitMosDNSActive(4*time.Second)
		note := "已回滚"
		if rbErr != nil || !rbHealthy {
			note = fmt.Sprintf("回滚异常（文件错误: %v，重启错误: %v %s）", rbErr, rbRestartErr, strings.TrimSpace(string(rbOut)))
		}
		if rerr != nil {
			return false, fmt.Errorf("重启 mosdns 失败（%s）: %v (%s)", note, rerr, strings.TrimSpace(string(out)))
		}
		return false, fmt.Errorf("mosdns 启动后未保持存活（%s）", note)
	}
	return true, nil
}

func proxyCustomEntriesFromRuleContent(content string) []string {
	var out []string
	seen := map[string]bool{}
	for _, raw := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		line, ok := extractPureDomainRule(raw)
		if !ok {
			continue
		}
		var entry string
		switch {
		case strings.HasPrefix(line, "full:"):
			entry = "exact:" + strings.TrimPrefix(line, "full:")
		case strings.HasPrefix(line, "domain:"):
			entry = "+." + strings.TrimPrefix(line, "domain:")
		}
		if entry != "" && !seen[entry] {
			seen[entry] = true
			out = append(out, entry)
		}
	}
	return out
}

// mergeProxyCustomEntries synchronizes the domains owned by the MosDNS
// direct/proxy lists into the proxy custom lists. Entries that disappeared
// from the MosDNS list since oldContent are removed, while unrelated manual
// entries in the custom YAML are preserved.
func mergeProxyCustomEntries(existing []string, oldContent, newContent string) ([]string, bool) {
	desired := proxyCustomEntriesFromRuleContent(newContent)
	desiredSet := map[string]bool{}
	for _, entry := range desired {
		desiredSet[entry] = true
	}
	removedSet := map[string]bool{}
	for _, entry := range proxyCustomEntriesFromRuleContent(oldContent) {
		if !desiredSet[entry] {
			removedSet[entry] = true
		}
	}
	changed := false
	seen := map[string]bool{}
	var merged []string
	for _, raw := range existing {
		key := strings.ToLower(strings.TrimSpace(raw))
		if key == "" {
			continue
		}
		if removedSet[key] && !desiredSet[key] {
			changed = true
			continue
		}
		if seen[key] {
			changed = true
			continue
		}
		seen[key] = true
		merged = append(merged, strings.TrimSpace(raw))
	}
	for _, entry := range desired {
		if !seen[entry] {
			seen[entry] = true
			merged = append(merged, entry)
			changed = true
		}
	}
	return merged, changed
}

func syncMosDNSListToProxyCustom(kind, oldContent, newContent string) (bool, error) {
	mihomoTxnMu.Lock()
	defer mihomoTxnMu.Unlock()
	targetFile := filepath.Join(*customDir, "custom-direct.yaml")
	if kind == "proxy" {
		targetFile = filepath.Join(*customDir, "custom-proxy.yaml")
	}
	existingB, readErr := os.ReadFile(targetFile)
	if readErr != nil && !os.IsNotExist(readErr) {
		return false, readErr
	}
	existing := parsePayloadYAML(string(existingB))
	merged, changed := mergeProxyCustomEntries(existing, oldContent, newContent)
	if !changed {
		return false, nil
	}
	if err := os.MkdirAll(*customDir, 0o755); err != nil {
		return false, err
	}
	if err := atomicWriteFile(targetFile, []byte(formatPayloadYAML(merged)), 0o600); err != nil {
		return false, err
	}
	if getBackendInfo().Active == "sing-box" {
		cfgBytes, _, err := compileSingBoxConfig()
		if err != nil {
			return true, fmt.Errorf("编译 sing-box 配置失败: %w", err)
		}
		if _, verr := validateSingBoxConfig(cfgBytes); verr != nil {
			return true, fmt.Errorf("校验 sing-box 配置失败: %w", verr)
		}
		if werr := atomicWriteFile(singboxCfgPath, cfgBytes, 0o600); werr != nil {
			return true, fmt.Errorf("写入 sing-box 配置失败: %w", werr)
		}
		if out, rerr := exec.Command("systemctl", "restart", singboxSvcName).CombinedOutput(); rerr != nil {
			return true, fmt.Errorf("重启 sing-box 失败: %v (%s)", rerr, strings.TrimSpace(string(out)))
		}
	} else {
		reloadPayload, _ := json.Marshal(map[string]string{"path": *mihomoCfgPath})
		rb, rcode, rerr := mihomoReq("PUT", "/configs?force=true", reloadPayload)
		if rerr != nil || rcode < 200 || rcode >= 300 {
			return true, fmt.Errorf("Mihomo 重载配置失败 (HTTP %d): %v %s", rcode, rerr, strings.TrimSpace(string(rb)))
		}
	}
	return true, nil
}

func sanitizeMosDNSDomainList(raw []byte, onlyCNTag bool, extraLines []string) []byte {
	seen := make(map[string]struct{}, 4096)
	var out strings.Builder
	addLine := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" || strings.HasPrefix(s, "#") || strings.HasPrefix(s, "include:") {
			return
		}
		if idx := strings.Index(s, "#"); idx >= 0 {
			s = strings.TrimSpace(s[:idx])
		}
		if onlyCNTag {
			if !strings.Contains(s, "@cn") {
				return
			}
		}
		// 去掉 @cn / @ads 等后缀标签
		if fields := strings.Fields(s); len(fields) > 0 {
			s = fields[0]
		}
		if s == "" || strings.HasPrefix(s, "regexp:") {
			return
		}
		if _, dup := seen[s]; dup {
			return
		}
		seen[s] = struct{}{}
		out.WriteString(s)
		out.WriteByte('\n')
	}
	sc := bufio.NewScanner(strings.NewReader(string(raw)))
	buf := make([]byte, 0, 64*1024)
	sc.Buffer(buf, 1024*1024)
	for sc.Scan() {
		addLine(sc.Text())
	}
	for _, ex := range extraLines {
		addLine(ex)
	}
	return []byte(out.String())
}

func runMosDNSGeoUpdate(onlyID string) (int, int, map[string]any) {
	ensureMosDNSRuleFiles()
	cfg := loadMosDNSConfig()
	defURLs := defaultMosDNSRuleURLs()
	pickURL := func(key string) string {
		if cfg.RuleURLs != nil {
			if u := strings.TrimSpace(cfg.RuleURLs[key]); strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://") {
				return u
			}
		}
		return defURLs[key]
	}

	msExtra := []string{
		"domain:windowsupdate.com",
		"domain:update.microsoft.com",
		"domain:download.microsoft.com",
		"domain:download.windowsupdate.com",
		"domain:wustat.windows.com",
		"domain:ntservicepack.microsoft.com",
		"domain:officecdn.microsoft.com",
		"domain:officecdn-microsoft-com.akamaized.net",
		"domain:cn.bing.com",
		"domain:s-msn-com.akamaized.net",
		"domain:msftconnecttest.com",
		"domain:msftncsi.com",
	}
	type ruleSrc struct {
		name      string
		url       string
		dest      string
		isDomain  bool
		onlyCNTag bool
		extra     []string
		minBytes  int
	}
	sources := []ruleSrc{
		{"geosite_cn", pickURL("geosite_cn"), filepath.Join(mosdnsRulesDir, "geosite_cn.txt"), true, false, nil, 1024},
		{"geosite_non_cn", pickURL("geosite_non_cn"), filepath.Join(mosdnsRulesDir, "geosite_non_cn.txt"), true, false, nil, 1024},
		{"apple_cn", pickURL("apple_cn"), filepath.Join(mosdnsRulesDir, "apple_cn.txt"), true, false, nil, 128},
		{"google_cn", pickURL("google_cn"), filepath.Join(mosdnsRulesDir, "google_cn.txt"), true, false, nil, 128},
		{"microsoft_cn", pickURL("microsoft_cn"), filepath.Join(mosdnsRulesDir, "microsoft_cn.txt"), true, strings.Contains(pickURL("microsoft_cn"), "domain-list-community"), msExtra, 128},
		{"ad_block", pickURL("ad_block"), filepath.Join(mosdnsRulesDir, "ad_block.txt"), true, false, nil, 256},
		{"geoip_cn", pickURL("geoip_cn"), filepath.Join(mosdnsRulesDir, "geoip_cn.txt"), false, false, nil, 256},
	}
	for _, cr := range cfg.CustomRuleSets {
		u := strings.TrimSpace(cr.URL)
		if !(strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://")) {
			continue
		}
		sid := sanitizeMosRuleID(cr.ID)
		sources = append(sources, ruleSrc{
			name:     "custom_" + sid,
			url:      u,
			dest:     filepath.Join(mosdnsRulesDir, "custom_"+sid+".txt"),
			isDomain: true,
			minBytes: 4,
		})
	}
	if onlyID != "" {
		filtered := make([]ruleSrc, 0, 1)
		for _, s := range sources {
			if s.name == onlyID {
				filtered = append(filtered, s)
			}
		}
		if len(filtered) > 0 {
			sources = filtered
		}
	}

	tr := &http.Transport{}
	if pu, err := url.Parse(mosdnsSocksProxy); err == nil {
		tr.Proxy = http.ProxyURL(pu)
	}
	client := &http.Client{Timeout: 35 * time.Second, Transport: tr}
	directClient := &http.Client{Timeout: 25 * time.Second}
	results := map[string]any{}
	okCnt := 0
	for _, s := range sources {
		resp, err := client.Get(s.url)
		if err != nil {
			resp, err = directClient.Get(s.url)
		}
		if err != nil {
			results[s.name] = map[string]any{"ok": false, "error": err.Error()}
			continue
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, 25<<20))
		_ = resp.Body.Close()
		if err != nil || resp.StatusCode != 200 || len(b) < s.minBytes {
			results[s.name] = map[string]any{"ok": false, "error": fmt.Sprintf("HTTP %d (len=%d)", resp.StatusCode, len(b))}
			continue
		}
		if s.isDomain {
			b = sanitizeMosDNSDomainList(b, s.onlyCNTag, s.extra)
		}
		tmp := s.dest + ".tmp"
		if err := os.WriteFile(tmp, b, 0o644); err != nil {
			results[s.name] = map[string]any{"ok": false, "error": err.Error()}
			continue
		}
		_ = os.Rename(tmp, s.dest)
		okCnt++
		results[s.name] = map[string]any{"ok": true, "lines": countNonEmptyLines(s.dest)}
	}
	if okCnt > 0 {
		_ = exec.Command("systemctl", "reset-failed", "mosdns.service").Run()
		_ = exec.Command("systemctl", "restart", "mosdns.service").Run()
		if onlyID == "" {
			cfg.LastGeoUpdateAt = time.Now().Unix()
			if b, merr := json.MarshalIndent(cfg, "", "  "); merr == nil {
				_ = os.WriteFile(mosdnsStateJSON, append(b, '\n'), 0o600)
			}
		}
	}
	return okCnt, len(sources), results
}

func startMosDNSGeoAutoUpdateLoop() {
	go func() {
		time.Sleep(2 * time.Minute)
		ticker := time.NewTicker(30 * time.Minute)
		defer ticker.Stop()
		for range ticker.C {
			cfg := loadMosDNSConfig()
			if !cfg.AutoUpdateGeo {
				continue
			}
			hrs := cfg.AutoUpdateGeoHours
			if hrs <= 0 {
				hrs = 168 // 默认 1 星期
			}
			if cfg.LastGeoUpdateAt > 0 && time.Since(time.Unix(cfg.LastGeoUpdateAt, 0)) < time.Duration(hrs)*time.Hour {
				continue
			}
			okCnt, total, _ := runMosDNSGeoUpdate("")
			log.Printf("[MosDNS-AutoGeo] scheduled update finished: %d/%d succeeded", okCnt, total)
		}
	}()
}

func handleMosDNSUpdateGeo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	var req struct {
		OnlyID string `json:"id"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req)
	okCnt, total, results := runMosDNSGeoUpdate(req.OnlyID)
	writeJSON(w, 200, map[string]any{
		"ok":      true,
		"results": results,
		"message": fmt.Sprintf("已更新 %d/%d 套 DNS 规则集并重载 MosDNS", okCnt, total),
	})
}

func handleMosDNSCacheFlush(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	if !loadMosDNSConfig().CacheEnabled {
		writeJSON(w, 200, map[string]any{"ok": true, "message": "当前缓存总开关已关闭，无需清空"})
		return
	}
	if err := flushMosDNSCache(); err != nil {
		writeJSON(w, 502, map[string]any{"ok": false, "error": "清空缓存失败: " + err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "message": "MosDNS 缓存已清空"})
}

func handleMosDNSYAML(w http.ResponseWriter, r *http.Request) {
	b, err := os.ReadFile(mosdnsCfgYAML)
	if err != nil {
		b = []byte(renderMosDNSYAML(loadMosDNSConfig()))
	}
	writeJSON(w, 200, map[string]any{"ok": true, "path": mosdnsCfgYAML, "yaml": string(b)})
}

func handleMosDNSTest(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Domain string `json:"domain"`
		QType  string `json:"qtype"` // A | AAAA
	}
	if r.Method == http.MethodPost {
		_ = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req)
	} else {
		req.Domain = r.URL.Query().Get("domain")
		req.QType = r.URL.Query().Get("qtype")
	}
	host := strings.TrimSpace(req.Domain)
	if host == "" {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "请输入要测试的域名"})
		return
	}
	network := "ip4"
	if strings.EqualFold(req.QType, "AAAA") {
		network = "ip6"
	}
	start := time.Now()
	resolver := &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{Timeout: 2500 * time.Millisecond}).DialContext(ctx, "udp", "127.0.0.1:53")
		},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ips, err := resolver.LookupIP(ctx, network, host)
	ms := float64(int(float64(time.Since(start).Microseconds())/100.0)) / 10.0

	ipStrs := []string{}
	isFakeIP := false
	for _, ip := range ips {
		ipStrs = append(ipStrs, ip.String())
		if isFakeIPv4Addr(ip) {
			isFakeIP = true
		}
	}
	verdict := "真实 IP（直连或代理由 Mihomo 规则决定）"
	if err != nil {
		verdict = "解析失败或无记录"
	} else if isFakeIP {
		verdict = "Fake-IP 透明代理分流"
	} else if len(ipStrs) == 0 {
		verdict = "空记录 (NODATA)"
	}

	res := map[string]any{
		"ok":         err == nil,
		"domain":     host,
		"qtype":      strings.ToUpper(req.QType),
		"ips":        ipStrs,
		"is_fakeip":  isFakeIP,
		"latency_ms": ms,
		"verdict":    verdict,
	}
	if err != nil {
		res["error"] = err.Error()
	}
	writeJSON(w, 200, res)
}

// 兼容原 LDM 上游健康检查接口（重写为 MosDNS 上游实测）
func handleDNSUpstreamsHealth(w http.ResponseWriter, r *http.Request) {
	force := r.URL.Query().Get("force") == "1"
	mosdnsProbeCache.mu.Lock()
	if !force && mosdnsProbeCache.data != nil && time.Since(mosdnsProbeCache.at) < 20*time.Second {
		d := mosdnsProbeCache.data
		mosdnsProbeCache.mu.Unlock()
		writeJSON(w, 200, d)
		return
	}
	mosdnsProbeCache.mu.Unlock()

	cfg := loadMosDNSConfig()
	type probedItem struct {
		Group    string  `json:"group"`
		Tag      string  `json:"tag"`
		Label    string  `json:"label"`
		Addr     string  `json:"addr"`
		Enabled  bool    `json:"enabled"`
		UseProxy bool    `json:"use_proxy"`
		OK       bool    `json:"ok"`
		RTTMs    float64 `json:"rtt_ms"`
		Detail   string  `json:"detail"`
	}

	var all []probedItem
	var wg sync.WaitGroup
	var mu sync.Mutex

	probeGroup := func(group string, list []MosDNSUpstream) {
		for _, u := range list {
			u := u
			wg.Add(1)
			go func() {
				defer wg.Done()
				it := probedItem{
					Group:    group,
					Tag:      u.Tag,
					Label:    u.Label,
					Addr:     u.Addr,
					Enabled:  u.Enabled,
					UseProxy: u.UseProxy,
				}
				if u.Enabled {
					it.OK, it.RTTMs, it.Detail = probeSingleMosDNSUpstream(u)
				} else {
					it.Detail = "已禁用"
				}
				mu.Lock()
				all = append(all, it)
				mu.Unlock()
			}()
		}
	}

	probeGroup("cn", cfg.CNUpstreams)
	probeGroup("foreign", cfg.ForeignUpstreams)
	wg.Wait()

	data := map[string]any{
		"ok":         true,
		"items":      all,
		"checked_at": time.Now().Unix(),
	}
	mosdnsProbeCache.mu.Lock()
	mosdnsProbeCache.data = data
	mosdnsProbeCache.at = time.Now()
	mosdnsProbeCache.mu.Unlock()
	writeJSON(w, 200, data)
}

// 兼容 LDM 概览与监控卡片的 /api/v1/* 只读指标接口（全部由 MosDNS v5 实时驱动）
func handleMosDNSCompatV1Status(w http.ResponseWriter, r *http.Request) {
	cfg := loadMosDNSConfig()
	m := getMosDNSMetrics()
	writeJSON(w, 200, map[string]any{
		"ok":        true,
		"engine":    "mosdns",
		"version":   readMosDNSVersionCached(),
		"allocator": "go-runtime",
		"mode":      cfg.Mode,
		"active":    readMosDNSActiveCached() == "active",
		"mem_mb":    m.MemAllocMB,
	})
}

func handleMosDNSCompatV1QueryStats(w http.ResponseWriter, r *http.Request) {
	m := getMosDNSMetrics()
	writeJSON(w, 200, map[string]any{
		"ok":                  true,
		"total_queries":       m.QueryTotal,
		"cache_query":         m.CacheQuery,
		"cache_hits":          m.CacheHit,
		"cache_lazy_hits":     m.CacheLazyHit,
		"cache_hit_rate":      m.CacheHitRate,
		"cache_size":          m.CacheSize,
		"error_count":         m.ErrTotal,
		"average_duration_ms": m.AvgLatencyMs,
		"avg_latency_ms":      m.AvgLatencyMs,
		"p50_latency_ms":      m.P50LatencyMs,
	})
}

func handleMosDNSCompatV1EmptyLogs(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{
		"ok":      true,
		"logs":    []any{},
		"entries": []any{},
		"items":   []any{},
		"engine":  "mosdns",
	})
}
