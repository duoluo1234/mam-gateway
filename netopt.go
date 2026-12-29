package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	netoptSysctlPath  = "/etc/sysctl.d/99-mam-netopt.conf"
	netoptServicePath = "/etc/systemd/system/mam-netopt.service"
	netoptBackupPath  = "/etc/mam/netopt-backup.json"
	netoptAutoCfgPath = "/etc/mam/netopt-auto.json"
)

type NetOptAutoState struct {
	Enabled    bool   `json:"enabled"`
	IntervalM  int    `json:"interval_min"`
	LastRun    string `json:"last_run,omitempty"`
	FixedCount int    `json:"fixed_count"`
	LastFixes  string `json:"last_fixes,omitempty"`
}

var netoptAutoState = NetOptAutoState{Enabled: true, IntervalM: 5}

type NetOptEnv struct {
	VirtType            string          `json:"virt_type"`      // "lxc" | "kvm" | "docker" | "baremetal"
	IsContainer         bool            `json:"is_container"`   // true for lxc/docker
	PrimaryIface        string          `json:"primary_iface"`  // auto-detected default route NIC
	KernelRelease       string          `json:"kernel_release"` // uname -r
	CPUModel            string          `json:"cpu_model"`
	CgroupCPUs          string          `json:"cgroup_cpus"`
	CPUs                int             `json:"cpus"`
	MemTotalMB          int             `json:"mem_total_mb"`
	RecommendedTier     string          `json:"recommended_tier"` // "lite" (16M) | "balanced" (32M) | "turbo" (64M)
	RecommendedMemLimit string          `json:"recommended_mem_limit"`
	BBRSupported        bool            `json:"bbr_supported"`
	UtunMTU             string          `json:"utun_mtu"`
	Qdisc               string          `json:"qdisc"`
	GRO                 string          `json:"gro"`
	GSO                 string          `json:"gso"`
	TSO                 string          `json:"tso"`
	HasMasqV4           bool            `json:"has_masq_v4"`
	HasMasqV6           bool            `json:"has_masq_v6"`
	AutoHeal            NetOptAutoState `json:"auto_heal"`
}

type NetOptCheckItem struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Current     string `json:"current"`
	Recommended string `json:"recommended"`
	Status      string `json:"status"` // "optimal" | "warn" | "readonly"
	Note        string `json:"note"`
}

type NetOptStatus struct {
	Env      NetOptEnv         `json:"env"`
	Score    int               `json:"score"`
	Optimal  int               `json:"optimal"`
	Total    int               `json:"total"`
	Readonly int               `json:"readonly"`
	AllTotal int               `json:"all_total"`
	Items    []NetOptCheckItem `json:"items"`
	Detected string            `json:"detected_at"`
}

func detectVirtType() (virt string, isContainer bool) {
	out := strings.ToLower(runCmd("systemd-detect-virt"))
	switch {
	case out == "lxc" || out == "lxc-libvirt":
		return "lxc", true
	case out == "docker" || out == "podman" || out == "container-other":
		return out, true
	case out == "" || out == "none":
		if _, err := os.Stat("/.dockerenv"); err == nil {
			return "docker", true
		}
		return "baremetal", false
	default:
		return out, false
	}
}

func detectPrimaryIface() string {
	out := runCmd("ip", "-4", "route", "show", "default")
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		for i := 0; i < len(fields)-1; i++ {
			if fields[i] == "dev" && fields[i+1] != "utun" {
				return fields[i+1]
			}
		}
	}
	return "eth0"
}

func readSysctl(key string) string {
	p := "/proc/sys/" + strings.ReplaceAll(key, ".", "/")
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return strings.Join(strings.Fields(string(b)), " ")
}

func isSysctlWritable(key string) bool {
	p := "/proc/sys/" + strings.ReplaceAll(key, ".", "/")
	f, err := os.OpenFile(p, os.O_WRONLY, 0)
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}

func readNicOffloads(iface string) (gro, gso, tso string) {
	gro, gso, tso = "unknown", "unknown", "unknown"
	out := runCmd("ethtool", "-k", iface)
	for _, l := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(l, "generic-receive-offload:"):
			gro = strings.TrimSpace(strings.TrimPrefix(l, "generic-receive-offload:"))
		case strings.HasPrefix(l, "generic-segmentation-offload:"):
			gso = strings.TrimSpace(strings.TrimPrefix(l, "generic-segmentation-offload:"))
		case strings.HasPrefix(l, "tcp-segmentation-offload:"):
			tso = strings.TrimSpace(strings.TrimPrefix(l, "tcp-segmentation-offload:"))
		}
	}
	return
}

func readIfaceQdisc(iface string) string {
	out := runCmd("tc", "qdisc", "show", "dev", iface)
	fields := strings.Fields(out)
	if len(fields) >= 2 && fields[0] == "qdisc" {
		return fields[1]
	}
	return "unknown"
}

func recommendBufferTier(memMB int) string {
	switch {
	case memMB >= 3072:
		return "turbo" // 64MB
	case memMB >= 1024:
		return "balanced" // 32MB
	default:
		return "lite" // 16MB
	}
}

func tierSysctlTargets(tier string, isContainer bool) map[string]string {
	bufMax := "33554432" // 32MB default
	bufDef := "1048576"  // 1MB default
	tcpBuf := "4096 1048576 33554432"
	switch tier {
	case "turbo":
		bufMax = "67108864" // 64MB
		bufDef = "2097152"  // 2MB
		tcpBuf = "4096 1048576 67108864"
	case "lite":
		bufMax = "16777216" // 16MB
		bufDef = "524288"   // 512KB
		tcpBuf = "4096 524288 16777216"
	}
	m := map[string]string{
		"net.ipv4.ip_forward":                  "1",
		"net.ipv4.conf.all.send_redirects":     "0",
		"net.ipv4.conf.default.send_redirects": "0",
		"net.ipv4.conf.all.accept_redirects":   "0",
		"net.ipv4.conf.all.rp_filter":          "0",
		"net.ipv4.conf.default.rp_filter":      "0",
		"net.ipv6.conf.all.forwarding":         "1",
		"net.ipv6.conf.all.accept_ra":          "2",
		"net.ipv6.conf.default.accept_ra":      "2",
		"net.ipv4.tcp_congestion_control":      "bbr",
		"net.core.default_qdisc":               "fq",
		"net.core.rmem_max":                    bufMax,
		"net.core.wmem_max":                    bufMax,
		"net.core.rmem_default":                bufDef,
		"net.core.wmem_default":                bufDef,
		"net.ipv4.tcp_rmem":                    tcpBuf,
		"net.ipv4.tcp_wmem":                    tcpBuf,
		"net.ipv4.tcp_adv_win_scale":           "1",
		"net.core.optmem_max":                  "65536",
		"net.core.netdev_max_backlog":          "16384",
		"net.ipv4.tcp_fastopen":                "3",
		"net.ipv4.tcp_slow_start_after_idle":   "0",
		"net.ipv4.tcp_mtu_probing":             "0",
		"net.ipv4.tcp_no_metrics_save":         "0",
		"net.ipv4.tcp_notsent_lowat":           "4294967295",
	}
	_ = isContainer
	return m
}

func tcpTripletMeetsOrExceeds(cur, rec string) bool {
	cf := strings.Fields(cur)
	rf := strings.Fields(rec)
	if len(cf) < 3 || len(rf) < 3 {
		return false
	}
	cDef, e1 := strconv.ParseInt(cf[1], 10, 64)
	cMax, e2 := strconv.ParseInt(cf[2], 10, 64)
	rDef, e3 := strconv.ParseInt(rf[1], 10, 64)
	rMax, e4 := strconv.ParseInt(rf[2], 10, 64)
	if e1 != nil || e2 != nil || e3 != nil || e4 != nil {
		return false
	}
	return cDef >= rDef && cMax >= rMax
}

func inspectNetOpt(tierOverride string) NetOptStatus {
	virt, isContainer := detectVirtType()
	iface := detectPrimaryIface()
	totalMB, _ := readMemInfo()
	recTier := recommendBufferTier(totalMB)
	if isContainer && runtime.GOARCH == "arm64" && recTier == "turbo" {
		recTier = "balanced"
	}
	tier := tierOverride
	if tier != "lite" && tier != "balanced" && tier != "turbo" {
		tier = recTier
	}
	availCC := readSysctl("net.ipv4.tcp_available_congestion_control")
	bbrOK := strings.Contains(availCC, "bbr")
	gro, gso, tso := readNicOffloads(iface)
	qdisc := readIfaceQdisc(iface)

	env := NetOptEnv{
		VirtType:            virt,
		IsContainer:         isContainer,
		PrimaryIface:        iface,
		KernelRelease:       runCmd("uname", "-r"),
		CPUModel:            detectCPUModel(),
		CgroupCPUs:          detectCgroupCPUs(),
		CPUs:                runtime.NumCPU(),
		MemTotalMB:          totalMB,
		RecommendedTier:     recTier,
		RecommendedMemLimit: recommendGoMemLimit(totalMB),
		BBRSupported:        bbrOK,
		UtunMTU:             readUtunMTU(),
		Qdisc:               qdisc,
		GRO:                 gro,
		GSO:                 gso,
		TSO:                 tso,
		HasMasqV4:           hasMasqRule(false, iface),
		HasMasqV6:           hasMasqRule(true, iface),
		AutoHeal:            snapshotNetOptAutoState(),
	}

	targets := tierSysctlTargets(tier, isContainer)
	ordered := []struct {
		key, label, note string
	}{
		{"net.ipv4.ip_forward", "IPv4 路由转发", "透明网关转发 198.18/15 流量必需开启"},
		{"net.ipv4.tcp_congestion_control", "TCP 拥塞控制", "BBR 显著提升跨境高延迟链路单流吞吐"},
		{"net.core.default_qdisc", "默认队列算法", "配合 BBR 使用 fq 精准发包整形"},
		{"net.core.rmem_max", "Socket 接收缓冲上限", "扩大高带宽长肥管道单流窗口"},
		{"net.core.wmem_max", "Socket 发送缓冲上限", "避免代理转发大流发送缓冲阻塞"},
		{"net.core.rmem_default", "Socket 默认接收缓冲", "决定短流起步与接收窗口爬坡速度"},
		{"net.core.wmem_default", "Socket 默认发送缓冲", "加速短流起步与代理转发响应"},
		{"net.ipv4.tcp_rmem", "TCP 接收窗口三元组", "按内存档位自适应配置最小/默认/最大窗口"},
		{"net.ipv4.tcp_wmem", "TCP 发送窗口三元组", "按内存档位自适应配置最小/默认/最大窗口"},
		{"net.ipv4.tcp_adv_win_scale", "TCP 通告窗口比例", "设为 1 预留应用空间并让短流尽早张开窗口"},
		{"net.core.optmem_max", "Socket 辅助缓冲上限", "提升控制报文与高并发连接处理余量"},
		{"net.core.netdev_max_backlog", "网卡收包积压队列", "提高突发高并发流量下的内核收包缓冲"},
		{"net.ipv4.tcp_fastopen", "TCP Fast Open", "客户端+服务端开启，减少首包握手延迟"},
		{"net.ipv4.tcp_slow_start_after_idle", "空闲不重置慢启动", "关闭后长连接间歇传输不再掉速"},
		{"net.ipv4.tcp_notsent_lowat", "发送队列低水位", "设为最大避免限制高带宽吞吐"},
		{"net.ipv4.conf.all.send_redirects", "关闭 ICMP 重定向发送", "旁路由单臂拓扑防止向局域网错发重定向"},
	}

	var items []NetOptCheckItem
	optimalCnt := 0
	for _, spec := range ordered {
		cur := readSysctl(spec.key)
		rec := targets[spec.key]
		st := "warn"
		if cur == rec {
			st = "optimal"
			optimalCnt++
		} else if spec.key == "net.core.rmem_max" || spec.key == "net.core.wmem_max" || spec.key == "net.core.rmem_default" || spec.key == "net.core.wmem_default" || spec.key == "net.core.optmem_max" || spec.key == "net.core.netdev_max_backlog" {
			// If host already provides >= recommended buffer/queue, count as optimal
			curN, _ := strconv.ParseInt(cur, 10, 64)
			recN, _ := strconv.ParseInt(rec, 10, 64)
			if curN >= recN && curN > 0 {
				st = "optimal"
				optimalCnt++
			} else if !isSysctlWritable(spec.key) {
				st = "readonly"
			}
		} else if spec.key == "net.ipv4.tcp_rmem" || spec.key == "net.ipv4.tcp_wmem" {
			if tcpTripletMeetsOrExceeds(cur, rec) {
				st = "optimal"
				optimalCnt++
			} else if !isSysctlWritable(spec.key) {
				st = "readonly"
			}
		} else if !isSysctlWritable(spec.key) {
			st = "readonly"
		}
		if st == "readonly" && cur == "" {
			cur = "宿主机托管"
		}
		if spec.key == "net.ipv4.tcp_congestion_control" && !bbrOK && st == "warn" {
			st = "readonly"
		}
		items = append(items, NetOptCheckItem{
			Key:         spec.key,
			Label:       spec.label,
			Current:     cur,
			Recommended: rec,
			Status:      st,
			Note:        spec.note,
		})
	}

	// NIC GRO check (实测结论：旁路由/LXC 虚拟网卡关闭 GRO 可显著避免单流抖动)
	groStatus := "warn"
	if strings.HasPrefix(gro, "off") {
		groStatus = "optimal"
		optimalCnt++
	}
	items = append(items, NetOptCheckItem{
		Key:         "nic.gro:" + iface,
		Label:       fmt.Sprintf("网卡 %s GRO 卸载", iface),
		Current:     gro,
		Recommended: "off",
		Status:      groStatus,
		Note:        "实测旁路由/虚拟网卡关闭 GRO 可消除 TCP 大流吞吐抖动（保持 GSO/TSO 开启）",
	})

	// TUN MTU check
	mtuStatus := "warn"
	if env.UtunMTU == "9000" {
		mtuStatus = "optimal"
		optimalCnt++
	}
	items = append(items, NetOptCheckItem{
		Key:         "tun.mtu",
		Label:       "代理 TUN 网卡 MTU",
		Current:     env.UtunMTU,
		Recommended: "9000",
		Status:      mtuStatus,
		Note:        "巨帧 MTU 9000 + GSO 大幅降低内核态/用户态切包 CPU 开销",
	})

	// Fake-IP UDP/443 ICMP Port Unreachable fast-fallback check (only required in Fake-IP mode when QUIC block is enabled)
	mosMode := loadMosDNSConfig().Mode
	needFakeIPQUIC := (mosMode == "" || mosMode == "fakeip") && isProxyQUICBlockConfigured()
	quicCur := "未配置"
	quicStatus := "warn"
	if hasFakeIPQUICRejectRule() {
		quicCur = "ICMP Reject (<1ms 秒退 TCP)"
		quicStatus = "optimal"
		optimalCnt++
	} else if !needFakeIPQUIC {
		quicCur = "当前模式无需配置"
		quicStatus = "optimal"
		optimalCnt++
	}
	items = append(items, NetOptCheckItem{
		Key:         "fw.fakeip_quic_reject",
		Label:       "Fake-IP QUIC 秒退 (UDP/443)",
		Current:     quicCur,
		Recommended: "ICMP Port Unreachable",
		Status:      quicStatus,
		Note:        "对 198.18.0.0/15 UDP/443 直接回 ICMP 不可达，<1ms 无感降级 HTTP/2，不影响国内 HTTP/3 与其他 UDP",
	})

	score := 0
	scorable := 0
	readonlyCnt := 0
	for _, it := range items {
		if it.Status == "readonly" {
			readonlyCnt++
		} else {
			scorable++
		}
	}
	if scorable > 0 {
		score = (optimalCnt * 100) / scorable
	}
	return NetOptStatus{
		Env:      env,
		Score:    score,
		Optimal:  optimalCnt,
		Total:    scorable,
		Readonly: readonlyCnt,
		AllTotal: len(items),
		Items:    items,
		Detected: time.Now().Format(time.RFC3339),
	}
}

func hasFakeIPQUICRejectRule() bool {
	if _, err := exec.LookPath("iptables"); err != nil {
		return false
	}
	return exec.Command("iptables", "-C", "FORWARD", "-d", "198.18.0.0/15", "-p", "udp", "--dport", "443", "-j", "REJECT", "--reject-with", "icmp-port-unreachable").Run() == nil
}

func ensureFakeIPQUICRejectRule() (string, error) {
	ipt, err := exec.LookPath("iptables")
	if err != nil {
		return "", fmt.Errorf("未安装 iptables")
	}
	if !hasFakeIPQUICRejectRule() {
		if out, err := exec.Command(ipt, "-I", "FORWARD", "1", "-d", "198.18.0.0/15", "-p", "udp", "--dport", "443", "-j", "REJECT", "--reject-with", "icmp-port-unreachable").CombinedOutput(); err != nil {
			return "", fmt.Errorf("%s", strings.TrimSpace(string(out)))
		}
	}
	return fmt.Sprintf("%s -C FORWARD -d 198.18.0.0/15 -p udp --dport 443 -j REJECT --reject-with icmp-port-unreachable 2>/dev/null || %s -I FORWARD 1 -d 198.18.0.0/15 -p udp --dport 443 -j REJECT --reject-with icmp-port-unreachable", ipt, ipt), nil
}

func handleNetOptStatus(w http.ResponseWriter, r *http.Request) {
	tier := strings.TrimSpace(r.URL.Query().Get("tier"))
	writeJSON(w, 200, map[string]any{"ok": true, "netopt": inspectNetOpt(tier)})
}

func handleNetOptApply(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	var body struct {
		Tier       string `json:"tier"`        // "auto" | "lite" | "balanced" | "turbo"
		DisableGRO *bool  `json:"disable_gro"` // default true
		Persist    *bool  `json:"persist"`     // default true
	}
	_ = json.NewDecoder(r.Body).Decode(&body)

	before := inspectNetOpt("")
	tier := body.Tier
	if tier == "" || tier == "auto" {
		tier = before.Env.RecommendedTier
	}
	disableGRO := true
	if body.DisableGRO != nil {
		disableGRO = *body.DisableGRO
	}
	persist := true
	if body.Persist != nil {
		persist = *body.Persist
	}

	// Backup current snapshot before applying
	_ = os.MkdirAll(filepath.Dir(netoptBackupPath), 0o755)
	if bak, err := json.MarshalIndent(before, "", "  "); err == nil {
		_ = os.WriteFile(netoptBackupPath, bak, 0o644)
	}

	targets := tierSysctlTargets(tier, before.Env.IsContainer)
	var applied, skipped, failed []string
	var sysctlConf strings.Builder
	sysctlConf.WriteString("# Auto-generated by m@m Panel Network Optimizer\n")
	sysctlConf.WriteString(fmt.Sprintf("# Env: %s | Iface: %s | Tier: %s | Mem: %dMB\n", before.Env.VirtType, before.Env.PrimaryIface, tier, before.Env.MemTotalMB))

	for k, v := range targets {
		if k == "net.ipv4.tcp_congestion_control" && !before.Env.BBRSupported {
			skipped = append(skipped, k+" (内核不支持 BBR)")
			continue
		}
		if !isSysctlWritable(k) {
			skipped = append(skipped, k+" (容器只读，继承宿主机)")
			continue
		}
		if out, err := exec.Command("sysctl", "-w", fmt.Sprintf("%s=%s", k, v)).CombinedOutput(); err != nil {
			failed = append(failed, fmt.Sprintf("%s: %s", k, strings.TrimSpace(string(out))))
			continue
		}
		applied = append(applied, k+"="+v)
		sysctlConf.WriteString(fmt.Sprintf("%s = %s\n", k, v))
	}

	if persist {
		_ = os.MkdirAll(filepath.Dir(netoptSysctlPath), 0o755)
		_ = os.WriteFile(netoptSysctlPath, []byte(sysctlConf.String()), 0o644)
	}

	// Tune primary NIC offloads
	iface := before.Env.PrimaryIface
	nicCmd := ""
	if disableGRO {
		if _, err := exec.LookPath("ethtool"); err == nil {
			if err := exec.Command("ethtool", "-K", iface, "gro", "off", "gso", "on", "tso", "on").Run(); err == nil {
				applied = append(applied, fmt.Sprintf("nic:%s gro=off gso=on tso=on", iface))
				nicCmd = fmt.Sprintf("/usr/sbin/ethtool -K %s gro off gso on tso on", iface)
			} else if err2 := exec.Command("ethtool", "-K", iface, "gro", "off").Run(); err2 == nil {
				applied = append(applied, fmt.Sprintf("nic:%s gro=off", iface))
				nicCmd = fmt.Sprintf("/usr/sbin/ethtool -K %s gro off", iface)
			} else {
				skipped = append(skipped, fmt.Sprintf("nic:%s ethtool 卸载不支持", iface))
			}
		} else {
			skipped = append(skipped, "未安装 ethtool，跳过网卡 GRO 调优")
		}
	}

	// Ensure Fake-IP UDP/443 ICMP Port Unreachable fast fallback to HTTP/2 (respect user QUIC switch)
	quicCmd := ""
	if isProxyQUICBlockConfigured() {
		if cmdStr, err := ensureFakeIPQUICRejectRule(); err == nil {
			applied = append(applied, "fw:198.18.0.0/15 udp/443 REJECT (icmp-port-unreachable)")
			quicCmd = cmdStr
		} else {
			skipped = append(skipped, "fw:Fake-IP QUIC 秒退跳过 ("+err.Error()+")")
		}
	} else {
		skipped = append(skipped, "fw:用户已关闭代理 QUIC 屏蔽开关，跳过")
	}

	// Ensure MASQUERADE v4/v6 for single-arm transparent gateway (OpenWrt/iKuai/ROS anti-asymmetric drop)
	masqCmds := ensureMasqRules(iface)
	if len(masqCmds) > 0 {
		applied = append(applied, fmt.Sprintf("fw:%s MASQUERADE (v4/v6 防非对称三角路由丢包)", iface))
	}
	if forwardPolicyEnabled() {
		if lines, err := applyForwardPolicy(iface); err != nil {
			failed = append(failed, "fw:FORWARD "+err.Error())
		} else if len(lines) > 0 {
			applied = append(applied, "fw:FORWARD 定向放行 + 默认 DROP")
		}
	}

	// Ensure per-iface rp_filter=0 & accept_ra=2
	_ = exec.Command("sysctl", "-w", fmt.Sprintf("net.ipv4.conf.%s.rp_filter=0", iface)).Run()
	_ = exec.Command("sysctl", "-w", fmt.Sprintf("net.ipv4.conf.%s.send_redirects=0", iface)).Run()
	_ = exec.Command("sysctl", "-w", fmt.Sprintf("net.ipv6.conf.%s.accept_ra=2", iface)).Run()

	// Auto-tune core service memory guard (GOMEMLIMIT) & Nice priority
	if svcMsg := applyServiceResourceTuning(before.Env.RecommendedMemLimit); svcMsg != "" {
		applied = append(applied, svcMsg)
	}

	var bootCmds []string
	if nicCmd != "" {
		bootCmds = append(bootCmds, nicCmd)
	}
	if quicCmd != "" {
		bootCmds = append(bootCmds, quicCmd)
	}
	bootCmds = append(bootCmds, masqCmds...)
	bootCmds = append(bootCmds, fmt.Sprintf("sysctl -w net.ipv4.conf.%s.rp_filter=0 net.ipv4.conf.%s.send_redirects=0 net.ipv6.conf.%s.accept_ra=2 >/dev/null 2>&1 || true", iface, iface, iface))
	if persist && len(bootCmds) > 0 {
		unit := fmt.Sprintf(`[Unit]
Description=m@m Adaptive Hardware, Offload, MASQUERADE & QUIC Fast-Fallback Tuning (%s)
After=network-online.target
Wants=network-online.target

[Service]
Type=oneshot
ExecStart=-/bin/sh -c '%s'
RemainAfterExit=yes

[Install]
WantedBy=multi-user.target
`, iface, strings.Join(bootCmds, " ; "))
		if err := os.WriteFile(netoptServicePath, []byte(unit), 0o644); err == nil {
			_ = exec.Command("systemctl", "daemon-reload").Run()
			_ = exec.Command("systemctl", "enable", "mam-netopt.service").Run()
		}
	}

	// Refresh cached GRO state
	sysCache.mu.Lock()
	sysCache.groState = ""
	sysCache.mu.Unlock()

	after := inspectNetOpt(tier)
	writeJSON(w, 200, map[string]any{
		"ok":      true,
		"tier":    tier,
		"applied": applied,
		"skipped": skipped,
		"failed":  failed,
		"netopt":  after,
		"msg":     fmt.Sprintf("已按 %s 环境应用 %d 项网络优化（跳过 %d 项容器只读）", before.Env.VirtType, len(applied), len(skipped)),
	})
}

// ============================================================================
// 全平台硬件画像探测 + 进程防 OOM 调度调优 + 后台周期自愈自动化引擎
// ============================================================================

func detectCPUModel() string {
	b, err := os.ReadFile("/proc/cpuinfo")
	if err != nil {
		return runtime.GOARCH
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "model name") || strings.HasPrefix(line, "Model") {
			if idx := strings.Index(line, ":"); idx >= 0 {
				return strings.TrimSpace(line[idx+1:])
			}
		}
	}
	return runtime.GOARCH
}

func detectCgroupCPUs() string {
	for _, p := range []string{
		"/sys/fs/cgroup/cpuset.cpus.effective",
		"/sys/fs/cgroup/cpuset.cpus",
		"/sys/fs/cgroup/cpuset/cpuset.cpus",
	} {
		if b, err := os.ReadFile(p); err == nil {
			if s := strings.TrimSpace(string(b)); s != "" {
				return s
			}
		}
	}
	return fmt.Sprintf("0-%d", runtime.NumCPU()-1)
}

func recommendGoMemLimit(totalMB int) string {
	switch {
	case totalMB >= 3072:
		return "1536MiB"
	case totalMB >= 1536:
		return "1024MiB"
	case totalMB >= 768:
		return "512MiB"
	default:
		return "256MiB"
	}
}

func hasMasqRule(v6 bool, iface string) bool {
	bin := "iptables"
	if v6 {
		bin = "ip6tables"
	}
	if _, err := exec.LookPath(bin); err != nil {
		return false
	}
	if exec.Command(bin, "-t", "nat", "-C", "POSTROUTING", "-o", iface, "-j", "MASQUERADE").Run() == nil {
		return true
	}
	// 兼容 OpenWrt fw3 架构（POSTROUTING -> zone_wan_postrouting -> MASQUERADE）
	if out, err := exec.Command(bin, "-t", "nat", "-S", "POSTROUTING").Output(); err == nil {
		s := string(out)
		if strings.Contains(s, "-o "+iface) && strings.Contains(s, "zone_wan_postrouting") {
			if zout, err := exec.Command(bin, "-t", "nat", "-S", "zone_wan_postrouting").Output(); err == nil {
				if strings.Contains(string(zout), "MASQUERADE") {
					return true
				}
			}
		}
	}
	return false
}

func ensureMasqRules(iface string) []string {
	var cmds []string
	if ipt, err := exec.LookPath("iptables"); err == nil {
		if !hasMasqRule(false, iface) {
			_ = exec.Command(ipt, "-t", "nat", "-A", "POSTROUTING", "-o", iface, "-j", "MASQUERADE").Run()
		}
		// Add targeted FORWARD rules instead of weakening global FORWARD policy to ACCEPT
		if exec.Command(ipt, "-C", "FORWARD", "-m", "conntrack", "--ctstate", "RELATED,ESTABLISHED", "-j", "ACCEPT").Run() != nil {
			_ = exec.Command(ipt, "-I", "FORWARD", "1", "-m", "conntrack", "--ctstate", "RELATED,ESTABLISHED", "-j", "ACCEPT").Run()
		}
		if exec.Command(ipt, "-C", "FORWARD", "-o", iface, "-j", "ACCEPT").Run() != nil {
			_ = exec.Command(ipt, "-A", "FORWARD", "-o", iface, "-j", "ACCEPT").Run()
		}
		cmds = append(cmds, fmt.Sprintf("%s -t nat -C POSTROUTING -o %s -j MASQUERADE 2>/dev/null || %s -t nat -A POSTROUTING -o %s -j MASQUERADE", ipt, iface, ipt, iface))
	}
	if ip6t, err := exec.LookPath("ip6tables"); err == nil {
		if !hasMasqRule(true, iface) {
			_ = exec.Command(ip6t, "-t", "nat", "-A", "POSTROUTING", "-o", iface, "-j", "MASQUERADE").Run()
		}
		cmds = append(cmds, fmt.Sprintf("%s -t nat -C POSTROUTING -o %s -j MASQUERADE 2>/dev/null || %s -t nat -A POSTROUTING -o %s -j MASQUERADE", ip6t, iface, ip6t, iface))
	}
	return cmds
}

func applyServiceResourceTuning(proxyMemLimit string) string {
	if _, err := os.Stat("/etc/systemd/system"); err != nil {
		return ""
	}
	specs := []struct {
		svc  string
		nice int
		mem  string
	}{
		{"mosdns.service", -10, "256MiB"},
		{"mihomo.service", -5, proxyMemLimit},
		{"sing-box.service", -5, proxyMemLimit},
		{"mam-panel.service", 5, "192MiB"},
	}
	count := 0
	for _, sp := range specs {
		if _, err := os.Stat(filepath.Join("/etc/systemd/system", sp.svc)); err != nil {
			continue
		}
		dir := filepath.Join("/etc/systemd/system", sp.svc+".d")
		_ = os.MkdirAll(dir, 0o755)
		content := fmt.Sprintf("[Service]\nNice=%d\nEnvironment=GOMEMLIMIT=%s\nLimitNOFILE=1048576\n", sp.nice, sp.mem)
		if err := os.WriteFile(filepath.Join(dir, "10-mam-tune.conf"), []byte(content), 0o644); err == nil {
			count++
		}
	}
	if count > 0 {
		_ = exec.Command("systemctl", "daemon-reload").Run()
		return fmt.Sprintf("systemd:已固化 %d 个核心服务调度优先级与 GOMEMLIMIT=%s 防 OOM 保护", count, proxyMemLimit)
	}
	return ""
}

var netoptAutoMu sync.Mutex

func snapshotNetOptAutoState() NetOptAutoState {
	netoptAutoMu.Lock()
	defer netoptAutoMu.Unlock()
	return netoptAutoState
}

func loadNetOptAutoState() {
	netoptAutoMu.Lock()
	defer netoptAutoMu.Unlock()
	if b, err := os.ReadFile(netoptAutoCfgPath); err == nil {
		var st NetOptAutoState
		if json.Unmarshal(b, &st) == nil {
			if st.IntervalM < 1 {
				st.IntervalM = 5
			}
			netoptAutoState = st
		}
	}
}

func saveNetOptAutoState() {
	netoptAutoMu.Lock()
	defer netoptAutoMu.Unlock()
	_ = os.MkdirAll(filepath.Dir(netoptAutoCfgPath), 0o755)
	if b, err := json.MarshalIndent(netoptAutoState, "", "  "); err == nil {
		_ = atomicWriteFile(netoptAutoCfgPath, append(b, '\n'), 0o600)
	}
}

func runNetOptAutoHealOnce() []string {
	iface := detectPrimaryIface()
	var fixes []string
	// Respect user's QUIC block preference: only heal QUIC reject rule when explicitly enabled
	if isProxyQUICBlockConfigured() && !hasFakeIPQUICRejectRule() {
		if _, err := ensureFakeIPQUICRejectRule(); err == nil {
			fixes = append(fixes, "Fake-IP QUIC 秒退")
		}
	}
	if !hasMasqRule(false, iface) || !hasMasqRule(true, iface) {
		ensureMasqRules(iface)
		fixes = append(fixes, iface+" MASQUERADE")
	}
	if forwardPolicyEnabled() {
		if lines, err := applyForwardPolicy(iface); err == nil && len(lines) > 0 {
			fixes = append(fixes, "FORWARD 定向放行 + 默认 DROP")
		}
	}
	gro, _, _ := readNicOffloads(iface)
	if gro == "on" {
		if exec.Command("ethtool", "-K", iface, "gro", "off").Run() == nil {
			fixes = append(fixes, iface+" GRO=off")
		}
	}
	if readSysctl("net.ipv6.conf."+iface+".accept_ra") != "2" && isSysctlWritable("net.ipv6.conf."+iface+".accept_ra") {
		_ = exec.Command("sysctl", "-w", "net.ipv6.conf."+iface+".accept_ra=2").Run()
		fixes = append(fixes, iface+" accept_ra=2")
	}
	netoptAutoMu.Lock()
	netoptAutoState.LastRun = time.Now().Format("2006-01-02 15:04:05")
	if len(fixes) > 0 {
		netoptAutoState.FixedCount += len(fixes)
		netoptAutoState.LastFixes = strings.Join(fixes, ", ")
	}
	netoptAutoMu.Unlock()
	return fixes
}

func startNetOptAutoHealLoop() {
	loadNetOptAutoState()
	go func() {
		// 启动后 15 秒执行首次静默自检，之后每 5 分钟巡检一次
		time.Sleep(15 * time.Second)
		for {
			netoptAutoMu.Lock()
			enabled := netoptAutoState.Enabled
			iv := netoptAutoState.IntervalM
			netoptAutoMu.Unlock()
			if enabled {
				runNetOptAutoHealOnce()
			}
			if iv < 1 {
				iv = 5
			}
			time.Sleep(time.Duration(iv) * time.Minute)
		}
	}()
}

func handleNetOptAutoHeal(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	var req struct {
		Enabled *bool `json:"enabled"`
		RunNow  bool  `json:"run_now"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.Enabled != nil {
		netoptAutoMu.Lock()
		netoptAutoState.Enabled = *req.Enabled
		netoptAutoMu.Unlock()
		saveNetOptAutoState()
	}
	var fixes []string
	if req.RunNow {
		fixes = runNetOptAutoHealOnce()
	}
	netoptAutoMu.Lock()
	snap := netoptAutoState
	netoptAutoMu.Unlock()
	writeJSON(w, 200, map[string]any{
		"ok":        true,
		"auto_heal": snap,
		"fixes":     fixes,
		"message":   "自动化数据面自愈守护状态已更新",
	})
}
