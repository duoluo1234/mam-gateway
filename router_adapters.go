package main

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ============================================================================
// 多主路由自动对接器 (Router Adapters)
//   支持: RouterOS v7 (REST API) · OpenWrt / ImmortalWrt (ubus RPC) · 爱快 iKuai v4 (HTTP API) · OPNsense · VyOS
//   路由:
//     GET/PUT /api/mam/router-adapter/config
//     POST    /api/mam/router-adapter/test
//     POST    /api/mam/router-adapter/sync-leases
//     POST    /api/mam/router-adapter/preview
//     POST    /api/mam/router-adapter/apply
// ============================================================================

const routerAdapterCfgFile = "/etc/mam/router-adapter.json"

var routerAdapterMu sync.Mutex

type RouterAdapterConfig struct {
	Type           string   `json:"type"`             // "routeros" | "openwrt" | "ikuai" | "opnsense" | "vyos"
	Name           string   `json:"name"`             // 自定义名称
	BaseURL        string   `json:"base_url"`         // e.g. http://192.168.0.1 or https://192.168.0.1
	Username       string   `json:"username"`         // 管理员账号
	Password       string   `json:"password"`         // 落盘保存，GET 返回掩码 "********"
	SkipTLSVerify  bool     `json:"skip_tls_verify"`  // 忽略自签证书
	GatewayIP      string   `json:"gateway_ip"`       // m@m 网关 IP（为空时自动探测本机主 IPv4）
	SplitMode      string   `json:"split_mode"`       // "fasttrack_minimal" | "full_split"
	ExtraCIDRApps  []string `json:"extra_cidr_apps"`  // ["telegram", "netflix", "whatsapp"]
	SetDHCPDNS     bool     `json:"set_dhcp_dns"`     // 是否同步将 DHCP DNS 指向 m@m
	SyncHomePorts  bool     `json:"sync_home_ports"`  // 是否自动将回家入站端口同步到主路由端口映射
	AutoSyncLeases bool     `json:"auto_sync_leases"` // 定时自动同步 DHCP 租约与设备备注
	LANInterface   string   `json:"lan_interface"`    // e.g. "bridge-lan" / "br-lan" / "lan1"
	LastStatus     string   `json:"last_status,omitempty"`
	LastCheckAt    string   `json:"last_check_at,omitempty"`
	LastSyncCount  int      `json:"last_sync_count,omitempty"`
}

type RouterLeaseEntry struct {
	MAC      string `json:"mac"`
	IP       string `json:"ip"`
	Hostname string `json:"hostname"`
	Comment  string `json:"comment"`
	Source   string `json:"source"`
}

var (
	routerLeaseCacheMu sync.RWMutex
	routerLeaseByMAC   = map[string]RouterLeaseEntry{}
)

var presetAppCIDRGroups = map[string]struct {
	Label string   `json:"label"`
	CIDRs []string `json:"cidrs"`
}{
	"fakeip": {
		Label: "Fake-IP 核心牵引段",
		CIDRs: []string{"198.18.0.0/15"},
	},
	"telegram": {
		Label: "Telegram 纯 IP 直连通讯段",
		CIDRs: []string{
			"91.108.4.0/22", "91.108.8.0/22", "91.108.12.0/22", "91.108.16.0/22",
			"91.108.20.0/22", "91.108.56.0/22", "91.105.192.0/23", "149.154.160.0/20", "185.76.151.0/24",
		},
	},
	"netflix": {
		Label: "Netflix 流媒体边缘段",
		CIDRs: []string{
			"23.246.0.0/18", "37.77.184.0/21", "45.57.0.0/17", "64.120.128.0/17",
			"66.197.128.0/17", "108.175.32.0/20", "192.173.64.0/18", "198.38.96.0/19", "198.45.48.0/20",
		},
	},
	"whatsapp": {
		Label: "WhatsApp 语音消息段",
		CIDRs: []string{
			"31.13.64.0/18", "157.240.0.0/16", "179.60.192.0/22", "185.60.216.0/22", "102.132.96.0/20",
		},
	},
}

func defaultRouterAdapterConfig() RouterAdapterConfig {
	gw := detectPrimaryIPv4()
	if gw == "" {
		gw = "192.168.0.250"
	}
	return RouterAdapterConfig{
		Type:           "routeros",
		Name:           "主路由",
		BaseURL:        "http://192.168.0.1",
		Username:       "admin",
		SkipTLSVerify:  true,
		GatewayIP:      gw,
		SplitMode:      "fasttrack_minimal",
		ExtraCIDRApps:  []string{"telegram"},
		SetDHCPDNS:     true,
		SyncHomePorts:  true,
		AutoSyncLeases: false,
		LANInterface:   "bridge-lan",
	}
}

func loadRouterAdapterConfig() RouterAdapterConfig {
	cfg := defaultRouterAdapterConfig()
	raw, err := os.ReadFile(routerAdapterCfgFile)
	if err != nil {
		return cfg
	}
	_ = json.Unmarshal(raw, &cfg)
	if cfg.Type == "" {
		cfg.Type = "routeros"
	}
	if cfg.SplitMode == "" {
		cfg.SplitMode = "fasttrack_minimal"
	}
	if cfg.GatewayIP == "" {
		if gw := detectPrimaryIPv4(); gw != "" {
			cfg.GatewayIP = gw
		}
	}
	return cfg
}

func saveRouterAdapterConfig(cfg RouterAdapterConfig) error {
	if err := os.MkdirAll(filepath.Dir(routerAdapterCfgFile), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(routerAdapterCfgFile, append(b, '\n'), 0o600)
}

func newAdapterHTTPClient(skipVerify bool, timeout time.Duration) *http.Client {
	baseDialer := &net.Dialer{Timeout: timeout}
	return &http.Client{
		Timeout: timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return fmt.Errorf("主路由请求重定向次数过多")
			}
			if err := validateRouterBaseURL(req.URL.String()); err != nil {
				return fmt.Errorf("主路由重定向目标被安全拦截: %w", err)
			}
			return nil
		},
		Transport: &http.Transport{
			Proxy:             nil,
			TLSClientConfig:   &tls.Config{InsecureSkipVerify: skipVerify},
			DisableKeepAlives: true,
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				host, port, err := net.SplitHostPort(addr)
				if err != nil {
					return nil, err
				}
				cleanHost := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
				if cleanHost == "" || cleanHost == "localhost" || strings.HasSuffix(cleanHost, ".localhost") {
					return nil, fmt.Errorf("禁止连接回环地址 (%s)", host)
				}
				if ip := net.ParseIP(cleanHost); ip != nil {
					if isForbiddenRouterIP(ip) {
						return nil, fmt.Errorf("禁止连接回环/链路本地/多播地址 (%s)", ip.String())
					}
					return baseDialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
				}
				ips, lerr := net.DefaultResolver.LookupIPAddr(ctx, cleanHost)
				if lerr != nil || len(ips) == 0 {
					return nil, fmt.Errorf("无法解析主路由主机 %s: %v", host, lerr)
				}
				allowedIPs := make([]net.IP, 0, len(ips))
				for _, r := range ips {
					if isForbiddenRouterIP(r.IP) {
						return nil, fmt.Errorf("主路由主机 %s 解析到禁止连接的地址 (%s)", host, r.IP.String())
					}
					allowedIPs = append(allowedIPs, r.IP)
				}
				if len(allowedIPs) == 0 {
					return nil, fmt.Errorf("主路由主机 %s 没有可用地址", host)
				}
				// Try all validated addresses. A dual-stack hostname may resolve
				// to an unreachable IPv6 address before a working IPv4 one.
				var lastErr error
				for _, ip := range allowedIPs {
					conn, derr := baseDialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
					if derr == nil {
						return conn, nil
					}
					lastErr = derr
					if ctx.Err() != nil {
						break
					}
				}
				return nil, fmt.Errorf("连接主路由 %s 失败: %v", host, lastErr)
			},
		},
	}
}

func normalizeBaseURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if !strings.HasPrefix(s, "http://") && !strings.HasPrefix(s, "https://") {
		s = "http://" + s
	}
	return strings.TrimRight(s, "/")
}

func collectSelectedProxyCIDRs(cfg RouterAdapterConfig) []string {
	var out []string
	seen := map[string]bool{}
	addGroup := func(k string) {
		g, ok := presetAppCIDRGroups[k]
		if !ok {
			return
		}
		for _, c := range g.CIDRs {
			if !seen[c] {
				seen[c] = true
				out = append(out, c)
			}
		}
	}
	addGroup("fakeip")
	for _, k := range cfg.ExtraCIDRApps {
		addGroup(strings.ToLower(strings.TrimSpace(k)))
	}
	return out
}

// --- 1. RouterOS v7 REST Adapter ---

func rosAdapterReq(cfg RouterAdapterConfig, method, path string, payload any) ([]byte, error) {
	base := normalizeBaseURL(cfg.BaseURL)
	if base == "" {
		return nil, fmt.Errorf("请填写 RouterOS 地址")
	}
	var bodyReader io.Reader
	if payload != nil {
		b, _ := json.Marshal(payload)
		bodyReader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, base+path, bodyReader)
	if err != nil {
		return nil, err
	}
	auth := base64.StdEncoding.EncodeToString([]byte(cfg.Username + ":" + cfg.Password))
	req.Header.Set("Authorization", "Basic "+auth)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	cli := newAdapterHTTPClient(cfg.SkipTLSVerify, 6*time.Second)
	resp, err := cli.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("RouterOS REST HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}
	return data, nil
}

func testRouterOSConnection(cfg RouterAdapterConfig) (string, error) {
	b, err := rosAdapterReq(cfg, "GET", "/rest/system/resource", nil)
	if err != nil {
		return "", err
	}
	var res map[string]any
	if json.Unmarshal(b, &res) != nil {
		return "RouterOS REST 连通正常", nil
	}
	board, _ := res["board-name"].(string)
	ver, _ := res["version"].(string)
	up, _ := res["uptime"].(string)
	cpu, _ := res["cpu-load"].(string)
	return fmt.Sprintf("RouterOS %s · %s · 运行 %s · CPU %s%%", ver, board, up, cpu), nil
}

func fetchRouterOSLeases(cfg RouterAdapterConfig) ([]RouterLeaseEntry, error) {
	b, err := rosAdapterReq(cfg, "GET", "/rest/ip/dhcp-server/lease", nil)
	if err != nil {
		return nil, err
	}
	var rows []map[string]any
	if err := json.Unmarshal(b, &rows); err != nil {
		return nil, err
	}
	var out []RouterLeaseEntry
	for _, r := range rows {
		ip, _ := r["address"].(string)
		mac, _ := r["mac-address"].(string)
		hn, _ := r["host-name"].(string)
		cmt, _ := r["comment"].(string)
		if ip == "" && mac == "" {
			continue
		}
		out = append(out, RouterLeaseEntry{
			MAC:      strings.ToUpper(strings.TrimSpace(mac)),
			IP:       strings.TrimSpace(ip),
			Hostname: strings.TrimSpace(hn),
			Comment:  strings.TrimSpace(cmt),
			Source:   "routeros",
		})
	}
	return out, nil
}

// --- 2. OpenWrt / ImmortalWrt ubus RPC Adapter ---

func openwrtUbusCall(cfg RouterAdapterConfig, token, obj, method string, params map[string]any) (json.RawMessage, error) {
	base := normalizeBaseURL(cfg.BaseURL)
	if base == "" {
		return nil, fmt.Errorf("请填写 OpenWrt 地址")
	}
	if params == nil {
		params = map[string]any{}
	}
	reqBody := map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "call",
		"params":  []any{token, obj, method, params},
	}
	b, _ := json.Marshal(reqBody)
	cli := newAdapterHTTPClient(cfg.SkipTLSVerify, 6*time.Second)
	resp, err := cli.Post(base+"/ubus", "application/json", bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("OpenWrt ubus HTTP %d（请确认已安装 uhttpd-mod-ubus）", resp.StatusCode)
	}
	var rpcResp struct {
		Result []json.RawMessage `json:"result"`
		Error  *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(data, &rpcResp); err != nil {
		return nil, err
	}
	if rpcResp.Error != nil {
		return nil, fmt.Errorf("ubus 错误(%d): %s", rpcResp.Error.Code, rpcResp.Error.Message)
	}
	if len(rpcResp.Result) == 0 {
		return nil, fmt.Errorf("ubus 返回空结果")
	}
	var code int
	_ = json.Unmarshal(rpcResp.Result[0], &code)
	if code != 0 {
		return nil, fmt.Errorf("ubus 调用返回状态码 %d（权限不足或密码错误）", code)
	}
	if len(rpcResp.Result) < 2 {
		return json.RawMessage("{}"), nil
	}
	return rpcResp.Result[1], nil
}

func openwrtLogin(cfg RouterAdapterConfig) (string, error) {
	res, err := openwrtUbusCall(cfg, "00000000000000000000000000000000", "session", "login", map[string]any{
		"username": cfg.Username,
		"password": cfg.Password,
	})
	if err != nil {
		return "", err
	}
	var sess struct {
		UbusRPCSession string `json:"ubus_rpc_session"`
	}
	if err := json.Unmarshal(res, &sess); err != nil || sess.UbusRPCSession == "" {
		return "", fmt.Errorf("OpenWrt 登录失败：未获取到会话 Token")
	}
	return sess.UbusRPCSession, nil
}

func testOpenWrtConnection(cfg RouterAdapterConfig) (string, error) {
	tok, err := openwrtLogin(cfg)
	if err != nil {
		return "", err
	}
	res, err := openwrtUbusCall(cfg, tok, "system", "board", nil)
	if err != nil {
		return "OpenWrt ubus 登录成功", nil
	}
	var board struct {
		Model   string `json:"model"`
		Kernel  string `json:"kernel"`
		Release struct {
			Distribution string `json:"distribution"`
			Version      string `json:"version"`
		} `json:"release"`
	}
	if json.Unmarshal(res, &board) == nil {
		return fmt.Sprintf("%s %s · %s (Kernel %s)", board.Release.Distribution, board.Release.Version, board.Model, board.Kernel), nil
	}
	return "OpenWrt ubus 连通正常", nil
}

func fetchOpenWrtLeases(cfg RouterAdapterConfig) ([]RouterLeaseEntry, error) {
	tok, err := openwrtLogin(cfg)
	if err != nil {
		return nil, err
	}
	res, err := openwrtUbusCall(cfg, tok, "luci-rpc", "getDHCPLeases", nil)
	if err != nil {
		return nil, err
	}
	var data struct {
		DHCPLeases []struct {
			IPAddr   string `json:"ipaddr"`
			MACAddr  string `json:"macaddr"`
			Hostname string `json:"hostname"`
		} `json:"dhcp_leases"`
	}
	if err := json.Unmarshal(res, &data); err != nil {
		return nil, err
	}
	var out []RouterLeaseEntry
	for _, l := range data.DHCPLeases {
		out = append(out, RouterLeaseEntry{
			MAC:      strings.ToUpper(strings.TrimSpace(l.MACAddr)),
			IP:       strings.TrimSpace(l.IPAddr),
			Hostname: strings.TrimSpace(l.Hostname),
			Source:   "openwrt",
		})
	}
	return out, nil
}

// --- 3. 爱快 iKuai v3/v4 HTTP/HTTPS API Adapter ---

func ikuaiBaseURL(cfg RouterAdapterConfig) string {
	return normalizeBaseURL(cfg.BaseURL)
}

func ikuaiHTTPClient(cfg RouterAdapterConfig, timeout time.Duration) *http.Client {
	// 爱快 4.0 默认 HTTP 302 跳转自签 HTTPS，内网对接默认允许自签证书且禁止重定向把 POST 变 GET
	cli := newAdapterHTTPClient(true, timeout)
	cli.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return cli
}

func ikuaiLogin(cfg RouterAdapterConfig) (*http.Client, string, string, error) {
	base := ikuaiBaseURL(cfg)
	if base == "" {
		return nil, "", "", fmt.Errorf("请填写爱快路由器地址")
	}
	sum := md5.Sum([]byte(cfg.Password))
	md5Pass := hex.EncodeToString(sum[:])
	passSalt := base64.StdEncoding.EncodeToString([]byte("salt_11" + cfg.Password))
	payload := map[string]any{
		"username":          cfg.Username,
		"passwd":            md5Pass,
		"pass":              passSalt,
		"remember_password": "",
	}
	b, _ := json.Marshal(payload)
	cli := ikuaiHTTPClient(cfg, 6*time.Second)

	resp, err := cli.Post(base+"/Action/login", "application/json", bytes.NewReader(b))
	if err != nil {
		return nil, "", "", err
	}
	// 爱快 4.0 默认 HTTP -> HTTPS 301/302/307/308 重定向，仅允许同主机协议升级，严禁重定向到第三方主机泄露密码
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		loc := resp.Header.Get("Location")
		_ = resp.Body.Close()
		origURL, _ := url.Parse(base)
		nextBase := base
		if strings.HasPrefix(loc, "https://") {
			if locURL, perr := url.Parse(loc); perr == nil && origURL != nil && strings.EqualFold(locURL.Hostname(), origURL.Hostname()) {
				nextBase = "https://" + locURL.Host
			} else {
				return nil, "", "", fmt.Errorf("爱快重定向目标主机不匹配，已拒绝转发凭据")
			}
		} else if strings.HasPrefix(base, "http://") {
			nextBase = strings.Replace(base, "http://", "https://", 1)
		}
		if verr := validateRouterBaseURL(nextBase); verr != nil {
			return nil, "", "", fmt.Errorf("爱快重定向目标被安全拦截: %w", verr)
		}
		base = nextBase
		resp, err = cli.Post(base+"/Action/login", "application/json", bytes.NewReader(b))
		if err != nil {
			return nil, "", "", err
		}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	var j struct {
		Result  int    `json:"Result"`
		ErrMsg  string `json:"ErrMsg"`
		Code    *int   `json:"code"`
		Message string `json:"message"`
	}
	if json.Unmarshal(raw, &j) == nil {
		ok4 := j.Code != nil && *j.Code == 0
		ok3 := j.Result == 10000
		if !ok4 && !ok3 {
			msg := j.ErrMsg
			if msg == "" {
				msg = j.Message
			}
			return nil, "", "", fmt.Errorf("爱快登录失败(%d): %s", j.Result, msg)
		}
	}
	var cookies []string
	for _, ck := range resp.Cookies() {
		cookies = append(cookies, ck.Name+"="+ck.Value)
	}
	if len(cookies) == 0 {
		return nil, "", "", fmt.Errorf("爱快登录未返回会话 Cookie")
	}
	return cli, base, strings.Join(cookies, "; "), nil
}

func ikuaiCall(base string, cli *http.Client, cookieHeader, funcName, action string, param map[string]any) ([]byte, error) {
	if param == nil {
		param = map[string]any{}
	}
	payload := map[string]any{
		"func_name": funcName,
		"action":    action,
		"param":     param,
	}
	b, _ := json.Marshal(payload)
	req, err := http.NewRequest("POST", base+"/Action/call", bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", cookieHeader)
	resp, err := cli.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
}

func sanitizeIKuaiComment(s string) string {
	s = strings.ReplaceAll(s, "m@m", "mam")
	var sb strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
			r == '-' || r == '_' || r == '.' || r == ':' ||
			(r >= 0x4e00 && r <= 0x9fff) {
			sb.WriteRune(r)
		} else if r == '/' || r == ' ' {
			sb.WriteByte('-')
		}
	}
	res := strings.Trim(sb.String(), "-")
	if len([]rune(res)) > 30 {
		res = string([]rune(res)[:30])
	}
	return res
}

func ikuaiRespOK(raw []byte) (bool, string) {
	var r struct {
		Result  int    `json:"Result"`
		ErrMsg  string `json:"ErrMsg"`
		Code    *int   `json:"code"`
		Message string `json:"message"`
		Errors  string `json:"errors"`
	}
	if json.Unmarshal(raw, &r) != nil {
		return false, "invalid json"
	}
	if (r.Code != nil && *r.Code == 0) || r.Result == 30000 {
		return true, ""
	}
	msg := r.Errors
	if msg == "" {
		msg = r.Message
	}
	if msg == "" {
		msg = r.ErrMsg
	}
	return false, msg
}

func testIKuaiConnection(cfg RouterAdapterConfig) (string, error) {
	cli, base, ck, err := ikuaiLogin(cfg)
	if err != nil {
		return "", err
	}
	raw, err := ikuaiCall(base, cli, ck, "sysstat", "show", map[string]any{"TYPE": "verinfo"})
	if err == nil {
		var j struct {
			Data struct {
				VerInfo struct {
					VerString string `json:"verstring"`
					Arch      string `json:"arch"`
				} `json:"verinfo"`
			} `json:"Data"`
			Results struct {
				VerInfo struct {
					VerString string `json:"verstring"`
					Arch      string `json:"arch"`
				} `json:"verinfo"`
			} `json:"results"`
		}
		if json.Unmarshal(raw, &j) == nil {
			vs, arch := j.Results.VerInfo.VerString, j.Results.VerInfo.Arch
			if vs == "" {
				vs, arch = j.Data.VerInfo.VerString, j.Data.VerInfo.Arch
			}
			if vs != "" {
				return fmt.Sprintf("爱快 iKuai %s (%s) · API 会话正常", vs, arch), nil
			}
		}
	}
	return "爱快 iKuai 登录与 API 会话验证通过", nil
}

// decodeIKuaiRows decodes iKuai v3 ("Data.data") and v4 ("results.data") table responses uniformly.
func decodeIKuaiRows[T any](raw []byte) ([]T, error) {
	var resp struct {
		Data struct {
			Data []T `json:"data"`
		} `json:"Data"`
		Results struct {
			Data []T `json:"data"`
		} `json:"results"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	if len(resp.Results.Data) > 0 {
		return resp.Results.Data, nil
	}
	return resp.Data.Data, nil
}

// commitAndReloadOpenWrtFirewall commits OpenWrt firewall UCI changes with automatic uci.apply fallback.
func commitAndReloadOpenWrtFirewall(cfg RouterAdapterConfig, tok string) error {
	if _, cerr := openwrtUbusCall(cfg, tok, "uci", "commit", map[string]any{"config": "firewall"}); cerr != nil {
		if _, aerr := openwrtUbusCall(cfg, tok, "uci", "apply", map[string]any{"rollback": false}); aerr != nil {
			return fmt.Errorf("OpenWrt 提交防火墙规则失败（请在 OpenWrt 安装 luci-mod-rpc 或使用对接脚本）: %w", cerr)
		}
		return nil
	}
	if _, rerr := openwrtUbusCall(cfg, tok, "rc", "init", map[string]any{"name": "firewall", "action": "reload"}); rerr != nil {
		if _, aerr := openwrtUbusCall(cfg, tok, "uci", "apply", map[string]any{"rollback": false}); aerr != nil {
			_, _ = openwrtUbusCall(cfg, tok, "file", "exec", map[string]any{"command": "/etc/init.d/firewall", "params": []string{"reload"}})
		}
	}
	return nil
}

func fetchIKuaiLeases(cfg RouterAdapterConfig) ([]RouterLeaseEntry, error) {
	cli, base, ck, err := ikuaiLogin(cfg)
	if err != nil {
		return nil, err
	}
	raw, err := ikuaiCall(base, cli, ck, "dhcp_lease", "show", map[string]any{"TYPE": "data", "limit": "0,500"})
	if err != nil {
		return nil, err
	}
	type ikLease struct {
		IPAddr   string `json:"ip_addr"`
		MAC      string `json:"mac"`
		Hostname string `json:"hostname"`
		Comment  string `json:"comment"`
	}
	rows, err := decodeIKuaiRows[ikLease](raw)
	if err != nil {
		return nil, err
	}
	var out []RouterLeaseEntry
	for _, d := range rows {
		out = append(out, RouterLeaseEntry{
			MAC:      strings.ToUpper(strings.TrimSpace(d.MAC)),
			IP:       strings.TrimSpace(d.IPAddr),
			Hostname: strings.TrimSpace(d.Hostname),
			Comment:  strings.TrimSpace(d.Comment),
			Source:   "ikuai",
		})
	}
	return out, nil
}

type HomeInboundPortSpec struct {
	Name      string   `json:"name"`
	Protocol  string   `json:"protocol"`
	Port      int      `json:"port"`
	NetProtos []string `json:"net_protos"` // ["tcp", "udp"] or ["udp"]
	Source    string   `json:"source"`     // "proxy" | "wireguard"
}

func collectHomeInboundPorts() []HomeInboundPortSpec {
	var out []HomeInboundPortSpec
	seen := map[int]bool{}
	st := loadInboundsState()
	for _, it := range st.Items {
		if !it.Enabled || it.Port <= 0 || seen[it.Port] {
			continue
		}
		seen[it.Port] = true
		protos := []string{"tcp", "udp"}
		if it.Protocol == "vless-ws" || it.Protocol == "http" {
			protos = []string{"tcp"}
		}
		out = append(out, HomeInboundPortSpec{
			Name:      it.Name,
			Protocol:  it.Protocol,
			Port:      it.Port,
			NetProtos: protos,
			Source:    "proxy",
		})
	}
	wg := loadWGState()
	if wg.Enabled && wg.Port > 0 && !seen[wg.Port] {
		seen[wg.Port] = true
		out = append(out, HomeInboundPortSpec{
			Name:      "WireGuard 回家",
			Protocol:  "wireguard",
			Port:      wg.Port,
			NetProtos: []string{"udp"},
			Source:    "wireguard",
		})
	}
	// Also include enabled reverse proxy listener ports & MAC-following port forwards
	ext := loadExternalAccessState()
	if ext.ProxyListener.Enabled {
		if ext.ProxyListener.HTTPPort > 0 && !seen[ext.ProxyListener.HTTPPort] {
			seen[ext.ProxyListener.HTTPPort] = true
			out = append(out, HomeInboundPortSpec{
				Name:      "反向代理 HTTP",
				Protocol:  "http",
				Port:      ext.ProxyListener.HTTPPort,
				NetProtos: []string{"tcp"},
				Source:    "reverse_proxy",
			})
		}
		if ext.ProxyListener.HTTPSPort > 0 && !seen[ext.ProxyListener.HTTPSPort] {
			seen[ext.ProxyListener.HTTPSPort] = true
			out = append(out, HomeInboundPortSpec{
				Name:      "反向代理 HTTPS",
				Protocol:  "https",
				Port:      ext.ProxyListener.HTTPSPort,
				NetProtos: []string{"tcp"},
				Source:    "reverse_proxy",
			})
		}
	}
	for _, pf := range ext.PortForwards {
		if !pf.Enabled || pf.ListenPort <= 0 || seen[pf.ListenPort] {
			continue
		}
		seen[pf.ListenPort] = true
		protos := []string{"tcp"}
		switch strings.ToLower(strings.TrimSpace(pf.Protocol)) {
		case "udp":
			protos = []string{"udp"}
		case "both", "tcp+udp":
			protos = []string{"tcp", "udp"}
		}
		name := strings.TrimSpace(pf.Name)
		if name == "" {
			name = fmt.Sprintf("端口映射-%d", pf.ListenPort)
		}
		out = append(out, HomeInboundPortSpec{
			Name:      name,
			Protocol:  pf.Protocol,
			Port:      pf.ListenPort,
			NetProtos: protos,
			Source:    "port_forward",
		})
	}
	for _, st := range ext.STUNTunnels {
		if !st.Enabled || st.ListenPort <= 0 || seen[st.ListenPort] {
			continue
		}
		seen[st.ListenPort] = true
		proto := strings.ToLower(strings.TrimSpace(st.Protocol))
		if proto != "udp" {
			proto = "tcp"
		}
		name := strings.TrimSpace(st.Name)
		if name == "" {
			name = fmt.Sprintf("STUN穿透-%d", st.ListenPort)
		}
		out = append(out, HomeInboundPortSpec{
			Name:      name,
			Protocol:  proto,
			Port:      st.ListenPort,
			NetProtos: []string{proto},
			Source:    "stun_tunnel",
		})
	}
	return out
}

func detectPrimaryIPv6ULA() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := iface.Addrs()
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok || ipn.IP == nil || ipn.IP.To4() != nil {
				continue
			}
			s := ipn.IP.String()
			if strings.HasPrefix(strings.ToLower(s), "fd") || strings.HasPrefix(strings.ToLower(s), "fc") {
				return s
			}
		}
	}
	return ""
}

// --- 4. Configuration Generator & Safe Auto-Apply ---

func sanitizeRouterScriptComment(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 0x20 || r == 0x7f || r == '"' || r == '\'' || r == '\\' || r == '`' || r == '$' || r == ';' || r == '|' || r == '&' {
			continue
		}
		b.WriteRune(r)
	}
	res := strings.TrimSpace(b.String())
	if res == "" {
		return "port"
	}
	return res
}

func isSafeRouterIface(s string) bool {
	if len(s) == 0 || len(s) > 32 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.'
		if !ok {
			return false
		}
	}
	return true
}

func isForbiddenRouterIP(ip net.IP) bool {
	return ip != nil && (ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast())
}

func validateRouterBaseURL(raw string) error {
	u, err := url.Parse(normalizeBaseURL(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return fmt.Errorf("主路由地址必须为有效的 http:// 或 https:// URL")
	}
	host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(u.Hostname())), ".")
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return fmt.Errorf("禁止将主路由地址指向本机回环地址")
	}
	if ip := net.ParseIP(host); ip != nil {
		if isForbiddenRouterIP(ip) {
			return fmt.Errorf("禁止将主路由地址指向回环或链路本地地址 (%s)", host)
		}
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ips, lerr := net.DefaultResolver.LookupIPAddr(ctx, host)
	if lerr != nil || len(ips) == 0 {
		return fmt.Errorf("无法解析主路由域名 %s，已拒绝访问", host)
	}
	for _, r := range ips {
		if isForbiddenRouterIP(r.IP) {
			return fmt.Errorf("主路由域名 %s 解析到禁止访问的地址 (%s)", host, r.IP.String())
		}
	}
	return nil
}

func generateRouterIntegrationScript(cfg RouterAdapterConfig) (title string, script string) {
	gw := strings.TrimSpace(cfg.GatewayIP)
	if net.ParseIP(gw) == nil {
		gw = "192.168.0.250"
	}
	gwV6 := detectPrimaryIPv6ULA()
	lanIf := strings.TrimSpace(cfg.LANInterface)
	if !isSafeRouterIface(lanIf) {
		lanIf = "bridge-lan"
	}
	cidrs := collectSelectedProxyCIDRs(cfg)
	homePorts := collectHomeInboundPorts()
	for i := range homePorts {
		homePorts[i].Name = sanitizeRouterScriptComment(homePorts[i].Name)
	}

	switch cfg.Type {
	case "routeros":
		var sb strings.Builder
		if cfg.SplitMode == "fasttrack_minimal" {
			title = "RouterOS v7 极简 FastTrack 无损硬件加速模式（带中文注释）"
			sb.WriteString("# ============================================================\n")
			sb.WriteString("# m@m Gateway × RouterOS v7 极简无损牵引配置\n")
			sb.WriteString("# 原理：仅将 Fake-IP (198.18.0.0/15) 与纯 IP 通讯段静态路由指向 m@m，\n")
			sb.WriteString("#       国内直连与普通流量 100% 保持 RouterOS FastTrack 满速硬件转发！\n")
			sb.WriteString("# ============================================================\n\n")
			if cfg.SetDHCPDNS {
				fmt.Fprintf(&sb, "/ip dhcp-server network set [find] dns-server=%s comment=\"【m@m自动对接】局域网主 DNS 指向 m@m 网关\"\n\n", gw)
			}
			for _, cidr := range cidrs {
				fmt.Fprintf(&sb, "/ip route add dst-address=%s gateway=%s distance=1 comment=\"【m@m自动对接】极简分流牵引 (%s)\"\n", cidr, gw, cidr)
			}
		} else {
			title = "RouterOS v7 全量非 CN 智能牵引模式（支持 Real-IP 零泄漏 + 防回环）"
			sb.WriteString("# ============================================================\n")
			sb.WriteString("# m@m Gateway × RouterOS v7 全量非 CN 智能牵引配置（带防回环豁免）\n")
			sb.WriteString("# 前置说明：需先在 ROS 导入中国大陆 IP 列表（名称 CN），\n")
			sb.WriteString("#           若未维护 CN 列表请改用推荐的「极简 FastTrack 模式」。\n")
			sb.WriteString("# ============================================================\n\n")
			sb.WriteString("/routing table add name=to-mam fib comment=\"【m@m自动对接】旁路由牵引路由表\"\n")
			fmt.Fprintf(&sb, "/ip route add dst-address=0.0.0.0/0 gateway=%s routing-table=to-mam comment=\"【m@m自动对接】默认牵引下一跳\"\n", gw)
			fmt.Fprintf(&sb, "/ip firewall address-list add list=mam-exempt address=%s comment=\"【m@m自动对接】豁免 m@m 网关自身防回环\"\n", gw)
			sb.WriteString("/ip firewall address-list add list=mam-exempt address=192.168.0.0/16 comment=\"【m@m自动对接】豁免内网直连\"\n")
			fmt.Fprintf(&sb, "/ip firewall mangle add chain=prerouting in-interface=%s src-address-list=!mam-exempt dst-address-list=!CN action=mark-routing new-routing-mark=to-mam passthrough=no comment=\"【m@m自动对接】非中国大陆 IP 牵引至 m@m\"\n", lanIf)
			if cfg.SetDHCPDNS {
				fmt.Fprintf(&sb, "/ip dhcp-server network set [find] dns-server=%s comment=\"【m@m自动对接】DHCP DNS 指向 m@m\"\n", gw)
			}
		}
		if cfg.SyncHomePorts && len(homePorts) > 0 {
			sb.WriteString("\n# --- 外网入口端口自动映射（回家 / 反代 / 端口映射 / STUN 穿透 · IPv4 DNAT+放行 + IPv6 放行）---\n")
			for _, hp := range homePorts {
				tag := "m@m回家"
				switch hp.Source {
				case "reverse_proxy":
					tag = "m@m反代"
				case "port_forward":
					tag = "m@m映射"
				case "stun_tunnel":
					tag = "m@mSTUN"
				}
				for _, np := range hp.NetProtos {
					fmt.Fprintf(&sb, "/ip firewall nat add chain=dstnat in-interface-list=WAN protocol=%s dst-port=%d action=dst-nat to-addresses=%s to-ports=%d comment=\"【%s】%s %s/%d\"\n",
						np, hp.Port, gw, hp.Port, tag, hp.Name, strings.ToUpper(np), hp.Port)
					fmt.Fprintf(&sb, "/ip firewall filter add chain=forward in-interface-list=WAN protocol=%s dst-address=%s dst-port=%d action=accept place-before=[find where chain=forward action=drop in-interface-list=WAN] comment=\"【%s放行】%s %s/%d\"\n",
						np, gw, hp.Port, tag, hp.Name, strings.ToUpper(np), hp.Port)
					if gwV6 != "" && hp.Source != "stun_tunnel" {
						fmt.Fprintf(&sb, "/ipv6 firewall nat add chain=dstnat in-interface-list=WAN protocol=%s dst-port=%d action=dst-nat to-address=%s/128 to-ports=%d comment=\"【%sIPv6】%s %s/%d\"\n",
							np, hp.Port, gwV6, hp.Port, tag, hp.Name, strings.ToUpper(np), hp.Port)
						fmt.Fprintf(&sb, "/ipv6 firewall filter add chain=forward in-interface-list=WAN protocol=%s dst-address=%s/128 dst-port=%d action=accept comment=\"【%sIPv6放行】%s %s/%d\"\n",
							np, gwV6, hp.Port, tag, hp.Name, strings.ToUpper(np), hp.Port)
					}
				}
			}
		}
		return title, sb.String()

	case "openwrt":
		var sb strings.Builder
		title = "OpenWrt / ImmortalWrt 极简加速无损对接 UCI 脚本（SSH 一键粘贴即生效）"
		sb.WriteString("#!/bin/sh\n# m@m Gateway × OpenWrt / ImmortalWrt 无损分流对接脚本（保留 Shortcut-FE / Flow Offloading）\nset -e\n\n")
		if cfg.SetDHCPDNS {
			fmt.Fprintf(&sb, "# 1. 下发 DHCP Option 6 将客户端 DNS 指向 m@m (%s)\n", gw)
			sb.WriteString("uci -q del dhcp.lan.dhcp_option || true\n")
			fmt.Fprintf(&sb, "uci add_list dhcp.lan.dhcp_option='6,%s'\nuci commit dhcp\n/etc/init.d/dnsmasq reload\n\n", gw)
		}
		sb.WriteString("# 2. 清理旧 m@m 静态路由（不影响用户自有路由）并写入 Fake-IP + 选定纯 IP 段牵引路由\n")
		sb.WriteString("for s in $(uci show network | sed -n 's/^network\\.\\(mam_rt_[0-9]*\\)=route/\\1/p'); do uci -q delete \"network.$s\"; done\n")
		for i, cidr := range cidrs {
			fmt.Fprintf(&sb, "uci set network.mam_rt_%d=route\nuci set network.mam_rt_%d.interface='lan'\nuci set network.mam_rt_%d.target='%s'\nuci set network.mam_rt_%d.gateway='%s'\n",
				i, i, i, cidr, i, gw)
		}
		sb.WriteString("uci commit network\n/etc/init.d/network reload\n")
		if cfg.SyncHomePorts && len(homePorts) > 0 {
			sb.WriteString("\n# 3. 外网入口端口自动转发（回家 / 反代 / 端口映射，WAN → m@m）\n")
			for _, hp := range homePorts {
				protoStr := strings.Join(hp.NetProtos, " ")
				key := fmt.Sprintf("mam_home_%d", hp.Port)
				fmt.Fprintf(&sb, "uci set firewall.%s=redirect\nuci set firewall.%s.name='m@m-%s'\nuci set firewall.%s.src='wan'\nuci set firewall.%s.dest='lan'\nuci set firewall.%s.proto='%s'\nuci set firewall.%s.src_dport='%d'\nuci set firewall.%s.dest_ip='%s'\nuci set firewall.%s.dest_port='%d'\nuci set firewall.%s.target='DNAT'\n",
					key, key, hp.Name, key, key, key, protoStr, key, hp.Port, key, gw, key, hp.Port, key)
			}
			sb.WriteString("uci commit firewall\n/etc/init.d/firewall reload\n")
		}
		sb.WriteString("echo 'm@m Gateway 对接完成！'\n")
		return title, sb.String()

	case "ikuai":
		var sb strings.Builder
		title = "爱快 iKuai v3/v4 通用极简静态路由无损对接清单（保留爱快硬件多线分流）"
		sb.WriteString("# 爱快 iKuai v3/v4 极简无损对接（点击上方「一键自动下发主路由」即可经 API 幂等写入，自动适配 4.0 HTTPS）：\n")
		if cfg.SetDHCPDNS {
			fmt.Fprintf(&sb, "# [步骤 1] 网络设置 → DHCP 服务端 → 首选 DNS 填入：%s\n\n", gw)
		}
		sb.WriteString("# [步骤 2] 网络设置 → 静态路由 → 批量写入以下目标网段指向 m@m：\n")
		for _, cidr := range cidrs {
			ip, ipNet, err := net.ParseCIDR(cidr)
			maskStr := "255.254.0.0"
			if err == nil && ipNet != nil {
				m := net.IP(ipNet.Mask).To4()
				if m != nil {
					maskStr = m.String()
				}
				fmt.Fprintf(&sb, "线路: lan1 | 目的地址: %s | 子网掩码: %s | 网关: %s | 备注: m@m自动对接-%s\n", ip.String(), maskStr, gw, cidr)
			}
		}
		return title, sb.String()

	default:
		var sb strings.Builder
		title = strings.ToUpper(cfg.Type) + " 标准旁路由极简牵引配置指南"
		fmt.Fprintf(&sb, "# 1. 将局域网 DHCP DNS 设为 m@m 网关：%s\n", gw)
		fmt.Fprintf(&sb, "# 2. 将以下网段静态路由下一跳指向 %s（保留主路由本地 NAT / 硬件卸载）：\n", gw)
		for _, cidr := range cidrs {
			fmt.Fprintf(&sb, "route %s -> next-hop %s\n", cidr, gw)
		}
		return title, sb.String()
	}
}

func syncRouterLeasesInternal(cfg RouterAdapterConfig) (int, []RouterLeaseEntry, error) {
	if err := validateRouterBaseURL(cfg.BaseURL); err != nil {
		return 0, nil, err
	}
	var leases []RouterLeaseEntry
	var err error
	switch cfg.Type {
	case "routeros":
		leases, err = fetchRouterOSLeases(cfg)
	case "openwrt":
		leases, err = fetchOpenWrtLeases(cfg)
	case "ikuai":
		leases, err = fetchIKuaiLeases(cfg)
	default:
		return 0, nil, fmt.Errorf("当前主路由类型 (%s) 暂不支持自动拉取租约，请使用 ARP 自动发现", cfg.Type)
	}
	if err != nil {
		return 0, nil, err
	}

	aliases := loadClientAliases()
	aliasChanged := false

	routerLeaseCacheMu.Lock()
	for _, l := range leases {
		if l.MAC != "" {
			routerLeaseByMAC[l.MAC] = l
		}
		bestName := l.Comment
		if bestName == "" {
			bestName = l.Hostname
		}
		if l.IP != "" && bestName != "" && aliases[l.IP] == "" {
			aliases[l.IP] = bestName
			aliasChanged = true
		}
	}
	routerLeaseCacheMu.Unlock()

	if aliasChanged {
		_ = os.MkdirAll(mamStateRoot, 0o755)
		if b, merr := json.MarshalIndent(aliases, "", "  "); merr == nil {
			_ = atomicWriteFile(filepath.Join(mamStateRoot, "client-aliases.json"), append(b, '\n'), 0o644)
		}
	}
	// Also sync MAC->IP updates into device groups & MAC port-forwards
	reconcileDeviceGroupsAndForwards()
	return len(leases), leases, nil
}

// --- HTTP Handlers ---

func handleRouterAdapterAPI(w http.ResponseWriter, r *http.Request) {
	sub := strings.TrimPrefix(r.URL.Path, "/api/mam/router-adapter/")
	switch {
	case sub == "config" && r.Method == http.MethodGet:
		cfg := loadRouterAdapterConfig()
		rev := stateRevision(cfg)
		hasPass := cfg.Password != ""
		if hasPass {
			cfg.Password = "********"
		}
		title, script := generateRouterIntegrationScript(cfg)
		writeJSON(w, 200, map[string]any{
			"ok":            true,
			"config":        cfg,
			"has_password":  hasPass,
			"preview_title": title,
			"preview":       script,
			"cidr_groups":   presetAppCIDRGroups,
			"home_ports":    collectHomeInboundPorts(),
			"gateway_ipv6":  detectPrimaryIPv6ULA(),
			"revision":      rev,
		})

	case sub == "config" && (r.Method == http.MethodPut || r.Method == http.MethodPost):
		var payload struct {
			RouterAdapterConfig
			BaseRevision string `json:"base_revision"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 64*1024)).Decode(&payload); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "JSON 格式错误"})
			return
		}
		incoming := payload.RouterAdapterConfig
		routerAdapterMu.Lock()
		prev := loadRouterAdapterConfig()
		if staleStateRevision(prev, payload.BaseRevision) {
			routerAdapterMu.Unlock()
			writeJSON(w, 409, map[string]any{"ok": false, "code": "revision_conflict", "error": "主路由对接配置已被其他页面修改，请刷新后重试"})
			return
		}
		incoming.BaseURL = normalizeBaseURL(incoming.BaseURL)
		if incoming.BaseURL != "" {
			if err := validateRouterBaseURL(incoming.BaseURL); err != nil {
				routerAdapterMu.Unlock()
				writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
				return
			}
		}
		sameTarget := incoming.BaseURL == normalizeBaseURL(prev.BaseURL) &&
			(incoming.Type == "" || incoming.Type == prev.Type) &&
			(incoming.Username == "" || incoming.Username == prev.Username)
		if incoming.Password == "" || incoming.Password == "********" {
			if prev.Password != "" && !sameTarget {
				routerAdapterMu.Unlock()
				writeJSON(w, 400, map[string]any{"ok": false, "error": "修改主路由地址、类型或账号时必须重新输入密码（防止已保存凭据外泄）"})
				return
			}
			incoming.Password = prev.Password
		}
		if incoming.GatewayIP == "" {
			incoming.GatewayIP = prev.GatewayIP
		}
		incoming.LastStatus = prev.LastStatus
		incoming.LastCheckAt = prev.LastCheckAt
		incoming.LastSyncCount = prev.LastSyncCount
		err := saveRouterAdapterConfig(incoming)
		saved := loadRouterAdapterConfig()
		routerAdapterMu.Unlock()
		if err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		rev := stateRevision(saved)
		title, script := generateRouterIntegrationScript(incoming)
		incoming.Password = "********"
		writeJSON(w, 200, map[string]any{"ok": true, "config": incoming, "preview_title": title, "preview": script, "revision": rev})

	case sub == "test" && r.Method == http.MethodPost:
		cfg := loadRouterAdapterConfig()
		var body RouterAdapterConfig
		if json.NewDecoder(io.LimitReader(r.Body, 64*1024)).Decode(&body) == nil && body.BaseURL != "" {
			sameTarget := normalizeBaseURL(body.BaseURL) == normalizeBaseURL(cfg.BaseURL) &&
				(body.Type == "" || body.Type == cfg.Type) &&
				(body.Username == "" || body.Username == cfg.Username)
			if body.Password == "" || body.Password == "********" {
				if !sameTarget {
					writeJSON(w, 400, map[string]any{"ok": false, "error": "修改主路由地址、类型或账号进行测试时，请重新输入密码（防止已保存凭据外泄）"})
					return
				}
				body.Password = cfg.Password
			}
			if body.Type == "" {
				body.Type = cfg.Type
			}
			if body.Username == "" {
				body.Username = cfg.Username
			}
			cfg = body
		}
		if err := validateRouterBaseURL(cfg.BaseURL); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		var summary string
		var err error
		switch cfg.Type {
		case "routeros":
			summary, err = testRouterOSConnection(cfg)
		case "openwrt":
			summary, err = testOpenWrtConnection(cfg)
		case "ikuai":
			summary, err = testIKuaiConnection(cfg)
		default:
			// TCP/HTTP reachability probe for OPNsense / VyOS
			cli := newAdapterHTTPClient(true, 5*time.Second)
			resp, herr := cli.Get(normalizeBaseURL(cfg.BaseURL))
			if herr != nil {
				err = herr
			} else {
				_ = resp.Body.Close()
				summary = fmt.Sprintf("%s 管理端口可达 (HTTP %d)", strings.ToUpper(cfg.Type), resp.StatusCode)
			}
		}
		if err != nil {
			writeJSON(w, 200, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		routerAdapterMu.Lock()
		saved := loadRouterAdapterConfig()
		saved.LastStatus = summary
		saved.LastCheckAt = time.Now().Format("2006-01-02 15:04:05")
		_ = saveRouterAdapterConfig(saved)
		routerAdapterMu.Unlock()
		writeJSON(w, 200, map[string]any{"ok": true, "summary": summary, "checked_at": saved.LastCheckAt})

	case sub == "sync-leases" && r.Method == http.MethodPost:
		cfg := loadRouterAdapterConfig()
		cnt, leases, err := syncRouterLeasesInternal(cfg)
		if err != nil {
			writeJSON(w, 200, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		routerAdapterMu.Lock()
		saved := loadRouterAdapterConfig()
		saved.LastSyncCount = cnt
		saved.LastCheckAt = time.Now().Format("2006-01-02 15:04:05")
		_ = saveRouterAdapterConfig(saved)
		routerAdapterMu.Unlock()
		writeJSON(w, 200, map[string]any{"ok": true, "count": cnt, "leases": leases})

	case sub == "apply" && r.Method == http.MethodPost:
		cfg := loadRouterAdapterConfig()
		if err := validateRouterBaseURL(cfg.BaseURL); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		gw := strings.TrimSpace(cfg.GatewayIP)
		if net.ParseIP(gw) == nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "无效的 m@m 网关 IP"})
			return
		}
		cidrs := collectSelectedProxyCIDRs(cfg)
		switch cfg.Type {
		case "routeros":
			if cfg.SplitMode != "fasttrack_minimal" {
				_, script := generateRouterIntegrationScript(cfg)
				writeJSON(w, 200, map[string]any{
					"ok":      true,
					"manual":  true,
					"message": "全量 Mangle 模式涉及现有防火墙顺序，为安全起见请检查下方生成脚本并在 RouterOS 终端粘贴执行",
					"script":  script,
				})
				return
			}
			// Idempotent write of minimal FastTrack routes with clear Chinese comments
			existingRaw, err := rosAdapterReq(cfg, "GET", "/rest/ip/route", nil)
			if err != nil {
				writeJSON(w, 200, map[string]any{"ok": false, "error": "读取 RouterOS 路由表失败: " + err.Error()})
				return
			}
			var existing []map[string]any
			_ = json.Unmarshal(existingRaw, &existing)
			existDst := map[string]bool{}
			for _, r0 := range existing {
				if dst, _ := r0["dst-address"].(string); dst != "" {
					existDst[dst] = true
				}
			}
			added := 0
			for _, cidr := range cidrs {
				if existDst[cidr] {
					continue
				}
				_, perr := rosAdapterReq(cfg, "PUT", "/rest/ip/route", map[string]any{
					"dst-address": cidr,
					"gateway":     gw,
					"distance":    "1",
					"comment":     fmt.Sprintf("【m@m自动对接】极简分流牵引 (%s)", cidr),
				})
				if perr == nil {
					added++
					existDst[cidr] = true
				}
			}
			writeJSON(w, 200, map[string]any{
				"ok":      true,
				"added":   added,
				"message": fmt.Sprintf("已成功向 RouterOS 幂等写入 %d 条极简分流静态路由（均附带中文注释，保留 FastTrack 硬件加速）", added),
			})

		case "ikuai":
			cli, base, ck, err := ikuaiLogin(cfg)
			if err != nil {
				writeJSON(w, 200, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			added := 0
			skipped := 0
			failed := 0
			lastErr := ""
			iface := cfg.LANInterface
			if iface == "" || iface == "bridge-lan" || iface == "br-lan" {
				iface = "lan1"
			}
			// Read existing static routes to stay idempotent
			existDst := map[string]bool{}
			if sraw, serr := ikuaiCall(base, cli, ck, "static_rt", "show", map[string]any{"TYPE": "data", "limit": "0,500"}); serr == nil {
				type rtRow struct {
					DstAddr string `json:"dst_addr"`
					Netmask string `json:"netmask"`
				}
				if rows, derr := decodeIKuaiRows[rtRow](sraw); derr == nil {
					for _, r0 := range rows {
						existDst[r0.DstAddr+"/"+r0.Netmask] = true
					}
				}
			}
			for _, cidr := range cidrs {
				ip, ipNet, perr := net.ParseCIDR(cidr)
				if perr != nil || ipNet == nil {
					continue
				}
				mask := net.IP(ipNet.Mask).To4()
				if mask == nil {
					continue
				}
				if existDst[ip.String()+"/"+mask.String()] {
					skipped++
					continue
				}
				// iKuai v4 rejects static_rt tagname values longer than 15
				// characters. Use a stable 15-character digest tag.
				tagSum := md5.Sum([]byte(cidr))
				tag := "mamrt" + hex.EncodeToString(tagSum[:])[:10]
				respRaw, cerr := ikuaiCall(base, cli, ck, "static_rt", "add", map[string]any{
					"enabled":   "yes",
					"ip_type":   4,
					"interface": iface,
					"tagname":   tag,
					"dst_addr":  ip.String(),
					"netmask":   mask.String(),
					"gateway":   gw,
					"prio":      1,
					"comment":   sanitizeIKuaiComment("mam自动对接-" + cidr),
				})
				if cerr != nil {
					failed++
					lastErr = cerr.Error()
					continue
				}
				if ok, emsg := ikuaiRespOK(respRaw); ok {
					added++
				} else {
					failed++
					if emsg != "" {
						lastErr = emsg
					}
				}
			}
			msg := fmt.Sprintf("已向爱快 iKuai 幂等写入 %d 条极简分流静态路由（已存在跳过 %d 条）", added, skipped)
			if failed > 0 {
				if lastErr == "" {
					lastErr = "未知错误"
				}
				writeJSON(w, 200, map[string]any{
					"ok":      false,
					"added":   added,
					"skipped": skipped,
					"failed":  failed,
					"message": msg,
					"error":   fmt.Sprintf("爱快静态路由写入失败 %d 条：%s", failed, lastErr),
				})
				return
			}
			writeJSON(w, 200, map[string]any{
				"ok":      true,
				"added":   added,
				"skipped": skipped,
				"message": msg,
			})

		default:
			_, script := generateRouterIntegrationScript(cfg)
			writeJSON(w, 200, map[string]any{
				"ok":      true,
				"manual":  true,
				"message": "已生成无损对接脚本，请复制到主路由 SSH 终端一键粘贴执行",
				"script":  script,
			})
		}

	case sub == "sync-inbounds" && r.Method == http.MethodPost:
		cfg := loadRouterAdapterConfig()
		if err := validateRouterBaseURL(cfg.BaseURL); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		gw := strings.TrimSpace(cfg.GatewayIP)
		if net.ParseIP(gw) == nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "无效的 m@m 网关 IPv4 地址"})
			return
		}
		homePorts := collectHomeInboundPorts()
		wantAll := map[string]bool{}
		for _, hp := range homePorts {
			portStr := fmt.Sprintf("%d", hp.Port)
			for _, np := range hp.NetProtos {
				wantAll[np+":"+portStr] = true
			}
		}
		gwV6 := detectPrimaryIPv6ULA()
		switch cfg.Type {
		case "routeros":
			existV4 := map[string]bool{}
			removedV4, removedV4Flt := 0, 0
			if b, err := rosAdapterReq(cfg, "GET", "/rest/ip/firewall/nat", nil); err == nil {
				var rows []map[string]any
				_ = json.Unmarshal(b, &rows)
				for _, r0 := range rows {
					if r0["chain"] == "dstnat" && r0["action"] == "dst-nat" {
						proto, _ := r0["protocol"].(string)
						dp, _ := r0["dst-port"].(string)
						ta, _ := r0["to-addresses"].(string)
						cmt, _ := r0["comment"].(string)
						id, _ := r0[".id"].(string)
						key := strings.ToLower(proto) + ":" + dp
						if ta == gw && dp != "" && id != "" && strings.HasPrefix(cmt, "【m@mSTUN】") && !wantAll[key] {
							if _, derr := rosAdapterReq(cfg, "DELETE", "/rest/ip/firewall/nat/"+id, nil); derr == nil {
								removedV4++
								continue
							}
						}
						if ta == gw && dp != "" {
							existV4[key] = true
						}
					}
				}
			}
			existV4Flt := map[string]bool{}
			wanDropAnchorID := ""
			if b, err := rosAdapterReq(cfg, "GET", "/rest/ip/firewall/filter", nil); err == nil {
				var rows []map[string]any
				_ = json.Unmarshal(b, &rows)
				for _, r0 := range rows {
					if r0["chain"] != "forward" {
						continue
					}
					act, _ := r0["action"].(string)
					inList, _ := r0["in-interface-list"].(string)
					if act == "drop" && inList == "WAN" && wanDropAnchorID == "" {
						if id, _ := r0[".id"].(string); id != "" {
							wanDropAnchorID = id
						}
					}
					if act == "accept" {
						proto, _ := r0["protocol"].(string)
						dp, _ := r0["dst-port"].(string)
						da, _ := r0["dst-address"].(string)
						cmt, _ := r0["comment"].(string)
						id, _ := r0[".id"].(string)
						key := strings.ToLower(proto) + ":" + dp
						if da == gw && dp != "" && id != "" && strings.HasPrefix(cmt, "【m@mSTUN放行】") && !wantAll[key] {
							if _, derr := rosAdapterReq(cfg, "DELETE", "/rest/ip/firewall/filter/"+id, nil); derr == nil {
								removedV4Flt++
								continue
							}
						}
						if da == gw && dp != "" {
							existV4Flt[key] = true
						}
					}
				}
			}
			existV6Nat := map[string]bool{}
			existV6Flt := map[string]bool{}
			if gwV6 != "" {
				if b, err := rosAdapterReq(cfg, "GET", "/rest/ipv6/firewall/nat", nil); err == nil {
					var rows []map[string]any
					_ = json.Unmarshal(b, &rows)
					for _, r0 := range rows {
						if r0["chain"] == "dstnat" && r0["action"] == "dst-nat" {
							proto, _ := r0["protocol"].(string)
							dp, _ := r0["dst-port"].(string)
							ta, _ := r0["to-address"].(string)
							if strings.HasPrefix(ta, gwV6) && dp != "" {
								existV6Nat[strings.ToLower(proto)+":"+dp] = true
							}
						}
					}
				}
				if b, err := rosAdapterReq(cfg, "GET", "/rest/ipv6/firewall/filter", nil); err == nil {
					var rows []map[string]any
					_ = json.Unmarshal(b, &rows)
					for _, r0 := range rows {
						if r0["chain"] == "forward" && r0["action"] == "accept" {
							proto, _ := r0["protocol"].(string)
							dp, _ := r0["dst-port"].(string)
							da, _ := r0["dst-address"].(string)
							if strings.HasPrefix(da, gwV6) && dp != "" {
								existV6Flt[strings.ToLower(proto)+":"+dp] = true
							}
						}
					}
				}
			}
			addedV4, addedV4Flt, addedV6 := 0, 0, 0
			for _, hp := range homePorts {
				portStr := fmt.Sprintf("%d", hp.Port)
				tag := "m@m入口"
				if hp.Source == "stun_tunnel" {
					tag = "m@mSTUN"
				}
				for _, np := range hp.NetProtos {
					key := np + ":" + portStr
					if !existV4[key] {
						_, err := rosAdapterReq(cfg, "PUT", "/rest/ip/firewall/nat", map[string]any{
							"chain":             "dstnat",
							"in-interface-list": "WAN",
							"protocol":          np,
							"dst-port":          portStr,
							"action":            "dst-nat",
							"to-addresses":      gw,
							"to-ports":          portStr,
							"comment":           fmt.Sprintf("【%s】%s %s/%d → %s", tag, hp.Name, strings.ToUpper(np), hp.Port, gw),
						})
						if err == nil {
							addedV4++
							existV4[key] = true
						}
					}
					if !existV4Flt[key] {
						fltBody := map[string]any{
							"chain":             "forward",
							"in-interface-list": "WAN",
							"protocol":          np,
							"dst-address":       gw,
							"dst-port":          portStr,
							"action":            "accept",
							"comment":           fmt.Sprintf("【%s放行】%s %s/%d → %s", tag, hp.Name, strings.ToUpper(np), hp.Port, gw),
						}
						if wanDropAnchorID != "" {
							fltBody["place-before"] = wanDropAnchorID
						}
						if _, err := rosAdapterReq(cfg, "PUT", "/rest/ip/firewall/filter", fltBody); err == nil {
							addedV4Flt++
							existV4Flt[key] = true
						}
					}
					if gwV6 != "" && hp.Source != "stun_tunnel" && !existV6Nat[key] {
						_, err := rosAdapterReq(cfg, "PUT", "/rest/ipv6/firewall/nat", map[string]any{
							"chain":             "dstnat",
							"in-interface-list": "WAN",
							"protocol":          np,
							"dst-port":          portStr,
							"action":            "dst-nat",
							"to-address":        gwV6 + "/128",
							"to-ports":          portStr,
							"comment":           fmt.Sprintf("【m@m入口IPv6】%s %s/%d → %s", hp.Name, strings.ToUpper(np), hp.Port, gwV6),
						})
						if err == nil {
							addedV6++
							existV6Nat[key] = true
						}
					}
					if gwV6 != "" && hp.Source != "stun_tunnel" && !existV6Flt[key] {
						if _, err := rosAdapterReq(cfg, "PUT", "/rest/ipv6/firewall/filter", map[string]any{
							"chain":             "forward",
							"in-interface-list": "WAN",
							"protocol":          np,
							"dst-address":       gwV6 + "/128",
							"dst-port":          portStr,
							"action":            "accept",
							"comment":           fmt.Sprintf("【m@m入口IPv6放行】%s %s/%d", hp.Name, strings.ToUpper(np), hp.Port),
						}); err == nil {
							existV6Flt[key] = true
						}
					}
				}
			}
			msg := fmt.Sprintf("外网端口联动完成：新增 IPv4 映射 %d 条、IPv4 防火墙放行 %d 条、IPv6 映射 %d 条", addedV4, addedV4Flt, addedV6)
			if removedV4 > 0 || removedV4Flt > 0 {
				msg += fmt.Sprintf("，回收过期 STUN 规则 %d 条映射 + %d 条放行", removedV4, removedV4Flt)
			}
			if addedV4 == 0 && addedV4Flt == 0 && addedV6 == 0 && removedV4 == 0 && removedV4Flt == 0 {
				msg = fmt.Sprintf("所有 %d 个外网/STUN 端口在 RouterOS 上均已就绪（DNAT + 放行），无需重复添加", len(homePorts))
			}
			syncedKeys := map[string]bool{}
			for k := range existV4 {
				if existV4Flt[k] {
					syncedKeys[k] = true
				}
			}
			markSTUNTunnelsRouterSynced(cfg.Type, syncedKeys)
			writeJSON(w, 200, map[string]any{"ok": true, "added_v4": addedV4, "added_v4_filter": addedV4Flt, "added_v6": addedV6, "removed_v4": removedV4, "removed_v4_filter": removedV4Flt, "ports": homePorts, "message": msg})

		case "ikuai":
			cli, base, ck, err := ikuaiLogin(cfg)
			if err != nil {
				writeJSON(w, 200, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			exist := map[string]bool{}
			if raw, serr := ikuaiCall(base, cli, ck, "dnat", "show", map[string]any{"TYPE": "data", "limit": "0,500"}); serr == nil {
				type dnatRow struct {
					Protocol string `json:"protocol"`
					WanPort  string `json:"wan_port"`
				}
				if rows, derr := decodeIKuaiRows[dnatRow](raw); derr == nil {
					for _, r0 := range rows {
						p := strings.ToLower(strings.TrimSpace(r0.Protocol))
						wp := strings.TrimSpace(r0.WanPort)
						if wp == "" {
							continue
						}
						if p == "tcp+udp" || p == "any" {
							exist["tcp:"+wp] = true
							exist["udp:"+wp] = true
						} else {
							exist[p+":"+wp] = true
						}
					}
				}
			}
			wanIf := "wan1"
			if wraw, werr := ikuaiCall(base, cli, ck, "wan", "show", map[string]any{"TYPE": "data"}); werr == nil {
				type wanRow struct {
					Name string `json:"name"`
				}
				if rows, derr := decodeIKuaiRows[wanRow](wraw); derr == nil && len(rows) > 0 && strings.TrimSpace(rows[0].Name) != "" {
					wanIf = strings.TrimSpace(rows[0].Name)
				}
			}
			added, skipped := 0, 0
			var lastErr string
			for _, hp := range homePorts {
				portStr := fmt.Sprintf("%d", hp.Port)
				tag := "m@m回家"
				switch hp.Source {
				case "reverse_proxy":
					tag = "m@m反代"
				case "port_forward":
					tag = "m@m映射"
				case "stun_tunnel":
					tag = "m@mSTUN"
				}
				for _, np := range hp.NetProtos {
					key := strings.ToLower(np) + ":" + portStr
					if exist[key] {
						skipped++
						continue
					}
					respRaw, aerr := ikuaiCall(base, cli, ck, "dnat", "add", map[string]any{
						"enabled":   "yes",
						"interface": wanIf,
						"tagname":   fmt.Sprintf("mam-%s-%d", strings.ToLower(np), hp.Port),
						"protocol":  strings.ToLower(np),
						"wan_port":  portStr,
						"lan_addr":  gw,
						"lan_port":  portStr,
						"comment":   sanitizeIKuaiComment(tag + "-" + hp.Name),
					})
					if aerr != nil {
						lastErr = aerr.Error()
						continue
					}
					if ok, emsg := ikuaiRespOK(respRaw); ok {
						added++
						exist[key] = true
					} else if emsg != "" {
						lastErr = emsg
					}
				}
			}
			msg := fmt.Sprintf("爱快 iKuai 外网入口端口同步完成：新增 DNAT 映射 %d 条，跳过已存在 %d 条（接口 %s）", added, skipped, wanIf)
			if added == 0 && skipped > 0 {
				msg = fmt.Sprintf("所有 %d 个外网入口端口在爱快 iKuai 上均已就绪，无需重复添加", len(homePorts))
			} else if added == 0 && lastErr != "" {
				writeJSON(w, 200, map[string]any{"ok": false, "error": "爱快写入端口映射失败: " + lastErr})
				return
			}
			writeJSON(w, 200, map[string]any{"ok": true, "added_v4": added, "skipped": skipped, "ports": homePorts, "message": msg})

		case "openwrt":
			tok, err := openwrtLogin(cfg)
			if err != nil {
				writeJSON(w, 200, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			exist := map[string]bool{}
			if raw, gerr := openwrtUbusCall(cfg, tok, "uci", "get", map[string]any{"config": "firewall"}); gerr == nil {
				var obj struct {
					Values map[string]map[string]any `json:"values"`
				}
				if json.Unmarshal(raw, &obj) == nil {
					for _, v := range obj.Values {
						if v[".type"] != "redirect" {
							continue
						}
						dp := fmt.Sprintf("%v", v["src_dport"])
						if dp == "" || dp == "<nil>" {
							continue
						}
						var protos []string
						switch p := v["proto"].(type) {
						case string:
							for _, part := range strings.Fields(strings.ToLower(p)) {
								protos = append(protos, part)
							}
						case []any:
							for _, item := range p {
								protos = append(protos, strings.ToLower(fmt.Sprintf("%v", item)))
							}
						}
						if len(protos) == 0 {
							protos = []string{"tcp", "udp"}
						}
						for _, pr := range protos {
							if pr == "tcpudp" || pr == "all" {
								exist["tcp:"+dp] = true
								exist["udp:"+dp] = true
							} else {
								exist[pr+":"+dp] = true
							}
						}
					}
				}
			}
			added, skipped := 0, 0
			var lastErr string
			for _, hp := range homePorts {
				portStr := fmt.Sprintf("%d", hp.Port)
				for _, np := range hp.NetProtos {
					proto := strings.ToLower(np)
					key := proto + ":" + portStr
					if exist[key] {
						skipped++
						continue
					}
					secName := fmt.Sprintf("mam_fwd_%s_%d", proto, hp.Port)
					if _, aerr := openwrtUbusCall(cfg, tok, "uci", "add", map[string]any{
						"config": "firewall",
						"type":   "redirect",
						"name":   secName,
					}); aerr != nil {
						lastErr = aerr.Error()
						continue
					}
					if _, serr := openwrtUbusCall(cfg, tok, "uci", "set", map[string]any{
						"config":  "firewall",
						"section": secName,
						"values": map[string]any{
							"name":      fmt.Sprintf("m@m-%s-%s-%d", hp.Source, proto, hp.Port),
							"src":       "wan",
							"dest":      "lan",
							"proto":     proto,
							"src_dport": portStr,
							"dest_ip":   gw,
							"dest_port": portStr,
							"target":    "DNAT",
							"enabled":   "1",
						},
					}); serr != nil {
						lastErr = serr.Error()
						continue
					}
					added++
					exist[key] = true
				}
			}
			if added > 0 {
				if cerr := commitAndReloadOpenWrtFirewall(cfg, tok); cerr != nil {
					writeJSON(w, 200, map[string]any{"ok": false, "error": cerr.Error()})
					return
				}
			}
			msg := fmt.Sprintf("OpenWrt 外网入口端口同步完成：新增防火墙转发 %d 条，跳过已存在 %d 条", added, skipped)
			if added == 0 && skipped > 0 {
				msg = fmt.Sprintf("所有 %d 个外网入口端口在 OpenWrt 上均已就绪，无需重复添加", len(homePorts))
			} else if added == 0 && lastErr != "" {
				writeJSON(w, 200, map[string]any{"ok": false, "error": "OpenWrt 写入端口转发失败: " + lastErr})
				return
			}
			writeJSON(w, 200, map[string]any{"ok": true, "added_v4": added, "skipped": skipped, "ports": homePorts, "message": msg})

		default:
			cfg.SyncHomePorts = true
			_, script := generateRouterIntegrationScript(cfg)
			writeJSON(w, 200, map[string]any{
				"ok":      true,
				"manual":  true,
				"ports":   homePorts,
				"script":  script,
				"message": fmt.Sprintf("已将 %d 个回家入站端口合并至主路由对接脚本，请复制执行", len(homePorts)),
			})
		}

	case sub == "port-mappings" && r.Method == http.MethodGet:
		cfg := loadRouterAdapterConfig()
		if strings.TrimSpace(cfg.Password) == "" {
			if rosCfg, ok := loadROSTelemetryConfig(); ok && rosCfg.Pass != "" {
				cfg.Type = "routeros"
				cfg.BaseURL = rosCfg.URL
				cfg.Username = rosCfg.User
				cfg.Password = rosCfg.Pass
				cfg.SkipTLSVerify = true
			}
		}
		if strings.TrimSpace(cfg.BaseURL) == "" || strings.TrimSpace(cfg.Password) == "" {
			writeJSON(w, 200, map[string]any{
				"ok":          true,
				"configured":  false,
				"router_type": cfg.Type,
				"items":       []RouterPortMapping{},
			})
			return
		}
		if err := validateRouterBaseURL(cfg.BaseURL); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "configured": true, "router_type": cfg.Type, "error": err.Error(), "items": []RouterPortMapping{}})
			return
		}
		items, err := fetchRouterPortMappings(cfg)
		if err != nil {
			writeJSON(w, 200, map[string]any{
				"ok":          false,
				"configured":  true,
				"router_type": cfg.Type,
				"error":       err.Error(),
				"items":       []RouterPortMapping{},
			})
			return
		}
		writeJSON(w, 200, map[string]any{
			"ok":          true,
			"configured":  true,
			"router_type": cfg.Type,
			"router_url":  cfg.BaseURL,
			"count":       len(items),
			"items":       items,
		})

	default:
		writeJSON(w, 404, map[string]any{"ok": false, "error": "unknown router-adapter endpoint"})
	}
}

// ============================================================================
// 通用主路由设备全网阻断联动（RouterOS / OpenWrt / 爱快）
//   - 仅管理带专属前缀（【m@m设备管控】 / mam_dg_ / mam-dg:）的规则，绝不触碰用户自有防火墙
//   - 当设备分组命中 REJECT 定时断网窗口时自动下发，窗口结束自动撤除恢复全网上网
// ============================================================================

type RouterBlockTarget struct {
	MAC   string
	IP    string
	Name  string
	Group string
}

var (
	routerBlockMu      sync.Mutex
	lastRouterBlockSig string
	routerBlockState   struct {
		Configured bool   `json:"configured"`
		RouterType string `json:"router_type"`
		BlockedCnt int    `json:"blocked_count"`
		LastSyncAt string `json:"last_sync_at"`
		LastError  string `json:"last_error,omitempty"`
	}
)

func getRouterBlockSyncStatus() map[string]any {
	cfg := loadRouterAdapterConfig()
	configured := strings.TrimSpace(cfg.BaseURL) != "" && strings.TrimSpace(cfg.Password) != "" &&
		(cfg.Type == "routeros" || cfg.Type == "openwrt" || cfg.Type == "ikuai")
	routerBlockMu.Lock()
	defer routerBlockMu.Unlock()
	return map[string]any{
		"configured":    configured,
		"router_type":   cfg.Type,
		"router_url":    cfg.BaseURL,
		"blocked_count": routerBlockState.BlockedCnt,
		"last_sync_at":  routerBlockState.LastSyncAt,
		"last_error":    routerBlockState.LastError,
	}
}

func syncRouterDeviceGroupBlocks(targets []RouterBlockTarget) {
	cfg := loadRouterAdapterConfig()
	if strings.TrimSpace(cfg.BaseURL) == "" || strings.TrimSpace(cfg.Password) == "" {
		return
	}
	if cfg.Type != "routeros" && cfg.Type != "openwrt" && cfg.Type != "ikuai" {
		return
	}
	if err := validateRouterBaseURL(cfg.BaseURL); err != nil {
		routerBlockMu.Lock()
		routerBlockState.LastError = err.Error()
		routerBlockMu.Unlock()
		return
	}
	// Deterministic signature to skip redundant API calls
	parts := make([]string, 0, len(targets))
	for _, t := range targets {
		parts = append(parts, t.MAC+"|"+t.IP+"|"+t.Group)
	}
	// Simple insertion sort (small slice)
	for i := 1; i < len(parts); i++ {
		for j := i; j > 0 && parts[j] < parts[j-1]; j-- {
			parts[j], parts[j-1] = parts[j-1], parts[j]
		}
	}
	sig := cfg.Type + "@" + cfg.BaseURL + "#" + strings.Join(parts, ";")

	routerBlockMu.Lock()
	if sig == lastRouterBlockSig {
		routerBlockMu.Unlock()
		return
	}
	routerBlockMu.Unlock()

	var err error
	switch cfg.Type {
	case "routeros":
		err = syncRouterOSDeviceBlocks(cfg, targets)
	case "openwrt":
		err = syncOpenWrtDeviceBlocks(cfg, targets)
	case "ikuai":
		err = syncIKuaiDeviceBlocks(cfg, targets)
	}

	routerBlockMu.Lock()
	routerBlockState.Configured = true
	routerBlockState.RouterType = cfg.Type
	routerBlockState.LastSyncAt = time.Now().Format("2006-01-02 15:04:05")
	if err != nil {
		routerBlockState.LastError = err.Error()
		routerBlockState.BlockedCnt = 0
		// Never cache a failed signature as the previous successful state;
		// otherwise removing the failing target can match an older cached
		// signature and skip the cleanup retry.
		lastRouterBlockSig = ""
	} else {
		routerBlockState.LastError = ""
		routerBlockState.BlockedCnt = len(targets)
		lastRouterBlockSig = sig
	}
	routerBlockMu.Unlock()
}

func syncRouterOSDeviceBlocks(cfg RouterAdapterConfig, targets []RouterBlockTarget) error {
	var v4Targets, v6Targets []RouterBlockTarget
	for _, t := range targets {
		ip := net.ParseIP(strings.TrimSpace(t.IP))
		if ip == nil {
			continue
		}
		if ip.To4() != nil {
			v4Targets = append(v4Targets, t)
		} else {
			v6Targets = append(v6Targets, t)
		}
	}
	if err := syncRouterOSDeviceBlocksFamily(cfg, v4Targets, "/rest/ip/firewall/filter"); err != nil {
		return err
	}
	// Attempt to clean up obsolete IPv6 rules even when the current target set
	// is empty. If the router has no IPv6 firewall support, only ignore that
	// error when there are no IPv6 targets to apply.
	if err := syncRouterOSDeviceBlocksFamily(cfg, v6Targets, "/rest/ipv6/firewall/filter"); err != nil {
		if len(v6Targets) > 0 {
			return err
		}
		log.Printf("[router] IPv6 设备封禁清理失败（当前无 IPv6 目标）: %v", err)
	}
	return nil
}

func syncRouterOSDeviceBlocksFamily(cfg RouterAdapterConfig, targets []RouterBlockTarget, endpoint string) error {
	const prefix = "【m@m设备管控】"
	raw, err := rosAdapterReq(cfg, "GET", endpoint, nil)
	if err != nil {
		return err
	}
	var rows []map[string]any
	if err := json.Unmarshal(raw, &rows); err != nil {
		return err
	}
	firstForwardID := ""
	existing := map[string]string{} // ip -> .id
	for _, r := range rows {
		id, _ := r[".id"].(string)
		ch, _ := r["chain"].(string)
		if ch == "forward" && firstForwardID == "" && id != "" {
			firstForwardID = id
		}
		cmt, _ := r["comment"].(string)
		if strings.HasPrefix(cmt, prefix) {
			ip, _ := r["src-address"].(string)
			if parsed := net.ParseIP(strings.TrimSpace(ip)); parsed != nil {
				ip = parsed.String()
			}
			if ip != "" && id != "" {
				existing[ip] = id
			}
		}
	}
	want := map[string]RouterBlockTarget{}
	for _, t := range targets {
		ip := net.ParseIP(strings.TrimSpace(t.IP))
		if ip != nil {
			want[ip.String()] = t
		}
	}
	// Remove obsolete managed block rules (propagate errors so signature cache retries on failure)
	var firstDelErr error
	for ip, id := range existing {
		if _, keep := want[ip]; !keep {
			if _, derr := rosAdapterReq(cfg, "DELETE", endpoint+"/"+id, nil); derr != nil && firstDelErr == nil {
				firstDelErr = fmt.Errorf("删除旧封禁规则 %s 失败: %w", ip, derr)
			}
		}
	}
	if firstDelErr != nil {
		return firstDelErr
	}
	// Add missing managed block rules at top of forward chain
	for ip, t := range want {
		if _, ok := existing[ip]; ok {
			continue
		}
		nm := t.Name
		if nm == "" {
			nm = ip
		}
		body := map[string]any{
			"chain":              "forward",
			"action":             "drop",
			"src-address":        ip,
			"out-interface-list": "WAN",
			"comment":            fmt.Sprintf("%s%s (%s)", prefix, nm, t.Group),
		}
		if firstForwardID != "" {
			body["place-before"] = firstForwardID
		}
		if _, perr := rosAdapterReq(cfg, "PUT", endpoint, body); perr != nil {
			return perr
		}
	}
	return nil
}

func syncOpenWrtDeviceBlocks(cfg RouterAdapterConfig, targets []RouterBlockTarget) error {
	tok, err := openwrtLogin(cfg)
	if err != nil {
		return err
	}
	res, err := openwrtUbusCall(cfg, tok, "uci", "get", map[string]any{"config": "firewall"})
	if err != nil {
		return err
	}
	var fw struct {
		Values map[string]map[string]any `json:"values"`
	}
	_ = json.Unmarshal(res, &fw)

	existing := map[string]string{} // mac -> section
	for sec, vals := range fw.Values {
		nm, _ := vals["name"].(string)
		if strings.HasPrefix(nm, "mam_dg_") {
			mac := normalizeMAC(fmt.Sprintf("%v", vals["src_mac"]))
			if mac != "" {
				existing[mac] = sec
			}
		}
	}
	want := map[string]RouterBlockTarget{}
	for _, t := range targets {
		mac := normalizeMAC(t.MAC)
		if mac != "" {
			want[mac] = t
		}
	}
	changed := false
	for mac, sec := range existing {
		if _, keep := want[mac]; !keep {
			if _, derr := openwrtUbusCall(cfg, tok, "uci", "delete", map[string]any{"config": "firewall", "section": sec}); derr != nil {
				return fmt.Errorf("OpenWrt 删除旧封禁规则 %s 失败: %v", sec, derr)
			}
			changed = true
		}
	}
	for mac, t := range want {
		if _, ok := existing[mac]; ok {
			continue
		}
		secName := "mam_dg_" + strings.ReplaceAll(strings.ToLower(mac), ":", "")
		_, _ = openwrtUbusCall(cfg, tok, "uci", "add", map[string]any{"config": "firewall", "type": "rule", "name": secName})
		_, _ = openwrtUbusCall(cfg, tok, "uci", "set", map[string]any{
			"config":  "firewall",
			"section": secName,
			"values": map[string]any{
				"name":    secName + "_" + t.Group,
				"src":     "lan",
				"dest":    "wan",
				"proto":   "all",
				"src_mac": mac,
				"target":  "REJECT",
			},
		})
		changed = true
	}
	if changed {
		if err := commitAndReloadOpenWrtFirewall(cfg, tok); err != nil {
			return err
		}
	}
	return nil
}

func syncIKuaiDeviceBlocks(cfg RouterAdapterConfig, targets []RouterBlockTarget) error {
	cli, base, ck, err := ikuaiLogin(cfg)
	if err != nil {
		return err
	}
	raw, err := ikuaiCall(base, cli, ck, "acl_mac", "show", map[string]any{"TYPE": "data", "limit": "0,500"})
	if err != nil {
		return err
	}
	type aclRow struct {
		ID      int    `json:"id"`
		MAC     string `json:"mac"`
		Comment string `json:"comment"`
	}
	rows, _ := decodeIKuaiRows[aclRow](raw)

	existing := map[string]int{} // mac -> id
	for _, r := range rows {
		if strings.HasPrefix(r.Comment, "mam-dg:") {
			existing[normalizeMAC(r.MAC)] = r.ID
		}
	}
	want := map[string]RouterBlockTarget{}
	for _, t := range targets {
		mac := normalizeMAC(t.MAC)
		if mac != "" {
			want[mac] = t
		}
	}
	var delIDs []string
	for mac, id := range existing {
		if _, keep := want[mac]; !keep {
			delIDs = append(delIDs, fmt.Sprintf("%d", id))
		}
	}
	if len(delIDs) > 0 {
		delRaw, derr := ikuaiCall(base, cli, ck, "acl_mac", "del", map[string]any{"id": strings.Join(delIDs, ",")})
		if derr != nil {
			return fmt.Errorf("爱快删除旧封禁规则失败: %v", derr)
		}
		if ok, msg := ikuaiRespOK(delRaw); !ok {
			return fmt.Errorf("爱快删除旧封禁规则被拒绝: %s", msg)
		}
	}
	iface := cfg.LANInterface
	if iface == "" || iface == "bridge-lan" || iface == "br-lan" {
		iface = "lan1"
	}
	for mac, t := range want {
		if _, ok := existing[mac]; ok {
			continue
		}
		// iKuai v4 rejects acl_mac tagname values longer than 15 characters.
		tag := "mam" + strings.ReplaceAll(strings.ToLower(mac), ":", "")
		if len(tag) > 15 {
			tag = tag[:15]
		}
		respRaw, aerr := ikuaiCall(base, cli, ck, "acl_mac", "add", map[string]any{
			"enabled": "yes",
			"tagname": tag,
			"mac":     mac,
			"comment": sanitizeIKuaiComment("mam-dg:" + t.Name),
		})
		if aerr != nil {
			return aerr
		}
		if ok, msg := ikuaiRespOK(respRaw); !ok {
			return fmt.Errorf("爱快 acl_mac 写入失败: %s", msg)
		}
	}
	return nil
}

// ============================================================================
// 通用主路由现役端口映射只读拉取（RouterOS / OpenWrt / 爱快）
// ============================================================================

type RouterPortMapping struct {
	ID         string `json:"id"`
	Source     string `json:"source"`   // "routeros" | "openwrt" | "ikuai"
	Stack      string `json:"stack"`    // "ipv4" | "ipv6"
	Protocol   string `json:"protocol"` // "TCP" | "UDP" | "TCP/UDP"
	ListenPort string `json:"listen_port"`
	TargetAddr string `json:"target_addr"`
	TargetPort string `json:"target_port"`
	Enabled    bool   `json:"enabled"`
	Comment    string `json:"comment"`
	InIface    string `json:"in_iface,omitempty"`
}

func fetchRouterPortMappings(cfg RouterAdapterConfig) ([]RouterPortMapping, error) {
	switch cfg.Type {
	case "routeros":
		var out []RouterPortMapping
		if b, err := rosAdapterReq(cfg, "GET", "/rest/ip/firewall/nat", nil); err == nil {
			var rows []map[string]any
			_ = json.Unmarshal(b, &rows)
			for _, r := range rows {
				if r["chain"] != "dstnat" || r["action"] != "dst-nat" {
					continue
				}
				dp, _ := r["dst-port"].(string)
				if dp == "" || dp == "53" {
					continue
				}
				ta, _ := r["to-addresses"].(string)
				tp, _ := r["to-ports"].(string)
				if tp == "" {
					tp = dp
				}
				proto, _ := r["protocol"].(string)
				cmt, _ := r["comment"].(string)
				inIf, _ := r["in-interface-list"].(string)
				if inIf == "" {
					inIf, _ = r["in-interface"].(string)
				}
				dis, _ := r["disabled"].(string)
				id, _ := r[".id"].(string)
				out = append(out, RouterPortMapping{
					ID:         "v4-" + id,
					Source:     "routeros",
					Stack:      "ipv4",
					Protocol:   strings.ToUpper(proto),
					ListenPort: dp,
					TargetAddr: ta,
					TargetPort: tp,
					Enabled:    dis != "true",
					Comment:    cmt,
					InIface:    inIf,
				})
			}
		} else {
			return nil, err
		}
		if b6, err := rosAdapterReq(cfg, "GET", "/rest/ipv6/firewall/nat", nil); err == nil {
			var rows []map[string]any
			_ = json.Unmarshal(b6, &rows)
			for _, r := range rows {
				if r["chain"] != "dstnat" || r["action"] != "dst-nat" {
					continue
				}
				dp, _ := r["dst-port"].(string)
				if dp == "" {
					continue
				}
				ta, _ := r["to-address"].(string)
				tp, _ := r["to-ports"].(string)
				if tp == "" {
					tp = dp
				}
				proto, _ := r["protocol"].(string)
				cmt, _ := r["comment"].(string)
				inIf, _ := r["in-interface-list"].(string)
				dis, _ := r["disabled"].(string)
				id, _ := r[".id"].(string)
				out = append(out, RouterPortMapping{
					ID:         "v6-" + id,
					Source:     "routeros",
					Stack:      "ipv6",
					Protocol:   strings.ToUpper(proto),
					ListenPort: dp,
					TargetAddr: strings.TrimSuffix(ta, "/128"),
					TargetPort: tp,
					Enabled:    dis != "true",
					Comment:    cmt,
					InIface:    inIf,
				})
			}
		}
		return out, nil

	case "openwrt":
		tok, err := openwrtLogin(cfg)
		if err != nil {
			return nil, err
		}
		res, err := openwrtUbusCall(cfg, tok, "uci", "get", map[string]any{"config": "firewall"})
		if err != nil {
			return nil, err
		}
		var fw struct {
			Values map[string]map[string]any `json:"values"`
		}
		_ = json.Unmarshal(res, &fw)
		out := []RouterPortMapping{}
		for sec, v := range fw.Values {
			if v[".type"] != "redirect" {
				continue
			}
			dp := fmt.Sprintf("%v", v["src_dport"])
			if dp == "" || dp == "<nil>" {
				continue
			}
			ta := fmt.Sprintf("%v", v["dest_ip"])
			tp := fmt.Sprintf("%v", v["dest_port"])
			if tp == "" || tp == "<nil>" {
				tp = dp
			}
			proto := strings.ToUpper(fmt.Sprintf("%v", v["proto"]))
			if proto == "<NIL>" || proto == "" {
				proto = "TCP/UDP"
			}
			nm, _ := v["name"].(string)
			en := fmt.Sprintf("%v", v["enabled"]) != "0"
			out = append(out, RouterPortMapping{
				ID:         sec,
				Source:     "openwrt",
				Stack:      "ipv4",
				Protocol:   proto,
				ListenPort: dp,
				TargetAddr: ta,
				TargetPort: tp,
				Enabled:    en,
				Comment:    nm,
				InIface:    fmt.Sprintf("%v", v["src"]),
			})
		}
		return out, nil

	case "ikuai":
		cli, base, ck, err := ikuaiLogin(cfg)
		if err != nil {
			return nil, err
		}
		raw, err := ikuaiCall(base, cli, ck, "dnat", "show", map[string]any{"TYPE": "data", "limit": "0,500"})
		if err != nil {
			return nil, err
		}
		type dnatRow struct {
			ID        int    `json:"id"`
			Enabled   string `json:"enabled"`
			Protocol  string `json:"protocol"`
			WanPort   string `json:"wan_port"`
			LanAddr   string `json:"lan_addr"`
			LanPort   string `json:"lan_port"`
			Interface string `json:"interface"`
			Comment   string `json:"comment"`
		}
		rows, _ := decodeIKuaiRows[dnatRow](raw)
		out := []RouterPortMapping{}
		for _, r := range rows {
			out = append(out, RouterPortMapping{
				ID:         fmt.Sprintf("%d", r.ID),
				Source:     "ikuai",
				Stack:      "ipv4",
				Protocol:   strings.ToUpper(r.Protocol),
				ListenPort: r.WanPort,
				TargetAddr: r.LanAddr,
				TargetPort: r.LanPort,
				Enabled:    r.Enabled != "no",
				Comment:    r.Comment,
				InIface:    r.Interface,
			})
		}
		return out, nil

	default:
		return []RouterPortMapping{}, nil
	}
}
