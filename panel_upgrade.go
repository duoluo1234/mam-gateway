package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

var panelVersion = "dev"
var panelListenAddr = ":80"

func panelProbePort() string {
	addr := strings.TrimSpace(panelListenAddr)
	if idx := strings.LastIndex(addr, ":"); idx >= 0 && idx+1 < len(addr) {
		p := strings.TrimSpace(addr[idx+1:])
		if p != "" {
			return p
		}
	}
	return "80"
}

const (
	panelBinPath     = "/usr/local/bin/mam-panel"
	panelBakPath     = "/usr/local/bin/mam-panel.bak"
	panelUpgradeLog  = "/var/log/mam-panel-upgrade.log"
	panelServiceName = "mam-panel.service"
)

var panelUpgradeMu sync.Mutex

func detectPanelBinaryVersion(binPath string) string {
	if _, err := os.Stat(binPath); err != nil {
		return ""
	}
	out, err := exec.Command(binPath, "-version").CombinedOutput()
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(strings.Split(string(out), "\n")[0])
}

// unpackPanelBinary supports raw ELF binaries, .gz binaries, and .tar.gz release bundles containing bin/mam-panel.
func unpackPanelBinary(src io.Reader, dstPath string) error {
	raw, err := io.ReadAll(io.LimitReader(src, 180*1024*1024))
	if err != nil || len(raw) < 1024 {
		return fmt.Errorf("文件过小或读取失败")
	}
	var binBytes []byte
	if isGzipMagic(raw) {
		gz, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return fmt.Errorf("gzip 解压失败: %w", err)
		}
		defer gz.Close()
		unpacked, err := io.ReadAll(io.LimitReader(gz, 220*1024*1024))
		if err != nil {
			return fmt.Errorf("解压内容读取失败: %w", err)
		}
		// Try tar archive first (supports ldm-gateway-allinone-*.tar.gz)
		tr := tar.NewReader(bytes.NewReader(unpacked))
		foundTar := false
		for {
			hdr, terr := tr.Next()
			if terr == io.EOF || terr != nil {
				break
			}
			if hdr.Typeflag == tar.TypeReg && filepath.Base(hdr.Name) == "mam-panel" {
				binBytes, err = io.ReadAll(io.LimitReader(tr, 80*1024*1024))
				if err != nil {
					return err
				}
				foundTar = true
				break
			}
		}
		if !foundTar {
			binBytes = unpacked
		}
	} else {
		binBytes = raw
	}
	// Verify ELF magic header and minimum size
	if len(binBytes) < 2*1024*1024 || !bytes.HasPrefix(binBytes, []byte{0x7f, 'E', 'L', 'F'}) {
		return fmt.Errorf("无效的 Linux ELF 面板二进制（大小 %d 字节）", len(binBytes))
	}
	if err := os.WriteFile(dstPath, binBytes, 0o755); err != nil {
		return err
	}
	return os.Chmod(dstPath, 0o755)
}

func launchPanelSwapWatchdog(newBinPath, actionLabel string) error {
	probePort := panelProbePort()
	script := fmt.Sprintf(`#!/usr/bin/env bash
set -u
LOG=%q
NEW=%q
BIN=%q
BAK=%q
SVC=%q
PORT=%q
SELF="$0"
trap 'rm -f "$SELF"' EXIT
echo "[$(date +%%F_%%T)] 开始 %s ..." > "$LOG"

if [[ -f "$BIN" && "$NEW" != "$BAK" ]]; then
  cp -f "$BIN" "$BAK" && chmod 0755 "$BAK"
fi

if ! cp -f "$NEW" "${BIN}.swap"; then
  echo "[$(date +%%F_%%T)] 复制新二进制失败，中止更新" >> "$LOG"
  exit 1
fi
chmod 0755 "${BIN}.swap"
mv -f "${BIN}.swap" "$BIN"
[[ "$NEW" != "$BAK" ]] && rm -f "$NEW"

systemctl restart "$SVC" >> "$LOG" 2>&1 || true

OK=0
for i in $(seq 1 24); do
  sleep 0.5
  if curl -sf --max-time 2 "http://127.0.0.1:${PORT}/api/mam/healthz" | grep -q '"ok":true'; then
    OK=1
    break
  fi
done

if [[ "$OK" -eq 1 ]]; then
  if systemctl is-active --quiet mam-ecmp.service 2>/dev/null || systemctl is-enabled --quiet mam-ecmp.service 2>/dev/null; then
    systemctl restart mam-ecmp.service >> "$LOG" 2>&1 || true
  fi
  VER=$("$BIN" -version 2>/dev/null | head -n 1 || echo "ok")
  echo "[$(date +%%F_%%T)] SUCCESS: %s 完成，新版本探活通过 ($VER)" >> "$LOG"
  exit 0
fi

echo "[$(date +%%F_%%T)] FAILED: 新版本 12s 内探活失败，触发自动回退！" >> "$LOG"
if [[ -f "$BAK" ]]; then
  cp -f "$BAK" "${BIN}.rollback" && chmod 0755 "${BIN}.rollback" && mv -f "${BIN}.rollback" "$BIN"
  systemctl restart "$SVC" >> "$LOG" 2>&1 || true
  if systemctl is-active --quiet mam-ecmp.service 2>/dev/null || systemctl is-enabled --quiet mam-ecmp.service 2>/dev/null; then
    systemctl restart mam-ecmp.service >> "$LOG" 2>&1 || true
  fi
  sleep 1
  echo "[$(date +%%F_%%T)] ROLLBACK_DONE: 已自动回退至旧版并重启面板" >> "$LOG"
else
  echo "[$(date +%%F_%%T)] ROLLBACK_ERR: 未找到备份文件 $BAK" >> "$LOG"
fi
`, panelUpgradeLog, newBinPath, panelBinPath, panelBakPath, panelServiceName, probePort, actionLabel, actionLabel)

	sf, err := os.CreateTemp("", "mam-panel-watchdog-*.sh")
	if err != nil {
		return err
	}
	scriptPath := sf.Name()
	if _, err := sf.WriteString(script); err != nil {
		_ = sf.Close()
		_ = os.Remove(scriptPath)
		return err
	}
	_ = sf.Close()
	if err := os.Chmod(scriptPath, 0o700); err != nil {
		_ = os.Remove(scriptPath)
		return err
	}
	// Run detached via systemd-run if available so restarting mam-panel.service won't kill the watchdog
	if _, err := exec.LookPath("systemd-run"); err == nil {
		_ = exec.Command("systemctl", "reset-failed", "mam-panel-watchdog.service").Run()
		if out, err := exec.Command("systemd-run", "--unit=mam-panel-watchdog", "--collect", "/bin/bash", scriptPath).CombinedOutput(); err == nil {
			return nil
		} else {
			_ = out
		}
	}
	// Fallback: setsid background detached process
	cmd := exec.Command("setsid", "/bin/bash", scriptPath)
	return cmd.Start()
}

func handlePanelStatus(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("refresh") == "1" {
		refreshCoreUpdatesNow()
	}
	hasBak := false
	bakVer := ""
	if _, err := os.Stat(panelBakPath); err == nil {
		hasBak = true
		bakVer = detectPanelBinaryVersion(panelBakPath)
	}
	lastLog := ""
	if b, err := os.ReadFile(panelUpgradeLog); err == nil {
		lastLog = strings.TrimSpace(string(b))
	}
	pUp := buildPanelUpdateItem()
	writeJSON(w, 200, map[string]any{
		"ok":             true,
		"version":        panelVersion,
		"latest":         pUp.Latest,
		"has_update":     pUp.HasUpdate,
		"download_url":   pUp.DownloadURL,
		"release_url":    pUp.ReleaseURL,
		"has_backup":     hasBak,
		"backup_version": bakVer,
		"last_log":       lastLog,
	})
}

func handlePanelUpgrade(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	if !panelUpgradeMu.TryLock() {
		writeJSON(w, 409, map[string]any{"ok": false, "error": "已有面板更新任务正在进行"})
		return
	}
	defer panelUpgradeMu.Unlock()

	tf, err := os.CreateTemp("", "mam-panel-staged-*.bin")
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "创建临时文件失败: " + err.Error()})
		return
	}
	tmpBin := tf.Name()
	_ = tf.Close()
	launched := false
	defer func() {
		if !launched {
			_ = os.Remove(tmpBin)
		}
	}()
	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(180 << 20); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "解析上传文件失败: " + err.Error()})
			return
		}
		f, _, err := r.FormFile("file")
		if err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "请选择 mam-panel 二进制或发布包 (.tar.gz)"})
			return
		}
		defer f.Close()
		if err := unpackPanelBinary(f, tmpBin); err != nil {
			_ = os.Remove(tmpBin)
			writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
			return
		}
	} else {
		var body struct {
			URL string `json:"url"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.URL) == "" {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "请提供有效的下载直链 URL"})
			return
		}
		dlURL := strings.TrimSpace(body.URL)
		if err := validateUpgradeURL(dlURL); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		resp, err := downloadViaProxy(dlURL)
		if err != nil {
			writeJSON(w, 502, map[string]any{"ok": false, "error": "下载失败: " + err.Error()})
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 400 {
			writeJSON(w, 502, map[string]any{"ok": false, "error": fmt.Sprintf("下载返回 HTTP %d", resp.StatusCode)})
			return
		}
		rawPkg, err := io.ReadAll(io.LimitReader(resp.Body, 180*1024*1024))
		if err != nil {
			writeJSON(w, 502, map[string]any{"ok": false, "error": "读取安装包失败: " + err.Error()})
			return
		}
		if err := verifyGitHubReleaseSHA256(dlURL, rawPkg); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		if err := unpackPanelBinary(bytes.NewReader(rawPkg), tmpBin); err != nil {
			_ = os.Remove(tmpBin)
			writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
			return
		}
	}

	// Preflight check: verify the staged binary executes cleanly on this host
	newVer := detectPanelBinaryVersion(tmpBin)
	if newVer == "" || newVer == "unknown" {
		_ = os.Remove(tmpBin)
		writeJSON(w, 400, map[string]any{"ok": false, "error": "预检失败：新二进制无法在当前系统运行（已中止，原面板零影响）"})
		return
	}

	if err := launchPanelSwapWatchdog(tmpBin, "面板更新("+newVer+")"); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "启动更新看门狗失败: " + err.Error()})
		return
	}
	launched = true
	writeJSON(w, 200, map[string]any{
		"ok":          true,
		"new_version": newVer,
		"msg":         "预检通过，正在平滑重启并探活（如失败将自动秒级回退旧版）",
	})
}

func handlePanelRollback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	if _, err := os.Stat(panelBakPath); err != nil {
		writeJSON(w, 404, map[string]any{"ok": false, "error": "未找到旧版备份文件"})
		return
	}
	bakVer := detectPanelBinaryVersion(panelBakPath)
	if err := launchPanelSwapWatchdog(panelBakPath, "手动回滚("+bakVer+")"); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "启动回滚任务失败: " + err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{
		"ok":      true,
		"version": bakVer,
		"msg":     "正在回滚至旧版面板并重启…",
	})
}

func validateUpgradeURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" {
		return fmt.Errorf("升级下载地址必须为有效的 https:// 公网 URL")
	}
	host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(u.Hostname())), ".")
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return fmt.Errorf("禁止从本机回环地址下载升级包")
	}
	if ip := net.ParseIP(host); ip != nil {
		if !isAllowedHostsProbeIP(ip) {
			return fmt.Errorf("禁止从私网、回环或链路本地 IP 下载升级包 (%s)", host)
		}
	}
	return nil
}

// verifyGitHubReleaseSHA256 verifies the downloaded archive against SHA256SUMS.txt
// when upgrading from an official GitHub Release URL.
func verifyGitHubReleaseSHA256(dlURL string, rawPkg []byte) error {
	u, err := url.Parse(dlURL)
	if err != nil || !strings.EqualFold(u.Hostname(), "github.com") {
		return nil
	}
	if !strings.Contains(u.Path, "/releases/download/") {
		return nil
	}
	assetName := filepath.Base(u.Path)
	lastSlash := strings.LastIndex(dlURL, "/")
	if lastSlash <= 0 {
		return nil
	}
	sumsURL := dlURL[:lastSlash+1] + "SHA256SUMS.txt"
	resp, err := downloadViaProxy(sumsURL)
	if err != nil {
		return fmt.Errorf("拉取官方 SHA256SUMS.txt 失败，已中止更新: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == 404 {
		// Older releases before SHA256SUMS.txt was published
		return nil
	}
	if resp.StatusCode >= 400 {
		return fmt.Errorf("拉取 SHA256SUMS.txt 返回 HTTP %d，已中止更新", resp.StatusCode)
	}
	sumsBytes, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if err != nil {
		return fmt.Errorf("读取 SHA256SUMS.txt 失败: %w", err)
	}
	expected := ""
	for _, line := range strings.Split(string(sumsBytes), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && filepath.Base(strings.TrimPrefix(fields[1], "*")) == assetName {
			expected = strings.ToLower(strings.TrimSpace(fields[0]))
			break
		}
	}
	if expected == "" {
		return fmt.Errorf("SHA256SUMS.txt 中未找到 %s 的校验值，已中止更新", assetName)
	}
	sum := sha256.Sum256(rawPkg)
	got := hex.EncodeToString(sum[:])
	if got != expected {
		return fmt.Errorf("安装包 SHA-256 校验不匹配（期望 %s，实际 %s），已中止更新", expected, got)
	}
	return nil
}
