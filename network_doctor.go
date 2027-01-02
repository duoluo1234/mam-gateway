package main

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

// ============================================================================
// Network Doctor & End-to-End Traffic Trace (v1.4.0)
//   - GET/POST /api/mam/doctor/run   : 11 项全链路并发体检 + 综合健康分 + 修复建议
//   - POST     /api/mam/doctor/fix   : 快照留底 + 一键安全自愈 + 自动复检
//   - POST     /api/mam/doctor/trace : 5 步全链路流量追踪 (设备策略→DNS→规则→节点→连通性)
// ============================================================================

type DoctorCheckItem struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Category  string `json:"category"`
	Status    string `json:"status"` // "ok" | "warn" | "error"
	Summary   string `json:"summary"`
	Detail    string `json:"detail,omitempty"`
	FixAction string `json:"fix_action,omitempty"`
	LatencyMs int64  `json:"latency_ms,omitempty"`
}

type DoctorReport struct {
	OK         bool              `json:"ok"`
	CheckedAt  string            `json:"checked_at"`
	Score      int               `json:"score"`
	Grade      string            `json:"grade"`
	OKCount    int               `json:"ok_count"`
	WarnCount  int               `json:"warn_count"`
	ErrorCount int               `json:"error_count"`
	FixableCnt int               `json:"fixable_count"`
	ActiveCore string            `json:"active_core"`
	PhysIface  string            `json:"phys_iface"`
	Items      []DoctorCheckItem `json:"items"`
	DurationMs int64             `json:"duration_ms"`
}

type TraceStep struct {
	Step      int      `json:"step"`
	Key       string   `json:"key"`
	Title     string   `json:"title"`
	Status    string   `json:"status"` // "ok" | "warn" | "error" | "skip"
	Summary   string   `json:"summary"`
	Detail    string   `json:"detail,omitempty"`
	Tags      []string `json:"tags,omitempty"`
	LatencyMs int64    `json:"latency_ms,omitempty"`
}

type TrafficTraceResult struct {
	OK         bool        `json:"ok"`
	Target     string      `json:"target"`
	ClientIP   string      `json:"client_ip,omitempty"`
	TracedAt   string      `json:"traced_at"`
	Verdict    string      `json:"verdict"` // "ok" | "blocked" | "warn" | "error"
	VerdictMsg string      `json:"verdict_msg"`
	Rule       string      `json:"rule,omitempty"`
	Chain      []string    `json:"chain,omitempty"`
	ResolvedIP []string    `json:"resolved_ips,omitempty"`
	Steps      []TraceStep `json:"steps"`
	DurationMs int64       `json:"duration_ms"`
}

func computeDoctorScore(items []DoctorCheckItem) (score int, grade string, okCnt, warnCnt, errCnt, fixCnt int) {
	score = 100
	for _, it := range items {
		switch it.Status {
		case "ok":
			okCnt++
		case "warn":
			warnCnt++
			score -= 8
		case "error":
			errCnt++
			score -= 20
		}
		if it.FixAction != "" && it.Status != "ok" {
			fixCnt++
		}
	}
	if score < 0 {
		score = 0
	}
	switch {
	case score >= 95:
		grade = "S"
	case score >= 85:
		grade = "A"
	case score >= 70:
		grade = "B"
	case score >= 50:
		grade = "C"
	default:
		grade = "D"
	}
	return
}

func localDNSLookup(host string, timeout time.Duration) ([]string, int64, error) {
	t0 := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	r := &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			d := net.Dialer{Timeout: timeout}
			return d.DialContext(ctx, "udp", "127.0.0.1:53")
		},
	}
	ips, err := r.LookupHost(ctx, host)
	ms := time.Since(t0).Milliseconds()
	if ms <= 0 && err == nil {
		ms = 1
	}
	return ips, ms, err
}

func isFakeIPAddr(ipStr string) bool {
	ip := net.ParseIP(strings.TrimSpace(ipStr))
	if ip == nil {
		return false
	}
	v4 := ip.To4()
	if v4 == nil {
		return false
	}
	return v4[0] == 198 && (v4[1] == 18 || v4[1] == 19)
}

func doctorCheckCoreServices() DoctorCheckItem {
	t0 := time.Now()
	mosOut, _ := exec.Command("systemctl", "is-active", "mosdns.service").Output()
	mosActive := strings.TrimSpace(string(mosOut)) == "active"
	bi := getBackendInfo()
	_, code, mErr := mihomoReq("GET", "/version", nil)
	proxyOK := (mErr == nil && code == 200)
	ms := time.Since(t0).Milliseconds()

	if mosActive && proxyOK {
		return DoctorCheckItem{
			ID: "core_services", Name: "核心引擎与控制面", Category: "核心服务", Status: "ok",
			Summary:   fmt.Sprintf("MosDNS 运行中 · 现役代理内核 %s 控制口正常", bi.Active),
			LatencyMs: ms,
		}
	}
	if !mosActive {
		return DoctorCheckItem{
			ID: "core_services", Name: "核心引擎与控制面", Category: "核心服务", Status: "error",
			Summary:   "MosDNS 服务未运行，全屋 DNS 解析可能中断",
			Detail:    "检测到 mosdns.service 非 active 状态",
			FixAction: "restart_mosdns",
			LatencyMs: ms,
		}
	}
	return DoctorCheckItem{
		ID: "core_services", Name: "核心引擎与控制面", Category: "核心服务", Status: "error",
		Summary:   fmt.Sprintf("代理内核 (%s) 控制 API 无响应", bi.Active),
		Detail:    fmt.Sprintf("HTTP=%d err=%v", code, mErr),
		FixAction: "restart_proxy",
		LatencyMs: ms,
	}
}

func doctorCheckEgressRoute() DoctorCheckItem {
	t0 := time.Now()
	iface := detectPhysicalIface()
	if iface == "" {
		return DoctorCheckItem{
			ID: "egress_route", Name: "物理出口与 NAT 转发", Category: "网络环境", Status: "error",
			Summary:   "未检测到有效的 IPv4 默认出口物理网卡",
			LatencyMs: time.Since(t0).Milliseconds(),
		}
	}
	masqV4 := hasMasqRule(false, iface)
	if !masqV4 {
		return DoctorCheckItem{
			ID: "egress_route", Name: "物理出口与 NAT 转发", Category: "网络环境", Status: "warn",
			Summary:   fmt.Sprintf("出口网卡 %s 缺少 IPv4 MASQUERADE 规则", iface),
			Detail:    "旁路由转发流量可能无法正常回包，建议一键修复",
			FixAction: "heal_netopt",
			LatencyMs: time.Since(t0).Milliseconds(),
		}
	}
	return DoctorCheckItem{
		ID: "egress_route", Name: "物理出口与 NAT 转发", Category: "网络环境", Status: "ok",
		Summary:   fmt.Sprintf("默认物理出口 %s · NAT MASQUERADE 正常", iface),
		LatencyMs: time.Since(t0).Milliseconds(),
	}
}

func doctorCheckDNSSplit() DoctorCheckItem {
	t0 := time.Now()
	cnIPs, cnMs, cnErr := localDNSLookup("www.baidu.com", 3*time.Second)
	ovIPs, ovMs, ovErr := localDNSLookup("www.google.com", 3*time.Second)
	ms := time.Since(t0).Milliseconds()

	if cnErr != nil && ovErr != nil {
		return DoctorCheckItem{
			ID: "dns_split", Name: "MosDNS 国内外分流解析", Category: "DNS", Status: "error",
			Summary:   "本机 127.0.0.1:53 解析国内与海外域名均失败",
			Detail:    fmt.Sprintf("CN=%v; Overseas=%v", cnErr, ovErr),
			FixAction: "restart_mosdns",
			LatencyMs: ms,
		}
	}
	if cnErr != nil || ovErr != nil {
		return DoctorCheckItem{
			ID: "dns_split", Name: "MosDNS 国内外分流解析", Category: "DNS", Status: "warn",
			Summary:   fmt.Sprintf("部分域名解析失败 (CN=%d个/%dms, 海外=%d个/%dms)", len(cnIPs), cnMs, len(ovIPs), ovMs),
			Detail:    fmt.Sprintf("cnErr=%v ovErr=%v", cnErr, ovErr),
			LatencyMs: ms,
		}
	}
	// Check if CN domain accidentally got Fake-IP
	for _, ip := range cnIPs {
		if isFakeIPAddr(ip) {
			return DoctorCheckItem{
				ID: "dns_split", Name: "MosDNS 国内外分流解析", Category: "DNS", Status: "warn",
				Summary:   fmt.Sprintf("国内域名 www.baidu.com 返回了 Fake-IP (%s)，疑似分流异常", ip),
				LatencyMs: ms,
			}
		}
	}
	ovType := "Real-IP"
	for _, ip := range ovIPs {
		if isFakeIPAddr(ip) {
			ovType = "Fake-IP"
			break
		}
	}
	fmtCompact := func(ips []string) string {
		if len(ips) == 0 {
			return "-"
		}
		first := ips[0]
		for _, ip := range ips {
			if p := net.ParseIP(ip); p != nil && p.To4() != nil {
				first = ip
				break
			}
		}
		if len(ips) > 1 {
			return fmt.Sprintf("%s (+%d)", first, len(ips)-1)
		}
		return first
	}
	return DoctorCheckItem{
		ID: "dns_split", Name: "MosDNS 国内外分流解析", Category: "DNS", Status: "ok",
		Summary:   fmt.Sprintf("国内直连解析正常 (%dms) · 海外 %s 解析正常 (%dms)", cnMs, ovType, ovMs),
		Detail:    fmt.Sprintf("国内 %s · 海外 %s", fmtCompact(cnIPs), fmtCompact(ovIPs)),
		LatencyMs: ms,
	}
}

type DNSLeakResolver struct {
	Source string `json:"source"`
	IP     string `json:"ip,omitempty"`
	ECS    string `json:"ecs,omitempty"`
	IsCN   bool   `json:"is_cn"`
	ISP    string `json:"isp,omitempty"`
	Error  string `json:"error,omitempty"`
}

type DNSLeakReport struct {
	OK         bool              `json:"ok"`
	Leaked     bool              `json:"leaked"`
	Status     string            `json:"status"` // "clean" | "leak" | "warn"
	Verdict    string            `json:"verdict"`
	Summary    string            `json:"summary"`
	Resolvers  []DNSLeakResolver `json:"resolvers"`
	Protection map[string]any    `json:"protection"`
	DurationMs int64             `json:"duration_ms"`
}

var (
	cnGeoIPCacheMu    sync.Mutex
	cnGeoIPCacheMtime time.Time
	cnGeoIPNets       []*net.IPNet
)

func loadCNGeoIPNetsCached() []*net.IPNet {
	p := filepath.Join(mosdnsRulesDir, "geoip_cn.txt")
	fi, err := os.Stat(p)
	if err != nil {
		return nil
	}
	cnGeoIPCacheMu.Lock()
	defer cnGeoIPCacheMu.Unlock()
	if len(cnGeoIPNets) > 0 && fi.ModTime().Equal(cnGeoIPCacheMtime) {
		return cnGeoIPNets
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return cnGeoIPNets
	}
	var nets []*net.IPNet
	for _, line := range strings.Split(string(b), "\n") {
		s := strings.TrimSpace(line)
		if s == "" || strings.HasPrefix(s, "#") {
			continue
		}
		if _, ipn, err := net.ParseCIDR(s); err == nil && ipn != nil {
			nets = append(nets, ipn)
		}
	}
	cnGeoIPNets = nets
	cnGeoIPCacheMtime = fi.ModTime()
	return cnGeoIPNets
}

func isCNIPInNets(ipStr string, nets []*net.IPNet) bool {
	clean := strings.TrimSpace(ipStr)
	if idx := strings.Index(clean, "/"); idx > 0 {
		clean = clean[:idx]
	}
	ip := net.ParseIP(clean)
	if ip == nil {
		return false
	}
	for _, n := range nets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

func isCNIPOffline(ipStr string) bool {
	return isCNIPInNets(ipStr, loadCNGeoIPNetsCached())
}

func localDNSLookupTXT(host string, timeout time.Duration) ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	r := &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			d := net.Dialer{Timeout: timeout}
			return d.DialContext(ctx, "udp", "127.0.0.1:53")
		},
	}
	return r.LookupTXT(ctx, host)
}

func parseDNSLeakTXT(source string, txts []string) (ip, ecs string) {
	for _, raw := range txts {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if source == "Akamai" {
			// Format from whoami.ds.akahelp.net: "ns" "172.64.212.61" / "ecs" "45.129.8.0/24/24"
			fields := strings.Fields(strings.ReplaceAll(s, "\"", " "))
			if len(fields) >= 2 {
				k := strings.ToLower(fields[0])
				v := fields[1]
				if k == "ns" && net.ParseIP(v) != nil {
					ip = v
				} else if k == "ecs" {
					// Trim trailing /scope if formatted as a.b.c.d/24/24
					parts := strings.Split(v, "/")
					if len(parts) >= 2 && net.ParseIP(parts[0]) != nil {
						ecs = parts[0] + "/" + parts[1]
					} else if net.ParseIP(v) != nil {
						ecs = v
					}
				} else if k == "ip" && ip == "" && net.ParseIP(v) != nil {
					ip = v
				}
			}
			continue
		}
		// Google o-o.myaddr.l.google.com returns bare IP string or "edns0-client-subnet a.b.c.d/24"
		if strings.HasPrefix(strings.ToLower(s), "edns0-client-subnet ") {
			ecs = strings.TrimSpace(strings.TrimPrefix(s, "edns0-client-subnet "))
		} else if parsed := net.ParseIP(strings.Trim(s, "\"")); parsed != nil && ip == "" {
			ip = parsed.String()
		}
	}
	return ip, ecs
}

func runDNSLeakTest() DNSLeakReport {
	t0 := time.Now()
	type probeDef struct {
		source string
		host   string
	}
	probes := []probeDef{
		{source: "Google", host: "o-o.myaddr.l.google.com"},
		{source: "Akamai", host: "whoami.ds.akahelp.net"},
	}
	resolvers := make([]DNSLeakResolver, len(probes))
	var wg sync.WaitGroup
	for i, pr := range probes {
		i, pr := i, pr
		wg.Add(1)
		go func() {
			defer wg.Done()
			txts, err := localDNSLookupTXT(pr.host, 4*time.Second)
			if err != nil {
				resolvers[i] = DNSLeakResolver{Source: pr.source, Error: err.Error()}
				return
			}
			ip, ecs := parseDNSLeakTXT(pr.source, txts)
			isCN := false
			if ip != "" && isCNIPOffline(ip) {
				isCN = true
			}
			if ecs != "" && isCNIPOffline(ecs) {
				isCN = true
			}
			isp := ""
			if ip != "" {
				isp = lookupIPISPCached(ip)
			}
			resolvers[i] = DNSLeakResolver{
				Source: pr.source,
				IP:     ip,
				ECS:    ecs,
				IsCN:   isCN,
				ISP:    isp,
			}
		}()
	}
	wg.Wait()

	cfg := loadMosDNSConfig()
	encForeign := false
	for _, u := range cfg.ForeignUpstreams {
		if u.Enabled && (strings.HasPrefix(u.Addr, "https://") || strings.HasPrefix(u.Addr, "tls://") || u.UseProxy) {
			encForeign = true
			break
		}
	}
	prot := map[string]any{
		"mode":              cfg.Mode,
		"encrypted_foreign": encForeign,
		"block_svcb":        cfg.BlockSpecialQTypes,
		"ipv6_policy":       cfg.IPv6Policy,
	}

	okProbes := 0
	leaked := false
	var exitIPs []string
	var leakIPs []string
	var ecsList []string
	for _, r := range resolvers {
		if r.IP != "" {
			okProbes++
			exitIPs = append(exitIPs, r.IP)
		}
		if r.ECS != "" {
			ecsList = append(ecsList, r.ECS)
		}
		if r.IsCN {
			leaked = true
			if r.IP != "" {
				leakIPs = append(leakIPs, r.IP)
			} else if r.ECS != "" {
				leakIPs = append(leakIPs, r.ECS)
			}
		}
	}

	status := "clean"
	verdict := "零 DNS 泄漏"
	summary := ""
	if leaked {
		status = "leak"
		verdict = "检测到 DNS 泄漏"
		summary = fmt.Sprintf("海外查询经由国内出口 (%s)，请检查海外上游是否启用加密 DoH/代理或主路由 53 劫持", strings.Join(leakIPs, ", "))
	} else if okProbes == 0 {
		status = "warn"
		verdict = "探测超时"
		summary = "无法通过 127.0.0.1:53 完成 Google/Akamai 权威出口回显，请检查海外 DNS 上游连通性"
	} else {
		summary = fmt.Sprintf("海外递归出口 %s（非国内 IP）", exitIPs[0])
		if len(ecsList) > 0 {
			summary += " · ECS " + ecsList[0]
		}
	}

	return DNSLeakReport{
		OK:         true,
		Leaked:     leaked,
		Status:     status,
		Verdict:    verdict,
		Summary:    summary,
		Resolvers:  resolvers,
		Protection: prot,
		DurationMs: time.Since(t0).Milliseconds(),
	}
}

func doctorCheckDNSLeak() DoctorCheckItem {
	rep := runDNSLeakTest()
	st := "ok"
	if rep.Status == "leak" {
		st = "error"
	} else if rep.Status == "warn" {
		st = "warn"
	}
	var detailParts []string
	for _, r := range rep.Resolvers {
		if r.IP != "" {
			tag := r.Source + " " + r.IP
			if r.ECS != "" {
				tag += " (ECS " + r.ECS + ")"
			}
			detailParts = append(detailParts, tag)
		}
	}
	return DoctorCheckItem{
		ID:        "dns_leak",
		Name:      "DNS 泄漏检测",
		Category:  "DNS",
		Status:    st,
		Summary:   rep.Verdict + " · " + rep.Summary,
		Detail:    strings.Join(detailParts, " · "),
		LatencyMs: rep.DurationMs,
	}
}

func handleDNSLeakTest(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, runDNSLeakTest())
}

func doctorCheckFakeIPAndIPv6() DoctorCheckItem {
	t0 := time.Now()
	cfg := loadMosDNSConfig()
	mode := cfg.Mode
	if mode == "" {
		mode = "fakeip"
	}
	ip6Pol := cfg.IPv6Policy
	if ip6Pol == "" {
		if cfg.DropForeignAAAA {
			ip6Pol = "drop_foreign"
		} else {
			ip6Pol = "allow_all"
		}
	}
	var notes []string
	status := "ok"
	if mode == "fakeip" {
		notes = append(notes, "Fake-IP (198.18.0.0/15) 牵引模式")
	} else {
		notes = append(notes, "Real-IP 智能分流模式")
	}
	switch ip6Pol {
	case "drop_foreign":
		notes = append(notes, "IPv6 策略：仅丢弃海外 AAAA 防泄漏")
	case "drop_all":
		notes = append(notes, "IPv6 策略：全局丢弃 AAAA")
	default:
		notes = append(notes, "IPv6 策略：放行全量 AAAA")
	}
	if isProxyQUICBlockConfigured() && !hasFakeIPQUICRejectRule() && mode == "fakeip" {
		status = "warn"
		notes = append(notes, "Fake-IP QUIC 秒退规则未挂载")
	}
	fixAct := ""
	if status == "warn" {
		fixAct = "heal_netopt"
	}
	return DoctorCheckItem{
		ID: "fakeip_ipv6", Name: "运行模式与 IPv6/QUIC 一致性", Category: "分流策略", Status: status,
		Summary:   strings.Join(notes, " · "),
		FixAction: fixAct,
		LatencyMs: time.Since(t0).Milliseconds(),
	}
}

func doctorCheckNetOpt() DoctorCheckItem {
	t0 := time.Now()
	st := inspectNetOpt("")
	iface := detectPrimaryIface()
	gro, _, _ := readNicOffloads(iface)
	if gro == "on" {
		return DoctorCheckItem{
			ID: "netopt_quic", Name: "内核与网卡低延迟调优", Category: "性能调优", Status: "warn",
			Summary:   fmt.Sprintf("物理网卡 %s GRO 处于开启状态，建议关闭以降低转发抖动", iface),
			FixAction: "heal_netopt",
			LatencyMs: time.Since(t0).Milliseconds(),
		}
	}
	return DoctorCheckItem{
		ID: "netopt_quic", Name: "内核与网卡低延迟调优", Category: "性能调优", Status: "ok",
		Summary:   fmt.Sprintf("网卡 %s GRO=off · 内核网络参数就绪 (健康分 %d)", iface, st.Score),
		LatencyMs: time.Since(t0).Milliseconds(),
	}
}

func doctorCheckProxyNodes() DoctorCheckItem {
	t0 := time.Now()
	b, code, err := mihomoReq("GET", "/proxies", nil)
	ms := time.Since(t0).Milliseconds()
	if err != nil || code != 200 {
		return DoctorCheckItem{
			ID: "proxy_nodes", Name: "出口策略组与默认节点", Category: "出口节点", Status: "error",
			Summary:   "无法读取代理内核策略组状态",
			FixAction: "restart_proxy",
			LatencyMs: ms,
		}
	}
	var resp struct {
		Proxies map[string]struct {
			Type string   `json:"type"`
			Now  string   `json:"now"`
			All  []string `json:"all"`
		} `json:"proxies"`
	}
	if json.Unmarshal(b, &resp) != nil {
		return DoctorCheckItem{
			ID: "proxy_nodes", Name: "出口策略组与默认节点", Category: "出口节点", Status: "warn",
			Summary:   "解析代理策略组响应失败",
			LatencyMs: ms,
		}
	}
	defGrp, ok := resp.Proxies["🚀 默认代理"]
	if !ok {
		return DoctorCheckItem{
			ID: "proxy_nodes", Name: "出口策略组与默认节点", Category: "出口节点", Status: "ok",
			Summary:   fmt.Sprintf("已加载 %d 个代理与策略组对象", len(resp.Proxies)),
			LatencyMs: ms,
		}
	}
	chain := resolveProxyChainFromMap(resp.Proxies, "🚀 默认代理")
	leaf := defGrp.Now
	if len(chain) > 0 {
		leaf = chain[len(chain)-1]
	}
	if leaf == "" || leaf == "DIRECT" || leaf == "REJECT" {
		return DoctorCheckItem{
			ID: "proxy_nodes", Name: "出口策略组与默认节点", Category: "出口节点", Status: "warn",
			Summary:   fmt.Sprintf("默认代理组当前指向 %s，请确认订阅节点已加载", leaf),
			Detail:    strings.Join(chain, " → "),
			LatencyMs: ms,
		}
	}
	return DoctorCheckItem{
		ID: "proxy_nodes", Name: "出口策略组与默认节点", Category: "出口节点", Status: "ok",
		Summary:   fmt.Sprintf("默认出口链正常：%s", strings.Join(chain, " → ")),
		LatencyMs: ms,
	}
}

func doctorCheckRouterAdapter() DoctorCheckItem {
	t0 := time.Now()
	cfg := loadRouterAdapterConfig()
	if strings.TrimSpace(cfg.BaseURL) == "" {
		return DoctorCheckItem{
			ID: "router_adapter", Name: "主路由自动对接状态", Category: "主路由", Status: "ok",
			Summary:   "未配置主路由 API 对接（可选功能）",
			LatencyMs: time.Since(t0).Milliseconds(),
		}
	}
	if err := validateRouterBaseURL(cfg.BaseURL); err != nil {
		return DoctorCheckItem{
			ID: "router_adapter", Name: "主路由自动对接状态", Category: "主路由", Status: "error",
			Summary:   "主路由地址未通过安全校验：" + err.Error(),
			LatencyMs: time.Since(t0).Milliseconds(),
		}
	}
	summary := fmt.Sprintf("已对接 %s (%s)", strings.ToUpper(cfg.Type), cfg.BaseURL)
	if cfg.LastStatus != "" {
		summary += " · " + cfg.LastStatus
	}
	return DoctorCheckItem{
		ID: "router_adapter", Name: "主路由自动对接状态", Category: "主路由", Status: "ok",
		Summary:   summary,
		LatencyMs: time.Since(t0).Milliseconds(),
	}
}

func doctorCheckExternalCerts() DoctorCheckItem {
	t0 := time.Now()
	st := loadExternalAccessState()
	if !st.ProxyListener.Enabled && len(st.Certificates) == 0 && len(st.DDNS) == 0 {
		return DoctorCheckItem{
			ID: "external_certs", Name: "外网入口与 TLS 证书", Category: "外网入口", Status: "ok",
			Summary:   "未启用外网反代与证书托管（按需启用）",
			LatencyMs: time.Since(t0).Milliseconds(),
		}
	}
	minDays := 9999
	minDomain := ""
	for _, c := range st.Certificates {
		if c.CertFile == "" {
			continue
		}
		if raw, err := os.ReadFile(c.CertFile); err == nil {
			if blk, _ := pem.Decode(raw); blk != nil {
				if x509Cert, err := x509.ParseCertificate(blk.Bytes); err == nil {
					days := int(time.Until(x509Cert.NotAfter).Hours() / 24)
					if days < minDays {
						minDays = days
						if len(c.Domains) > 0 {
							minDomain = c.Domains[0]
						} else {
							minDomain = c.Name
						}
					}
				}
			}
		}
	}
	if minDays < 0 {
		return DoctorCheckItem{
			ID: "external_certs", Name: "外网入口与 TLS 证书", Category: "外网入口", Status: "error",
			Summary:   fmt.Sprintf("证书 %s 已过期 (%d 天)，请立即续签", minDomain, -minDays),
			LatencyMs: time.Since(t0).Milliseconds(),
		}
	}
	if minDays <= 15 {
		return DoctorCheckItem{
			ID: "external_certs", Name: "外网入口与 TLS 证书", Category: "外网入口", Status: "warn",
			Summary:   fmt.Sprintf("证书 %s 剩余有效期仅 %d 天，建议检查自动续签", minDomain, minDays),
			LatencyMs: time.Since(t0).Milliseconds(),
		}
	}
	msg := fmt.Sprintf("反代规则 %d 条 · DDNS %d 条", len(st.ReverseRules), len(st.DDNS))
	if minDomain != "" {
		msg += fmt.Sprintf(" · 最近到期证书 %s (%d 天)", minDomain, minDays)
	}
	return DoctorCheckItem{
		ID: "external_certs", Name: "外网入口与 TLS 证书", Category: "外网入口", Status: "ok",
		Summary:   msg,
		LatencyMs: time.Since(t0).Milliseconds(),
	}
}

func doctorCheckSysResources() DoctorCheckItem {
	t0 := time.Now()
	var st syscall.Statfs_t
	diskFreePct := 100.0
	diskFreeMB := uint64(0)
	if syscall.Statfs("/", &st) == nil && st.Blocks > 0 {
		availBytes := st.Bavail * uint64(st.Bsize)
		totalBytes := st.Blocks * uint64(st.Bsize)
		diskFreeMB = availBytes / (1024 * 1024)
		diskFreePct = float64(availBytes) * 100.0 / float64(totalBytes)
	}
	memUsedPct := 0.0
	if memTotalMB, memUsedMB := readMemInfo(); memTotalMB > 0 {
		memUsedPct = float64(memUsedMB) * 100.0 / float64(memTotalMB)
	}
	status := "ok"
	if diskFreePct < 5 {
		status = "error"
	} else if diskFreePct < 12 || memUsedPct > 92 {
		status = "warn"
	}
	return DoctorCheckItem{
		ID: "sys_resources", Name: "系统磁盘与内存水位", Category: "系统资源", Status: status,
		Summary:   fmt.Sprintf("根分区可用 %.1f%% (%d MB) · 内存占用 %.1f%%", diskFreePct, diskFreeMB, memUsedPct),
		LatencyMs: time.Since(t0).Milliseconds(),
	}
}

func doctorCheckSecurityAndBackup() DoctorCheckItem {
	t0 := time.Now()
	authMu.Lock()
	authCfg := loadAuthConfigLocked()
	authMu.Unlock()
	snapshotAutoMu.Lock()
	autoCfg := loadSnapshotAutoConfig()
	snapshotAutoMu.Unlock()

	snapCount := 0
	if entries, err := os.ReadDir(ldmSnapshotDir); err == nil {
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".tar.gz") {
				snapCount++
			}
		}
	}
	var warns []string
	if !authCfg.Enabled {
		warns = append(warns, "面板未启用登录密码")
	}
	for _, p := range []string{getAuthConfigPath(), *mihomoCfgPath, cfTunnelStateFile, cfTunnelEnvFile} {
		if fi, err := os.Stat(p); err == nil && fi.Mode().Perm()&0o077 != 0 {
			warns = append(warns, fmt.Sprintf("%s 权限偏宽(%o)", p, fi.Mode().Perm()))
		}
	}
	if !autoCfg.Enabled {
		warns = append(warns, "定时自动备份未开启")
	}
	status := "ok"
	summary := fmt.Sprintf("面板已加锁 · 敏感配置 0600 · 定时备份已开启(保留 %d 份 / 现存 %d 份)", autoCfg.KeepCount, snapCount)
	if len(warns) > 0 {
		status = "warn"
		summary = strings.Join(warns, " · ")
	}
	return DoctorCheckItem{
		ID: "security_backup", Name: "安全基线与定时备份", Category: "安全与灾备", Status: status,
		Summary:   summary,
		LatencyMs: time.Since(t0).Milliseconds(),
	}
}

func runNetworkDoctor() DoctorReport {
	t0 := time.Now()
	checks := []func() DoctorCheckItem{
		doctorCheckCoreServices,
		doctorCheckEgressRoute,
		doctorCheckDNSSplit,
		doctorCheckDNSLeak,
		doctorCheckFakeIPAndIPv6,
		doctorCheckNetOpt,
		doctorCheckProxyNodes,
		doctorCheckRouterAdapter,
		doctorCheckExternalCerts,
		doctorCheckSysResources,
		doctorCheckSecurityAndBackup,
	}
	items := make([]DoctorCheckItem, len(checks))
	var wg sync.WaitGroup
	for i, fn := range checks {
		i, fn := i, fn
		wg.Add(1)
		go func() {
			defer wg.Done()
			items[i] = fn()
		}()
	}
	wg.Wait()

	score, grade, okC, warnC, errC, fixC := computeDoctorScore(items)
	return DoctorReport{
		OK:         true,
		CheckedAt:  time.Now().Format("2006-01-02 15:04:05"),
		Score:      score,
		Grade:      grade,
		OKCount:    okC,
		WarnCount:  warnC,
		ErrorCount: errC,
		FixableCnt: fixC,
		ActiveCore: getBackendInfo().Active,
		PhysIface:  detectPhysicalIface(),
		Items:      items,
		DurationMs: time.Since(t0).Milliseconds(),
	}
}

func handleNetworkDoctorRun(w http.ResponseWriter, r *http.Request) {
	rep := runNetworkDoctor()
	writeJSON(w, 200, rep)
}

func handleNetworkDoctorFix(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	var req struct {
		Action string `json:"action"` // heal_netopt | restart_mosdns | restart_proxy | all_safe
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	act := strings.TrimSpace(req.Action)
	if act == "" {
		act = "all_safe"
	}

	snap, snapErr := createConfigSnapshot("pre-doctor")
	snapName := ""
	if snapErr == nil {
		snapName = snap.Name
	}

	var applied []string
	var fixErrs []string

	doHealNetOpt := func() {
		fixes := runNetOptAutoHealOnce()
		if len(fixes) > 0 {
			applied = append(applied, "网络自愈: "+strings.Join(fixes, ", "))
		} else {
			applied = append(applied, "网络参数已处于最佳状态")
		}
	}
	doRestartMosDNS := func() {
		_ = exec.Command("systemctl", "reset-failed", "mosdns.service").Run()
		if out, err := exec.Command("systemctl", "restart", "mosdns.service").CombinedOutput(); err != nil || !waitMosDNSActive(4*time.Second) {
			fixErrs = append(fixErrs, fmt.Sprintf("重启 MosDNS 失败: %v %s", err, strings.TrimSpace(string(out))))
		} else {
			applied = append(applied, "已重启 MosDNS 并探活通过")
		}
	}
	doRestartProxy := func() {
		svc := "mihomo.service"
		if getBackendInfo().Active == "sing-box" {
			svc = "sing-box.service"
		}
		_ = exec.Command("systemctl", "reset-failed", svc).Run()
		if out, err := exec.Command("systemctl", "restart", svc).CombinedOutput(); err != nil {
			fixErrs = append(fixErrs, fmt.Sprintf("重启 %s 失败: %v %s", svc, err, strings.TrimSpace(string(out))))
		} else {
			applied = append(applied, "已重启 "+svc)
		}
	}

	switch act {
	case "heal_netopt":
		doHealNetOpt()
	case "restart_mosdns":
		doRestartMosDNS()
	case "restart_proxy":
		doRestartProxy()
	case "all_safe":
		doHealNetOpt()
		mosOut, _ := exec.Command("systemctl", "is-active", "mosdns.service").Output()
		if strings.TrimSpace(string(mosOut)) != "active" {
			doRestartMosDNS()
		}
		if _, code, err := mihomoReq("GET", "/version", nil); err != nil || code != 200 {
			doRestartProxy()
		}
	default:
		writeJSON(w, 400, map[string]any{"ok": false, "error": "不支持的修复动作: " + act})
		return
	}

	rep := runNetworkDoctor()
	writeJSON(w, 200, map[string]any{
		"ok":       len(fixErrs) == 0,
		"snapshot": snapName,
		"applied":  applied,
		"errors":   fixErrs,
		"report":   rep,
	})
}

func sanitizeTraceTarget(raw string) (host string, err error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "https://")
	s = strings.TrimPrefix(s, "http://")
	if idx := strings.IndexAny(s, "/?#"); idx >= 0 {
		s = s[:idx]
	}
	if h, _, serr := net.SplitHostPort(s); serr == nil {
		s = h
	}
	s = strings.Trim(strings.TrimSuffix(strings.ToLower(strings.TrimSpace(s)), "."), "[]")
	if s == "" || len(s) > 253 {
		return "", fmt.Errorf("请输入有效的域名或 IP 地址")
	}
	if ip := net.ParseIP(s); ip != nil {
		if !isAllowedHostsProbeIP(ip) {
			return "", fmt.Errorf("仅允许追踪公网目标，已拒绝私网、回环或保留地址 %s", ip.String())
		}
		return ip.String(), nil
	}
	if !isSafeHostsDomain(s) {
		return "", fmt.Errorf("目标包含非法字符")
	}
	return s, nil
}

// traceTargetURL brackets IPv6 literals so net/http can parse the URL.
func traceTargetURL(host string) string {
	if ip := net.ParseIP(host); ip != nil && ip.To4() == nil {
		return "https://[" + host + "]/"
	}
	return "https://" + host + "/"
}

func resolveProxyChainFromMap(proxies map[string]struct {
	Type string   `json:"type"`
	Now  string   `json:"now"`
	All  []string `json:"all"`
}, start string) []string {
	var chain []string
	seen := map[string]bool{}
	cur := start
	for cur != "" && !seen[cur] && len(chain) < 10 {
		seen[cur] = true
		chain = append(chain, cur)
		p, ok := proxies[cur]
		if !ok || p.Now == "" {
			break
		}
		cur = p.Now
	}
	return chain
}

func runTrafficTrace(rawTarget, rawClientIP string) (TrafficTraceResult, error) {
	t0 := time.Now()
	host, err := sanitizeTraceTarget(rawTarget)
	if err != nil {
		return TrafficTraceResult{}, err
	}
	clientIP := strings.TrimSpace(rawClientIP)
	if clientIP != "" && net.ParseIP(clientIP) == nil {
		return TrafficTraceResult{}, fmt.Errorf("客户端 IP 格式无效")
	}

	res := TrafficTraceResult{
		OK:       true,
		Target:   host,
		ClientIP: clientIP,
		TracedAt: time.Now().Format("2006-01-02 15:04:05"),
	}

	// Step 1: Client Device Group / Policy check
	step1 := TraceStep{Step: 1, Key: "client_policy", Title: "设备分组与专属策略"}
	if clientIP == "" {
		step1.Status = "skip"
		step1.Summary = "未指定内网设备 IP，按全屋默认分流规则追踪"
	} else {
		st := loadDeviceGroupsState()
		pols := loadClientPolicies()
		now := time.Now()
		matchedGrp := ""
		matchedTgt := ""
		grpByID := map[string]DeviceGroupDef{}
		for _, g := range st.Groups {
			grpByID[g.ID] = g
		}
		for _, m := range st.Members {
			if strings.TrimSpace(m.LastIP) == clientIP {
				if g, ok := grpByID[m.GroupID]; ok {
					matchedGrp = g.Name
					matchedTgt, _ = effectiveGroupTarget(g, now)
				}
				break
			}
		}
		if matchedGrp != "" {
			if strings.EqualFold(matchedTgt, "REJECT") {
				step1.Status = "warn"
				step1.Summary = fmt.Sprintf("设备 %s 命中分组「%s」当前策略：REJECT（定时/手工断网）", clientIP, matchedGrp)
				step1.Tags = []string{matchedGrp, "REJECT"}
			} else {
				step1.Status = "ok"
				step1.Summary = fmt.Sprintf("设备 %s 属于分组「%s」，当前生效策略：%s", clientIP, matchedGrp, matchedTgt)
				step1.Tags = []string{matchedGrp, matchedTgt}
			}
		} else if pTgt, ok := pols[clientIP]; ok && pTgt != "" {
			step1.Status = "ok"
			step1.Summary = fmt.Sprintf("设备 %s 命中单设备专属策略：%s", clientIP, pTgt)
			step1.Tags = []string{pTgt}
		} else {
			step1.Status = "ok"
			step1.Summary = fmt.Sprintf("设备 %s 无特殊分组/封禁规则，走全屋默认分流", clientIP)
		}
	}
	res.Steps = append(res.Steps, step1)

	// Step 2: MosDNS local resolution
	step2 := TraceStep{Step: 2, Key: "dns_resolve", Title: "MosDNS 本机解析 (127.0.0.1:53)"}
	isIPTarget := net.ParseIP(host) != nil
	hasFake := false
	hasZero := false
	if isIPTarget {
		step2.Status = "skip"
		step2.Summary = fmt.Sprintf("目标 %s 为纯 IP，跳过 DNS 解析直接进入路由决策", host)
		res.ResolvedIP = []string{host}
	} else {
		ips, dnsMs, dErr := localDNSLookup(host, 3*time.Second)
		step2.LatencyMs = dnsMs
		if dErr != nil || len(ips) == 0 {
			step2.Status = "error"
			step2.Summary = "MosDNS 解析失败或无返回记录"
			if dErr != nil {
				step2.Detail = dErr.Error()
			}
		} else {
			res.ResolvedIP = ips
			for _, ip := range ips {
				if isFakeIPAddr(ip) {
					hasFake = true
				}
				if ip == "0.0.0.0" || ip == "::" {
					hasZero = true
				}
			}
			switch {
			case hasZero:
				step2.Status = "warn"
				step2.Summary = fmt.Sprintf("命中 DNS 拦截规则（返回 %s）", strings.Join(ips, ", "))
				step2.Tags = []string{"DNS拦截"}
			case hasFake:
				step2.Status = "ok"
				step2.Summary = fmt.Sprintf("返回 Fake-IP (%s)，由代理 TUN 透明接管分流", strings.Join(ips, ", "))
				step2.Tags = []string{"Fake-IP"}
			default:
				step2.Status = "ok"
				step2.Summary = fmt.Sprintf("返回真实 IP (%s)", strings.Join(ips, ", "))
				step2.Tags = []string{"Real-IP"}
			}
		}
	}
	res.Steps = append(res.Steps, step2)

	// Refuse real-IP answers that point at the gateway's own loopback or at
	// RFC1918/link-local services. Fake-IP answers are resolved by the proxy
	// core and are handled there; real answers must stay on public addresses.
	if !isIPTarget && !hasFake && !hasZero {
		for _, resolved := range res.ResolvedIP {
			ip := net.ParseIP(resolved)
			if ip == nil || !isAllowedHostsProbeIP(ip) {
				return TrafficTraceResult{}, fmt.Errorf("目标 %s 解析到非公网地址 %s，已拒绝追踪", host, resolved)
			}
		}
	}

	// In Fake-IP mode, a non-Fake-IP real address returned by MosDNS means domestic/direct bypass
	mosMode := loadMosDNSConfig().Mode
	mosdnsDirectBypass := !isIPTarget && (mosMode == "" || mosMode == "fakeip") && len(res.ResolvedIP) > 0 && !hasFake && !hasZero

	// Step 3: Live Proxy Rule Match
	step3 := TraceStep{Step: 3, Key: "proxy_rule", Title: "代理内核规则命中"}
	if hasZero {
		step3.Status = "skip"
		step3.Summary = "已在 MosDNS 层拦截 (0.0.0.0)，流量不会进入代理内核"
		step3.Tags = []string{"DNS拦截"}
	} else if mosdnsDirectBypass {
		res.Rule = "MOSDNS-DIRECT"
		res.Chain = []string{"DIRECT"}
		step3.Status = "ok"
		step3.Summary = "MosDNS 已在 DNS 层判为直连（返回真实 IP，未分配 Fake-IP），流量不进入代理内核"
		step3.Tags = []string{"MosDNS直连"}
	} else {
		tRule := time.Now()
		rule, rulePayload, chains, matched := probeLiveProxyRuleMatch(host)
		step3.LatencyMs = time.Since(tRule).Milliseconds()
		if matched {
			fullRule := rule
			if rulePayload != "" {
				fullRule = rule + "," + rulePayload
			}
			res.Rule = fullRule
			// Reverse chains so it flows from group -> leaf node
			rev := make([]string, len(chains))
			for i := range chains {
				rev[i] = chains[len(chains)-1-i]
			}
			res.Chain = rev
			step3.Status = "ok"
			step3.Summary = fmt.Sprintf("实测命中规则：%s", fullRule)
			step3.Tags = []string{rule}
			if len(rev) > 0 && strings.EqualFold(rev[len(rev)-1], "REJECT") {
				step3.Status = "warn"
				step3.Summary = fmt.Sprintf("命中拦截规则：%s → REJECT", fullRule)
			}
		} else {
			step3.Status = "warn"
			step3.Summary = "未能从代理内核连接表捕获实时规则（可能被拦截或连接超时）"
		}
	}
	res.Steps = append(res.Steps, step3)

	// Step 4: Strategy Group & Final Egress Node Chain
	step4 := TraceStep{Step: 4, Key: "proxy_chain", Title: "策略组与最终落地出口"}
	if hasZero {
		step4.Status = "warn"
		step4.Summary = "出口决策：DNS 拦截（已阻断）"
		step4.Tags = []string{"DNS拦截"}
	} else if len(res.Chain) > 0 {
		leaf := res.Chain[len(res.Chain)-1]
		step4.Tags = res.Chain
		switch strings.ToUpper(leaf) {
		case "DIRECT":
			step4.Status = "ok"
			step4.Summary = "出口决策：DIRECT（本地宽带直连出站）"
		case "REJECT", "REJECT-DROP":
			step4.Status = "warn"
			step4.Summary = "出口决策：REJECT（已被规则拦截）"
		default:
			step4.Status = "ok"
			step4.Summary = "出口链路：" + strings.Join(res.Chain, " → ")
		}
	} else {
		step4.Status = "warn"
		step4.Summary = "无可用出口链路信息"
	}
	res.Steps = append(res.Steps, step4)

	// Step 5: Real TCP/TLS connectivity verification via actual chosen egress (direct or proxy)
	step5 := TraceStep{Step: 5, Key: "connectivity", Title: "端到端 HTTPS(443) 连通性实测"}
	isRejected := hasZero || (len(res.Chain) > 0 && strings.HasPrefix(strings.ToUpper(res.Chain[len(res.Chain)-1]), "REJECT"))
	if isRejected {
		step5.Status = "warn"
		step5.Summary = "策略已明确拦截，跳过建连探测"
	} else {
		tConn := time.Now()
		useProxy := !mosdnsDirectBypass && !(len(res.Chain) > 0 && strings.EqualFold(res.Chain[len(res.Chain)-1], "DIRECT"))
		cli := newStackHTTPClient("tcp", useProxy, 5*time.Second)
		var resp *http.Response
		var cErr error
		req, reqErr := http.NewRequest(http.MethodHead, traceTargetURL(host), nil)
		if reqErr != nil {
			cErr = fmt.Errorf("构造探测请求失败: %w", reqErr)
		} else {
			req.Header.Set("User-Agent", "mam-trace/1.4")
			resp, cErr = cli.Do(req)
		}
		connMs := time.Since(tConn).Milliseconds()
		step5.LatencyMs = connMs
		viaLabel := "代理链路"
		if !useProxy {
			viaLabel = "本地宽带直连"
		}
		if cErr != nil {
			step5.Status = "error"
			step5.Summary = fmt.Sprintf("经%s HTTPS 连通性探测失败 (%dms)", viaLabel, connMs)
			step5.Detail = cErr.Error()
		} else {
			_ = resp.Body.Close()
			step5.Status = "ok"
			step5.Summary = fmt.Sprintf("经%s HTTPS 建连成功 (HTTP %d · %dms)", viaLabel, resp.StatusCode, connMs)
			step5.Tags = []string{viaLabel}
		}
	}
	res.Steps = append(res.Steps, step5)

	// Final Verdict
	switch {
	case step2.Status == "error":
		res.Verdict = "error"
		res.VerdictMsg = "DNS 解析失败：请检查 MosDNS 上游与域名拼写"
	case isRejected || (len(step2.Tags) > 0 && step2.Tags[0] == "DNS拦截"):
		res.Verdict = "blocked"
		res.VerdictMsg = "流量被网关拦截规则 (REJECT / DNS拦截) 阻止"
	case step5.Status == "error":
		res.Verdict = "error"
		res.VerdictMsg = "规则已匹配但出口节点或目标网站不可达，建议在「分流雷达」验货或切换节点"
	default:
		res.Verdict = "ok"
		res.VerdictMsg = "全链路正常：DNS、分流规则、出口节点与端到端建连均已通过"
	}
	res.DurationMs = time.Since(t0).Milliseconds()
	return res, nil
}

func handleNetworkDoctorTrace(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	var req struct {
		Target   string `json:"target"`
		ClientIP string `json:"client_ip"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "invalid json"})
		return
	}
	res, err := runTrafficTrace(req.Target, req.ClientIP)
	if err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, 200, res)
}
