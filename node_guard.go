package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// ============================================================================
// 解锁感知矩阵 (Unlock-Aware Matrix) + 节点软死主动熔断器 (Soft-Dead Circuit Breaker)
//   - 持久化缓存: /etc/mam/node-unlock.json
//   - 零打扰沙盒: 独立瞬时 Mihomo 沙盒 + listeners 多端口并发探测，不碰现网路由
//   - 软死熔断:   后台实时监测真实转发僵死流，复验失败自动熔断冷却 5 分钟并触发切备
// ============================================================================

const (
	nodeUnlockCachePath      = "/etc/mam/node-unlock.json"
	nodeUnlockTTL            = 24 * time.Hour
	breakerCooldown          = 5 * time.Minute
	breakerNormalFailLimit   = 1 // 普通组：复验失败 1 次即熔断
	breakerStrictAIFailLimit = 2 // AI 防封护栏组：连续 2 次复验失败才熔断，防抖动误切
)

// NodeUnlockInfo 单个代理节点的 AI/流媒体解锁画像与 IP 纯净度缓存
type NodeUnlockInfo struct {
	Node      string            `json:"node"`
	ExitIP    string            `json:"exit_ip,omitempty"`
	Country   string            `json:"country,omitempty"`  // ISO 国家代码，如 US / JP / SG / HK
	IPScore   int               `json:"ip_score,omitempty"` // 0-100 纯净度评分
	IPGrade   string            `json:"ip_grade,omitempty"` // A+ / A / B / C / D / F
	IPType    string            `json:"ip_type,omitempty"`  // 住宅/家宽 | 机房/数据中心
	Services  map[string]string `json:"services"`           // claude/chatgpt/gemini/netflix/disney/youtube/tiktok -> unlocked|partial|blocked|error
	CheckedAt int64             `json:"checked_at"`
	Error     string            `json:"error,omitempty"`
}

// BreakerEntry 节点软死熔断记录
type BreakerEntry struct {
	Node         string `json:"node"`
	OpenUntil    int64  `json:"open_until"`
	Reason       string `json:"reason"`
	FailStreak   int    `json:"fail_streak"`
	TriggeredAt  int64  `json:"triggered_at"`
	RemainingSec int64  `json:"remaining_sec,omitempty"`
}

type NodeUnlockScanState struct {
	Running   bool   `json:"running"`
	Done      int    `json:"done"`
	Total     int    `json:"total"`
	Current   string `json:"current,omitempty"`
	StartedAt int64  `json:"started_at,omitempty"`
	Finished  int64  `json:"finished_at,omitempty"`
	LastError string `json:"last_error,omitempty"`
}

type NodeGuardManager struct {
	mu      sync.RWMutex
	path    string
	cache   map[string]NodeUnlockInfo
	scan    NodeUnlockScanState
	breaker map[string]*BreakerEntry
}

var nodeGuardMgr *NodeGuardManager

func newNodeGuardManager(path string) *NodeGuardManager {
	if path == "" {
		path = nodeUnlockCachePath
	}
	m := &NodeGuardManager{
		path:    path,
		cache:   map[string]NodeUnlockInfo{},
		breaker: map[string]*BreakerEntry{},
	}
	if b, err := os.ReadFile(path); err == nil {
		var loaded struct {
			Nodes map[string]NodeUnlockInfo `json:"nodes"`
		}
		if json.Unmarshal(b, &loaded) == nil && loaded.Nodes != nil {
			m.cache = loaded.Nodes
		}
	}
	return m
}

func (m *NodeGuardManager) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(m.path), 0o755); err != nil {
		return err
	}
	payload := struct {
		UpdatedAt int64                     `json:"updated_at"`
		Nodes     map[string]NodeUnlockInfo `json:"nodes"`
	}{
		UpdatedAt: time.Now().Unix(),
		Nodes:     m.cache,
	}
	b, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(m.path, b, 0o600)
}

func (m *NodeGuardManager) SnapshotUnlock() map[string]NodeUnlockInfo {
	if m == nil {
		return map[string]NodeUnlockInfo{}
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make(map[string]NodeUnlockInfo, len(m.cache))
	for k, v := range m.cache {
		cp := v
		if v.Services != nil {
			cp.Services = make(map[string]string, len(v.Services))
			for sk, sv := range v.Services {
				cp.Services[sk] = sv
			}
		}
		out[k] = cp
	}
	return out
}

func (m *NodeGuardManager) SnapshotScan() NodeUnlockScanState {
	if m == nil {
		return NodeUnlockScanState{}
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.scan
}

func (m *NodeGuardManager) IsBreakerOpen(node string) bool {
	if m == nil || node == "" {
		return false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	ent, ok := m.breaker[node]
	if !ok {
		return false
	}
	return ent.OpenUntil > time.Now().Unix()
}

func (m *NodeGuardManager) SnapshotBreakers() map[string]BreakerEntry {
	out := map[string]BreakerEntry{}
	if m == nil {
		return out
	}
	now := time.Now().Unix()
	m.mu.RLock()
	defer m.mu.RUnlock()
	for k, v := range m.breaker {
		if v.OpenUntil > now {
			cp := *v
			cp.RemainingSec = v.OpenUntil - now
			out[k] = cp
		}
	}
	return out
}

// RecordProbeFailure 记录一次实测失败，达到阈值即开启软死熔断
func (m *NodeGuardManager) RecordProbeFailure(node, reason string, failLimit int) bool {
	if m == nil || node == "" {
		return false
	}
	if failLimit <= 0 {
		failLimit = breakerNormalFailLimit
	}
	now := time.Now().Unix()
	m.mu.Lock()
	defer m.mu.Unlock()
	ent, ok := m.breaker[node]
	if !ok {
		ent = &BreakerEntry{Node: node}
		m.breaker[node] = ent
	}
	ent.FailStreak++
	ent.Reason = reason
	if ent.FailStreak >= failLimit {
		ent.TriggeredAt = now
		ent.OpenUntil = now + int64(breakerCooldown.Seconds())
		return true
	}
	return false
}

// RecordProbeSuccess 节点探活恢复，清零失败计数并关闭熔断
func (m *NodeGuardManager) RecordProbeSuccess(node string) {
	if m == nil || node == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.breaker, node)
}

func (m *NodeGuardManager) ResetBreaker(node string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if node == "" || node == "*" {
		m.breaker = map[string]*BreakerEntry{}
		return
	}
	delete(m.breaker, node)
}

// nodeMatchesGuard 检查单个节点是否满足策略组配置的解锁门槛、国家白名单与 IP 纯净度要求。
// 若策略组未配置任何护栏，直接返回 (true, "")。
func nodeMatchesGuard(node string, gp *GroupPolicy, unlockSnap map[string]NodeUnlockInfo) (bool, string) {
	if gp == nil || !gp.HasGuard() {
		return true, ""
	}
	info, ok := unlockSnap[node]
	if !ok || info.CheckedAt <= 0 {
		return false, "未完成解锁扫描"
	}
	for _, svc := range gp.RequireUnlock {
		key := strings.ToLower(strings.TrimSpace(svc))
		if key == "" {
			continue
		}
		st := info.Services[key]
		if st != "unlocked" {
			return false, fmt.Sprintf("未解锁 %s", key)
		}
	}
	if len(gp.AllowedRegions) > 0 {
		c := strings.ToUpper(strings.TrimSpace(info.Country))
		matched := false
		for _, r := range gp.AllowedRegions {
			if c != "" && c == strings.ToUpper(strings.TrimSpace(r)) {
				matched = true
				break
			}
		}
		if !matched {
			return false, fmt.Sprintf("地区 %s 不在白名单", c)
		}
	}
	if gp.MinIPScore > 0 && info.IPScore < gp.MinIPScore {
		return false, fmt.Sprintf("纯净度 %d < %d", info.IPScore, gp.MinIPScore)
	}
	return true, ""
}

// probeNodeLightUnlock 使用给定的独立沙盒 HTTP Client 执行 7 项精简 AI/流媒体探测 + 落地 IP 纯净度评估
func probeNodeLightUnlock(cli *http.Client, nodeName string) NodeUnlockInfo {
	info := NodeUnlockInfo{
		Node:      nodeName,
		Services:  map[string]string{},
		CheckedAt: time.Now().Unix(),
	}

	var mu sync.Mutex
	var wg sync.WaitGroup
	setSvc := func(k, st string) {
		mu.Lock()
		info.Services[k] = st
		mu.Unlock()
	}

	// 1. Claude (Anthropic) — 同时提取出口 IP 与国家代码
	wg.Add(1)
	go func() {
		defer wg.Done()
		code, _, body, _, err := fetchWithUA(cli, "https://claude.ai/cdn-cgi/trace")
		if err != nil {
			setSvc("claude", "error")
			return
		}
		kv := parseCFTrace(body)
		loc := strings.ToUpper(strings.TrimSpace(kv["loc"]))
		ip := strings.TrimSpace(kv["ip"])
		mu.Lock()
		if loc != "" && info.Country == "" {
			info.Country = loc
		}
		if ip != "" && info.ExitIP == "" {
			info.ExitIP = ip
		}
		mu.Unlock()
		if code == 403 || code == 451 || blockedRegion(loc, []string{"CN", "HK", "MO", "RU", "BY", "IR", "KP", "SY"}) {
			setSvc("claude", "blocked")
			return
		}
		if loc != "" {
			setSvc("claude", "unlocked")
		} else {
			setSvc("claude", "error")
		}
	}()

	// 2. ChatGPT (OpenAI)
	wg.Add(1)
	go func() {
		defer wg.Done()
		code, _, body, _, err := fetchWithUA(cli, "https://chatgpt.com/cdn-cgi/trace")
		if err != nil {
			setSvc("chatgpt", "error")
			return
		}
		kv := parseCFTrace(body)
		loc := strings.ToUpper(strings.TrimSpace(kv["loc"]))
		ip := strings.TrimSpace(kv["ip"])
		mu.Lock()
		if loc != "" && info.Country == "" {
			info.Country = loc
		}
		if ip != "" && info.ExitIP == "" {
			info.ExitIP = ip
		}
		mu.Unlock()
		if code == 403 || code == 451 || blockedRegion(loc, []string{"CN", "HK", "MO", "RU", "BY", "IR", "KP", "SY", "CU"}) {
			setSvc("chatgpt", "blocked")
			return
		}
		// 复核 api.openai.com 防风控拦截
		acode, _, abody, _, aerr := fetchWithUA(cli, "https://api.openai.com/v1/models")
		if aerr == nil && acode == 403 && strings.Contains(strings.ToLower(abody), "unsupported_country") {
			setSvc("chatgpt", "blocked")
			return
		}
		if aerr == nil && (acode == 401 || acode == 200) {
			setSvc("chatgpt", "unlocked")
		} else if loc != "" {
			setSvc("chatgpt", "unlocked")
		} else {
			setSvc("chatgpt", "error")
		}
	}()

	// 3. Google Gemini
	wg.Add(1)
	go func() {
		defer wg.Done()
		code, _, body, _, err := fetchWithUA(cli, "https://gemini.google.com/")
		if err != nil {
			setSvc("gemini", "error")
			return
		}
		low := strings.ToLower(body)
		if code == 403 || code == 451 || strings.Contains(low, "isn't supported in your country") || strings.Contains(low, "not available in your country") {
			setSvc("gemini", "blocked")
			return
		}
		if strings.Contains(body, "45631641,null,true") || (code == 200 && strings.Contains(low, "gemini")) {
			setSvc("gemini", "unlocked")
			return
		}
		setSvc("gemini", "blocked")
	}()

	// 4. Netflix
	wg.Add(1)
	go func() {
		defer wg.Done()
		code1, _, _, _, err1 := fetchWithUA(cli, "https://www.netflix.com/title/80018499")
		if err1 != nil {
			setSvc("netflix", "error")
			return
		}
		if code1 == 200 {
			setSvc("netflix", "unlocked")
			return
		}
		code2, _, _, _, err2 := fetchWithUA(cli, "https://www.netflix.com/title/81280792")
		if err2 == nil && code2 == 200 {
			setSvc("netflix", "partial")
			return
		}
		setSvc("netflix", "blocked")
	}()

	// 5. Disney+
	wg.Add(1)
	go func() {
		defer wg.Done()
		code, hdr, body, _, err := fetchWithUA(cli, "https://www.disneyplus.com/")
		if err != nil {
			setSvc("disney", "error")
			return
		}
		locHdr := strings.ToLower(hdr.Get("Location"))
		if code == 403 || code == 451 || strings.Contains(locHdr, "unavailable") || strings.Contains(strings.ToLower(body), "not available in your region") {
			setSvc("disney", "blocked")
			return
		}
		if code >= 200 && code < 400 {
			setSvc("disney", "unlocked")
		} else {
			setSvc("disney", "blocked")
		}
	}()

	// 6. YouTube (检测送中 CN / Premium 可用)
	wg.Add(1)
	go func() {
		defer wg.Done()
		code, _, body, _, err := fetchWithUA(cli, "https://www.youtube.com/premium")
		if err != nil {
			setSvc("youtube", "error")
			return
		}
		if code == 403 || strings.Contains(body, `"countryCode":"CN"`) || strings.Contains(body, "YouTube Premium is not available in your country") {
			setSvc("youtube", "blocked")
			return
		}
		if code == 200 {
			setSvc("youtube", "unlocked")
		} else {
			setSvc("youtube", "error")
		}
	}()

	// 7. TikTok
	wg.Add(1)
	go func() {
		defer wg.Done()
		code, _, body, _, err := fetchWithUA(cli, "https://www.tiktok.com/api/v1/item/list/")
		if err != nil {
			setSvc("tiktok", "error")
			return
		}
		if code == 403 || code == 451 || strings.Contains(strings.ToLower(body), "region") {
			setSvc("tiktok", "blocked")
			return
		}
		setSvc("tiktok", "unlocked")
	}()

	wg.Wait()

	// IP 纯净度评估（复用 diag_radar_v2.go 的 inspectSingleIPQuality）
	if info.ExitIP != "" {
		rep := inspectSingleIPQuality(info.ExitIP)
		if rep.OK {
			info.IPScore = rep.Score
			info.IPGrade = rep.Grade
			info.IPType = rep.IPType
			if info.Country == "" && rep.GeoCountry != "" {
				info.Country = strings.ToUpper(rep.GeoCountry)
			}
		}
	}
	return info
}

// StartScanAsync 异步并发扫描指定节点集合的解锁矩阵（零打扰现网，单沙盒多 listener 并发）
func (m *NodeGuardManager) StartScanAsync(nodes []string) (bool, string) {
	if m == nil {
		return false, "node guard not initialized"
	}
	cleaned := dedupeNonEmptyNodes(nodes)
	if len(cleaned) == 0 {
		return false, "没有可扫描的代理节点"
	}
	if len(cleaned) > 60 {
		cleaned = cleaned[:60]
	}

	m.mu.Lock()
	if m.scan.Running {
		m.mu.Unlock()
		return false, "已有解锁矩阵扫描任务正在运行"
	}
	m.scan = NodeUnlockScanState{
		Running:   true,
		Done:      0,
		Total:     len(cleaned),
		StartedAt: time.Now().Unix(),
	}
	m.mu.Unlock()

	go func() {
		err := m.runBatchSandboxScan(cleaned)
		m.mu.Lock()
		m.scan.Running = false
		m.scan.Current = ""
		m.scan.Finished = time.Now().Unix()
		if err != nil {
			m.scan.LastError = err.Error()
		} else {
			m.scan.LastError = ""
		}
		_ = m.saveLocked()
		m.mu.Unlock()

		// 扫描完成后，若存在配置了解锁门槛的自动策略组，立即复评一次
		if err == nil && policyMgr != nil {
			snap := policyMgr.snapshot()
			for gName, gp := range snap.Groups {
				if isAutoMode(gp.Mode) && gp.HasGuard() {
					_, _ = policyMgr.evaluateGroupStrict(gName, false, false, gp.Mode == "smart")
				}
			}
		}
	}()
	return true, ""
}

func dedupeNonEmptyNodes(nodes []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, n := range nodes {
		n = strings.TrimSpace(n)
		if n == "" || n == "DIRECT" || n == "REJECT" || seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, n)
	}
	return out
}

func (m *NodeGuardManager) runBatchSandboxScan(nodes []string) error {
	cfgBytes, err := os.ReadFile(*mihomoCfgPath)
	if err != nil {
		return fmt.Errorf("读取网关配置失败: %v", err)
	}
	cfgText := string(cfgBytes)
	topProxies := extractTopLevelProxiesBlock(cfgText)

	cfgDir := filepath.Dir(*mihomoCfgPath)
	provDir := filepath.Join(cfgDir, "providers")
	entries, _ := os.ReadDir(provDir)
	var provKeys []string
	var provBlock strings.Builder
	provBlock.WriteString("proxy-providers:\n")
	pidx := 0
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		low := strings.ToLower(ent.Name())
		if !(strings.HasSuffix(low, ".yaml") || strings.HasSuffix(low, ".yml") || strings.HasSuffix(low, ".txt")) {
			continue
		}
		fullPath := filepath.Join(provDir, ent.Name())
		if fi, serr := os.Stat(fullPath); serr != nil || fi.Size() == 0 {
			continue
		}
		pk := fmt.Sprintf("p%d", pidx)
		pidx++
		provKeys = append(provKeys, pk)
		fmt.Fprintf(&provBlock, "  %s:\n    type: file\n    path: %q\n", pk, fullPath)
	}
	if len(provKeys) == 0 && topProxies == "" {
		return fmt.Errorf("未找到可用的订阅或手工节点")
	}

	tmpDir, err := os.MkdirTemp("", "mam-unlock-matrix-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)

	type slot struct {
		node  string
		group string
		port  int
	}
	slots := make([]slot, 0, len(nodes))
	for i, n := range nodes {
		p, perr := allocFreeLoopbackPort()
		if perr != nil {
			return perr
		}
		slots = append(slots, slot{
			node:  n,
			group: fmt.Sprintf("SCAN_%d", i),
			port:  p,
		})
	}

	var sb strings.Builder
	sb.WriteString("mode: rule\nipv6: true\nlog-level: silent\n")
	if physIface := detectPhysicalIface(); physIface != "" {
		fmt.Fprintf(&sb, "interface-name: %q\n", physIface)
	}
	sb.WriteString("dns:\n  enable: false\ntun:\n  enable: false\n")
	if topProxies != "" {
		sb.WriteString(topProxies)
	}
	if len(provKeys) > 0 {
		sb.WriteString(provBlock.String())
	}
	sb.WriteString("listeners:\n")
	for i, sl := range slots {
		fmt.Fprintf(&sb, "  - name: scan-in-%d\n    type: mixed\n    port: %d\n    listen: 127.0.0.1\n    proxy: %q\n", i, sl.port, sl.group)
	}
	sb.WriteString("proxy-groups:\n")
	for _, sl := range slots {
		inTop := topProxies != "" && (strings.Contains(topProxies, `"`+sl.node+`"`) ||
			strings.Contains(topProxies, `'`+sl.node+`'`) ||
			strings.Contains(topProxies, "name: "+sl.node+"\n") ||
			strings.Contains(topProxies, "name: "+sl.node+","))
		fmt.Fprintf(&sb, "  - name: %q\n    type: select\n", sl.group)
		if inTop {
			fmt.Fprintf(&sb, "    proxies: [%q]\n", sl.node)
		} else {
			fmt.Fprintf(&sb, "    use: [%s]\n    filter: %q\n", strings.Join(provKeys, ", "), "^"+regexp.QuoteMeta(sl.node)+"$")
		}
	}
	sb.WriteString("rules:\n  - MATCH,DIRECT\n")

	cfgPath := filepath.Join(tmpDir, "matrix.yaml")
	if err := os.WriteFile(cfgPath, []byte(sb.String()), 0o600); err != nil {
		return err
	}

	mihomoBin := findMihomoBinary()
	safeEnv := append(os.Environ(), "SAFE_PATHS="+cfgDir+string(os.PathListSeparator)+provDir)

	runCtx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(runCtx, mihomoBin, "-d", tmpDir, "-f", cfgPath)
	cmd.Env = safeEnv
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("启动解锁沙盒失败: %v", err)
	}
	defer func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	}()

	// 等待第一个 listener 就绪
	firstAddr := fmt.Sprintf("127.0.0.1:%d", slots[0].port)
	ready := false
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		c, derr := net.DialTimeout("tcp", firstAddr, 100*time.Millisecond)
		if derr == nil {
			_ = c.Close()
			ready = true
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	if !ready {
		return fmt.Errorf("解锁沙盒监听端口启动超时")
	}

	// 4 并发 worker 扫描全部节点，兼顾速度与低 CPU 占用
	ch := make(chan slot, len(slots))
	for _, sl := range slots {
		ch <- sl
	}
	close(ch)

	var wg sync.WaitGroup
	workers := 4
	if len(slots) < workers {
		workers = len(slots)
	}
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for sl := range ch {
				m.mu.Lock()
				m.scan.Current = sl.node
				m.mu.Unlock()

				pu, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", sl.port))
				cli := &http.Client{
					Timeout: 6 * time.Second,
					Transport: &http.Transport{
						Proxy:             http.ProxyURL(pu),
						DisableKeepAlives: true,
						DialContext:       (&net.Dialer{Timeout: 4 * time.Second}).DialContext,
					},
				}
				info := probeNodeLightUnlock(cli, sl.node)

				m.mu.Lock()
				m.cache[sl.node] = info
				m.scan.Done++
				m.mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return nil
}

// startGuardLoops 启动后台守护：
//  1. 定时低频解锁矩阵刷新（每 6 小时仅刷新配置了解锁门槛的组下节点）
//  2. 节点「软死」主动熔断检测（每 30 秒巡检活跃僵死连接，复验失败自动熔断 5 分钟并切备）
func (m *NodeGuardManager) startGuardLoops() {
	if m == nil {
		return
	}
	// 1. 低频解锁刷新守护
	go func() {
		time.Sleep(45 * time.Second)
		m.scanGuardedGroupsIfStale()
		tk := time.NewTicker(6 * time.Hour)
		defer tk.Stop()
		for range tk.C {
			m.scanGuardedGroupsIfStale()
		}
	}()

	// 2. 真实转发「软死」主动熔断守护
	go func() {
		time.Sleep(30 * time.Second)
		tk := time.NewTicker(30 * time.Second)
		defer tk.Stop()
		for range tk.C {
			m.checkSoftDeadNodes()
		}
	}()
}

func (m *NodeGuardManager) scanGuardedGroupsIfStale() {
	if policyMgr == nil {
		return
	}
	snap := policyMgr.snapshot()
	proxies, err := fetchMihomoProxies()
	if err != nil {
		return
	}
	unlockSnap := m.SnapshotUnlock()
	now := time.Now().Unix()
	var targets []string
	for gName, gp := range snap.Groups {
		if !gp.HasGuard() {
			continue
		}
		g, ok := proxies[gName]
		if !ok {
			continue
		}
		for _, n := range g.All {
			if n == "DIRECT" || n == "REJECT" {
				continue
			}
			if p, exists := proxies[n]; exists && p.Now != "" && p.Now != n {
				continue // 跳过嵌套子策略组
			}
			if cur, has := unlockSnap[n]; !has || now-cur.CheckedAt > int64((5*time.Hour).Seconds()) {
				targets = append(targets, n)
			}
		}
	}
	if len(targets) > 0 {
		m.StartScanAsync(targets)
	}
}

func (m *NodeGuardManager) checkSoftDeadNodes() {
	if policyMgr == nil {
		return
	}
	b, code, err := mihomoReq("GET", "/connections", nil)
	if err != nil || code != 200 {
		return
	}
	var cResp struct {
		Connections []struct {
			Upload   int64    `json:"upload"`
			Download int64    `json:"download"`
			Start    string   `json:"start"`
			Chains   []string `json:"chains"`
			Metadata struct {
				Host string `json:"host"`
			} `json:"metadata"`
		} `json:"connections"`
	}
	if json.Unmarshal(b, &cResp) != nil || len(cResp.Connections) == 0 {
		return
	}

	type nodeStats struct {
		total      int
		stalled    int
		stallHosts map[string]bool
	}
	stats := map[string]*nodeStats{}
	now := time.Now()
	for _, c := range cResp.Connections {
		if len(c.Chains) == 0 {
			continue
		}
		leaf := c.Chains[0]
		if leaf == "" || leaf == "DIRECT" || leaf == "REJECT" {
			continue
		}
		st, ok := stats[leaf]
		if !ok {
			st = &nodeStats{stallHosts: map[string]bool{}}
			stats[leaf] = st
		}
		st.total++
		started, perr := time.Parse(time.RFC3339Nano, c.Start)
		if perr != nil {
			started, perr = time.Parse(time.RFC3339, c.Start)
		}
		if perr == nil && now.Sub(started) >= 12*time.Second && c.Upload > 0 && c.Download == 0 {
			st.stalled++
			if c.Metadata.Host != "" {
				st.stallHosts[c.Metadata.Host] = true
			}
		}
	}

	// 检查哪些节点出现大面积僵死连接（至少 4 条且 >= 3 个不同域名，僵死占比 >= 80%）
	snap := policyMgr.snapshot()
	for leaf, st := range stats {
		if st.stalled < 4 || len(st.stallHosts) < 3 {
			continue
		}
		if float64(st.stalled)/float64(st.total) < 0.80 {
			continue
		}
		if m.IsBreakerOpen(leaf) {
			continue
		}

		// 复验：直接对该单节点发一次真实 204 延迟探测，防误杀
		ep := fmt.Sprintf("/proxies/%s/delay?timeout=4000&url=%s", url.PathEscape(leaf), url.QueryEscape("http://cp.cloudflare.com/generate_204"))
		db, dcode, derr := mihomoReq("GET", ep, nil)
		if derr == nil && dcode == 200 {
			var dr struct {
				Delay int `json:"delay"`
			}
			if json.Unmarshal(db, &dr) == nil && dr.Delay > 0 {
				m.RecordProbeSuccess(leaf)
				continue
			}
		}

		// 判断该节点所属组是否含严格 AI 护栏（AI 组连续 2 次复验失败才熔断）
		failLimit := breakerNormalFailLimit
		for _, gp := range snap.Groups {
			if gp.StrictFailClose {
				failLimit = breakerStrictAIFailLimit
				break
			}
		}
		reason := fmt.Sprintf("真实转发僵死 (%d/%d 流无回包) 且复验超时", st.stalled, st.total)
		tripped := m.RecordProbeFailure(leaf, reason, failLimit)
		if tripped {
			log.Printf("[breaker] 节点 %s 触发软死熔断 (%s)，冷却 %v 并自动切备", leaf, reason, breakerCooldown)
			// 立即触发相关自动策略组重新评估并清理旧连接
			for gName, gp := range snap.Groups {
				if isAutoMode(gp.Mode) {
					_, _ = policyMgr.evaluateGroupStrict(gName, false, false, gp.Mode == "smart")
				}
			}
			flushProxyConnectionsAsync()
		}
	}
}

// ============================================================================
// HTTP API Handlers
// ============================================================================

func handleNodesUnlockGet(w http.ResponseWriter, r *http.Request) {
	if nodeGuardMgr == nil {
		writeJSON(w, 200, map[string]any{"ok": true, "nodes": map[string]any{}, "scan": NodeUnlockScanState{}, "breakers": map[string]any{}})
		return
	}
	writeJSON(w, 200, map[string]any{
		"ok":       true,
		"nodes":    nodeGuardMgr.SnapshotUnlock(),
		"scan":     nodeGuardMgr.SnapshotScan(),
		"breakers": nodeGuardMgr.SnapshotBreakers(),
	})
}

func handleNodesUnlockScan(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	if nodeGuardMgr == nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "node guard not initialized"})
		return
	}
	var body struct {
		Group string   `json:"group"`
		Nodes []string `json:"nodes"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)

	var targets []string
	if len(body.Nodes) > 0 {
		targets = body.Nodes
	} else {
		proxies, err := fetchMihomoProxies()
		if err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": "读取代理节点失败: " + err.Error()})
			return
		}
		if body.Group != "" {
			if g, ok := proxies[body.Group]; ok {
				for _, n := range g.All {
					if p, exists := proxies[n]; exists && (p.Now == "" || p.Now == n) {
						targets = append(targets, n)
					}
				}
			}
		} else {
			for name, p := range proxies {
				if name == "DIRECT" || name == "REJECT" || name == "GLOBAL" || strings.HasPrefix(name, "🎯 ") {
					continue
				}
				if p.Now != "" && p.Now != name {
					continue // 跳过策略组
				}
				if p.Type == "Direct" || p.Type == "Reject" || p.Type == "RejectDrop" || p.Type == "Pass" || p.Type == "Compatible" || p.Type == "Selector" || p.Type == "URLTest" || p.Type == "Fallback" || p.Type == "LoadBalance" {
					continue
				}
				targets = append(targets, name)
			}
			sort.Strings(targets)
		}
	}

	started, msg := nodeGuardMgr.StartScanAsync(targets)
	if !started {
		writeJSON(w, 409, map[string]any{"ok": false, "error": msg, "scan": nodeGuardMgr.SnapshotScan()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "scan": nodeGuardMgr.SnapshotScan()})
}

func handleNodesBreakerReset(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	var body struct {
		Node string `json:"node"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if nodeGuardMgr != nil {
		nodeGuardMgr.ResetBreaker(strings.TrimSpace(body.Node))
	}
	writeJSON(w, 200, map[string]any{"ok": true, "breakers": nodeGuardMgr.SnapshotBreakers()})
}
