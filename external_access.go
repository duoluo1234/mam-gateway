package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ============================================================================
// 外网入口四合一套件 (External Access Suite)
//   1. DDNS 动态域名 (Cloudflare API v4 / DNSPod / 自定义 Webhook + IPv4/IPv6 双栈探测)
//   2. TLS 证书管理 (PEM 导入 / ECDSA 一键自签泛域名 / acme.sh 自动签发与到期续期)
//   3. 多域名 SNI & 路径反向代理 (双栈监听 / WebSocket / CIDR 访问控制 / 零重启换证)
//   4. 跟随 MAC 端口映射 (TCP/UDP 双栈转发 + 设备 DHCP 换 IP 自动跟随 + 实时流量统计)
//   路由:
//     GET/PUT  /api/mam/external/state
//     POST     /api/mam/external/ddns/run
//     POST     /api/mam/external/certs/import
//     POST     /api/mam/external/certs/selfsign
//     POST     /api/mam/external/certs/acme
//     DELETE   /api/mam/external/certs/
// ============================================================================

const (
	externalAccessStateFile = "/etc/mam/external-access.json"
	externalCertsDir        = "/etc/mam/certs"
)

var externalAccessMu sync.RWMutex

type DDNSTask struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Enabled    bool     `json:"enabled"`
	Provider   string   `json:"provider"` // "cloudflare" | "dnspod" | "webhook"
	Domain     string   `json:"domain"`   // e.g. home.example.com
	ZoneID     string   `json:"zone_id"`  // Cloudflare Zone ID (可选，空则自动按域名查找)
	Token      string   `json:"token"`    // API Token / ID,Token / Webhook URL (GET 时掩码)
	IPStack    string   `json:"ip_stack"` // "ipv4" | "ipv6"
	LastIP     string   `json:"last_ip"`
	LastSyncAt string   `json:"last_sync_at"`
	LastStatus string   `json:"last_status"`
	History    []string `json:"history,omitempty"`
}

type ManagedCertificate struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Source    string   `json:"source"` // "imported" | "selfsigned" | "acme"
	Domains   []string `json:"domains"`
	Issuer    string   `json:"issuer"`
	NotAfter  string   `json:"not_after"`
	DaysLeft  int      `json:"days_left"`
	CertFile  string   `json:"cert_file"`
	KeyFile   string   `json:"key_file"`
	CFToken   string   `json:"cf_token,omitempty"`
	AutoRenew bool     `json:"auto_renew"`
	CreatedAt string   `json:"created_at"`
}

type ReverseProxyListenerCfg struct {
	Enabled      bool `json:"enabled"`
	HTTPPort     int  `json:"http_port"`     // 默认 8080 (0 关闭)
	HTTPSPort    int  `json:"https_port"`    // 默认 8443 (0 关闭)
	RedirectHTTP bool `json:"redirect_http"` // HTTP 自动 301 跳转 HTTPS
}

type ReverseProxyRule struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Enabled        bool     `json:"enabled"`
	Domain         string   `json:"domain"`      // e.g. nas.example.com 或 *.example.com
	PathPrefix     string   `json:"path_prefix"` // 默认 "/"
	TargetURL      string   `json:"target_url"`  // e.g. http://192.168.1.10:8006
	SkipBackendTLS bool     `json:"skip_backend_tls"`
	AllowedCIDRs   []string `json:"allowed_cidrs"` // 空代表允许全部，可填 ["192.168.0.0/16", "10.0.0.0/8"]
}

type PortForwardRule struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Enabled    bool   `json:"enabled"`
	Protocol   string `json:"protocol"`    // "tcp" | "udp" | "both"
	ListenPort int    `json:"listen_port"` // 外部监听端口
	TargetMAC  string `json:"target_mac"`  // 绑定设备 MAC（换 IP 自动跟随）
	TargetIP   string `json:"target_ip"`   // 当前生效局域网目标 IP
	TargetPort int    `json:"target_port"` // 目标设备端口
	LastFollow string `json:"last_follow,omitempty"`
}

type ExternalAccessState struct {
	DDNS               []DDNSTask              `json:"ddns"`
	Certificates       []ManagedCertificate    `json:"certificates"`
	ProxyListener      ReverseProxyListenerCfg `json:"proxy_listener"`
	ReverseRules       []ReverseProxyRule      `json:"reverse_rules"`
	PortForwards       []PortForwardRule       `json:"port_forwards"`
	STUNTunnels        []STUNTunnelRule        `json:"stun_tunnels"`
	STUNAutoSyncRouter bool                    `json:"stun_auto_sync_router,omitempty"`
	STUNCFToken        string                  `json:"stun_cf_token,omitempty"`
}

func defaultExternalAccessState() ExternalAccessState {
	return ExternalAccessState{
		DDNS:         []DDNSTask{},
		Certificates: []ManagedCertificate{},
		ProxyListener: ReverseProxyListenerCfg{
			Enabled:      false,
			HTTPPort:     8080,
			HTTPSPort:    8443,
			RedirectHTTP: false,
		},
		ReverseRules: []ReverseProxyRule{},
		PortForwards: []PortForwardRule{},
		STUNTunnels:  []STUNTunnelRule{},
	}
}

func loadExternalAccessState() ExternalAccessState {
	st := defaultExternalAccessState()
	raw, err := os.ReadFile(externalAccessStateFile)
	if err != nil {
		return st
	}
	_ = json.Unmarshal(raw, &st)
	if st.DDNS == nil {
		st.DDNS = []DDNSTask{}
	}
	if st.Certificates == nil {
		st.Certificates = []ManagedCertificate{}
	}
	if st.ReverseRules == nil {
		st.ReverseRules = []ReverseProxyRule{}
	}
	if st.PortForwards == nil {
		st.PortForwards = []PortForwardRule{}
	}
	if st.ProxyListener.HTTPPort == 0 && st.ProxyListener.HTTPSPort == 0 {
		st.ProxyListener.HTTPPort = 8080
		st.ProxyListener.HTTPSPort = 8443
	}
	// Refresh certificate days_left dynamically
	now := time.Now()
	for i := range st.Certificates {
		if t, err := time.Parse("2006-01-02", st.Certificates[i].NotAfter); err == nil {
			st.Certificates[i].DaysLeft = int(t.Sub(now).Hours() / 24)
		}
	}
	return st
}

func saveExternalAccessState(st ExternalAccessState) error {
	if err := os.MkdirAll(filepath.Dir(externalAccessStateFile), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(externalAccessStateFile, append(b, '\n'), 0o600)
}

// --- 1. DDNS Engine ---

func detectPublicWANIP(stack string) (string, error) {
	if stack == "ipv6" {
		cli := newStackHTTPClient("tcp6", false, 5*time.Second)
		for _, u := range []string{"https://ipv6.ddnspod.com", "https://v6.ip.zxinc.org/getip"} {
			if ip, _, err := probePlainIP(cli, u); err == nil && ip != "" {
				return ip, nil
			}
		}
		return "", fmt.Errorf("未探测到公网 IPv6 地址")
	}
	cli := newStackHTTPClient("tcp4", false, 5*time.Second)
	code, _, body, _, err := fetchWithUA(cli, "https://myip.ipip.net/json")
	if err == nil && code == 200 {
		var j struct {
			Data struct {
				IP string `json:"ip"`
			} `json:"data"`
		}
		if json.Unmarshal([]byte(body), &j) == nil && net.ParseIP(strings.TrimSpace(j.Data.IP)) != nil {
			return strings.TrimSpace(j.Data.IP), nil
		}
	}
	for _, u := range []string{"https://ipv4.ddnspod.com", "https://api-ipv4.ip.sb/ip"} {
		if ip, _, err2 := probePlainIP(cli, u); err2 == nil && ip != "" {
			return ip, nil
		}
	}
	return "", fmt.Errorf("未探测到公网 IPv4 地址")
}

func updateCloudflareDDNS(task DDNSTask, newIP string) error {
	recType := "A"
	if task.IPStack == "ipv6" {
		recType = "AAAA"
	}
	cli := &http.Client{Timeout: 8 * time.Second}
	cfReq := func(method, ep string, payload any) ([]byte, error) {
		var rdr io.Reader
		if payload != nil {
			b, _ := json.Marshal(payload)
			rdr = bytes.NewReader(b)
		}
		req, err := http.NewRequest(method, "https://api.cloudflare.com/client/v4"+ep, rdr)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(task.Token))
		req.Header.Set("Content-Type", "application/json")
		resp, err := cli.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
		if resp.StatusCode >= 300 {
			return nil, fmt.Errorf("CF API HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
		}
		return b, nil
	}

	zoneID := strings.TrimSpace(task.ZoneID)
	if zoneID == "" {
		parts := strings.Split(strings.TrimSpace(task.Domain), ".")
		if len(parts) < 2 {
			return fmt.Errorf("域名格式无效: %s", task.Domain)
		}
		rootZone := parts[len(parts)-2] + "." + parts[len(parts)-1]
		zb, err := cfReq("GET", "/zones?name="+url.QueryEscape(rootZone), nil)
		if err != nil {
			return err
		}
		var zResp struct {
			Result []struct {
				ID string `json:"id"`
			} `json:"result"`
		}
		if json.Unmarshal(zb, &zResp) != nil || len(zResp.Result) == 0 {
			return fmt.Errorf("未找到 Cloudflare Zone (%s)，请手动填写 Zone ID", rootZone)
		}
		zoneID = zResp.Result[0].ID
	}

	rb, err := cfReq("GET", fmt.Sprintf("/zones/%s/dns_records?type=%s&name=%s", zoneID, recType, url.QueryEscape(task.Domain)), nil)
	if err != nil {
		return err
	}
	var rResp struct {
		Result []struct {
			ID      string `json:"id"`
			Proxied bool   `json:"proxied"`
		} `json:"result"`
	}
	_ = json.Unmarshal(rb, &rResp)
	body := map[string]any{
		"type":    recType,
		"name":    task.Domain,
		"content": newIP,
		"ttl":     60,
		"proxied": false,
	}
	if len(rResp.Result) > 0 {
		body["proxied"] = rResp.Result[0].Proxied
		_, err = cfReq("PUT", fmt.Sprintf("/zones/%s/dns_records/%s", zoneID, rResp.Result[0].ID), body)
		return err
	}
	_, err = cfReq("POST", fmt.Sprintf("/zones/%s/dns_records", zoneID), body)
	return err
}

func updateDNSPodDDNS(task DDNSTask, newIP string) error {
	parts := strings.Split(strings.TrimSpace(task.Domain), ".")
	if len(parts) < 2 {
		return fmt.Errorf("域名无效")
	}
	rootDomain := parts[len(parts)-2] + "." + parts[len(parts)-1]
	subDomain := "@"
	if len(parts) > 2 {
		subDomain = strings.Join(parts[:len(parts)-2], ".")
	}
	recType := "A"
	if task.IPStack == "ipv6" {
		recType = "AAAA"
	}
	cli := &http.Client{Timeout: 8 * time.Second}
	postForm := func(ep string, vals url.Values) ([]byte, error) {
		vals.Set("login_token", strings.TrimSpace(task.Token))
		vals.Set("format", "json")
		resp, err := cli.PostForm("https://dnsapi.cn/"+ep, vals)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		return io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	}
	lb, err := postForm("Record.List", url.Values{
		"domain":      {rootDomain},
		"sub_domain":  {subDomain},
		"record_type": {recType},
	})
	if err != nil {
		return err
	}
	var lResp struct {
		Records []struct {
			ID string `json:"id"`
		} `json:"records"`
	}
	_ = json.Unmarshal(lb, &lResp)
	if len(lResp.Records) > 0 {
		mb, err := postForm("Record.Modify", url.Values{
			"domain":      {rootDomain},
			"record_id":   {lResp.Records[0].ID},
			"sub_domain":  {subDomain},
			"record_type": {recType},
			"record_line": {"默认"},
			"value":       {newIP},
		})
		if err != nil {
			return err
		}
		if !strings.Contains(string(mb), `"code":"1"`) {
			return fmt.Errorf("DNSPod 更新失败: %s", string(mb))
		}
		return nil
	}
	cb, err := postForm("Record.Create", url.Values{
		"domain":      {rootDomain},
		"sub_domain":  {subDomain},
		"record_type": {recType},
		"record_line": {"默认"},
		"value":       {newIP},
	})
	if err != nil {
		return err
	}
	if !strings.Contains(string(cb), `"code":"1"`) {
		return fmt.Errorf("DNSPod 创建失败: %s", string(cb))
	}
	return nil
}

func runAllDDNSTasks(force bool) []DDNSTask {
	externalAccessMu.Lock()
	st := loadExternalAccessState()
	tasks := make([]DDNSTask, len(st.DDNS))
	copy(tasks, st.DDNS)
	externalAccessMu.Unlock()

	changed := false
	for i := range tasks {
		tk := &tasks[i]
		if !tk.Enabled && !force {
			continue
		}
		ip, err := detectPublicWANIP(tk.IPStack)
		nowStr := time.Now().Format("2006-01-02 15:04:05")
		if err != nil {
			tk.LastStatus = "探测失败: " + err.Error()
			tk.LastSyncAt = nowStr
			changed = true
			continue
		}
		if !force && ip == tk.LastIP {
			tk.LastStatus = "IP 未变化 (" + ip + ")"
			tk.LastSyncAt = nowStr
			changed = true
			continue
		}
		var uerr error
		switch tk.Provider {
		case "cloudflare":
			uerr = updateCloudflareDDNS(*tk, ip)
		case "dnspod":
			uerr = updateDNSPodDDNS(*tk, ip)
		case "webhook":
			u := strings.ReplaceAll(strings.TrimSpace(tk.Token), "{ip}", url.QueryEscape(ip))
			u = strings.ReplaceAll(u, "{domain}", url.QueryEscape(tk.Domain))
			if verr := validateSTUNWebhookURL(u); verr != nil {
				uerr = verr
			} else {
				resp, herr := newAdapterHTTPClient(false, 8*time.Second).Get(u)
				if herr != nil {
					uerr = herr
				} else {
					_ = resp.Body.Close()
					if resp.StatusCode >= 400 {
						uerr = fmt.Errorf("Webhook HTTP %d", resp.StatusCode)
					}
				}
			}
		default:
			uerr = fmt.Errorf("未知 DDNS 服务商: %s", tk.Provider)
		}
		tk.LastSyncAt = nowStr
		if uerr != nil {
			tk.LastStatus = "更新失败: " + uerr.Error()
		} else {
			old := tk.LastIP
			tk.LastIP = ip
			tk.LastStatus = "✅ 已同步 (" + ip + ")"
			if old != ip {
				entry := fmt.Sprintf("%s · %s → %s", nowStr, old, ip)
				if old == "" {
					entry = fmt.Sprintf("%s · 首次绑定 %s", nowStr, ip)
				}
				tk.History = append([]string{entry}, tk.History...)
				if len(tk.History) > 15 {
					tk.History = tk.History[:15]
				}
			}
		}
		changed = true
	}

	if changed {
		externalAccessMu.Lock()
		cur := loadExternalAccessState()
		cur.DDNS = tasks
		_ = saveExternalAccessState(cur)
		externalAccessMu.Unlock()
	}
	return tasks
}

// --- 2. TLS Certificate Management ---

func parseCertMetadata(certPEM, keyPEM []byte) (domains []string, issuer string, notAfter time.Time, err error) {
	if _, terr := tls.X509KeyPair(certPEM, keyPEM); terr != nil {
		return nil, "", time.Time{}, fmt.Errorf("证书与私钥不匹配或格式错误: %v", terr)
	}
	block, _ := pem.Decode(certPEM)
	if block == nil {
		return nil, "", time.Time{}, fmt.Errorf("无法解析 PEM 证书")
	}
	xc, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, "", time.Time{}, err
	}
	seen := map[string]bool{}
	for _, d := range xc.DNSNames {
		if d != "" && !seen[d] {
			seen[d] = true
			domains = append(domains, d)
		}
	}
	if xc.Subject.CommonName != "" && !seen[xc.Subject.CommonName] {
		domains = append(domains, xc.Subject.CommonName)
	}
	issuer = xc.Issuer.CommonName
	if issuer == "" && len(xc.Issuer.Organization) > 0 {
		issuer = xc.Issuer.Organization[0]
	}
	return domains, issuer, xc.NotAfter, nil
}

func generateSelfSignedCertPEM(domains []string, days int) (certPEM, keyPEM []byte, err error) {
	if len(domains) == 0 {
		return nil, nil, fmt.Errorf("至少填写一个域名")
	}
	if days <= 0 {
		days = 3650
	}
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	serial, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	tmpl := x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			CommonName:   domains[0],
			Organization: []string{"m@m Gateway Self-Signed"},
		},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Duration(days) * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              domains,
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &priv.PublicKey, priv)
	if err != nil {
		return nil, nil, err
	}
	certPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyBytes, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		return nil, nil, err
	}
	keyPEM = pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyBytes})
	return certPEM, keyPEM, nil
}

func storeCertificateMaterial(id, name, source string, certPEM, keyPEM []byte, cfToken string, autoRenew bool) (ManagedCertificate, error) {
	domains, issuer, notAfter, err := parseCertMetadata(certPEM, keyPEM)
	if err != nil {
		return ManagedCertificate{}, err
	}
	if err := os.MkdirAll(externalCertsDir, 0o700); err != nil {
		return ManagedCertificate{}, err
	}
	if id == "" {
		id = fmt.Sprintf("cert-%d", time.Now().UnixMilli())
	}
	certFile := filepath.Join(externalCertsDir, id+".crt")
	keyFile := filepath.Join(externalCertsDir, id+".key")
	if err := atomicWriteFile(certFile, certPEM, 0o644); err != nil {
		return ManagedCertificate{}, err
	}
	if err := atomicWriteFile(keyFile, keyPEM, 0o600); err != nil {
		return ManagedCertificate{}, err
	}
	if name == "" && len(domains) > 0 {
		name = domains[0]
	}
	mc := ManagedCertificate{
		ID:        id,
		Name:      name,
		Source:    source,
		Domains:   domains,
		Issuer:    issuer,
		NotAfter:  notAfter.Format("2006-01-02"),
		DaysLeft:  int(time.Until(notAfter).Hours() / 24),
		CertFile:  certFile,
		KeyFile:   keyFile,
		CFToken:   cfToken,
		AutoRenew: autoRenew,
		CreatedAt: time.Now().Format("2006-01-02 15:04:05"),
	}
	reloadSNICertCache()
	return mc, nil
}

// --- 3. Multi-Domain SNI & Path Reverse Proxy Runtime ---

var (
	revProxySrvMu  sync.Mutex
	revHTTPServer  *http.Server
	revHTTPSServer *http.Server
	revCertCacheMu sync.RWMutex
	revLoadedCerts []struct {
		domains []string
		pair    tls.Certificate
	}
	revFallbackCert *tls.Certificate
)

func reloadSNICertCache() {
	st := loadExternalAccessState()
	var list []struct {
		domains []string
		pair    tls.Certificate
	}
	for _, mc := range st.Certificates {
		pair, err := tls.LoadX509KeyPair(mc.CertFile, mc.KeyFile)
		if err == nil {
			list = append(list, struct {
				domains []string
				pair    tls.Certificate
			}{domains: mc.Domains, pair: pair})
		}
	}
	revCertCacheMu.Lock()
	revLoadedCerts = list
	if revFallbackCert == nil {
		if cp, kp, err := generateSelfSignedCertPEM([]string{"localhost", "*.lan"}, 3650); err == nil {
			if pair, perr := tls.X509KeyPair(cp, kp); perr == nil {
				revFallbackCert = &pair
			}
		}
	}
	revCertCacheMu.Unlock()
}

func stripHostPort(host string) string {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "" {
		return ""
	}
	if hp, _, err := net.SplitHostPort(h); err == nil {
		return strings.Trim(hp, "[]")
	}
	return strings.Trim(h, "[]")
}

// hostMatchScore returns match priority: 3=exact, 2=wildcard (*.domain), 1=catch-all (* or empty), 0=no match.
func hostMatchScore(pattern, host string) int {
	p := stripHostPort(pattern)
	h := stripHostPort(host)
	if p == "" || p == "*" {
		return 1
	}
	if p == h {
		return 3
	}
	if strings.HasPrefix(p, "*.") {
		suffix := p[1:] // ".example.com"
		if strings.HasSuffix(h, suffix) && len(h) > len(suffix) {
			return 2
		}
	}
	return 0
}

func matchHostPattern(pattern, host string) bool {
	return hostMatchScore(pattern, host) > 0
}

func selectSNICertificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	sni := strings.ToLower(strings.TrimSpace(hello.ServerName))
	revCertCacheMu.RLock()
	defer revCertCacheMu.RUnlock()
	// Exact match first
	for i := range revLoadedCerts {
		for _, d := range revLoadedCerts[i].domains {
			if strings.ToLower(d) == sni {
				return &revLoadedCerts[i].pair, nil
			}
		}
	}
	// Wildcard match second
	for i := range revLoadedCerts {
		for _, d := range revLoadedCerts[i].domains {
			if matchHostPattern(d, sni) {
				return &revLoadedCerts[i].pair, nil
			}
		}
	}
	if len(revLoadedCerts) > 0 {
		return &revLoadedCerts[0].pair, nil
	}
	return revFallbackCert, nil
}

func normalizeReverseProxyPath(rawPath string) (string, bool) {
	lower := strings.ToLower(rawPath)
	if strings.Contains(rawPath, "..") || strings.Contains(rawPath, "\\") ||
		strings.Contains(lower, "%2e") || strings.Contains(lower, "%2f") || strings.Contains(lower, "%5c") {
		return "", false
	}
	if rawPath == "" {
		return "/", true
	}
	cleaned := filepath.ToSlash(filepath.Clean("/" + rawPath))
	if strings.HasSuffix(rawPath, "/") && cleaned != "/" {
		cleaned += "/"
	}
	return cleaned, true
}

func pathMatchesPrefixBoundary(reqPath, pfx string) bool {
	if pfx == "" || pfx == "/" {
		return true
	}
	pfxClean := strings.TrimSuffix(filepath.ToSlash(filepath.Clean("/"+pfx)), "/")
	if reqPath == pfxClean {
		return true
	}
	return strings.HasPrefix(reqPath, pfxClean+"/")
}

func selectReverseProxyRule(rules []ReverseProxyRule, host, reqPath string) *ReverseProxyRule {
	var matched *ReverseProxyRule
	bestHostScore := 0
	bestPrefixLen := -1
	for i := range rules {
		rl := &rules[i]
		if !rl.Enabled {
			continue
		}
		hScore := hostMatchScore(rl.Domain, host)
		if hScore == 0 {
			continue
		}
		pfx := strings.TrimSpace(rl.PathPrefix)
		if pfx == "" {
			pfx = "/"
		}
		if !pathMatchesPrefixBoundary(reqPath, pfx) {
			continue
		}
		if hScore > bestHostScore || (hScore == bestHostScore && len(pfx) > bestPrefixLen) {
			matched = rl
			bestHostScore = hScore
			bestPrefixLen = len(pfx)
		}
	}
	return matched
}

func serveDynamicReverseProxy(w http.ResponseWriter, r *http.Request) {
	normPath, ok := normalizeReverseProxyPath(r.URL.EscapedPath())
	if !ok {
		http.Error(w, "400 Bad Request: invalid path", http.StatusBadRequest)
		return
	}
	externalAccessMu.RLock()
	st := loadExternalAccessState()
	rules := st.ReverseRules
	externalAccessMu.RUnlock()

	matched := selectReverseProxyRule(rules, r.Host, normPath)
	if matched == nil {
		http.Error(w, "m@m Reverse Proxy: No matching domain/path rule", http.StatusNotFound)
		return
	}

	// Optional CIDR access control
	clientIPStr, _, _ := net.SplitHostPort(r.RemoteAddr)
	if len(matched.AllowedCIDRs) > 0 {
		clientIP := net.ParseIP(clientIPStr)
		allowed := false
		for _, cidr := range matched.AllowedCIDRs {
			c := strings.TrimSpace(cidr)
			if c == "" {
				continue
			}
			if _, ipNet, err := net.ParseCIDR(c); err == nil && clientIP != nil && ipNet.Contains(clientIP) {
				allowed = true
				break
			}
			if net.ParseIP(c) != nil && net.ParseIP(c).Equal(clientIP) {
				allowed = true
				break
			}
		}
		if !allowed {
			http.Error(w, "403 Forbidden by m@m Access Control", http.StatusForbidden)
			return
		}
	}

	u, err := url.Parse(strings.TrimSpace(matched.TargetURL))
	if err != nil || u.Scheme == "" || u.Host == "" {
		http.Error(w, "Invalid upstream target URL", http.StatusBadGateway)
		return
	}
	rp := httputil.NewSingleHostReverseProxy(u)
	rp.Transport = &http.Transport{
		TLSClientConfig:     &tls.Config{InsecureSkipVerify: matched.SkipBackendTLS},
		MaxIdleConnsPerHost: 32,
		IdleConnTimeout:     60 * time.Second,
	}
	inboundTLS := r.TLS != nil
	origDirector := rp.Director
	rp.Director = func(req *http.Request) {
		origHost := req.Host
		origDirector(req)
		req.Host = u.Host
		// Strip spoofable client forwarding headers before proxying upstream
		req.Header.Del("CF-Connecting-IP")
		req.Header.Del("X-Real-IP")
		if clientIPStr != "" {
			req.Header.Set("X-Real-IP", clientIPStr)
		}
		req.Header.Set("X-Forwarded-Host", origHost)
		if inboundTLS {
			req.Header.Set("X-Forwarded-Proto", "https")
		} else {
			req.Header.Set("X-Forwarded-Proto", "http")
		}
	}
	rp.ServeHTTP(w, r)
}

// validateReverseProxyPorts rejects listener ports colliding with the panel
// (which auto-yields 80->8080 on OpenWrt, exactly this default) or core ports,
// so enabling the reverse proxy never silently fails to bind.
func validateReverseProxyPorts(cfg ReverseProxyListenerCfg) error {
	if !cfg.Enabled {
		return nil
	}
	reserved := map[int]string{22: "SSH", 53: "MosDNS", 7874: "内部 DNS", 7890: "Mixed 代理口", 7893: "TPROXY", 9090: "Clash API", 9099: "MosDNS API"}
	if p := parseListenPortFromFlag(); p > 0 {
		reserved[p] = "m@m Web 面板"
	}
	for _, item := range []struct {
		name string
		port int
	}{{"HTTP", cfg.HTTPPort}, {"HTTPS", cfg.HTTPSPort}} {
		if item.port == 0 {
			continue
		}
		if item.port < 1 || item.port > 65535 {
			return fmt.Errorf("反向代理 %s 端口必须在 1-65535 之间（0 关闭）", item.name)
		}
		if name, clash := reserved[item.port]; clash {
			return fmt.Errorf("反向代理 %s 端口 %d 与 %s 端口冲突。方向：换一个空闲高位端口（如 18080/18443）", item.name, item.port, name)
		}
	}
	if cfg.HTTPPort > 0 && cfg.HTTPPort == cfg.HTTPSPort {
		return fmt.Errorf("反向代理 HTTP 与 HTTPS 端口不能相同（%d）。方向：分别设两个不同端口", cfg.HTTPPort)
	}
	return nil
}

func reconcileReverseProxyServers() {
	revProxySrvMu.Lock()
	defer revProxySrvMu.Unlock()

	if revHTTPServer != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = revHTTPServer.Shutdown(ctx)
		cancel()
		revHTTPServer = nil
	}
	if revHTTPSServer != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = revHTTPSServer.Shutdown(ctx)
		cancel()
		revHTTPSServer = nil
	}

	st := loadExternalAccessState()
	if !st.ProxyListener.Enabled {
		return
	}
	reloadSNICertCache()

	if st.ProxyListener.HTTPPort > 0 {
		httpPort := st.ProxyListener.HTTPPort
		httpsPort := st.ProxyListener.HTTPSPort
		redir := st.ProxyListener.RedirectHTTP && httpsPort > 0
		var allowedRedirectDomains []string
		for _, rp := range st.ReverseRules {
			if rp.Enabled {
				if d := strings.ToLower(strings.TrimSpace(rp.Domain)); d != "" {
					allowedRedirectDomains = append(allowedRedirectDomains, d)
				}
			}
		}
		isAllowedRedirectHost := func(h string) bool {
			if h == "" || strings.ContainsAny(h, "/\\@ \t\r\n") {
				return false
			}
			for _, pat := range allowedRedirectDomains {
				if pat == h {
					return true
				}
				if strings.HasPrefix(pat, "*.") && strings.HasSuffix(h, pat[1:]) && len(h) > len(pat)-1 {
					return true
				}
			}
			return false
		}
		srv := &http.Server{
			Addr:              fmt.Sprintf(":%d", httpPort),
			ReadHeaderTimeout: 10 * time.Second,
			IdleTimeout:       120 * time.Second,
			MaxHeaderBytes:    64 << 10,
			Handler: withProxyTimeouts(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if redir {
					h := strings.ToLower(strings.TrimSpace(r.Host))
					if hostOnly, _, err := net.SplitHostPort(h); err == nil {
						h = hostOnly
					}
					if !isAllowedRedirectHost(h) {
						http.Error(w, "unknown host", http.StatusBadRequest)
						return
					}
					reqURI := r.URL.RequestURI()
					if !strings.HasPrefix(reqURI, "/") || strings.HasPrefix(reqURI, "//") {
						reqURI = "/"
					}
					target := fmt.Sprintf("https://%s:%d%s", h, httpsPort, reqURI)
					if httpsPort == 443 {
						target = fmt.Sprintf("https://%s%s", h, reqURI)
					}
					http.Redirect(w, r, target, http.StatusMovedPermanently)
					return
				}
				serveDynamicReverseProxy(w, r)
			})),
		}
		revHTTPServer = srv
		go func() {
			if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				log.Printf("[reverse-proxy] HTTP :%d 监听失败: %v。方向：该端口已被占用，换一个空闲高位端口（如 18080）后重新保存", httpPort, err)
			}
		}()
	}

	if st.ProxyListener.HTTPSPort > 0 {
		srv := &http.Server{
			Addr:              fmt.Sprintf(":%d", st.ProxyListener.HTTPSPort),
			ReadHeaderTimeout: 10 * time.Second,
			IdleTimeout:       120 * time.Second,
			MaxHeaderBytes:    64 << 10,
			Handler:           withProxyTimeouts(http.HandlerFunc(serveDynamicReverseProxy)),
			TLSConfig: &tls.Config{
				GetCertificate: selectSNICertificate,
				MinVersion:     tls.VersionTLS12,
			},
		}
		revHTTPSServer = srv
		go func() {
			ln, err := net.Listen("tcp", srv.Addr)
			if err != nil {
				log.Printf("[reverse-proxy] HTTPS %s 监听失败: %v。方向：该端口已被占用，换一个空闲高位端口（如 18443）后重新保存", srv.Addr, err)
				return
			}
			tlsLn := tls.NewListener(ln, srv.TLSConfig)
			_ = srv.Serve(tlsLn)
		}()
	}
}

// --- 4. MAC-Following Port Forward Engine (Userspace Dual-Stack TCP/UDP + Live Byte Counters) ---

type portForwardRunner struct {
	ruleID      string
	proto       string
	listenPort  int
	targetPort  int
	targetIPVal atomic.Value // string
	rxBytes     atomic.Uint64
	txBytes     atomic.Uint64
	activeConns atomic.Int64
	tcpLn       net.Listener
	udpConn     *net.UDPConn
	stopCh      chan struct{}
}

var (
	pfRunnersMu sync.Mutex
	pfRunners   = map[string]*portForwardRunner{}
)

func (pf *portForwardRunner) currentTargetAddr() string {
	ip, _ := pf.targetIPVal.Load().(string)
	if ip == "" {
		return ""
	}
	return net.JoinHostPort(ip, fmt.Sprintf("%d", pf.targetPort))
}

func (pf *portForwardRunner) stop() {
	select {
	case <-pf.stopCh:
		return
	default:
		close(pf.stopCh)
	}
	if pf.tcpLn != nil {
		_ = pf.tcpLn.Close()
	}
	if pf.udpConn != nil {
		_ = pf.udpConn.Close()
	}
}

type countingWriter struct {
	w   io.Writer
	cnt *atomic.Uint64
}

func (cw countingWriter) Write(p []byte) (int, error) {
	n, err := cw.w.Write(p)
	if n > 0 {
		cw.cnt.Add(uint64(n))
	}
	return n, err
}

func startPortForwardRunner(rl PortForwardRule) *portForwardRunner {
	pf := &portForwardRunner{
		ruleID:     rl.ID,
		proto:      rl.Protocol,
		listenPort: rl.ListenPort,
		targetPort: rl.TargetPort,
		stopCh:     make(chan struct{}),
	}
	pf.targetIPVal.Store(strings.TrimSpace(rl.TargetIP))

	if rl.Protocol == "tcp" || rl.Protocol == "both" || rl.Protocol == "" {
		if ln, err := net.Listen("tcp", fmt.Sprintf(":%d", rl.ListenPort)); err == nil {
			pf.tcpLn = ln
			go func() {
				for {
					inConn, err := ln.Accept()
					if err != nil {
						return
					}
					dst := pf.currentTargetAddr()
					if dst == "" {
						_ = inConn.Close()
						continue
					}
					go func(src net.Conn, target string) {
						pf.activeConns.Add(1)
						defer func() {
							pf.activeConns.Add(-1)
							_ = src.Close()
						}()
						upConn, derr := net.DialTimeout("tcp", target, 4*time.Second)
						if derr != nil {
							return
						}
						defer upConn.Close()
						done := make(chan struct{}, 2)
						go func() {
							_, _ = io.Copy(countingWriter{w: upConn, cnt: &pf.rxBytes}, src)
							done <- struct{}{}
						}()
						go func() {
							_, _ = io.Copy(countingWriter{w: src, cnt: &pf.txBytes}, upConn)
							done <- struct{}{}
						}()
						<-done
					}(inConn, dst)
				}
			}()
		}
	}

	if rl.Protocol == "udp" || rl.Protocol == "both" {
		if uaddr, err := net.ResolveUDPAddr("udp", fmt.Sprintf(":%d", rl.ListenPort)); err == nil {
			if uc, lerr := net.ListenUDP("udp", uaddr); lerr == nil {
				pf.udpConn = uc
				go func() {
					type udpSess struct {
						conn     *net.UDPConn
						lastSeen time.Time
					}
					var smu sync.Mutex
					sessions := map[string]*udpSess{}
					buf := make([]byte, 65535)
					for {
						n, clientAddr, rerr := uc.ReadFromUDP(buf)
						if rerr != nil {
							return
						}
						dstStr := pf.currentTargetAddr()
						if dstStr == "" {
							continue
						}
						pf.rxBytes.Add(uint64(n))
						key := clientAddr.String() + "->" + dstStr
						smu.Lock()
						sess, exists := sessions[key]
						if !exists {
							raddr, aerr := net.ResolveUDPAddr("udp", dstStr)
							if aerr != nil {
								smu.Unlock()
								continue
							}
							bConn, derr := net.DialUDP("udp", nil, raddr)
							if derr != nil {
								smu.Unlock()
								continue
							}
							sess = &udpSess{conn: bConn, lastSeen: time.Now()}
							sessions[key] = sess
							cAddrCopy := *clientAddr
							go func(k string, bc *net.UDPConn, ca net.UDPAddr) {
								rbuf := make([]byte, 65535)
								for {
									_ = bc.SetReadDeadline(time.Now().Add(65 * time.Second))
									rn, err2 := bc.Read(rbuf)
									if err2 != nil {
										_ = bc.Close()
										smu.Lock()
										delete(sessions, k)
										smu.Unlock()
										return
									}
									pf.txBytes.Add(uint64(rn))
									_, _ = uc.WriteToUDP(rbuf[:rn], &ca)
								}
							}(key, bConn, cAddrCopy)
						}
						sess.lastSeen = time.Now()
						smu.Unlock()
						_, _ = sess.conn.Write(buf[:n])
					}
				}()
			}
		}
	}

	return pf
}

func reconcilePortForwardRunners() {
	st := loadExternalAccessState()
	pfRunnersMu.Lock()
	defer pfRunnersMu.Unlock()

	want := map[string]PortForwardRule{}
	for _, r := range st.PortForwards {
		if r.Enabled && r.ListenPort > 0 && r.TargetPort > 0 {
			want[r.ID] = r
		}
	}
	for id, runner := range pfRunners {
		rl, keep := want[id]
		if !keep || runner.listenPort != rl.ListenPort || runner.proto != rl.Protocol || runner.targetPort != rl.TargetPort {
			runner.stop()
			delete(pfRunners, id)
		} else {
			runner.targetIPVal.Store(strings.TrimSpace(rl.TargetIP))
		}
	}
	for id, rl := range want {
		if _, exists := pfRunners[id]; !exists {
			pfRunners[id] = startPortForwardRunner(rl)
		}
	}
}

func reconcileMACPortForwardsWithMap(macIPs map[string]string) {
	externalAccessMu.Lock()
	st := loadExternalAccessState()
	changed := false
	for i := range st.PortForwards {
		mac := normalizeMAC(st.PortForwards[i].TargetMAC)
		if mac == "" {
			continue
		}
		if liveIP := macIPs[mac]; liveIP != "" && liveIP != st.PortForwards[i].TargetIP {
			oldIP := st.PortForwards[i].TargetIP
			st.PortForwards[i].TargetIP = liveIP
			st.PortForwards[i].LastFollow = fmt.Sprintf("%s (%s → %s)", time.Now().Format("01-02 15:04"), oldIP, liveIP)
			changed = true
		}
	}
	if changed {
		_ = saveExternalAccessState(st)
	}
	externalAccessMu.Unlock()

	if changed {
		pfRunnersMu.Lock()
		for _, rl := range st.PortForwards {
			if runner, ok := pfRunners[rl.ID]; ok {
				runner.targetIPVal.Store(strings.TrimSpace(rl.TargetIP))
			}
		}
		pfRunnersMu.Unlock()
	}
}

func startExternalAccessManager() {
	reconcileReverseProxyServers()
	reconcilePortForwardRunners()
	reconcileSTUNRunners()
	go func() {
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		for range ticker.C {
			runAllDDNSTasks(false)
		}
	}()
}

// externalAccessRevision 计算外网入口配置的稳定摘要：剥离随日期实时漂移的派生字段 DaysLeft，
// 避免隔天保存或 GET/PUT 间发生假 409 冲突。
func externalAccessRevision(st ExternalAccessState) string {
	cp := st
	if len(st.Certificates) > 0 {
		cp.Certificates = make([]ManagedCertificate, len(st.Certificates))
		for i, c := range st.Certificates {
			c.DaysLeft = 0
			cp.Certificates[i] = c
		}
	}
	return stateRevision(cp)
}

// --- HTTP Handlers ---

func handleExternalAccessAPI(w http.ResponseWriter, r *http.Request) {
	sub := strings.TrimPrefix(r.URL.Path, "/api/mam/external/")
	switch {
	case sub == "state" && r.Method == http.MethodGet:
		externalAccessMu.RLock()
		st := loadExternalAccessState()
		externalAccessMu.RUnlock()
		rev := externalAccessRevision(st)
		for i := range st.DDNS {
			if st.DDNS[i].Token != "" {
				st.DDNS[i].Token = "********"
			}
		}
		for i := range st.Certificates {
			if st.Certificates[i].CFToken != "" {
				st.Certificates[i].CFToken = "********"
			}
		}
		if st.STUNCFToken != "" {
			st.STUNCFToken = "********"
		}
		for i := range st.STUNTunnels {
			if st.STUNTunnels[i].NotifyPassword != "" {
				st.STUNTunnels[i].NotifyPassword = "********"
			}
		}
		type pfStat struct {
			RxBytes     uint64 `json:"rx_bytes"`
			TxBytes     uint64 `json:"tx_bytes"`
			ActiveConns int64  `json:"active_conns"`
		}
		stats := map[string]pfStat{}
		pfRunnersMu.Lock()
		for id, rn := range pfRunners {
			stats[id] = pfStat{
				RxBytes:     rn.rxBytes.Load(),
				TxBytes:     rn.txBytes.Load(),
				ActiveConns: rn.activeConns.Load(),
			}
		}
		pfRunnersMu.Unlock()
		writeJSON(w, 200, map[string]any{"ok": true, "state": st, "pf_stats": stats, "stun_stats": collectSTUNStats(), "stun_logs": collectSTUNLogs(), "revision": rev})

	case sub == "state" && (r.Method == http.MethodPut || r.Method == http.MethodPost):
		var payload struct {
			ExternalAccessState
			BaseRevision string `json:"base_revision"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 512*1024)).Decode(&payload); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "JSON 格式错误"})
			return
		}
		incoming := payload.ExternalAccessState
		externalAccessMu.Lock()
		prev := loadExternalAccessState()
		if base := strings.TrimSpace(payload.BaseRevision); base != "" {
			cur := externalAccessRevision(prev)
			if len(cur) != len(base) || subtle.ConstantTimeCompare([]byte(cur), []byte(base)) != 1 {
				externalAccessMu.Unlock()
				writeJSON(w, 409, map[string]any{"ok": false, "code": "revision_conflict", "error": "外网入口配置已被其他页面修改，请刷新后重试"})
				return
			}
		}
		// Preserve masked DDNS tokens & existing certificates list
		prevTokens := map[string]string{}
		for _, d := range prev.DDNS {
			prevTokens[d.ID] = d.Token
		}
		for i := range incoming.DDNS {
			if incoming.DDNS[i].ID == "" {
				incoming.DDNS[i].ID = fmt.Sprintf("ddns-%d-%d", time.Now().UnixMilli(), i)
			}
			if incoming.DDNS[i].Token == "" || incoming.DDNS[i].Token == "********" {
				incoming.DDNS[i].Token = prevTokens[incoming.DDNS[i].ID]
			}
		}
		incoming.Certificates = prev.Certificates
		if strings.TrimSpace(incoming.STUNCFToken) == "__CLEAR__" {
			incoming.STUNCFToken = ""
		} else if strings.TrimSpace(incoming.STUNCFToken) == "" || strings.TrimSpace(incoming.STUNCFToken) == "********" {
			incoming.STUNCFToken = prev.STUNCFToken
		} else {
			incoming.STUNCFToken = strings.TrimSpace(incoming.STUNCFToken)
		}
		macIPs := collectLiveMACToIPMap()
		for i := range incoming.PortForwards {
			if incoming.PortForwards[i].ID == "" {
				incoming.PortForwards[i].ID = fmt.Sprintf("pf-%d-%d", time.Now().UnixMilli(), i)
			}
			incoming.PortForwards[i].TargetMAC = normalizeMAC(incoming.PortForwards[i].TargetMAC)
			if incoming.PortForwards[i].TargetIP == "" && incoming.PortForwards[i].TargetMAC != "" {
				incoming.PortForwards[i].TargetIP = macIPs[incoming.PortForwards[i].TargetMAC]
			}
		}
		seenSTUNPorts := map[string]string{}
		for i := range incoming.STUNTunnels {
			if incoming.STUNTunnels[i].ID == "" {
				incoming.STUNTunnels[i].ID = fmt.Sprintf("stun-%d-%d", time.Now().UnixMilli(), i)
			}
			if incoming.STUNTunnels[i].Protocol != "udp" {
				incoming.STUNTunnels[i].Protocol = "tcp"
			}
			if incoming.STUNTunnels[i].ListenPort < 1 || incoming.STUNTunnels[i].ListenPort > 65535 {
				externalAccessMu.Unlock()
				writeJSON(w, 400, map[string]any{"ok": false, "error": "STUN 本机端口必须在 1-65535 之间"})
				return
			}
			if incoming.STUNTunnels[i].Enabled {
				pkey := fmt.Sprintf("%s/%d", strings.ToUpper(incoming.STUNTunnels[i].Protocol), incoming.STUNTunnels[i].ListenPort)
				if prevName, dup := seenSTUNPorts[pkey]; dup {
					externalAccessMu.Unlock()
					writeJSON(w, 400, map[string]any{"ok": false, "error": fmt.Sprintf("STUN 本机端口 %s 冲突（与规则「%s」重复），请为每条已启用规则分配不同端口", pkey, prevName)})
					return
				}
				seenSTUNPorts[pkey] = incoming.STUNTunnels[i].Name
			}
			if _, _, serr := net.SplitHostPort(strings.TrimSpace(incoming.STUNTunnels[i].TargetAddr)); serr != nil {
				externalAccessMu.Unlock()
				writeJSON(w, 400, map[string]any{"ok": false, "error": "STUN 转发目标格式必须为 IP:端口（如 127.0.0.1:55556）"})
				return
			}
			stunHost, herr := normalizeSTUNPublicHost(incoming.STUNTunnels[i].PublicHost)
			if herr != nil {
				externalAccessMu.Unlock()
				writeJSON(w, 400, map[string]any{"ok": false, "error": herr.Error()})
				return
			}
			incoming.STUNTunnels[i].PublicHost = stunHost
			redirHost, rerr := normalizeSTUNPublicHost(incoming.STUNTunnels[i].RedirectHost)
			if rerr != nil {
				externalAccessMu.Unlock()
				writeJSON(w, 400, map[string]any{"ok": false, "error": "302 跳转" + rerr.Error()})
				return
			}
			if redirHost != "" && net.ParseIP(redirHost) != nil {
				externalAccessMu.Unlock()
				writeJSON(w, 400, map[string]any{"ok": false, "error": "302 跳转地址必须填写域名（如 go.example.com），不能填写纯 IP"})
				return
			}
			incoming.STUNTunnels[i].RedirectHost = redirHost
			if strings.ToLower(strings.TrimSpace(incoming.STUNTunnels[i].RedirectScheme)) == "https" {
				incoming.STUNTunnels[i].RedirectScheme = "https"
			} else {
				incoming.STUNTunnels[i].RedirectScheme = "http"
			}
			if srv := strings.TrimSpace(incoming.STUNTunnels[i].STUNServer); srv != "" {
				if hasUnsafeLineChars(srv) {
					externalAccessMu.Unlock()
					writeJSON(w, 400, map[string]any{"ok": false, "error": "自定义 STUN 服务器地址包含非法字符"})
					return
				}
				if !strings.Contains(srv, ":") {
					srv += ":3478"
				}
				sh, sp, serr := net.SplitHostPort(srv)
				pnum, perr := strconv.Atoi(sp)
				if serr != nil || perr != nil || strings.TrimSpace(sh) == "" || pnum < 1 || pnum > 65535 {
					externalAccessMu.Unlock()
					writeJSON(w, 400, map[string]any{"ok": false, "error": "自定义 STUN 服务器格式必须为 域名:端口 或 IP:端口（端口 1-65535）"})
					return
				}
				incoming.STUNTunnels[i].STUNServer = srv
			}
			if err := validateSTUNWebhookURL(incoming.STUNTunnels[i].WebhookURL); err != nil {
				externalAccessMu.Unlock()
				writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			incoming.STUNTunnels[i].NotifyMode = normalizeSTUNNotifyMode(incoming.STUNTunnels[i].NotifyMode)
			if isSTUNNotifyClientMode(incoming.STUNTunnels[i].NotifyMode) {
				if err := validateSTUNNotifyURL(incoming.STUNTunnels[i].NotifyURL); err != nil {
					externalAccessMu.Unlock()
					writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
					return
				}
			}
			if incoming.STUNTunnels[i].NotifyPassword == "" || incoming.STUNTunnels[i].NotifyPassword == "********" {
				for _, pr := range prev.STUNTunnels {
					if pr.ID == incoming.STUNTunnels[i].ID {
						incoming.STUNTunnels[i].NotifyPassword = pr.NotifyPassword
					}
				}
			} else if incoming.STUNTunnels[i].NotifyPassword == "__CLEAR__" {
				incoming.STUNTunnels[i].NotifyPassword = ""
			}
		}
		// Detect removed / disabled / changed STUN redirect hosts for Cloudflare 302 cleanup
		activeRedirKeys := map[string]bool{}
		for _, nr := range incoming.STUNTunnels {
			if nr.Enabled && strings.TrimSpace(nr.RedirectHost) != "" {
				activeRedirKeys[nr.ID+"|"+strings.ToLower(strings.TrimSpace(nr.RedirectHost))] = true
			}
		}
		var staleRedirects []STUNTunnelRule
		for _, or := range prev.STUNTunnels {
			if or.Enabled && strings.TrimSpace(or.RedirectHost) != "" {
				k := or.ID + "|" + strings.ToLower(strings.TrimSpace(or.RedirectHost))
				if !activeRedirKeys[k] {
					staleRedirects = append(staleRedirects, or)
				}
			}
		}
		if err := validateReverseProxyPorts(incoming.ProxyListener); err != nil {
			externalAccessMu.Unlock()
			writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		cfTokenUpdated := incoming.STUNCFToken != "" && incoming.STUNCFToken != prev.STUNCFToken
		err := saveExternalAccessState(incoming)
		saved := loadExternalAccessState()
		externalAccessMu.Unlock()
		if err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		reconcileReverseProxyServers()
		reconcilePortForwardRunners()
		reconcileSTUNRunners()
		for _, sr := range staleRedirects {
			go removeSTUNCloudflareRedirect(sr)
		}
		if cfTokenUpdated {
			go resyncActiveSTUNRedirects()
		}
		writeJSON(w, 200, map[string]any{"ok": true, "revision": externalAccessRevision(saved)})

	case strings.HasPrefix(sub, "cftunnel/"):
		handleCFTunnelSubAPI(w, r, strings.TrimPrefix(sub, "cftunnel/"))

	case sub == "stun/nat-test" && (r.Method == http.MethodGet || r.Method == http.MethodPost):
		writeJSON(w, 200, detectNATType())

	case sub == "stun/test-webhook" && r.Method == http.MethodPost:
		var req struct {
			Rule STUNTunnelRule `json:"rule"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 64*1024)).Decode(&req); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "invalid json"})
			return
		}
		stMsg, err := fireSTUNWebhook(req.Rule, "203.0.113.10", 54321)
		if err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "status": stMsg})

	case sub == "stun/test-notify" && r.Method == http.MethodPost:
		var req struct {
			Rule STUNTunnelRule `json:"rule"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 64*1024)).Decode(&req); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "invalid json"})
			return
		}
		if req.Rule.NotifyPassword == "" || req.Rule.NotifyPassword == "********" {
			externalAccessMu.RLock()
			for _, pr := range loadExternalAccessState().STUNTunnels {
				if pr.ID == req.Rule.ID {
					req.Rule.NotifyPassword = pr.NotifyPassword
				}
			}
			externalAccessMu.RUnlock()
		}
		stMsg, err := testSTUNNotify(req.Rule)
		if err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "status": stMsg})

	case sub == "ddns/run" && r.Method == http.MethodPost:
		tasks := runAllDDNSTasks(true)
		for i := range tasks {
			if tasks[i].Token != "" {
				tasks[i].Token = "********"
			}
		}
		writeJSON(w, 200, map[string]any{"ok": true, "ddns": tasks})

	case sub == "certs/import" && r.Method == http.MethodPost:
		var req struct {
			Name    string `json:"name"`
			CertPEM string `json:"cert_pem"`
			KeyPEM  string `json:"key_pem"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 512*1024)).Decode(&req); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "JSON 错误"})
			return
		}
		mc, err := storeCertificateMaterial("", req.Name, "imported", []byte(req.CertPEM), []byte(req.KeyPEM), "", false)
		if err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		externalAccessMu.Lock()
		st := loadExternalAccessState()
		st.Certificates = append(st.Certificates, mc)
		_ = saveExternalAccessState(st)
		externalAccessMu.Unlock()
		reloadSNICertCache()
		writeJSON(w, 200, map[string]any{"ok": true, "cert": mc})

	case sub == "certs/selfsign" && r.Method == http.MethodPost:
		var req struct {
			Name    string   `json:"name"`
			Domains []string `json:"domains"`
			Days    int      `json:"days"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 64*1024)).Decode(&req); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "JSON 错误"})
			return
		}
		var doms []string
		for _, d := range req.Domains {
			if s := strings.TrimSpace(d); s != "" {
				doms = append(doms, s)
			}
		}
		cp, kp, err := generateSelfSignedCertPEM(doms, req.Days)
		if err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		mc, err := storeCertificateMaterial("", req.Name, "selfsigned", cp, kp, "", false)
		if err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		externalAccessMu.Lock()
		st := loadExternalAccessState()
		st.Certificates = append(st.Certificates, mc)
		_ = saveExternalAccessState(st)
		externalAccessMu.Unlock()
		reloadSNICertCache()
		writeJSON(w, 200, map[string]any{"ok": true, "cert": mc})

	case sub == "certs/acme" && r.Method == http.MethodPost:
		var req struct {
			Domain  string `json:"domain"`
			CFToken string `json:"cf_token"`
			Email   string `json:"email"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 64*1024)).Decode(&req); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "JSON 错误"})
			return
		}
		dom := strings.TrimSpace(req.Domain)
		tok := strings.TrimSpace(req.CFToken)
		if dom == "" || tok == "" {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "请填写域名与 Cloudflare DNS API Token"})
			return
		}
		validDomRe := regexp.MustCompile(`^(\*\.)?[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?(\.[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)+$`)
		if !validDomRe.MatchString(dom) {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "域名格式不合法"})
			return
		}
		homeDir := panelHomeDir()
		acmeBin := filepath.Join(homeDir, ".acme.sh", "acme.sh")
		if _, serr := os.Stat(acmeBin); serr != nil {
			// Bootstrap acme.sh from a pinned release tag after verifying its
			// Git blob digest; never pipe a moving remote script into sh.
			email := strings.TrimSpace(req.Email)
			if email == "" {
				email = "admin@" + strings.TrimPrefix(dom, "*.")
			}
			validEmailRe := regexp.MustCompile(`^[a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}$`)
			if !validEmailRe.MatchString(email) {
				writeJSON(w, 400, map[string]any{"ok": false, "error": "邮箱格式不合法"})
				return
			}
			instCtx, instCancel := context.WithTimeout(r.Context(), 90*time.Second)
			ierr := installAcmeShVerified(instCtx, email, acmeBin)
			instCancel()
			if ierr != nil {
				writeJSON(w, 200, map[string]any{"ok": false, "error": ierr.Error()})
				return
			}
		}
		tmpCertDir, err := os.MkdirTemp("", "mam-acme-*")
		if err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		defer os.RemoveAll(tmpCertDir)
		certOut := filepath.Join(tmpCertDir, "fullchain.pem")
		keyOut := filepath.Join(tmpCertDir, "privkey.pem")

		args := []string{"--issue", "--dns", "dns_cf", "-d", dom, "--server", "letsencrypt", "--keylength", "ec-384", "--fullchain-file", certOut, "--key-file", keyOut}
		if strings.HasPrefix(dom, "*.") {
			rootDom := strings.TrimPrefix(dom, "*.")
			args = []string{"--issue", "--dns", "dns_cf", "-d", rootDom, "-d", dom, "--server", "letsencrypt", "--keylength", "ec-384", "--fullchain-file", certOut, "--key-file", keyOut}
		}
		ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
		cmd := exec.CommandContext(ctx, acmeBin, args...)
		cmd.Env = append(os.Environ(), "CF_Token="+tok)
		out, cerr := cmd.CombinedOutput()
		cancel()
		if cerr != nil {
			msg := strings.TrimSpace(string(out))
			if len(msg) > 400 {
				msg = msg[len(msg)-400:]
			}
			writeJSON(w, 200, map[string]any{"ok": false, "error": "ACME 签发失败: " + msg})
			return
		}
		cp, _ := os.ReadFile(certOut)
		kp, _ := os.ReadFile(keyOut)
		mc, err := storeCertificateMaterial("", dom, "acme", cp, kp, tok, true)
		if err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		externalAccessMu.Lock()
		st := loadExternalAccessState()
		st.Certificates = append(st.Certificates, mc)
		_ = saveExternalAccessState(st)
		externalAccessMu.Unlock()
		reloadSNICertCache()
		mc.CFToken = "********"
		writeJSON(w, 200, map[string]any{"ok": true, "cert": mc})

	case strings.HasPrefix(sub, "certs/") && r.Method == http.MethodDelete:
		id := strings.TrimPrefix(sub, "certs/")
		externalAccessMu.Lock()
		st := loadExternalAccessState()
		var next []ManagedCertificate
		for _, c := range st.Certificates {
			if c.ID == id {
				_ = os.Remove(c.CertFile)
				_ = os.Remove(c.KeyFile)
				continue
			}
			next = append(next, c)
		}
		st.Certificates = next
		_ = saveExternalAccessState(st)
		externalAccessMu.Unlock()
		reloadSNICertCache()
		writeJSON(w, 200, map[string]any{"ok": true})

	default:
		writeJSON(w, 404, map[string]any{"ok": false, "error": "unknown external endpoint"})
	}
}
