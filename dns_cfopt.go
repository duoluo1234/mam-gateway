package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// ============================================================================
// Hosts 多 IP 测速优选 & Cloudflare 官方网段自动优选器 (DNS Hosts & CF Optimizer)
//   - 对单个域名配置多个候选 IPv4/IPv6 或绑定 Cloudflare 优选第 1 名 IP，并发测速排序
//   - 自动将最优结果无损写入 /etc/mosdns/rules/hosts.txt 托管块并热重载 MosDNS
//   路由:
//     GET/PUT  /api/mam/dns/hosts-opt
//     POST     /api/mam/dns/hosts-opt/probe
//     POST     /api/mam/dns/cfopt/run
// ============================================================================

const (
	dnsHostsOptStateFile = "/etc/mam/dns-hosts-opt.json"
	mosdnsHostsOptBegin  = "# BEGIN MAM-HOSTS-OPT"
	mosdnsHostsOptEnd    = "# END MAM-HOSTS-OPT"
	mosdnsCFDirectBegin  = "# BEGIN MAM-CF-AUTO-DIRECT"
	mosdnsCFDirectEnd    = "# END MAM-CF-AUTO-DIRECT"
)

var (
	dnsHostsOptMu           sync.Mutex
	cfOptRunMu              sync.Mutex
	lastSingBoxCFOptRestart time.Time
)

var defaultCloudflareIPv4CIDRs = []string{
	"103.21.244.0/22", "103.22.200.0/22", "103.31.4.0/22", "104.16.0.0/13",
	"104.24.0.0/14", "108.162.192.0/18", "131.0.72.0/22", "141.101.64.0/18",
	"162.158.0.0/15", "172.64.0.0/13", "173.245.48.0/20", "188.114.96.0/20",
	"190.93.240.0/20", "197.234.240.0/22", "198.41.128.0/17",
}

var defaultCloudflareIPv6CIDRs = []string{
	"2400:cb00::/32", "2606:4700::/32", "2803:f800::/32",
	"2405:b500::/32", "2405:8100::/32", "2a06:98c0::/29", "2c0f:f248::/32",
}

type CFOptRankedIP struct {
	IP        string  `json:"ip"`
	Family    string  `json:"family"` // "v4" | "v6"
	LatencyMs int64   `json:"latency_ms"`
	SpeedMBps float64 `json:"speed_mbps,omitempty"`
	Colo      string  `json:"colo,omitempty"`
}

type HostOptEntry struct {
	ID          string   `json:"id"`
	Domain      string   `json:"domain"`
	Candidates  []string `json:"candidates"` // 候选 IPv4/IPv6 列表
	UseCFOpt    bool     `json:"use_cf_opt"` // 是否自动采用 Cloudflare 优选最优 IP
	BypassProxy bool     `json:"bypass_proxy,omitempty"`
	ProbePort   int      `json:"probe_port"` // 测速端口，默认 443
	Enabled     bool     `json:"enabled"`
	Comment     string   `json:"comment"`
	BestIP      string   `json:"best_ip,omitempty"`
	BestMs      int64    `json:"best_ms,omitempty"`
	RankedIPs   []string `json:"ranked_ips,omitempty"`
	LastProbeAt string   `json:"last_probe_at,omitempty"`
}

type CFDiscoveredDomain struct {
	Domain      string `json:"domain"`
	ClientIP    string `json:"client_ip,omitempty"`
	OrigIP      string `json:"orig_ip,omitempty"`
	BoundIP     string `json:"bound_ip,omitempty"`
	RouteMode   string `json:"route_mode,omitempty"`   // "direct" | "proxy"
	RouteReason string `json:"route_reason,omitempty"` // 研判依据，如 "直连可达 · CF-Ray" / "SNI受阻 · 走代理"
	FirstSeen   string `json:"first_seen,omitempty"`
	LastSeen    string `json:"last_seen,omitempty"`
}

type DNSHostsOptState struct {
	CFEnabled         bool                 `json:"cf_enabled"`
	CFAutoBind        bool                 `json:"cf_auto_bind"`    // 自动识别访问过的 CF CDN 网站并绑定优选边缘 IP
	CFBypassProxy     bool                 `json:"cf_bypass_proxy"` // CF 优选域名是否绕过代理直连（默认关闭，防误伤被墙站）
	CFFamily          string               `json:"cf_family"`       // "ipv4" | "ipv6" | "dual"
	CFIntervalHours   int                  `json:"cf_interval_hours"`
	CFScanIntervalSec int                  `json:"cf_scan_interval_sec"` // 自动扫描 CF 网站间隔（秒），默认 300，范围 10~86400
	CFCandidateCIDR   []string             `json:"cf_candidate_cidrs"`
	CFRanked          []CFOptRankedIP      `json:"cf_ranked"`
	CFLastRunAt       string               `json:"cf_last_run_at,omitempty"`
	CFScanLastAt      string               `json:"cf_scan_last_at,omitempty"`
	CFDiscovered      []CFDiscoveredDomain `json:"cf_discovered"`
	CFExcluded        []string             `json:"cf_excluded"`
	Hosts             []HostOptEntry       `json:"hosts"`
}

func defaultDNSHostsOptState() DNSHostsOptState {
	cidrs := append([]string{}, defaultCloudflareIPv4CIDRs...)
	cidrs = append(cidrs, defaultCloudflareIPv6CIDRs...)
	return DNSHostsOptState{
		CFEnabled:         false,
		CFAutoBind:        false,
		CFBypassProxy:     false,
		CFFamily:          "ipv4",
		CFIntervalHours:   24,
		CFScanIntervalSec: 300,
		CFCandidateCIDR:   cidrs,
		CFRanked:          []CFOptRankedIP{},
		CFDiscovered:      []CFDiscoveredDomain{},
		CFExcluded:        []string{},
		Hosts:             []HostOptEntry{},
	}
}

func loadDNSHostsOptState() DNSHostsOptState {
	st := defaultDNSHostsOptState()
	raw, err := os.ReadFile(dnsHostsOptStateFile)
	if err != nil {
		return st
	}
	_ = json.Unmarshal(raw, &st)
	if st.CFFamily == "" {
		st.CFFamily = "ipv4"
	}
	if st.CFIntervalHours <= 0 {
		st.CFIntervalHours = 24
	}
	if st.CFScanIntervalSec < 10 {
		st.CFScanIntervalSec = 300
	} else if st.CFScanIntervalSec > 86400 {
		st.CFScanIntervalSec = 86400
	}
	if len(st.CFCandidateCIDR) == 0 {
		st.CFCandidateCIDR = defaultDNSHostsOptState().CFCandidateCIDR
	}
	if st.CFRanked == nil {
		st.CFRanked = []CFOptRankedIP{}
	}
	if st.CFDiscovered == nil {
		st.CFDiscovered = []CFDiscoveredDomain{}
	}
	if st.CFExcluded == nil {
		st.CFExcluded = []string{}
	}
	if st.Hosts == nil {
		st.Hosts = []HostOptEntry{}
	}
	return st
}

func saveDNSHostsOptState(st DNSHostsOptState) error {
	if err := os.MkdirAll(filepath.Dir(dnsHostsOptStateFile), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(dnsHostsOptStateFile, append(b, '\n'), 0o600)
}

func sampleRandomIPFromCIDR(cidr string, rng *rand.Rand) string {
	ip, ipNet, err := net.ParseCIDR(strings.TrimSpace(cidr))
	if err != nil || ipNet == nil {
		if parsed := net.ParseIP(strings.TrimSpace(cidr)); parsed != nil {
			return parsed.String()
		}
		return ""
	}
	if v4 := ip.To4(); v4 != nil {
		ones, bits := ipNet.Mask.Size()
		hostBits := bits - ones
		if hostBits <= 1 {
			return v4.String()
		}
		if hostBits > 16 {
			hostBits = 16
		}
		base := binary.BigEndian.Uint32(v4.Mask(ipNet.Mask))
		offset := uint32(rng.Intn((1<<hostBits)-2) + 1)
		var out [4]byte
		binary.BigEndian.PutUint32(out[:], base+offset)
		return net.IP(out[:]).String()
	}
	// IPv6: sample random /64 host suffix inside prefix
	v6 := ip.To16()
	if v6 == nil {
		return ""
	}
	base := make([]byte, 16)
	copy(base, v6.Mask(ipNet.Mask))
	base[13] = byte(rng.Intn(250) + 1)
	base[15] = byte(rng.Intn(250) + 1)
	return net.IP(base).String()
}

// newPhysicalDirectDialer builds a net.Dialer bound to the physical NIC and its IPv4 LocalAddr
// so outbound probes bypass local Mihomo/sing-box utun transparent proxy rules.
func newPhysicalDirectDialer(timeout time.Duration, physIface, network string) *net.Dialer {
	if physIface == "" {
		physIface = detectPhysicalIface()
	}
	d := &net.Dialer{
		Timeout: timeout,
		Control: bindSocketToIface(physIface),
	}
	if strings.HasPrefix(network, "tcp4") || network == "tcp" {
		if physIP := net.ParseIP(detectPhysicalIPv4()); physIP != nil {
			d.LocalAddr = &net.TCPAddr{IP: physIP}
		}
	} else if strings.HasPrefix(network, "udp4") {
		if physIP := net.ParseIP(detectPhysicalIPv4()); physIP != nil {
			d.LocalAddr = &net.UDPAddr{IP: physIP}
		}
	}
	return d
}

func probeTCPOrCFEdge(ipStr string, port int, checkCFTrace bool, physIface string) (ms int64, colo string, ok bool) {
	parsed := net.ParseIP(strings.TrimSpace(ipStr))
	if !isAllowedHostsProbeIP(parsed) {
		return 0, "", false
	}
	if port <= 0 {
		port = 443
	}
	if port != 80 && port != 443 && port != 8080 && port != 8443 {
		return 0, "", false
	}
	network := "tcp4"
	if parsed.To4() == nil {
		network = "tcp6"
	}
	addr := net.JoinHostPort(parsed.String(), fmt.Sprintf("%d", port))
	dialer := newPhysicalDirectDialer(1800*time.Millisecond, physIface, network)

	if !checkCFTrace {
		t0 := time.Now()
		c, err := dialer.Dial(network, addr)
		if err != nil {
			return 0, "", false
		}
		_ = c.Close()
		lat := time.Since(t0).Milliseconds()
		if lat <= 0 {
			lat = 1
		}
		return lat, "", true
	}

	// Cloudflare edge verification: TLS handshake + /cdn-cgi/trace over physical WAN
	t0 := time.Now()
	rawConn, err := dialer.Dial(network, addr)
	if err != nil {
		return 0, "", false
	}
	defer rawConn.Close()
	_ = rawConn.SetDeadline(time.Now().Add(2500 * time.Millisecond))
	tlsConn := tls.Client(rawConn, &tls.Config{
		ServerName:         "speed.cloudflare.com",
		InsecureSkipVerify: true,
	})
	if err := tlsConn.Handshake(); err != nil {
		return 0, "", false
	}
	lat := time.Since(t0).Milliseconds()
	if lat <= 0 {
		lat = 1
	}
	_, _ = tlsConn.Write([]byte("GET /cdn-cgi/trace HTTP/1.1\r\nHost: speed.cloudflare.com\r\nUser-Agent: mam-cfopt/1.0\r\nConnection: close\r\n\r\n"))
	respBytes, _ := io.ReadAll(io.LimitReader(tlsConn, 4096))
	respStr := string(respBytes)
	if !strings.Contains(respStr, "200 OK") || !strings.Contains(respStr, "colo=") {
		return 0, "", false
	}
	kv := parseCFTrace(respStr)
	return lat, kv["colo"], true
}

const cfGeneralSiteProbeHost = "www.jsdelivr.com"

// isCFEdgeRestrictedError 判断响应是否为 Cloudflare 边缘 IP 受限错误（如 error code: 1034 / 1003）。
// 部分 CF 特殊段（如 108.162.192.0/18、172.64.32.x 等）对 speed.cloudflare.com 返回 200，
// 但绑定到普通第三方 CF 站点时会稳定返回 HTTP 403 + "error code: 1034"。
func isCFEdgeRestrictedError(statusCode int, bodySnippet string) bool {
	if statusCode != http.StatusForbidden {
		return false
	}
	lower := strings.ToLower(bodySnippet)
	return strings.Contains(lower, "error code: 1034") ||
		strings.Contains(lower, "error code: 1003") ||
		strings.Contains(lower, "edge ip restricted")
}

// isCFHeadLikelyEdgeRestricted 根据 HEAD 响应头识别无响应体的 Cloudflare 1034/1003 拒绝特征
// （HTTP 403 + text/plain + 极短 Content-Length 且无 cf-mitigated: challenge）。
func isCFHeadLikelyEdgeRestricted(resp *http.Response) bool {
	if resp == nil || resp.StatusCode != http.StatusForbidden {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(resp.Header.Get("CF-Mitigated")), "challenge") {
		return false
	}
	ct := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Type")))
	if !strings.Contains(ct, "text/plain") {
		return false
	}
	return resp.ContentLength > 0 && resp.ContentLength <= 32
}

// probeCFEdgeAllowsGeneralSites 用公共普通第三方 CF 站点验真该边缘 IP 是否允许常规域名接入，
// 防止仅对 speed.cloudflare.com 可用、对普通站点报 1034 的残缺 IP 混入优选榜单。
func probeCFEdgeAllowsGeneralSites(ipStr string, physIface string) bool {
	parsed := net.ParseIP(strings.TrimSpace(ipStr))
	if !isAllowedHostsProbeIP(parsed) {
		return false
	}
	network := "tcp4"
	if parsed.To4() == nil {
		network = "tcp6"
	}
	addr := net.JoinHostPort(parsed.String(), "443")
	dialer := newPhysicalDirectDialer(1800*time.Millisecond, physIface, network)
	rawConn, err := dialer.Dial(network, addr)
	if err != nil {
		return false
	}
	defer rawConn.Close()
	_ = rawConn.SetDeadline(time.Now().Add(2500 * time.Millisecond))

	tlsConn := tls.Client(rawConn, &tls.Config{
		ServerName:         cfGeneralSiteProbeHost,
		NextProtos:         []string{"http/1.1"},
		InsecureSkipVerify: false,
		MinVersion:         tls.VersionTLS12,
	})
	if err := tlsConn.Handshake(); err != nil {
		return false
	}
	reqStr := fmt.Sprintf("GET / HTTP/1.1\r\nHost: %s\r\nUser-Agent: %s\r\nAccept: text/html,*/*;q=0.8\r\nConnection: close\r\n\r\n", cfGeneralSiteProbeHost, cfProbeBrowserUA)
	if _, err := tlsConn.Write([]byte(reqStr)); err != nil {
		return false
	}
	resp, err := http.ReadResponse(bufio.NewReader(io.LimitReader(tlsConn, 8192)), nil)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	snippetBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
	if isCFEdgeRestrictedError(resp.StatusCode, string(snippetBytes)) {
		return false
	}
	if isCFHeadLikelyEdgeRestricted(resp) {
		return false
	}
	cfRay := strings.TrimSpace(resp.Header.Get("CF-Ray"))
	srv := strings.ToLower(strings.TrimSpace(resp.Header.Get("Server")))
	return cfRay != "" || strings.Contains(srv, "cloudflare") || (resp.StatusCode >= 200 && resp.StatusCode < 400)
}

// isCFEdgeHealthy 综合校验边缘 IP 的延迟连通性（/cdn-cgi/trace）与普通第三方 CF 站点可达性（防 1034）。
func isCFEdgeHealthy(ipStr string, physIface string) bool {
	if _, _, ok := probeTCPOrCFEdge(ipStr, 443, true, physIface); !ok {
		return false
	}
	return probeCFEdgeAllowsGeneralSites(ipStr, physIface)
}

func probeCFEdgeDownloadSpeed(ipStr string, physIface string) float64 {
	parsed := net.ParseIP(strings.TrimSpace(ipStr))
	if !isAllowedHostsProbeIP(parsed) {
		return 0
	}
	network := "tcp4"
	if parsed.To4() == nil {
		network = "tcp6"
	}
	targetAddr := net.JoinHostPort(parsed.String(), "443")
	tr := &http.Transport{
		DisableKeepAlives: true,
		ForceAttemptHTTP2: true,
		TLSClientConfig: &tls.Config{
			ServerName:         "speed.cloudflare.com",
			InsecureSkipVerify: true,
		},
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return newPhysicalDirectDialer(1800*time.Millisecond, physIface, network).DialContext(ctx, network, targetAddr)
		},
	}
	defer tr.CloseIdleConnections()

	ctx, cancel := context.WithTimeout(context.Background(), 3500*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://speed.cloudflare.com/__down?bytes=10000000", nil)
	if err != nil {
		return 0
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "*/*")

	cli := &http.Client{Transport: tr}
	resp, err := cli.Do(req)
	if err != nil {
		return 0
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0
	}

	buf := make([]byte, 64*1024)
	startAt := time.Now()
	dlDeadline := startAt.Add(1800 * time.Millisecond)
	var totalBytes int64
	for time.Now().Before(dlDeadline) {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			totalBytes += int64(n)
		}
		if rerr != nil {
			break
		}
	}
	if totalBytes < 64*1024 {
		return 0
	}
	elapsed := time.Since(startAt).Seconds()
	if elapsed < 0.05 {
		elapsed = 0.05
	}
	mbps := float64(totalBytes) / (1024.0 * 1024.0) / elapsed
	return float64(int(mbps*10+0.5)) / 10.0
}

func cfEdgeScore(it CFOptRankedIP) float64 {
	if it.SpeedMBps > 0 {
		return it.SpeedMBps*10.0 - float64(it.LatencyMs)*0.15
	}
	return -1000.0 - float64(it.LatencyMs)
}

func selectBestCFBindingIPs(ranked []CFOptRankedIP, family string) []string {
	var v4s, v6s []string
	seen := map[string]bool{}
	for _, it := range ranked {
		ip := strings.TrimSpace(it.IP)
		p := net.ParseIP(ip)
		if p == nil || seen[p.String()] {
			continue
		}
		seen[p.String()] = true
		if p.To4() != nil {
			if len(v4s) < 2 {
				v4s = append(v4s, p.String())
			}
		} else {
			if len(v6s) < 2 {
				v6s = append(v6s, p.String())
			}
		}
	}
	switch family {
	case "ipv6":
		if len(v6s) > 0 {
			return v6s
		}
		return v4s
	case "dual":
		var out []string
		out = append(out, v4s...)
		if len(v6s) > 0 {
			out = append(out, v6s[0])
		}
		return out
	default:
		if len(v4s) > 0 {
			return v4s
		}
		return v6s
	}
}

func runCloudflareIPOptimization(family string, cidrs []string, prevRanked ...CFOptRankedIP) []CFOptRankedIP {
	cfOptRunMu.Lock()
	defer cfOptRunMu.Unlock()

	rng := rand.New(rand.NewSource(time.Now().UnixNano()))
	var candidates []string
	seen := map[string]bool{}
	addCand := func(ip string) {
		if ip == "" || seen[ip] {
			return
		}
		p := net.ParseIP(ip)
		if p == nil {
			return
		}
		isV4 := p.To4() != nil
		if family == "ipv4" && !isV4 {
			return
		}
		if family == "ipv6" && isV4 {
			return
		}
		seen[ip] = true
		candidates = append(candidates, ip)
	}

	// Keep top 4 previous champions as incumbent seeds so fast IPs are never lost to random sampling
	for i, prev := range prevRanked {
		if i >= 4 {
			break
		}
		addCand(strings.TrimSpace(prev.IP))
	}
	// Include popular well-known Cloudflare Anycast IPs + 7 random samples per CIDR
	for _, wellKnown := range []string{"104.16.132.229", "104.17.112.188", "162.159.192.1", "2606:4700::6810:84e5"} {
		addCand(wellKnown)
	}
	for _, c := range cidrs {
		for k := 0; k < 7; k++ {
			addCand(sampleRandomIPFromCIDR(c, rng))
		}
	}
	if len(candidates) > 120 {
		candidates = candidates[:120]
	}

	// Stage 1: Wide parallel latency + /cdn-cgi/trace screening (24 workers)
	physIface := detectPhysicalIface()
	var mu sync.Mutex
	var results []CFOptRankedIP
	sem := make(chan struct{}, 24)
	var wg sync.WaitGroup

	for _, ip := range candidates {
		ip := ip
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			ms, colo, ok := probeTCPOrCFEdge(ip, 443, true, physIface)
			if !ok {
				return
			}
			// 剔除仅对 speed.cloudflare.com 可用但对普通第三方站点报 1034 的受限边缘 IP
			if !probeCFEdgeAllowsGeneralSites(ip, physIface) {
				return
			}
			fam := "v4"
			if net.ParseIP(ip).To4() == nil {
				fam = "v6"
			}
			mu.Lock()
			results = append(results, CFOptRankedIP{
				IP:        ip,
				Family:    fam,
				LatencyMs: ms,
				Colo:      colo,
			})
			mu.Unlock()
		}()
	}
	wg.Wait()

	sort.Slice(results, func(i, j int) bool {
		return results[i].LatencyMs < results[j].LatencyMs
	})

	// Stage 2: Pick up to 6 lowest-latency finalists and run STRICTLY SERIAL single-thread download test
	// so each edge IP gets exclusive full-line bandwidth without competing with another download.
	var finalistIdx []int
	picked := map[int]bool{}
	if family == "dual" {
		v4c, v6c := 0, 0
		for i, it := range results {
			if it.Family == "v4" && v4c < 4 {
				finalistIdx = append(finalistIdx, i)
				picked[i] = true
				v4c++
			} else if it.Family == "v6" && v6c < 2 {
				finalistIdx = append(finalistIdx, i)
				picked[i] = true
				v6c++
			}
			if len(finalistIdx) >= 6 {
				break
			}
		}
		// Backfill remaining slots up to 6 if one stack had fewer reachable candidates
		for i := range results {
			if len(finalistIdx) >= 6 {
				break
			}
			if !picked[i] {
				finalistIdx = append(finalistIdx, i)
				picked[i] = true
			}
		}
	} else {
		for i := 0; i < len(results) && i < 6; i++ {
			finalistIdx = append(finalistIdx, i)
		}
	}

	for _, idx := range finalistIdx {
		results[idx].SpeedMBps = probeCFEdgeDownloadSpeed(results[idx].IP, physIface)
	}

	sort.Slice(results, func(i, j int) bool {
		si, sj := cfEdgeScore(results[i]), cfEdgeScore(results[j])
		if si != sj {
			return si > sj
		}
		return results[i].LatencyMs < results[j].LatencyMs
	})
	if len(results) > 12 {
		results = results[:12]
	}
	return results
}

func probeAndRankHostsEntries(st *DNSHostsOptState) {
	physIface := detectPhysicalIface()
	bestCFv4 := ""
	bestCFv6 := ""
	for _, r := range st.CFRanked {
		if r.Family == "v4" && bestCFv4 == "" {
			bestCFv4 = r.IP
		}
		if r.Family == "v6" && bestCFv6 == "" {
			bestCFv6 = r.IP
		}
	}

	nowStr := time.Now().Format("15:04:05")
	var wg sync.WaitGroup
	for i := range st.Hosts {
		i := i
		if !st.Hosts[i].Enabled || strings.TrimSpace(st.Hosts[i].Domain) == "" {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			h := &st.Hosts[i]
			port := h.ProbePort
			if port <= 0 {
				port = 443
			}
			var pool []string
			seen := map[string]bool{}
			if h.UseCFOpt {
				if bestCFv4 != "" && !seen[bestCFv4] {
					seen[bestCFv4] = true
					pool = append(pool, bestCFv4)
				}
				if bestCFv6 != "" && !seen[bestCFv6] {
					seen[bestCFv6] = true
					pool = append(pool, bestCFv6)
				}
			}
			for _, c := range h.Candidates {
				ip := strings.TrimSpace(c)
				if net.ParseIP(ip) != nil && !seen[ip] {
					seen[ip] = true
					pool = append(pool, ip)
				}
			}
			if len(pool) == 0 {
				return
			}
			type scored struct {
				ip string
				ms int64
				ok bool
			}
			sc := make([]scored, len(pool))
			var subWG sync.WaitGroup
			sem := make(chan struct{}, 16)
			for j, ip := range pool {
				j, ip := j, ip
				subWG.Add(1)
				go func() {
					defer subWG.Done()
					sem <- struct{}{}
					defer func() { <-sem }()
					ms, _, ok := probeTCPOrCFEdge(ip, port, false, physIface)
					sc[j] = scored{ip: ip, ms: ms, ok: ok}
				}()
			}
			subWG.Wait()
			sort.SliceStable(sc, func(a, b int) bool {
				if sc[a].ok != sc[b].ok {
					return sc[a].ok
				}
				return sc[a].ms < sc[b].ms
			})
			var ranked []string
			for _, s := range sc {
				ranked = append(ranked, s.ip)
			}
			h.RankedIPs = ranked
			h.BestIP = sc[0].ip
			if sc[0].ok {
				h.BestMs = sc[0].ms
			} else {
				h.BestMs = 0
			}
			h.LastProbeAt = nowStr
		}()
	}
	wg.Wait()
}

// collectEffectiveHostsOptMap 是 MosDNS / Mihomo / sing-box 三端共享的单一真源：
// 统一产出当前所有生效的优选域名 → IP 列表（手动 Hosts 优先，其次为自动发现且未受阻的 CF 站点）。
func collectEffectiveHostsOptMap(st DNSHostsOptState) map[string][]string {
	out := map[string][]string{}
	for _, h := range st.Hosts {
		dom := strings.ToLower(strings.TrimSpace(h.Domain))
		if !h.Enabled || dom == "" || !isSafeHostsDomain(dom) {
			continue
		}
		var ips []string
		for _, ipStr := range h.RankedIPs {
			if p := net.ParseIP(strings.TrimSpace(ipStr)); p != nil {
				ips = append(ips, p.String())
			}
		}
		if len(ips) == 0 {
			for _, c := range h.Candidates {
				if p := net.ParseIP(strings.TrimSpace(c)); p != nil {
					ips = append(ips, p.String())
				}
			}
		}
		if len(ips) == 0 && h.UseCFOpt && len(st.CFRanked) > 0 {
			if p := net.ParseIP(strings.TrimSpace(st.CFRanked[0].IP)); p != nil {
				ips = []string{p.String()}
			}
		}
		if len(ips) > 0 {
			out[dom] = ips
		}
	}
	if st.CFAutoBind && len(st.CFRanked) > 0 {
		bestIPs := selectBestCFBindingIPs(st.CFRanked, st.CFFamily)
		if len(bestIPs) > 0 {
			excl := buildLowerSet(st.CFExcluded)
			proxyForced := loadMosDNSRuleDomainSet(filepath.Join(mosdnsRulesDir, "proxy_domains.txt"))
			hasDirectCF := false
			for _, cd := range st.CFDiscovered {
				dom := strings.ToLower(strings.TrimSpace(cd.Domain))
				if dom == "" || !isSafeHostsDomain(dom) || excl[dom] || proxyForced[dom] {
					continue
				}
				if _, exists := out[dom]; exists {
					continue
				}
				// 物理直连 TLS/SNI 探活或主域联动判定为 proxy 的域名绝不写入 hosts，防 Fake-IP/代理断网
				if strings.EqualFold(strings.TrimSpace(cd.RouteMode), "proxy") {
					continue
				}
				out[dom] = append([]string{}, bestIPs...)
				hasDirectCF = true
			}
			// 若存在生效的直连 CF 站点，自动对齐 Cloudflare Turnstile 验证域同源直连优选，
			// 避免主站直连而验盾脚本走代理导致的出口 IP 分裂与反复弹盾卡顿（可手工排除覆盖）
			const cfChallengeDom = "challenges.cloudflare.com"
			if hasDirectCF && !excl[cfChallengeDom] && !proxyForced[cfChallengeDom] {
				if _, exists := out[cfChallengeDom]; !exists {
					out[cfChallengeDom] = append([]string{}, bestIPs...)
				}
			}
		}
	}
	return out
}

func syncOptimizedHostsToMosDNS(st DNSHostsOptState) error {
	hostsFile := filepath.Join(mosdnsRulesDir, "hosts.txt")
	_ = os.MkdirAll(mosdnsRulesDir, 0o755)
	rawBytes, _ := os.ReadFile(hostsFile)
	content := string(rawBytes)

	// Strip existing managed block
	if bIdx := strings.Index(content, mosdnsHostsOptBegin); bIdx >= 0 {
		if eIdx := strings.Index(content[bIdx:], mosdnsHostsOptEnd); eIdx >= 0 {
			after := bIdx + eIdx + len(mosdnsHostsOptEnd)
			if after < len(content) && content[after] == '\n' {
				after++
			}
			content = content[:bIdx] + content[after:]
		}
	}
	content = strings.TrimRight(content, "\r\n")

	hostsMap := collectEffectiveHostsOptMap(st)
	var doms []string
	for d := range hostsMap {
		doms = append(doms, d)
	}
	sort.Strings(doms)

	var block strings.Builder
	block.WriteString(mosdnsHostsOptBegin + "\n")
	for _, dom := range doms {
		// MosDNS v5 hosts format: domain ip1 ip2 ...
		fmt.Fprintf(&block, "%s %s\n", dom, strings.Join(hostsMap[dom], " "))
	}
	block.WriteString(mosdnsHostsOptEnd + "\n")

	next := content
	if len(doms) > 0 {
		if next != "" {
			next += "\n\n"
		}
		next += block.String()
	} else if next != "" {
		next += "\n"
	}

	hostsChanged := next != string(rawBytes)
	directChanged, directErr := syncCFDirectDomainsFile(st, hostsMap, hostsChanged)
	if directErr != nil {
		return directErr
	}
	if !hostsChanged && !directChanged {
		return nil
	}
	if hostsChanged {
		if err := atomicWriteFile(hostsFile, []byte(next), 0o644); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, "systemctl", "restart", "mosdns.service").CombinedOutput(); err != nil || !waitMosDNSActive(4*time.Second) {
		if hostsChanged {
			if rawBytes != nil {
				_ = atomicWriteFile(hostsFile, rawBytes, 0o644)
			} else {
				_ = os.Remove(hostsFile)
			}
		}
		rbErr := exec.Command("systemctl", "restart", "mosdns.service").Run()
		rbNote := "已回滚"
		if rbErr != nil || !waitMosDNSActive(3*time.Second) {
			rbNote = "回滚重启异常"
		}
		return fmt.Errorf("写入 Hosts/CF直连规则后重启 mosdns 失败（%s）: %v (%s)", rbNote, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// --- Cloudflare CDN Auto-Discovery & Optional Proxy Bypass ---

var parsedCloudflareNets = func() []*net.IPNet {
	var nets []*net.IPNet
	all := append(append([]string{}, defaultCloudflareIPv4CIDRs...), defaultCloudflareIPv6CIDRs...)
	for _, c := range all {
		if _, ipn, err := net.ParseCIDR(c); err == nil && ipn != nil {
			nets = append(nets, ipn)
		}
	}
	return nets
}()

func isCloudflareIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	for _, n := range parsedCloudflareNets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

func buildLowerSet(items []string) map[string]bool {
	m := make(map[string]bool, len(items))
	for _, s := range items {
		k := strings.ToLower(strings.TrimSpace(s))
		if k != "" {
			m[k] = true
		}
	}
	return m
}

func loadMosDNSRuleDomainSet(path string) map[string]bool {
	m := map[string]bool{}
	raw, err := os.ReadFile(path)
	if err != nil {
		return m
	}
	for _, ln := range strings.Split(string(raw), "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" || strings.HasPrefix(ln, "#") {
			continue
		}
		ln = strings.TrimPrefix(ln, "full:")
		ln = strings.TrimPrefix(ln, "domain:")
		m[strings.ToLower(strings.TrimSpace(ln))] = true
	}
	return m
}

func replaceManagedTextBlock(raw, beginMarker, endMarker string, lines []string) string {
	content := raw
	if bIdx := strings.Index(content, beginMarker); bIdx >= 0 {
		if eIdx := strings.Index(content[bIdx:], endMarker); eIdx >= 0 {
			after := bIdx + eIdx + len(endMarker)
			if after < len(content) && content[after] == '\n' {
				after++
			}
			content = content[:bIdx] + content[after:]
		}
	}
	content = strings.TrimRight(content, "\r\n")
	if len(lines) == 0 {
		if content != "" {
			return content + "\n"
		}
		return ""
	}
	var sb strings.Builder
	if content != "" {
		sb.WriteString(content)
		sb.WriteString("\n\n")
	}
	sb.WriteString(beginMarker + "\n")
	for _, l := range lines {
		sb.WriteString(l + "\n")
	}
	sb.WriteString(endMarker + "\n")
	return sb.String()
}

func applyCFDirectProxyCustomEntries(existing []string, activeManualDirect, legacyCFManaged map[string]bool) ([]string, bool) {
	var out []string
	seen := map[string]bool{}
	changed := false
	for _, raw := range existing {
		item := strings.TrimSpace(raw)
		if item == "" {
			continue
		}
		lower := strings.ToLower(item)
		dom := strings.TrimPrefix(lower, "exact:")
		domBare := strings.TrimPrefix(strings.TrimPrefix(dom, "+."), ".")
		// 清理旧版自动写入 custom-direct.yaml 的 CF 域名残留（现在统一分层写入 cf-auto-direct.yaml）
		if legacyCFManaged[domBare] && !activeManualDirect[domBare] {
			changed = true
			continue
		}
		// 保留 exact: / +. 前缀以与 formatPayloadYAML 的磁盘精确/后缀约定保持一致
		if !seen[lower] {
			seen[lower] = true
			out = append(out, item)
		}
	}
	var toAdd []string
	for dom := range activeManualDirect {
		exactKey := "exact:" + dom
		if !seen[exactKey] && !seen["+."+dom] && !seen[dom] {
			toAdd = append(toAdd, exactKey)
		}
	}
	sort.Strings(toAdd)
	if len(toAdd) > 0 {
		out = append(out, toAdd...)
		changed = true
	}
	return out, changed
}

// hasCFAutoDirectProviderDef 严格检查 rule-providers 段的直属子键中是否存在
// cf-auto-direct 定义：block / 引号键 / flow 父级 {cf-auto-direct: {...}} 均识别；
// 注释提及、嵌套在其它 provider 下的同名键不算（假阳性会注入悬空 RULE-SET）。
func hasCFAutoDirectProviderDef(cfg string) bool {
	lines := strings.Split(strings.ReplaceAll(cfg, "\r\n", "\n"), "\n")
	start, end, rest := topLevelSectionRange(lines, "rule-providers")
	if start < 0 {
		return false
	}
	if strings.HasPrefix(strings.TrimSpace(rest), "{") && matchingFlowEnd(strings.TrimSpace(rest), 0) < 0 {
		joined := rest
		for i := start + 1; i < end && matchingFlowEnd(strings.TrimSpace(joined), 0) < 0; i++ {
			joined += "\n" + stripYAMLComment(lines[i])
		}
		rest = joined
	}
	for _, k := range directChildKeys(lines, start, end, rest) {
		if k == "cf-auto-direct" {
			return true
		}
	}
	return false
}

// hasCFAutoDirectRuleLine 只在 rules 段内检查生效的 RULE-SET,cf-auto-direct 规则
// （注释行、其它段中的同名字样不算；flow rules 亦可）。
func hasCFAutoDirectRuleLine(cfg string) bool {
	lines := strings.Split(strings.ReplaceAll(cfg, "\r\n", "\n"), "\n")
	start, end, rest := topLevelSectionRange(lines, "rules")
	if start < 0 {
		return false
	}
	if strings.Contains(rest, "RULE-SET,cf-auto-direct") {
		return true
	}
	for i := start + 1; i < end; i++ {
		trim := strings.TrimSpace(stripYAMLComment(lines[i]))
		if trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		if strings.Contains(trim, "RULE-SET,cf-auto-direct") {
			return true
		}
	}
	return false
}

const cfAutoDirectProviderDef = "  cf-auto-direct:\n    type: file\n    behavior: domain\n    path: ./rules/cf-auto-direct.yaml\n"

// ensureCFAutoDirectInMihomoConfig 确保升级用户的现存 /etc/mihomo/config.yaml 自动包含 cf-auto-direct 分层规则，
// 无需用户手动去分流规则页重新保存一次。
// 兼容 block / 引号键 / flow 父级 rule-providers 与 rules；注入失败方向为不注入，
// 绝不生成重复键或悬空 RULE-SET。
func ensureCFAutoDirectInMihomoConfig() bool {
	if mihomoCfgPath == nil || strings.TrimSpace(*mihomoCfgPath) == "" {
		return false
	}
	raw, err := os.ReadFile(*mihomoCfgPath)
	if err != nil || len(raw) == 0 {
		return false
	}
	cfg := strings.ReplaceAll(string(raw), "\r\n", "\n")
	changed := false
	if !hasCFAutoDirectProviderDef(cfg) {
		lines := strings.Split(cfg, "\n")
		start, end, rest := topLevelSectionRange(lines, "rule-providers")
		switch {
		case start >= 0 && strings.HasPrefix(strings.TrimSpace(rest), "{"):
			// flow 父级：并入 flow map，不得在其后追加 block 条目
			joined := rest
			flowEnd := start + 1
			for i := start + 1; i < end && matchingFlowEnd(strings.TrimSpace(joined), 0) < 0; i++ {
				joined += "\n" + stripYAMLComment(lines[i])
				flowEnd = i + 1
			}
			if inner, bracket, ok := flowInner(joined); ok && bracket == '{' {
				entry := "cf-auto-direct: {type: file, behavior: domain, path: ./rules/cf-auto-direct.yaml}"
				merged := entry
				if strings.TrimSpace(inner) != "" {
					merged += ", " + strings.TrimSpace(inner)
				}
				var out []string
				out = append(out, lines[:start]...)
				out = append(out, "rule-providers: {"+merged+"}")
				out = append(out, lines[flowEnd:end]...)
				out = append(out, lines[end:]...)
				cfg = strings.Join(out, "\n")
				changed = true
			}
		case start >= 0:
			// block 父级（含引号键）：插到段首
			var out []string
			out = append(out, lines[:start+1]...)
			out = append(out, strings.Split(strings.TrimSuffix(cfAutoDirectProviderDef, "\n"), "\n")...)
			out = append(out, lines[start+1:]...)
			cfg = strings.Join(out, "\n")
			changed = true
		default:
			// 无 rule-providers 段：在 rules 段前新建整段，无 rules 则追加文末
			section := "rule-providers:\n" + cfAutoDirectProviderDef
			if rs, _, _ := topLevelSectionRange(lines, "rules"); rs >= 0 {
				var out []string
				out = append(out, lines[:rs]...)
				out = append(out, strings.Split(strings.TrimSuffix(section, "\n"), "\n")...)
				out = append(out, lines[rs:]...)
				cfg = strings.Join(out, "\n")
			} else {
				cfg = strings.TrimRight(cfg, "\n") + "\n" + section
			}
			changed = true
		}
	}
	// 仅在 rule-providers 已确认存在真正的 cf-auto-direct 定义时，才注入 RULE-SET，杜绝悬空引用炸毁 Mihomo
	if hasCFAutoDirectProviderDef(cfg) && !hasCFAutoDirectRuleLine(cfg) {
		// 确保目标规则文件已落盘，避免 Mihomo 启动报文件缺失
		cfFile := filepath.Join(filepath.Dir(*mihomoCfgPath), "rules", "cf-auto-direct.yaml")
		if _, statErr := os.Stat(cfFile); os.IsNotExist(statErr) {
			_ = os.MkdirAll(filepath.Dir(cfFile), 0755)
			_ = os.WriteFile(cfFile, []byte("payload:\n"), 0644)
		}
		lines := strings.Split(cfg, "\n")
		start, end, rest := topLevelSectionRange(lines, "rules")
		if start >= 0 && strings.HasPrefix(strings.TrimSpace(rest), "[") {
			// flow rules：在 mrs-gfw 条目后 / MATCH 条目前插入
			joined := rest
			flowEnd := start + 1
			for i := start + 1; i < end && matchingFlowEnd(strings.TrimSpace(joined), 0) < 0; i++ {
				joined += "\n" + stripYAMLComment(lines[i])
				flowEnd = i + 1
			}
			if inner, bracket, ok := flowInner(joined); ok && bracket == '[' {
				items := splitYAMLFlowItems(inner)
				insertAt := len(items)
				for i, it := range items {
					if strings.Contains(it, "RULE-SET,mrs-gfw,") {
						insertAt = i + 1
						break
					}
					if strings.Contains(unquoteYAMLScalar(it), "MATCH,") {
						insertAt = i
						break
					}
				}
				items = append(items[:insertAt:insertAt],
					append([]string{`"RULE-SET,cf-auto-direct,DIRECT"`}, items[insertAt:]...)...)
				var out []string
				out = append(out, lines[:start]...)
				out = append(out, "rules: ["+strings.Join(items, ", ")+"]")
				out = append(out, lines[flowEnd:end]...)
				out = append(out, lines[end:]...)
				cfg = strings.Join(out, "\n")
				changed = true
			}
		} else if start >= 0 {
			inserted := false
			for i := start + 1; i < end; i++ {
				trim := strings.TrimSpace(stripYAMLComment(lines[i]))
				if trim == "" || strings.HasPrefix(trim, "#") {
					continue
				}
				if strings.Contains(trim, "RULE-SET,mrs-gfw,") {
					var out []string
					out = append(out, lines[:i+1]...)
					out = append(out, "  - RULE-SET,cf-auto-direct,DIRECT")
					out = append(out, lines[i+1:]...)
					cfg = strings.Join(out, "\n")
					inserted = true
					changed = true
					break
				}
			}
			if !inserted {
				// rules 段为空/无锚点规则时追加到段尾，避免 provider 注入了却无规则引用
				hasAnchor := false
				for i := start + 1; i < end; i++ {
					trim := strings.TrimSpace(stripYAMLComment(lines[i]))
					if strings.Contains(trim, "RULE-SET,mrs-non-cn,") || strings.Contains(unquoteYAMLScalar(strings.TrimPrefix(trim, "- ")), "MATCH,") {
						hasAnchor = true
						break
					}
				}
				if !hasAnchor {
					insertAt := end
					for insertAt > start+1 {
						t := strings.TrimSpace(lines[insertAt-1])
						if t == "" || strings.HasPrefix(t, "#") {
							insertAt--
							continue
						}
						break
					}
					var out []string
					out = append(out, lines[:insertAt]...)
					out = append(out, "  - RULE-SET,cf-auto-direct,DIRECT")
					out = append(out, lines[insertAt:]...)
					cfg = strings.Join(out, "\n")
					changed = true
					inserted = true
				}
			}
			if !inserted {
				for i := start + 1; i < end; i++ {
					trim := strings.TrimSpace(stripYAMLComment(lines[i]))
					if trim == "" || strings.HasPrefix(trim, "#") {
						continue
					}
					if strings.Contains(trim, "RULE-SET,mrs-non-cn,") || strings.Contains(unquoteYAMLScalar(strings.TrimPrefix(trim, "- ")), "MATCH,") {
						var out []string
						out = append(out, lines[:i]...)
						out = append(out, "  - RULE-SET,cf-auto-direct,DIRECT")
						out = append(out, lines[i:]...)
						cfg = strings.Join(out, "\n")
						changed = true
						break
					}
				}
			}
		}
	}
	if changed {
		_ = atomicWriteFile(*mihomoCfgPath, []byte(cfg), 0o600)
	}
	return changed
}

const (
	mihomoHostsOptBegin = "# BEGIN MAM-HOSTS-OPT"
	mihomoHostsOptEnd   = "# END MAM-HOSTS-OPT"
)

// syncHostsOptToMihomoConfig 将优选 Hosts 映射无损写入 /etc/mihomo/config.yaml 的 hosts: 托管块，
// 并确保 dns.use-hosts: true，彻底避免 sniffer.override-destination: true 下直连重解绕开优选 IP。
func syncHostsOptToMihomoConfig(hostsMap map[string][]string) bool {
	if mihomoCfgPath == nil || strings.TrimSpace(*mihomoCfgPath) == "" {
		return false
	}
	raw, err := os.ReadFile(*mihomoCfgPath)
	if err != nil || len(raw) == 0 {
		return false
	}
	orig := string(raw)
	cfg := orig

	// 1. 剥离已有托管块（连同起始标记前的同行缩进空格一并剥离，防止反复同步堆积空行）
	if bIdx := strings.Index(cfg, mihomoHostsOptBegin); bIdx >= 0 {
		lineStart := bIdx
		for lineStart > 0 && (cfg[lineStart-1] == ' ' || cfg[lineStart-1] == '\t') {
			lineStart--
		}
		if eIdx := strings.Index(cfg[bIdx:], mihomoHostsOptEnd); eIdx >= 0 {
			after := bIdx + eIdx + len(mihomoHostsOptEnd)
			if after < len(cfg) && cfg[after] == '\n' {
				after++
			}
			cfg = cfg[:lineStart] + cfg[after:]
		}
	}

	// 2. 生成新托管块（仅当存在生效的优选映射时插入）
	var doms []string
	for d := range hostsMap {
		if len(hostsMap[d]) > 0 {
			doms = append(doms, d)
		}
	}
	sort.Strings(doms)
	if len(doms) > 0 {
		// 确保 dns: 段下开启 use-hosts: true（若原配置显式为 false 也自动修正）
		if strings.Contains(cfg, "use-hosts: false") {
			cfg = strings.Replace(cfg, "use-hosts: false", "use-hosts: true", 1)
		} else if !strings.Contains(cfg, "use-hosts:") {
			cfg = strings.Replace(cfg, "\ndns:\n", "\ndns:\n  use-hosts: true\n", 1)
		}
		var blk strings.Builder
		hasTopHosts := strings.Contains(cfg, "\nhosts:\n") || strings.HasPrefix(cfg, "hosts:\n")
		if hasTopHosts {
			blk.WriteString("  " + mihomoHostsOptBegin + "\n")
			for _, d := range doms {
				ips := hostsMap[d]
				if len(ips) == 1 {
					fmt.Fprintf(&blk, "  '%s': '%s'\n", d, ips[0])
				} else {
					quoted := make([]string, len(ips))
					for i, ip := range ips {
						quoted[i] = "'" + ip + "'"
					}
					fmt.Fprintf(&blk, "  '%s': [%s]\n", d, strings.Join(quoted, ", "))
				}
			}
			blk.WriteString("  " + mihomoHostsOptEnd + "\n")
			if strings.HasPrefix(cfg, "hosts:\n") {
				cfg = "hosts:\n" + blk.String() + cfg[len("hosts:\n"):]
			} else {
				cfg = strings.Replace(cfg, "\nhosts:\n", "\nhosts:\n"+blk.String(), 1)
			}
		} else {
			blk.WriteString(mihomoHostsOptBegin + "\nhosts:\n")
			for _, d := range doms {
				ips := hostsMap[d]
				if len(ips) == 1 {
					fmt.Fprintf(&blk, "  '%s': '%s'\n", d, ips[0])
				} else {
					quoted := make([]string, len(ips))
					for i, ip := range ips {
						quoted[i] = "'" + ip + "'"
					}
					fmt.Fprintf(&blk, "  '%s': [%s]\n", d, strings.Join(quoted, ", "))
				}
			}
			blk.WriteString(mihomoHostsOptEnd + "\n")
			if idx := strings.Index(cfg, "\ndns:\n"); idx >= 0 {
				cfg = cfg[:idx+1] + blk.String() + cfg[idx+1:]
			} else {
				cfg = blk.String() + cfg
			}
		}
	}

	if cfg == orig {
		return false
	}
	_ = atomicWriteFile(*mihomoCfgPath, []byte(cfg), 0o600)
	return true
}

func syncCFDirectToProxyCustom(activeCFAutoDirect, activeManualDirect, legacyCFManaged map[string]bool, hostsMap map[string][]string, hostsChanged bool) error {
	if customDir == nil || strings.TrimSpace(*customDir) == "" {
		return nil
	}
	mihomoTxnMu.Lock()
	defer mihomoTxnMu.Unlock()
	if err := os.MkdirAll(*customDir, 0o755); err != nil {
		return err
	}

	// 1. 写入分层隔离的 cf-auto-direct.yaml（使用 exact: 前缀落盘为精确裸域名，不误扩大为子域通配）
	cfAutoFile := filepath.Join(*customDir, "cf-auto-direct.yaml")
	var cfList []string
	for dom := range activeCFAutoDirect {
		cfList = append(cfList, "exact:"+dom)
	}
	sort.Strings(cfList)
	cfNext := formatPayloadYAML(cfList)
	cfPrevB, _ := os.ReadFile(cfAutoFile)
	cfChanged := string(cfPrevB) != cfNext
	if cfChanged {
		if err := atomicWriteFile(cfAutoFile, []byte(cfNext), 0o600); err != nil {
			return err
		}
	}

	// 2. 清理 custom-direct.yaml 中旧版残留的自动 CF 域名，并同步手动勾选了 BypassProxy 的 Hosts 条目
	targetFile := filepath.Join(*customDir, "custom-direct.yaml")
	existingB, readErr := os.ReadFile(targetFile)
	if readErr != nil && !os.IsNotExist(readErr) {
		return readErr
	}
	existing := parsePayloadYAML(string(existingB))
	merged, customChanged := applyCFDirectProxyCustomEntries(existing, activeManualDirect, legacyCFManaged)
	if customChanged {
		if err := atomicWriteFile(targetFile, []byte(formatPayloadYAML(merged)), 0o600); err != nil {
			return err
		}
	}
	mihomoCfgInjected := ensureCFAutoDirectInMihomoConfig()
	mihomoHostsChanged := syncHostsOptToMihomoConfig(hostsMap)
	if !cfChanged && !customChanged && !mihomoCfgInjected && !mihomoHostsChanged && !hostsChanged {
		return nil
	}
	if getBackendInfo().Active == "sing-box" {
		cfgBytes, _, err := compileSingBoxConfig()
		if err != nil {
			return fmt.Errorf("编译 sing-box 配置失败: %w", err)
		}
		if _, verr := validateSingBoxConfig(cfgBytes); verr != nil {
			return fmt.Errorf("校验 sing-box 配置失败: %w", verr)
		}
		prevSB, _ := os.ReadFile(singboxCfgPath)
		if string(prevSB) == string(cfgBytes) {
			return nil
		}
		if werr := atomicWriteFile(singboxCfgPath, cfgBytes, 0o600); werr != nil {
			return fmt.Errorf("写入 sing-box 配置失败: %w", werr)
		}
		// sing-box 无热重载 API：若距上次同步重启不足 3 分钟且并非手工切核，仅落盘不频繁硬重启踢断全屋长流
		if !lastSingBoxCFOptRestart.IsZero() && time.Since(lastSingBoxCFOptRestart) < 3*time.Minute {
			return nil
		}
		lastSingBoxCFOptRestart = time.Now()
		if out, rerr := exec.Command("systemctl", "restart", singboxSvcName).CombinedOutput(); rerr != nil || !waitProxyServiceReady(singboxSvcName, 20*time.Second) {
			if len(prevSB) > 0 {
				_ = atomicWriteFile(singboxCfgPath, prevSB, 0o600)
				_ = exec.Command("systemctl", "restart", singboxSvcName).Run()
			}
			return fmt.Errorf("重启 sing-box 或探活失败（已自动回滚）: %v (%s)", rerr, strings.TrimSpace(string(out)))
		}
	} else {
		reloadPayload, _ := json.Marshal(map[string]string{"path": *mihomoCfgPath})
		rb, rcode, rerr := mihomoReq("PUT", "/configs?force=true", reloadPayload)
		if rerr != nil || rcode < 200 || rcode >= 300 {
			return fmt.Errorf("Mihomo 重载配置失败 (HTTP %d): %v %s", rcode, rerr, strings.TrimSpace(string(rb)))
		}
	}
	return nil
}

func syncCFDirectDomainsFile(st DNSHostsOptState, hostsMap map[string][]string, hostsChanged bool) (bool, error) {
	directFile := filepath.Join(mosdnsRulesDir, "direct_domains.txt")
	rawBytes, _ := os.ReadFile(directFile)
	activeCFAutoDirect := map[string]bool{}
	activeManualDirect := map[string]bool{}
	legacyCFManaged := map[string]bool{}
	excl := buildLowerSet(st.CFExcluded)
	for _, ex := range st.CFExcluded {
		d := strings.ToLower(strings.TrimSpace(ex))
		if d != "" {
			legacyCFManaged[d] = true
		}
	}
	proxyForced := loadMosDNSRuleDomainSet(filepath.Join(mosdnsRulesDir, "proxy_domains.txt"))
	for _, h := range st.Hosts {
		dom := strings.ToLower(strings.TrimSpace(h.Domain))
		if h.Enabled && h.BypassProxy && dom != "" && isSafeHostsDomain(dom) && !proxyForced[dom] {
			activeManualDirect[dom] = true
		}
	}
	for _, cd := range st.CFDiscovered {
		dom := strings.ToLower(strings.TrimSpace(cd.Domain))
		if dom == "" || !isSafeHostsDomain(dom) {
			continue
		}
		legacyCFManaged[dom] = true
		// 仅允许通过直连 TLS/SNI 探活（RouteMode != "proxy"）且未排除的 CF 域名进入分层 cf-auto-direct
		if st.CFAutoBind && st.CFBypassProxy && len(st.CFRanked) > 0 && !excl[dom] && !proxyForced[dom] && !strings.EqualFold(strings.TrimSpace(cd.RouteMode), "proxy") {
			activeCFAutoDirect[dom] = true
		}
	}
	const cfChallengeDom = "challenges.cloudflare.com"
	if len(activeCFAutoDirect) > 0 && !excl[cfChallengeDom] && !proxyForced[cfChallengeDom] {
		activeCFAutoDirect[cfChallengeDom] = true
	}
	// 清空旧版写入 direct_domains.txt 的自动 CF 托管块（hosts.txt 已在 MosDNS 顶部返回优选 IP，
	// 不再把海外 CF 域名塞进 direct_domains.txt 查国内 DNS，彻底避免污染与绕过 AI/GFW 规则）
	next := replaceManagedTextBlock(string(rawBytes), mosdnsCFDirectBegin, mosdnsCFDirectEnd, nil)
	mosdnsChanged := next != string(rawBytes)
	if mosdnsChanged {
		if err := os.MkdirAll(filepath.Dir(directFile), 0o755); err != nil {
			return false, err
		}
		if err := atomicWriteFile(directFile, []byte(next), 0o644); err != nil {
			return false, err
		}
	}
	if err := syncCFDirectToProxyCustom(activeCFAutoDirect, activeManualDirect, legacyCFManaged, hostsMap, hostsChanged); err != nil {
		return mosdnsChanged, err
	}
	return mosdnsChanged, nil
}

type activeHostHit struct {
	Domain   string
	ClientIP string
}

func normalizeActiveClientIP(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	ip := net.ParseIP(s)
	if ip == nil || ip.IsLoopback() || ip.IsUnspecified() {
		return ""
	}
	return ip.String()
}

func collectRecentActiveHosts() []activeHostHit {
	raw, code, err := mihomoReq("GET", "/connections", nil)
	if err != nil || code != 200 || len(raw) == 0 {
		return nil
	}
	var parsed struct {
		Connections []struct {
			Metadata struct {
				Host      string `json:"host"`
				SniffHost string `json:"sniffHost"`
				SourceIP  string `json:"sourceIP"`
			} `json:"metadata"`
		} `json:"connections"`
	}
	if json.Unmarshal(raw, &parsed) != nil {
		return nil
	}
	idxMap := map[string]int{}
	var out []activeHostHit
	for _, c := range parsed.Connections {
		h := strings.ToLower(strings.TrimSpace(c.Metadata.Host))
		if h == "" {
			h = strings.ToLower(strings.TrimSpace(c.Metadata.SniffHost))
		}
		if h == "" || net.ParseIP(h) != nil || !strings.Contains(h, ".") || !isSafeHostsDomain(h) {
			continue
		}
		if strings.HasSuffix(h, ".local") || strings.HasSuffix(h, ".lan") || strings.HasSuffix(h, ".arpa") || h == "cloudflare.com" || (strings.HasSuffix(h, ".cloudflare.com") && h != "challenges.cloudflare.com") {
			continue
		}
		srcIP := normalizeActiveClientIP(c.Metadata.SourceIP)
		if pos, exists := idxMap[h]; exists {
			// Prefer IPv4 over IPv6 / empty when multiple connections exist for the same domain
			if srcIP != "" {
				cur := out[pos].ClientIP
				if cur == "" || (strings.Contains(cur, ":") && !strings.Contains(srcIP, ":")) {
					out[pos].ClientIP = srcIP
				}
			}
			continue
		}
		idxMap[h] = len(out)
		out = append(out, activeHostHit{Domain: h, ClientIP: srcIP})
	}
	return out
}

// lookupRealIPv4Trusted 通过本机代理 DoH（优先 cloudflare-dns / dns.google）获取无 GFW 污染的真实 A 记录；
// 严禁向国内明文 53 查询，彻底杜绝 api.telegram.org 等被墙域名因污染 IP 落入 CF 段而被误判。
func lookupRealIPv4Trusted(ctx context.Context, domain string) net.IP {
	queryDoH := func(endpoint string, useProxy bool) net.IP {
		tr := &http.Transport{
			DisableKeepAlives: true,
		}
		if useProxy {
			if pURL, err := url.Parse("http://127.0.0.1:7890"); err == nil {
				tr.Proxy = http.ProxyURL(pURL)
			}
		} else {
			physIface := detectPhysicalIface()
			tr.DialContext = newPhysicalDirectDialer(2200*time.Millisecond, physIface, "tcp").DialContext
		}
		client := &http.Client{Transport: tr, Timeout: 2500 * time.Millisecond}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?name="+url.QueryEscape(domain)+"&type=A", nil)
		if err != nil {
			return nil
		}
		req.Header.Set("Accept", "application/dns-json")
		resp, err := client.Do(req)
		if err != nil {
			return nil
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return nil
		}
		var parsed struct {
			Answer []struct {
				Type int    `json:"type"`
				Data string `json:"data"`
			} `json:"Answer"`
		}
		if json.NewDecoder(io.LimitReader(resp.Body, 32*1024)).Decode(&parsed) != nil {
			return nil
		}
		for _, ans := range parsed.Answer {
			if ans.Type == 1 {
				if ip := net.ParseIP(strings.TrimSpace(ans.Data)); ip != nil {
					if v4 := ip.To4(); v4 != nil && !isFakeIPAddr(v4.String()) {
						return v4
					}
				}
			}
		}
		return nil
	}
	if ip := queryDoH("https://cloudflare-dns.com/dns-query", true); ip != nil {
		return ip
	}
	if ip := queryDoH("https://dns.google/resolve", true); ip != nil {
		return ip
	}
	// 无代理时降级直连加密 DoH 1.1.1.1（绝不走明文 UDP 223.5.5.5:53）
	return queryDoH("https://1.1.1.1/dns-query", false)
}

// isCNDNSPoisonedForCF 在已确认境外 DoH 返回真 CF IP 的前提下，检查国内 DNS（223.5.5.5）是否返回了非 CF 投毒 IP
// （如 www.nodeseek.com 被 GFW 污染为 162.125.7.1）。若国内 DNS 查询失败或超时则返回 false，避免抖动误杀。
// classifyCNDNSForCF 分类国内 DNS 返回的 IPv4 结果：
//   - "cf": 含 Cloudflare IP（未被污染）
//   - "cn_geodns": 含公网中国大陆 IP（国内外双线分流/国内合法 CDN，非 GFW 污染）
//   - "poisoned": 仅含非 CF 且非国内公网 IP（如海外投毒 IP 或 127.0.0.1/0.0.0.0）
//   - "empty": 无有效 IPv4
func classifyCNDNSForCF(ips []net.IP, isChinaPublicIP func(net.IP) bool) string {
	hasValidV4 := false
	hasCNPublic := false
	for _, ip := range ips {
		if v4 := ip.To4(); v4 != nil {
			hasValidV4 = true
			if isCloudflareIP(v4) {
				return "cf"
			}
			if isAllowedHostsProbeIP(v4) && isChinaPublicIP != nil && isChinaPublicIP(v4) {
				hasCNPublic = true
			}
		}
	}
	if !hasValidV4 {
		return "empty"
	}
	if hasCNPublic {
		return "cn_geodns"
	}
	return "poisoned"
}

// isCNDNSPoisonedForCF 在已确认境外 DoH 返回真 CF IP 的前提下，检查国内 DNS（223.5.5.5）是否返回了非 CF 投毒 IP
// （如 www.nodeseek.com 被 GFW 污染为 157.240.x.x）。若国内返回中国大陆公网 CDN（GeoDNS 双线分流）或查询超时，
// 均返回 false，避免误杀正常双线站点或因瞬时抖动误杀。
func isCNDNSPoisonedForCF(ctx context.Context, domain string) bool {
	physIface := detectPhysicalIface()
	r := &net.Resolver{
		PreferGo: true,
		Dial: func(dctx context.Context, network, address string) (net.Conn, error) {
			return newPhysicalDirectDialer(1800*time.Millisecond, physIface, "udp4").DialContext(dctx, "udp4", "223.5.5.5:53")
		},
	}
	cctx, cancel := context.WithTimeout(ctx, 2200*time.Millisecond)
	defer cancel()
	ips, err := r.LookupIP(cctx, "ip4", domain)
	if err != nil || len(ips) == 0 {
		return false
	}
	return classifyCNDNSForCF(ips, func(v4 net.IP) bool {
		return isChinaOrPrivateIP(v4.String())
	}) == "poisoned"
}

func cfRegistrableRoot(host string) string {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "" {
		return ""
	}
	if u, err := url.Parse(h); err == nil && u.Hostname() != "" {
		h = strings.ToLower(u.Hostname())
	} else if parsedHost, _, err := net.SplitHostPort(h); err == nil {
		h = parsedHost
	}
	h = strings.TrimSuffix(h, ".")
	parts := strings.Split(h, ".")
	if len(parts) <= 2 {
		return h
	}
	last2 := parts[len(parts)-2] + "." + parts[len(parts)-1]
	switch last2 {
	case "com.cn", "net.cn", "org.cn", "gov.cn", "edu.cn",
		"com.tw", "org.tw", "net.tw", "edu.tw", "gov.tw",
		"com.hk", "org.hk", "net.hk",
		"co.uk", "org.uk", "ac.uk",
		"co.jp", "ne.jp", "or.jp",
		"com.au", "com.sg", "com.br",
		// 公共多租户托管后缀：每个 3 级子域属于独立租户，绝不能按 2 级根互相连坐
		"workers.dev", "pages.dev", "r2.dev",
		"github.io", "gitlab.io", "vercel.app", "netlify.app",
		"herokuapp.com", "appspot.com", "azurewebsites.net",
		"cloudfront.net", "amazonaws.com", "blogspot.com",
		"wordpress.com", "eu.org", "us.kg", "dpdns.org":
		if len(parts) >= 3 {
			return parts[len(parts)-3] + "." + last2
		}
	}
	return last2
}

func extractRedirectTargetRoot(baseDomain, loc string) string {
	loc = strings.TrimSpace(loc)
	if loc == "" {
		return ""
	}
	if strings.HasPrefix(loc, "/") {
		return cfRegistrableRoot(baseDomain)
	}
	u, err := url.Parse(loc)
	if err != nil || u.Hostname() == "" {
		return cfRegistrableRoot(baseDomain)
	}
	return cfRegistrableRoot(u.Hostname())
}

const cfProbeBrowserUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

// compareDirectVsProxyCF 对比物理直连与代理 HEAD 响应，自动识破源站地理锁区（如 cnbeta.com.tw 直连 302 跳 msn.com、代理 200），
// 同时避免把 CF 通用人机盾（cf-mitigated: challenge）或 PT/防爬站的异域反爬跳转（如代理 302 跳 google.com）误判为地区受限。
func compareDirectVsProxyCF(domain string, directCode int, directLoc string, directChallenge bool, proxyCode int, proxyLoc string) (string, string) {
	if proxyCode <= 0 {
		return "direct", "直连可达 · CF-Ray"
	}
	baseRoot := cfRegistrableRoot(domain)
	isRedirect := func(code int) bool {
		return code == 301 || code == 302 || code == 303 || code == 307 || code == 308
	}
	// 1. 直连返回异域重定向（跳转到另一个完全不同的主域名），但代理正常返回 200 或跳向本站/不同目标
	if isRedirect(directCode) {
		dirRoot := extractRedirectTargetRoot(domain, directLoc)
		if dirRoot != "" && dirRoot != baseRoot {
			prxRoot := ""
			if isRedirect(proxyCode) {
				prxRoot = extractRedirectTargetRoot(domain, proxyLoc)
			}
			if !isRedirect(proxyCode) || prxRoot != dirRoot {
				return "proxy", "锁区跳转 · 走代理"
			}
		}
	}
	// 2. 直连被拒/地理封锁（401/403/451）或瞬时限流/源站波动（429/5xx），而代理可真实正常访问（2xx 或同站 3xx）；
	//    排除 CF 通用人机盾（cf-mitigated: challenge）以及代理端本身被反爬踢往无关外站的 3xx。
	//    注意：429 / 5xx 属于可恢复的临时异常，标为「直连响应异常」以纳入后续自动复检且不触发同主域连坐。
	if (directCode == 401 || directCode == 403 || directCode == 429 || directCode == 451 || directCode >= 500) && !directChallenge {
		proxyHealthy := proxyCode >= 200 && proxyCode < 300
		if !proxyHealthy && isRedirect(proxyCode) {
			prxRoot := extractRedirectTargetRoot(domain, proxyLoc)
			proxyHealthy = (prxRoot == "" || prxRoot == baseRoot)
		}
		if proxyHealthy {
			if directCode == 429 || directCode >= 500 {
				return "proxy", fmt.Sprintf("直连响应异常(HTTP %d) · 走代理", directCode)
			}
			return "proxy", "地区受限 · 走代理"
		}
	}
	return "direct", "直连可达 · CF-Ray"
}

func probeCFProxyHead(ctx context.Context, domain string) (int, string) {
	pURL, err := url.Parse("http://127.0.0.1:7890")
	if err != nil {
		return 0, ""
	}
	tr := &http.Transport{
		Proxy:             http.ProxyURL(pURL),
		DisableKeepAlives: true,
	}
	client := &http.Client{
		Transport: tr,
		Timeout:   3 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, "https://"+domain+"/", nil)
	if err != nil {
		return 0, ""
	}
	req.Header.Set("User-Agent", cfProbeBrowserUA)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,*/*;q=0.8")
	resp, err := client.Do(req)
	if err != nil {
		return 0, ""
	}
	defer resp.Body.Close()
	return resp.StatusCode, strings.TrimSpace(resp.Header.Get("Location"))
}

// probeCFDirectReachable 强制从物理网卡直连（不走代理）向 CF 优选边缘 IP 发起带真实 SNI 的 TLS 握手与 HEAD 探测，
// 并叠加「国内 DNS 污染一票否决」与「直连 vs 代理双端响应对照」，精准识别被墙站与地理锁区站。
func probeCFDirectReachable(ctx context.Context, domain string, cfIPs ...string) (string, string) {
	if isCNDNSPoisonedForCF(ctx, domain) {
		return "proxy", "DNS被污染 · 走代理"
	}
	var targets []string
	for _, raw := range cfIPs {
		ip := strings.TrimSpace(raw)
		if ip != "" {
			targets = append(targets, ip)
		}
	}
	if len(targets) == 0 {
		return "proxy", "缺少CF优选IP · 走代理"
	}
	physIface := detectPhysicalIface()
	lastReason := "直连超时/受阻 · 走代理"
	for _, targetIP := range targets {
		pctx, cancel := context.WithTimeout(ctx, 4*time.Second)
		dialer := newPhysicalDirectDialer(3*time.Second, physIface, "tcp")
		rawConn, err := dialer.DialContext(pctx, "tcp", net.JoinHostPort(targetIP, "443"))
		if err != nil {
			cancel()
			lastReason = "直连超时/受阻 · 走代理"
			continue
		}
		_ = rawConn.SetDeadline(time.Now().Add(3500 * time.Millisecond))

		tlsConn := tls.Client(rawConn, &tls.Config{
			ServerName:         domain,
			NextProtos:         []string{"http/1.1"},
			InsecureSkipVerify: false,
			MinVersion:         tls.VersionTLS12,
		})
		if err := tlsConn.HandshakeContext(pctx); err != nil {
			_ = rawConn.Close()
			cancel()
			var netErr net.Error
			if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()) {
				lastReason = "TLS握手超时 · 走代理"
			} else {
				lastReason = "SNI受阻/证书不符 · 走代理"
			}
			continue
		}
		reqStr := fmt.Sprintf("HEAD / HTTP/1.1\r\nHost: %s\r\nUser-Agent: %s\r\nAccept: text/html,application/xhtml+xml,*/*;q=0.8\r\nConnection: close\r\n\r\n", domain, cfProbeBrowserUA)
		if _, err := tlsConn.Write([]byte(reqStr)); err != nil {
			_ = tlsConn.Close()
			cancel()
			lastReason = "SNI重置 · 走代理"
			continue
		}
		resp, err := http.ReadResponse(bufio.NewReader(io.LimitReader(tlsConn, 8192)), nil)
		_ = tlsConn.Close()
		cancel()
		if err != nil {
			lastReason = "直连响应异常 · 走代理"
			continue
		}
		_ = resp.Body.Close()
		cfRay := strings.TrimSpace(resp.Header.Get("CF-Ray"))
		srv := strings.ToLower(strings.TrimSpace(resp.Header.Get("Server")))
		if cfRay != "" || strings.Contains(srv, "cloudflare") {
			if isCFHeadLikelyEdgeRestricted(resp) {
				lastReason = "边缘IP受限(1034) · 走代理"
				continue
			}
			directCode := resp.StatusCode
			directLoc := strings.TrimSpace(resp.Header.Get("Location"))
			directChallenge := strings.EqualFold(strings.TrimSpace(resp.Header.Get("CF-Mitigated")), "challenge")
			prxCtx, prxCancel := context.WithTimeout(ctx, 3200*time.Millisecond)
			proxyCode, proxyLoc := probeCFProxyHead(prxCtx, domain)
			prxCancel()
			return compareDirectVsProxyCF(domain, directCode, directLoc, directChallenge, proxyCode, proxyLoc)
		}
		lastReason = "非CF边缘 · 走代理"
	}
	return "proxy", lastReason
}

// applyCFParentDomainCohesion 同主域联动避险：
// 若同一主域名下已有子域被实锤为硬封锁/锁区（DNS被污染 / 锁区跳转 / 地区受限），
// 则自动把同主域下其他未手工覆盖的子域一并标为 proxy，防止主站走代理而 API/图床走直连导致掉登录或狂弹盾。
func applyCFParentDomainCohesion(st *DNSHostsOptState) bool {
	blockedRoots := map[string]bool{}
	for _, cd := range st.CFDiscovered {
		if strings.EqualFold(strings.TrimSpace(cd.RouteMode), "proxy") {
			reason := strings.TrimSpace(cd.RouteReason)
			if strings.Contains(reason, "DNS被污染") || strings.Contains(reason, "锁区跳转") || strings.Contains(reason, "地区受限") {
				if root := cfRegistrableRoot(cd.Domain); root != "" {
					blockedRoots[root] = true
				}
			}
		}
	}
	changed := false
	for i := range st.CFDiscovered {
		cd := &st.CFDiscovered[i]
		root := cfRegistrableRoot(cd.Domain)
		if strings.EqualFold(strings.TrimSpace(cd.RouteMode), "proxy") {
			// 若原受限子域已恢复或移出，自动释放同主域曾被连坐的子域以触发下轮复检
			if strings.Contains(cd.RouteReason, "主域受限联动") && (root == "" || !blockedRoots[root]) {
				cd.RouteMode = ""
				cd.RouteReason = ""
				changed = true
			}
			continue
		}
		if strings.Contains(cd.RouteReason, "手工强制直连") || strings.Contains(cd.RouteReason, "手工恢复优选") {
			continue
		}
		if root != "" && blockedRoots[root] {
			cd.RouteMode = "proxy"
			cd.RouteReason = "主域受限联动 · 走代理"
			changed = true
		}
	}
	return changed
}

// pruneStaleCFDiscovered 自动淘汰超过 30 天未访问的冷门自动发现记录，保持 hosts.txt 与 cf-auto-direct 精简。
func pruneStaleCFDiscovered(st *DNSHostsOptState, now time.Time) bool {
	if len(st.CFDiscovered) == 0 {
		return false
	}
	cutoff := now.Add(-30 * 24 * time.Hour)
	var kept []CFDiscoveredDomain
	pruned := false
	for _, cd := range st.CFDiscovered {
		ts := strings.TrimSpace(cd.LastSeen)
		if ts == "" {
			ts = strings.TrimSpace(cd.FirstSeen)
		}
		if parsed, err := time.ParseInLocation("2006-01-02 15:04:05", ts, time.Local); err == nil && parsed.Before(cutoff) {
			pruned = true
			continue
		}
		kept = append(kept, cd)
	}
	if pruned {
		st.CFDiscovered = kept
	}
	return pruned
}

func scanAndBindCFDomains(st *DNSHostsOptState) (int, int) {
	candidates := collectRecentActiveHosts()
	excl := buildLowerSet(st.CFExcluded)
	proxyForced := loadMosDNSRuleDomainSet(filepath.Join(mosdnsRulesDir, "proxy_domains.txt"))
	existing := map[string]int{}
	for i, cd := range st.CFDiscovered {
		existing[strings.ToLower(strings.TrimSpace(cd.Domain))] = i
	}
	bestIPs := selectBestCFBindingIPs(st.CFRanked, st.CFFamily)
	bestCF := strings.Join(bestIPs, " / ")
	var probeEdgeIPs []string
	for _, ipStr := range bestIPs {
		if p := net.ParseIP(ipStr); p != nil && p.To4() != nil {
			probeEdgeIPs = append(probeEdgeIPs, p.String())
		}
	}
	if len(probeEdgeIPs) == 0 && len(bestIPs) > 0 {
		probeEdgeIPs = append(probeEdgeIPs, bestIPs[0])
	}
	now := time.Now().Format("2006-01-02 15:04:05")
	added := 0

	// 1. 复检历史未探活或因瞬时超时抖动判为 proxy 的记录（自动清除被 GFW 污染误抓的非 CF 域名）
	var toRecheck []int
	for i, cd := range st.CFDiscovered {
		mode := strings.TrimSpace(cd.RouteMode)
		reason := strings.TrimSpace(cd.RouteReason)
		isTransientFail := mode == "proxy" && (strings.Contains(reason, "超时") || strings.Contains(reason, "响应异常"))
		if mode == "" || isTransientFail {
			toRecheck = append(toRecheck, i)
			if len(toRecheck) >= 80 {
				break
			}
		}
	}
	if len(toRecheck) > 0 {
		type recheckRes struct {
			idx       int
			isCF      bool
			origIP    string
			routeMode string
			reason    string
		}
		var rmu sync.Mutex
		var rres []recheckRes
		rsem := make(chan struct{}, 8)
		var rwg sync.WaitGroup
		for _, idx := range toRecheck {
			dom := strings.ToLower(strings.TrimSpace(st.CFDiscovered[idx].Domain))
			if dom == "" {
				continue
			}
			rwg.Add(1)
			go func(i int, d string) {
				defer rwg.Done()
				rsem <- struct{}{}
				defer func() { <-rsem }()
				dnsCtx, dnsCancel := context.WithTimeout(context.Background(), 4*time.Second)
				ip := lookupRealIPv4Trusted(dnsCtx, d)
				dnsCancel()
				if ip == nil || !isCloudflareIP(ip) {
					rmu.Lock()
					rres = append(rres, recheckRes{idx: i, isCF: false})
					rmu.Unlock()
					return
				}
				edges := append([]string{}, probeEdgeIPs...)
				if len(edges) == 0 {
					edges = []string{ip.String()}
				}
				probeCtx, probeCancel := context.WithTimeout(context.Background(), 8*time.Second)
				mode, reason := probeCFDirectReachable(probeCtx, d, edges...)
				probeCancel()
				rmu.Lock()
				rres = append(rres, recheckRes{idx: i, isCF: true, origIP: ip.String(), routeMode: mode, reason: reason})
				rmu.Unlock()
			}(idx, dom)
		}
		rwg.Wait()
		dropSet := map[int]bool{}
		for _, r := range rres {
			if !r.isCF {
				dropSet[r.idx] = true
				added++ // 触发持久化与规则清理
			} else {
				st.CFDiscovered[r.idx].OrigIP = r.origIP
				st.CFDiscovered[r.idx].RouteMode = r.routeMode
				st.CFDiscovered[r.idx].RouteReason = r.reason
				added++
			}
		}
		if len(dropSet) > 0 {
			var cleaned []CFDiscoveredDomain
			for i, cd := range st.CFDiscovered {
				if !dropSet[i] {
					cleaned = append(cleaned, cd)
				}
			}
			st.CFDiscovered = cleaned
			existing = map[string]int{}
			for i, cd := range st.CFDiscovered {
				existing[strings.ToLower(strings.TrimSpace(cd.Domain))] = i
			}
		}
	}

	// 2. 扫描新活跃连接域名（走境外可信 DoH + 物理直连 TLS/SNI 探活）
	var toProbe []activeHostHit
	for _, item := range candidates {
		h := item.Domain
		if excl[h] || proxyForced[h] {
			continue
		}
		if idx, ok := existing[h]; ok {
			st.CFDiscovered[idx].LastSeen = now
			if item.ClientIP != "" {
				st.CFDiscovered[idx].ClientIP = item.ClientIP
			}
			if bestCF != "" {
				st.CFDiscovered[idx].BoundIP = bestCF
			}
			continue
		}
		toProbe = append(toProbe, item)
		if len(toProbe) >= 30 {
			break
		}
	}
	type hit struct {
		dom       string
		clientIP  string
		ip        string
		routeMode string
		reason    string
	}
	var mu sync.Mutex
	var hits []hit
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for _, cand := range toProbe {
		wg.Add(1)
		go func(c activeHostHit) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			dnsCtx, dnsCancel := context.WithTimeout(context.Background(), 4*time.Second)
			ip := lookupRealIPv4Trusted(dnsCtx, c.Domain)
			dnsCancel()
			if ip != nil && isCloudflareIP(ip) {
				edges := append([]string{}, probeEdgeIPs...)
				if len(edges) == 0 {
					edges = []string{ip.String()}
				}
				probeCtx, probeCancel := context.WithTimeout(context.Background(), 8*time.Second)
				mode, reason := probeCFDirectReachable(probeCtx, c.Domain, edges...)
				probeCancel()
				mu.Lock()
				hits = append(hits, hit{dom: c.Domain, clientIP: c.ClientIP, ip: ip.String(), routeMode: mode, reason: reason})
				mu.Unlock()
			}
		}(cand)
	}
	wg.Wait()

	for _, h := range hits {
		st.CFDiscovered = append(st.CFDiscovered, CFDiscoveredDomain{
			Domain:      h.dom,
			ClientIP:    h.clientIP,
			OrigIP:      h.ip,
			BoundIP:     bestCF,
			RouteMode:   h.routeMode,
			RouteReason: h.reason,
			FirstSeen:   now,
			LastSeen:    now,
		})
		added++
	}
	// Refresh bound IP for all discovered entries, apply same-root cohesion, prune >30d stale entries & cap at 200
	if applyCFParentDomainCohesion(st) {
		added++
	}
	if pruneStaleCFDiscovered(st, time.Now()) {
		added++
	}
	if bestCF != "" {
		for i := range st.CFDiscovered {
			st.CFDiscovered[i].BoundIP = bestCF
		}
	}
	if len(st.CFDiscovered) > 200 {
		st.CFDiscovered = st.CFDiscovered[len(st.CFDiscovered)-200:]
	}
	st.CFScanLastAt = now
	return added, len(st.CFDiscovered)
}

func isSafeHostsDomain(dom string) bool {
	if dom == "" || len(dom) > 253 || hasUnsafeLineChars(dom) {
		return false
	}
	for i := 0; i < len(dom); i++ {
		c := dom[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '-' || c == '_'
		if !ok {
			return false
		}
	}
	return true
}

var cgnatNet = func() *net.IPNet {
	_, n, _ := net.ParseCIDR("100.64.0.0/10")
	return n
}()

func isAllowedHostsProbeIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
		return false
	}
	if cgnatNet != nil && cgnatNet.Contains(ip) {
		return false
	}
	return true
}

func isAllowedHostsProbePort(port int) bool {
	return port == 0 || port == 80 || port == 443 || port == 8080 || port == 8443
}

func syncCFDiscoveredBoundIP(st *DNSHostsOptState) {
	bestIPs := selectBestCFBindingIPs(st.CFRanked, st.CFFamily)
	if len(bestIPs) == 0 {
		return
	}
	bound := strings.Join(bestIPs, " / ")
	for i := range st.CFDiscovered {
		st.CFDiscovered[i].BoundIP = bound
	}
}

func startDNSHostsOptScheduler() {
	go func() {
		ticker := time.NewTicker(30 * time.Minute)
		defer ticker.Stop()
		var lastAutoRun time.Time
		for range ticker.C {
			st := loadDNSHostsOptState()
			if !st.CFEnabled && len(st.Hosts) == 0 {
				continue
			}
			interval := time.Duration(st.CFIntervalHours) * time.Hour
			if interval < time.Hour {
				interval = 24 * time.Hour
			}
			if !lastAutoRun.IsZero() && time.Since(lastAutoRun) < interval {
				continue
			}
			lastAutoRun = time.Now()
			var newRanked []CFOptRankedIP
			if st.CFEnabled {
				newRanked = runCloudflareIPOptimization(st.CFFamily, st.CFCandidateCIDR, st.CFRanked...)
			}
			// 写回前在互斥锁内重读最新磁盘状态，仅合并测速结果，绝不覆盖并发期间用户编辑的规则与排除名单
			dnsHostsOptMu.Lock()
			latest := loadDNSHostsOptState()
			if len(newRanked) > 0 {
				latest.CFRanked = newRanked
				latest.CFLastRunAt = time.Now().Format("2006-01-02 15:04:05")
				syncCFDiscoveredBoundIP(&latest)
			}
			probeAndRankHostsEntries(&latest)
			_ = saveDNSHostsOptState(latest)
			_ = syncOptimizedHostsToMosDNS(latest)
			dnsHostsOptMu.Unlock()
		}
	}()
	// Dynamic CF CDN discovery loop (configurable interval in seconds) & 5-minute Top 1 edge IP health-check
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		var lastScan time.Time
		var lastHealth time.Time
		for range ticker.C {
			st := loadDNSHostsOptState()
			if !st.CFAutoBind && !st.CFEnabled {
				continue
			}
			now := time.Now()
			rankedUpdated := false
			scanUpdated := false

			// Health-check current Top 1 CF edge IP every 5 minutes; if unreachable, failover to Top 2/3 or re-optimize
			if lastHealth.IsZero() || now.Sub(lastHealth) >= 5*time.Minute {
				lastHealth = now
				if len(st.CFRanked) == 0 {
					ranked := runCloudflareIPOptimization(st.CFFamily, st.CFCandidateCIDR, st.CFRanked...)
					if len(ranked) > 0 {
						st.CFRanked = ranked
						st.CFLastRunAt = now.Format("2006-01-02 15:04:05")
						syncCFDiscoveredBoundIP(&st)
						rankedUpdated = true
					}
				} else {
					physIface := detectPhysicalIface()
					// 对齐 selectBestCFBindingIPs 的实际绑定集（覆盖 ipv4 / ipv6 / dual），逐个校验延迟与防 1034
					boundIPs := selectBestCFBindingIPs(st.CFRanked, st.CFFamily)
					boundSet := map[string]bool{}
					for _, bip := range boundIPs {
						boundSet[bip] = true
					}
					needReopt := false
					for _, bip := range boundIPs {
						if isCFEdgeHealthy(bip, physIface) {
							continue
						}
						time.Sleep(1500 * time.Millisecond)
						if isCFEdgeHealthy(bip, physIface) {
							continue
						}
						// 在 CFRanked 中找到该失效绑定 IP 的槽位，优先用同协议栈未绑定的健康候选热切替换
						slot := -1
						for i, r := range st.CFRanked {
							if strings.TrimSpace(r.IP) == bip {
								slot = i
								break
							}
						}
						promoted := false
						if slot >= 0 {
							targetFam := st.CFRanked[slot].Family
							for idx := range st.CFRanked {
								candIP := strings.TrimSpace(st.CFRanked[idx].IP)
								if idx == slot || boundSet[candIP] || st.CFRanked[idx].Family != targetFam {
									continue
								}
								if isCFEdgeHealthy(candIP, physIface) {
									st.CFRanked[slot], st.CFRanked[idx] = st.CFRanked[idx], st.CFRanked[slot]
									boundSet[candIP] = true
									st.CFLastRunAt = now.Format("2006-01-02 15:04:05")
									syncCFDiscoveredBoundIP(&st)
									rankedUpdated = true
									promoted = true
									break
								}
							}
						}
						if !promoted {
							needReopt = true
							break
						}
					}
					if needReopt {
						ranked := runCloudflareIPOptimization(st.CFFamily, st.CFCandidateCIDR, st.CFRanked...)
						if len(ranked) > 0 {
							st.CFRanked = ranked
							st.CFLastRunAt = now.Format("2006-01-02 15:04:05")
							syncCFDiscoveredBoundIP(&st)
							rankedUpdated = true
						}
					}
				}
			}

			if st.CFAutoBind {
				scanSec := st.CFScanIntervalSec
				if scanSec < 10 {
					scanSec = 300
				} else if scanSec > 86400 {
					scanSec = 86400
				}
				if lastScan.IsZero() || now.Sub(lastScan) >= time.Duration(scanSec)*time.Second {
					lastScan = now
					added, _ := scanAndBindCFDomains(&st)
					if added > 0 {
						scanUpdated = true
					}
				}
			}

			if rankedUpdated || scanUpdated {
				dnsHostsOptMu.Lock()
				latest := loadDNSHostsOptState()
				if rankedUpdated {
					latest.CFRanked = st.CFRanked
					latest.CFLastRunAt = st.CFLastRunAt
					syncCFDiscoveredBoundIP(&latest)
					probeAndRankHostsEntries(&latest)
				}
				if scanUpdated {
					// 保留用户在扫描窗口期内刚刚手工设置的「手工强制直连」标记
					manualDirect := map[string]CFDiscoveredDomain{}
					for _, cur := range latest.CFDiscovered {
						if strings.Contains(cur.RouteReason, "手工强制直连") {
							manualDirect[strings.ToLower(strings.TrimSpace(cur.Domain))] = cur
						}
					}
					for i := range st.CFDiscovered {
						dom := strings.ToLower(strings.TrimSpace(st.CFDiscovered[i].Domain))
						if md, ok := manualDirect[dom]; ok {
							st.CFDiscovered[i].RouteMode = md.RouteMode
							st.CFDiscovered[i].RouteReason = md.RouteReason
						}
					}
					latest.CFDiscovered = st.CFDiscovered
					latest.CFScanLastAt = st.CFScanLastAt
				}
				_ = saveDNSHostsOptState(latest)
				_ = syncOptimizedHostsToMosDNS(latest)
				dnsHostsOptMu.Unlock()
			}
		}
	}()
}

func handleDNSHostsOptAPI(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	switch {
	case p == "/api/mam/dns/hosts-opt" && r.Method == http.MethodGet:
		st := loadDNSHostsOptState()
		writeJSON(w, 200, map[string]any{"ok": true, "state": st, "revision": stateRevision(st)})

	case p == "/api/mam/dns/hosts-opt" && (r.Method == http.MethodPut || r.Method == http.MethodPost):
		var payload struct {
			DNSHostsOptState
			BaseRevision string `json:"base_revision"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 256*1024)).Decode(&payload); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "JSON 无效"})
			return
		}
		incoming := payload.DNSHostsOptState
		for i := range incoming.Hosts {
			dom := strings.TrimSpace(incoming.Hosts[i].Domain)
			if dom != "" && !isSafeHostsDomain(dom) {
				writeJSON(w, 400, map[string]any{"ok": false, "error": "Hosts 域名格式非法或包含控制/空白/注释字符"})
				return
			}
			if !isAllowedHostsProbePort(incoming.Hosts[i].ProbePort) {
				writeJSON(w, 400, map[string]any{"ok": false, "error": "探测端口仅支持 80 / 443 / 8080 / 8443"})
				return
			}
			for _, ipStr := range incoming.Hosts[i].RankedIPs {
				if strings.TrimSpace(ipStr) != "" {
					ip := net.ParseIP(strings.TrimSpace(ipStr))
					if !isAllowedHostsProbeIP(ip) {
						writeJSON(w, 400, map[string]any{"ok": false, "error": "RankedIPs 仅允许公网单播 IP 地址"})
						return
					}
				}
			}
			for _, ipStr := range incoming.Hosts[i].Candidates {
				if strings.TrimSpace(ipStr) != "" {
					ip := net.ParseIP(strings.TrimSpace(ipStr))
					if !isAllowedHostsProbeIP(ip) {
						writeJSON(w, 400, map[string]any{"ok": false, "error": "候选列表仅允许公网单播 IP 地址"})
						return
					}
				}
			}
		}
		for _, cidr := range incoming.CFCandidateCIDR {
			ip, ipNet, err := net.ParseCIDR(strings.TrimSpace(cidr))
			if err != nil || ipNet == nil || !isAllowedHostsProbeIP(ip) {
				writeJSON(w, 400, map[string]any{"ok": false, "error": "CF 候选 CIDR 必须为合法公网网段"})
				return
			}
		}
		dnsHostsOptMu.Lock()
		prev := loadDNSHostsOptState()
		if staleStateRevision(prev, payload.BaseRevision) {
			dnsHostsOptMu.Unlock()
			writeJSON(w, 409, map[string]any{"ok": false, "code": "revision_conflict", "error": "Hosts 优选配置已被其他页面修改，请刷新后重试"})
			return
		}
		// Always preserve server-computed CFRanked and CFLastRunAt; ignore client-supplied values
		incoming.CFRanked = prev.CFRanked
		incoming.CFLastRunAt = prev.CFLastRunAt
		incoming.CFScanLastAt = prev.CFScanLastAt
		if incoming.CFDiscovered == nil {
			incoming.CFDiscovered = prev.CFDiscovered
		}
		if incoming.CFExcluded == nil {
			incoming.CFExcluded = prev.CFExcluded
		}
		// Sanitize excluded & discovered domain lists
		var cleanExcl []string
		for _, d := range incoming.CFExcluded {
			d = strings.ToLower(strings.TrimSpace(d))
			if d != "" && isSafeHostsDomain(d) {
				cleanExcl = append(cleanExcl, d)
			}
		}
		incoming.CFExcluded = cleanExcl
		if len(incoming.CFCandidateCIDR) == 0 {
			incoming.CFCandidateCIDR = prev.CFCandidateCIDR
		}
		probeAndRankHostsEntries(&incoming)
		err := saveDNSHostsOptState(incoming)
		if err == nil {
			err = syncOptimizedHostsToMosDNS(incoming)
		}
		saved := loadDNSHostsOptState()
		dnsHostsOptMu.Unlock()
		if err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "state": saved, "revision": stateRevision(saved)})

	case p == "/api/mam/dns/hosts-opt/probe" && r.Method == http.MethodPost:
		dnsHostsOptMu.Lock()
		st := loadDNSHostsOptState()
		probeAndRankHostsEntries(&st)
		_ = saveDNSHostsOptState(st)
		_ = syncOptimizedHostsToMosDNS(st)
		dnsHostsOptMu.Unlock()
		writeJSON(w, 200, map[string]any{"ok": true, "state": st})

	case p == "/api/mam/dns/cfopt/run" && r.Method == http.MethodPost:
		var body struct {
			Family string `json:"family"`
		}
		_ = json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&body)
		st := loadDNSHostsOptState()
		if body.Family != "" {
			st.CFFamily = body.Family
		}
		ranked := runCloudflareIPOptimization(st.CFFamily, st.CFCandidateCIDR, st.CFRanked...)
		dnsHostsOptMu.Lock()
		st = loadDNSHostsOptState()
		if body.Family != "" {
			st.CFFamily = body.Family
		}
		if len(ranked) > 0 {
			st.CFRanked = ranked
			st.CFLastRunAt = time.Now().Format("2006-01-02 15:04:05")
			syncCFDiscoveredBoundIP(&st)
		}
		probeAndRankHostsEntries(&st)
		_ = saveDNSHostsOptState(st)
		_ = syncOptimizedHostsToMosDNS(st)
		dnsHostsOptMu.Unlock()
		writeJSON(w, 200, map[string]any{"ok": true, "ranked": ranked, "state": st})

	case p == "/api/mam/dns/cfopt/scan" && r.Method == http.MethodPost:
		st := loadDNSHostsOptState()
		if len(st.CFRanked) == 0 {
			ranked := runCloudflareIPOptimization(st.CFFamily, st.CFCandidateCIDR, st.CFRanked...)
			if len(ranked) > 0 {
				st.CFRanked = ranked
				st.CFLastRunAt = time.Now().Format("2006-01-02 15:04:05")
			}
		}
		added, total := scanAndBindCFDomains(&st)
		// 写回前在互斥锁内重读最新磁盘状态，仅合并扫描结果，绝不覆盖并发期间用户修改的 Hosts / CFExcluded / 开关
		dnsHostsOptMu.Lock()
		latest := loadDNSHostsOptState()
		if len(latest.CFRanked) == 0 && len(st.CFRanked) > 0 {
			latest.CFRanked = st.CFRanked
			latest.CFLastRunAt = st.CFLastRunAt
		}
		latest.CFDiscovered = st.CFDiscovered
		latest.CFScanLastAt = st.CFScanLastAt
		_ = saveDNSHostsOptState(latest)
		err := syncOptimizedHostsToMosDNS(latest)
		dnsHostsOptMu.Unlock()
		if err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "added": added, "total": total, "state": latest})

	case p == "/api/mam/dns/cfopt/recheck" && r.Method == http.MethodPost:
		var body struct {
			Domain string `json:"domain"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 8*1024)).Decode(&body); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "JSON 无效"})
			return
		}
		dom := strings.ToLower(strings.TrimSpace(body.Domain))
		if dom == "" || !isSafeHostsDomain(dom) {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "域名格式无效"})
			return
		}
		st := loadDNSHostsOptState()
		bestIPs := selectBestCFBindingIPs(st.CFRanked, st.CFFamily)
		var probeEdges []string
		for _, ipStr := range bestIPs {
			if parsed := net.ParseIP(ipStr); parsed != nil && parsed.To4() != nil {
				probeEdges = append(probeEdges, parsed.String())
			}
		}
		dnsCtx, dnsCancel := context.WithTimeout(context.Background(), 4*time.Second)
		ip := lookupRealIPv4Trusted(dnsCtx, dom)
		dnsCancel()
		if ip == nil || !isCloudflareIP(ip) {
			// 非 CF 站点，直接从列表中移除并同步
			dnsHostsOptMu.Lock()
			latest := loadDNSHostsOptState()
			var kept []CFDiscoveredDomain
			for _, cd := range latest.CFDiscovered {
				if strings.ToLower(strings.TrimSpace(cd.Domain)) != dom {
					kept = append(kept, cd)
				}
			}
			latest.CFDiscovered = kept
			_ = saveDNSHostsOptState(latest)
			_ = syncOptimizedHostsToMosDNS(latest)
			dnsHostsOptMu.Unlock()
			writeJSON(w, 200, map[string]any{"ok": true, "removed": true, "reason": "非 Cloudflare IP，已自动移出", "state": latest})
			return
		}
		if len(probeEdges) == 0 {
			probeEdges = []string{ip.String()}
		}
		probeCtx, probeCancel := context.WithTimeout(context.Background(), 8*time.Second)
		mode, reason := probeCFDirectReachable(probeCtx, dom, probeEdges...)
		probeCancel()
		dnsHostsOptMu.Lock()
		latest := loadDNSHostsOptState()
		for i := range latest.CFDiscovered {
			if strings.ToLower(strings.TrimSpace(latest.CFDiscovered[i].Domain)) == dom {
				latest.CFDiscovered[i].OrigIP = ip.String()
				latest.CFDiscovered[i].RouteMode = mode
				latest.CFDiscovered[i].RouteReason = reason
				latest.CFDiscovered[i].LastSeen = time.Now().Format("2006-01-02 15:04:05")
				break
			}
		}
		_ = applyCFParentDomainCohesion(&latest)
		_ = saveDNSHostsOptState(latest)
		err := syncOptimizedHostsToMosDNS(latest)
		dnsHostsOptMu.Unlock()
		if err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "domain": dom, "route_mode": mode, "route_reason": reason, "state": latest})

	default:
		writeJSON(w, 404, map[string]any{"ok": false, "error": "unknown hosts-opt endpoint"})
	}
}
