package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

var ecmpStatePath = flag.String("ecmp-state", "/etc/mihomo/ecmp-state.json", "ECMP fast-path tunnels state file path")

type ECMPItem struct {
	ID            string         `json:"id"`
	Name          string         `json:"name"`        // Mihomo node name, e.g. "⚡ JP-ECMP-快路"
	SourceNode    string         `json:"source_node"` // Source subscription node name, e.g. "JP-VLESS-Vision"
	Group         string         `json:"group"`       // Target region group, e.g. "🇯🇵 日本节点"
	TargetHost    string         `json:"target_host"` // Upstream host or IP, e.g. "198.51.100.1" or "node.example.com"
	TargetPort    int            `json:"target_port"` // Upstream port, e.g. 55558
	LocalPort     int            `json:"local_port"`  // Local loopback listen port, e.g. 55588
	RaceCount     int            `json:"race_count"`  // Concurrent TCP legs (1-8, default 2)
	FastMs        int            `json:"fast_ms"`     // RTT threshold counted as fast path (ms)
	BindIP        string         `json:"bind_ip"`     // Source IPv4 to bind (bypass utun), auto-detected if empty
	Enabled       bool           `json:"enabled"`
	ProxyTemplate map[string]any `json:"proxy_template,omitempty"` // Cloned Clash proxy fields (server/port overridden to 127.0.0.1:local_port)
}

type ECMPState struct {
	Items []ECMPItem `json:"items"`
}

type ECMPEvent struct {
	TS    int64  `json:"ts"`
	Level string `json:"level"` // "info" | "warn" | "ok"
	Msg   string `json:"msg"`
}

type ECMPStats struct {
	Running     bool        `json:"running"`
	StartedAt   int64       `json:"started_at,omitempty"`
	LastError   string      `json:"last_error,omitempty"`
	LastErrorAt int64       `json:"last_error_at,omitempty"`
	ConsecOK    int         `json:"consec_ok"`
	Events      []ECMPEvent `json:"events,omitempty"`
	TotalDials  int64       `json:"total_dials"`
	FastHits    int64       `json:"fast_hits"`
	FastHitRate float64     `json:"fast_hit_rate_pct"`
	FailedDials int64       `json:"failed_dials"`
	FailRate    float64     `json:"fail_rate_pct"`
	ActiveConns int64       `json:"active_conns"`
	AvgRTTMs    float64     `json:"avg_rtt_ms"`
	MinRTTMs    float64     `json:"min_rtt_ms"`
	MaxRTTMs    float64     `json:"max_rtt_ms"`
	RecentRTTMs []float64   `json:"recent_rtt_ms"`
}

type ECMPProbeResult struct {
	Node              string    `json:"node"`
	Type              string    `json:"type"`
	Group             string    `json:"group"`
	Server            string    `json:"server"`
	ResolvedIP        string    `json:"resolved_ip,omitempty"`
	Port              int       `json:"port"`
	Rounds            int       `json:"rounds"`
	OKCount           int       `json:"ok_count"`
	MinMs             float64   `json:"min_ms"`
	AvgMs             float64   `json:"avg_ms"`
	MaxMs             float64   `json:"max_ms"`
	SpreadMs          float64   `json:"spread_ms"`
	SlowCount         int       `json:"slow_count"`
	RecommendedFastMs int       `json:"recommended_fast_ms"`
	Verdict           string    `json:"verdict"` // "strong" | "medium" | "jitter" | "steady" | "failed"
	VerdictText       string    `json:"verdict_text"`
	RouteChecked      bool      `json:"route_checked,omitempty"`
	RouteDiffHops     int       `json:"route_diff_hops,omitempty"`
	FirstDivHop       string    `json:"first_div_hop,omitempty"`
	Samples           []float64 `json:"samples"`
	AlreadyEnabled    bool      `json:"already_enabled"`
}

type ecmpCandidateNode struct {
	Name   string         `json:"name"`
	Type   string         `json:"type"`
	Server string         `json:"server"`
	Port   int            `json:"port"`
	Group  string         `json:"group"`
	Raw    map[string]any `json:"-"`
}

type ecmpRuntime struct {
	item      ECMPItem
	ln        net.Listener
	cancel    context.CancelFunc
	startedAt int64

	totalDials  atomic.Int64
	fastHits    atomic.Int64
	failedDials atomic.Int64
	activeConns atomic.Int64

	mu          sync.Mutex
	recent      []float64
	lastErr     string
	lastErrAt   int64
	consecOK    int
	inFailState bool
	events      []ECMPEvent
}

func formatECMPErrorZH(err error) string {
	if err == nil {
		return ""
	}
	s := err.Error()
	low := strings.ToLower(s)
	switch {
	case strings.Contains(low, "i/o timeout"), strings.Contains(low, "deadline exceeded"):
		return "连接目标超时（网络抖动或丢包）"
	case strings.Contains(low, "connection refused"):
		return "目标端口拒绝连接（服务未监听或防火墙拦截）"
	case strings.Contains(low, "network is unreachable"):
		return "网络不可达（路由异常或出口断线）"
	case strings.Contains(low, "no route to host"):
		return "无可用路由到达目标主机"
	case strings.Contains(low, "connection reset"):
		return "连接被对端重置（RST）"
	case strings.Contains(low, "all ecmp race dial legs failed"):
		return "并发竞速全部探测路均连接失败"
	default:
		return "连接失败：" + s
	}
}

func (r *ecmpRuntime) addEventLocked(level, msg string) {
	ev := ECMPEvent{
		TS:    time.Now().Unix(),
		Level: level,
		Msg:   msg,
	}
	if len(r.events) >= 30 {
		r.events = append(r.events[1:], ev)
	} else {
		r.events = append(r.events, ev)
	}
}

func (r *ecmpRuntime) recordSuccess(rtt time.Duration) {
	r.totalDials.Add(1)
	if rtt <= time.Duration(r.item.FastMs)*time.Millisecond {
		r.fastHits.Add(1)
	}
	ms := float64(rtt.Microseconds()) / 1000.0
	var recoverMsg string
	r.mu.Lock()
	if len(r.recent) >= 24 {
		r.recent = append(r.recent[1:], ms)
	} else {
		r.recent = append(r.recent, ms)
	}
	r.consecOK++
	if r.inFailState && r.consecOK >= 5 {
		r.inFailState = false
		recoverMsg = fmt.Sprintf("通道已恢复正常（连续成功 %d 次，当前握手 %.1fms）", r.consecOK, ms)
		r.addEventLocked("ok", recoverMsg)
	}
	r.mu.Unlock()
	if recoverMsg != "" {
		log.Printf("[ECMP] %s %s", r.item.Name, recoverMsg)
	}
}

func (r *ecmpRuntime) recordFailure(err error) {
	r.totalDials.Add(1)
	r.failedDials.Add(1)
	if err != nil {
		msg := formatECMPErrorZH(err)
		now := time.Now().Unix()
		r.mu.Lock()
		r.lastErr = msg
		r.lastErrAt = now
		r.consecOK = 0
		r.inFailState = true
		r.addEventLocked("warn", fmt.Sprintf("拨号失败：%s（原始：%s）", msg, err.Error()))
		r.mu.Unlock()
		log.Printf("[ECMP] %s 拨号失败：%s（原始：%v）", r.item.Name, msg, err)
	}
}

func (r *ecmpRuntime) snapshot() ECMPStats {
	total := r.totalDials.Load()
	fast := r.fastHits.Load()
	failed := r.failedDials.Load()
	okTotal := total - failed
	var rate float64
	if okTotal > 0 {
		rate = float64(fast) * 100.0 / float64(okTotal)
	}
	r.mu.Lock()
	cp := make([]float64, len(r.recent))
	copy(cp, r.recent)
	evCopy := make([]ECMPEvent, len(r.events))
	copy(evCopy, r.events)
	lastErr := r.lastErr
	lastErrAt := r.lastErrAt
	consecOK := r.consecOK
	running := r.ln != nil
	r.mu.Unlock()

	var sum, minV, maxV float64
	if len(cp) > 0 {
		minV, maxV = cp[0], cp[0]
		for _, v := range cp {
			sum += v
			if v < minV {
				minV = v
			}
			if v > maxV {
				maxV = v
			}
		}
		sum /= float64(len(cp))
	}
	// 最新的事件排前面方便查阅
	for i, j := 0, len(evCopy)-1; i < j; i, j = i+1, j-1 {
		evCopy[i], evCopy[j] = evCopy[j], evCopy[i]
	}
	var failRate float64
	if total > 0 {
		failRate = float64(failed) * 100.0 / float64(total)
	}
	return ECMPStats{
		Running:     running,
		StartedAt:   r.startedAt,
		LastError:   lastErr,
		LastErrorAt: lastErrAt,
		ConsecOK:    consecOK,
		Events:      evCopy,
		TotalDials:  total,
		FastHits:    fast,
		FastHitRate: math.Round(rate*100) / 100,
		FailedDials: failed,
		FailRate:    math.Round(failRate*100) / 100,
		ActiveConns: r.activeConns.Load(),
		AvgRTTMs:    math.Round(sum*100) / 100,
		MinRTTMs:    math.Round(minV*100) / 100,
		MaxRTTMs:    math.Round(maxV*100) / 100,
		RecentRTTMs: cp,
	}
}

var (
	ecmpMu       sync.Mutex
	ecmpRuntimes = map[string]*ecmpRuntime{}
)

func detectPrimaryIPv4() string {
	iface := detectPrimaryIface()
	if nic, err := net.InterfaceByName(iface); err == nil {
		if addrs, err := nic.Addrs(); err == nil {
			for _, a := range addrs {
				if ipNet, ok := a.(*net.IPNet); ok {
					if v4 := ipNet.IP.To4(); v4 != nil && !v4.IsLoopback() {
						return v4.String()
					}
				}
			}
		}
	}
	return ""
}

func loadECMPState() ECMPState {
	if b, err := os.ReadFile(*ecmpStatePath); err == nil {
		var st ECMPState
		if json.Unmarshal(b, &st) == nil {
			if st.Items == nil {
				st.Items = []ECMPItem{}
			}
			return st
		}
	}
	return ECMPState{Items: []ECMPItem{}}
}

func saveECMPStateFile(st ECMPState) error {
	if err := os.MkdirAll(filepath.Dir(*ecmpStatePath), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(*ecmpStatePath, b, 0o600)
}

type ecmpDialRes struct {
	conn net.Conn
	rtt  time.Duration
	err  error
}

func ecmpRaceDial(ctx context.Context, target, bindIP string, raceCount int, timeout time.Duration) (net.Conn, time.Duration, error) {
	if raceCount < 1 {
		raceCount = 1
	}
	if raceCount > 8 {
		raceCount = 8
	}
	dialCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var localAddr net.Addr
	if ip := net.ParseIP(strings.TrimSpace(bindIP)); ip != nil {
		localAddr = &net.TCPAddr{IP: ip, Port: 0}
	}

	resCh := make(chan ecmpDialRes, raceCount)
	var won atomic.Bool
	for i := 0; i < raceCount; i++ {
		legIdx := i
		go func() {
			// Mild stagger (18ms per extra leg) avoids simultaneous SYN burst and skips extra SYN if leg 0 already won
			if legIdx > 0 {
				t := time.NewTimer(time.Duration(legIdx) * 18 * time.Millisecond)
				select {
				case <-dialCtx.Done():
					t.Stop()
					resCh <- ecmpDialRes{err: context.Canceled}
					return
				case <-t.C:
				}
			}
			d := net.Dialer{Timeout: timeout, KeepAlive: 30 * time.Second, LocalAddr: localAddr}
			t0 := time.Now()
			c, err := d.DialContext(dialCtx, "tcp4", target)
			rtt := time.Since(t0)
			if err != nil {
				resCh <- ecmpDialRes{err: err}
				return
			}
			if !won.CompareAndSwap(false, true) {
				// Graceful FIN close (do NOT use SetLinger(0) RST to avoid firewall/QoS anomaly)
				_ = c.Close()
				resCh <- ecmpDialRes{err: context.Canceled}
				return
			}
			cancel()
			if kRTT, ok := readTCPMinRTT(c); ok {
				rtt = kRTT
			}
			resCh <- ecmpDialRes{conn: c, rtt: rtt}
		}()
	}
	var lastErr error
	for i := 0; i < raceCount; i++ {
		r := <-resCh
		if r.conn != nil {
			if tc, ok := r.conn.(*net.TCPConn); ok {
				_ = tc.SetNoDelay(true)
			}
			return r.conn, r.rtt, nil
		}
		if r.err != nil && !errors.Is(r.err, context.Canceled) {
			lastErr = r.err
		}
	}
	if lastErr == nil {
		lastErr = errors.New("all ECMP race dial legs failed")
	}
	return nil, 0, lastErr
}

func isLocalIPv4Assigned(ipStr string) bool {
	ip := net.ParseIP(strings.TrimSpace(ipStr))
	if ip == nil || ip.To4() == nil || ip.IsLoopback() || ip.IsUnspecified() {
		return false
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return true
	}
	for _, a := range addrs {
		if in, ok := a.(*net.IPNet); ok && in.IP != nil && in.IP.Equal(ip) {
			return true
		}
	}
	return false
}

func resolveECMPBindIP(configured string) string {
	s := strings.TrimSpace(configured)
	if isLocalIPv4Assigned(s) {
		return s
	}
	if auto := detectPrimaryIPv4(); isLocalIPv4Assigned(auto) {
		return auto
	}
	return ""
}

func startECMPRuntime(it ECMPItem) (*ecmpRuntime, error) {
	addr := fmt.Sprintf("127.0.0.1:%d", it.LocalPort)
	ln, err := net.Listen("tcp4", addr)
	if err != nil {
		return nil, fmt.Errorf("监听 %s 失败: %w", addr, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	rt := &ecmpRuntime{
		item:      it,
		ln:        ln,
		cancel:    cancel,
		startedAt: time.Now().Unix(),
		recent:    make([]float64, 0, 24),
		events:    make([]ECMPEvent, 0, 30),
	}
	target := net.JoinHostPort(it.TargetHost, strconv.Itoa(it.TargetPort))
	race := it.RaceCount
	if race < 1 {
		race = 2
	}
	if race > 8 {
		race = 8
	}
	rt.addEventLocked("info", fmt.Sprintf("通道已启动：本地 %s → 目标 %s（%d 路并发，快路阈值 ≤%dms）", addr, target, race, it.FastMs))
	go func() {
		defer ln.Close()
		for {
			c, err := ln.Accept()
			if err != nil {
				select {
				case <-ctx.Done():
					return
				default:
					continue
				}
			}
			go func(client net.Conn) {
				defer client.Close()
				if tc, ok := client.(*net.TCPConn); ok {
					_ = tc.SetNoDelay(true)
					_ = tc.SetKeepAlive(true)
					_ = tc.SetKeepAlivePeriod(30 * time.Second)
				}
				// Dynamically resolve bindIP on dial so DHCP delay or IP changes never cause utun self-loop
				bindIP := resolveECMPBindIP(it.BindIP)
				if bindIP == "" {
					if _, ierr := net.InterfaceByName("utun"); ierr == nil {
						rt.recordFailure(fmt.Errorf("物理出口 IPv4 尚未就绪，已拒绝无绑定拨号以防 utun 自环"))
						return
					}
				}
				up, rtt, derr := ecmpRaceDial(ctx, target, bindIP, race, 3*time.Second)
				if derr != nil {
					rt.recordFailure(derr)
					return
				}
				defer up.Close()
				if utc, ok := up.(*net.TCPConn); ok {
					_ = utc.SetKeepAlive(true)
					_ = utc.SetKeepAlivePeriod(30 * time.Second)
				}
				rt.recordSuccess(rtt)
				rt.activeConns.Add(1)
				defer rt.activeConns.Add(-1)

				var wg sync.WaitGroup
				wg.Add(2)
				copyHalf := func(dst, src net.Conn) {
					defer wg.Done()
					_, _ = io.Copy(dst, src)
					if tc, ok := dst.(*net.TCPConn); ok {
						_ = tc.CloseWrite()
					}
					_ = dst.SetReadDeadline(time.Now().Add(30 * time.Second))
				}
				go copyHalf(client, up)
				go copyHalf(up, client)
				wg.Wait()
			}(c)
		}
	}()
	initBindIP := resolveECMPBindIP(it.BindIP)
	if initBindIP == "" {
		initBindIP = "auto"
	}
	log.Printf("[ECMP] 通道 %s 已启动：%s -> %s（并发=%d 路，快路<=%dms，绑定=%s）", it.Name, addr, target, race, it.FastMs, initBindIP)
	return rt, nil
}

func stopECMPRuntime(rt *ecmpRuntime) {
	if rt == nil {
		return
	}
	if rt.cancel != nil {
		rt.cancel()
	}
	rt.mu.Lock()
	if rt.ln != nil {
		_ = rt.ln.Close()
		rt.ln = nil
	}
	rt.mu.Unlock()
}

const ecmpDaemonStatsFile = "/run/mam-ecmp-stats.json"

func isECMPDaemonExternal() bool {
	if os.Getenv("MAM_ECMP_DAEMON") == "1" {
		return false
	}
	out, err := exec.Command("systemctl", "is-active", "mam-ecmp.service").Output()
	return err == nil && strings.TrimSpace(string(out)) == "active"
}

func signalExternalECMPDaemon() {
	_ = exec.Command("systemctl", "kill", "-s", "HUP", "mam-ecmp.service").Run()
}

func readExternalECMPStats() map[string]ECMPStats {
	raw, err := os.ReadFile(ecmpDaemonStatsFile)
	if err != nil {
		return nil
	}
	var m map[string]ECMPStats
	if json.Unmarshal(raw, &m) != nil {
		return nil
	}
	return m
}

func writeDaemonECMPStats() {
	ecmpMu.Lock()
	snap := make(map[string]ECMPStats, len(ecmpRuntimes))
	for id, rt := range ecmpRuntimes {
		snap[id] = rt.snapshot()
	}
	ecmpMu.Unlock()
	if b, err := json.Marshal(snap); err == nil {
		tmp := ecmpDaemonStatsFile + ".tmp"
		if os.WriteFile(tmp, b, 0o644) == nil {
			_ = os.Rename(tmp, ecmpDaemonStatsFile)
		}
	}
}

func syncECMPRuntimes(st ECMPState) {
	if isECMPDaemonExternal() {
		signalExternalECMPDaemon()
		return
	}
	ecmpMu.Lock()
	defer ecmpMu.Unlock()

	want := map[string]ECMPItem{}
	for _, it := range st.Items {
		if it.Enabled && it.LocalPort > 0 && it.TargetHost != "" && it.TargetPort > 0 {
			want[it.ID] = it
		}
	}
	// Stop removed or changed runtimes
	for id, rt := range ecmpRuntimes {
		it, ok := want[id]
		if !ok || rt.item.LocalPort != it.LocalPort || rt.item.TargetHost != it.TargetHost ||
			rt.item.TargetPort != it.TargetPort || rt.item.RaceCount != it.RaceCount ||
			rt.item.FastMs != it.FastMs || rt.item.BindIP != it.BindIP {
			stopECMPRuntime(rt)
			delete(ecmpRuntimes, id)
		}
	}
	// Start missing runtimes
	for id, it := range want {
		if _, ok := ecmpRuntimes[id]; ok {
			continue
		}
		rt, err := startECMPRuntime(it)
		if err != nil {
			log.Printf("[ECMP] start %s failed: %v", it.Name, err)
			ecmpRuntimes[id] = &ecmpRuntime{item: it, lastErr: err.Error()}
			continue
		}
		ecmpRuntimes[id] = rt
	}
}

func initECMPManager() {
	if isECMPDaemonExternal() {
		log.Printf("[ECMP] external mam-ecmp.service is active; panel delegates ECMP listeners")
		return
	}
	st := loadECMPState()
	syncECMPRuntimes(st)
}

func runECMPDaemonMode() {
	_ = os.Setenv("MAM_ECMP_DAEMON", "1")
	log.Printf("[ECMP-Daemon] starting standalone ECMP relay daemon")
	st := loadECMPState()
	syncECMPRuntimes(st)
	writeDaemonECMPStats()

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, syscall.SIGHUP, syscall.SIGTERM, syscall.SIGINT)
	ticker := time.NewTicker(4 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			writeDaemonECMPStats()
		case sig := <-sigCh:
			if sig == syscall.SIGHUP {
				log.Printf("[ECMP-Daemon] SIGHUP received, reloading ECMP listeners")
				syncECMPRuntimes(loadECMPState())
				writeDaemonECMPStats()
				continue
			}
			log.Printf("[ECMP-Daemon] shutting down on %v", sig)
			syncECMPRuntimes(ECMPState{})
			_ = os.Remove(ecmpDaemonStatsFile)
			return
		}
	}
}

func inferRegionGroup(nodeName string) string {
	u := strings.ToUpper(nodeName)
	switch {
	case strings.Contains(u, "JP") || strings.Contains(nodeName, "日本") || strings.Contains(nodeName, "东京") || strings.Contains(nodeName, "大阪"):
		return "🇯🇵 日本节点"
	case strings.Contains(u, "HK") || strings.Contains(nodeName, "香港") || strings.Contains(nodeName, "港"):
		return "🇭🇰 香港节点"
	case strings.Contains(u, "SG") || strings.Contains(nodeName, "新加坡") || strings.Contains(nodeName, "狮城"):
		return "🇸🇬 新加坡节点"
	case strings.Contains(u, "TW") || strings.Contains(nodeName, "台湾") || strings.Contains(nodeName, "台"):
		return "🇹🇼 台湾节点"
	case strings.Contains(u, "US") || strings.Contains(nodeName, "美国") || strings.Contains(nodeName, "美"):
		return "🇺🇸 美国节点"
	default:
		return "🇯🇵 日本节点"
	}
}

func discoverProviderNodes() []ecmpCandidateNode {
	dir := filepath.Join(filepath.Dir(*mihomoCfgPath), "providers")
	files, _ := filepath.Glob(filepath.Join(dir, "*.yaml"))
	var out []ecmpCandidateNode
	seen := map[string]bool{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			t := strings.TrimSpace(line)
			if !strings.HasPrefix(t, "- {") {
				continue
			}
			jsonStr := strings.TrimSpace(strings.TrimPrefix(t, "-"))
			var m map[string]any
			if json.Unmarshal([]byte(jsonStr), &m) != nil {
				continue
			}
			name, _ := m["name"].(string)
			proto, _ := m["type"].(string)
			server, _ := m["server"].(string)
			portF, _ := m["port"].(float64)
			port := int(portF)
			if name == "" || server == "" || port <= 0 || seen[name] {
				continue
			}
			pLower := strings.ToLower(proto)
			if pLower != "vless" && pLower != "trojan" && pLower != "vmess" && pLower != "ss" && pLower != "shadowsocks" {
				continue
			}
			seen[name] = true
			out = append(out, ecmpCandidateNode{
				Name:   name,
				Type:   proto,
				Server: server,
				Port:   port,
				Group:  inferRegionGroup(name),
				Raw:    m,
			})
		}
	}
	return out
}

func isFakeIPv4(ip net.IP) bool {
	v4 := ip.To4()
	return v4 != nil && v4[0] == 198 && (v4[1] == 18 || v4[1] == 19)
}

func resolveIPv4ViaDoH(host string) string {
	client := &http.Client{Timeout: 2500 * time.Millisecond}
	endpoints := []string{
		"https://223.5.5.5/resolve?name=" + url.QueryEscape(host) + "&type=1",
		"https://1.12.12.12/resolve?name=" + url.QueryEscape(host) + "&type=1",
	}
	for _, ep := range endpoints {
		req, err := http.NewRequest("GET", ep, nil)
		if err != nil {
			continue
		}
		req.Header.Set("Accept", "application/dns-json")
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		var body struct {
			Answer []struct {
				Type int    `json:"type"`
				Data string `json:"data"`
			} `json:"Answer"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 16384)).Decode(&body)
		resp.Body.Close()
		for _, ans := range body.Answer {
			if ans.Type == 1 {
				if ip := net.ParseIP(strings.TrimSpace(ans.Data)); ip != nil {
					if v4 := ip.To4(); v4 != nil && !isFakeIPv4(v4) {
						return v4.String()
					}
				}
			}
		}
	}
	return ""
}

func resolveIPv4Host(host string) string {
	if ip := net.ParseIP(host); ip != nil {
		if v4 := ip.To4(); v4 != nil && !isFakeIPv4(v4) {
			return v4.String()
		}
		return ""
	}
	// 1. 优先走直连 IP 的 DoH JSON（223.5.5.5 / 1.12.12.12），彻底免疫 Mihomo TUN 对 UDP/53 的 Fake-IP 劫持
	if ip4 := resolveIPv4ViaDoH(host); ip4 != "" {
		return ip4
	}
	// 2. 回退直连公共 UDP DNS，过滤 Fake-IP 段
	for _, dnsServer := range []string{"223.5.5.5:53", "119.29.29.29:53", "8.8.8.8:53"} {
		resolver := &net.Resolver{
			PreferGo: true,
			Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
				d := net.Dialer{Timeout: 1500 * time.Millisecond}
				return d.DialContext(ctx, "udp", dnsServer)
			},
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		ips, err := resolver.LookupIP(ctx, "ip4", host)
		cancel()
		if err == nil {
			for _, ip := range ips {
				if v4 := ip.To4(); v4 != nil && !isFakeIPv4(v4) {
					return v4.String()
				}
			}
		}
	}
	// 3. 兜底尝试系统解析（仍严格剔除 Fake-IP 段）
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip4", host)
	if err != nil {
		return ""
	}
	for _, ip := range ips {
		if v4 := ip.To4(); v4 != nil && !isFakeIPv4(v4) {
			return v4.String()
		}
	}
	return ""
}

func probeNodeECMP(node ecmpCandidateNode, bindIP string, rounds int) ECMPProbeResult {
	if rounds < 4 {
		rounds = 8
	}
	if rounds > 16 {
		rounds = 16
	}
	res := ECMPProbeResult{
		Node:    node.Name,
		Type:    node.Type,
		Group:   node.Group,
		Server:  node.Server,
		Port:    node.Port,
		Rounds:  rounds,
		Samples: make([]float64, 0, rounds),
	}
	ip4 := resolveIPv4Host(node.Server)
	if ip4 == "" {
		res.Verdict = "failed"
		res.VerdictText = "仅 IPv6 或域名解析失败（ECMP 仅支持 IPv4）"
		return res
	}
	res.ResolvedIP = ip4
	target := net.JoinHostPort(ip4, strconv.Itoa(node.Port))

	var localAddr net.Addr
	if ip := net.ParseIP(strings.TrimSpace(bindIP)); ip != nil {
		localAddr = &net.TCPAddr{IP: ip, Port: 0}
	}

	type okSample struct {
		rtt   float64
		sport int
	}
	var okVals []float64
	var okSamples []okSample
	for i := 0; i < rounds; i++ {
		d := net.Dialer{Timeout: 1500 * time.Millisecond, LocalAddr: localAddr}
		t0 := time.Now()
		c, err := d.Dial("tcp4", target)
		rtt := float64(time.Since(t0).Microseconds()) / 1000.0
		if err != nil {
			res.Samples = append(res.Samples, -1)
			continue
		}
		if kRTT, ok := readTCPMinRTT(c); ok {
			rtt = float64(kRTT.Microseconds()) / 1000.0
		}
		sport := 0
		if ta, ok := c.LocalAddr().(*net.TCPAddr); ok {
			sport = ta.Port
		}
		if tc, ok := c.(*net.TCPConn); ok {
			_ = tc.SetLinger(0)
		}
		_ = c.Close()
		rtt = math.Round(rtt*10) / 10
		res.Samples = append(res.Samples, rtt)
		okVals = append(okVals, rtt)
		okSamples = append(okSamples, okSample{rtt: rtt, sport: sport})
	}
	res.OKCount = len(okVals)
	if len(okVals) == 0 {
		res.Verdict = "failed"
		res.VerdictText = "探测超时（不可达）"
		return res
	}
	analyzeECMPRTTSamples(okVals, &res)

	// Stage 2: automatic traceroute divergence verification for bimodal ECMP candidates
	if (res.Verdict == "strong" || res.Verdict == "medium") && !strings.Contains(res.VerdictText, "丢包重传") {
		fastRTT, slowRTT := math.MaxFloat64, -1.0
		fastSport, slowSport := 0, 0
		for _, s := range okSamples {
			if s.rtt >= res.MinMs+800.0 || s.sport <= 0 {
				continue
			}
			if s.rtt < fastRTT {
				fastRTT = s.rtt
				fastSport = s.sport
			}
			if s.rtt > slowRTT {
				slowRTT = s.rtt
				slowSport = s.sport
			}
		}
		if fastSport > 0 && slowSport > 0 && fastSport != slowSport {
			verifyECMPRouteDivergence(ip4, node.Port, fastSport, slowSport, bindIP, &res)
		}
	}
	return res
}

func compareECMPHops(fastHops, slowHops []ECMPTraceHop) (diffHops, visibleCompared int, firstDiv string) {
	fMap := make(map[int]string, len(fastHops))
	sMap := make(map[int]string, len(slowHops))
	maxHop := 0
	for _, h := range fastHops {
		fMap[h.Hop] = h.IP
		if h.Hop > maxHop {
			maxHop = h.Hop
		}
	}
	for _, h := range slowHops {
		sMap[h.Hop] = h.IP
		if h.Hop > maxHop {
			maxHop = h.Hop
		}
	}
	for hop := 1; hop <= maxHop; hop++ {
		fip := fMap[hop]
		sip := sMap[hop]
		if fip == "" || fip == "*" || sip == "" || sip == "*" {
			continue
		}
		visibleCompared++
		if fip != sip {
			diffHops++
			if firstDiv == "" {
				firstDiv = fmt.Sprintf("第%d跳 %s ≠ %s", hop, fip, sip)
			}
		}
	}
	return diffHops, visibleCompared, firstDiv
}

func applyRouteVerificationToProbe(res *ECMPProbeResult, diffHops, visibleCompared int, firstDiv string) {
	res.RouteChecked = true
	res.RouteDiffHops = diffHops
	res.FirstDivHop = firstDiv
	if diffHops >= 1 {
		res.VerdictText = fmt.Sprintf("%s · 已实锤路由分叉（%d处，%s）", res.VerdictText, diffHops, firstDiv)
		return
	}
	if visibleCompared >= 3 {
		// Both fast and slow source ports traversed the exact same visible hops -> same-path jitter, not ECMP
		res.Verdict = "jitter"
		res.VerdictText = fmt.Sprintf("同路延迟波动（已复核 %d 跳路由完全一致、无 ECMP 分叉，落差 %.1fms）", visibleCompared, res.SpreadMs)
	}
}

func verifyECMPRouteDivergence(ip4 string, port, fastSport, slowSport int, bindIP string, res *ECMPProbeResult) {
	var fastHops, slowHops []ECMPTraceHop
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		fastHops = runTCPTraceroute(ip4, port, fastSport, bindIP)
	}()
	go func() {
		defer wg.Done()
		slowHops = runTCPTraceroute(ip4, port, slowSport, bindIP)
	}()
	wg.Wait()
	diffHops, visibleCompared, firstDiv := compareECMPHops(fastHops, slowHops)
	applyRouteVerificationToProbe(res, diffHops, visibleCompared, firstDiv)
}

// analyzeECMPRTTSamples uses outlier filtering (TCP SYN retransmit >= +800ms)
// and 1D maximum-gap bimodal clustering to distinguish genuine dual-path ECMP
// from continuous network jitter or single-packet retransmit spikes.
func analyzeECMPRTTSamples(okVals []float64, res *ECMPProbeResult) {
	sorted := make([]float64, len(okVals))
	copy(sorted, okVals)
	sort.Float64s(sorted)

	n := len(sorted)
	minV, maxV := sorted[0], sorted[n-1]
	sumAll := 0.0
	for _, v := range sorted {
		sumAll += v
	}
	res.MinMs = math.Round(minV*10) / 10
	res.MaxMs = math.Round(maxV*10) / 10
	res.AvgMs = math.Round((sumAll/float64(n))*10) / 10

	// Step 1: filter TCP SYN retransmit outliers (>= min + 800ms, e.g. Linux 1s RTO)
	clean := make([]float64, 0, n)
	retransCnt := 0
	for _, v := range sorted {
		if v >= minV+800.0 {
			retransCnt++
			continue
		}
		clean = append(clean, v)
	}
	if len(clean) == 0 {
		clean = sorted
	}

	cMin, cMax := clean[0], clean[len(clean)-1]
	cleanSpread := math.Round((cMax-cMin)*10) / 10
	res.SpreadMs = cleanSpread

	// Step 2: 1D bimodal maximum-gap split (each cluster >= 2 samples to ignore single spikes)
	bestSplit := -1
	maxGap := 0.0
	if len(clean) >= 4 {
		for k := 2; k <= len(clean)-2; k++ {
			gap := clean[k] - clean[k-1]
			if gap > maxGap {
				maxGap = gap
				bestSplit = k
			}
		}
	}

	var fastMean, slowMean, fastSpread, slowSpread, clusterDiff, sepRatio float64
	fastCnt, slowCnt := len(clean), 0
	if bestSplit > 0 {
		fastCnt = bestSplit
		slowCnt = len(clean) - bestSplit
		fSum, sSum := 0.0, 0.0
		for _, v := range clean[:bestSplit] {
			fSum += v
		}
		for _, v := range clean[bestSplit:] {
			sSum += v
		}
		fastMean = fSum / float64(fastCnt)
		slowMean = sSum / float64(slowCnt)
		fastSpread = clean[bestSplit-1] - clean[0]
		slowSpread = clean[len(clean)-1] - clean[bestSplit]
		clusterDiff = slowMean - fastMean
		intraSpread := math.Max(math.Max(fastSpread, slowSpread), 2.0)
		sepRatio = maxGap / intraSpread
	}

	// Step 3: classify with strict bimodal separation criteria
	relGain := 0.0
	if fastMean > 0 {
		relGain = clusterDiff / fastMean
	}

	switch {
	case bestSplit > 0 && clusterDiff >= 10.0 && relGain >= 0.06 && maxGap >= 7.0 && sepRatio >= 1.2:
		// Genuine bimodal ECMP: two tight clusters separated by a clear vacuum gap
		res.SpreadMs = math.Round(clusterDiff*10) / 10
		res.SlowCount = slowCnt + retransCnt
		res.RecommendedFastMs = int(math.Round((clean[bestSplit-1] + clean[bestSplit]) / 2.0))
		res.Verdict = "strong"
		res.VerdictText = fmt.Sprintf("实锤双路 ECMP（快 %.1fms vs 慢 %.1fms · 断层 %.1fms · %d/%d 次踩慢路）",
			fastMean, slowMean, maxGap, res.SlowCount, res.OKCount)

	case bestSplit > 0 && clusterDiff >= 6.0 && relGain >= 0.04 && maxGap >= 4.0 && sepRatio >= 0.85:
		// Mild bimodal split
		res.SpreadMs = math.Round(clusterDiff*10) / 10
		res.SlowCount = slowCnt + retransCnt
		res.RecommendedFastMs = int(math.Round((clean[bestSplit-1] + clean[bestSplit]) / 2.0))
		res.Verdict = "medium"
		res.VerdictText = fmt.Sprintf("轻度双路 ECMP（快 %.1fms vs 慢 %.1fms · 断层 %.1fms · %d/%d 次踩慢路）",
			fastMean, slowMean, maxGap, res.SlowCount, res.OKCount)

	case retransCnt > 0 && cleanSpread < 12.0:
		// Single path + occasional TCP SYN retransmit loss (NOT ECMP)
		res.SlowCount = retransCnt
		res.RecommendedFastMs = int(math.Ceil(cMax + 15.0))
		res.Verdict = "medium"
		res.VerdictText = fmt.Sprintf("单路偶发丢包重传（非 ECMP，%d/%d 次触发 1s 重传；正常延迟 %.1f~%.1fms，并发可防首包卡顿）",
			retransCnt, res.OKCount, cMin, cMax)

	case cleanSpread >= 10.0:
		// Continuous network jitter (unimodal spread, no clear two-path gap)
		res.RecommendedFastMs = int(math.Ceil(cMin + 6.0))
		for _, v := range clean {
			if v > float64(res.RecommendedFastMs) {
				res.SlowCount++
			}
		}
		res.Verdict = "jitter"
		if retransCnt > 0 {
			res.VerdictText = fmt.Sprintf("连续延迟抖动 + %d 次丢包重传（非双路 ECMP，无明显快慢断层，极差 %.1fms）", retransCnt, cleanSpread)
		} else {
			res.VerdictText = fmt.Sprintf("连续延迟抖动（非双路 ECMP，无明显快慢断层，波动 %.1f~%.1fms）", cMin, cMax)
		}

	default:
		res.RecommendedFastMs = int(math.Ceil(cMin + 6.0))
		res.Verdict = "steady"
		res.VerdictText = fmt.Sprintf("单路已稳（极差仅 %.1fms，无需折腾）", cleanSpread)
	}
}

func allocateECMPPort(st ECMPState) int {
	used := map[int]bool{}
	for _, it := range st.Items {
		used[it.LocalPort] = true
	}
	for p := 55588; p >= 55570; p-- {
		if !used[p] {
			return p
		}
	}
	for p := 55590; p <= 55650; p++ {
		if !used[p] {
			return p
		}
	}
	return 55588
}

func buildECMPProxiesYAML(st ECMPState) string {
	var enabled []ECMPItem
	for _, it := range st.Items {
		if it.Enabled && it.LocalPort > 0 && len(it.ProxyTemplate) > 0 {
			enabled = append(enabled, it)
		}
	}
	if len(enabled) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("proxies:\n")
	for _, it := range enabled {
		cp := make(map[string]any, len(it.ProxyTemplate)+4)
		for k, v := range it.ProxyTemplate {
			cp[k] = v
		}
		cp["name"] = it.Name
		cp["server"] = "127.0.0.1"
		cp["port"] = it.LocalPort
		raw, err := json.Marshal(cp)
		if err != nil {
			continue
		}
		b.WriteString("  - " + string(raw) + "\n")
	}
	return b.String()
}

const (
	ecmpManagedProxiesBegin = "# LDM-ECMP-PROXIES-BEGIN"
	ecmpManagedProxiesEnd   = "# LDM-ECMP-PROXIES-END"
)

func parseYAMLListItem(s string) string {
	return unquoteYAMLScalar(s)
}

func extractManagedECMPProxyNames(cfgText string) map[string]bool {
	names := map[string]bool{}
	b := strings.Index(cfgText, ecmpManagedProxiesBegin)
	if b < 0 {
		return names
	}
	rel := strings.Index(cfgText[b:], ecmpManagedProxiesEnd)
	if rel < 0 {
		return names
	}
	for _, line := range strings.Split(cfgText[b:b+rel], "\n") {
		t := strings.TrimSpace(line)
		if !strings.HasPrefix(t, "- ") {
			continue
		}
		var obj map[string]any
		if json.Unmarshal([]byte(strings.TrimSpace(strings.TrimPrefix(t, "- "))), &obj) != nil {
			continue
		}
		if n, ok := obj["name"].(string); ok && n != "" {
			names[n] = true
		}
	}
	return names
}

// mergeECMPGroupMembers 从现有成员中剔除托管 ECMP 名后追加本组 ECMP 名（去重保序）。
func mergeECMPGroupMembers(existing []string, managed map[string]bool, add []string) []string {
	var kept []string
	seen := map[string]bool{}
	for _, n := range existing {
		if n == "" || managed[n] || seen[n] {
			continue
		}
		seen[n] = true
		kept = append(kept, n)
	}
	for _, n := range add {
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		kept = append(kept, n)
	}
	return kept
}

// syncECMPGroupChunk 改写单个组 chunk 的 proxies: 成员（inline/block/跨行 flow/
// flow 条目均可，重复 proxies 键合并为一份），保留非 ECMP 成员。
func syncECMPGroupChunk(chunk []string, childInd int, managed map[string]bool, add []string) []string {
	_, nameLine, isFlow := groupChunkName(chunk, childInd)
	if isFlow {
		first := strings.TrimSpace(stripYAMLComment(chunk[0]))
		item := strings.TrimSpace(strings.TrimPrefix(first, "-"))
		inner, bracket, ok := flowInner(item)
		if !ok || bracket != '{' {
			return chunk
		}
		entries := flowMapEntries(inner)
		var existing []string
		hasProxies := false
		for _, e := range entries {
			if e[0] == "proxies" {
				hasProxies = true
				existing = append(existing, parseUseItems(e[1])...)
			}
		}
		kept := mergeECMPGroupMembers(existing, managed, add)
		if !hasProxies && len(kept) == 0 {
			return chunk
		}
		var parts []string
		inserted := false
		for _, e := range entries {
			if e[0] == "proxies" {
				if !inserted && len(kept) > 0 {
					parts = append(parts, "proxies: "+quoteYAMLList(kept))
					inserted = true
				}
				continue
			}
			parts = append(parts, e[0]+": "+e[1])
		}
		if !inserted && len(kept) > 0 {
			parts = append(parts, "proxies: "+quoteYAMLList(kept))
		}
		indent := chunk[0][:yamlLineIndent(chunk[0])]
		out := []string{indent + "- {" + strings.Join(parts, ", ") + "}"}
		return append(out, chunk[1:]...)
	}

	keyInd := groupKeyIndent(chunk, childInd)
	var existing []string
	hasProxies := false
	var keptLines []string
	insertAt := -1
	for i := 0; i < len(chunk); i++ {
		ln := chunk[i]
		trim := strings.TrimSpace(stripYAMLComment(ln))
		isProxies := false
		rest := ""
		if yamlLineIndent(ln) == keyInd {
			if k, r, ok := parseYAMLKeyAt(trim); ok && k == "proxies" {
				isProxies = true
				rest = r
			}
		}
		if isProxies {
			hasProxies = true
			if insertAt < 0 {
				insertAt = len(keptLines)
			}
			if rest == "" {
				for i+1 < len(chunk) {
					nt := strings.TrimSpace(stripYAMLComment(chunk[i+1]))
					if yamlLineIndent(chunk[i+1]) > keyInd && strings.HasPrefix(nt, "-") {
						if v := unquoteYAMLScalar(strings.TrimSpace(strings.TrimPrefix(nt, "-"))); v != "" {
							existing = append(existing, v)
						}
						i++
						continue
					}
					break
				}
			} else if strings.HasPrefix(rest, "[") && matchingFlowEnd(rest, 0) < 0 {
				joined := rest
				for i+1 < len(chunk) && matchingFlowEnd(joined, 0) < 0 {
					i++
					joined += "\n" + stripYAMLComment(chunk[i])
				}
				existing = append(existing, parseUseItems(joined)...)
			} else {
				existing = append(existing, parseUseItems(rest)...)
			}
			continue
		}
		keptLines = append(keptLines, ln)
		if i == nameLine && insertAt < 0 {
			insertAt = len(keptLines)
		}
	}
	kept := mergeECMPGroupMembers(existing, managed, add)
	if !hasProxies && len(kept) == 0 {
		return chunk
	}
	if len(kept) == 0 {
		// 成员删空：整行移除 proxies，避免空列表组（与旧行为一致）
		return keptLines
	}
	if insertAt < 0 {
		insertAt = len(keptLines)
	}
	pad := strings.Repeat(" ", keyInd)
	out := append([]string{}, keptLines[:insertAt]...)
	out = append(out, pad+"proxies: "+quoteYAMLList(kept))
	out = append(out, keptLines[insertAt:]...)
	return out
}

func syncECMPGroupsToMihomo(cfgText string, managed map[string]bool, byGroup map[string][]string) string {
	cfgText = strings.ReplaceAll(cfgText, "\r\n", "\n")
	lines := strings.Split(cfgText, "\n")
	gs, ge, rest := topLevelSectionRange(lines, "proxy-groups")
	if gs < 0 {
		return cfgText
	}
	if strings.HasPrefix(strings.TrimSpace(rest), "[") {
		joined, flowEnd := flowSectionText(lines, gs, ge, rest)
		inner, bracket, ok := flowInner(joined)
		if !ok || bracket != '[' {
			return cfgText
		}
		var out []string
		out = append(out, lines[:gs]...)
		out = append(out, "proxy-groups:")
		for _, item := range splitYAMLFlowItems(inner) {
			chunk := []string{"  - " + item}
			name, _, _ := groupChunkName(chunk, 2)
			out = append(out, syncECMPGroupChunk(chunk, 2, managed, byGroup[name])...)
		}
		out = append(out, lines[flowEnd:ge]...)
		out = append(out, lines[ge:]...)
		return strings.Join(out, "\n")
	}
	childInd := sectionChildIndent(lines, gs, ge)
	if childInd < 0 {
		return cfgText
	}
	starts := splitGroupChunks(lines, gs, ge, childInd)
	if len(starts) == 0 {
		return cfgText
	}
	var out []string
	out = append(out, lines[:starts[0]]...)
	for k, st := range starts {
		en := ge
		if k+1 < len(starts) {
			en = starts[k+1]
		}
		chunk := lines[st:en]
		name, _, _ := groupChunkName(chunk, childInd)
		out = append(out, syncECMPGroupChunk(chunk, childInd, managed, byGroup[name])...)
	}
	out = append(out, lines[ge:]...)
	return strings.Join(out, "\n")
}

func syncECMPToMihomoConfig(cfgText string, st ECMPState) string {
	cfgText = strings.ReplaceAll(cfgText, "\r\n", "\n")
	beginMark := ecmpManagedProxiesBegin
	endMark := ecmpManagedProxiesEnd
	managed := extractManagedECMPProxyNames(cfgText)
	for _, it := range st.Items {
		if it.Name != "" {
			managed[it.Name] = true
		}
	}

	// 1. Remove managed ECMP proxies block if present (never delete user-defined static proxies:)
	if bIdx := strings.Index(cfgText, beginMark); bIdx >= 0 {
		if eIdx := strings.Index(cfgText[bIdx:], endMark); eIdx >= 0 {
			after := bIdx + eIdx + len(endMark)
			if after < len(cfgText) && cfgText[after] == '\n' {
				after++
			}
			cfgText = cfgText[:bIdx] + cfgText[after:]
		}
	}

	// 2. Insert new managed ECMP proxies into the existing top-level proxies section
	//    (block / 引号键 / flow 非空 proxies: [{...}] 均可)，绝不另起重复 proxies: 键，
	//    也不删除用户静态节点。无 proxies 段时在 proxy-groups 前新建。
	block := buildECMPProxiesYAML(st)
	if block != "" {
		itemsOnly := strings.TrimPrefix(block, "proxies:\n")
		wrappedItems := beginMark + "\n" + strings.TrimSuffix(itemsOnly, "\n") + "\n" + endMark
		lines := strings.Split(cfgText, "\n")
		ps, pe, rest := topLevelSectionRange(lines, "proxies")
		var out []string
		switch {
		case ps >= 0 && strings.HasPrefix(strings.TrimSpace(rest), "["):
			// flow 非空/空：转 block，用户条目原文保留，托管条目追加其后
			joined, flowEnd := flowSectionText(lines, ps, pe, rest)
			inner, bracket, ok := flowInner(joined)
			if ok && bracket == '[' {
				out = append(out, lines[:ps]...)
				out = append(out, "proxies:")
				for _, item := range splitYAMLFlowItems(inner) {
					out = append(out, "  - "+item)
				}
				out = append(out, strings.Split(wrappedItems, "\n")...)
				out = append(out, lines[flowEnd:pe]...)
				out = append(out, lines[pe:]...)
				cfgText = strings.Join(out, "\n")
			}
		case ps >= 0:
			// block（含引号键）：托管条目插到段尾（尾部空行/注释归下一段）
			insertAt := pe
			for insertAt > ps+1 {
				t := strings.TrimSpace(lines[insertAt-1])
				if t == "" || strings.HasPrefix(t, "#") {
					insertAt--
					continue
				}
				break
			}
			out = append(out, lines[:insertAt]...)
			out = append(out, strings.Split(wrappedItems, "\n")...)
			out = append(out, lines[insertAt:]...)
			cfgText = strings.Join(out, "\n")
		default:
			wrapped := beginMark + "\n" + strings.TrimSuffix(block, "\n") + "\n" + endMark + "\n"
			gs, _, _ := topLevelSectionRange(lines, "proxy-groups")
			if gs >= 0 {
				out = append(out, lines[:gs]...)
				out = append(out, strings.Split(strings.TrimSuffix(wrapped, "\n"), "\n")...)
				out = append(out, lines[gs:]...)
				cfgText = strings.Join(out, "\n")
			} else {
				cfgText = strings.TrimRight(cfgText, "\n") + "\n" + wrapped
			}
		}
	}

	if block == "" {
		// 托管条目全部移除后 proxies 段可能只剩空头，规整为 [] 避免 null 值
		lines := strings.Split(cfgText, "\n")
		if ps, pe, rest := topLevelSectionRange(lines, "proxies"); ps >= 0 && rest == "" {
			empty := true
			for i := ps + 1; i < pe; i++ {
				t := strings.TrimSpace(lines[i])
				if t != "" && !strings.HasPrefix(t, "#") {
					empty = false
					break
				}
			}
			if empty {
				lines[ps] = "proxies: []"
				cfgText = strings.Join(lines, "\n")
			}
		}
	}

	// 3. Merge ECMP proxy names into each group's existing proxies list
	// while preserving non-ECMP members (for example DIRECT fallbacks).
	byGroup := map[string][]string{}
	for _, it := range st.Items {
		if it.Enabled && it.Group != "" && it.Name != "" {
			byGroup[it.Group] = append(byGroup[it.Group], it.Name)
		}
	}
	return syncECMPGroupsToMihomo(cfgText, managed, byGroup)
}

func applyECMPAndSave(st ECMPState) error {
	mihomoTxnMu.Lock()
	defer mihomoTxnMu.Unlock()
	prev := loadECMPState()
	prevBytes, prevErr := os.ReadFile(*ecmpStatePath)
	hadPrev := prevErr == nil
	restore := func() {
		if hadPrev {
			_ = atomicWriteFile(*ecmpStatePath, prevBytes, 0o600)
		} else {
			_ = os.Remove(*ecmpStatePath)
		}
		syncECMPRuntimes(prev)
	}
	if err := saveECMPStateFile(st); err != nil {
		return err
	}
	syncECMPRuntimes(st)

	raw, err := os.ReadFile(*mihomoCfgPath)
	if err != nil {
		restore()
		return err
	}
	next := syncECMPToMihomoConfig(string(raw), st)
	if err := applyConfigWithRollback(next); err != nil {
		restore()
		return err
	}
	return nil
}

func isSensitiveECMPKey(k string) bool {
	kl := strings.ToLower(k)
	switch kl {
	case "uuid", "password", "passwd", "private-key", "private_key", "private-key-passphrase",
		"token", "secret", "psk", "pre-shared-key", "obfs-password", "auth-str", "auth_str",
		"short-id", "short_id", "authorization", "cookie":
		return true
	}
	return strings.Contains(kl, "password") || strings.Contains(kl, "secret") || strings.Contains(kl, "private-key")
}

func maskECMPValue(v any) any {
	switch tv := v.(type) {
	case map[string]any:
		return maskECMPMap(tv)
	case []any:
		out := make([]any, len(tv))
		for i, elem := range tv {
			out[i] = maskECMPValue(elem)
		}
		return out
	default:
		return v
	}
}

func maskECMPMap(m map[string]any) map[string]any {
	if len(m) == 0 {
		return m
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		if isSensitiveECMPKey(k) {
			out[k] = "********"
			continue
		}
		out[k] = maskECMPValue(v)
	}
	return out
}

func maskECMPItem(it ECMPItem) ECMPItem {
	safe := it
	if len(it.ProxyTemplate) > 0 {
		safe.ProxyTemplate = maskECMPMap(it.ProxyTemplate)
	}
	return safe
}

func handleECMP(w http.ResponseWriter, r *http.Request) {
	sub := strings.TrimPrefix(r.URL.Path, "/api/mam/ecmp")
	sub = strings.TrimPrefix(sub, "/")

	// GET /api/mam/ecmp
	if sub == "" && r.Method == http.MethodGet {
		st := loadECMPState()
		cands := discoverProviderNodes()
		extStats := readExternalECMPStats()
		extActive := isECMPDaemonExternal()
		ecmpMu.Lock()
		type itemWithStats struct {
			ECMPItem
			Stats ECMPStats `json:"stats"`
		}
		items := make([]itemWithStats, 0, len(st.Items))
		var totalDials, totalFast, totalFailed, totalActive int64
		runningCnt := 0
		for _, it := range st.Items {
			var stat ECMPStats
			if rt, ok := ecmpRuntimes[it.ID]; ok {
				stat = rt.snapshot()
			} else if extStats != nil {
				if es, ok := extStats[it.ID]; ok {
					stat = es
				}
			}
			if !stat.Running && it.Enabled && it.LocalPort > 0 && extActive {
				if c, err := net.DialTimeout("tcp4", fmt.Sprintf("127.0.0.1:%d", it.LocalPort), 120*time.Millisecond); err == nil {
					_ = c.Close()
					stat.Running = true
				}
			}
			if stat.Running {
				runningCnt++
			}
			totalDials += stat.TotalDials
			totalFast += stat.FastHits
			totalFailed += stat.FailedDials
			totalActive += stat.ActiveConns
			items = append(items, itemWithStats{ECMPItem: maskECMPItem(it), Stats: stat})
		}
		ecmpMu.Unlock()

		var overallRate float64
		if okT := totalDials - totalFailed; okT > 0 {
			overallRate = math.Round(float64(totalFast)*10000.0/float64(okT)) / 100
		}
		writeJSON(w, 200, map[string]any{
			"ok":            true,
			"bind_ip":       detectPrimaryIPv4(),
			"running_count": runningCnt,
			"total_dials":   totalDials,
			"fast_hits":     totalFast,
			"fast_hit_rate": overallRate,
			"active_conns":  totalActive,
			"items":         items,
			"candidates":    cands,
		})
		return
	}

	// POST /api/mam/ecmp/trace (trace fast path vs slow path hops)
	if sub == "trace" && r.Method == http.MethodPost {
		var req struct {
			Node       string `json:"node"`
			TargetHost string `json:"target_host"`
			TargetPort int    `json:"target_port"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "invalid json"})
			return
		}
		host := strings.TrimSpace(req.TargetHost)
		port := req.TargetPort
		if (host == "" || port <= 0) && req.Node != "" {
			for _, c := range discoverProviderNodes() {
				if c.Name == req.Node {
					host = c.Server
					port = c.Port
					break
				}
			}
		}
		ip4 := resolveIPv4Host(host)
		if ip4 == "" || port <= 0 {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "无法解析目标 IPv4 或端口无效"})
			return
		}
		res, err := traceECMPFastSlowPaths(ip4, port, detectPrimaryIPv4())
		if err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		res["ok"] = true
		res["target"] = net.JoinHostPort(ip4, strconv.Itoa(port))
		writeJSON(w, 200, res)
		return
	}

	// POST /api/mam/ecmp/probe (step 1: probe single node or all provider nodes)
	if sub == "probe" && r.Method == http.MethodPost {
		var req struct {
			All    bool   `json:"all"`
			Node   string `json:"node"`
			Rounds int    `json:"rounds"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Rounds < 4 || req.Rounds > 16 {
			req.Rounds = 10
		}
		cands := discoverProviderNodes()
		st := loadECMPState()
		enabledSrc := map[string]bool{}
		for _, it := range st.Items {
			if it.Enabled {
				enabledSrc[it.SourceNode] = true
			}
		}

		var targets []ecmpCandidateNode
		if req.All || req.Node == "" {
			targets = cands
		} else {
			for _, c := range cands {
				if c.Name == req.Node {
					targets = append(targets, c)
					break
				}
			}
		}
		if len(targets) == 0 {
			writeJSON(w, 404, map[string]any{"ok": false, "error": "未找到可探测的订阅节点"})
			return
		}

		bindIP := detectPrimaryIPv4()
		results := make([]ECMPProbeResult, len(targets))
		sem := make(chan struct{}, 6)
		var wg sync.WaitGroup
		for i, t := range targets {
			wg.Add(1)
			go func(idx int, cand ecmpCandidateNode) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				r := probeNodeECMP(cand, bindIP, req.Rounds)
				r.AlreadyEnabled = enabledSrc[cand.Name]
				results[idx] = r
			}(i, t)
		}
		wg.Wait()

		rank := map[string]int{"strong": 0, "medium": 1, "jitter": 2, "steady": 3, "failed": 4}
		sort.Slice(results, func(i, j int) bool {
			if rank[results[i].Verdict] != rank[results[j].Verdict] {
				return rank[results[i].Verdict] < rank[results[j].Verdict]
			}
			return results[i].SpreadMs > results[j].SpreadMs
		})
		writeJSON(w, 200, map[string]any{"ok": true, "bind_ip": bindIP, "results": results})
		return
	}

	// POST /api/mam/ecmp (create ECMP tunnel from a provider node)
	if sub == "" && r.Method == http.MethodPost {
		var req struct {
			SourceNode string `json:"source_node"`
			Name       string `json:"name"`
			Group      string `json:"group"`
			RaceCount  int    `json:"race_count"`
			FastMs     int    `json:"fast_ms"`
			LocalPort  int    `json:"local_port"`
			Enabled    *bool  `json:"enabled"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "invalid json"})
			return
		}
		cands := discoverProviderNodes()
		var cand *ecmpCandidateNode
		for i := range cands {
			if cands[i].Name == req.SourceNode {
				cand = &cands[i]
				break
			}
		}
		if cand == nil {
			writeJSON(w, 404, map[string]any{"ok": false, "error": "订阅中未找到源节点: " + req.SourceNode})
			return
		}
		ip4 := resolveIPv4Host(cand.Server)
		if ip4 == "" {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "源节点没有可用 IPv4 地址，无法建立 IPv4 ECMP 通道"})
			return
		}

		st := loadECMPState()
		for _, it := range st.Items {
			if it.SourceNode == cand.Name {
				writeJSON(w, 400, map[string]any{"ok": false, "error": fmt.Sprintf("节点「%s」已存在 ECMP 通道（%s）", cand.Name, it.Name)})
				return
			}
		}
		port := req.LocalPort
		if port <= 0 {
			port = allocateECMPPort(st)
		}
		race := req.RaceCount
		if race < 1 || race > 8 {
			race = 2
		}
		fastMs := req.FastMs
		if fastMs <= 0 {
			fastMs = 43
		}
		name := strings.TrimSpace(req.Name)
		if name == "" {
			name = "⚡ " + cand.Name + "-ECMP"
		}
		grp := strings.TrimSpace(req.Group)
		if grp == "" {
			grp = cand.Group
		}
		en := true
		if req.Enabled != nil {
			en = *req.Enabled
		}
		b := make([]byte, 4)
		_, _ = rand.Read(b)
		item := ECMPItem{
			ID:            "ecmp-" + hex.EncodeToString(b),
			Name:          name,
			SourceNode:    cand.Name,
			Group:         grp,
			TargetHost:    ip4,
			TargetPort:    cand.Port,
			LocalPort:     port,
			RaceCount:     race,
			FastMs:        fastMs,
			BindIP:        detectPrimaryIPv4(),
			Enabled:       en,
			ProxyTemplate: cand.Raw,
		}
		st.Items = append(st.Items, item)
		if err := applyECMPAndSave(st); err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "item": maskECMPItem(item)})
		return
	}

	// POST /api/mam/ecmp/{id}/compare (compare direct vs ECMP race on this tunnel)
	if strings.HasSuffix(sub, "/compare") && r.Method == http.MethodPost {
		id := strings.TrimSuffix(sub, "/compare")
		st := loadECMPState()
		var target *ECMPItem
		for i := range st.Items {
			if st.Items[i].ID == id {
				target = &st.Items[i]
				break
			}
		}
		if target == nil {
			writeJSON(w, 404, map[string]any{"ok": false, "error": "ECMP 通道不存在"})
			return
		}
		const rounds = 10
		bindIP := resolveECMPBindIP(target.BindIP)
		if bindIP == "" {
			bindIP = detectPrimaryIPv4()
		}
		direct := probeNodeECMP(ecmpCandidateNode{
			Name: target.SourceNode, Server: target.TargetHost, Port: target.TargetPort, Group: target.Group,
		}, bindIP, rounds)

		upAddr := net.JoinHostPort(target.TargetHost, strconv.Itoa(target.TargetPort))
		ecmpSamples := make([]float64, 0, rounds)
		var okE []float64
		fastHits := 0
		for i := 0; i < rounds; i++ {
			c, rtt, err := ecmpRaceDial(context.Background(), upAddr, bindIP, target.RaceCount, 2*time.Second)
			if err != nil {
				ecmpSamples = append(ecmpSamples, -1)
				continue
			}
			_ = c.Close()
			ms := math.Round(float64(rtt.Microseconds())/100.0) / 10.0
			ecmpSamples = append(ecmpSamples, ms)
			okE = append(okE, ms)
			if int(math.Round(ms)) <= target.FastMs {
				fastHits++
			}
		}
		var eMin, eAvg, eMax float64
		if len(okE) > 0 {
			eMin, eMax = okE[0], okE[0]
			for _, v := range okE {
				eAvg += v
				if v < eMin {
					eMin = v
				}
				if v > eMax {
					eMax = v
				}
			}
			eAvg = math.Round((eAvg/float64(len(okE)))*10) / 10
		}
		writeJSON(w, 200, map[string]any{
			"ok":     true,
			"direct": direct,
			"ecmp": map[string]any{
				"rounds":        rounds,
				"ok_count":      len(okE),
				"fast_hits":     fastHits,
				"fast_hit_rate": math.Round(float64(fastHits)*1000.0/float64(maxInt(len(okE), 1))) / 10.0,
				"min_ms":        eMin,
				"avg_ms":        eAvg,
				"max_ms":        eMax,
				"samples":       ecmpSamples,
			},
		})
		return
	}

	// PUT /api/mam/ecmp/{id} (update race_count / fast_ms / enabled / name)
	if sub != "" && r.Method == http.MethodPut {
		var req struct {
			Name      string `json:"name"`
			RaceCount int    `json:"race_count"`
			FastMs    int    `json:"fast_ms"`
			Enabled   *bool  `json:"enabled"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "invalid json"})
			return
		}
		st := loadECMPState()
		idx := -1
		for i := range st.Items {
			if st.Items[i].ID == sub {
				idx = i
				break
			}
		}
		if idx < 0 {
			writeJSON(w, 404, map[string]any{"ok": false, "error": "ECMP 通道不存在"})
			return
		}
		it := st.Items[idx]
		if strings.TrimSpace(req.Name) != "" {
			it.Name = strings.TrimSpace(req.Name)
		}
		if req.RaceCount >= 1 && req.RaceCount <= 8 {
			it.RaceCount = req.RaceCount
		}
		if req.FastMs >= 10 && req.FastMs <= 1000 {
			it.FastMs = req.FastMs
		}
		if req.Enabled != nil {
			it.Enabled = *req.Enabled
		}
		st.Items[idx] = it
		if err := applyECMPAndSave(st); err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "item": maskECMPItem(it)})
		return
	}

	// DELETE /api/mam/ecmp/{id}
	if sub != "" && r.Method == http.MethodDelete {
		st := loadECMPState()
		next := make([]ECMPItem, 0, len(st.Items))
		found := false
		for _, it := range st.Items {
			if it.ID == sub {
				found = true
				continue
			}
			next = append(next, it)
		}
		if !found {
			writeJSON(w, 404, map[string]any{"ok": false, "error": "ECMP 通道不存在"})
			return
		}
		st.Items = next
		if err := applyECMPAndSave(st); err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
		return
	}

	writeJSON(w, 405, map[string]any{"ok": false, "error": "method not allowed"})
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

type ECMPTraceHop struct {
	Hop   int    `json:"hop"`
	IP    string `json:"ip"`
	RTTMs string `json:"rtt_ms"`
}

type ECMPTracePath struct {
	Sport int            `json:"sport"`
	RTTMs float64        `json:"rtt_ms"`
	Hops  []ECMPTraceHop `json:"hops"`
}

func parseTracerouteOutput(out string) []ECMPTraceHop {
	var hops []ECMPTraceHop
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(strings.TrimSpace(line))
		if len(f) < 2 {
			continue
		}
		h, err := strconv.Atoi(f[0])
		if err != nil || h < 1 || h > 64 {
			continue
		}
		if f[1] == "*" {
			hops = append(hops, ECMPTraceHop{Hop: h, IP: "*", RTTMs: "*"})
			continue
		}
		ip := f[1]
		rtt := ""
		if len(f) >= 3 {
			rtt = f[2]
			if len(f) >= 4 && f[3] == "ms" {
				rtt += " ms"
			}
		}
		hops = append(hops, ECMPTraceHop{Hop: h, IP: ip, RTTMs: rtt})
	}
	return hops
}

func runTCPTraceroute(ip4 string, port, sport int, bindIP string) []ECMPTraceHop {
	bin := "traceroute"
	for _, cand := range []string{"/sbin/traceroute", "/usr/sbin/traceroute", "/usr/bin/traceroute"} {
		if _, err := os.Stat(cand); err == nil {
			bin = cand
			break
		}
	}
	args := []string{"-n", "-T", "-p", strconv.Itoa(port), "--sport=" + strconv.Itoa(sport), "-q", "1", "-w", "1", "-m", "15"}
	if bindIP != "" {
		args = append(args, "-s", bindIP)
	}
	args = append(args, ip4)
	ctx, cancel := context.WithTimeout(context.Background(), 14*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, bin, args...).CombinedOutput()
	return parseTracerouteOutput(string(out))
}

func traceECMPFastSlowPaths(ip4 string, port int, bindIP string) (map[string]any, error) {
	target := net.JoinHostPort(ip4, strconv.Itoa(port))
	basePort := 43100 + int(time.Now().Unix()%500)*2
	type sample struct {
		sport int
		rtt   float64
	}
	var samples []sample
	for i := 0; i < 10; i++ {
		sp := basePort + i
		var laddr net.Addr
		if ip := net.ParseIP(bindIP); ip != nil {
			laddr = &net.TCPAddr{IP: ip, Port: sp}
		}
		d := net.Dialer{Timeout: 1500 * time.Millisecond, LocalAddr: laddr}
		t0 := time.Now()
		c, err := d.Dial("tcp4", target)
		if err != nil {
			continue
		}
		rtt := math.Round(float64(time.Since(t0).Microseconds())/100.0) / 10.0
		if kRTT, ok := readTCPMinRTT(c); ok {
			rtt = math.Round(float64(kRTT.Microseconds())/100.0) / 10.0
		}
		// Force RST via SetLinger(0) to avoid TIME_WAIT so traceroute can immediately bind the exact same source port.
		if tc, ok := c.(*net.TCPConn); ok {
			_ = tc.SetLinger(0)
		}
		_ = c.Close()
		samples = append(samples, sample{sport: sp, rtt: rtt})
	}
	if len(samples) == 0 {
		return nil, fmt.Errorf("无法连接到 %s", target)
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i].rtt < samples[j].rtt })
	fastS := samples[0]
	slowS := samples[len(samples)-1]
	hasSlow := (slowS.rtt-fastS.rtt) >= 6.0 && slowS.sport != fastS.sport

	var fastPath ECMPTracePath
	var slowPath *ECMPTracePath
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		fastPath = ECMPTracePath{
			Sport: fastS.sport,
			RTTMs: fastS.rtt,
			Hops:  runTCPTraceroute(ip4, port, fastS.sport, bindIP),
		}
	}()
	if hasSlow {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sp := ECMPTracePath{
				Sport: slowS.sport,
				RTTMs: slowS.rtt,
				Hops:  runTCPTraceroute(ip4, port, slowS.sport, bindIP),
			}
			slowPath = &sp
		}()
	}
	wg.Wait()
	return map[string]any{
		"fast_path": fastPath,
		"slow_path": slowPath,
		"spread_ms": math.Round((slowS.rtt-fastS.rtt)*10) / 10,
	}, nil
}
