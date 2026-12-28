package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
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
	Enabled  bool   `json:"enabled"`
	Token    string `json:"token"`
	Protocol string `json:"protocol"` // "http2" | "auto" | "quic"
	EdgeIP   string `json:"edge_ip"`  // "auto" | "4" | "6"
}

var cfTunnelMu sync.Mutex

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
	dlURL := fmt.Sprintf("https://github.com/cloudflare/cloudflared/releases/latest/download/cloudflared-linux-%s", arch)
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
	Hostname string `json:"hostname"`
	Service  string `json:"service"`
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

func readCFTunnelRecentLogs(tok string) cfTunnelLogSummary {
	var sum cfTunnelLogSummary
	out, err := exec.Command("journalctl", "-u", cfTunnelServiceName, "-n", "120", "--no-pager", "-o", "short-iso").CombinedOutput()
	if err != nil {
		return sum
	}
	full := strings.TrimSpace(string(out))
	if tok != "" && len(tok) > 12 {
		full = strings.ReplaceAll(full, tok, "********")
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
		var sum cfTunnelLogSummary
		if installed {
			sum = readCFTunnelRecentLogs(cfg.Token)
		}
		if sum.Routes == nil {
			sum.Routes = []CFTunnelRoute{}
		}
		connected := active && sum.Connected
		cfg.Token = ""
		if hasTok {
			cfg.Token = "********"
		}
		writeJSON(w, 200, map[string]any{
			"ok":         true,
			"installed":  installed,
			"version":    ver,
			"active":     active,
			"connected":  connected,
			"edge_count": sum.EdgeCount,
			"last_error": sum.LastError,
			"has_token":  hasTok,
			"config":     cfg,
			"routes":     sum.Routes,
			"logs":       sum.Logs,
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
		if req.Enabled && strings.TrimSpace(req.Token) == "" {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "启用 Cloudflare Tunnel 必须填写 Tunnel Token"})
			return
		}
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

	default:
		writeJSON(w, 404, map[string]any{"ok": false, "error": "unknown cftunnel endpoint"})
	}
}
