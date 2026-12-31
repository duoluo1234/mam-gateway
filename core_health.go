package main

// 核心健康校验（mm 路由真机实测补强）：
// 1. GeoData 自愈：导入的 .251 配置带 nameserver-policy "geosite:cn"，
//    /etc/mihomo/GeoSite.dat 缺失时 Mihomo 直接 fatal crash-loop，而旧导入
//    流程却报成功。镜像已烘焙 geosite.dat/Country.mmdb，这里在重启前把
//    缺失的链接补上；补不上且配置引用了 geosite 时明确报错，不假装成功。
// 2. 重启前配置校验：mihomo -t 过不了就不重启、不报成功。
// 3. 重启后稳定探活：API 通且进程 PID 在稳定窗口内不变，才算真起来；
//    crash-loop（PID 变化/消失/API 掉线）必须报错触发回滚。

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

var (
	geoSiteCandidates = []string{"/etc/gw/proxy/geosite.dat", "/etc/mihomo/geosite.dat", "/usr/share/mihomo/GeoSite.dat"}
	geoIPCandidates   = []string{"/etc/gw/proxy/Country.mmdb", "/etc/mihomo/Country.mmdb", "/usr/share/mihomo/geoip.metadb"}
	mihomoBinCandidates = []string{"/usr/local/bin/mihomo", "/usr/bin/mihomo"}
	// 测试可注入
	coreProcPIDs = procPIDsByCmdline
)

func fileNonEmpty(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.Size() > 0
}

// ensureMihomoGeoData 补齐 GeoSite.dat / geoip.metadb 链接。
// 返回配置引用 geosite 但本地无可用数据时的错误。
func ensureMihomoGeoData(cfgPath string) error {
	dir := filepath.Dir(cfgPath)
	raw, _ := os.ReadFile(cfgPath)
	lower := strings.ToLower(string(raw))
	needsGeoSite := strings.Contains(lower, "geosite:") || strings.Contains(lower, "geosite,")
	link := func(dst string, candidates []string) bool {
		if fileNonEmpty(dst) {
			return true
		}
		for _, cand := range candidates {
			if cand == dst || !fileNonEmpty(cand) {
				continue
			}
			_ = os.Remove(dst)
			if err := os.Symlink(cand, dst); err == nil {
				return true
			}
			// 符号链接失败（跨文件系统等）时复制一份
			if data, err := os.ReadFile(cand); err == nil {
				if atomicWriteFile(dst, data, 0o644) == nil {
					return true
				}
			}
		}
		return fileNonEmpty(dst)
	}
	geoSiteOK := link(filepath.Join(dir, "GeoSite.dat"), geoSiteCandidates)
	_ = link(filepath.Join(dir, "geoip.metadb"), geoIPCandidates)
	if needsGeoSite && !geoSiteOK {
		return fmt.Errorf("配置引用了 geosite 规则（nameserver-policy/GEOSITE），但 %s/GeoSite.dat 缺失且镜像内无烘焙副本，Mihomo 启动必然失败；请先补齐 GeoSite.dat 再导入/重启", dir)
	}
	return nil
}

// validateMihomoConfigFile 重启前用内核自带校验过一遍配置。
// 二进制不存在时跳过（非本机核心场景），校验失败返回内核报错尾部。
func validateMihomoConfigFile(cfgPath string) error {
	bin := ""
	for _, cand := range mihomoBinCandidates {
		if fi, err := os.Stat(cand); err == nil && !fi.IsDir() {
			bin = cand
			break
		}
	}
	if bin == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "-t", "-d", filepath.Dir(cfgPath), "-f", cfgPath).CombinedOutput()
	if err != nil {
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		if len(lines) > 6 {
			lines = lines[len(lines)-6:]
		}
		return fmt.Errorf("Mihomo 配置校验未通过（未重启，旧配置继续运行）: %s", strings.Join(lines, " | "))
	}
	return nil
}

// syncCNDomainRuleToConfig 导入旧规则后把迁移补入的国内直连真正写进
// Mihomo 配置：loadRulesState 只改 state 文件，config.yaml 里没有 mrs-cn
// 时 baidu 仍走代理。仅在 state 已启用 cn-domain 而 config 缺失时重建
// 规则段，其余情况不触碰用户配置。
var cnDirectMarkerPath = "/etc/mam/.cn-direct-router-migrated"

func syncCNDomainRuleToConfig(cfgPath string) error {
	st := loadRulesState()
	// 主路由模式一次性迁移：旁路由上 cn-domain 常被显式关闭（ROS 分流
	// 掩盖），搬到 mm 路由 TUN 全接管后国内直连必需。OpenWrt 上首次
	// 同步时启用并落标记；之后用户在面板关闭不再被强行复活。
	if routerIsOpenWrt() {
		marker, _ := os.ReadFile(cnDirectMarkerPath)
		if strings.TrimSpace(string(marker)) != "user-off" {
			changed := false
			for i := range st.Items {
				if (st.Items[i].ID == "cn-domain" || sanitizeKey(st.Items[i].Key) == "mrs-cn") && !st.Items[i].Enabled {
					st.Items[i].Enabled = true
					changed = true
				}
			}
			if changed {
				_ = saveRulesStateFile(st)
			}
			_ = os.MkdirAll(filepath.Dir(cnDirectMarkerPath), 0o755)
			_ = atomicWriteFile(cnDirectMarkerPath, []byte("1\n"), 0o600)
		}
	}
	want := false
	for _, it := range st.Items {
		if it.Enabled && (it.ID == "cn-domain" || sanitizeKey(it.Key) == "mrs-cn") {
			want = true
			break
		}
	}
	if !want || len(st.Items) == 0 {
		return nil
	}
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		return nil
	}
	// 注意 mrs-cn-ip 含 mrs-cn 子串，必须精确匹配域名规则本身
	if strings.Contains(string(raw), "RULE-SET,mrs-cn,") || strings.Contains(string(raw), "\n  mrs-cn:\n") {
		return nil
	}
	normalizeRulesStateOrder(&st)
	next, err := replaceRulesSectionInConfig(string(raw), st)
	if err != nil {
		return err
	}
	if next != string(raw) {
		return atomicWriteFile(cfgPath, []byte(next), 0o600)
	}
	return nil
}

// procPIDsByCmdline 按 cmdline 子串找进程 PID（Linux /proc）。
func procPIDsByCmdline(substr string) []int {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	var pids []int
	self := os.Getpid()
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid == self {
			continue
		}
		b, err := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
		if err != nil {
			continue
		}
		if strings.Contains(strings.ReplaceAll(string(b), "\x00", " "), substr) {
			pids = append(pids, pid)
		}
	}
	return pids
}

func proxyProcSubstr(svcName string) string {
	if strings.Contains(svcName, "sing-box") {
		return "sing-box run"
	}
	return "mihomo -d"
}

// waitProxyRestarted 等新进程真正接管：旧 PID 还在时 API 通不算重启成功
// （否则稳定探活会把正常换 PID 误判 crash-loop，导入实测）。
func waitProxyRestarted(svcName string, oldPIDs []int, timeout time.Duration) bool {
	old := map[int]bool{}
	for _, p := range oldPIDs {
		old[p] = true
	}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		pids := coreProcPIDs(proxyProcSubstr(svcName))
		fresh := len(pids) > 0
		for _, p := range pids {
			if old[p] {
				fresh = false
			}
		}
		if fresh {
			if _, code, err := mihomoReq("GET", "/version", nil); err == nil && code == 200 {
				return true
			}
		}
		time.Sleep(350 * time.Millisecond)
	}
	return false
}

// verifyProxyStable 稳定窗口探活：窗口内多次采样，API 必须持续 200、
// 进程 PID 集合必须不变。crash-loop 会在窗口内换 PID 或 API 掉线。
func verifyProxyStable(svcName string, window time.Duration) error {
	substr := proxyProcSubstr(svcName)
	var firstPIDs string
	deadline := time.Now().Add(window)
	samples := 0
	for {
		if _, code, err := mihomoReq("GET", "/version", nil); err != nil || code != 200 {
			return fmt.Errorf("代理内核 %s 重启后 Clash API 不通（code=%d err=%v），疑似 crash-loop", svcName, code, err)
		}
		pids := coreProcPIDs(substr)
		if len(pids) == 0 {
			return fmt.Errorf("代理内核 %s 重启后进程不存在，疑似 crash-loop", svcName)
		}
		key := fmt.Sprint(pids)
		if samples == 0 {
			firstPIDs = key
		} else if key != firstPIDs {
			return fmt.Errorf("代理内核 %s 重启后进程反复重启（PID %s -> %s），crash-loop", svcName, firstPIDs, key)
		}
		samples++
		if time.Now().After(deadline) {
			break
		}
		time.Sleep(1200 * time.Millisecond)
	}
	if samples < 2 {
		return fmt.Errorf("代理内核 %s 稳定探活采样不足", svcName)
	}
	return nil
}
