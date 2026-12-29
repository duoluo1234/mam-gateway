package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// ============================================================================
// Cloudflare Tunnel (cloudflared) Managed Integration
//   - GET  /api/mam/external/cftunnel/status  : 二进制版本、服务状态、近期日志
//   - PUT  /api/mam/external/cftunnel/config  : 保存配置（Token 存 0600 env 文件，不入 ps 命令行）并启停
//   - POST /api/mam/external/cftunnel/install : 一键从官方 Release 安装 cloudflared
//   - POST /api/mam/external/cftunnel/restart : 重启 mam-cloudflared.service
// ============================================================================

const (
	cfTunnelStateFile   = "/etc/mam/cf-tunnel.json"
	cfTunnelEnvFile     = "/etc/mam/cf-tunnel.env"
	cfTunnelBinPath     = "/usr/local/bin/cloudflared"
	cfTunnelServiceName = "mam-cloudflared.service"
	cfTunnelUnitPath    = "/etc/systemd/system/mam-cloudflared.service"
)

type CFTunnelConfig struct {
	Enabled        bool            `json:"enabled"`
	Token          string          `json:"token"`
	APIToken       string          `json:"api_token,omitempty"`
	Protocol       string          `json:"protocol"` // "http2" | "auto" | "quic"
	EdgeIP         string          `json:"edge_ip"`  // "auto" | "4" | "6"
	DisabledRoutes []CFTunnelRoute `json:"disabled_routes,omitempty"`
}

var (
	cfTunnelMu      sync.Mutex
	cfTunnelRouteMu sync.Mutex
)

func loadCFTunnelConfig() CFTunnelConfig {
	cfg := CFTunnelConfig{
		Enabled:  false,
		Protocol: "http2",
		EdgeIP:   "auto",
	}
	if b, err := os.ReadFile(cfTunnelStateFile); err == nil {
		_ = json.Unmarshal(b, &cfg)
	}
	if cfg.Protocol != "auto" && cfg.Protocol != "http2" && cfg.Protocol != "quic" {
		cfg.Protocol = "http2"
	}
	if cfg.EdgeIP != "auto" && cfg.EdgeIP != "4" && cfg.EdgeIP != "6" {
		cfg.EdgeIP = "auto"
	}
	return cfg
}

func saveCFTunnelConfig(cfg CFTunnelConfig) error {
	if err := os.MkdirAll(filepath.Dir(cfTunnelStateFile), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(cfTunnelStateFile, append(b, '\n'), 0o600)
}

func validateCFTunnelToken(tok string) error {
	tok = strings.TrimSpace(tok)
	if tok == "" {
		return nil
	}
	if len(tok) < 20 || len(tok) > 4096 || hasUnsafeLineChars(tok) || strings.ContainsAny(tok, " \t'\"\\$`") {
		return fmt.Errorf("Cloudflare Tunnel Token 格式无效或包含非法字符")
	}
	return nil
}

func detectCloudflaredVersion() (installed bool, ver string) {
	if _, err := os.Stat(cfTunnelBinPath); err != nil {
		return false, ""
	}
	out, err := exec.Command(cfTunnelBinPath, "--version").CombinedOutput()
	if err != nil {
		return true, "unknown"
	}
	line := strings.TrimSpace(strings.Split(string(out), "\n")[0])
	return true, line
}

func cfTunnelNeedsEdgeFallback() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip4", "region1.v2.argotunnel.com")
	if err != nil {
		return false
	}
	for _, ip := range ips {
		if v4 := ip.To4(); v4 != nil && isFakeIPAddr(v4.String()) {
			return true
		}
	}
	return false
}

func detectPhysicalIPv4() string {
	ifaceName := detectPhysicalIface()
	if ifaceName == "" {
		return ""
	}
	ifi, err := net.InterfaceByName(ifaceName)
	if err != nil {
		return ""
	}
	addrs, err := ifi.Addrs()
	if err != nil {
		return ""
	}
	for _, a := range addrs {
		ipn, ok := a.(*net.IPNet)
		if !ok || ipn.IP == nil {
			continue
		}
		v4 := ipn.IP.To4()
		if v4 == nil || v4.IsLoopback() || isFakeIPAddr(v4.String()) {
			continue
		}
		return v4.String()
	}
	return ""
}

func buildCFTunnelUnit(cfg CFTunnelConfig) string {
	args := []string{cfTunnelBinPath, "tunnel", "--no-autoupdate"}
	if cfg.Protocol == "http2" || cfg.Protocol == "quic" {
		args = append(args, "--protocol", cfg.Protocol)
	}
	if cfg.EdgeIP == "4" || cfg.EdgeIP == "6" {
		args = append(args, "--edge-ip-version", cfg.EdgeIP)
	}
	// Bind cloudflared outbound edge connections to the physical NIC IPv4 so they bypass local TUN (Mihomo/sing-box utun)
	// and connect directly to Cloudflare edge without hitting proxy TLS EOF.
	if cfg.EdgeIP != "6" {
		if physIP := detectPhysicalIPv4(); physIP != "" {
			args = append(args, "--edge-bind-address", physIP)
		}
	}
	// If local DNS returns Fake-IP (198.18.0.0/15) for argotunnel.com, pin official Cloudflare Tunnel Anycast edges.
	if cfTunnelNeedsEdgeFallback() {
		args = append(args,
			"--edge", "198.41.192.47:7844",
			"--edge", "198.41.192.7:7844",
			"--edge", "198.41.200.33:7844",
			"--edge", "198.41.200.63:7844",
		)
	}
	args = append(args, "run")
	return fmt.Sprintf(`[Unit]
Description=m@m Managed Cloudflare Tunnel (cloudflared)
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
EnvironmentFile=%s
ExecStart=%s
Restart=on-failure
RestartSec=5s
UMask=0077

[Install]
WantedBy=multi-user.target
`, cfTunnelEnvFile, strings.Join(args, " "))
}

func applyCFTunnelService(cfg CFTunnelConfig) error {
	if !cfg.Enabled || strings.TrimSpace(cfg.Token) == "" {
		_ = exec.Command("systemctl", "disable", "--now", cfTunnelServiceName).Run()
		_ = os.Remove(cfTunnelEnvFile)
		return nil
	}
	if _, err := os.Stat(cfTunnelBinPath); err != nil {
		return fmt.Errorf("尚未安装 cloudflared，请先点击「一键安装 cloudflared」")
	}
	// Store token in a 0600 EnvironmentFile so it never appears in process command line (ps aux)
	envContent := fmt.Sprintf("TUNNEL_TOKEN=%s\n", strings.TrimSpace(cfg.Token))
	if err := atomicWriteFile(cfTunnelEnvFile, []byte(envContent), 0o600); err != nil {
		return fmt.Errorf("写入隧道凭据文件失败: %w", err)
	}
	if err := atomicWriteFile(cfTunnelUnitPath, []byte(buildCFTunnelUnit(cfg)), 0o644); err != nil {
		return fmt.Errorf("写入 systemd 服务文件失败: %w", err)
	}
	_ = exec.Command("systemctl", "daemon-reload").Run()
	_ = exec.Command("systemctl", "reset-failed", cfTunnelServiceName).Run()
	if out, err := exec.Command("systemctl", "enable", "--now", cfTunnelServiceName).CombinedOutput(); err != nil {
		return fmt.Errorf("启动 Cloudflare Tunnel 失败: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	if out, err := exec.Command("systemctl", "restart", cfTunnelServiceName).CombinedOutput(); err != nil {
		return fmt.Errorf("重启 Cloudflare Tunnel 失败: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func installCloudflaredBinary() (string, error) {
	arch := runtime.GOARCH
	if arch != "amd64" && arch != "arm64" {
		return "", fmt.Errorf("暂不支持当前 CPU 架构 (%s)", arch)
	}
	wantName := fmt.Sprintf("cloudflared-linux-%s", arch)
	relRaw, err := ghGetJSON("https://api.github.com/repos/cloudflare/cloudflared/releases/latest")
	if err != nil {
		return "", fmt.Errorf("查询 cloudflared 官方 Release 失败: %w", err)
	}
	var rel struct {
		TagName string `json:"tag_name"`
		Assets  []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
			Digest             string `json:"digest"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(relRaw, &rel); err != nil || rel.TagName == "" {
		return "", fmt.Errorf("解析 cloudflared Release 响应失败")
	}
	dlURL := ""
	expectedSHA := ""
	for _, a := range rel.Assets {
		if a.Name == wantName {
			dlURL = a.BrowserDownloadURL
			expectedSHA = githubAssetDigestSHA256(a.Digest)
			break
		}
	}
	if dlURL == "" {
		return "", fmt.Errorf("cloudflared 官方 Release 未提供本机架构资产: %s", wantName)
	}
	resp, err := downloadViaProxy(dlURL)
	if err != nil {
		return "", fmt.Errorf("下载 cloudflared 失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("下载 cloudflared 返回 HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 120*1024*1024))
	if err != nil {
		return "", fmt.Errorf("读取 cloudflared 二进制失败: %w", err)
	}
	if err := verifyArtifactSHA256(raw, expectedSHA); err != nil {
		return "", fmt.Errorf("cloudflared 指纹校验失败: %w", err)
	}
	if len(raw) < 5*1024*1024 || !bytes.HasPrefix(raw, []byte{0x7f, 'E', 'L', 'F'}) {
		return "", fmt.Errorf("下载内容不是有效的 Linux ELF 二进制（%d 字节）", len(raw))
	}
	tf, err := os.CreateTemp(filepath.Dir(cfTunnelBinPath), ".cloudflared-new-*")
	if err != nil {
		return "", err
	}
	tmpPath := tf.Name()
	_ = tf.Close()
	defer os.Remove(tmpPath)
	if err := os.WriteFile(tmpPath, raw, 0o755); err != nil {
		return "", err
	}
	if err := os.Chmod(tmpPath, 0o755); err != nil {
		return "", err
	}
	verOut, verr := exec.Command(tmpPath, "--version").CombinedOutput()
	if verr != nil {
		return "", fmt.Errorf("预检新 cloudflared 二进制失败: %v (%s)", verr, strings.TrimSpace(string(verOut)))
	}
	if err := os.Rename(tmpPath, cfTunnelBinPath); err != nil {
		return "", err
	}
	return strings.TrimSpace(strings.Split(string(verOut), "\n")[0]), nil
}

type CFTunnelRoute struct {
	Hostname    string `json:"hostname"`
	Service     string `json:"service"`
	NoTLSVerify bool   `json:"no_tls_verify,omitempty"`
	Disabled    bool   `json:"disabled,omitempty"`
}

func parseCFTunnelTokenMeta(tok string) (accountID, tunnelID string, err error) {
	tok = strings.TrimSpace(tok)
	if tok == "" {
		return "", "", fmt.Errorf("尚未配置 Tunnel Token")
	}
	raw, err := base64.StdEncoding.DecodeString(tok)
	if err != nil {
		raw, err = base64.RawStdEncoding.DecodeString(tok)
		if err != nil {
			return "", "", fmt.Errorf("无法解码 Tunnel Token: %w", err)
		}
	}
	var payload struct {
		A string `json:"a"`
		T string `json:"t"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return "", "", fmt.Errorf("解析 Tunnel Token JSON 失败: %w", err)
	}
	if strings.TrimSpace(payload.A) == "" || strings.TrimSpace(payload.T) == "" {
		return "", "", fmt.Errorf("Tunnel Token 缺少 account_id 或 tunnel_id")
	}
	return strings.TrimSpace(payload.A), strings.TrimSpace(payload.T), nil
}

func validateCFTunnelRouteInput(hostname, service string) (string, string, error) {
	h := strings.ToLower(strings.TrimSpace(hostname))
	h = strings.TrimPrefix(h, "https://")
	h = strings.TrimPrefix(h, "http://")
	h = strings.TrimSuffix(h, "/")
	if h == "" || !strings.Contains(h, ".") || strings.ContainsAny(h, " \t\r\n/\\:@") {
		return "", "", fmt.Errorf("公网域名格式无效（例如 app.example.com）")
	}
	svc := strings.TrimSpace(service)
	if svc == "" {
		return "", "", fmt.Errorf("请填写内网目标服务地址（例如 http://192.168.1.10:80）")
	}
	if !strings.Contains(svc, "://") {
		svc = "http://" + svc
	}
	u, err := url.Parse(svc)
	if err != nil || u.Host == "" {
		return "", "", fmt.Errorf("内网目标服务格式无效: %s", svc)
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "tcp", "ssh", "rdp", "smb", "unix":
	default:
		return "", "", fmt.Errorf("不支持的服务协议 %q（支持 http/https/tcp/ssh/rdp）", u.Scheme)
	}
	return h, svc, nil
}

func cfTunnelAPIRequest(apiToken, method, apiPath string, body any) ([]byte, error) {
	apiToken = strings.TrimSpace(apiToken)
	if apiToken == "" {
		return nil, fmt.Errorf("尚未配置 Cloudflare API Token")
	}
	var bodyReader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		bodyReader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, "https://api.cloudflare.com/client/v4"+apiPath, bodyReader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+apiToken)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "mam-gateway/1.5")

	cli := &http.Client{Timeout: 12 * time.Second}
	if proxyURL, perr := url.Parse("http://127.0.0.1:7890"); perr == nil {
		if c, derr := net.DialTimeout("tcp", "127.0.0.1:7890", 300*time.Millisecond); derr == nil {
			_ = c.Close()
			cli.Transport = &http.Transport{Proxy: http.ProxyURL(proxyURL)}
		}
	}
	resp, err := cli.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	var env struct {
		Success bool `json:"success"`
		Errors  []struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"errors"`
	}
	_ = json.Unmarshal(raw, &env)
	if resp.StatusCode >= 400 || !env.Success {
		msg := fmt.Sprintf("HTTP %d", resp.StatusCode)
		if len(env.Errors) > 0 {
			msg = fmt.Sprintf("[%d] %s", env.Errors[0].Code, env.Errors[0].Message)
		}
		return raw, fmt.Errorf("Cloudflare API 错误: %s", msg)
	}
	return raw, nil
}

func cfFetchTunnelRoutesViaAPI(apiToken, accountID, tunnelID string) ([]CFTunnelRoute, map[string]any, error) {
	raw, err := cfTunnelAPIRequest(apiToken, http.MethodGet, fmt.Sprintf("/accounts/%s/cfd_tunnel/%s/configurations", accountID, tunnelID), nil)
	if err != nil {
		return nil, nil, err
	}
	var resp struct {
		Result struct {
			Config map[string]any `json:"config"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, nil, err
	}
	cfgMap := resp.Result.Config
	if cfgMap == nil {
		cfgMap = map[string]any{}
	}
	var routes []CFTunnelRoute
	if ingRaw, ok := cfgMap["ingress"].([]any); ok {
		for _, item := range ingRaw {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			h, _ := m["hostname"].(string)
			h = strings.TrimSpace(h)
			if h == "" {
				continue
			}
			svc, _ := m["service"].(string)
			noTLS := false
			if or, ok := m["originRequest"].(map[string]any); ok {
				noTLS, _ = or["noTLSVerify"].(bool)
			}
			routes = append(routes, CFTunnelRoute{
				Hostname:    h,
				Service:     strings.TrimSpace(svc),
				NoTLSVerify: noTLS,
			})
		}
	}
	return routes, cfgMap, nil
}

func cfFindZoneForHostname(apiToken, hostname string) (string, error) {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(hostname)), ".")
	for i := 0; i <= len(parts)-2; i++ {
		cand := strings.Join(parts[i:], ".")
		raw, err := cfTunnelAPIRequest(apiToken, http.MethodGet, "/zones?name="+url.QueryEscape(cand), nil)
		if err != nil {
			return "", err
		}
		var zr struct {
			Result []struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"result"`
		}
		if json.Unmarshal(raw, &zr) == nil && len(zr.Result) > 0 {
			return zr.Result[0].ID, nil
		}
	}
	return "", fmt.Errorf("未在 Cloudflare 账号中找到 %s 所属的根域名 Zone", hostname)
}

func cfUpsertTunnelCNAME(apiToken, hostname, tunnelID string) error {
	zoneID, err := cfFindZoneForHostname(apiToken, hostname)
	if err != nil {
		return err
	}
	target := tunnelID + ".cfargotunnel.com"
	raw, err := cfTunnelAPIRequest(apiToken, http.MethodGet, fmt.Sprintf("/zones/%s/dns_records?name=%s", zoneID, url.QueryEscape(hostname)), nil)
	if err != nil {
		return err
	}
	var lr struct {
		Result []struct {
			ID      string `json:"id"`
			Type    string `json:"type"`
			Content string `json:"content"`
		} `json:"result"`
	}
	_ = json.Unmarshal(raw, &lr)
	recBody := map[string]any{
		"type":    "CNAME",
		"name":    hostname,
		"content": target,
		"proxied": true,
		"ttl":     1,
	}
	if len(lr.Result) > 0 {
		for _, rec := range lr.Result {
			if strings.EqualFold(rec.Type, "CNAME") {
				_, err = cfTunnelAPIRequest(apiToken, http.MethodPut, fmt.Sprintf("/zones/%s/dns_records/%s", zoneID, rec.ID), recBody)
				return err
			}
		}
		return fmt.Errorf("域名 %s 已存在非 CNAME 记录（%s），请先在 Cloudflare DNS 清理后再添加", hostname, lr.Result[0].Type)
	}
	_, err = cfTunnelAPIRequest(apiToken, http.MethodPost, fmt.Sprintf("/zones/%s/dns_records", zoneID), recBody)
	return err
}

func cfDeleteTunnelCNAME(apiToken, hostname, tunnelID string) {
	zoneID, err := cfFindZoneForHostname(apiToken, hostname)
	if err != nil {
		return
	}
	target := strings.ToLower(tunnelID + ".cfargotunnel.com")
	raw, err := cfTunnelAPIRequest(apiToken, http.MethodGet, fmt.Sprintf("/zones/%s/dns_records?type=CNAME&name=%s", zoneID, url.QueryEscape(hostname)), nil)
	if err != nil {
		return
	}
	var lr struct {
		Result []struct {
			ID      string `json:"id"`
			Content string `json:"content"`
		} `json:"result"`
	}
	_ = json.Unmarshal(raw, &lr)
	for _, rec := range lr.Result {
		if strings.ToLower(strings.TrimSuffix(rec.Content, ".")) == target {
			_, _ = cfTunnelAPIRequest(apiToken, http.MethodDelete, fmt.Sprintf("/zones/%s/dns_records/%s", zoneID, rec.ID), nil)
		}
	}
}

func parseCFTunnelRoutesFromLogs(raw string) []CFTunnelRoute {
	var routes []CFTunnelRoute
	lines := strings.Split(raw, "\n")
	// Scan from newest to oldest for the latest "Updated to new configuration"
	for i := len(lines) - 1; i >= 0; i-- {
		line := lines[i]
		idx := strings.Index(line, "config=\"")
		if idx < 0 {
			continue
		}
		rest := line[idx+len("config=\""):]
		// Find closing quote before " version=" or end of line
		endIdx := strings.LastIndex(rest, "\"")
		if endIdx <= 0 {
			continue
		}
		cfgStr := strings.ReplaceAll(rest[:endIdx], `\"`, `"`)
		cfgStr = strings.ReplaceAll(cfgStr, `\\`, `\`)
		var parsed struct {
			Ingress []struct {
				Hostname string `json:"hostname"`
				Service  string `json:"service"`
			} `json:"ingress"`
		}
		if err := json.Unmarshal([]byte(cfgStr), &parsed); err != nil {
			continue
		}
		for _, ing := range parsed.Ingress {
			h := strings.TrimSpace(ing.Hostname)
			if h == "" {
				continue
			}
			routes = append(routes, CFTunnelRoute{
				Hostname: h,
				Service:  strings.TrimSpace(ing.Service),
			})
		}
		return routes
	}
	return routes
}

type cfTunnelLogSummary struct {
	Logs      string
	Routes    []CFTunnelRoute
	Connected bool
	EdgeCount int
	LastError string
}

func readCFTunnelRecentLogs(tok, apiTok string) cfTunnelLogSummary {
	var sum cfTunnelLogSummary
	out, err := exec.Command("journalctl", "-u", cfTunnelServiceName, "-n", "120", "--no-pager", "-o", "short-iso").CombinedOutput()
	if err != nil {
		return sum
	}
	full := strings.TrimSpace(string(out))
	if tok != "" && len(tok) > 12 {
		full = strings.ReplaceAll(full, tok, "********")
	}
	if apiTok != "" && len(apiTok) > 12 {
		full = strings.ReplaceAll(full, apiTok, "********")
	}
	// Only inspect lines after the most recent "Starting tunnel" so old restarts don't pollute live status
	lines := strings.Split(full, "\n")
	startIdx := 0
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.Contains(lines[i], "Starting tunnel") {
			startIdx = i
			break
		}
	}
	curLines := lines[startIdx:]
	curBlock := strings.Join(curLines, "\n")
	sum.Routes = parseCFTunnelRoutesFromLogs(curBlock)

	connIdxSet := map[string]bool{}
	for _, ln := range curLines {
		if strings.Contains(ln, "Registered tunnel connection") {
			sum.Connected = true
			if p := strings.Index(ln, "connIndex="); p >= 0 {
				rest := ln[p+len("connIndex="):]
				if sp := strings.IndexByte(rest, ' '); sp > 0 {
					connIdxSet[rest[:sp]] = true
				}
			}
			sum.LastError = ""
		} else if strings.Contains(ln, " ERR ") {
			if p := strings.Index(ln, "error=\""); p >= 0 {
				rest := ln[p+len("error=\""):]
				if q := strings.IndexByte(rest, '"'); q > 0 {
					sum.LastError = rest[:q]
				}
			} else if p := strings.Index(ln, " ERR "); p >= 0 {
				sum.LastError = strings.TrimSpace(ln[p+5:])
			}
		}
	}
	if len(connIdxSet) > 0 {
		sum.EdgeCount = len(connIdxSet)
	} else if sum.Connected {
		sum.EdgeCount = 1
	}
	if len(lines) > 25 {
		lines = lines[len(lines)-25:]
	}
	sum.Logs = strings.Join(lines, "\n")
	return sum
}

func handleCFTunnelSubAPI(w http.ResponseWriter, r *http.Request, action string) {
	switch {
	case action == "status" && r.Method == http.MethodGet:
		cfTunnelMu.Lock()
		cfg := loadCFTunnelConfig()
		cfTunnelMu.Unlock()
		installed, ver := detectCloudflaredVersion()
		actOut, _ := exec.Command("systemctl", "is-active", cfTunnelServiceName).Output()
		active := strings.TrimSpace(string(actOut)) == "active"
		hasTok := strings.TrimSpace(cfg.Token) != ""
		hasAPITok := strings.TrimSpace(cfg.APIToken) != ""
		var sum cfTunnelLogSummary
		if installed {
			sum = readCFTunnelRecentLogs(cfg.Token, cfg.APIToken)
		}
		routes := sum.Routes
		if hasAPITok && hasTok {
			if accID, tunID, perr := parseCFTunnelTokenMeta(cfg.Token); perr == nil {
				if apiRoutes, _, aerr := cfFetchTunnelRoutesViaAPI(cfg.APIToken, accID, tunID); aerr == nil {
					routes = apiRoutes
				}
			}
		}
		if routes == nil {
			routes = []CFTunnelRoute{}
		}
		if len(cfg.DisabledRoutes) > 0 {
			liveSet := map[string]bool{}
			for _, r0 := range routes {
				liveSet[strings.ToLower(strings.TrimSpace(r0.Hostname))] = true
			}
			for _, dr := range cfg.DisabledRoutes {
				hk := strings.ToLower(strings.TrimSpace(dr.Hostname))
				if hk == "" || liveSet[hk] {
					continue
				}
				dr.Disabled = true
				routes = append(routes, dr)
			}
		}
		connected := active && sum.Connected
		cfg.Token = ""
		if hasTok {
			cfg.Token = "********"
		}
		cfg.APIToken = ""
		if hasAPITok {
			cfg.APIToken = "********"
		}
		writeJSON(w, 200, map[string]any{
			"ok":            true,
			"installed":     installed,
			"version":       ver,
			"active":        active,
			"connected":     connected,
			"edge_count":    sum.EdgeCount,
			"last_error":    sum.LastError,
			"has_token":     hasTok,
			"has_api_token": hasAPITok,
			"config":        cfg,
			"routes":        routes,
			"logs":          sum.Logs,
		})

	case action == "config" && (r.Method == http.MethodPut || r.Method == http.MethodPost):
		var req CFTunnelConfig
		if err := json.NewDecoder(io.LimitReader(r.Body, 32*1024)).Decode(&req); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "JSON 格式错误"})
			return
		}
		if req.Protocol != "auto" && req.Protocol != "http2" && req.Protocol != "quic" {
			req.Protocol = "http2"
		}
		if req.EdgeIP != "auto" && req.EdgeIP != "4" && req.EdgeIP != "6" {
			req.EdgeIP = "auto"
		}
		cfTunnelMu.Lock()
		defer cfTunnelMu.Unlock()
		prev := loadCFTunnelConfig()
		tok := strings.TrimSpace(req.Token)
		if tok == "" || tok == "********" {
			req.Token = prev.Token
		} else {
			if err := validateCFTunnelToken(tok); err != nil {
				writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			req.Token = tok
		}
		apiTok := strings.TrimSpace(req.APIToken)
		if apiTok == "" || apiTok == "********" {
			req.APIToken = prev.APIToken
		} else if apiTok == "__CLEAR__" {
			req.APIToken = ""
		} else {
			if strings.ContainsAny(apiTok, "\r\n \t") || len(apiTok) < 16 {
				writeJSON(w, 400, map[string]any{"ok": false, "error": "Cloudflare API Token 格式无效"})
				return
			}
			req.APIToken = apiTok
		}
		if req.Enabled && strings.TrimSpace(req.Token) == "" {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "启用 Cloudflare Tunnel 必须填写 Tunnel Token"})
			return
		}
		req.DisabledRoutes = prev.DisabledRoutes
		if err := saveCFTunnelConfig(req); err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		if err := applyCFTunnelService(req); err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})

	case action == "install" && r.Method == http.MethodPost:
		cfTunnelMu.Lock()
		defer cfTunnelMu.Unlock()
		ver, err := installCloudflaredBinary()
		if err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "version": ver})

	case action == "restart" && r.Method == http.MethodPost:
		cfTunnelMu.Lock()
		cfg := loadCFTunnelConfig()
		err := applyCFTunnelService(cfg)
		cfTunnelMu.Unlock()
		if err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})

	case action == "routes" && r.Method == http.MethodPost:
		var req CFTunnelRoute
		if err := json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "JSON 格式错误"})
			return
		}
		h, svc, verr := validateCFTunnelRouteInput(req.Hostname, req.Service)
		if verr != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": verr.Error()})
			return
		}
		cfTunnelRouteMu.Lock()
		defer cfTunnelRouteMu.Unlock()
		cfTunnelMu.Lock()
		cfg := loadCFTunnelConfig()
		cfTunnelMu.Unlock()
		if req.Disabled {
			cfTunnelMu.Lock()
			cfg = loadCFTunnelConfig()
			updated := false
			for i := range cfg.DisabledRoutes {
				if strings.EqualFold(strings.TrimSpace(cfg.DisabledRoutes[i].Hostname), h) {
					cfg.DisabledRoutes[i].Service = svc
					cfg.DisabledRoutes[i].NoTLSVerify = req.NoTLSVerify
					cfg.DisabledRoutes[i].Disabled = true
					updated = true
					break
				}
			}
			if !updated {
				cfg.DisabledRoutes = append(cfg.DisabledRoutes, CFTunnelRoute{
					Hostname: h, Service: svc, NoTLSVerify: req.NoTLSVerify, Disabled: true,
				})
			}
			serr := saveCFTunnelConfig(cfg)
			cfTunnelMu.Unlock()
			if serr != nil {
				writeJSON(w, 500, map[string]any{"ok": false, "error": serr.Error()})
				return
			}
			writeJSON(w, 200, map[string]any{"ok": true, "hostname": h, "service": svc, "message": "已保存（当前路由处于停用状态）"})
			return
		}
		if strings.TrimSpace(cfg.APIToken) == "" {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "请先填写并保存 Cloudflare API Token（需 Tunnel:Edit + DNS:Edit 权限）"})
			return
		}
		accID, tunID, perr := parseCFTunnelTokenMeta(cfg.Token)
		if perr != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": perr.Error()})
			return
		}
		_, cfgMap, ferr := cfFetchTunnelRoutesViaAPI(cfg.APIToken, accID, tunID)
		if ferr != nil {
			writeJSON(w, 502, map[string]any{"ok": false, "error": ferr.Error()})
			return
		}
		newEntry := map[string]any{
			"hostname": h,
			"service":  svc,
		}
		if req.NoTLSVerify {
			newEntry["originRequest"] = map[string]any{"noTLSVerify": true}
		}
		var newIngress []any
		var catchAll any
		replaced := false
		if ingRaw, ok := cfgMap["ingress"].([]any); ok {
			for _, item := range ingRaw {
				m, ok := item.(map[string]any)
				if !ok {
					continue
				}
				ih, _ := m["hostname"].(string)
				if strings.TrimSpace(ih) == "" {
					catchAll = item
					continue
				}
				if strings.EqualFold(strings.TrimSpace(ih), h) {
					newIngress = append(newIngress, newEntry)
					replaced = true
				} else {
					newIngress = append(newIngress, item)
				}
			}
		}
		if !replaced {
			newIngress = append(newIngress, newEntry)
		}
		if catchAll == nil {
			catchAll = map[string]any{"service": "http_status:404"}
		}
		newIngress = append(newIngress, catchAll)
		cfgMap["ingress"] = newIngress
		if _, uerr := cfTunnelAPIRequest(cfg.APIToken, http.MethodPut, fmt.Sprintf("/accounts/%s/cfd_tunnel/%s/configurations", accID, tunID), map[string]any{"config": cfgMap}); uerr != nil {
			writeJSON(w, 502, map[string]any{"ok": false, "error": uerr.Error()})
			return
		}
		dnsMsg := "已同步 Cloudflare DNS CNAME"
		if derr := cfUpsertTunnelCNAME(cfg.APIToken, h, tunID); derr != nil {
			dnsMsg = "Tunnel 路由已更新，但 DNS CNAME 同步提示: " + derr.Error()
		}
		cfTunnelMu.Lock()
		curCfg := loadCFTunnelConfig()
		var keptDisabled []CFTunnelRoute
		for _, dr := range curCfg.DisabledRoutes {
			if !strings.EqualFold(strings.TrimSpace(dr.Hostname), h) {
				keptDisabled = append(keptDisabled, dr)
			}
		}
		if len(keptDisabled) != len(curCfg.DisabledRoutes) {
			curCfg.DisabledRoutes = keptDisabled
			_ = saveCFTunnelConfig(curCfg)
		}
		cfTunnelMu.Unlock()
		writeJSON(w, 200, map[string]any{"ok": true, "hostname": h, "service": svc, "message": dnsMsg})

	case action == "routes/toggle" && r.Method == http.MethodPost:
		var req struct {
			Hostname string `json:"hostname"`
			Enabled  bool   `json:"enabled"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 8*1024)).Decode(&req); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "JSON 格式错误"})
			return
		}
		h := strings.ToLower(strings.TrimSpace(req.Hostname))
		if h == "" {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "缺少目标域名"})
			return
		}
		cfTunnelRouteMu.Lock()
		defer cfTunnelRouteMu.Unlock()
		cfTunnelMu.Lock()
		cfg := loadCFTunnelConfig()
		cfTunnelMu.Unlock()
		if strings.TrimSpace(cfg.APIToken) == "" {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "请先配置 Cloudflare API Token"})
			return
		}
		accID, tunID, perr := parseCFTunnelTokenMeta(cfg.Token)
		if perr != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": perr.Error()})
			return
		}
		liveRoutes, cfgMap, ferr := cfFetchTunnelRoutesViaAPI(cfg.APIToken, accID, tunID)
		if ferr != nil {
			writeJSON(w, 502, map[string]any{"ok": false, "error": ferr.Error()})
			return
		}
		if !req.Enabled {
			// Pause route: remove from Cloudflare ingress (keep CNAME) and stash locally
			var stashed *CFTunnelRoute
			for _, lr := range liveRoutes {
				if strings.EqualFold(strings.TrimSpace(lr.Hostname), h) {
					cp := lr
					cp.Disabled = true
					stashed = &cp
					break
				}
			}
			var newIngress []any
			var catchAll any
			if ingRaw, ok := cfgMap["ingress"].([]any); ok {
				for _, item := range ingRaw {
					m, ok := item.(map[string]any)
					if !ok {
						continue
					}
					ih, _ := m["hostname"].(string)
					if strings.TrimSpace(ih) == "" {
						catchAll = item
						continue
					}
					if strings.EqualFold(strings.TrimSpace(ih), h) {
						continue
					}
					newIngress = append(newIngress, item)
				}
			}
			if catchAll == nil {
				catchAll = map[string]any{"service": "http_status:404"}
			}
			newIngress = append(newIngress, catchAll)
			cfgMap["ingress"] = newIngress
			if _, uerr := cfTunnelAPIRequest(cfg.APIToken, http.MethodPut, fmt.Sprintf("/accounts/%s/cfd_tunnel/%s/configurations", accID, tunID), map[string]any{"config": cfgMap}); uerr != nil {
				writeJSON(w, 502, map[string]any{"ok": false, "error": uerr.Error()})
				return
			}
			if stashed != nil {
				cfTunnelMu.Lock()
				curCfg := loadCFTunnelConfig()
				found := false
				for i := range curCfg.DisabledRoutes {
					if strings.EqualFold(strings.TrimSpace(curCfg.DisabledRoutes[i].Hostname), h) {
						curCfg.DisabledRoutes[i] = *stashed
						found = true
						break
					}
				}
				if !found {
					curCfg.DisabledRoutes = append(curCfg.DisabledRoutes, *stashed)
				}
				_ = saveCFTunnelConfig(curCfg)
				cfTunnelMu.Unlock()
			}
			writeJSON(w, 200, map[string]any{"ok": true, "hostname": h, "enabled": false, "message": "已停用该域名转发（配置已保留，可随时一键恢复）"})
			return
		}
		// Resume route: restore from local DisabledRoutes back into Cloudflare ingress
		var target *CFTunnelRoute
		for _, dr := range cfg.DisabledRoutes {
			if strings.EqualFold(strings.TrimSpace(dr.Hostname), h) {
				cp := dr
				target = &cp
				break
			}
		}
		if target == nil {
			writeJSON(w, 404, map[string]any{"ok": false, "error": "未找到已停用的路由配置: " + h})
			return
		}
		newEntry := map[string]any{
			"hostname": target.Hostname,
			"service":  target.Service,
		}
		if target.NoTLSVerify {
			newEntry["originRequest"] = map[string]any{"noTLSVerify": true}
		}
		var newIngress []any
		var catchAll any
		replaced := false
		if ingRaw, ok := cfgMap["ingress"].([]any); ok {
			for _, item := range ingRaw {
				m, ok := item.(map[string]any)
				if !ok {
					continue
				}
				ih, _ := m["hostname"].(string)
				if strings.TrimSpace(ih) == "" {
					catchAll = item
					continue
				}
				if strings.EqualFold(strings.TrimSpace(ih), h) {
					newIngress = append(newIngress, newEntry)
					replaced = true
				} else {
					newIngress = append(newIngress, item)
				}
			}
		}
		if !replaced {
			newIngress = append(newIngress, newEntry)
		}
		if catchAll == nil {
			catchAll = map[string]any{"service": "http_status:404"}
		}
		newIngress = append(newIngress, catchAll)
		cfgMap["ingress"] = newIngress
		if _, uerr := cfTunnelAPIRequest(cfg.APIToken, http.MethodPut, fmt.Sprintf("/accounts/%s/cfd_tunnel/%s/configurations", accID, tunID), map[string]any{"config": cfgMap}); uerr != nil {
			writeJSON(w, 502, map[string]any{"ok": false, "error": uerr.Error()})
			return
		}
		_ = cfUpsertTunnelCNAME(cfg.APIToken, target.Hostname, tunID)
		cfTunnelMu.Lock()
		curCfg := loadCFTunnelConfig()
		var kept []CFTunnelRoute
		for _, dr := range curCfg.DisabledRoutes {
			if !strings.EqualFold(strings.TrimSpace(dr.Hostname), h) {
				kept = append(kept, dr)
			}
		}
		curCfg.DisabledRoutes = kept
		_ = saveCFTunnelConfig(curCfg)
		cfTunnelMu.Unlock()
		writeJSON(w, 200, map[string]any{"ok": true, "hostname": h, "enabled": true, "message": "已恢复该域名在线转发"})

	case action == "routes" && r.Method == http.MethodDelete:
		var req struct {
			Hostname string `json:"hostname"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 8*1024)).Decode(&req); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "JSON 格式错误"})
			return
		}
		h := strings.ToLower(strings.TrimSpace(req.Hostname))
		if h == "" {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "缺少待删除的域名"})
			return
		}
		cfTunnelRouteMu.Lock()
		defer cfTunnelRouteMu.Unlock()
		cfTunnelMu.Lock()
		cfg := loadCFTunnelConfig()
		cfTunnelMu.Unlock()
		if strings.TrimSpace(cfg.APIToken) == "" {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "请先配置 Cloudflare API Token"})
			return
		}
		accID, tunID, perr := parseCFTunnelTokenMeta(cfg.Token)
		if perr != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": perr.Error()})
			return
		}
		_, cfgMap, ferr := cfFetchTunnelRoutesViaAPI(cfg.APIToken, accID, tunID)
		if ferr != nil {
			writeJSON(w, 502, map[string]any{"ok": false, "error": ferr.Error()})
			return
		}
		var newIngress []any
		var catchAll any
		if ingRaw, ok := cfgMap["ingress"].([]any); ok {
			for _, item := range ingRaw {
				m, ok := item.(map[string]any)
				if !ok {
					continue
				}
				ih, _ := m["hostname"].(string)
				if strings.TrimSpace(ih) == "" {
					catchAll = item
					continue
				}
				if strings.EqualFold(strings.TrimSpace(ih), h) {
					continue
				}
				newIngress = append(newIngress, item)
			}
		}
		if catchAll == nil {
			catchAll = map[string]any{"service": "http_status:404"}
		}
		newIngress = append(newIngress, catchAll)
		cfgMap["ingress"] = newIngress
		if _, uerr := cfTunnelAPIRequest(cfg.APIToken, http.MethodPut, fmt.Sprintf("/accounts/%s/cfd_tunnel/%s/configurations", accID, tunID), map[string]any{"config": cfgMap}); uerr != nil {
			writeJSON(w, 502, map[string]any{"ok": false, "error": uerr.Error()})
			return
		}
		cfDeleteTunnelCNAME(cfg.APIToken, h, tunID)
		cfTunnelMu.Lock()
		curCfg := loadCFTunnelConfig()
		var kept []CFTunnelRoute
		for _, dr := range curCfg.DisabledRoutes {
			if !strings.EqualFold(strings.TrimSpace(dr.Hostname), h) {
				kept = append(kept, dr)
			}
		}
		if len(kept) != len(curCfg.DisabledRoutes) {
			curCfg.DisabledRoutes = kept
			_ = saveCFTunnelConfig(curCfg)
		}
		cfTunnelMu.Unlock()
		writeJSON(w, 200, map[string]any{"ok": true, "hostname": h})

	default:
		writeJSON(w, 404, map[string]any{"ok": false, "error": "unknown cftunnel endpoint"})
	}
}
