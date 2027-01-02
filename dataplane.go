package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	defaultTProxyPort  = 7893
	defaultRoutingMark = 255
	defaultTProxyMark  = 1
	defaultTProxyTable = 100
	tproxyNftTableName = "mam_tproxy"
)

var dataPlaneStatePath = "/etc/mam/dataplane.json"

type DataPlaneConfig struct {
	Mode        string `json:"mode"`         // "tun" (default) | "tproxy"
	TProxyPort  int    `json:"tproxy_port"`  // default 7893
	RoutingMark int    `json:"routing_mark"` // default 255 (0xff)
	TProxyMark  int    `json:"tproxy_mark"`  // default 1
	TableID     int    `json:"table_id"`     // default 100
	EnableIPv6  bool   `json:"enable_ipv6"`  // default true
	UpdatedAt   string `json:"updated_at,omitempty"`
}

type DataPlaneCapability struct {
	Supported       bool   `json:"supported"`
	HasNft          bool   `json:"has_nft"`
	HasIP           bool   `json:"has_ip"`
	HasKernelTProxy bool   `json:"has_kernel_tproxy"`
	ActiveNftTable  bool   `json:"active_nft_table"`
	Backend         string `json:"backend,omitempty"` // "nft" | "iptables"
	Reason          string `json:"reason,omitempty"`
}

func defaultDataPlaneConfig() DataPlaneConfig {
	return DataPlaneConfig{
		Mode:        "tun",
		TProxyPort:  defaultTProxyPort,
		RoutingMark: defaultRoutingMark,
		TProxyMark:  defaultTProxyMark,
		TableID:     defaultTProxyTable,
		EnableIPv6:  true,
	}
}

func normalizeDataPlaneConfig(cfg DataPlaneConfig) DataPlaneConfig {
	if cfg.Mode != "tproxy" {
		cfg.Mode = "tun"
	}
	if cfg.TProxyPort < 1024 || cfg.TProxyPort > 65535 {
		cfg.TProxyPort = defaultTProxyPort
	}
	if cfg.RoutingMark <= 0 || cfg.RoutingMark > 0xffff {
		cfg.RoutingMark = defaultRoutingMark
	}
	if cfg.TProxyMark <= 0 || cfg.TProxyMark > 0xffff || cfg.TProxyMark == cfg.RoutingMark {
		cfg.TProxyMark = defaultTProxyMark
	}
	if cfg.TableID < 10 || cfg.TableID > 250 {
		cfg.TableID = defaultTProxyTable
	}
	return cfg
}

func loadDataPlaneConfig() DataPlaneConfig {
	def := defaultDataPlaneConfig()
	b, err := os.ReadFile(dataPlaneStatePath)
	if err != nil || len(b) == 0 {
		return def
	}
	var cfg DataPlaneConfig
	if err := json.Unmarshal(b, &cfg); err != nil {
		return def
	}
	return normalizeDataPlaneConfig(cfg)
}

func saveDataPlaneConfig(cfg DataPlaneConfig) error {
	cfg = normalizeDataPlaneConfig(cfg)
	cfg.UpdatedAt = time.Now().Format(time.RFC3339)
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(dataPlaneStatePath, append(b, '\n'), 0600)
}

func isTProxyMode() bool {
	return loadDataPlaneConfig().Mode == "tproxy"
}

func parseListenPortFromFlag() int {
	if listenAddr == nil {
		return 80
	}
	s := strings.TrimSpace(*listenAddr)
	if idx := strings.LastIndex(s, ":"); idx >= 0 {
		if p, err := strconv.Atoi(s[idx+1:]); err == nil && p > 0 && p <= 65535 {
			return p
		}
	}
	return 80
}

// tproxyIPv6Port returns the dedicated IPv6 TPROXY listener port (TProxyPort + 1).
// Splitting IPv4 (0.0.0.0:TProxyPort) and IPv6 (:::TProxyPort+1) guarantees a real
// AF_INET socket in /proc/net/tcp so Linux nft_tproxy/xt_TPROXY always delivers IPv4
// packets instead of silently dropping them against a dual-stack AF_INET6 socket.
func tproxyIPv6Port(cfg DataPlaneConfig) int {
	if cfg.TProxyPort >= 65535 {
		return cfg.TProxyPort - 1
	}
	return cfg.TProxyPort + 1
}

// validateTProxyPort rejects ports that collide with management/core/inbound listeners
// so the nftables input drop rule can never lock out the panel, SSH, DNS, or proxy APIs.
func validateTProxyPort(port, panelPort int) error {
	if port < 1024 || port > 65534 {
		return fmt.Errorf("TPROXY 端口必须在 1024~65534 之间（端口+1 将预留给 IPv6 TPROXY）")
	}
	reserved := map[int]string{
		22:   "SSH",
		53:   "MosDNS",
		7874: "内部 DNS",
		7890: "Mixed 代理口",
		9090: "Clash API",
		9099: "MosDNS API",
	}
	if panelPort > 0 {
		reserved[panelPort] = "m@m Web 面板"
	}
	checkPorts := []int{port, port + 1}
	inbounds := loadInboundsState().Items
	wg := loadWGState()
	externalAccessMu.RLock()
	stuns := loadExternalAccessState().STUNTunnels
	externalAccessMu.RUnlock()
	ecmps := loadECMPState().Items
	for _, p := range checkPorts {
		if name, clash := reserved[p]; clash {
			return fmt.Errorf("TPROXY 端口 %d 与 %s 端口冲突，请更换其他端口", p, name)
		}
		for _, it := range inbounds {
			if it.Enabled && it.Port == p {
				return fmt.Errorf("TPROXY 端口 %d 与已启用的自定义入站 (%s) 冲突，请更换其他端口", p, it.Name)
			}
		}
		if wg.Enabled && wg.Port == p {
			return fmt.Errorf("TPROXY 端口 %d 与 WireGuard 监听端口冲突，请更换其他端口", p)
		}
		for _, st := range stuns {
			if st.Enabled && st.ListenPort == p {
				return fmt.Errorf("TPROXY 端口 %d 与已启用的 STUN 穿透端口 (%s) 冲突，请更换其他端口", p, st.Name)
			}
		}
		for _, ec := range ecmps {
			if ec.Enabled && ec.LocalPort == p {
				return fmt.Errorf("TPROXY 端口 %d 与已启用的 ECMP 本地监听端口 (%s) 冲突，请更换其他端口", p, ec.Name)
			}
		}
	}
	return nil
}

// isLocalPortInProcState inspects /proc/net/{tcp,tcp6,udp,udp6} for a socket in
// wantState ("0A" for TCP_LISTEN, "07" for bound UDP) on port.
func isLocalPortInProcState(port int, procFiles []string, wantState string) bool {
	targetHex := fmt.Sprintf("%04X", port)
	for _, procFile := range procFiles {
		f, err := os.Open(procFile)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		first := true
		for sc.Scan() {
			if first {
				first = false
				continue
			}
			fields := strings.Fields(sc.Text())
			if len(fields) < 4 || fields[3] != wantState {
				continue
			}
			if idx := strings.LastIndex(fields[1], ":"); idx >= 0 && strings.EqualFold(fields[1][idx+1:], targetHex) {
				_ = f.Close()
				return true
			}
		}
		_ = f.Close()
	}
	return false
}

func isLocalTCPPortListening(port int) bool {
	return isLocalPortInProcState(port, []string{"/proc/net/tcp", "/proc/net/tcp6"}, "0A")
}

func isLocalUDPPortListening(port int) bool {
	return isLocalPortInProcState(port, []string{"/proc/net/udp", "/proc/net/udp6"}, "07")
}

func isLocalIPv4PortListening(port int) bool {
	return isLocalPortInProcState(port, []string{"/proc/net/tcp"}, "0A") &&
		isLocalPortInProcState(port, []string{"/proc/net/udp"}, "07")
}

func isLocalIPv6PortListening(port int) bool {
	return isLocalPortInProcState(port, []string{"/proc/net/tcp6"}, "0A") &&
		isLocalPortInProcState(port, []string{"/proc/net/udp6"}, "07")
}

func waitTProxyPortListening(port int, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if isLocalTCPPortListening(port) && isLocalUDPPortListening(port) {
			return true
		}
		time.Sleep(200 * time.Millisecond)
	}
	return isLocalTCPPortListening(port) && isLocalUDPPortListening(port)
}

func waitTProxyPortsListening(cfg DataPlaneConfig, timeout time.Duration) bool {
	cfg = normalizeDataPlaneConfig(cfg)
	check := func() bool {
		if !isLocalIPv4PortListening(cfg.TProxyPort) {
			return false
		}
		if cfg.EnableIPv6 && !isLocalIPv6PortListening(tproxyIPv6Port(cfg)) {
			return false
		}
		return true
	}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if check() {
			return true
		}
		time.Sleep(200 * time.Millisecond)
	}
	return check()
}

// probeIptablesTProxy: legacy backend for kernels without nf_tables
// (vendor OpenWrt 21.02/4.9 实测: 无 nf_tables/kmod-nft-*, 但有
// xt_TPROXY + xt_socket). Capability is read from /proc netfilter
// target/match registries, no live table is touched.
func probeIptablesTProxy() bool {
	if _, err := exec.LookPath("iptables"); err != nil {
		return false
	}
	targets, err1 := os.ReadFile("/proc/net/ip_tables_targets")
	matches, err2 := os.ReadFile("/proc/net/ip_tables_matches")
	if err1 != nil || err2 != nil {
		return false
	}
	has := func(b []byte, name string) bool {
		for _, line := range strings.Split(string(b), "\n") {
			if strings.TrimSpace(line) == name {
				return true
			}
		}
		return false
	}
	return has(targets, "TPROXY") && has(matches, "socket")
}

// probeTProxyCapability checks nft backend first, then iptables legacy
// backend, without modifying any live netfilter tables.
func probeTProxyCapability() DataPlaneCapability {
	cap := DataPlaneCapability{}
	nftPath, err := exec.LookPath("nft")
	if err == nil && nftPath != "" {
		cap.HasNft = true
	}
	ipPath, err := exec.LookPath("ip")
	if err == nil && ipPath != "" {
		cap.HasIP = true
	}
	if !cap.HasIP {
		cap.Reason = "未检测到 iproute2 (ip) 工具，无法配置策略路由（方向：OpenWrt opkg/apk install ip-full）"
		return cap
	}
	if cap.HasNft {
		if err := exec.Command(nftPath, "list", "table", "inet", tproxyNftTableName).Run(); err == nil {
			cap.ActiveNftTable = true
		}
		// Dry-run validate kernel support via `nft -c -f -`. TPROXY rules need
		// BOTH nft_tproxy (tproxy statement) and nft_socket (socket transparent
		// statement); probe separately so the reason names the missing kmod.
		probes := []struct{ stmt, kmod string }{
			{"meta l4proto tcp tproxy ip to :7893 meta mark set 0x1 accept", "kmod-nft-tproxy"},
			{"meta l4proto { tcp, udp } socket transparent 1 meta mark set 0x1 accept", "kmod-nft-socket"},
		}
		nftOK := true
		for _, pr := range probes {
			probeScript := "table inet __mam_tproxy_probe {\n  chain p {\n    type filter hook prerouting priority mangle; policy accept;\n    " + pr.stmt + "\n  }\n}\n"
			cmd := exec.Command(nftPath, "-c", "-f", "-")
			cmd.Stdin = strings.NewReader(probeScript)
			if out, err := cmd.CombinedOutput(); err != nil {
				nftOK = false
				msg := strings.TrimSpace(string(out))
				if len(msg) > 160 {
					msg = msg[:160]
				}
				cap.Reason = "nft 后端缺 " + pr.kmod + " 模块"
				if msg != "" {
					cap.Reason += " (" + msg + ")"
				}
				break
			}
		}
		if nftOK {
			cap.HasKernelTProxy = true
			cap.Supported = true
			cap.Backend = "nft"
			cap.Reason = ""
			return cap
		}
	}
	if probeIptablesTProxy() {
		cap.HasKernelTProxy = true
		cap.Supported = true
		cap.Backend = "iptables"
		cap.Reason = ""
		return cap
	}
	if cap.Reason == "" {
		cap.Reason = "未检测到 nftables 工具且 iptables xt_TPROXY 不可用"
	}
	cap.Reason += "；iptables 后端亦不可用（方向：OpenWrt opkg/apk install kmod-nft-tproxy kmod-nft-socket，或 kmod-ipt-tproxy iptables-mod-tproxy；厂商内核未编译 nf_tables/xt_TPROXY 时只能用 TUN 或换固件）"
	return cap
}

// splitTProxyWhitelistIPs splits active MosDNS proxy_whitelist_ips into IPv4 and IPv6
// elements when proxy_client_mode == "whitelist". Empty when mode is "all".
func splitTProxyWhitelistIPs() (v4, v6 []string) {
	mcfg := loadMosDNSConfig()
	if mcfg.ProxyClientMode != "whitelist" {
		return nil, nil
	}
	for _, s := range normalizeClientIPList(mcfg.ProxyWhitelistIPs) {
		if strings.Contains(s, ":") {
			v6 = append(v6, s)
		} else {
			v4 = append(v4, s)
		}
	}
	return v4, v6
}

// renderTProxyNftRules renders an idempotent, isolated `table inet mam_tproxy` nftables script.
// Local/private/reserved subnets, DNS :53, SSH :22, panel port, and proxy outbound routing-mark
// are bypassed; 198.18.0.0/15 (Fake-IP) and fc00::/18 (Fake-IPv6) remain routed into TPROXY.
func renderTProxyNftRules(cfg DataPlaneConfig, panelPort int) string {
	cfg = normalizeDataPlaneConfig(cfg)
	if panelPort <= 0 || panelPort > 65535 {
		panelPort = 80
	}
	mgmtPorts := "22"
	if panelPort != 22 {
		mgmtPorts = fmt.Sprintf("22, %d", panelPort)
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "table inet %s\n", tproxyNftTableName)
	fmt.Fprintf(&sb, "delete table inet %s\n\n", tproxyNftTableName)
	fmt.Fprintf(&sb, "table inet %s {\n", tproxyNftTableName)

	// IPv4 bypass set: excludes 198.18.0.0/15 so Fake-IP always enters TPROXY
	sb.WriteString(`  set bypass_v4 {
    type ipv4_addr
    flags interval
    elements = {
      0.0.0.0/8,
      10.0.0.0/8,
      100.64.0.0/10,
      127.0.0.0/8,
      169.254.0.0/16,
      172.16.0.0/12,
      192.168.0.0/16,
      224.0.0.0/4,
      240.0.0.0/4
    }
  }
`)

	// IPv6 bypass set: uses fd00::/8 (ULA) instead of fc00::/7 so Fake-IPv6 (fc00::/18) enters TPROXY
	sb.WriteString(`  set bypass_v6 {
    type ipv6_addr
    flags interval
    elements = {
      ::/128,
      ::1/128,
      fd00::/8,
      fe80::/10,
      ff00::/8
    }
  }
`)
	wlV4, wlV6 := splitTProxyWhitelistIPs()
	if len(wlV4) > 0 {
		sb.WriteString("  set proxy_whitelist_v4 {\n    type ipv4_addr\n    flags interval\n    elements = { " + strings.Join(wlV4, ", ") + " }\n  }\n")
	}
	if len(wlV6) > 0 {
		sb.WriteString("  set proxy_whitelist_v6 {\n    type ipv6_addr\n    flags interval\n    elements = { " + strings.Join(wlV6, ", ") + " }\n  }\n")
	}

	// Prerouting chain: intercepts forwarded LAN traffic into TPROXY without touching host-local processes (e.g. mam-ecmp)
	sb.WriteString("\n  chain prerouting {\n")
	sb.WriteString("    type filter hook prerouting priority mangle; policy accept;\n")
	sb.WriteString("    meta l4proto { tcp, udp } socket transparent 1 meta mark set 0x" + fmt.Sprintf("%x", cfg.TProxyMark) + " accept\n")
	fmt.Fprintf(&sb, "    meta mark 0x%x return\n", cfg.RoutingMark)
	sb.WriteString("    fib daddr type local return\n")
	sb.WriteString("    meta l4proto { tcp, udp } th dport 53 return\n")
	fmt.Fprintf(&sb, "    tcp dport { %s } return\n", mgmtPorts)
	sb.WriteString("    ip daddr @bypass_v4 return\n")
	sb.WriteString("    ip6 daddr @bypass_v6 return\n")
	if len(wlV4) > 0 {
		sb.WriteString("    ip saddr != @proxy_whitelist_v4 return\n")
	}
	if len(wlV6) > 0 {
		sb.WriteString("    ip6 saddr != @proxy_whitelist_v6 return\n")
	}
	if isProxyQUICBlockConfigured() {
		// Let Fake-IP UDP/443 pass through to FORWARD chain REJECT (icmp-port-unreachable) for instant TCP fallback
		sb.WriteString("    ip daddr 198.18.0.0/15 udp dport 443 return\n")
	}
	fmt.Fprintf(&sb, "    meta l4proto { tcp, udp } tproxy ip to 127.0.0.1:%d meta mark set 0x%x accept\n", cfg.TProxyPort, cfg.TProxyMark)
	if cfg.EnableIPv6 {
		fmt.Fprintf(&sb, "    meta l4proto { tcp, udp } tproxy ip6 to [::1]:%d meta mark set 0x%x accept\n", tproxyIPv6Port(cfg), cfg.TProxyMark)
	}
	sb.WriteString("  }\n")
	// Input chain: drop direct connections to gateway_ip:tproxy_port that were NOT
	// transparently redirected by prerouting (missing tproxy_mark), preventing LAN misuse.
	sb.WriteString("\n  chain input {\n")
	sb.WriteString("    type filter hook input priority filter; policy accept;\n")
	fmt.Fprintf(&sb, "    meta mark 0x%x accept\n", cfg.TProxyMark)
	if cfg.EnableIPv6 {
		fmt.Fprintf(&sb, "    meta l4proto { tcp, udp } th dport { %d, %d } drop\n", cfg.TProxyPort, tproxyIPv6Port(cfg))
	} else {
		fmt.Fprintf(&sb, "    meta l4proto { tcp, udp } th dport %d drop\n", cfg.TProxyPort)
	}
	sb.WriteString("  }\n")
	sb.WriteString("}\n")
	return sb.String()
}

// bridge-nf-call-iptables=1 (OpenWrt default) breaks TPROXY delivery for
// LAN clients behind br-lan: bridged frames re-enter IP hooks and the
// diverted SYN is accepted by input but never delivered to the transparent
// listener (ListenDrops grows, no SYN-ACK; VM206 实测，关掉即通).
// Applying TPROXY therefore forces both bridge-nf-call sysctls to 0 and
// remembers the previous values; clearing TPROXY restores them.
var bridgeNFCallPaths = []string{
	"/proc/sys/net/bridge/bridge-nf-call-iptables",
	"/proc/sys/net/bridge/bridge-nf-call-ip6tables",
}

func bridgeNFCallPrevPath() string {
	return strings.TrimSuffix(dataPlaneStatePath, "dataplane.json") + "bridge-nf-call.prev"
}

// writeSysctl writes a /proc/sys value directly, falling back to nsenter
// into the host mount namespace: in Docker the container /proc/sys is
// read-only even with host networking (VM206 实测）, while nsenter -t 1
// (compose pid: host + SYS_ADMIN/SYS_PTRACE) reaches the host value.
func writeSysctl(path, val string) error {
	if err := os.WriteFile(path, []byte(val+"\n"), 0o644); err == nil {
		return nil
	}
	if nsenter, err := exec.LookPath("nsenter"); err == nil {
		cmd := exec.Command(nsenter, "-t", "1", "-m", "sh", "-c", `printf '%s\n' "$1" > "$2"`, "_", val, path)
		if out, err := cmd.CombinedOutput(); err == nil {
			return nil
		} else {
			return fmt.Errorf("nsenter 写 %s 失败: %v (%s)", path, err, strings.TrimSpace(string(out)))
		}
	}
	return fmt.Errorf("写 %s 失败且无 nsenter（Docker 部署需 pid: host + SYS_ADMIN/SYS_PTRACE）", path)
}

func disableBridgeNFCallForTProxy() {
	prevPath := bridgeNFCallPrevPath()
	_, prevExists := os.Stat(prevPath)
	prev := map[string]string{}
	for _, path := range bridgeNFCallPaths {
		b, err := os.ReadFile(path)
		if err != nil {
			continue // no bridge netfilter module: nothing to fix
		}
		prev[path] = strings.TrimSpace(string(b))
		if prev[path] != "0" {
			if err := writeSysctl(path, "0"); err != nil {
				log.Printf("[dataplane] 写 %s=0 失败（TPROXY 在 br-lan 后可能不通）: %v", path, err)
			}
		}
	}
	// Preserve original snapshot if already saved so re-entrant calls don't overwrite "1" with "0"
	if len(prev) > 0 && os.IsNotExist(prevExists) {
		if b, err := json.Marshal(prev); err == nil {
			_ = atomicWriteFile(prevPath, b, 0o600)
		}
	}
}

func restoreBridgeNFCall() {
	b, err := os.ReadFile(bridgeNFCallPrevPath())
	if err != nil {
		return
	}
	prev := map[string]string{}
	if json.Unmarshal(b, &prev) != nil {
		return
	}
	for path, val := range prev {
		if val == "0" || val == "1" {
			_ = writeSysctl(path, val)
		}
	}
	_ = os.Remove(bridgeNFCallPrevPath())
}

// --- iptables legacy TPROXY backend (kernels without nf_tables) ---
const (
	iptTProxyChain = "MAM_TPROXY"
	iptDivertChain = "MAM_DIVERT"
)

// renderIptablesTProxyCmds returns argv lists (without binary name) that
// install the equivalent of renderTProxyNftRules via iptables/ip6tables.
// v6 selects ip6tables rule set.
func renderIptablesTProxyCmds(cfg DataPlaneConfig, panelPort int, v6 bool) [][]string {
	cfg = normalizeDataPlaneConfig(cfg)
	if panelPort <= 0 || panelPort > 65535 {
		panelPort = 80
	}
	mark := fmt.Sprintf("0x%x", cfg.TProxyMark)
	rmark := fmt.Sprintf("0x%x", cfg.RoutingMark)
	portNum := cfg.TProxyPort
	if v6 {
		portNum = tproxyIPv6Port(cfg)
	}
	port := strconv.Itoa(portNum)
	var cmds [][]string
	add := func(args ...string) { cmds = append(cmds, args) }
	// divert chain: established transparent sockets get mark + accept
	add("-t", "mangle", "-N", iptDivertChain)
	add("-t", "mangle", "-A", iptDivertChain, "-j", "MARK", "--set-mark", mark)
	add("-t", "mangle", "-A", iptDivertChain, "-j", "ACCEPT")
	add("-t", "mangle", "-N", iptTProxyChain)
	// bypasses
	add("-t", "mangle", "-A", iptTProxyChain, "-m", "mark", "--mark", rmark, "-j", "RETURN")
	// Bypass traffic destined to local host addresses (equivalent to nft `fib daddr type local return`),
	// protecting public IPv4/IPv6 WAN/inbound ports (WG/VLESS/reverse-proxy) from TPROXY hijack.
	add("-t", "mangle", "-A", iptTProxyChain, "-m", "addrtype", "--dst-type", "LOCAL", "-j", "RETURN")
	for _, proto := range []string{"tcp", "udp"} {
		add("-t", "mangle", "-A", iptTProxyChain, "-p", proto, "--dport", "53", "-j", "RETURN")
	}
	for _, mp := range []int{22, panelPort} {
		add("-t", "mangle", "-A", iptTProxyChain, "-p", "tcp", "--dport", strconv.Itoa(mp), "-j", "RETURN")
	}
	bypass := []string{"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12", "192.168.0.0/16", "224.0.0.0/4", "240.0.0.0/4"}
	if v6 {
		bypass = []string{"::1/128", "fd00::/8", "fe80::/10", "ff00::/8"}
	}
	for _, cidr := range bypass {
		add("-t", "mangle", "-A", iptTProxyChain, "-d", cidr, "-j", "RETURN")
	}
	if !v6 && isProxyQUICBlockConfigured() {
		add("-t", "mangle", "-A", iptTProxyChain, "-d", "198.18.0.0/15", "-p", "udp", "--dport", "443", "-j", "RETURN")
	}
	for _, proto := range []string{"tcp", "udp"} {
		onIP := "127.0.0.1"
		if v6 {
			onIP = "::1"
		}
		add("-t", "mangle", "-A", iptTProxyChain, "-p", proto, "-j", "TPROXY", "--on-ip", onIP, "--on-port", port, "--tproxy-mark", mark+"/"+mark)
	}
	// hook into PREROUTING: divert first, then tproxy chain
	for _, proto := range []string{"tcp", "udp"} {
		add("-t", "mangle", "-A", "PREROUTING", "-p", proto, "-m", "socket", "--transparent", "-j", iptDivertChain)
		add("-t", "mangle", "-A", "PREROUTING", "-p", proto, "-j", iptTProxyChain)
	}
	// input guard: insert at top of INPUT (-I INPUT 1) so it precedes OpenWrt fw3 zone_lan_input ACCEPT
	for _, proto := range []string{"tcp", "udp"} {
		add("-I", "INPUT", "1", "-p", proto, "--dport", port, "-m", "mark", "!", "--mark", mark, "-j", "DROP")
	}
	return cmds
}

func clearIptablesTProxy(cfg DataPlaneConfig) {
	cfg = normalizeDataPlaneConfig(cfg)
	portV4 := strconv.Itoa(cfg.TProxyPort)
	portV6 := strconv.Itoa(tproxyIPv6Port(cfg))
	mark := fmt.Sprintf("0x%x", cfg.TProxyMark)
	for _, bin := range []string{"iptables", "ip6tables"} {
		path, err := exec.LookPath(bin)
		if err != nil {
			continue
		}
		ports := []string{portV4}
		if bin == "ip6tables" {
			ports = []string{portV6, portV4}
		}
		run := func(args ...string) { _ = exec.Command(path, args...).Run() }
		for i := 0; i < 4; i++ {
			for _, proto := range []string{"tcp", "udp"} {
				run("-t", "mangle", "-D", "PREROUTING", "-p", proto, "-m", "socket", "--transparent", "-j", iptDivertChain)
				run("-t", "mangle", "-D", "PREROUTING", "-p", proto, "-j", iptTProxyChain)
				for _, p := range ports {
					run("-D", "INPUT", "-p", proto, "--dport", p, "-m", "mark", "!", "--mark", mark, "-j", "DROP")
				}
			}
		}
		for _, chain := range []string{iptTProxyChain, iptDivertChain} {
			run("-t", "mangle", "-F", chain)
			run("-t", "mangle", "-X", chain)
		}
	}
}

func applyIptablesTProxy(cfg DataPlaneConfig) error {
	cfg = normalizeDataPlaneConfig(cfg)
	sets := []struct {
		bin string
		v6  bool
	}{{"iptables", false}}
	if cfg.EnableIPv6 {
		sets = append(sets, struct {
			bin string
			v6  bool
		}{"ip6tables", true})
	}
	for _, s := range sets {
		path, err := exec.LookPath(s.bin)
		if err != nil {
			if s.v6 {
				continue
			}
			return fmt.Errorf("未找到 iptables 命令（方向：OpenWrt opkg install iptables iptables-mod-tproxy kmod-ipt-tproxy）")
		}
		for _, args := range renderIptablesTProxyCmds(cfg, parseListenPortFromFlag(), s.v6) {
			// -N fails if chain exists after clear race; tolerate only that
			if out, err := exec.Command(path, args...).CombinedOutput(); err != nil {
				if len(args) >= 3 && args[2] == "-N" {
					continue
				}
				if s.v6 {
					log.Printf("[dataplane] ip6tables TPROXY 规则失败（IPv6 降级）: %v (%s)", err, strings.TrimSpace(string(out)))
					break
				}
				return fmt.Errorf("加载 iptables TPROXY 规则失败: %v (%s)", err, strings.TrimSpace(string(out)))
			}
		}
	}
	return nil
}

func tproxySysctlPrevPath() string {
	return strings.TrimSuffix(dataPlaneStatePath, "dataplane.json") + "tproxy-sysctl.prev"
}

// enableTProxyIPv4Sysctls enables accept_local=1 and route_localnet=1 on all/default
// and every non-lo IPv4 interface.
// Why both are required on Linux 6.x+:
//   - accept_local=1: when table 100 has `local default dev lo` for fwmark 0x1,
//     fib_validate_source() classifies marked LAN client packets as RTN_LOCAL and
//     silently drops them as martian_source before INPUT unless accept_local=1.
//   - route_localnet=1: allows TPROXY redirect to 127.0.0.1:<port> from non-lo
//     interfaces so the TPROXY socket only binds loopback (zero LAN exposure).
func enableTProxyIPv4Sysctls() {
	prevPath := tproxySysctlPrevPath()
	_, prevExists := os.Stat(prevPath)
	prev := map[string]string{}
	ifaces := []string{"all", "default"}
	if entries, err := os.ReadDir("/proc/sys/net/ipv4/conf"); err == nil {
		for _, e := range entries {
			name := e.Name()
			if name == "all" || name == "default" || name == "lo" {
				continue
			}
			ifaces = append(ifaces, name)
		}
	}
	for _, iface := range ifaces {
		for _, key := range []string{"accept_local", "route_localnet"} {
			p := filepath.Join("/proc/sys/net/ipv4/conf", iface, key)
			b, err := os.ReadFile(p)
			if err != nil {
				continue
			}
			cur := strings.TrimSpace(string(b))
			prev[p] = cur
			if cur != "1" {
				if err := writeSysctl(p, "1"); err != nil {
					log.Printf("[dataplane] 写 %s=1 失败（IPv4 TPROXY 可能被内核丢包）: %v", p, err)
				}
			}
		}
	}
	if len(prev) > 0 && os.IsNotExist(prevExists) {
		if b, err := json.Marshal(prev); err == nil {
			_ = atomicWriteFile(prevPath, b, 0o600)
		}
	}
}

func restoreTProxyIPv4Sysctls() {
	b, err := os.ReadFile(tproxySysctlPrevPath())
	if err != nil {
		return
	}
	prev := map[string]string{}
	if json.Unmarshal(b, &prev) != nil {
		return
	}
	for p, val := range prev {
		if val == "0" || val == "1" {
			_ = writeSysctl(p, val)
		}
	}
	_ = os.Remove(tproxySysctlPrevPath())
}

func clearTProxyNetRules(cfg DataPlaneConfig) {
	cfg = normalizeDataPlaneConfig(cfg)
	restoreBridgeNFCall()
	restoreTProxyIPv4Sysctls()
	clearIptablesTProxy(cfg)
	if nftPath, err := exec.LookPath("nft"); err == nil {
		_ = exec.Command(nftPath, "delete", "table", "inet", tproxyNftTableName).Run()
	}
	if ipPath, err := exec.LookPath("ip"); err == nil {
		markStr := fmt.Sprintf("0x%x", cfg.TProxyMark)
		tblStr := strconv.Itoa(cfg.TableID)
		for i := 0; i < 4; i++ {
			if err := exec.Command(ipPath, "rule", "del", "fwmark", markStr, "table", tblStr).Run(); err != nil {
				break
			}
		}
		_ = exec.Command(ipPath, "route", "flush", "table", tblStr).Run()
		for i := 0; i < 4; i++ {
			if err := exec.Command(ipPath, "-6", "rule", "del", "fwmark", markStr, "table", tblStr).Run(); err != nil {
				break
			}
		}
		_ = exec.Command(ipPath, "-6", "route", "flush", "table", tblStr).Run()
	}
}

func applyTProxyNetRules(cfg DataPlaneConfig) error {
	cfg = normalizeDataPlaneConfig(cfg)
	ipPath, err := exec.LookPath("ip")
	if err != nil {
		return fmt.Errorf("未找到 ip 命令（方向：OpenWrt opkg/apk install ip-full）")
	}
	capability := probeTProxyCapability()
	if !capability.Supported {
		return fmt.Errorf("TPROXY 不可用: %s", capability.Reason)
	}

	clearTProxyNetRules(cfg)
	disableBridgeNFCallForTProxy()
	enableTProxyIPv4Sysctls()

	if capability.Backend == "iptables" {
		if err := applyIptablesTProxy(cfg); err != nil {
			clearTProxyNetRules(cfg)
			return err
		}
	} else {
		nftPath, _ := exec.LookPath("nft")
		rules := renderTProxyNftRules(cfg, parseListenPortFromFlag())
		cmd := exec.Command(nftPath, "-f", "-")
		cmd.Stdin = bytes.NewBufferString(rules)
		if out, err := cmd.CombinedOutput(); err != nil {
			clearTProxyNetRules(cfg)
			return fmt.Errorf("加载 nftables TPROXY 规则失败: %v (%s)", err, strings.TrimSpace(string(out)))
		}
	}

	markStr := fmt.Sprintf("0x%x", cfg.TProxyMark)
	tblStr := strconv.Itoa(cfg.TableID)
	if out, err := exec.Command(ipPath, "rule", "add", "fwmark", markStr, "table", tblStr).CombinedOutput(); err != nil {
		clearTProxyNetRules(cfg)
		return fmt.Errorf("添加 IPv4 TPROXY 策略路由失败: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	if out, err := exec.Command(ipPath, "route", "replace", "local", "0.0.0.0/0", "dev", "lo", "table", tblStr).CombinedOutput(); err != nil {
		clearTProxyNetRules(cfg)
		return fmt.Errorf("添加 IPv4 local 路由失败: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	if cfg.EnableIPv6 {
		_ = exec.Command(ipPath, "-6", "rule", "add", "fwmark", markStr, "table", tblStr).Run()
		_ = exec.Command(ipPath, "-6", "route", "replace", "local", "::/0", "dev", "lo", "table", tblStr).Run()
	}
	return nil
}

// applyDataPlaneToMihomoConfig updates top-level tproxy-port / routing-mark and tun.enable
// cleanly without duplicating YAML keys.
func applyDataPlaneToMihomoConfig(cfgText string, cfg DataPlaneConfig) string {
	cfg = normalizeDataPlaneConfig(cfg)
	cfgText = strings.ReplaceAll(cfgText, "\r\n", "\n")
	lines := strings.Split(cfgText, "\n")

	// 1. Strip any existing top-level tproxy-port and routing-mark lines to prevent duplicates
	var filtered []string
	for _, raw := range lines {
		if !strings.HasPrefix(raw, " ") && !strings.HasPrefix(raw, "\t") {
			trim := strings.TrimSpace(raw)
			if strings.HasPrefix(trim, "tproxy-port:") || strings.HasPrefix(trim, "routing-mark:") {
				continue
			}
		}
		filtered = append(filtered, raw)
	}

	// 2. Toggle `enable:` inside the top-level `tun:` section
	inTun := false
	tunEnableSet := false
	targetEnable := "true"
	if cfg.Mode == "tproxy" {
		targetEnable = "false"
	}
	for i, raw := range filtered {
		trim := strings.TrimSpace(raw)
		if !strings.HasPrefix(raw, " ") && !strings.HasPrefix(raw, "\t") && strings.HasSuffix(trim, ":") {
			inTun = (trim == "tun:")
			continue
		}
		if inTun && strings.HasPrefix(raw, "  ") && !strings.HasPrefix(raw, "    ") && strings.HasPrefix(trim, "enable:") {
			filtered[i] = "  enable: " + targetEnable
			tunEnableSet = true
		}
	}
	if !tunEnableSet && cfg.Mode == "tproxy" {
		// If tun: existed without an explicit enable: line, insert one
		for i, raw := range filtered {
			if strings.TrimSpace(raw) == "tun:" {
				tail := append([]string{"  enable: false"}, filtered[i+1:]...)
				filtered = append(filtered[:i+1], tail...)
				break
			}
		}
	}

	// 3. When mode == "tproxy", insert routing-mark right after mixed-port (or at top).
	// TPROXY listener itself is rendered inside `listeners:` (with explicit `listen: "::"`)
	// so `allow-lan: false` continues protecting mixed-port 7890 on loopback only.
	if cfg.Mode == "tproxy" {
		inject := []string{
			fmt.Sprintf("routing-mark: %d", cfg.RoutingMark),
		}
		insertIdx := 0
		for i, raw := range filtered {
			if !strings.HasPrefix(raw, " ") && strings.HasPrefix(strings.TrimSpace(raw), "mixed-port:") {
				insertIdx = i + 1
				break
			}
		}
		out := make([]string, 0, len(filtered)+len(inject))
		out = append(out, filtered[:insertIdx]...)
		out = append(out, inject...)
		out = append(out, filtered[insertIdx:]...)
		filtered = out
	}

	return strings.Join(filtered, "\n")
}

// reconcileDataPlaneOnStartup restores nftables/iproute2 TPROXY rules after reboot when persisted mode is tproxy.
// Runs asynchronously so panel HTTP startup is never blocked, and waits for proxy TPROXY listeners before attaching rules.
func reconcileDataPlaneOnStartup() {
	cfg := loadDataPlaneConfig()
	if cfg.Mode != "tproxy" {
		return
	}
	go func() {
		// Ensure listeners section matches current split IPv4/IPv6 TPROXY layout (no-op if already synced).
		syncMosDNSSocksListenersToProxy()
		if !waitTProxyPortsListening(cfg, 12*time.Second) {
			log.Printf("[dataplane] 启动等待 TPROXY 监听端口就绪超时 (v4=:%d, v6=:%d)，仍尝试恢复规则", cfg.TProxyPort, tproxyIPv6Port(cfg))
		}
		if err := applyTProxyNetRules(cfg); err != nil {
			log.Printf("[dataplane] 启动恢复 TPROXY 规则失败: %v", err)
		} else {
			log.Printf("[dataplane] 启动已自动恢复 TPROXY nftables 规则与策略路由 (v4=:%d, v6=:%d, mark=0x%x)", cfg.TProxyPort, tproxyIPv6Port(cfg), cfg.RoutingMark)
		}
	}()
}

func handleDataPlaneAPI(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		cfg := loadDataPlaneConfig()
		cap := probeTProxyCapability()
		writeJSON(w, 200, map[string]any{
			"ok":          true,
			"config":      cfg,
			"capability":  cap,
			"active_core": getBackendInfo().Active,
		})
		return
	case http.MethodPost:
		var body struct {
			Mode       string `json:"mode"`
			TProxyPort int    `json:"tproxy_port,omitempty"`
			EnableIPv6 *bool  `json:"enable_ipv6,omitempty"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "invalid json"})
			return
		}
		targetMode := strings.TrimSpace(strings.ToLower(body.Mode))
		if targetMode != "tun" && targetMode != "tproxy" {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "mode must be tun or tproxy"})
			return
		}

		mihomoTxnMu.Lock()
		defer mihomoTxnMu.Unlock()

		oldCfg := loadDataPlaneConfig()
		newCfg := oldCfg
		newCfg.Mode = targetMode
		if body.TProxyPort != 0 {
			if err := validateTProxyPort(body.TProxyPort, parseListenPortFromFlag()); err != nil {
				writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			newCfg.TProxyPort = body.TProxyPort
		}
		if body.EnableIPv6 != nil {
			newCfg.EnableIPv6 = *body.EnableIPv6
		}
		newCfg = normalizeDataPlaneConfig(newCfg)

		if newCfg.Mode == "tproxy" {
			if err := validateTProxyPort(newCfg.TProxyPort, parseListenPortFromFlag()); err != nil {
				writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			cap := probeTProxyCapability()
			if !cap.Supported {
				writeJSON(w, 400, map[string]any{"ok": false, "error": cap.Reason, "capability": cap})
				return
			}
		}

		// Backup existing Mihomo & sing-box configs for atomic rollback
		oldMihomo, mihErr := os.ReadFile(*mihomoCfgPath)
		if mihErr != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": "读取 Mihomo 配置失败: " + mihErr.Error()})
			return
		}
		oldSingBox, _ := os.ReadFile(singboxCfgPath)
		activeCore := getBackendInfo().Active

		rollback := func(reason string) {
			_ = saveDataPlaneConfig(oldCfg)
			_ = atomicWriteFile(*mihomoCfgPath, oldMihomo, 0600)
			if len(oldSingBox) > 0 {
				_ = atomicWriteFile(singboxCfgPath, oldSingBox, 0600)
			}
			svc := mihomoSvcName
			if activeCore == "sing-box" {
				svc = singboxSvcName
			}
			rollbackOK := false
			clearTProxyNetRules(newCfg)
			if oldCfg.Mode == "tproxy" {
				_ = exec.Command("systemctl", "restart", svc).Run()
				if waitProxyServiceReady(svc, 15*time.Second) && waitTProxyPortsListening(oldCfg, 5*time.Second) {
					rollbackOK = (applyTProxyNetRules(oldCfg) == nil)
				}
			} else {
				_ = exec.Command("systemctl", "restart", svc).Run()
				rollbackOK = waitProxyServiceReady(svc, 15*time.Second)
			}
			if !rollbackOK {
				log.Printf("[dataplane] 回滚重启 %s 探活失败，请人工检查", svc)
			}
			invalidateBackendCache()
			suffix := "（已自动回滚至原模式）"
			if !rollbackOK {
				suffix = "（自动回滚后代理核仍未就绪，请检查服务日志并手动恢复）"
			}
			writeJSON(w, 500, map[string]any{"ok": false, "rollback_ok": rollbackOK, "error": reason + suffix})
		}

		// 1. Persist new dataplane state & update Mihomo config
		if err := saveDataPlaneConfig(newCfg); err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": "保存数据面配置失败: " + err.Error()})
			return
		}
		updatedMihomo := applyDataPlaneToMihomoConfig(string(oldMihomo), newCfg)
		updatedMihomo = replaceListenersSectionInConfig(updatedMihomo, loadInboundsState())
		if err := atomicWriteFile(*mihomoCfgPath, []byte(updatedMihomo), 0600); err != nil {
			rollback("写入 Mihomo 配置失败: " + err.Error())
			return
		}

		// 2. If sing-box is active, recompile & validate sing-box config with new dataplane mode
		if activeCore == "sing-box" {
			sbBytes, rep, err := compileSingBoxConfig()
			if err != nil {
				rollback("编译 sing-box 配置失败: " + rep.Error)
				return
			}
			if out, err := validateSingBoxConfig(sbBytes); err != nil {
				rollback("sing-box 配置校验失败: " + err.Error() + " " + out)
				return
			}
			if err := atomicWriteFile(singboxCfgPath, sbBytes, 0600); err != nil {
				rollback("写入 sing-box 配置失败: " + err.Error())
				return
			}
		}

		// 3. Zero-blackhole ordering:
		// - Switching to TPROXY: restart & verify proxy core listening on :tproxy_port FIRST, then attach nft/ip rules.
		// - Switching to TUN: remove nft/ip rules FIRST, then restart proxy core to bring up utun.
		svc := mihomoSvcName
		if activeCore == "sing-box" {
			svc = singboxSvcName
		}
		if newCfg.Mode == "tun" || (oldCfg.Mode == "tproxy" && (oldCfg.TProxyPort != newCfg.TProxyPort || oldCfg.EnableIPv6 != newCfg.EnableIPv6)) {
			clearTProxyNetRules(oldCfg)
		}
		if out, err := exec.Command("systemctl", "restart", svc).CombinedOutput(); err != nil {
			rollback(fmt.Sprintf("重启 %s 失败: %v (%s)", svc, err, strings.TrimSpace(string(out))))
			return
		}
		if !waitProxyServiceReady(svc, 20*time.Second) {
			rollback(fmt.Sprintf("%s 启动或 Clash API 探活超时", svc))
			return
		}
		if newCfg.Mode == "tproxy" {
			if !waitTProxyPortsListening(newCfg, 6*time.Second) {
				rollback(fmt.Sprintf("%s 的 TPROXY 监听端口 :%d 未就绪", svc, newCfg.TProxyPort))
				return
			}
			if err := applyTProxyNetRules(newCfg); err != nil {
				rollback(err.Error())
				return
			}
		}
		invalidateBackendCache()

		msg := "已切换至 TUN 通用数据面模式（已清理 TPROXY 规则）"
		if newCfg.Mode == "tproxy" {
			msg = fmt.Sprintf("已切换至 TPROXY 极速数据面模式（端口 :%d，%s 规则已挂载）", newCfg.TProxyPort, probeTProxyCapability().Backend)
		}
		writeJSON(w, 200, map[string]any{
			"ok":         true,
			"msg":        msg,
			"config":     newCfg,
			"capability": probeTProxyCapability(),
		})
	default:
		writeJSON(w, 405, map[string]any{"ok": false, "error": "method not allowed"})
	}
}
