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

func buildCFTunnelUnit(cfg CFTunnelConfig) string {
	args := []string{cfTunnelBinPath, "tunnel", "--no-autoupdate"}
	if cfg.Protocol == "http2" || cfg.Protocol == "quic" {
		args = append(args, "--protocol", cfg.Protocol)
	}
	if cfg.EdgeIP == "4" || cfg.EdgeIP == "6" {
		args = append(args, "--edge-ip-version", cfg.EdgeIP)
	}
	// If local DNS returns Fake-IP (198.18.0.0/15) for argotunnel.com, pin official Cloudflare Tunnel Anycast edges
	// so cloudflared connects directly without hitting proxy TUN TLS EOF.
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

func readCFTunnelRecentLogs(tok string) (string, []CFTunnelRoute) {
	out, err := exec.Command("journalctl", "-u", cfTunnelServiceName, "-n", "120", "--no-pager", "-o", "short-iso").CombinedOutput()
	if err != nil {
		return "", nil
	}
	full := strings.TrimSpace(string(out))
	if tok != "" && len(tok) > 12 {
		full = strings.ReplaceAll(full, tok, "********")
	}
	routes := parseCFTunnelRoutesFromLogs(full)
	// Return last 25 lines for UI log viewer
	lines := strings.Split(full, "\n")
	if len(lines) > 25 {
		lines = lines[len(lines)-25:]
	}
	return strings.Join(lines, "\n"), routes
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
		logs := ""
		var routes []CFTunnelRoute
		if installed {
			logs, routes = readCFTunnelRecentLogs(cfg.Token)
		}
		if routes == nil {
			routes = []CFTunnelRoute{}
		}
		cfg.Token = ""
		if hasTok {
			cfg.Token = "********"
		}
		writeJSON(w, 200, map[string]any{
			"ok":        true,
			"installed": installed,
			"version":   ver,
			"active":    active,
			"has_token": hasTok,
			"config":    cfg,
			"routes":    routes,
			"logs":      logs,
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
