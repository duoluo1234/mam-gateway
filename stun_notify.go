package main

// STUN 联动通知: when the public mapping port changes, push the new port into
// qBittorrent (listen_port) or Transmission (peer-port) via their WebUI APIs,
// so BT clients get inbound connectivity through the punched hole.
// Credentials live in external-access.json (0600, secret backup only) and are
// masked in the panel API; they are never written to logs.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
	"time"
)

func normalizeSTUNNotifyMode(m string) string {
	switch strings.ToLower(strings.TrimSpace(m)) {
	case "qbittorrent", "qb":
		return "qbittorrent"
	case "transmission", "tr":
		return "transmission"
	case "deluge":
		return "deluge"
	case "utorrent", "µtorrent", "ut":
		return "utorrent"
	case "aria2":
		return "aria2"
	case "webhook":
		return "webhook"
	default:
		return ""
	}
}

// panelPort returns the panel listen port (for SSRF self-protection).
func panelPort() int {
	_, p, err := net.SplitHostPort(strings.TrimSpace(panelListenAddr))
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(p)
	return n
}

var metadataIPs = map[string]bool{
	"169.254.169.254": true, // cloud metadata (also link-local)
	"fd00:ec2::254":   true,
	"100.100.100.200": true, // Alibaba metadata
}

// validateSTUNNotifyURL checks a qB/TR WebUI base URL. LAN and loopback NAS
// addresses are the normal use case and allowed; the panel itself and cloud
// metadata endpoints are blocked.
func validateSTUNNotifyURL(raw string) error {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return fmt.Errorf("WebUI 地址必须为有效的 http:// 或 https:// URL（如 http://192.168.1.20:8080）")
	}
	if u.User != nil {
		return fmt.Errorf("WebUI 地址不要包含用户名密码，请填在下方账号栏")
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "metadata.google.internal" || host == "metadata" {
		return fmt.Errorf("禁止将联动地址指向云元数据服务")
	}
	port := u.Port()
	if port == "" {
		if u.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	pnum, perr := strconv.Atoi(port)
	if perr != nil || pnum < 1 || pnum > 65535 {
		return fmt.Errorf("WebUI 地址端口无效")
	}
	if ip := net.ParseIP(host); ip != nil {
		return checkNotifyIP(ip, pnum)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ips, lerr := net.DefaultResolver.LookupIPAddr(ctx, host)
	if lerr != nil || len(ips) == 0 {
		return fmt.Errorf("无法解析 WebUI 域名 %s", host)
	}
	for _, r := range ips {
		if err := checkNotifyIP(r.IP, pnum); err != nil {
			return err
		}
	}
	return nil
}

func checkNotifyIP(ip net.IP, port int) error {
	if ip == nil || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
		return fmt.Errorf("禁止将联动地址指向链路本地/多播地址 (%s)", ip)
	}
	if metadataIPs[ip.String()] {
		return fmt.Errorf("禁止将联动地址指向云元数据服务 (%s)", ip)
	}
	// Block the panel itself: loopback or a local interface address on the panel port.
	if pp := panelPort(); pp > 0 && port == pp && (ip.IsLoopback() || isLocalInterfaceIP(ip)) {
		return fmt.Errorf("禁止将联动地址指向面板自身 (%s:%d)", ip, port)
	}
	return nil
}

func isLocalInterfaceIP(ip net.IP) bool {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return false
	}
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.Equal(ip) {
			return true
		}
	}
	return false
}

// newNotifyHTTPClient dials only IPs that pass checkNotifyIP (anti DNS-rebinding)
// and revalidates redirects.
func newNotifyHTTPClient(timeout time.Duration) *http.Client {
	jar, _ := cookiejar.New(nil)
	base := &net.Dialer{Timeout: timeout}
	return &http.Client{
		Timeout: timeout,
		Jar:     jar,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return fmt.Errorf("联动请求重定向次数过多")
			}
			return validateSTUNNotifyURL(req.URL.String())
		},
		Transport: &http.Transport{
			Proxy:             nil,
			DisableKeepAlives: true,
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				host, port, err := net.SplitHostPort(addr)
				if err != nil {
					return nil, err
				}
				pnum, _ := strconv.Atoi(port)
				clean := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
				if ip := net.ParseIP(clean); ip != nil {
					if err := checkNotifyIP(ip, pnum); err != nil {
						return nil, err
					}
					return base.DialContext(ctx, network, addr)
				}
				ips, lerr := net.DefaultResolver.LookupIPAddr(ctx, clean)
				if lerr != nil || len(ips) == 0 {
					return nil, fmt.Errorf("无法解析 %s", host)
				}
				var lastErr error
				for _, r := range ips {
					if err := checkNotifyIP(r.IP, pnum); err != nil {
						return nil, err
					}
					conn, derr := base.DialContext(ctx, network, net.JoinHostPort(r.IP.String(), port))
					if derr == nil {
						return conn, nil
					}
					lastErr = derr
				}
				return nil, lastErr
			},
		},
	}
}

func notifyBase(rule STUNTunnelRule) string {
	return strings.TrimSuffix(strings.TrimSpace(rule.NotifyURL), "/")
}

// --- qBittorrent ---

func qbLogin(cli *http.Client, rule STUNTunnelRule) error {
	if strings.TrimSpace(rule.NotifyUsername) == "" && rule.NotifyPassword == "" {
		return nil // 免认证
	}
	form := url.Values{"username": {rule.NotifyUsername}, "password": {rule.NotifyPassword}}
	req, err := http.NewRequest(http.MethodPost, notifyBase(rule)+"/api/v2/auth/login", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Referer", notifyBase(rule)+"/")
	resp, err := cli.Do(req)
	if err != nil {
		return fmt.Errorf("连接 qBittorrent WebUI 失败: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode == http.StatusForbidden {
		return fmt.Errorf("qBittorrent 登录被拒（IP 可能因多次失败被封禁）")
	}
	if resp.StatusCode != 200 || strings.TrimSpace(string(body)) != "Ok." {
		return fmt.Errorf("qBittorrent 登录失败（用户名或密码错误）")
	}
	return nil
}

func qbSetListenPort(rule STUNTunnelRule, port int) (string, error) {
	if err := validateSTUNNotifyURL(rule.NotifyURL); err != nil {
		return "", err
	}
	cli := newNotifyHTTPClient(8 * time.Second)
	if err := qbLogin(cli, rule); err != nil {
		return "", err
	}
	prefs, _ := json.Marshal(map[string]any{"listen_port": port, "random_port": false})
	form := url.Values{"json": {string(prefs)}}
	req, err := http.NewRequest(http.MethodPost, notifyBase(rule)+"/api/v2/app/setPreferences", strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Referer", notifyBase(rule)+"/")
	resp, err := cli.Do(req)
	if err != nil {
		return "", fmt.Errorf("设置 qBittorrent 监听端口失败: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode == http.StatusForbidden {
		return "", fmt.Errorf("qBittorrent 拒绝设置（未登录或凭据错误）")
	}
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("qBittorrent 设置端口返回 HTTP %d", resp.StatusCode)
	}
	return fmt.Sprintf("qBittorrent 端口已设为 %d (%s)", port, time.Now().Format("15:04:05")), nil
}

func qbTest(rule STUNTunnelRule) (string, error) {
	if err := validateSTUNNotifyURL(rule.NotifyURL); err != nil {
		return "", err
	}
	cli := newNotifyHTTPClient(8 * time.Second)
	if err := qbLogin(cli, rule); err != nil {
		return "", err
	}
	req, err := http.NewRequest(http.MethodGet, notifyBase(rule)+"/api/v2/app/preferences", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Referer", notifyBase(rule)+"/")
	resp, err := cli.Do(req)
	if err != nil {
		return "", fmt.Errorf("连接 qBittorrent WebUI 失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("qBittorrent 连通测试失败（HTTP %d，凭据错误或未免认证）", resp.StatusCode)
	}
	var prefs struct {
		ListenPort int `json:"listen_port"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&prefs)
	return fmt.Sprintf("qBittorrent 连通正常，当前监听端口 %d", prefs.ListenPort), nil
}

// --- Transmission ---

func trRPCURL(rule STUNTunnelRule) string {
	base := notifyBase(rule)
	if strings.HasSuffix(base, "/transmission/rpc") {
		return base
	}
	return base + "/transmission/rpc"
}

func trCall(cli *http.Client, rule STUNTunnelRule, method string, args map[string]any) (map[string]any, error) {
	payload, _ := json.Marshal(map[string]any{"method": method, "arguments": args})
	sessionID := ""
	for attempt := 0; attempt < 2; attempt++ {
		req, err := http.NewRequest(http.MethodPost, trRPCURL(rule), strings.NewReader(string(payload)))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		if sessionID != "" {
			req.Header.Set("X-Transmission-Session-Id", sessionID)
		}
		if strings.TrimSpace(rule.NotifyUsername) != "" || rule.NotifyPassword != "" {
			req.SetBasicAuth(rule.NotifyUsername, rule.NotifyPassword)
		}
		resp, err := cli.Do(req)
		if err != nil {
			return nil, fmt.Errorf("连接 Transmission RPC 失败: %w", err)
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if resp.StatusCode == http.StatusConflict {
			sessionID = resp.Header.Get("X-Transmission-Session-Id")
			if sessionID == "" {
				return nil, fmt.Errorf("Transmission 未返回 Session-Id")
			}
			continue
		}
		if resp.StatusCode == http.StatusUnauthorized {
			return nil, fmt.Errorf("Transmission 登录失败（用户名或密码错误）")
		}
		if resp.StatusCode != 200 {
			return nil, fmt.Errorf("Transmission RPC 返回 HTTP %d", resp.StatusCode)
		}
		var out struct {
			Result    string         `json:"result"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(body, &out); err != nil {
			return nil, fmt.Errorf("Transmission RPC 响应无法解析")
		}
		if out.Result != "success" {
			return nil, fmt.Errorf("Transmission RPC 失败: %s", out.Result)
		}
		return out.Arguments, nil
	}
	return nil, fmt.Errorf("Transmission Session-Id 协商失败")
}

func trSetPeerPort(rule STUNTunnelRule, port int) (string, error) {
	if err := validateSTUNNotifyURL(rule.NotifyURL); err != nil {
		return "", err
	}
	cli := newNotifyHTTPClient(8 * time.Second)
	_, err := trCall(cli, rule, "session-set", map[string]any{
		"peer-port":                 port,
		"peer-port-random-on-start": false,
	})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("Transmission 端口已设为 %d (%s)", port, time.Now().Format("15:04:05")), nil
}

func trTest(rule STUNTunnelRule) (string, error) {
	if err := validateSTUNNotifyURL(rule.NotifyURL); err != nil {
		return "", err
	}
	cli := newNotifyHTTPClient(8 * time.Second)
	args, err := trCall(cli, rule, "session-get", map[string]any{"fields": []string{"peer-port", "version"}})
	if err != nil {
		return "", err
	}
	port := 0
	if v, ok := args["peer-port"].(float64); ok {
		port = int(v)
	}
	return fmt.Sprintf("Transmission 连通正常，当前传入端口 %d", port), nil
}

// --- Dispatch ---

func fireSTUNNotify(rule STUNTunnelRule, port int) (string, error) {
	switch normalizeSTUNNotifyMode(rule.NotifyMode) {
	case "qbittorrent":
		return qbSetListenPort(rule, port)
	case "transmission":
		return trSetPeerPort(rule, port)
	case "deluge":
		return delugeSetPort(rule, port)
	case "utorrent":
		return utorrentSetPort(rule, port)
	case "aria2":
		return aria2SetPort(rule, port)
	default:
		return "", fmt.Errorf("未启用下载器联动")
	}
}

func fireSTUNNotifyWithRetry(rule STUNTunnelRule, port int) (string, error) {
	var lastErr error
	for i := 0; i < 3; i++ {
		st, err := fireSTUNNotify(rule, port)
		if err == nil {
			return st, nil
		}
		lastErr = err
		if i < 2 {
			time.Sleep(time.Duration(2<<i) * time.Second)
		}
	}
	return "", lastErr
}

func testSTUNNotify(rule STUNTunnelRule) (string, error) {
	switch normalizeSTUNNotifyMode(rule.NotifyMode) {
	case "qbittorrent":
		return qbTest(rule)
	case "transmission":
		return trTest(rule)
	case "deluge":
		return delugeTest(rule)
	case "utorrent":
		return utorrentTest(rule)
	case "aria2":
		return aria2Test(rule)
	default:
		return "", fmt.Errorf("请选择下载器联动方式")
	}
}

// --- Deluge (WebUI JSON-RPC /json) ---

func delugeCall(cli *http.Client, rule STUNTunnelRule, method string, params []any) (json.RawMessage, error) {
	payload, _ := json.Marshal(map[string]any{"method": method, "params": params, "id": 1})
	req, err := http.NewRequest(http.MethodPost, notifyBase(rule)+"/json", strings.NewReader(string(payload)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := cli.Do(req)
	if err != nil {
		return nil, fmt.Errorf("连接 Deluge WebUI 失败: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("Deluge WebUI 返回 HTTP %d", resp.StatusCode)
	}
	var out struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Message string `json:"message"`
			Code    int    `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("Deluge WebUI 响应无法解析")
	}
	if out.Error != nil {
		return nil, fmt.Errorf("Deluge %s 失败: %s", method, out.Error.Message)
	}
	return out.Result, nil
}

func delugeLogin(cli *http.Client, rule STUNTunnelRule) error {
	res, err := delugeCall(cli, rule, "auth.login", []any{rule.NotifyPassword})
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(res)) != "true" {
		return fmt.Errorf("Deluge 登录失败（WebUI 密码错误）")
	}
	// WebUI must be connected to a daemon before core.* works.
	connected, err := delugeCall(cli, rule, "web.connected", []any{})
	if err == nil && strings.TrimSpace(string(connected)) == "true" {
		return nil
	}
	hosts, err := delugeCall(cli, rule, "web.get_hosts", []any{})
	if err != nil {
		return err
	}
	var hostList [][]any
	if err := json.Unmarshal(hosts, &hostList); err != nil || len(hostList) == 0 || len(hostList[0]) == 0 {
		return fmt.Errorf("Deluge WebUI 未连接 daemon 且无可用主机")
	}
	hostID, _ := hostList[0][0].(string)
	if hostID == "" {
		return fmt.Errorf("Deluge WebUI 主机列表无效")
	}
	methods, err := delugeCall(cli, rule, "web.connect", []any{hostID})
	if err != nil {
		return err
	}
	if len(methods) == 0 || string(methods) == "null" {
		return fmt.Errorf("Deluge WebUI 连接 daemon 失败")
	}
	return nil
}

func delugeSetPort(rule STUNTunnelRule, port int) (string, error) {
	if err := validateSTUNNotifyURL(rule.NotifyURL); err != nil {
		return "", err
	}
	cli := newNotifyHTTPClient(8 * time.Second)
	if err := delugeLogin(cli, rule); err != nil {
		return "", err
	}
	_, err := delugeCall(cli, rule, "core.set_config", []any{map[string]any{
		"listen_ports": []int{port, port},
		"random_port":  false,
	}})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("Deluge 端口已设为 %d (%s)", port, time.Now().Format("15:04:05")), nil
}

func delugeTest(rule STUNTunnelRule) (string, error) {
	if err := validateSTUNNotifyURL(rule.NotifyURL); err != nil {
		return "", err
	}
	cli := newNotifyHTTPClient(8 * time.Second)
	if err := delugeLogin(cli, rule); err != nil {
		return "", err
	}
	res, err := delugeCall(cli, rule, "core.get_config_values", []any{[]string{"listen_ports"}})
	if err != nil {
		return "", err
	}
	var cfg struct {
		ListenPorts []int `json:"listen_ports"`
	}
	_ = json.Unmarshal(res, &cfg)
	port := 0
	if len(cfg.ListenPorts) > 0 {
		port = cfg.ListenPorts[0]
	}
	return fmt.Sprintf("Deluge 连通正常，当前监听端口 %d", port), nil
}

// --- μTorrent (WebUI /gui token + setsetting) ---

func utorrentToken(cli *http.Client, rule STUNTunnelRule) (string, error) {
	req, err := http.NewRequest(http.MethodGet, notifyBase(rule)+"/gui/token.html", nil)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(rule.NotifyUsername) != "" || rule.NotifyPassword != "" {
		req.SetBasicAuth(rule.NotifyUsername, rule.NotifyPassword)
	}
	resp, err := cli.Do(req)
	if err != nil {
		return "", fmt.Errorf("连接 μTorrent WebUI 失败: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 65536))
	if resp.StatusCode == http.StatusUnauthorized {
		return "", fmt.Errorf("μTorrent 登录失败（用户名或密码错误）")
	}
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("μTorrent WebUI 返回 HTTP %d", resp.StatusCode)
	}
	// <div id='token' style='display:none;'>TOKEN</div>
	s := string(body)
	i := strings.Index(s, "id='token'")
	if i < 0 {
		i = strings.Index(s, `id="token"`)
	}
	if i >= 0 {
		if j := strings.Index(s[i:], ">"); j >= 0 {
			rest := s[i+j+1:]
			if k := strings.Index(rest, "<"); k > 0 {
				return strings.TrimSpace(rest[:k]), nil
			}
		}
	}
	return "", nil // token auth disabled
}

func utorrentSetSetting(cli *http.Client, rule STUNTunnelRule, token, key, value string) error {
	q := url.Values{"action": {"setsetting"}, "s": {key}, "v": {value}}
	if token != "" {
		q.Set("token", token)
	}
	req, err := http.NewRequest(http.MethodGet, notifyBase(rule)+"/gui/?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	if strings.TrimSpace(rule.NotifyUsername) != "" || rule.NotifyPassword != "" {
		req.SetBasicAuth(rule.NotifyUsername, rule.NotifyPassword)
	}
	resp, err := cli.Do(req)
	if err != nil {
		return fmt.Errorf("设置 μTorrent %s 失败: %w", key, err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode == http.StatusUnauthorized {
		return fmt.Errorf("μTorrent 登录失败（用户名或密码错误）")
	}
	if resp.StatusCode != 200 {
		return fmt.Errorf("μTorrent 设置 %s 返回 HTTP %d", key, resp.StatusCode)
	}
	return nil
}

func utorrentSetPort(rule STUNTunnelRule, port int) (string, error) {
	if err := validateSTUNNotifyURL(rule.NotifyURL); err != nil {
		return "", err
	}
	cli := newNotifyHTTPClient(8 * time.Second)
	token, err := utorrentToken(cli, rule)
	if err != nil {
		return "", err
	}
	if err := utorrentSetSetting(cli, rule, token, "bind_port", strconv.Itoa(port)); err != nil {
		return "", err
	}
	_ = utorrentSetSetting(cli, rule, token, "rand_port_on_start", "0")
	return fmt.Sprintf("μTorrent 端口已设为 %d (%s)", port, time.Now().Format("15:04:05")), nil
}

func utorrentTest(rule STUNTunnelRule) (string, error) {
	if err := validateSTUNNotifyURL(rule.NotifyURL); err != nil {
		return "", err
	}
	cli := newNotifyHTTPClient(8 * time.Second)
	token, err := utorrentToken(cli, rule)
	if err != nil {
		return "", err
	}
	q := url.Values{"action": {"getsettings"}}
	if token != "" {
		q.Set("token", token)
	}
	req, err := http.NewRequest(http.MethodGet, notifyBase(rule)+"/gui/?"+q.Encode(), nil)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(rule.NotifyUsername) != "" || rule.NotifyPassword != "" {
		req.SetBasicAuth(rule.NotifyUsername, rule.NotifyPassword)
	}
	resp, err := cli.Do(req)
	if err != nil {
		return "", fmt.Errorf("连接 μTorrent WebUI 失败: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("μTorrent 连通测试失败（HTTP %d）", resp.StatusCode)
	}
	var out struct {
		Settings [][]any `json:"settings"`
	}
	_ = json.Unmarshal(body, &out)
	port := ""
	for _, s := range out.Settings {
		if len(s) >= 3 && s[0] == "bind_port" {
			port = fmt.Sprintf("%v", s[2])
		}
	}
	return fmt.Sprintf("μTorrent 连通正常，当前监听端口 %s", port), nil
}

// --- aria2 (JSON-RPC changeGlobalOption; password field = RPC secret) ---

func aria2Call(cli *http.Client, rule STUNTunnelRule, method string, params []any) (json.RawMessage, error) {
	if rule.NotifyPassword != "" {
		params = append([]any{"token:" + rule.NotifyPassword}, params...)
	}
	payload, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": "mam", "method": method, "params": params})
	endpoint := notifyBase(rule)
	if !strings.HasSuffix(endpoint, "/jsonrpc") {
		endpoint += "/jsonrpc"
	}
	req, err := http.NewRequest(http.MethodPost, endpoint, strings.NewReader(string(payload)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := cli.Do(req)
	if err != nil {
		return nil, fmt.Errorf("连接 aria2 RPC 失败: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusUnauthorized {
		return nil, fmt.Errorf("aria2 RPC 认证失败（secret 错误）")
	}
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("aria2 RPC 返回 HTTP %d", resp.StatusCode)
	}
	var out struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("aria2 RPC 响应无法解析")
	}
	if out.Error != nil {
		return nil, fmt.Errorf("aria2 %s 失败: %s", method, out.Error.Message)
	}
	return out.Result, nil
}

func aria2SetPort(rule STUNTunnelRule, port int) (string, error) {
	if err := validateSTUNNotifyURL(rule.NotifyURL); err != nil {
		return "", err
	}
	cli := newNotifyHTTPClient(8 * time.Second)
	_, err := aria2Call(cli, rule, "aria2.changeGlobalOption", []any{map[string]string{
		"listen-port":     strconv.Itoa(port),
		"dht-listen-port": strconv.Itoa(port),
	}})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("aria2 端口已设为 %d (%s)", port, time.Now().Format("15:04:05")), nil
}

func aria2Test(rule STUNTunnelRule) (string, error) {
	if err := validateSTUNNotifyURL(rule.NotifyURL); err != nil {
		return "", err
	}
	cli := newNotifyHTTPClient(8 * time.Second)
	res, err := aria2Call(cli, rule, "aria2.getGlobalOption", []any{})
	if err != nil {
		return "", err
	}
	var opts map[string]string
	_ = json.Unmarshal(res, &opts)
	return fmt.Sprintf("aria2 连通正常，当前 listen-port %s", opts["listen-port"]), nil
}

func isSTUNNotifyClientMode(m string) bool {
	switch normalizeSTUNNotifyMode(m) {
	case "qbittorrent", "transmission", "deluge", "utorrent", "aria2":
		return true
	}
	return false
}
