package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ============================================================================
// Pure-Go Native STUN NAT Traversal (Lucky STUN Equivalent)
//   - RFC 5389 STUN Binding Request / XOR-MAPPED-ADDRESS parser
//   - TCP & UDP hole punching with SO_REUSEADDR + SO_REUSEPORT + keepalive
//   - Built-in traffic forwarder to local/LAN targets
//   - One-click NAT type detection (Cone vs Symmetric)
//   - Webhook notification on public IP:Port change (with SSRF guard)
// ============================================================================

const (
	stunMagicCookie uint32 = 0x2112A442
	stunMsgBindReq  uint16 = 0x0001
	stunMsgBindResp uint16 = 0x0101
	stunAttrMapped  uint16 = 0x0001
	stunAttrXorMap  uint16 = 0x0020
)

var defaultUDPSTUNServers = []string{
	"stun.miwifi.com:3478",
	"stun.chat.bilibili.com:3478",
	"stun.hitv.com:3478",
	"stun.cloudflare.com:3478",
}

var defaultTCPSTUNServers = []string{
	"stun.hot-chilli.net:3478",
	"stun.nextcloud.com:443",
	"turn.cloudflare.com:3478",
	"fwa.lifesizecloud.com:3478",
	"stun.sipnet.net:3478",
}

// resolveSTUNAddr resolves a STUN host:port to a real IPv4 address, bypassing
// local Fake-IP (198.18.0.0/15) by falling back to direct domestic DNS (223.5.5.5:53)
// so STUN hole-punching always exits via the real physical WAN instead of the proxy TUN.
func resolveSTUNAddr(ctx context.Context, server, physIface string) (string, error) {
	host, port, err := net.SplitHostPort(strings.TrimSpace(server))
	if err != nil {
		return "", err
	}
	if ip := net.ParseIP(host); ip != nil && ip.To4() != nil {
		return net.JoinHostPort(ip.To4().String(), port), nil
	}
	// First try direct domestic DNS bound to physical interface & physical IPv4 (bypasses Mihomo/sing-box utun)
	physIP := net.ParseIP(detectPhysicalIPv4())
	r := &net.Resolver{
		PreferGo: true,
		Dial: func(dctx context.Context, network, address string) (net.Conn, error) {
			d := &net.Dialer{Timeout: 2500 * time.Millisecond, Control: stunSockReuseControl(physIface)}
			if physIP != nil {
				d.LocalAddr = &net.UDPAddr{IP: physIP}
			}
			return d.DialContext(dctx, "udp4", "223.5.5.5:53")
		},
	}
	if ips, err := r.LookupIP(ctx, "ip4", host); err == nil {
		for _, ip := range ips {
			if v4 := ip.To4(); v4 != nil && !isFakeIPAddr(v4.String()) {
				return net.JoinHostPort(v4.String(), port), nil
			}
		}
	}
	// Fallback to system resolver if non-Fake-IP
	if ips, err := net.DefaultResolver.LookupIP(ctx, "ip4", host); err == nil {
		for _, ip := range ips {
			if v4 := ip.To4(); v4 != nil && !isFakeIPAddr(v4.String()) {
				return net.JoinHostPort(v4.String(), port), nil
			}
		}
	}
	return "", fmt.Errorf("无法解析 STUN 服务器真实 IPv4 (%s)", host)
}

type STUNTunnelRule struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Enabled          bool   `json:"enabled"`
	Protocol         string `json:"protocol"`                     // "tcp" | "udp"
	ListenPort       int    `json:"listen_port"`                  // Local source port shared by listener & STUN keepalive
	TargetAddr       string `json:"target_addr"`                  // e.g. 127.0.0.1:55556 or 192.168.1.10:8006
	PublicHost       string `json:"public_host,omitempty"`        // Optional export host/domain associated with this tunnel
	SyncDNSA         bool   `json:"sync_dns_a,omitempty"`         // Optional: auto-update Cloudflare A record to STUN public IP
	RedirectHost     string `json:"redirect_host,omitempty"`      // Optional: Cloudflare fixed 302 redirect domain (e.g. go.example.com)
	RedirectScheme   string `json:"redirect_scheme,omitempty"`    // "http" | "https" (default "http")
	RouterSynced     bool   `json:"router_synced,omitempty"`      // Persisted flag set when synced to main router
	RouterSyncedAt   string `json:"router_synced_at,omitempty"`   // Timestamp of last router sync
	RouterSyncedType string `json:"router_synced_type,omitempty"` // e.g. routeros / ikuai / openwrt
	STUNServer       string `json:"stun_server"`                  // Optional; defaults to stun.miwifi.com:3478
	KeepAliveSec     int    `json:"keepalive_sec"`                // Default 25s
	WebhookURL       string `json:"webhook_url"`                  // Optional; notified when public IP:Port changes
	WebhookBody      string `json:"webhook_body"`                 // Optional template with #{ip} #{port} #{addr} #{name} #{proto}
	// 联动通知: "" (legacy: webhook if WebhookURL set) | "webhook" | "qbittorrent" | "transmission"
	NotifyMode     string `json:"notify_mode,omitempty"`
	NotifyURL      string `json:"notify_url,omitempty"`      // qB/TR WebUI base URL, e.g. http://192.168.1.20:8080
	NotifyUsername string `json:"notify_username,omitempty"` // Optional; empty = no auth
	NotifyPassword string `json:"notify_password,omitempty"` // Secret: stored in external-access.json (0600), masked in API
}

type STUNTunnelStatus struct {
	Running          bool   `json:"running"`
	PublicIP         string `json:"public_ip"`
	PublicPort       int    `json:"public_port"`
	PublicAddr       string `json:"public_addr"`
	LastBeatAt       string `json:"last_beat_at,omitempty"`
	LastChangeAt     string `json:"last_change_at,omitempty"`
	LastWebhook      string `json:"last_webhook,omitempty"`
	LastNotify       string `json:"last_notify,omitempty"`
	LastDNSSync      string `json:"last_dns_sync,omitempty"`
	LastRedirectSync string `json:"last_redirect_sync,omitempty"`
	LastError        string `json:"last_error,omitempty"`
	ActiveConns      int64  `json:"active_conns"`
	RxBytes          uint64 `json:"rx_bytes"`
	TxBytes          uint64 `json:"tx_bytes"`
}

type NATTestResult struct {
	OK             bool   `json:"ok"`
	NATType        string `json:"nat_type"` // "Cone NAT (NAT1-3 · 支持尝试 STUN 打洞)" | "Symmetric (对称型 / NAT4 · 不支持 STUN)"
	Punchable      bool   `json:"punchable"`
	PublicIP       string `json:"public_ip"`
	Mapping1       string `json:"mapping_1"`
	Mapping2       string `json:"mapping_2"`
	Server1        string `json:"server_1"`
	Server2        string `json:"server_2"`
	PhysIface      string `json:"phys_iface"`
	Recommendation string `json:"recommendation"`
	Error          string `json:"error,omitempty"`
}

type stunRunner struct {
	rule     STUNTunnelRule
	cancel   context.CancelFunc
	tcpLn    net.Listener
	udpPC    net.PacketConn
	keepConn net.Conn

	mu               sync.RWMutex
	running          bool
	publicIP         string
	publicPort       int
	lastBeatAt       string
	lastChangeAt     string
	lastWebhook      string
	lastNotify       string
	lastDNSSync      string
	lastRedirectSync string
	lastError        string
	activeConns      atomic.Int64
	rxBytes          atomic.Uint64
	txBytes          atomic.Uint64
}

var (
	stunRunnersMu sync.Mutex
	stunRunners   = map[string]*stunRunner{}
)

// --- RFC 5389 STUN Wire Protocol ---

func buildSTUNBindingRequest() ([]byte, [12]byte) {
	pkt := make([]byte, 20)
	binary.BigEndian.PutUint16(pkt[0:2], stunMsgBindReq)
	binary.BigEndian.PutUint16(pkt[2:4], 0)
	binary.BigEndian.PutUint32(pkt[4:8], stunMagicCookie)
	var txID [12]byte
	_, _ = rand.Read(txID[:])
	copy(pkt[8:20], txID[:])
	return pkt, txID
}

func parseSTUNBindingResponse(pkt []byte, expectedTxID [12]byte) (net.IP, int, error) {
	if len(pkt) < 20 {
		return nil, 0, fmt.Errorf("STUN 响应过短 (%d 字节)", len(pkt))
	}
	msgType := binary.BigEndian.Uint16(pkt[0:2])
	msgLen := int(binary.BigEndian.Uint16(pkt[2:4]))
	cookie := binary.BigEndian.Uint32(pkt[4:8])
	if msgType != stunMsgBindResp || cookie != stunMagicCookie {
		return nil, 0, fmt.Errorf("非有效 STUN Binding 响应")
	}
	if !bytes.Equal(pkt[8:20], expectedTxID[:]) {
		return nil, 0, fmt.Errorf("STUN Transaction ID 不匹配")
	}
	end := 20 + msgLen
	if end > len(pkt) {
		end = len(pkt)
	}
	var fallbackIP net.IP
	var fallbackPort int
	off := 20
	for off+4 <= end {
		attrType := binary.BigEndian.Uint16(pkt[off : off+2])
		attrLen := int(binary.BigEndian.Uint16(pkt[off+2 : off+4]))
		off += 4
		if off+attrLen > end {
			break
		}
		val := pkt[off : off+attrLen]
		if attrType == stunAttrXorMap && len(val) >= 8 {
			fam := val[1]
			xPort := binary.BigEndian.Uint16(val[2:4]) ^ uint16(stunMagicCookie>>16)
			if fam == 0x01 && len(val) >= 8 {
				ip := make(net.IP, 4)
				cookieBytes := pkt[4:8]
				for i := 0; i < 4; i++ {
					ip[i] = val[4+i] ^ cookieBytes[i]
				}
				return ip, int(xPort), nil
			}
			if fam == 0x02 && len(val) >= 20 {
				ip := make(net.IP, 16)
				mask := pkt[4:20]
				for i := 0; i < 16; i++ {
					ip[i] = val[4+i] ^ mask[i]
				}
				return ip, int(xPort), nil
			}
		} else if attrType == stunAttrMapped && len(val) >= 8 {
			fam := val[1]
			port := int(binary.BigEndian.Uint16(val[2:4]))
			if fam == 0x01 {
				fallbackIP = net.IPv4(val[4], val[5], val[6], val[7])
				fallbackPort = port
			} else if fam == 0x02 && len(val) >= 20 {
				ip := make(net.IP, 16)
				copy(ip, val[4:20])
				fallbackIP = ip
				fallbackPort = port
			}
		}
		// Attributes are padded to 4-byte boundaries
		pad := (4 - (attrLen % 4)) % 4
		off += attrLen + pad
	}
	if fallbackIP != nil && fallbackPort > 0 {
		return fallbackIP, fallbackPort, nil
	}
	return nil, 0, fmt.Errorf("STUN 响应中未找到映射地址属性")
}

func stunQueryOnTCPConn(conn net.Conn) (net.IP, int, error) {
	_ = conn.SetDeadline(time.Now().Add(4 * time.Second))
	req, txID := buildSTUNBindingRequest()
	if _, err := conn.Write(req); err != nil {
		return nil, 0, err
	}
	buf := make([]byte, 512)
	n, err := conn.Read(buf)
	if err != nil {
		return nil, 0, err
	}
	_ = conn.SetDeadline(time.Time{})
	return parseSTUNBindingResponse(buf[:n], txID)
}

func stunQueryTCPFromPort(ctx context.Context, localPort int, server, physIface string) (net.IP, int, net.Conn, error) {
	if strings.TrimSpace(server) == "" {
		server = defaultTCPSTUNServers[0]
	}
	resolved, err := resolveSTUNAddr(ctx, server, physIface)
	if err != nil {
		return nil, 0, nil, err
	}
	localIP := net.IPv4zero
	if physIP := net.ParseIP(detectPhysicalIPv4()); physIP != nil {
		localIP = physIP
	}
	d := &net.Dialer{
		Timeout:   4 * time.Second,
		KeepAlive: 15 * time.Second,
		LocalAddr: &net.TCPAddr{IP: localIP, Port: localPort},
		Control:   stunSockReuseControl(physIface),
	}
	conn, err := d.DialContext(ctx, "tcp4", resolved)
	if err != nil {
		return nil, 0, nil, err
	}
	if tc, ok := conn.(*net.TCPConn); ok {
		_ = tc.SetKeepAlive(true)
		_ = tc.SetKeepAlivePeriod(15 * time.Second)
	}
	ip, port, err := stunQueryOnTCPConn(conn)
	if err != nil {
		_ = conn.Close()
		return nil, 0, nil, err
	}
	// Keep the outbound TCP connection open (no FIN) so carrier CGNAT preserves the hole mapping!
	return ip, port, conn, nil
}

func stunQueryUDPConn(pc net.PacketConn, server, physIface string) (net.IP, int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	resolved, err := resolveSTUNAddr(ctx, server, physIface)
	if err != nil {
		return nil, 0, err
	}
	raddr, err := net.ResolveUDPAddr("udp4", resolved)
	if err != nil {
		return nil, 0, err
	}
	req, txID := buildSTUNBindingRequest()
	if _, err := pc.WriteTo(req, raddr); err != nil {
		return nil, 0, err
	}
	_ = pc.SetReadDeadline(time.Now().Add(3 * time.Second))
	buf := make([]byte, 512)
	for i := 0; i < 4; i++ {
		n, _, rerr := pc.ReadFrom(buf)
		if rerr != nil {
			return nil, 0, rerr
		}
		if ip, port, perr := parseSTUNBindingResponse(buf[:n], txID); perr == nil {
			return ip, port, nil
		}
	}
	return nil, 0, fmt.Errorf("未收到匹配的 UDP STUN 响应")
}

func stunQueryUDPChangeRequest(pc net.PacketConn, server, physIface string, changeIP, changePort bool) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	resolved, err := resolveSTUNAddr(ctx, server, physIface)
	if err != nil {
		return false
	}
	raddr, err := net.ResolveUDPAddr("udp4", resolved)
	if err != nil {
		return false
	}
	var flags uint32
	if changeIP {
		flags |= 0x04
	}
	if changePort {
		flags |= 0x02
	}
	// RFC 3489/5780 CHANGE-REQUEST attribute (0x0003, len=4)
	baseReq, txID := buildSTUNBindingRequest()
	req := make([]byte, 28)
	copy(req[:20], baseReq)
	binary.BigEndian.PutUint16(req[2:4], 8) // 4B attr header + 4B flags
	binary.BigEndian.PutUint16(req[20:22], 0x0003)
	binary.BigEndian.PutUint16(req[22:24], 4)
	binary.BigEndian.PutUint32(req[24:28], flags)

	if _, err := pc.WriteTo(req, raddr); err != nil {
		return false
	}
	_ = pc.SetReadDeadline(time.Now().Add(1800 * time.Millisecond))
	buf := make([]byte, 512)
	for i := 0; i < 3; i++ {
		n, _, rerr := pc.ReadFrom(buf)
		if rerr != nil {
			return false
		}
		if _, _, perr := parseSTUNBindingResponse(buf[:n], txID); perr == nil {
			return true
		}
	}
	return false
}

func detectNATType() NATTestResult {
	physIface := detectPhysicalIface()
	res := NATTestResult{PhysIface: physIface}
	lc := net.ListenConfig{Control: stunSockReuseControl(physIface)}
	bindAddr := "0.0.0.0:0"
	if physIP := detectPhysicalIPv4(); physIP != "" {
		bindAddr = physIP + ":0"
	}
	pc, err := lc.ListenPacket(context.Background(), "udp4", bindAddr)
	if err != nil {
		res.Error = "无法创建 UDP 探测套接字: " + err.Error()
		return res
	}
	defer pc.Close()

	type hit struct {
		srv  string
		ip   net.IP
		port int
	}
	var hits []hit
	for _, srv := range defaultUDPSTUNServers {
		ip, port, qerr := stunQueryUDPConn(pc, srv, physIface)
		if qerr == nil && ip != nil && port > 0 {
			hits = append(hits, hit{srv: srv, ip: ip, port: port})
			if len(hits) >= 2 {
				break
			}
		}
	}
	if len(hits) == 0 {
		res.Error = "所有公网 STUN 服务器均无响应，请检查网络连通性"
		return res
	}
	res.OK = true
	res.PublicIP = hits[0].ip.String()
	res.Server1 = hits[0].srv
	res.Mapping1 = fmt.Sprintf("%s:%d", hits[0].ip.String(), hits[0].port)
	if len(hits) == 1 {
		res.NATType = "Unknown (单点 STUN 可达)"
		res.Punchable = true
		res.Recommendation = "仅 1 台 STUN 响应，建议直接建一条 TCP 测试规则验证外网连通性。"
		return res
	}
	res.Server2 = hits[1].srv
	res.Mapping2 = fmt.Sprintf("%s:%d", hits[1].ip.String(), hits[1].port)
	if hits[0].ip.String() == hits[1].ip.String() && hits[0].port == hits[1].port {
		// Further distinguish Full Cone (NAT1) vs Restricted / Port-Restricted Cone (NAT2/NAT3) via RFC 3489 CHANGE-REQUEST.
		filterSrv := hits[0].srv
		if stunQueryUDPChangeRequest(pc, filterSrv, physIface, true, true) {
			res.NATType = "Full Cone (NAT1 / 全锥型 · 完美支持 STUN 穿透)"
			res.Punchable = true
			res.Recommendation = "检测到真正的 NAT1 全锥型网络！可直接启用 STUN 穿透（旁路由部署时需在主路由将本地监听端口映射到本机，或开启 Full Cone）。"
		} else if stunQueryUDPChangeRequest(pc, filterSrv, physIface, false, true) {
			res.NATType = "Restricted Cone (NAT2 / 地址受限锥型)"
			res.Punchable = false
			res.Recommendation = "映射端口一致但外网陌生 IP 入站受限（NAT2）。请确认主路由已开启 Full Cone NAT/端口映射；若运营商侧即为 NAT2/NAT3，建议改用免公网的 Cloudflare Tunnel。"
		} else {
			res.NATType = "Port-Restricted Cone (NAT3 / 端口受限锥型)"
			res.Punchable = false
			res.Recommendation = "映射端口一致但外网陌生 IP/端口入站受限（NAT3）。若主路由未开 Full Cone 或运营商为大内网 NAT3，外网直连 STUN 会超时；建议主路由放行或直接使用 Cloudflare Tunnel。"
		}
	} else {
		res.NATType = "Symmetric (对称型 / NAT4 · 不支持 STUN 打洞)"
		res.Punchable = false
		res.Recommendation = "检测到对称型 NAT（访问不同目标端口会变化），STUN 穿透不可用；建议改用 Cloudflare Tunnel 或公网 IPv6 直连。"
	}
	return res
}

// --- Webhook Helper with SSRF Protection ---

func validateSTUNWebhookURL(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return fmt.Errorf("Webhook 地址必须为有效的 http:// 或 https:// URL")
	}
	if err := validateRouterBaseURL(raw); err != nil {
		return fmt.Errorf("Webhook 地址安全校验未通过: %s", strings.ReplaceAll(err.Error(), "主路由", "Webhook "))
	}
	return nil
}

func renderSTUNWebhookBody(tmpl string, rule STUNTunnelRule, ip string, port int) string {
	addr := fmt.Sprintf("%s:%d", ip, port)
	if strings.TrimSpace(tmpl) == "" {
		return fmt.Sprintf(`{"event":"stun_mapping_changed","name":%q,"protocol":%q,"ip":%q,"port":%d,"addr":%q}`,
			rule.Name, rule.Protocol, ip, port, addr)
	}
	r := strings.NewReplacer(
		"#{ip}", ip,
		"#{port}", fmt.Sprintf("%d", port),
		"#{addr}", addr,
		"#{name}", rule.Name,
		"#{proto}", strings.ToUpper(rule.Protocol),
	)
	return r.Replace(tmpl)
}

func fireSTUNWebhook(rule STUNTunnelRule, ip string, port int) (string, error) {
	u := strings.TrimSpace(rule.WebhookURL)
	if u == "" {
		return "", nil
	}
	if err := validateSTUNWebhookURL(u); err != nil {
		return "", err
	}
	bodyStr := renderSTUNWebhookBody(rule.WebhookBody, rule, ip, port)
	cli := newAdapterHTTPClient(false, 8*time.Second)
	req, err := http.NewRequest(http.MethodPost, u, strings.NewReader(bodyStr))
	if err != nil {
		return "", err
	}
	ct := "application/json"
	if !strings.HasPrefix(strings.TrimSpace(bodyStr), "{") && !strings.HasPrefix(strings.TrimSpace(bodyStr), "[") {
		ct = "text/plain; charset=utf-8"
	}
	req.Header.Set("Content-Type", ct)
	req.Header.Set("User-Agent", "mam-stun/1.5")
	resp, err := cli.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode >= 400 {
		return fmt.Sprintf("HTTP %d", resp.StatusCode), fmt.Errorf("Webhook 返回 HTTP %d", resp.StatusCode)
	}
	return fmt.Sprintf("HTTP %d (%s)", resp.StatusCode, time.Now().Format("15:04:05")), nil
}

// --- Runner Lifecycle ---

func findCloudflareCredsForHost(host string, tasks []DDNSTask) (token, zoneID string) {
	host = strings.ToLower(strings.TrimSpace(host))
	parts := strings.Split(host, ".")
	rootDom := host
	if len(parts) >= 2 {
		rootDom = parts[len(parts)-2] + "." + parts[len(parts)-1]
	}
	fallbackTok := ""
	for _, t := range tasks {
		if strings.ToLower(strings.TrimSpace(t.Provider)) != "cloudflare" {
			continue
		}
		tok := strings.TrimSpace(t.Token)
		if tok == "" {
			continue
		}
		if fallbackTok == "" {
			fallbackTok = tok
		}
		d := strings.ToLower(strings.TrimSpace(t.Domain))
		if d == host || strings.HasSuffix(d, "."+rootDom) || d == rootDom {
			return tok, strings.TrimSpace(t.ZoneID)
		}
	}
	return fallbackTok, ""
}

func syncSTUNCloudflareARecord(host, ip string) error {
	host = strings.TrimSpace(host)
	if host == "" || net.ParseIP(ip) == nil {
		return fmt.Errorf("域名或公网 IP 无效")
	}
	st := loadExternalAccessState()
	tok, zid := findCloudflareCredsForHost(host, st.DDNS)
	if tok == "" {
		return fmt.Errorf("未在「双栈 DDNS」中找到可用的 Cloudflare API Token")
	}
	return updateCloudflareDDNS(DDNSTask{
		Provider: "cloudflare",
		Domain:   host,
		Token:    tok,
		ZoneID:   zid,
		IPStack:  "ipv4",
	}, ip)
}

func upsertSTUNRedirectRules(existing []any, rule STUNTunnelRule, targetURL string) []any {
	rHost := strings.ToLower(strings.TrimSpace(rule.RedirectHost))
	tag := "[mam-stun:" + strings.TrimSpace(rule.ID) + "]"
	expr := fmt.Sprintf(`(http.host eq "%s")`, rHost)
	desc := fmt.Sprintf("%s %s -> %s", tag, strings.TrimSpace(rule.Name), targetURL)
	newRule := map[string]any{
		"action":      "redirect",
		"expression":  expr,
		"description": desc,
		"enabled":     true,
		"action_parameters": map[string]any{
			"from_value": map[string]any{
				"status_code": 302,
				"target_url": map[string]any{
					"value": targetURL,
				},
				"preserve_query_string": true,
			},
		},
	}
	out := make([]any, 0, len(existing)+1)
	replaced := false
	for _, item := range existing {
		m, ok := item.(map[string]any)
		if !ok {
			out = append(out, item)
			continue
		}
		d, _ := m["description"].(string)
		e, _ := m["expression"].(string)
		if (rule.ID != "" && strings.Contains(d, tag)) || strings.EqualFold(strings.TrimSpace(e), expr) {
			if !replaced {
				out = append(out, newRule)
				replaced = true
			}
			continue
		}
		out = append(out, item)
	}
	if !replaced {
		out = append(out, newRule)
	}
	return out
}

func resolveSTUNCFRedirectCreds(redirectHost string) (token, zoneID string) {
	st := loadExternalAccessState()
	ddnsTok, ddnsZone := findCloudflareCredsForHost(redirectHost, st.DDNS)
	if tok := strings.TrimSpace(st.STUNCFToken); tok != "" {
		return tok, ddnsZone
	}
	if ddnsTok != "" {
		return ddnsTok, ddnsZone
	}
	cfCfg := loadCFTunnelConfig()
	if tok := strings.TrimSpace(cfCfg.APIToken); tok != "" {
		return tok, ""
	}
	return "", ""
}

func ensureCFProxiedPlaceholderDNS(apiToken, zoneID, host string) error {
	raw, err := cfTunnelAPIRequest(apiToken, http.MethodGet, fmt.Sprintf("/zones/%s/dns_records?name=%s", zoneID, url.QueryEscape(host)), nil)
	if err != nil {
		return err
	}
	var lr struct {
		Result []struct {
			ID      string `json:"id"`
			Type    string `json:"type"`
			Proxied bool   `json:"proxied"`
		} `json:"result"`
	}
	if json.Unmarshal(raw, &lr) == nil && len(lr.Result) > 0 {
		for _, rec := range lr.Result {
			if rec.Proxied {
				return nil
			}
		}
		return fmt.Errorf("域名 %s 的 DNS 记录未开启小黄云代理，请在 Cloudflare 开启代理（Proxied）以使 302 跳转生效", host)
	}
	// Create Cloudflare recommended proxied AAAA 100:: placeholder record so edge handles HTTPS & 302 redirect
	_, cerr := cfTunnelAPIRequest(apiToken, http.MethodPost, fmt.Sprintf("/zones/%s/dns_records", zoneID), map[string]any{
		"type":    "AAAA",
		"name":    host,
		"content": "100::",
		"ttl":     1,
		"proxied": true,
		"comment": "m@m STUN 302 固定跳转占位记录（保持小黄云开启）",
	})
	return cerr
}

var stunCFRedirectMu sync.Mutex

func removeSTUNRedirectRules(existing []any, rule STUNTunnelRule) ([]any, bool) {
	rHost := strings.ToLower(strings.TrimSpace(rule.RedirectHost))
	tag := "[mam-stun:" + strings.TrimSpace(rule.ID) + "]"
	expr := ""
	if rHost != "" {
		expr = fmt.Sprintf(`(http.host eq "%s")`, rHost)
	}
	out := make([]any, 0, len(existing))
	removed := false
	for _, item := range existing {
		m, ok := item.(map[string]any)
		if !ok {
			out = append(out, item)
			continue
		}
		d, _ := m["description"].(string)
		e, _ := m["expression"].(string)
		if (rule.ID != "" && strings.Contains(d, tag)) || (expr != "" && strings.EqualFold(strings.TrimSpace(e), expr)) {
			removed = true
			continue
		}
		out = append(out, item)
	}
	return out, removed
}

func removeSTUNCloudflareRedirect(rule STUNTunnelRule) {
	rHost := strings.ToLower(strings.TrimSpace(rule.RedirectHost))
	if rHost == "" {
		return
	}
	stunCFRedirectMu.Lock()
	defer stunCFRedirectMu.Unlock()

	tok, zoneID := resolveSTUNCFRedirectCreds(rHost)
	if tok == "" {
		return
	}
	if zoneID == "" {
		zid, zerr := cfFindZoneForHostname(tok, rHost)
		if zerr != nil {
			return
		}
		zoneID = zid
	}
	ep := fmt.Sprintf("/zones/%s/rulesets/phases/http_request_dynamic_redirect/entrypoint", zoneID)
	raw, err := cfTunnelAPIRequest(tok, http.MethodGet, ep, nil)
	if err != nil {
		return
	}
	var rs struct {
		Result struct {
			Rules []any `json:"rules"`
		} `json:"result"`
	}
	if json.Unmarshal(raw, &rs) != nil || len(rs.Result.Rules) == 0 {
		return
	}
	kept, removed := removeSTUNRedirectRules(rs.Result.Rules, rule)
	if !removed {
		return
	}
	payload := map[string]any{
		"name":        "default",
		"description": "m@m Gateway managed STUN 302 redirects",
		"rules":       kept,
	}
	if _, uerr := cfTunnelAPIRequest(tok, http.MethodPut, ep, payload); uerr != nil {
		appendSTUNLog(rule.Name, fmt.Sprintf("清理过期 CF 302 规则失败 (%s): %v", rHost, uerr))
		return
	}
	appendSTUNLog(rule.Name, fmt.Sprintf("已清理过期 CF 302 跳转规则：https://%s", rHost))
}

func resyncActiveSTUNRedirects() {
	stunRunnersMu.Lock()
	runners := make([]*stunRunner, 0, len(stunRunners))
	for _, rn := range stunRunners {
		runners = append(runners, rn)
	}
	stunRunnersMu.Unlock()

	for _, rn := range runners {
		rn.mu.RLock()
		rule := rn.rule
		ip := rn.publicIP
		port := rn.publicPort
		rn.mu.RUnlock()
		if strings.TrimSpace(rule.RedirectHost) == "" || ip == "" || port <= 0 {
			continue
		}
		go func(r *stunRunner, rl STUNTunnelRule, pubIP string, pubPort int) {
			err := syncSTUNCloudflareRedirect(rl, pubIP, pubPort)
			r.mu.Lock()
			if err != nil {
				r.lastRedirectSync = "失败: " + err.Error()
				appendSTUNLog(rl.Name, fmt.Sprintf("CF 302 跳转重同步失败 (%s): %v", rl.RedirectHost, err))
			} else {
				r.lastRedirectSync = "302已同步 (" + time.Now().Format("15:04:05") + ")"
				appendSTUNLog(rl.Name, fmt.Sprintf("CF 302 跳转已随新 Token 自动同步：https://%s", rl.RedirectHost))
			}
			r.mu.Unlock()
		}(rn, rule, ip, port)
	}
}

func syncSTUNCloudflareRedirect(rule STUNTunnelRule, ip string, port int) error {
	rHost := strings.ToLower(strings.TrimSpace(rule.RedirectHost))
	if rHost == "" || port <= 0 {
		return fmt.Errorf("跳转域名或公网端口无效")
	}
	stunCFRedirectMu.Lock()
	defer stunCFRedirectMu.Unlock()

	tok, zoneID := resolveSTUNCFRedirectCreds(rHost)
	if tok == "" {
		return fmt.Errorf("未配置 Cloudflare API Token（请在 STUN 上方填写 CF 302 Token，或在双栈 DDNS/CF Tunnel 配置）")
	}
	if zoneID == "" {
		zid, zerr := cfFindZoneForHostname(tok, rHost)
		if zerr != nil {
			return zerr
		}
		zoneID = zid
	}

	scheme := strings.ToLower(strings.TrimSpace(rule.RedirectScheme))
	if scheme != "https" {
		scheme = "http"
	}
	targetHost := strings.TrimSpace(rule.PublicHost)
	if targetHost == "" {
		targetHost = ip
	}
	targetURL := fmt.Sprintf("%s://%s:%d", scheme, targetHost, port)

	ep := fmt.Sprintf("/zones/%s/rulesets/phases/http_request_dynamic_redirect/entrypoint", zoneID)
	var existingRules []any
	if raw, err := cfTunnelAPIRequest(tok, http.MethodGet, ep, nil); err == nil {
		var rs struct {
			Result struct {
				Rules []any `json:"rules"`
			} `json:"result"`
		}
		if json.Unmarshal(raw, &rs) == nil {
			existingRules = rs.Result.Rules
		}
	}
	merged := upsertSTUNRedirectRules(existingRules, rule, targetURL)
	payload := map[string]any{
		"name":        "default",
		"description": "m@m Gateway managed STUN 302 redirects",
		"rules":       merged,
	}
	// Write Redirect Ruleset FIRST so insufficient Token permissions fail cleanly without leaving 522 placeholder DNS
	if _, uerr := cfTunnelAPIRequest(tok, http.MethodPut, ep, payload); uerr != nil {
		return uerr
	}
	if derr := ensureCFProxiedPlaceholderDNS(tok, zoneID, rHost); derr != nil {
		appendSTUNLog(rule.Name, "CF 302 DNS 检查提示："+derr.Error())
	}
	return nil
}

func markSTUNTunnelsRouterSynced(routerType string, syncedKeys map[string]bool) {
	externalAccessMu.Lock()
	defer externalAccessMu.Unlock()
	st := loadExternalAccessState()
	changed := false
	now := time.Now().Format("2006-01-02 15:04:05")
	for i := range st.STUNTunnels {
		if !st.STUNTunnels[i].Enabled || st.STUNTunnels[i].ListenPort <= 0 {
			continue
		}
		if syncedKeys != nil {
			proto := strings.ToLower(strings.TrimSpace(st.STUNTunnels[i].Protocol))
			if proto != "udp" {
				proto = "tcp"
			}
			key := fmt.Sprintf("%s:%d", proto, st.STUNTunnels[i].ListenPort)
			if !syncedKeys[key] {
				if st.STUNTunnels[i].RouterSynced {
					st.STUNTunnels[i].RouterSynced = false
					changed = true
				}
				continue
			}
		}
		st.STUNTunnels[i].RouterSynced = true
		st.STUNTunnels[i].RouterSyncedAt = now
		st.STUNTunnels[i].RouterSyncedType = strings.ToUpper(strings.TrimSpace(routerType))
		changed = true
	}
	if changed {
		_ = saveExternalAccessState(st)
	}
}

var (
	stunLogsMu sync.Mutex
	stunLogs   []string
)

func appendSTUNLog(ruleName, msg string) {
	name := strings.TrimSpace(ruleName)
	if name == "" {
		name = "STUN"
	}
	line := fmt.Sprintf("[%s] [%s] %s", time.Now().Format("15:04:05"), name, msg)
	stunLogsMu.Lock()
	stunLogs = append(stunLogs, line)
	if len(stunLogs) > 100 {
		stunLogs = stunLogs[len(stunLogs)-100:]
	}
	stunLogsMu.Unlock()
}

func collectSTUNLogs() []string {
	stunLogsMu.Lock()
	defer stunLogsMu.Unlock()
	out := make([]string, len(stunLogs))
	copy(out, stunLogs)
	return out
}

func (rn *stunRunner) updateMapping(ip string, port int, viaServer string) {
	now := time.Now().Format("15:04:05")
	rn.mu.Lock()
	prevAddr := ""
	if rn.publicIP != "" && rn.publicPort > 0 {
		prevAddr = fmt.Sprintf("%s:%d", rn.publicIP, rn.publicPort)
	}
	ipChanged := (rn.publicIP != ip)
	changed := (ipChanged || rn.publicPort != port)
	rn.publicIP = ip
	rn.publicPort = port
	rn.lastBeatAt = now
	rn.lastError = ""
	if changed {
		rn.lastChangeAt = now
	}
	rule := rn.rule
	rn.mu.Unlock()

	if changed {
		newAddr := fmt.Sprintf("%s:%d", ip, port)
		viaTag := ""
		if strings.TrimSpace(viaServer) != "" {
			viaTag = "（经 " + strings.TrimSpace(viaServer) + "）"
		}
		if prevAddr == "" {
			appendSTUNLog(rule.Name, fmt.Sprintf("打洞成功：%s:%d → 公网 %s%s", strings.ToUpper(rule.Protocol), rule.ListenPort, newAddr, viaTag))
		} else {
			appendSTUNLog(rule.Name, fmt.Sprintf("公网映射变更：%s → %s%s", prevAddr, newAddr, viaTag))
		}
	}

	if changed && (isSTUNNotifyClientMode(rule.NotifyMode)) {
		go func() {
			st, err := fireSTUNNotifyWithRetry(rule, port)
			rn.mu.Lock()
			if err != nil {
				rn.lastNotify = "失败: " + err.Error()
				appendSTUNLog(rule.Name, "联动通知失败："+err.Error())
			} else {
				rn.lastNotify = st
				appendSTUNLog(rule.Name, "联动通知已同步 ("+st+")")
			}
			rn.mu.Unlock()
		}()
	}

	if changed && strings.TrimSpace(rule.WebhookURL) != "" && !isSTUNNotifyClientMode(rule.NotifyMode) {
		go func() {
			st, err := fireSTUNWebhook(rule, ip, port)
			rn.mu.Lock()
			if err != nil {
				rn.lastWebhook = "失败: " + err.Error()
				appendSTUNLog(rule.Name, "Webhook 推送失败："+err.Error())
			} else {
				rn.lastWebhook = "已推送 " + st
				appendSTUNLog(rule.Name, "Webhook 已推送 ("+st+")")
			}
			rn.mu.Unlock()
		}()
	}

	if ipChanged && rule.SyncDNSA && strings.TrimSpace(rule.PublicHost) != "" {
		go func() {
			err := syncSTUNCloudflareARecord(rule.PublicHost, ip)
			rn.mu.Lock()
			if err != nil {
				rn.lastDNSSync = "失败: " + err.Error()
				appendSTUNLog(rule.Name, fmt.Sprintf("Cloudflare A 记录同步失败 (%s): %v", rule.PublicHost, err))
			} else {
				rn.lastDNSSync = "A记录已同步 (" + time.Now().Format("15:04:05") + ")"
				appendSTUNLog(rule.Name, fmt.Sprintf("Cloudflare A 记录已同步：%s → %s", rule.PublicHost, ip))
			}
			rn.mu.Unlock()
		}()
	}

	if changed && strings.TrimSpace(rule.RedirectHost) != "" {
		go func() {
			err := syncSTUNCloudflareRedirect(rule, ip, port)
			rn.mu.Lock()
			if err != nil {
				rn.lastRedirectSync = "失败: " + err.Error()
				appendSTUNLog(rule.Name, fmt.Sprintf("CF 302 跳转更新失败 (%s): %v", rule.RedirectHost, err))
			} else {
				rn.lastRedirectSync = "302已同步 (" + time.Now().Format("15:04:05") + ")"
				targetHost := strings.TrimSpace(rule.PublicHost)
				if targetHost == "" {
					targetHost = ip
				}
				scheme := strings.ToLower(strings.TrimSpace(rule.RedirectScheme))
				if scheme != "https" {
					scheme = "http"
				}
				appendSTUNLog(rule.Name, fmt.Sprintf("CF 302 跳转已更新：https://%s → %s://%s:%d", rule.RedirectHost, scheme, targetHost, port))
			}
			rn.mu.Unlock()
		}()
	}
}

func (rn *stunRunner) setError(msg string) {
	rn.mu.Lock()
	prev := rn.lastError
	rn.lastError = msg
	name := rn.rule.Name
	rn.mu.Unlock()
	if msg != "" && msg != prev {
		appendSTUNLog(name, "异常："+msg)
	}
}

func (rn *stunRunner) snapshot() STUNTunnelStatus {
	rn.mu.RLock()
	defer rn.mu.RUnlock()
	addr := ""
	if rn.publicIP != "" && rn.publicPort > 0 {
		addr = fmt.Sprintf("%s:%d", rn.publicIP, rn.publicPort)
	}
	return STUNTunnelStatus{
		Running:          rn.running,
		PublicIP:         rn.publicIP,
		PublicPort:       rn.publicPort,
		PublicAddr:       addr,
		LastBeatAt:       rn.lastBeatAt,
		LastChangeAt:     rn.lastChangeAt,
		LastWebhook:      rn.lastWebhook,
		LastNotify:       rn.lastNotify,
		LastDNSSync:      rn.lastDNSSync,
		LastRedirectSync: rn.lastRedirectSync,
		LastError:        rn.lastError,
		ActiveConns:      rn.activeConns.Load(),
		RxBytes:          rn.rxBytes.Load(),
		TxBytes:          rn.txBytes.Load(),
	}
}

func (rn *stunRunner) stop() {
	if rn.cancel != nil {
		rn.cancel()
	}
	if rn.tcpLn != nil {
		_ = rn.tcpLn.Close()
	}
	if rn.udpPC != nil {
		_ = rn.udpPC.Close()
	}
	rn.mu.Lock()
	if rn.keepConn != nil {
		_ = rn.keepConn.Close()
		rn.keepConn = nil
	}
	rn.running = false
	name := rn.rule.Name
	port := rn.rule.ListenPort
	rn.mu.Unlock()
	appendSTUNLog(name, fmt.Sprintf("隧道已停止（本机端口 :%d）", port))
}

func startSTUNRunner(rule STUNTunnelRule) *stunRunner {
	appendSTUNLog(rule.Name, fmt.Sprintf("启动穿透：%s :%d → %s", strings.ToUpper(rule.Protocol), rule.ListenPort, rule.TargetAddr))
	ctx, cancel := context.WithCancel(context.Background())
	rn := &stunRunner{rule: rule, cancel: cancel}
	physIface := detectPhysicalIface()
	interval := time.Duration(rule.KeepAliveSec) * time.Second
	if interval < 10*time.Second {
		interval = 25 * time.Second
	}

	proto := strings.ToLower(strings.TrimSpace(rule.Protocol))
	if proto == "udp" {
		// Use SO_REUSEADDR+SO_REUSEPORT without SO_BINDTODEVICE so both LAN/loopback and WAN packets are accepted
		lc := net.ListenConfig{Control: stunSockReuseControl("")}
		pc, err := lc.ListenPacket(ctx, "udp4", fmt.Sprintf("0.0.0.0:%d", rule.ListenPort))
		if err != nil {
			rn.setError("监听 UDP 端口失败: " + err.Error())
			return rn
		}
		rn.udpPC = pc
		rn.mu.Lock()
		rn.running = true
		rn.mu.Unlock()
		go rn.serveUDP(ctx, pc, strings.TrimSpace(rule.STUNServer), interval)
		return rn
	}

	// Default TCP mode: share local port with SO_REUSEADDR+SO_REUSEPORT
	lc := net.ListenConfig{Control: stunSockReuseControl("")}
	ln, err := lc.Listen(ctx, "tcp4", fmt.Sprintf("0.0.0.0:%d", rule.ListenPort))
	if err != nil {
		rn.setError("监听 TCP 端口失败: " + err.Error())
		return rn
	}
	rn.tcpLn = ln
	rn.mu.Lock()
	rn.running = true
	rn.mu.Unlock()

	// Accept loop forwarding to TargetAddr
	go func() {
		for {
			c, aerr := ln.Accept()
			if aerr != nil {
				return
			}
			go func(in net.Conn) {
				defer in.Close()
				rn.activeConns.Add(1)
				defer rn.activeConns.Add(-1)
				out, derr := net.DialTimeout("tcp", rule.TargetAddr, 4*time.Second)
				if derr != nil {
					return
				}
				defer out.Close()
				var wg sync.WaitGroup
				wg.Add(2)
				go func() {
					defer wg.Done()
					n, _ := io.Copy(out, in)
					rn.rxBytes.Add(uint64(n))
				}()
				go func() {
					defer wg.Done()
					n, _ := io.Copy(in, out)
					rn.txBytes.Add(uint64(n))
				}()
				wg.Wait()
			}(c)
		}
	}()

	// Periodic TCP STUN keepalive from the same shared local port with fallback server rotation
	go func() {
		var servers []string
		if custom := strings.TrimSpace(rule.STUNServer); custom != "" {
			servers = append(servers, custom)
		} else {
			servers = append(servers, defaultTCPSTUNServers...)
		}
		curServer := ""

		doProbe := func() {
			// Reuse existing live keepalive TCP connection first to avoid sending FIN and tearing down CGNAT hole
			rn.mu.RLock()
			kc := rn.keepConn
			rn.mu.RUnlock()
			if kc != nil {
				if ip, port, perr := stunQueryOnTCPConn(kc); perr == nil && ip != nil && port > 0 {
					rn.updateMapping(ip.String(), port, curServer)
					return
				}
				rn.mu.Lock()
				if rn.keepConn == kc {
					_ = kc.Close()
					rn.keepConn = nil
				}
				rn.mu.Unlock()
			}
			var lastErr error
			for _, srv := range servers {
				ip, port, newConn, perr := stunQueryTCPFromPort(ctx, rule.ListenPort, srv, physIface)
				if perr == nil && ip != nil && port > 0 {
					rn.mu.Lock()
					if rn.keepConn != nil {
						_ = rn.keepConn.Close()
					}
					rn.keepConn = newConn
					rn.mu.Unlock()
					curServer = srv
					rn.updateMapping(ip.String(), port, srv)
					return
				}
				lastErr = perr
			}
			if lastErr != nil {
				rn.setError("TCP STUN 打洞失败: " + lastErr.Error())
			}
		}
		doProbe()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				doProbe()
			}
		}
	}()

	return rn
}

func (rn *stunRunner) serveUDP(ctx context.Context, pc net.PacketConn, customSrv string, interval time.Duration) {
	var txMu sync.Mutex
	pendingTx := map[[12]byte]time.Time{}

	var servers []string
	if customSrv != "" {
		servers = append(servers, customSrv)
	} else {
		servers = append(servers, defaultUDPSTUNServers...)
	}

	// Create a dedicated physical-IP UDP socket on the same listen_port (SO_REUSEADDR+SO_REUSEPORT)
	// so outbound STUN keepalive packets bypass local Mihomo/sing-box utun (from 0.0.0.0 iif lo lookup 2022).
	stunPC := pc
	var dedicatedPC net.PacketConn
	if physIP := detectPhysicalIPv4(); physIP != "" && rn.rule.ListenPort > 0 {
		physIface := detectPhysicalIface()
		lc := net.ListenConfig{Control: stunSockReuseControl(physIface)}
		if dpc, derr := lc.ListenPacket(ctx, "udp4", fmt.Sprintf("%s:%d", physIP, rn.rule.ListenPort)); derr == nil {
			dedicatedPC = dpc
			stunPC = dpc
			defer dpc.Close()
			go func() {
				sbuf := make([]byte, 2048)
				for {
					sn, _, serr := dpc.ReadFrom(sbuf)
					if serr != nil {
						return
					}
					if sn >= 20 && binary.BigEndian.Uint32(sbuf[4:8]) == stunMagicCookie {
						var tid [12]byte
						copy(tid[:], sbuf[8:20])
						txMu.Lock()
						_, known := pendingTx[tid]
						if known {
							delete(pendingTx, tid)
						}
						txMu.Unlock()
						if known {
							if ip, port, perr := parseSTUNBindingResponse(sbuf[:sn], tid); perr == nil && ip != nil && port > 0 {
								rn.updateMapping(ip.String(), port, customSrv)
							}
						}
					}
				}
			}()
		}
	}
	_ = dedicatedPC

	sendKeepalive := func() {
		sent := 0
		physIface := detectPhysicalIface()
		for _, srv := range servers {
			rctx, rcancel := context.WithTimeout(ctx, 3*time.Second)
			resolved, rerr := resolveSTUNAddr(rctx, srv, physIface)
			rcancel()
			if rerr != nil {
				continue
			}
			raddr, err := net.ResolveUDPAddr("udp4", resolved)
			if err != nil {
				continue
			}
			req, txID := buildSTUNBindingRequest()
			txMu.Lock()
			pendingTx[txID] = time.Now()
			// Prune old transaction IDs
			for k, ts := range pendingTx {
				if time.Since(ts) > 2*time.Minute {
					delete(pendingTx, k)
				}
			}
			txMu.Unlock()
			if _, err := stunPC.WriteTo(req, raddr); err == nil {
				sent++
				// Send to top 3 servers to guarantee fast hit across CN & overseas networks
				if sent >= 3 {
					break
				}
			}
		}
		if sent == 0 {
			rn.setError("发送 UDP STUN 心跳失败：无法解析 STUN 服务器")
		}
	}

	go func() {
		sendKeepalive()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				sendKeepalive()
			}
		}
	}()

	type udpPeer struct {
		up       net.Conn
		lastSeen time.Time
	}
	peers := map[string]*udpPeer{}
	var peersMu sync.Mutex

	// Cleanup idle UDP forwarding sessions
	go func() {
		tk := time.NewTicker(30 * time.Second)
		defer tk.Stop()
		for {
			select {
			case <-ctx.Done():
				peersMu.Lock()
				for k, p := range peers {
					_ = p.up.Close()
					delete(peers, k)
				}
				peersMu.Unlock()
				return
			case <-tk.C:
				peersMu.Lock()
				for k, p := range peers {
					if time.Since(p.lastSeen) > 90*time.Second {
						_ = p.up.Close()
						delete(peers, k)
						rn.activeConns.Add(-1)
					}
				}
				peersMu.Unlock()
			}
		}
	}()

	buf := make([]byte, 65535)
	for {
		n, srcAddr, err := pc.ReadFrom(buf)
		if err != nil {
			return
		}
		pkt := buf[:n]
		// Check if packet is a STUN Binding Response
		if n >= 20 && binary.BigEndian.Uint32(pkt[4:8]) == stunMagicCookie {
			var respTx [12]byte
			copy(respTx[:], pkt[8:20])
			txMu.Lock()
			_, matchedTx := pendingTx[respTx]
			txMu.Unlock()
			if matchedTx {
				if ip, port, perr := parseSTUNBindingResponse(pkt, respTx); perr == nil {
					rn.updateMapping(ip.String(), port, customSrv)
					continue
				}
			}
		}
		// Business UDP payload -> forward to TargetAddr
		rn.rxBytes.Add(uint64(n))
		key := srcAddr.String()
		peersMu.Lock()
		p, ok := peers[key]
		if !ok {
			up, derr := net.DialTimeout("udp", rn.rule.TargetAddr, 3*time.Second)
			if derr != nil {
				peersMu.Unlock()
				continue
			}
			p = &udpPeer{up: up, lastSeen: time.Now()}
			peers[key] = p
			rn.activeConns.Add(1)
			go func(clientAddr net.Addr, upConn net.Conn, k string) {
				rb := make([]byte, 65535)
				for {
					_ = upConn.SetReadDeadline(time.Now().Add(95 * time.Second))
					rnBytes, rerr := upConn.Read(rb)
					if rerr != nil {
						return
					}
					_, _ = pc.WriteTo(rb[:rnBytes], clientAddr)
					rn.txBytes.Add(uint64(rnBytes))
				}
			}(srcAddr, up, key)
		} else {
			p.lastSeen = time.Now()
		}
		upConn := p.up
		peersMu.Unlock()
		_, _ = upConn.Write(pkt)
	}
}

func stunRuleSig(r STUNTunnelRule) string {
	return fmt.Sprintf("%s|%d|%s|%s|%d|%s|%s|%s|%s|%s|%t",
		strings.ToLower(r.Protocol), r.ListenPort, r.TargetAddr, r.STUNServer, r.KeepAliveSec, r.WebhookURL, r.WebhookBody, r.PublicHost, r.RedirectHost, r.RedirectScheme, r.SyncDNSA)
}

func reconcileSTUNRunners() {
	externalAccessMu.RLock()
	st := loadExternalAccessState()
	externalAccessMu.RUnlock()

	want := map[string]STUNTunnelRule{}
	for _, r := range st.STUNTunnels {
		if r.Enabled && r.ListenPort > 0 && r.ListenPort <= 65535 && strings.TrimSpace(r.TargetAddr) != "" {
			want[r.ID] = r
		}
	}

	stunRunnersMu.Lock()
	defer stunRunnersMu.Unlock()

	// Stop removed or modified runners
	for id, rn := range stunRunners {
		w, ok := want[id]
		if !ok || stunRuleSig(rn.rule) != stunRuleSig(w) {
			rn.stop()
			delete(stunRunners, id)
		}
	}
	// Start new runners
	for id, w := range want {
		if _, exists := stunRunners[id]; !exists {
			stunRunners[id] = startSTUNRunner(w)
		}
	}
}

func collectSTUNStats() map[string]STUNTunnelStatus {
	out := map[string]STUNTunnelStatus{}
	stunRunnersMu.Lock()
	defer stunRunnersMu.Unlock()
	for id, rn := range stunRunners {
		out[id] = rn.snapshot()
	}
	return out
}
