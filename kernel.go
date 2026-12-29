package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	mihomoBinPath = "/usr/local/bin/mihomo"
	mihomoBakPath = "/usr/local/bin/mihomo.bak"
)

type KernelRelease struct {
	Tag         string `json:"tag"`
	PublishedAt string `json:"published_at"`
	AssetName   string `json:"asset_name"`
	DownloadURL string `json:"download_url"`
	SHA256      string `json:"sha256,omitempty"`
}

type KernelStatus struct {
	CurrentVersion string         `json:"current_version"`
	CPUISA         string         `json:"cpu_isa,omitempty"`
	HasBackup      bool           `json:"has_backup"`
	BackupVersion  string         `json:"backup_version"`
	Stable         *KernelRelease `json:"stable,omitempty"`
	Alpha          *KernelRelease `json:"alpha,omitempty"`
	Ref1ndStable   *KernelRelease `json:"ref1nd_stable,omitempty"`
	Ref1ndAlpha    *KernelRelease `json:"ref1nd_alpha,omitempty"`
	CheckedAt      string         `json:"checked_at,omitempty"`
	CheckError     string         `json:"check_error,omitempty"`
}

var (
	kernelMu       sync.Mutex
	cachedReleases struct {
		mu        sync.Mutex
		stable    *KernelRelease
		alpha     *KernelRelease
		checkedAt time.Time
	}
)

func detectMihomoVersion(binPath string) string {
	out, err := exec.Command(binPath, "-v").CombinedOutput()
	if err != nil {
		return ""
	}
	line := strings.TrimSpace(strings.Split(string(out), "\n")[0])
	return line
}

// detectCPUx86Level inspects /proc/cpuinfo to determine whether the host CPU
// supports x86-64-v3 (AVX2 + BMI1 + BMI2 + FMA + MOVBE). Never assumes v3 blindly.
func detectCPUx86Level() (level string, desc string) {
	b, err := os.ReadFile("/proc/cpuinfo")
	if err != nil {
		return "v1", "x86-64 (通用兼容)"
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "flags") {
			fields := strings.Fields(line)
			has := map[string]bool{}
			for _, f := range fields {
				has[f] = true
			}
			if has["avx2"] && has["bmi1"] && has["bmi2"] && has["fma"] && has["movbe"] {
				return "v3", "x86-64-v3 (支持 AVX2/BMI2，自动优选 v3)"
			}
			return "v1", "x86-64 (无 AVX2，自动选用通用兼容版)"
		}
	}
	return "v1", "x86-64 (通用兼容)"
}

func pickMihomoAssetForHost(assets []struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Digest             string `json:"digest"`
}) (string, string) {
	if runtime.GOARCH == "arm64" {
		for _, a := range assets {
			if strings.HasPrefix(a.Name, "mihomo-linux-arm64-") && strings.HasSuffix(a.Name, ".gz") &&
				!strings.Contains(a.Name, "-go12") && !strings.Contains(a.Name, "cgo") {
				return a.Name, a.BrowserDownloadURL
			}
		}
		for _, a := range assets {
			if strings.HasPrefix(a.Name, "mihomo-linux-arm64-") && strings.HasSuffix(a.Name, ".gz") && !strings.Contains(a.Name, "cgo") {
				return a.Name, a.BrowserDownloadURL
			}
		}
		return "", ""
	}
	level, _ := detectCPUx86Level()
	if level == "v3" {
		// Host supports x86-64-v3: prefer newest Go toolchain v3 build first
		for _, a := range assets {
			if strings.HasPrefix(a.Name, "mihomo-linux-amd64-v3-") && strings.HasSuffix(a.Name, ".gz") && !strings.Contains(a.Name, "-go12") && !strings.Contains(a.Name, "cgo") {
				return a.Name, a.BrowserDownloadURL
			}
		}
		for _, a := range assets {
			if strings.HasPrefix(a.Name, "mihomo-linux-amd64-v3-") && strings.HasSuffix(a.Name, ".gz") {
				return a.Name, a.BrowserDownloadURL
			}
		}
	}
	// Standard x86-64 compatible build (strictly exclude v2/v3 builds on non-v3 hosts)
	for _, a := range assets {
		if strings.HasPrefix(a.Name, "mihomo-linux-amd64-") && strings.HasSuffix(a.Name, ".gz") &&
			!strings.Contains(a.Name, "-v2-") && !strings.Contains(a.Name, "-v3-") &&
			!strings.Contains(a.Name, "-go12") && !strings.Contains(a.Name, "compatible") && !strings.Contains(a.Name, "cgo") {
			return a.Name, a.BrowserDownloadURL
		}
	}
	for _, a := range assets {
		if strings.HasPrefix(a.Name, "mihomo-linux-amd64-") && strings.HasSuffix(a.Name, ".gz") &&
			!strings.Contains(a.Name, "-v2-") && !strings.Contains(a.Name, "-v3-") && !strings.Contains(a.Name, "cgo") {
			return a.Name, a.BrowserDownloadURL
		}
	}
	return "", ""
}

func fetchMihomoReleases(force bool) (*KernelRelease, *KernelRelease, time.Time, error) {
	cachedReleases.mu.Lock()
	if !force && cachedReleases.stable != nil && time.Since(cachedReleases.checkedAt) < 30*time.Minute {
		st, al, ts := cachedReleases.stable, cachedReleases.alpha, cachedReleases.checkedAt
		cachedReleases.mu.Unlock()
		return st, al, ts, nil
	}
	cachedReleases.mu.Unlock()

	type ghRel struct {
		TagName     string `json:"tag_name"`
		Prerelease  bool   `json:"prerelease"`
		PublishedAt string `json:"published_at"`
		Assets      []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
			Digest             string `json:"digest"`
		} `json:"assets"`
	}

	var stable, alpha *KernelRelease
	if b, err := ghGetJSON("https://api.github.com/repos/MetaCubeX/mihomo/releases/latest"); err == nil {
		var r ghRel
		if json.Unmarshal(b, &r) == nil && r.TagName != "" {
			name, dl := pickMihomoAssetForHost(r.Assets)
			if dl != "" {
				digest := ""
				for _, a := range r.Assets {
					if a.Name == name {
						digest = githubAssetDigestSHA256(a.Digest)
						break
					}
				}
				stable = &KernelRelease{Tag: r.TagName, PublishedAt: r.PublishedAt, AssetName: name, DownloadURL: dl, SHA256: digest}
			}
		}
	}
	if b, err := ghGetJSON("https://api.github.com/repos/MetaCubeX/mihomo/releases/tags/Prerelease-Alpha"); err == nil {
		var r ghRel
		if json.Unmarshal(b, &r) == nil && r.TagName != "" {
			name, dl := pickMihomoAssetForHost(r.Assets)
			if dl != "" {
				digest := ""
				for _, a := range r.Assets {
					if a.Name == name {
						digest = githubAssetDigestSHA256(a.Digest)
						break
					}
				}
				alpha = &KernelRelease{Tag: name, PublishedAt: r.PublishedAt, AssetName: name, DownloadURL: dl, SHA256: digest}
			}
		}
	}
	if stable == nil && alpha == nil {
		return nil, nil, time.Time{}, fmt.Errorf("无法连接 GitHub 获取 Mihomo 发布列表")
	}
	now := time.Now()
	cachedReleases.mu.Lock()
	cachedReleases.stable = stable
	cachedReleases.alpha = alpha
	cachedReleases.checkedAt = now
	cachedReleases.mu.Unlock()
	return stable, alpha, now, nil
}

func isGzipMagic(b []byte) bool {
	return len(b) >= 2 && b[0] == 0x1f && b[1] == 0x8b
}

func unpackOrCopyBinary(src io.Reader, dstPath string) error {
	head := make([]byte, 2)
	n, err := io.ReadFull(src, head)
	if err != nil || n < 2 {
		return fmt.Errorf("内核文件过小或读取失败")
	}
	combined := io.MultiReader(strings.NewReader(string(head)), src)
	var r io.Reader = combined
	if isGzipMagic(head) {
		gz, err := gzip.NewReader(combined)
		if err != nil {
			return fmt.Errorf("gzip 解压失败: %w", err)
		}
		defer gz.Close()
		r = gz
	}
	f, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	defer f.Close()
	written, err := io.Copy(f, io.LimitReader(r, 150*1024*1024))
	if err != nil {
		return err
	}
	if written < 1024*1024 {
		return fmt.Errorf("解压后文件仅 %d 字节，疑似不是有效的 mihomo 二进制", written)
	}
	return os.Chmod(dstPath, 0o755)
}

func validateAndSwapMihomo(tmpBin string) (string, error) {
	// 1. Validate binary runs (-v)
	ver := detectMihomoVersion(tmpBin)
	if ver == "" {
		return "", fmt.Errorf("新内核无法执行 (-v 校验失败)")
	}
	// 2. Validate against current config (-t)
	if out, err := exec.Command(tmpBin, "-t", "-d", "/etc/mihomo", "-f", *mihomoCfgPath).CombinedOutput(); err != nil {
		return "", fmt.Errorf("新内核校验当前配置失败: %s", strings.TrimSpace(string(out)))
	}
	// 3. Backup current binary
	oldBytes, err := os.ReadFile(mihomoBinPath)
	if err != nil {
		return "", fmt.Errorf("读取当前 Mihomo 内核失败，已中止更新: %w", err)
	}
	if len(oldBytes) == 0 {
		return "", fmt.Errorf("当前 Mihomo 内核为空，无法创建可靠备份，已中止更新")
	}
	if err := atomicWriteFile(mihomoBakPath, oldBytes, 0o755); err != nil {
		return "", fmt.Errorf("备份当前 Mihomo 内核失败，已中止更新: %w", err)
	}
	// 4. Stop (only if mihomo is currently active), replace, start
	isRunning := (getBackendInfo().Active == "mihomo")
	if isRunning {
		_ = exec.Command("systemctl", "stop", "mihomo.service").Run()
	}
	if err := os.Rename(tmpBin, mihomoBinPath); err != nil {
		// Cross-device fallback
		b, rerr := os.ReadFile(tmpBin)
		if rerr != nil {
			if isRunning {
				_ = exec.Command("systemctl", "start", "mihomo.service").Run()
			}
			return "", err
		}
		if werr := atomicWriteFile(mihomoBinPath, b, 0o755); werr != nil {
			if isRunning {
				_ = exec.Command("systemctl", "start", "mihomo.service").Run()
			}
			return "", werr
		}
		_ = os.Remove(tmpBin)
	}
	_ = os.Chmod(mihomoBinPath, 0o755)
	invalidateBackendCache()
	if !isRunning {
		return ver, nil
	}
	_ = exec.Command("systemctl", "start", "mihomo.service").Run()

	// 5. Health check (wait up to 6s); auto-rollback on failure
	for i := 0; i < 12; i++ {
		time.Sleep(500 * time.Millisecond)
		if _, code, err := mihomoReq("GET", "/version", nil); err == nil && code == 200 {
			invalidateBackendCache()
			return ver, nil
		}
	}
	// Rollback!
	rolledBack := false
	if bakBytes, err := os.ReadFile(mihomoBakPath); err == nil && len(bakBytes) > 0 {
		_ = exec.Command("systemctl", "stop", "mihomo.service").Run()
		if werr := atomicWriteFile(mihomoBinPath, bakBytes, 0o755); werr == nil {
			_ = exec.Command("systemctl", "start", "mihomo.service").Run()
			rolledBack = true
		}
	}
	if rolledBack {
		return "", fmt.Errorf("新内核启动探活超时，已自动回滚至旧版内核")
	}
	return "", fmt.Errorf("新内核启动探活超时，且自动回滚旧版内核失败，请人工检查 %s", mihomoBinPath)
}

func safeUpgradeCheckRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return fmt.Errorf("下载重定向次数过多")
	}
	if err := validateUpgradeURL(req.URL.String()); err != nil {
		return fmt.Errorf("下载重定向目标被安全拦截: %w", err)
	}
	return nil
}

func downloadViaProxy(targetURL string) (*http.Response, error) {
	if err := validateUpgradeURL(targetURL); err != nil {
		return nil, err
	}
	proxyURL, _ := url.Parse("http://127.0.0.1:7890")
	cli := &http.Client{
		Timeout:       90 * time.Second,
		Transport:     &http.Transport{Proxy: http.ProxyURL(proxyURL)},
		CheckRedirect: safeUpgradeCheckRedirect,
	}
	req, err := http.NewRequest("GET", targetURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "mam-panel")
	resp, err := cli.Do(req)
	if err != nil {
		cliDirect := &http.Client{
			Timeout:       60 * time.Second,
			CheckRedirect: safeUpgradeCheckRedirect,
		}
		resp, err = cliDirect.Do(req)
	}
	return resp, err
}

func handleKernelStatus(w http.ResponseWriter, r *http.Request) {
	_, isaDesc := detectCPUx86Level()
	st := KernelStatus{
		CurrentVersion: detectMihomoVersion(mihomoBinPath),
		CPUISA:         isaDesc,
	}
	if _, err := os.Stat(mihomoBakPath); err == nil {
		st.HasBackup = true
		st.BackupVersion = detectMihomoVersion(mihomoBakPath)
	}
	if r.URL.Query().Get("check") == "1" {
		force := r.URL.Query().Get("refresh") == "1"
		stable, alpha, ts, err := fetchMihomoReleases(force)
		if err != nil {
			st.CheckError = err.Error()
		} else {
			st.Stable = stable
			st.Alpha = alpha
			st.CheckedAt = ts.Format(time.RFC3339)
		}
	}
	writeJSON(w, 200, map[string]any{"ok": true, "kernel": st})
}

func handleKernelUpgrade(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	if !kernelMu.TryLock() {
		writeJSON(w, 409, map[string]any{"ok": false, "error": "已有内核升级任务正在执行"})
		return
	}
	defer kernelMu.Unlock()

	var body struct {
		Channel string `json:"channel"` // "stable" | "alpha"
		URL     string `json:"url"`     // optional custom direct URL
		SHA256  string `json:"sha256"`  // required for a custom direct URL
	}
	_ = json.NewDecoder(r.Body).Decode(&body)

	dlURL := strings.TrimSpace(body.URL)
	expectedSHA := ""
	if dlURL == "" {
		stable, alpha, _, err := fetchMihomoReleases(false)
		if err != nil {
			writeJSON(w, 502, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		if body.Channel == "alpha" {
			if alpha == nil {
				writeJSON(w, 404, map[string]any{"ok": false, "error": "未找到 Alpha 预览版下载链接"})
				return
			}
			dlURL = alpha.DownloadURL
			expectedSHA = alpha.SHA256
		} else {
			if stable == nil {
				writeJSON(w, 404, map[string]any{"ok": false, "error": "未找到 Stable 稳定版下载链接"})
				return
			}
			dlURL = stable.DownloadURL
			expectedSHA = stable.SHA256
		}
	} else {
		if err := validateUpgradeURL(dlURL); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		expectedSHA = githubAssetDigestSHA256(body.SHA256)
		if expectedSHA == "" {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "自定义内核 URL 必须提供 64 位 SHA-256 校验值"})
			return
		}
	}
	if expectedSHA == "" {
		writeJSON(w, 502, map[string]any{"ok": false, "error": "上游 Release 资产缺少有效 SHA-256 摘要，已中止更新"})
		return
	}

	resp, err := downloadViaProxy(dlURL)
	if err != nil {
		writeJSON(w, 502, map[string]any{"ok": false, "error": "下载内核失败: " + err.Error()})
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		writeJSON(w, 502, map[string]any{"ok": false, "error": fmt.Sprintf("下载返回 HTTP %d", resp.StatusCode)})
		return
	}

	rawPkg, err := io.ReadAll(io.LimitReader(resp.Body, 180*1024*1024))
	if err != nil {
		writeJSON(w, 502, map[string]any{"ok": false, "error": "读取下载内容失败: " + err.Error()})
		return
	}
	if err := verifyArtifactSHA256(rawPkg, expectedSHA); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
		return
	}

	tf, err := os.CreateTemp("", "mam-mihomo-new-*")
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "创建临时文件失败: " + err.Error()})
		return
	}
	tmpPath := tf.Name()
	_ = tf.Close()
	defer os.Remove(tmpPath)
	if err := unpackOrCopyBinary(bytes.NewReader(rawPkg), tmpPath); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	ver, err := validateAndSwapMihomo(tmpPath)
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "version": ver})
}

func handleKernelUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	if !kernelMu.TryLock() {
		writeJSON(w, 409, map[string]any{"ok": false, "error": "已有内核升级任务正在执行"})
		return
	}
	defer kernelMu.Unlock()

	if err := r.ParseMultipartForm(128 << 20); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "解析上传文件失败: " + err.Error()})
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "请选择内核文件（.gz 或 mihomo 二进制）"})
		return
	}
	defer file.Close()

	tf, err := os.CreateTemp("", "mam-mihomo-upload-*")
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "创建临时文件失败: " + err.Error()})
		return
	}
	tmpPath := tf.Name()
	_ = tf.Close()
	defer os.Remove(tmpPath)
	if err := unpackOrCopyBinary(file, tmpPath); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	ver, err := validateAndSwapMihomo(tmpPath)
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "version": ver})
}

func handleKernelRollback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	if !kernelMu.TryLock() {
		writeJSON(w, 409, map[string]any{"ok": false, "error": "已有内核操作正在执行"})
		return
	}
	defer kernelMu.Unlock()

	bakBytes, err := os.ReadFile(mihomoBakPath)
	if err != nil || len(bakBytes) < 1024*1024 {
		writeJSON(w, 404, map[string]any{"ok": false, "error": "没有可回滚的旧版内核备份"})
		return
	}
	tf, err := os.CreateTemp("", "mam-mihomo-rollback-*")
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "创建临时文件失败: " + err.Error()})
		return
	}
	tmpPath := tf.Name()
	_ = tf.Close()
	defer os.Remove(tmpPath)
	if err := os.WriteFile(tmpPath, bakBytes, 0o755); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	_ = os.Chmod(tmpPath, 0o755)
	ver, err := validateAndSwapMihomo(tmpPath)
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "version": ver})
}
