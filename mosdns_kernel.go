package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	mosdnsBinPath    = "/usr/local/bin/mosdns"
	mosdnsBackupPath = "/usr/local/bin/mosdns.bak"
)

var (
	mosdnsUpgradeMu sync.Mutex
	mosdnsDebugMu   sync.Mutex
	mosdnsDebugExp  time.Time
	mosdnsDebugStop chan struct{}
)

func getMosDNSVersionOf(bin string) string {
	out, err := exec.Command(bin, "version").CombinedOutput()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(strings.Split(string(out), "\n")[0])
}

func handleMosDNSKernelStatus(w http.ResponseWriter, r *http.Request) {
	curVer := getMosDNSVersionOf(mosdnsBinPath)
	hasBak := false
	bakVer := ""
	if _, err := os.Stat(mosdnsBackupPath); err == nil {
		hasBak = true
		bakVer = getMosDNSVersionOf(mosdnsBackupPath)
	}
	writeJSON(w, 200, map[string]any{
		"ok": true,
		"kernel": map[string]any{
			"current_version": curVer,
			"cpu_isa":         fmt.Sprintf("linux/%s (官方直连 Release)", runtime.GOARCH),
			"has_backup":      hasBak,
			"backup_version":  bakVer,
		},
	})
}

func installMosDNSBinaryBytes(raw []byte) (string, error) {
	return installMosDNSBinaryBytesOpts(raw, true)
}

func installMosDNSBinaryBytesOpts(raw []byte, saveBackup bool) (string, error) {
	// 如果是 zip 归档，自动解压出 mosdns 二进制
	binBytes := raw
	if len(raw) > 4 && raw[0] == 'P' && raw[1] == 'K' {
		zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
		if err != nil {
			return "", fmt.Errorf("解压 mosdns zip 失败: %v", err)
		}
		found := false
		for _, f := range zr.File {
			base := f.Name
			if idx := strings.LastIndex(base, "/"); idx >= 0 {
				base = base[idx+1:]
			}
			if base == "mosdns" && !f.FileInfo().IsDir() {
				rc, err := f.Open()
				if err != nil {
					return "", err
				}
				binBytes, err = io.ReadAll(io.LimitReader(rc, 80<<20))
				_ = rc.Close()
				if err != nil {
					return "", err
				}
				found = true
				break
			}
		}
		if !found {
			return "", fmt.Errorf("压缩包内未找到 mosdns 可执行文件")
		}
	}

	tf, err := os.CreateTemp(filepath.Dir(mosdnsBinPath), ".mosdns-new-*")
	if err != nil {
		return "", fmt.Errorf("创建临时文件失败: %w", err)
	}
	tmpPath := tf.Name()
	_ = tf.Close()
	defer os.Remove(tmpPath)
	if err := os.WriteFile(tmpPath, binBytes, 0o755); err != nil {
		return "", err
	}
	if err := os.Chmod(tmpPath, 0o755); err != nil {
		return "", err
	}
	ver := getMosDNSVersionOf(tmpPath)
	if ver == "" {
		return "", fmt.Errorf("校验新 mosdns 二进制失败（无法执行 version）")
	}

	// 备份旧版（跳过回滚场景，防止损坏版本覆盖唯一好备份）
	oldBytes, oldReadErr := os.ReadFile(mosdnsBinPath)
	if oldReadErr != nil && !os.IsNotExist(oldReadErr) {
		return "", fmt.Errorf("读取当前 mosdns 二进制失败，已中止更新: %w", oldReadErr)
	}
	if saveBackup && len(oldBytes) > 0 {
		if err := os.WriteFile(mosdnsBackupPath, oldBytes, 0o755); err != nil {
			return "", fmt.Errorf("备份旧 mosdns 失败，已中止更新: %w", err)
		}
	}
	if err := os.Rename(tmpPath, mosdnsBinPath); err != nil {
		return "", err
	}
	_ = exec.Command("systemctl", "reset-failed", "mosdns.service").Run()
	out, err := exec.Command("systemctl", "restart", "mosdns.service").CombinedOutput()
	if err != nil || !waitMosDNSActive(4*time.Second) {
		rbOK := false
		if len(oldBytes) > 0 {
			if rtf, rerr := os.CreateTemp(filepath.Dir(mosdnsBinPath), ".mosdns-rb-*"); rerr == nil {
				rbPath := rtf.Name()
				_ = rtf.Close()
				if os.WriteFile(rbPath, oldBytes, 0o755) == nil && os.Chmod(rbPath, 0o755) == nil && os.Rename(rbPath, mosdnsBinPath) == nil {
					_ = exec.Command("systemctl", "reset-failed", "mosdns.service").Run()
					if exec.Command("systemctl", "restart", "mosdns.service").Run() == nil && waitMosDNSActive(4*time.Second) {
						rbOK = true
					}
				} else {
					_ = os.Remove(rbPath)
				}
			}
		}
		rbNote := "已自动回滚并恢复旧版"
		if !rbOK {
			rbNote = "自动回滚失败，请人工检查 /usr/local/bin/mosdns"
		}
		if err != nil {
			return "", fmt.Errorf("重启 mosdns 失败（%s）: %v (%s)", rbNote, err, strings.TrimSpace(string(out)))
		}
		return "", fmt.Errorf("新 mosdns 启动后未保持存活（%s）", rbNote)
	}
	sysCache.mu.Lock()
	sysCache.mosdnsVer = ver
	sysCache.mosdnsVerAt = time.Now()
	sysCache.mu.Unlock()
	return ver, nil
}

func handleMosDNSKernelUpgrade(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	mosdnsUpgradeMu.Lock()
	defer mosdnsUpgradeMu.Unlock()

	client := &http.Client{Timeout: 45 * time.Second}
	req, _ := http.NewRequest(http.MethodGet, "https://api.github.com/repos/IrineSistiana/mosdns/releases/latest", nil)
	req.Header.Set("User-Agent", "mam-gateway")
	if token := githubAPIToken(); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		writeJSON(w, 502, map[string]any{"ok": false, "error": "查询 MosDNS 官方版本失败: " + err.Error()})
		return
	}
	defer resp.Body.Close()
	var rel struct {
		TagName string `json:"tag_name"`
		Assets  []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
			Digest             string `json:"digest"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil || rel.TagName == "" {
		writeJSON(w, 502, map[string]any{"ok": false, "error": "解析 GitHub Release 响应失败"})
		return
	}
	wantName := fmt.Sprintf("mosdns-linux-%s.zip", runtime.GOARCH)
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
		writeJSON(w, 404, map[string]any{"ok": false, "error": "未找到适配本机架构的官方资产: " + wantName})
		return
	}

	dlResp, err := client.Get(dlURL)
	if err != nil || dlResp.StatusCode != 200 {
		writeJSON(w, 502, map[string]any{"ok": false, "error": "下载官方资产失败"})
		return
	}
	defer dlResp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(dlResp.Body, 80<<20))
	if err != nil {
		writeJSON(w, 502, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if err := verifyArtifactSHA256(raw, expectedSHA); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	ver, err := installMosDNSBinaryBytes(raw)
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{
		"ok":      true,
		"version": ver,
		"tag":     rel.TagName,
		"sha256":  expectedSHA,
		"msg":     fmt.Sprintf("MosDNS 已随官方升级至 %s 并重启生效", ver),
	})
}

func handleMosDNSKernelUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	mosdnsUpgradeMu.Lock()
	defer mosdnsUpgradeMu.Unlock()

	if err := r.ParseMultipartForm(80 << 20); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "解析上传表单失败: " + err.Error()})
		return
	}
	f, _, err := r.FormFile("file")
	if err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "请上传 mosdns 二进制或官方 zip 包"})
		return
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, 80<<20))
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	ver, err := installMosDNSBinaryBytes(raw)
	if err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{
		"ok":      true,
		"version": ver,
		"msg":     fmt.Sprintf("已手动安装 MosDNS %s 并重启生效", ver),
	})
}

func handleMosDNSKernelRollback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	mosdnsUpgradeMu.Lock()
	defer mosdnsUpgradeMu.Unlock()

	bak, err := os.ReadFile(mosdnsBackupPath)
	if err != nil || len(bak) == 0 {
		writeJSON(w, 404, map[string]any{"ok": false, "error": "没有可回滚的 MosDNS 备份版本"})
		return
	}
	ver, err := installMosDNSBinaryBytesOpts(bak, false)
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{
		"ok":      true,
		"version": ver,
		"msg":     fmt.Sprintf("MosDNS 已回滚至 %s", ver),
	})
}

// handleMosDNSDebugCapture 60 秒临时抓包排障开关（到期自动切回 warn 保证满血 QPS）
func handleMosDNSDebugCapture(w http.ResponseWriter, r *http.Request) {
	mosdnsDebugMu.Lock()
	if r.Method == http.MethodGet {
		active := time.Now().Before(mosdnsDebugExp)
		rem := 0
		if active {
			rem = int(time.Until(mosdnsDebugExp).Seconds())
		}
		mosdnsDebugMu.Unlock()
		writeJSON(w, 200, map[string]any{"ok": true, "active": active, "remaining_sec": rem})
		return
	}
	if r.Method != http.MethodPost {
		mosdnsDebugMu.Unlock()
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	var req struct {
		Enable   bool `json:"enable"`
		Duration int  `json:"duration_sec"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req)

	// 先取消旧定时器
	if mosdnsDebugStop != nil {
		close(mosdnsDebugStop)
		mosdnsDebugStop = nil
	}

	cfg := loadMosDNSConfig()
	if !req.Enable {
		mosdnsDebugExp = time.Time{}
		mosdnsDebugMu.Unlock()
		cfg.LogLevel = "warn"
		if err := saveAndApplyMosDNSConfig(cfg, true); err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "active": false, "message": "已关闭临时抓包，MosDNS 恢复高性能 warn 模式"})
		return
	}

	dur := req.Duration
	if dur < 10 || dur > 3600 {
		dur = 60
	}
	cfg.LogLevel = "debug"
	mosdnsDebugExp = time.Now().Add(time.Duration(dur) * time.Second)
	stopCh := make(chan struct{})
	mosdnsDebugStop = stopCh
	mosdnsDebugMu.Unlock()

	if err := saveAndApplyMosDNSConfig(cfg, true); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}

	go func(ch chan struct{}, d time.Duration) {
		select {
		case <-time.After(d):
			mosdnsDebugMu.Lock()
			if mosdnsDebugStop == ch {
				mosdnsDebugStop = nil
				mosdnsDebugExp = time.Time{}
			}
			mosdnsDebugMu.Unlock()
			c := loadMosDNSConfig()
			c.LogLevel = "warn"
			_ = saveAndApplyMosDNSConfig(c, true)
		case <-ch:
		}
	}(stopCh, time.Duration(dur)*time.Second)

	writeJSON(w, 200, map[string]any{
		"ok":            true,
		"active":        true,
		"remaining_sec": dur,
		"message":       fmt.Sprintf("已开启 %d 秒 MosDNS 实时查询抓包（到期自动关闭恢复满血性能）", dur),
	})
}

var (
	mosdnsLearnMu         sync.Mutex
	mosdnsLearnLastReload time.Time
)

// extractLearnCNDomains 从 MosDNS query_summary learn_cn 日志行中提取合法域名
func extractLearnCNDomains(logs string) []string {
	seen := map[string]bool{}
	var out []string
	for _, line := range strings.Split(logs, "\n") {
		if !strings.Contains(line, "learn_cn") {
			continue
		}
		jIdx := strings.Index(line, "{")
		if jIdx < 0 {
			continue
		}
		jEnd := strings.LastIndex(line, "}")
		if jEnd <= jIdx {
			continue
		}
		var obj map[string]any
		if err := json.Unmarshal([]byte(line[jIdx:jEnd+1]), &obj); err != nil {
			continue
		}
		qRaw, _ := obj["query"].(string)
		if qRaw == "" {
			qRaw, _ = obj["qname"].(string)
		}
		if qRaw == "" {
			continue
		}
		// MosDNS query_summary 的 query 字段格式如 "example.com. IN A" 或 "example.com."
		fields := strings.Fields(qRaw)
		if len(fields) == 0 {
			continue
		}
		dom := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(fields[0]), "."))
		if dom == "" || !strings.Contains(dom, ".") || len(dom) > 253 {
			continue
		}
		if strings.HasSuffix(dom, ".local") || strings.HasSuffix(dom, ".lan") || strings.HasSuffix(dom, ".arpa") {
			continue
		}
		valid := true
		for _, r := range dom {
			if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '.' || r == '_') {
				valid = false
				break
			}
		}
		if !valid || seen[dom] {
			continue
		}
		seen[dom] = true
		out = append(out, dom)
	}
	return out
}

// syncLearnedCNDomains 扫描近期 MosDNS learn_cn 摘要并追加写入 /etc/mosdns/rules/learned_cn.txt
func syncLearnedCNDomains(forceReload bool) (added []string, total int, reloaded bool) {
	mosdnsLearnMu.Lock()
	defer mosdnsLearnMu.Unlock()

	cfg := loadMosDNSConfig()
	if !cfg.EnableAutoLearn {
		return nil, countNonEmptyLines(mosdnsRulesDir + "/learned_cn.txt"), false
	}
	outBytes, _ := exec.Command("journalctl", "-u", "mosdns.service", "--since", "10 min ago", "--no-pager", "-q").CombinedOutput()
	candidates := extractLearnCNDomains(string(outBytes))
	p := mosdnsRulesDir + "/learned_cn.txt"
	ensureMosDNSRuleFiles()

	existingRaw, _ := os.ReadFile(p)
	existing := map[string]bool{}
	var lines []string
	for _, ln := range strings.Split(string(existingRaw), "\n") {
		s := strings.TrimSpace(ln)
		if s == "" || strings.HasPrefix(s, "#") {
			continue
		}
		lines = append(lines, s)
		existing[strings.TrimPrefix(strings.ToLower(s), "full:")] = true
	}

	const maxLearned = 5000
	for _, dom := range candidates {
		if len(lines) >= maxLearned {
			break
		}
		if existing[dom] {
			continue
		}
		existing[dom] = true
		lines = append(lines, "full:"+dom)
		added = append(added, dom)
	}

	if len(added) > 0 {
		content := strings.Join(lines, "\n") + "\n"
		_ = os.WriteFile(p+".tmp", []byte(content), 0o644)
		_ = os.Rename(p+".tmp", p)
		if forceReload || time.Since(mosdnsLearnLastReload) >= 3*time.Minute {
			_ = exec.Command("systemctl", "reset-failed", "mosdns.service").Run()
			if err := exec.Command("systemctl", "restart", "mosdns.service").Run(); err == nil {
				mosdnsLearnLastReload = time.Now()
				reloaded = true
			}
		}
	}
	return added, len(lines), reloaded
}

func startMosDNSAutoLearnLoop() {
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			cfg := loadMosDNSConfig()
			if cfg.EnableAutoLearn {
				syncRouteLearner(false)
			}
		}
	}()
}

func handleMosDNSLearnSync(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	added, counts, pruned, reloaded := syncRouteLearner(true)
	total := counts[learnerCatDirect] + counts[learnerCatProxy] + counts[learnerCatOverride]
	msg := fmt.Sprintf("同步完成：新学入 %d 条，清理过期 %d 条，累计 %d 条（直连 %d · 代理 %d · 纠偏 %d）",
		len(added), pruned, total, counts[learnerCatDirect], counts[learnerCatProxy], counts[learnerCatOverride])
	if reloaded {
		msg += "（已自动重载 MosDNS 生效）"
	}
	writeJSON(w, 200, map[string]any{
		"ok":       true,
		"added":    added,
		"pruned":   pruned,
		"counts":   counts,
		"total":    total,
		"reloaded": reloaded,
		"message":  msg,
	})
}

const (
	quicBlockStateFile = "/etc/mam/quic-block.json"
	quicBlockBeginMark = "  # BEGIN MAM-QUIC-BLOCK"
	quicBlockEndMark   = "  # END MAM-QUIC-BLOCK"
)

func isProxyQUICBlockConfigured() bool {
	b, err := os.ReadFile(quicBlockStateFile)
	if err != nil {
		return true // 默认开启（Fake-IP UDP/443 0.04ms 秒退 TCP）
	}
	var st struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.Unmarshal(b, &st); err != nil {
		return true
	}
	return st.Enabled
}

func isProxyQUICBlockActiveInKernel() bool {
	return exec.Command("iptables", "-C", "FORWARD", "-d", "198.18.0.0/15", "-p", "udp", "--dport", "443", "-j", "REJECT", "--reject-with", "icmp-port-unreachable").Run() == nil
}

// syncQUICBlockToProxyConfig keeps Mihomo/sing-box Real-IP QUIC (UDP/443 non-CN) REJECT rule in sync.
// In Fake-IP mode, kernel iptables handles 198.18.0.0/15 UDP/443 with zero proxy reload.
func syncQUICBlockToProxyConfig(enable bool, dnsMode string) error {
	mihomoTxnMu.Lock()
	defer mihomoTxnMu.Unlock()
	rawBytes, err := os.ReadFile(*mihomoCfgPath)
	if err != nil {
		return nil
	}
	cfgText := string(rawBytes)
	// Strip existing managed block
	if bIdx := strings.Index(cfgText, quicBlockBeginMark); bIdx >= 0 {
		if eIdx := strings.Index(cfgText[bIdx:], quicBlockEndMark); eIdx >= 0 {
			endPos := bIdx + eIdx + len(quicBlockEndMark)
			if endPos < len(cfgText) && cfgText[endPos] == '\n' {
				endPos++
			}
			cfgText = cfgText[:bIdx] + cfgText[endPos:]
		}
	}
	wantRule := enable && dnsMode != "" && dnsMode != "fakeip"
	if wantRule {
		block := quicBlockBeginMark + "\n  - AND,((NETWORK,UDP),(DST-PORT,443),(NOT,((GEOIP,PRIVATE,no-resolve))),(NOT,((GEOIP,CN,no-resolve)))),REJECT\n" + quicBlockEndMark + "\n"
		if idx := strings.Index(cfgText, "\nrules:\n"); idx >= 0 {
			ins := idx + len("\nrules:\n")
			cfgText = cfgText[:ins] + block + cfgText[ins:]
		}
	}
	if cfgText == string(rawBytes) {
		return nil
	}
	return applyConfigWithRollbackOpts(cfgText, false)
}

func ensureMihomoOverrideDestination() {
	mihomoTxnMu.Lock()
	defer mihomoTxnMu.Unlock()
	rawBytes, err := os.ReadFile(*mihomoCfgPath)
	if err != nil {
		return
	}
	s := string(rawBytes)
	if !strings.Contains(s, "override-destination: false") {
		return
	}
	updated := strings.ReplaceAll(s, "override-destination: false", "override-destination: true")
	_ = applyConfigWithRollbackOpts(updated, false)
}

func applyProxyQUICBlock(enable bool) error {
	_ = os.MkdirAll("/etc/mam", 0o755)
	b, _ := json.MarshalIndent(map[string]any{"enabled": enable, "updated_at": time.Now().Unix()}, "", "  ")
	_ = atomicWriteFile(quicBlockStateFile, append(b, '\n'), 0o644)

	if enable {
		if !isProxyQUICBlockActiveInKernel() {
			if out, err := exec.Command("iptables", "-I", "FORWARD", "1", "-d", "198.18.0.0/15", "-p", "udp", "--dport", "443", "-j", "REJECT", "--reject-with", "icmp-port-unreachable").CombinedOutput(); err != nil {
				return fmt.Errorf("插入 iptables QUIC 屏蔽规则失败: %v (%s)", err, strings.TrimSpace(string(out)))
			}
		}
	} else {
		// 关闭时循环删除全部匹配规则
		for i := 0; i < 8; i++ {
			if exec.Command("iptables", "-D", "FORWARD", "-d", "198.18.0.0/15", "-p", "udp", "--dport", "443", "-j", "REJECT", "--reject-with", "icmp-port-unreachable").Run() != nil {
				break
			}
		}
	}
	// 同步 rules-state.json 中的 block-quic 开关，避免两套 QUIC 开关分裂导致关不掉
	rst := loadRulesState()
	rChanged := false
	for i := range rst.Items {
		if rst.Items[i].ID == "block-quic" && rst.Items[i].Enabled != enable {
			rst.Items[i].Enabled = enable
			rChanged = true
		}
	}
	if rChanged {
		_ = saveRulesStateFile(rst)
	}
	// Real-IP 模式下同步代理内核非 CN UDP/443 规则（Fake-IP 下无变更不触发重载）
	dnsCfg := loadMosDNSConfig()
	if err := syncQUICBlockToProxyConfig(enable, dnsCfg.Mode); err != nil {
		return err
	}
	if dpCfg := loadDataPlaneConfig(); dpCfg.Mode == "tproxy" {
		_ = applyTProxyNetRules(dpCfg)
	}
	return nil
}

// handleProxyQUICBlock 无感切换「屏蔽代理域名的 QUIC (UDP/443)」（不重载代理内核，零断流）
func handleProxyQUICBlock(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		writeJSON(w, 200, map[string]any{
			"ok":      true,
			"enabled": isProxyQUICBlockConfigured(),
			"active":  isProxyQUICBlockActiveInKernel(),
		})
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if err := applyProxyQUICBlock(req.Enabled); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	msg := "已开启屏蔽代理域名 QUIC (UDP/443)，浏览器将毫秒级回退 TCP（零重载不断流）"
	if !req.Enabled {
		msg = "已关闭屏蔽代理域名 QUIC (UDP/443)，允许代理域名使用 HTTP/3（零重载不断流）"
	}
	writeJSON(w, 200, map[string]any{
		"ok":      true,
		"enabled": req.Enabled,
		"active":  isProxyQUICBlockActiveInKernel(),
		"message": msg,
	})
}
