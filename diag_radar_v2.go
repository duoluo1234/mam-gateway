package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// ============================================================================
// 分流雷达 2.0 后端（参考 1ms.dog / yt1988 开源设计，全免 API Key）
//   1. GET /api/mam/diag/egress-lens  — 出口照妖镜（多业务真实出口归组 + IPv4/IPv6 双栈核验）
//   2. GET /api/mam/diag/ip-quality   — 出口 IP 纯净度体检（RDAP 原生/广播 + ASN + Shodan InternetDB + DNSBL）
// ============================================================================

type lensProbeItem struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Category  string `json:"category"` // "direct" | "proxy" | "ai" | "dualstack"
	Stack     string `json:"stack"`    // "v4" | "v6" | "auto"
	OK        bool   `json:"ok"`
	IP        string `json:"ip"`
	Loc       string `json:"loc"`
	Colo      string `json:"colo,omitempty"`
	LatencyMs int64  `json:"latency_ms"`
	Error     string `json:"error,omitempty"`
}

type lensExitGroup struct {
	Key        string   `json:"key"`
	Label      string   `json:"label"`     // "直连出口" | "代理出口 1" ...
	Kind       string   `json:"kind"`      // "direct" | "proxy"
	IP         string   `json:"ip"`
	Stack      string   `json:"stack"`     // "v4" | "v6"
	Loc        string   `json:"loc"`
	Colo       string   `json:"colo,omitempty"`
	Services   []string `json:"services"`
	ServiceIDs []string `json:"service_ids"`
	AvgMs      int64    `json:"avg_ms"`
}

type dualStackSummary struct {
	CNv4OK    bool   `json:"cn_v4_ok"`
	CNv4IP    string `json:"cn_v4_ip"`
	CNv4Ms    int64  `json:"cn_v4_ms"`
	CNv6OK    bool   `json:"cn_v6_ok"`
	CNv6IP    string `json:"cn_v6_ip"`
	CNv6Ms    int64  `json:"cn_v6_ms"`
	ProxyV4OK bool   `json:"proxy_v4_ok"`
	ProxyV4IP string `json:"proxy_v4_ip"`
	ProxyV4Ms int64  `json:"proxy_v4_ms"`
	ProxyV6OK bool   `json:"proxy_v6_ok"`
	ProxyV6IP string `json:"proxy_v6_ip"`
	ProxyV6Ms int64  `json:"proxy_v6_ms"`
	IPv6Leak  bool   `json:"ipv6_leak"`
	Score     int    `json:"score"` // 0-10
	Summary   string `json:"summary"`
}

func isVirtualIfaceName(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	return n == "" || n == "lo" ||
		strings.HasPrefix(n, "tun") || strings.HasPrefix(n, "utun") || strings.HasPrefix(n, "mihomo") ||
		strings.HasPrefix(n, "sing") || strings.HasPrefix(n, "wg") || strings.HasPrefix(n, "docker") ||
		strings.HasPrefix(n, "veth") || strings.HasPrefix(n, "br-") || strings.HasPrefix(n, "tailscale") ||
		strings.HasPrefix(n, "easytier")
}

func detectPhysicalIface() string {
	// 1. Prefer the actual IPv4 default-route physical interface
	if out, err := exec.Command("ip", "-4", "route", "show", "default").Output(); err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			fields := strings.Fields(line)
			for i := 0; i < len(fields)-1; i++ {
				if fields[i] == "dev" && !isVirtualIfaceName(fields[i+1]) {
					return fields[i+1]
				}
			}
		}
	}
	// 2. Fallback: first UP non-virtual IPv4 interface
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		if isVirtualIfaceName(ifc.Name) {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil && !ipn.IP.IsLoopback() {
				return ifc.Name
			}
		}
	}
	return ""
}

func newStackHTTPClient(network string, useProxy bool, timeout time.Duration) *http.Client {
	physIface := ""
	if !useProxy {
		physIface = detectPhysicalIface()
	}
	tr := &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
			d := &net.Dialer{
				Timeout: timeout,
				Control: bindSocketToIface(physIface),
			}
			if !useProxy && network == "tcp4" {
				if physIP := net.ParseIP(detectPhysicalIPv4()); physIP != nil {
					d.LocalAddr = &net.TCPAddr{IP: physIP}
				}
			}
			return d.DialContext(ctx, network, addr)
		},
	}
	if useProxy {
		if pu, err := url.Parse("http://127.0.0.1:7890"); err == nil {
			tr.Proxy = http.ProxyURL(pu)
			tr.DialContext = (&net.Dialer{Timeout: timeout}).DialContext
		}
	}
	return &http.Client{Timeout: timeout, Transport: tr}
}

func probePlainIP(cli *http.Client, targetURL string) (ip string, ms int64, err error) {
	code, _, body, lat, ferr := fetchWithUA(cli, targetURL)
	if ferr != nil {
		return "", lat, ferr
	}
	if code != 200 {
		return "", lat, fmt.Errorf("HTTP %d", code)
	}
	s := strings.TrimSpace(body)
	if idx := strings.IndexAny(s, "\r\n "); idx > 0 {
		s = s[:idx]
	}
	if parsed := net.ParseIP(s); parsed != nil {
		return parsed.String(), lat, nil
	}
	return "", lat, fmt.Errorf("无效 IP 响应")
}

func sameIPv6Prefix48(a, b string) bool {
	pa := net.ParseIP(strings.TrimSpace(a))
	pb := net.ParseIP(strings.TrimSpace(b))
	if pa == nil || pb == nil || pa.To4() != nil || pb.To4() != nil {
		return false
	}
	p16a := pa.To16()
	p16b := pb.To16()
	if len(p16a) != 16 || len(p16b) != 16 {
		return false
	}
	for i := 0; i < 6; i++ {
		if p16a[i] != p16b[i] {
			return false
		}
	}
	return true
}

func handleDiagEgressLens(w http.ResponseWriter, r *http.Request) {
	proxyCli := newRadarHTTPClient(true, 6*time.Second)
	directV4Cli := newStackHTTPClient("tcp4", false, 5*time.Second)
	directV6Cli := newStackHTTPClient("tcp6", false, 5*time.Second)

	type probeTask struct {
		id       string
		name     string
		category string
		stack    string
		run      func() lensProbeItem
	}

	cfTraceTask := func(id, name, category, targetURL string) probeTask {
		return probeTask{
			id: id, name: name, category: category, stack: "auto",
			run: func() lensProbeItem {
				it := lensProbeItem{ID: id, Name: name, Category: category, Stack: "v4"}
				code, _, body, ms, err := fetchWithUA(proxyCli, targetURL)
				it.LatencyMs = ms
				if err != nil {
					it.Error = err.Error()
					return it
				}
				if code != 200 {
					it.Error = fmt.Sprintf("HTTP %d", code)
					return it
				}
				kv := parseCFTrace(body)
				it.IP = strings.TrimSpace(kv["ip"])
				it.Loc = strings.TrimSpace(kv["loc"])
				it.Colo = strings.TrimSpace(kv["colo"])
				if p := net.ParseIP(it.IP); p != nil && p.To4() == nil {
					it.Stack = "v6"
				}
				it.OK = it.IP != ""
				return it
			},
		}
	}

	tasks := []probeTask{
		// 1. 双栈单栈探测（国内直连 v4/v6 + 境外代理 v4/v6）
		{
			id: "ds_cn_v4", name: "国内直连 IPv4", category: "dualstack", stack: "v4",
			run: func() lensProbeItem {
				it := lensProbeItem{ID: "ds_cn_v4", Name: "国内直连 IPv4", Category: "dualstack", Stack: "v4", Loc: "CN"}
				code, _, body, ms, err := fetchWithUA(directV4Cli, "https://myip.ipip.net/json")
				it.LatencyMs = ms
				if err == nil && code == 200 {
					var j struct {
						Data struct {
							IP string `json:"ip"`
						} `json:"data"`
					}
					if json.Unmarshal([]byte(body), &j) == nil && net.ParseIP(strings.TrimSpace(j.Data.IP)) != nil {
						it.IP = strings.TrimSpace(j.Data.IP)
						it.OK = true
						return it
					}
				}
				for _, u := range []string{"https://ipv4.ddnspod.com", "https://api-ipv4.ip.sb/ip"} {
					ip, ms2, err2 := probePlainIP(directV4Cli, u)
					if ms2 > 0 {
						it.LatencyMs = ms2
					}
					if err2 == nil && ip != "" {
						it.IP = ip
						it.OK = true
						it.Error = ""
						return it
					}
					if err2 != nil {
						it.Error = err2.Error()
					}
				}
				return it
			},
		},
		{
			id: "ds_cn_v6", name: "国内直连 IPv6", category: "dualstack", stack: "v6",
			run: func() lensProbeItem {
				it := lensProbeItem{ID: "ds_cn_v6", Name: "国内直连 IPv6", Category: "dualstack", Stack: "v6", Loc: "CN"}
				for _, u := range []string{"https://ipv6.ddnspod.com", "https://v6.ip.zxinc.org/getip"} {
					ip, ms, err := probePlainIP(directV6Cli, u)
					it.LatencyMs = ms
					if err == nil && ip != "" {
						it.IP = ip
						it.OK = true
						it.Error = ""
						return it
					}
					if err != nil {
						it.Error = err.Error()
					}
				}
				return it
			},
		},
		{
			id: "ds_proxy_v4", name: "境外代理 IPv4", category: "dualstack", stack: "v4",
			run: func() lensProbeItem {
				it := lensProbeItem{ID: "ds_proxy_v4", Name: "境外代理 IPv4", Category: "dualstack", Stack: "v4"}
				code, _, body, ms, err := fetchWithUA(proxyCli, "https://1.1.1.1/cdn-cgi/trace")
				it.LatencyMs = ms
				if err == nil && code == 200 {
					kv := parseCFTrace(body)
					if ip := strings.TrimSpace(kv["ip"]); ip != "" {
						it.IP = ip
						it.Loc = kv["loc"]
						it.Colo = kv["colo"]
						it.OK = true
						return it
					}
				}
				ip, ms2, err2 := probePlainIP(proxyCli, "https://api-ipv4.ip.sb/ip")
				if ms2 > 0 {
					it.LatencyMs = ms2
				}
				if err2 == nil && ip != "" {
					it.IP = ip
					it.OK = true
					return it
				}
				if err != nil {
					it.Error = err.Error()
				} else if err2 != nil {
					it.Error = err2.Error()
				}
				return it
			},
		},
		{
			id: "ds_proxy_v6", name: "境外代理 IPv6", category: "dualstack", stack: "v6",
			run: func() lensProbeItem {
				it := lensProbeItem{ID: "ds_proxy_v6", Name: "境外代理 IPv6", Category: "dualstack", Stack: "v6"}
				for _, u := range []string{"https://api-ipv6.ip.sb/ip", "https://v6.ident.me"} {
					ip, ms, err := probePlainIP(proxyCli, u)
					it.LatencyMs = ms
					if err == nil && ip != "" {
						it.IP = ip
						it.OK = true
						it.Error = ""
						return it
					}
					if err != nil {
						it.Error = err.Error()
					}
				}
				return it
			},
		},
		// 2. 多业务真实出口照妖镜（各站点原生 /cdn-cgi/trace）
		cfTraceTask("ai_chatgpt", "ChatGPT", "ai", "https://chatgpt.com/cdn-cgi/trace"),
		cfTraceTask("ai_openai", "OpenAI API", "ai", "https://api.openai.com/cdn-cgi/trace"),
		cfTraceTask("ai_claude", "Claude", "ai", "https://claude.ai/cdn-cgi/trace"),
		cfTraceTask("ai_perplexity", "Perplexity", "ai", "https://www.perplexity.ai/cdn-cgi/trace"),
		cfTraceTask("site_cf", "Cloudflare", "proxy", "https://www.cloudflare.com/cdn-cgi/trace"),
		cfTraceTask("site_gitlab", "GitLab", "proxy", "https://gitlab.com/cdn-cgi/trace"),
		cfTraceTask("site_discord", "Discord", "proxy", "https://discord.com/cdn-cgi/trace"),
		cfTraceTask("site_notion", "Notion", "proxy", "https://www.notion.so/cdn-cgi/trace"),
	}

	probes := make([]lensProbeItem, len(tasks))
	var wg sync.WaitGroup
	for i, tk := range tasks {
		i, tk := i, tk
		wg.Add(1)
		go func() {
			defer wg.Done()
			probes[i] = tk.run()
		}()
	}
	wg.Wait()

	// Build dual-stack summary
	ds := dualStackSummary{}
	for _, p := range probes {
		switch p.ID {
		case "ds_cn_v4":
			ds.CNv4OK, ds.CNv4IP, ds.CNv4Ms = p.OK, p.IP, p.LatencyMs
		case "ds_cn_v6":
			ds.CNv6OK, ds.CNv6IP, ds.CNv6Ms = p.OK, p.IP, p.LatencyMs
		case "ds_proxy_v4":
			ds.ProxyV4OK, ds.ProxyV4IP, ds.ProxyV4Ms = p.OK, p.IP, p.LatencyMs
		case "ds_proxy_v6":
			ds.ProxyV6OK, ds.ProxyV6IP, ds.ProxyV6Ms = p.OK, p.IP, p.LatencyMs
		}
	}
	if ds.CNv6OK && ds.ProxyV6OK && (ds.CNv6IP == ds.ProxyV6IP || sameIPv6Prefix48(ds.CNv6IP, ds.ProxyV6IP)) {
		ds.IPv6Leak = true
	}
	score := 0
	if ds.CNv4OK {
		score += 3
	}
	if ds.ProxyV4OK {
		score += 3
	}
	if ds.CNv6OK {
		score += 2
	}
	if ds.ProxyV6OK && !ds.IPv6Leak {
		score += 2
	}
	ds.Score = score
	switch {
	case ds.IPv6Leak:
		ds.Summary = "检测到境外 IPv6 与国内宽带同前缀（存在 IPv6 直出泄漏风险）"
	case ds.CNv4OK && ds.CNv6OK && ds.ProxyV4OK && ds.ProxyV6OK:
		ds.Summary = "国内外 IPv4 + IPv6 全双栈就绪，0 泄漏"
	case ds.CNv4OK && ds.CNv6OK && ds.ProxyV4OK:
		ds.Summary = "国内双栈 + 境外 IPv4 稳定代理（境外未开启或节点无 IPv6）"
	case ds.CNv4OK && ds.ProxyV4OK:
		ds.Summary = "IPv4 分流正常（未检测到 IPv6 连通）"
	default:
		ds.Summary = "部分链路探测超时，请检查上游网络或节点状态"
	}

	// Group probes by exit IP (EgressLens style)
	type accGroup struct {
		grp      lensExitGroup
		sumMs    int64
		cnt      int64
		hasAI    bool
		hasProxy bool
	}
	groupMap := map[string]*accGroup{}
	var groupOrder []string

	for _, p := range probes {
		if !p.OK || p.IP == "" {
			continue
		}
		kind := "proxy"
		if p.ID == "ds_cn_v4" || p.ID == "ds_cn_v6" || isChinaOrPrivateIP(p.IP) {
			kind = "direct"
		}
		key := kind + "|" + p.IP
		ag, exists := groupMap[key]
		if !exists {
			st := "v4"
			if parsed := net.ParseIP(p.IP); parsed != nil && parsed.To4() == nil {
				st = "v6"
			}
			ag = &accGroup{
				grp: lensExitGroup{
					Key:   key,
					Kind:  kind,
					IP:    p.IP,
					Stack: st,
					Loc:   p.Loc,
					Colo:  p.Colo,
				},
			}
			groupMap[key] = ag
			groupOrder = append(groupOrder, key)
		}
		if ag.grp.Loc == "" && p.Loc != "" {
			ag.grp.Loc = p.Loc
		}
		if ag.grp.Colo == "" && p.Colo != "" {
			ag.grp.Colo = p.Colo
		}
		ag.grp.Services = append(ag.grp.Services, p.Name)
		ag.grp.ServiceIDs = append(ag.grp.ServiceIDs, p.ID)
		ag.sumMs += p.LatencyMs
		ag.cnt++
		if p.Category == "ai" {
			ag.hasAI = true
		}
		if p.Category == "proxy" {
			ag.hasProxy = true
		}
	}

	var groups []lensExitGroup
	var proxyIPs []string
	proxyIdx := 0
	directIdx := 0
	// Sort: direct first, then proxy groups with more services first
	sort.SliceStable(groupOrder, func(i, j int) bool {
		a, b := groupMap[groupOrder[i]], groupMap[groupOrder[j]]
		if a.grp.Kind != b.grp.Kind {
			return a.grp.Kind == "direct"
		}
		return len(a.grp.Services) > len(b.grp.Services)
	})
	for _, k := range groupOrder {
		ag := groupMap[k]
		if ag.cnt > 0 {
			ag.grp.AvgMs = ag.sumMs / ag.cnt
		}
		if ag.grp.Kind == "direct" {
			directIdx++
			if directIdx == 1 {
				ag.grp.Label = "国内直连出口"
			} else {
				ag.grp.Label = fmt.Sprintf("国内直连出口 %d", directIdx)
			}
		} else {
			proxyIdx++
			if ag.hasAI && !ag.hasProxy {
				ag.grp.Label = fmt.Sprintf("AI 专属代理出口 %d", proxyIdx)
			} else if ag.hasAI && ag.hasProxy {
				ag.grp.Label = fmt.Sprintf("主力代理出口 %d", proxyIdx)
			} else {
				ag.grp.Label = fmt.Sprintf("代理出口 %d", proxyIdx)
			}
			// Collect unique proxy IPs for IP Quality check
			proxyIPs = append(proxyIPs, ag.grp.IP)
		}
		groups = append(groups, ag.grp)
	}

	// Cross-probe findings
	var findings []string
	if proxyIdx >= 2 {
		findings = append(findings, fmt.Sprintf("检测到精准分流隔离：境外流量分布在 %d 条独立代理出口，AI 与常规流量互不干扰", proxyIdx))
	} else if proxyIdx == 1 {
		findings = append(findings, "所有境外测试服务当前汇聚在 1 条代理出口")
	}
	if ds.IPv6Leak {
		findings = append(findings, "⚠️ 警告：境外 IPv6 探测返回了国内宽带前缀，存在 IPv6 绕过代理泄漏")
	} else if ds.ProxyV6OK && ds.CNv6OK {
		findings = append(findings, "✅ 国内外 IPv6 双栈分流独立，无 IPv6 泄漏")
	}

	writeJSON(w, 200, map[string]any{
		"ok":          true,
		"probes":      probes,
		"groups":      groups,
		"dual_stack":  ds,
		"proxy_ips":   proxyIPs,
		"findings":    findings,
		"checked_at":  time.Now().Format("15:04:05"),
	})
}

// ============================================================================
// 免 Key IP 纯净度与原生评分（参考 1ms.dog/ip-quality-test）
// ============================================================================

type ipQualityDeduction struct {
	Reason string `json:"reason"`
	Points int    `json:"points"`
}

type ipQualityReport struct {
	IP          string               `json:"ip"`
	OK          bool                 `json:"ok"`
	Score       int                  `json:"score"`       // 0-100
	Grade       string               `json:"grade"`       // A+ / A / B / C / D / F
	IPType      string               `json:"ip_type"`     // 住宅/家宽 | 机房/数据中心 | CDN/边缘
	OriginType  string               `json:"origin_type"` // 原生 IP | 广播 IP | 未知
	GeoCountry  string               `json:"geo_country"`
	GeoCity     string               `json:"geo_city"`
	RDAPCountry string               `json:"rdap_country"`
	RDAPName    string               `json:"rdap_name,omitempty"`
	ASN         string               `json:"asn"`
	Org         string               `json:"org"`
	ISP         string               `json:"isp"`
	OpenPorts   []int                `json:"open_ports"`
	ShodanTags  []string             `json:"shodan_tags"`
	DNSBLHits   []string             `json:"dnsbl_hits"`
	Deductions  []ipQualityDeduction `json:"deductions"`
	Verdict     string               `json:"verdict"`
	SourcesOK   int                  `json:"sources_ok"`
	Cached      bool                 `json:"cached,omitempty"`
	Error       string               `json:"error,omitempty"`
}

type ipQualityCacheEntry struct {
	report ipQualityReport
	at     time.Time
}

var (
	ipQualityMu    sync.RWMutex
	ipQualityCache = map[string]ipQualityCacheEntry{}
)

var datacenterKeywords = []string{
	"amazon", "aws", "google", "microsoft", "azure", "digitalocean", "vultr", "choopa",
	"linode", "akamai", "oracle", "ovh", "hetzner", "alibaba", "aliyun", "tencent",
	"huawei cloud", "datacamp", "leaseweb", "contabo", "m247", "hostinger", "racknerd",
	"colocrossing", "quadranet", "cogent", "zenlayer", "gcore", "scaleway", "kamatera",
	"bandwagon", "it7", "dmit", "misaka", "clawcloud", "hosthatch", "buyvm", "frantech",
	"server", "hosting", "cloud", "vps", "datacenter", "data center", "idc", "dedicated",
}

var cdnKeywords = []string{"cloudflare", "fastly", "cloudfront", "edgecast", "sucuri"}

func classifyIPOrg(org, isp string) string {
	s := strings.ToLower(org + " " + isp)
	if strings.TrimSpace(s) == "" {
		return "未知"
	}
	for _, kw := range cdnKeywords {
		if strings.Contains(s, kw) {
			return "CDN/边缘"
		}
	}
	for _, kw := range datacenterKeywords {
		if strings.Contains(s, kw) {
			return "机房/数据中心"
		}
	}
	return "住宅/运营商"
}

func reverseIPv4(ip string) string {
	p := net.ParseIP(ip).To4()
	if p == nil {
		return ""
	}
	return fmt.Sprintf("%d.%d.%d.%d", p[3], p[2], p[1], p[0])
}

func checkDNSBL(ip string) []string {
	rev := reverseIPv4(ip)
	if rev == "" {
		return nil
	}
	zones := []struct {
		name string
		zone string
	}{
		{"SpamCop", "bl.spamcop.net"},
		{"Barracuda", "b.barracudacentral.org"},
		{"DroneBL", "dnsbl.dronebl.org"},
	}
	var mu sync.Mutex
	var hits []string
	var wg sync.WaitGroup
	for _, z := range zones {
		z := z
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 2200*time.Millisecond)
			defer cancel()
			addrs, err := net.DefaultResolver.LookupHost(ctx, rev+"."+z.zone)
			if err == nil && len(addrs) > 0 {
				for _, a := range addrs {
					if strings.HasPrefix(a, "127.0.0.") && a != "127.0.0.1" {
						mu.Lock()
						hits = append(hits, z.name)
						mu.Unlock()
						break
					}
				}
			}
		}()
	}
	wg.Wait()
	sort.Strings(hits)
	return hits
}

func inspectSingleIPQuality(ipStr string) ipQualityReport {
	ipStr = strings.TrimSpace(ipStr)
	parsed := net.ParseIP(ipStr)
	if parsed == nil {
		return ipQualityReport{IP: ipStr, OK: false, Error: "无效 IP 地址"}
	}
	normIP := parsed.String()

	ipQualityMu.RLock()
	if ent, ok := ipQualityCache[normIP]; ok && time.Since(ent.at) < 5*time.Minute {
		rep := ent.report
		rep.Cached = true
		ipQualityMu.RUnlock()
		return rep
	}
	ipQualityMu.RUnlock()

	cli := newRadarHTTPClient(true, 6*time.Second)
	directCli := newRadarHTTPClient(false, 6*time.Second)
	fetchJSON := func(targetURL string, dst any) bool {
		for _, c := range []*http.Client{cli, directCli} {
			req, err := http.NewRequest("GET", targetURL, nil)
			if err != nil {
				continue
			}
			req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; mam-gateway/1.0)")
			req.Header.Set("Accept", "application/json")
			resp, err := c.Do(req)
			if err != nil {
				continue
			}
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
			_ = resp.Body.Close()
			if resp.StatusCode == 200 && json.Unmarshal(body, dst) == nil {
				return true
			}
		}
		return false
	}

	rep := ipQualityReport{
		IP:         normIP,
		OpenPorts:  []int{},
		ShodanTags: []string{},
		DNSBLHits:  []string{},
		Deductions: []ipQualityDeduction{},
	}

	var mu sync.Mutex
	var wg sync.WaitGroup

	// Source 1: ipwho.is (Geo + ASN + ISP)
	wg.Add(1)
	go func() {
		defer wg.Done()
		var j struct {
			Success     bool   `json:"success"`
			CountryCode string `json:"country_code"`
			City        string `json:"city"`
			Connection  struct {
				ASN int    `json:"asn"`
				Org string `json:"org"`
				ISP string `json:"isp"`
			} `json:"connection"`
		}
		if fetchJSON("https://ipwho.is/"+url.PathEscape(normIP), &j) && j.Success {
			mu.Lock()
			rep.GeoCountry = strings.ToUpper(strings.TrimSpace(j.CountryCode))
			rep.GeoCity = strings.TrimSpace(j.City)
			if j.Connection.ASN > 0 {
				rep.ASN = fmt.Sprintf("AS%d", j.Connection.ASN)
			}
			rep.Org = strings.TrimSpace(j.Connection.Org)
			rep.ISP = strings.TrimSpace(j.Connection.ISP)
			rep.SourcesOK++
			mu.Unlock()
		}
	}()

	// Source 2: RDAP official registry (Native vs Broadcast IP)
	wg.Add(1)
	go func() {
		defer wg.Done()
		var j struct {
			Country string `json:"country"`
			Name    string `json:"name"`
		}
		if fetchJSON("https://rdap.arin.net/registry/ip/"+url.PathEscape(normIP), &j) && (j.Country != "" || j.Name != "") {
			mu.Lock()
			rep.RDAPCountry = strings.ToUpper(strings.TrimSpace(j.Country))
			rep.RDAPName = strings.TrimSpace(j.Name)
			rep.SourcesOK++
			mu.Unlock()
		}
	}()

	// Source 3: Shodan InternetDB (IPv4 only, free no-key open ports & vpn/proxy/tor tags)
	if parsed.To4() != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var j struct {
				Ports []int    `json:"ports"`
				Tags  []string `json:"tags"`
			}
			if fetchJSON("https://internetdb.shodan.io/"+url.PathEscape(normIP), &j) {
				mu.Lock()
				if len(j.Ports) > 0 {
					rep.OpenPorts = j.Ports
				}
				if len(j.Tags) > 0 {
					rep.ShodanTags = j.Tags
				}
				rep.SourcesOK++
				mu.Unlock()
			}
		}()

		// Source 4: DNSBL
		wg.Add(1)
		go func() {
			defer wg.Done()
			hits := checkDNSBL(normIP)
			mu.Lock()
			if len(hits) > 0 {
				rep.DNSBLHits = hits
			}
			rep.SourcesOK++
			mu.Unlock()
		}()
	}

	wg.Wait()

	// Fallback geo via ip.sb if ipwho.is failed
	if rep.GeoCountry == "" {
		var j struct {
			CountryCode  string `json:"country_code"`
			City         string `json:"city"`
			ASN          int    `json:"asn"`
			Organization string `json:"organization"`
			ISP          string `json:"isp"`
		}
		if fetchJSON("https://api.ip.sb/geoip/"+url.PathEscape(normIP), &j) && j.CountryCode != "" {
			rep.GeoCountry = strings.ToUpper(strings.TrimSpace(j.CountryCode))
			rep.GeoCity = strings.TrimSpace(j.City)
			if j.ASN > 0 {
				rep.ASN = fmt.Sprintf("AS%d", j.ASN)
			}
			rep.Org = strings.TrimSpace(j.Organization)
			rep.ISP = strings.TrimSpace(j.ISP)
			rep.SourcesOK++
		}
	}

	rep.OK = rep.SourcesOK > 0
	if !rep.OK {
		rep.Error = "情报源请求超时"
		return rep
	}

	// Classify IP Type & Native/Broadcast
	rep.IPType = classifyIPOrg(rep.Org, rep.ISP)
	if rep.RDAPCountry != "" && rep.GeoCountry != "" {
		if rep.RDAPCountry == rep.GeoCountry || (rep.RDAPCountry == "EU" && rep.GeoCountry != "US" && rep.GeoCountry != "CN") {
			rep.OriginType = "原生 IP (Native)"
		} else {
			rep.OriginType = fmt.Sprintf("广播 IP (%s→%s)", rep.RDAPCountry, rep.GeoCountry)
		}
	} else {
		rep.OriginType = "未知"
	}

	// Score calculation (100 base, transparent deductions inspired by 1ms.dog/ip-quality-test)
	score := 100
	deduct := func(reason string, pts int) {
		if pts <= 0 {
			return
		}
		score -= pts
		rep.Deductions = append(rep.Deductions, ipQualityDeduction{Reason: reason, Points: pts})
	}

	if rep.IPType == "机房/数据中心" {
		deduct("数据中心/机房段 ASN", 15)
	}
	if strings.HasPrefix(rep.OriginType, "广播 IP") {
		deduct("广播 IP（注册国与实际落点不同）", 5)
	}

	tagSet := map[string]bool{}
	for _, t := range rep.ShodanTags {
		tagSet[strings.ToLower(strings.TrimSpace(t))] = true
	}
	if tagSet["tor"] {
		deduct("Shodan 标记 Tor 出口节点", 60)
	}
	if tagSet["proxy"] {
		deduct("Shodan 标记公开代理 (proxy)", 20)
	}
	if tagSet["vpn"] {
		deduct("Shodan 标记 VPN 节点", 10)
	}
	if tagSet["compromised"] {
		deduct("Shodan 标记存在失陷/滥用记录", 25)
	}
	if len(rep.DNSBLHits) > 0 {
		pts := len(rep.DNSBLHits) * 12
		if pts > 30 {
			pts = 30
		}
		deduct("命中公共黑名单: "+strings.Join(rep.DNSBLHits, ", "), pts)
	}
	if len(rep.OpenPorts) >= 12 {
		deduct(fmt.Sprintf("公网暴露端口偏多 (%d 个)", len(rep.OpenPorts)), 5)
	}

	if score < 0 {
		score = 0
	}
	rep.Score = score

	switch {
	case score >= 90 && len(rep.DNSBLHits) == 0:
		rep.Grade = "A+"
		rep.Verdict = "极纯净 · AI / 流媒体 / 支付与防验证码均表现优秀"
	case score >= 80 && len(rep.DNSBLHits) == 0:
		rep.Grade = "A"
		rep.Verdict = "非常干净 · 日常 AI 与主流流媒体稳定，极少弹盾"
	case score >= 70:
		rep.Grade = "B"
		rep.Verdict = "良好（典型干净机房 IP）· 适合主力代理与 AI/流媒体"
	case score >= 50:
		rep.Grade = "C"
		rep.Verdict = "一般 · 个别敏感风控站或注册流程可能触发验证码"
	case score >= 30:
		rep.Grade = "D"
		rep.Verdict = "风险偏高 · 易触发 Cloudflare 弹盾或 AI 降智"
	default:
		rep.Grade = "F"
		rep.Verdict = "高风险污染 IP · 建议更换出口节点"
	}

	ipQualityMu.Lock()
	ipQualityCache[normIP] = ipQualityCacheEntry{report: rep, at: time.Now()}
	ipQualityMu.Unlock()
	return rep
}

func handleDiagIPQuality(w http.ResponseWriter, r *http.Request) {
	raw := strings.TrimSpace(r.URL.Query().Get("ips"))
	if raw == "" {
		raw = strings.TrimSpace(r.URL.Query().Get("ip"))
	}
	var ips []string
	seen := map[string]bool{}
	for _, p := range strings.Split(raw, ",") {
		s := strings.TrimSpace(p)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		ips = append(ips, s)
		if len(ips) >= 6 {
			break
		}
	}
	if len(ips) == 0 {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "ips parameter required"})
		return
	}
	out := make([]ipQualityReport, len(ips))
	var wg sync.WaitGroup
	for i, ip := range ips {
		i, ip := i, ip
		wg.Add(1)
		go func() {
			defer wg.Done()
			out[i] = inspectSingleIPQuality(ip)
		}()
	}
	wg.Wait()
	writeJSON(w, 200, map[string]any{
		"ok":         true,
		"items":      out,
		"checked_at": time.Now().Format("15:04:05"),
	})
}

// ============================================================================
// 单节点全项沙盒验货台（零打扰现网 · 独立瞬时 Mihomo 沙盒进程）
//   POST /api/mam/diag/node-probe
//   Body: {"mode": "existing"|"raw", "node": "SG-VQv6", "raw": "vless://..."}
// ============================================================================

var nodeProbeSem = make(chan struct{}, 2)

func allocFreeLoopbackPort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok || addr.Port <= 0 {
		return 0, fmt.Errorf("无法分配本地空闲端口")
	}
	return addr.Port, nil
}

func extractTopLevelProxiesBlock(cfgText string) string {
	lines := strings.Split(cfgText, "\n")
	inProxies := false
	var out []string
	for _, rawLine := range lines {
		trimmed := strings.TrimSpace(rawLine)
		if !inProxies {
			if trimmed == "proxies:" && !strings.HasPrefix(rawLine, " ") && !strings.HasPrefix(rawLine, "\t") {
				inProxies = true
				out = append(out, "proxies:")
			}
			continue
		}
		if trimmed == "" {
			continue
		}
		// Stop at end marker or next top-level YAML key
		if strings.HasPrefix(trimmed, "# END ") {
			break
		}
		if !strings.HasPrefix(rawLine, " ") && !strings.HasPrefix(rawLine, "\t") && !strings.HasPrefix(trimmed, "-") && !strings.HasPrefix(trimmed, "#") {
			break
		}
		out = append(out, rawLine)
	}
	if len(out) <= 1 {
		return ""
	}
	return strings.Join(out, "\n") + "\n"
}

func extractShareInputLabel(raw string) string {
	s := strings.TrimSpace(raw)
	if idx := strings.LastIndex(s, "#"); idx >= 0 && idx+1 < len(s) {
		frag := strings.TrimSpace(s[idx+1:])
		if nl := strings.IndexAny(frag, "\r\n"); nl >= 0 {
			frag = frag[:nl]
		}
		if unesc, err := url.QueryUnescape(frag); err == nil && strings.TrimSpace(unesc) != "" {
			return strings.TrimSpace(unesc)
		}
		if frag != "" {
			return frag
		}
	}
	if idx := strings.Index(s, "://"); idx > 0 && idx < 20 {
		proto := strings.ToUpper(s[:idx])
		return "外部测试节点 (" + proto + ")"
	}
	return "外部输入节点"
}

func buildNodeProbeSandboxConfig(tmpDir string, port int, mode, nodeName, rawInput string) (cfgPath string, testedLabel string, err error) {
	physIface := detectPhysicalIface()
	var sb strings.Builder
	fmt.Fprintf(&sb, "mixed-port: %d\n", port)
	sb.WriteString("bind-address: 127.0.0.1\n")
	sb.WriteString("mode: rule\n")
	sb.WriteString("ipv6: true\n")
	sb.WriteString("log-level: silent\n")

	if mode == "raw" {
		cleaned := strings.TrimSpace(rawInput)
		if cleaned == "" {
			return "", "", fmt.Errorf("请输入节点分享链接或 Clash YAML 节点配置")
		}
		testedLabel = extractShareInputLabel(cleaned)
		if physIface != "" && !strings.Contains(cleaned, "127.0.0.1") && !strings.Contains(cleaned, "localhost") {
			fmt.Fprintf(&sb, "interface-name: %s\n", physIface)
		}
		sb.WriteString("dns:\n  enable: false\ntun:\n  enable: false\n")

		subContent := cleaned
		if strings.HasPrefix(cleaned, "{") {
			subContent = "proxies:\n  - " + cleaned + "\n"
		} else if strings.HasPrefix(cleaned, "- ") {
			subContent = "proxies:\n  " + cleaned + "\n"
		}
		subFile := filepath.Join(tmpDir, "input_sub.yaml")
		if werr := os.WriteFile(subFile, []byte(subContent+"\n"), 0o600); werr != nil {
			return "", "", werr
		}
		fmt.Fprintf(&sb, "proxy-providers:\n  probe_in:\n    type: file\n    path: %q\n", subFile)
		sb.WriteString("proxy-groups:\n  - name: PROBE_TARGET\n    type: select\n    use: [probe_in]\n")
		sb.WriteString("rules:\n  - MATCH,PROBE_TARGET\n")
	} else {
		target := strings.TrimSpace(nodeName)
		if target == "" {
			return "", "", fmt.Errorf("请选择要检测的节点")
		}
		// If user selected a strategy group, resolve its active leaf node first
		resolvedLeaf := target
		if _, leaf, _ := resolveMihomoOutboundChain(target); leaf != "" && leaf != "DIRECT" && leaf != "REJECT" {
			resolvedLeaf = leaf
		}
		if resolvedLeaf == target {
			testedLabel = target
		} else {
			testedLabel = fmt.Sprintf("%s → %s", target, resolvedLeaf)
		}

		cfgBytes, rerr := os.ReadFile(*mihomoCfgPath)
		if rerr != nil {
			return "", "", fmt.Errorf("读取网关配置失败: %v", rerr)
		}
		cfgText := string(cfgBytes)
		topProxies := extractTopLevelProxiesBlock(cfgText)
		inTopProxies := topProxies != "" && (strings.Contains(topProxies, `"`+resolvedLeaf+`"`) ||
			strings.Contains(topProxies, `'`+resolvedLeaf+`'`) ||
			strings.Contains(topProxies, "name: "+resolvedLeaf+"\n") ||
			strings.Contains(topProxies, "name: "+resolvedLeaf+","))

		isLocalhostProxy := inTopProxies && (strings.Contains(strings.ToUpper(resolvedLeaf), "ECMP") || strings.Contains(topProxies, "127.0.0.1"))
		if physIface != "" && !isLocalhostProxy {
			fmt.Fprintf(&sb, "interface-name: %s\n", physIface)
		}
		sb.WriteString("dns:\n  enable: false\ntun:\n  enable: false\n")

		if inTopProxies {
			sb.WriteString(topProxies)
			fmt.Fprintf(&sb, "rules:\n  - %q\n", "MATCH,"+resolvedLeaf)
		} else {
			cfgDir := filepath.Dir(*mihomoCfgPath)
			provDir := filepath.Join(cfgDir, "providers")
			entries, _ := os.ReadDir(provDir)
			var provKeys []string
			var provBlock strings.Builder
			provBlock.WriteString("proxy-providers:\n")
			idx := 0
			for _, ent := range entries {
				if ent.IsDir() {
					continue
				}
				low := strings.ToLower(ent.Name())
				if !(strings.HasSuffix(low, ".yaml") || strings.HasSuffix(low, ".yml") || strings.HasSuffix(low, ".txt")) {
					continue
				}
				fullPath := filepath.Join(provDir, ent.Name())
				fi, serr := os.Stat(fullPath)
				if serr != nil || fi.Size() == 0 {
					continue
				}
				pk := fmt.Sprintf("p%d", idx)
				idx++
				provKeys = append(provKeys, pk)
				fmt.Fprintf(&provBlock, "  %s:\n    type: file\n    path: %q\n", pk, fullPath)
			}
			if len(provKeys) == 0 && topProxies == "" {
				return "", "", fmt.Errorf("未找到本地订阅节点缓存文件")
			}
			if topProxies != "" {
				sb.WriteString(topProxies)
			}
			if len(provKeys) > 0 {
				sb.WriteString(provBlock.String())
			}
			escapedRe := "^" + regexp.QuoteMeta(resolvedLeaf) + "$"
			fmt.Fprintf(&sb, "proxy-groups:\n  - name: PROBE_TARGET\n    type: select\n    use: [%s]\n    filter: %q\n",
				strings.Join(provKeys, ", "), escapedRe)
			sb.WriteString("rules:\n  - MATCH,PROBE_TARGET\n")
		}
	}

	cfgPath = filepath.Join(tmpDir, "sandbox.yaml")
	if werr := os.WriteFile(cfgPath, []byte(sb.String()), 0o600); werr != nil {
		return "", "", werr
	}
	return cfgPath, testedLabel, nil
}

func findMihomoBinary() string {
	for _, p := range []string{"/usr/local/bin/mihomo", "/usr/bin/mihomo"} {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	if p, err := exec.LookPath("mihomo"); err == nil {
		return p
	}
	return "/usr/local/bin/mihomo"
}

func handleDiagNodeProbe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST required"})
		return
	}
	var req struct {
		Mode string `json:"mode"` // "existing" | "raw"
		Node string `json:"node"`
		Raw  string `json:"raw"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 64*1024)).Decode(&req); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "请求格式无效"})
		return
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		if strings.TrimSpace(req.Raw) != "" {
			mode = "raw"
		} else {
			mode = "existing"
		}
	}

	select {
	case nodeProbeSem <- struct{}{}:
		defer func() { <-nodeProbeSem }()
	default:
		writeJSON(w, 429, map[string]any{"ok": false, "error": "已有节点沙盒检测正在运行，请稍候再试"})
		return
	}

	tmpDir, err := os.MkdirTemp("", "mam-node-probe-*")
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "创建临时沙盒失败: " + err.Error()})
		return
	}
	defer os.RemoveAll(tmpDir)

	port, err := allocFreeLoopbackPort()
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}

	cfgPath, testedLabel, err := buildNodeProbeSandboxConfig(tmpDir, port, mode, req.Node, req.Raw)
	if err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
		return
	}

	mihomoBin := findMihomoBinary()
	cfgBaseDir := filepath.Dir(*mihomoCfgPath)
	safeEnv := append(os.Environ(), "SAFE_PATHS="+cfgBaseDir+string(os.PathListSeparator)+filepath.Join(cfgBaseDir, "providers"))
	// Pre-validate config (-t takes < 10ms) to give clean syntax/URI feedback
	testCtx, testCancel := context.WithTimeout(r.Context(), 4*time.Second)
	testCmd := exec.CommandContext(testCtx, mihomoBin, "-d", tmpDir, "-f", cfgPath, "-t")
	testCmd.Env = safeEnv
	testOut, testErr := testCmd.CombinedOutput()
	testCancel()
	if testErr != nil {
		msg := strings.TrimSpace(string(testOut))
		if len(msg) > 360 {
			msg = msg[len(msg)-360:]
		}
		writeJSON(w, 400, map[string]any{"ok": false, "error": "节点配置校验失败（请检查分享链接或节点状态）: " + msg})
		return
	}

	// Start ephemeral sandbox process
	runCtx, runCancel := context.WithTimeout(r.Context(), 22*time.Second)
	defer runCancel()
	cmd := exec.CommandContext(runCtx, mihomoBin, "-d", tmpDir, "-f", cfgPath)
	cmd.Env = safeEnv
	if err := cmd.Start(); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "启动沙盒进程失败: " + err.Error()})
		return
	}
	defer func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	}()

	// Wait for sandbox mixed-port to accept connections (typically 20-80ms)
	listenAddr := fmt.Sprintf("127.0.0.1:%d", port)
	ready := false
	deadline := time.Now().Add(2500 * time.Millisecond)
	for time.Now().Before(deadline) {
		c, derr := net.DialTimeout("tcp", listenAddr, 100*time.Millisecond)
		if derr == nil {
			_ = c.Close()
			ready = true
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !ready {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "沙盒代理端口启动超时"})
		return
	}

	pu, _ := url.Parse("http://" + listenAddr)
	sandboxCli := &http.Client{
		Timeout: 7 * time.Second,
		Transport: &http.Transport{
			Proxy:             http.ProxyURL(pu),
			DisableKeepAlives: false,
			MaxIdleConns:      32,
			DialContext:       (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
		},
	}

	startAll := time.Now()
	var (
		exitV4   string
		exitV6   string
		exitLoc  string
		exitColo string
		exitMs   int64
		items    []unlockProbeResult
		wg       sync.WaitGroup
	)

	// 1. Probe IPv4 exit & CF trace
	wg.Add(1)
	go func() {
		defer wg.Done()
		code, _, body, ms, ferr := fetchWithUA(sandboxCli, "https://1.1.1.1/cdn-cgi/trace")
		if ferr == nil && code == 200 {
			kv := parseCFTrace(body)
			exitV4 = strings.TrimSpace(kv["ip"])
			exitLoc = strings.TrimSpace(kv["loc"])
			exitColo = strings.TrimSpace(kv["colo"])
			exitMs = ms
		}
		if exitV4 == "" || net.ParseIP(exitV4) == nil || net.ParseIP(exitV4).To4() == nil {
			if ip4, ms2, err2 := probePlainIP(sandboxCli, "https://api-ipv4.ip.sb/ip"); err2 == nil && ip4 != "" {
				exitV4 = ip4
				if exitMs == 0 {
					exitMs = ms2
				}
			}
		}
	}()

	// 2. Probe IPv6 exit
	wg.Add(1)
	go func() {
		defer wg.Done()
		for _, u := range []string{"https://api-ipv6.ip.sb/ip", "https://v6.ident.me"} {
			if ip6, _, err6 := probePlainIP(sandboxCli, u); err6 == nil && ip6 != "" {
				if p := net.ParseIP(ip6); p != nil && p.To4() == nil {
					exitV6 = ip6
					return
				}
			}
		}
	}()

	// 3. Run all 29 AI & Streaming unlock checks concurrently through this single node
	wg.Add(1)
	go func() {
		defer wg.Done()
		label := testedLabel
		if mode == "existing" && strings.TrimSpace(req.Node) != "" {
			label = strings.TrimSpace(req.Node)
		}
		items = runUnlockProbesWithClient(sandboxCli, label)
	}()

	wg.Wait()

	// 4. Run IP Quality check on the discovered exit IP
	var ipq *ipQualityReport
	primaryIP := exitV4
	if primaryIP == "" {
		primaryIP = exitV6
	}
	if primaryIP != "" {
		rep := inspectSingleIPQuality(primaryIP)
		ipq = &rep
	}

	unlockedCnt := 0
	for _, it := range items {
		if it.Status == "unlocked" {
			unlockedCnt++
		}
	}

	writeJSON(w, 200, map[string]any{
		"ok":             true,
		"mode":           mode,
		"tested_label":   testedLabel,
		"target_node":    strings.TrimSpace(req.Node),
		"exit_ipv4":      exitV4,
		"exit_ipv6":      exitV6,
		"exit_loc":       exitLoc,
		"exit_colo":      exitColo,
		"exit_ms":        exitMs,
		"ip_quality":     ipq,
		"items":          items,
		"unlocked_count": unlockedCnt,
		"total_count":    len(items),
		"elapsed_ms":     time.Since(startAll).Milliseconds(),
		"checked_at":     time.Now().Format("15:04:05"),
	})
}
