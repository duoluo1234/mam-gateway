package main

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ============================================================================
// 按 MAC 设备分组策略与儿童定时管控 (Device Groups & MAC Identity Follower)
//   - 预置 4 组: default (默认智能分流) / direct (纯直连免代理) / proxy (全局代理) / kids (儿童与定时管控)
//   - 设备以 MAC 地址为主键绑定分组；后台每 30s 跟踪 ARP + 主路由租约自动修正 IP 变更
//   - 支持跨午夜定时管控窗口 (e.g. "22:30-07:00" + 星期过滤 -> 定时切换为 REJECT 断网或指定出口)
//   路由:
//     GET/PUT  /api/mam/device-groups
//     POST     /api/mam/device-groups/assign
//     POST     /api/mam/device-groups/reconcile
// ============================================================================

const deviceGroupsStateFile = "/etc/mam/device-groups.json"

var (
	deviceGroupsMu         sync.Mutex
	lastAppliedGroupMapMu  sync.Mutex
	lastAppliedGroupSig    string
	lastAppliedGroupInited bool
)

type DeviceGroupDef struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Note           string `json:"note"`
	Builtin        bool   `json:"builtin"`
	Target         string `json:"target"`          // "" (跟随默认规则) | "DIRECT" | "REJECT" | "🚀 默认代理" | 国家组/单节点
	ScheduleEnable bool   `json:"schedule_enable"` // 是否开启定时策略切换
	ScheduleWindow string `json:"schedule_window"` // "HH:MM-HH:MM" (支持跨午夜, 如 "22:30-07:00")
	ScheduleDays   []int  `json:"schedule_days"`   // 0=周日..6=周六，空数组代表每天生效
	ScheduleTarget string `json:"schedule_target"` // 时段内执行的动作，如 "REJECT" (定时断网) 或 "DIRECT"
}

type DeviceGroupMember struct {
	MAC       string `json:"mac"`
	LastIP    string `json:"last_ip"`
	Name      string `json:"name"`
	GroupID   string `json:"group_id"`
	UpdatedAt string `json:"updated_at"`
}

type DeviceGroupsState struct {
	Groups  []DeviceGroupDef    `json:"groups"`
	Members []DeviceGroupMember `json:"members"`
}

func defaultDeviceGroupsState() DeviceGroupsState {
	return DeviceGroupsState{
		Groups: []DeviceGroupDef{
			{
				ID:      "default",
				Name:    "默认智能分流组",
				Note:    "跟随网关全局分流规则（国内直连 · 海外智能走代理）",
				Builtin: true,
				Target:  "",
			},
			{
				ID:      "direct",
				Name:    "纯直连免代理组",
				Note:    "适合父母手机、智能家居 IoT、NAS 下载机（全部流量直连不过代理）",
				Builtin: true,
				Target:  "DIRECT",
			},
			{
				ID:      "proxy",
				Name:    "全局代理组",
				Note:    "适合 Apple TV / 海外流媒体盒子（全部流量走指定代理组或节点）",
				Builtin: true,
				Target:  "🚀 默认代理",
			},
			{
				ID:             "kids",
				Name:           "儿童与定时管控组",
				Note:           "日常直连或正常分流，夜间管控时段自动断网拦截（防熬夜刷平板）",
				Builtin:        true,
				Target:         "DIRECT",
				ScheduleEnable: false,
				ScheduleWindow: "22:30-07:00",
				ScheduleDays:   []int{},
				ScheduleTarget: "REJECT",
			},
		},
		Members: []DeviceGroupMember{},
	}
}

func normalizeMAC(mac string) string {
	s := strings.ToUpper(strings.TrimSpace(mac))
	s = strings.ReplaceAll(s, "-", ":")
	if len(s) == 17 && strings.Count(s, ":") == 5 {
		return s
	}
	return s
}

func loadDeviceGroupsState() DeviceGroupsState {
	st := defaultDeviceGroupsState()
	raw, err := os.ReadFile(deviceGroupsStateFile)
	if err != nil {
		return st
	}
	var loaded DeviceGroupsState
	if json.Unmarshal(raw, &loaded) != nil {
		return st
	}
	if len(loaded.Groups) > 0 {
		st.Groups = loaded.Groups
	}
	if loaded.Members != nil {
		st.Members = loaded.Members
	}
	return st
}

func saveDeviceGroupsState(st DeviceGroupsState) error {
	if err := os.MkdirAll(filepath.Dir(deviceGroupsStateFile), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(deviceGroupsStateFile, append(b, '\n'), 0o600)
}

func isWithinScheduleWindow(now time.Time, window string, days []int) bool {
	parts := strings.Split(strings.TrimSpace(window), "-")
	if len(parts) != 2 {
		return false
	}
	parseHM := func(s string) (int, bool) {
		hm := strings.Split(strings.TrimSpace(s), ":")
		if len(hm) != 2 {
			return 0, false
		}
		h, e1 := strconv.Atoi(hm[0])
		m, e2 := strconv.Atoi(hm[1])
		if e1 != nil || e2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
			return 0, false
		}
		return h*60 + m, true
	}
	startMin, ok1 := parseHM(parts[0])
	endMin, ok2 := parseHM(parts[1])
	if !ok1 || !ok2 {
		return false
	}
	matchDay := func(t time.Time) bool {
		if len(days) == 0 {
			return true
		}
		wd := int(t.Weekday())
		for _, d := range days {
			if d == wd || (d == 7 && wd == 0) {
				return true
			}
		}
		return false
	}
	curMin := now.Hour()*60 + now.Minute()
	if startMin == endMin {
		return matchDay(now)
	}
	if startMin < endMin {
		return matchDay(now) && curMin >= startMin && curMin < endMin
	}
	// Cross-midnight window (e.g. 22:30-07:00):
	// late-night portion belongs to today's schedule day; early-morning portion belongs to yesterday's schedule day.
	if curMin >= startMin {
		return matchDay(now)
	}
	if curMin < endMin {
		return matchDay(now.AddDate(0, 0, -1))
	}
	return false
}

func effectiveGroupTarget(g DeviceGroupDef, now time.Time) (target string, inSchedule bool) {
	if g.ScheduleEnable && g.ScheduleTarget != "" && isWithinScheduleWindow(now, g.ScheduleWindow, g.ScheduleDays) {
		return g.ScheduleTarget, true
	}
	return strings.TrimSpace(g.Target), false
}

// collectLiveMACToIPMap merges kernel ARP neighbor table and synced router DHCP leases.
func collectLiveMACToIPMap() map[string]string {
	m := map[string]string{}
	routerLeaseCacheMu.RLock()
	for mac, l := range routerLeaseByMAC {
		if mac != "" && net.ParseIP(l.IP) != nil {
			m[normalizeMAC(mac)] = l.IP
		}
	}
	routerLeaseCacheMu.RUnlock()

	// Live ARP table takes precedence over static DHCP cache
	out := runCmd("ip", "-4", "neigh", "show")
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		ip := fields[0]
		if net.ParseIP(ip) == nil {
			continue
		}
		for i := 0; i < len(fields)-1; i++ {
			if fields[i] == "lladdr" {
				mac := normalizeMAC(fields[i+1])
				if mac != "" {
					m[mac] = ip
				}
				break
			}
		}
	}
	return m
}

// collectLiveMACToIPv6Map collects active global/ULA IPv6 neighbor addresses per MAC
// so device groups and kids-bedtime REJECT rules also enforce on IPv6 traffic.
func collectLiveMACToIPv6Map() map[string][]string {
	res := map[string][]string{}
	seen := map[string]map[string]bool{}
	out := runCmd("ip", "-6", "neigh", "show")
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		if strings.Contains(line, "FAILED") || strings.Contains(line, "INCOMPLETE") {
			continue
		}
		ipStr := fields[0]
		ip := net.ParseIP(ipStr)
		if ip == nil || ip.To4() != nil || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsLoopback() {
			continue
		}
		for i := 0; i < len(fields)-1; i++ {
			if fields[i] == "lladdr" {
				mac := normalizeMAC(fields[i+1])
				if mac != "" {
					if seen[mac] == nil {
						seen[mac] = map[string]bool{}
					}
					canon := ip.String()
					if !seen[mac][canon] {
						seen[mac][canon] = true
						res[mac] = append(res[mac], canon)
					}
				}
				break
			}
		}
	}
	return res
}

func reconcileDeviceGroupsAndForwards() {
	macIPs := collectLiveMACToIPMap()
	macIPv6s := collectLiveMACToIPv6Map()
	reconcileMACPortForwardsWithMap(macIPs)

	deviceGroupsMu.Lock()
	st := loadDeviceGroupsState()
	needLeaseRefresh := false
	for _, mem := range st.Members {
		mac := normalizeMAC(mem.MAC)
		if mac != "" && macIPs[mac] == "" {
			needLeaseRefresh = true
			break
		}
	}
	deviceGroupsMu.Unlock()

	// If any group member's IP is missing from local ARP / lease cache, query router DHCP leases directly (no recursion)
	if needLeaseRefresh {
		cfg := loadRouterAdapterConfig()
		if cfg.BaseURL != "" && cfg.Password != "" {
			var leases []RouterLeaseEntry
			var lerr error
			switch cfg.Type {
			case "routeros":
				leases, lerr = fetchRouterOSLeases(cfg)
			case "openwrt":
				leases, lerr = fetchOpenWrtLeases(cfg)
			case "ikuai":
				leases, lerr = fetchIKuaiLeases(cfg)
			}
			if lerr == nil && len(leases) > 0 {
				routerLeaseCacheMu.Lock()
				for _, l := range leases {
					m := normalizeMAC(l.MAC)
					if m != "" && l.IP != "" {
						routerLeaseByMAC[m] = l
						macIPs[m] = l.IP
					}
				}
				routerLeaseCacheMu.Unlock()
			}
		}
	}

	deviceGroupsMu.Lock()
	st = loadDeviceGroupsState()
	dirtyState := false
	for i := range st.Members {
		mac := normalizeMAC(st.Members[i].MAC)
		if mac != "" {
			if liveIP := macIPs[mac]; liveIP != "" && liveIP != st.Members[i].LastIP {
				st.Members[i].LastIP = liveIP
				st.Members[i].UpdatedAt = time.Now().Format("2006-01-02 15:04:05")
				dirtyState = true
			}
		}
	}
	if dirtyState {
		_ = saveDeviceGroupsState(st)
	}
	deviceGroupsMu.Unlock()

	// Compute merged SRC-IP-CIDR policy map: base manual client-policies.json + MAC device group overrides
	now := time.Now()
	groupByID := map[string]DeviceGroupDef{}
	for _, g := range st.Groups {
		groupByID[g.ID] = g
	}

	clientPolicyMu.Lock()
	defer clientPolicyMu.Unlock()

	merged := loadClientPolicies()
	var routerBlocks []RouterBlockTarget
	for _, mem := range st.Members {
		g, ok := groupByID[mem.GroupID]
		if !ok {
			continue
		}
		tgt, _ := effectiveGroupTarget(g, now)
		mac := normalizeMAC(mem.MAC)
		ip := strings.TrimSpace(mem.LastIP)
		parsedIP := net.ParseIP(ip)
		v6List := macIPv6s[mac]
		// MAC-based router full-network block (OpenWrt / iKuai) + IPv4/IPv6 RouterOS block
		if strings.EqualFold(tgt, "REJECT") && (mac != "" || parsedIP != nil || len(v6List) > 0) {
			routerBlocks = append(routerBlocks, RouterBlockTarget{
				MAC:   mac,
				IP:    ip,
				Name:  mem.Name,
				Group: g.Name,
			})
			for _, v6 := range v6List {
				routerBlocks = append(routerBlocks, RouterBlockTarget{
					MAC:   mac,
					IP:    v6,
					Name:  mem.Name + "-v6",
					Group: g.Name,
				})
			}
		}
		if parsedIP != nil {
			if tgt == "" {
				delete(merged, ip)
			} else {
				merged[ip] = tgt
			}
		}
		for _, v6 := range v6List {
			if tgt == "" {
				delete(merged, v6)
			} else {
				merged[v6] = tgt
			}
		}
	}

	// Universal router-level full-network block sync (RouterOS / OpenWrt / iKuai)
	go syncRouterDeviceGroupBlocks(routerBlocks)

	// Compute deterministic signature to skip unnecessary proxy reloads
	keys := make([]string, 0, len(merged))
	for k := range merged {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var sigBuilder strings.Builder
	for _, k := range keys {
		sigBuilder.WriteString(k + "=" + merged[k] + ";")
	}
	sig := sigBuilder.String()

	lastAppliedGroupMapMu.Lock()
	same := lastAppliedGroupInited && (sig == lastAppliedGroupSig)
	lastAppliedGroupMapMu.Unlock()
	if same {
		return
	}

	if err := applyClientPoliciesToGateway(merged); err != nil {
		return
	}
	lastAppliedGroupMapMu.Lock()
	lastAppliedGroupSig = sig
	lastAppliedGroupInited = true
	lastAppliedGroupMapMu.Unlock()
}

func startDeviceGroupWatcherLoop() {
	go func() {
		time.Sleep(5 * time.Second)
		reconcileDeviceGroupsAndForwards()
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			cfg := loadRouterAdapterConfig()
			if cfg.AutoSyncLeases && cfg.Password != "" {
				_, _, _ = syncRouterLeasesInternal(cfg)
			} else {
				reconcileDeviceGroupsAndForwards()
			}
		}
	}()
}

func handleDeviceGroupsAPI(w http.ResponseWriter, r *http.Request) {
	sub := strings.TrimPrefix(r.URL.Path, "/api/mam/device-groups")
	sub = strings.TrimPrefix(sub, "/")

	switch {
	case sub == "" && r.Method == http.MethodGet:
		st := loadDeviceGroupsState()
		rev := stateRevision(st)
		macIPs := collectLiveMACToIPMap()
		aliases := loadClientAliases()
		now := time.Now()

		type groupView struct {
			DeviceGroupDef
			EffectiveTarget string `json:"effective_target"`
			ScheduleActive  bool   `json:"schedule_active"`
			MemberCount     int    `json:"member_count"`
		}
		cntByGrp := map[string]int{}
		for i := range st.Members {
			if live := macIPs[normalizeMAC(st.Members[i].MAC)]; live != "" {
				st.Members[i].LastIP = live
			}
			if st.Members[i].Name == "" && st.Members[i].LastIP != "" {
				st.Members[i].Name = aliases[st.Members[i].LastIP]
			}
			cntByGrp[st.Members[i].GroupID]++
		}
		var gViews []groupView
		for _, g := range st.Groups {
			eff, active := effectiveGroupTarget(g, now)
			gViews = append(gViews, groupView{
				DeviceGroupDef:  g,
				EffectiveTarget: eff,
				ScheduleActive:  active,
				MemberCount:     cntByGrp[g.ID],
			})
		}
		writeJSON(w, 200, map[string]any{
			"ok":            true,
			"groups":        gViews,
			"members":       st.Members,
			"live_arp":      macIPs,
			"router_status": getRouterBlockSyncStatus(),
			"revision":      rev,
		})

	case sub == "" && (r.Method == http.MethodPut || r.Method == http.MethodPost):
		var payload struct {
			DeviceGroupsState
			BaseRevision string `json:"base_revision"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 256*1024)).Decode(&payload); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "请求 JSON 无效"})
			return
		}
		incoming := payload.DeviceGroupsState
		if len(incoming.Groups) == 0 {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "至少保留一个默认分组"})
			return
		}
		for i := range incoming.Members {
			incoming.Members[i].MAC = normalizeMAC(incoming.Members[i].MAC)
		}
		deviceGroupsMu.Lock()
		if staleStateRevision(loadDeviceGroupsState(), payload.BaseRevision) {
			deviceGroupsMu.Unlock()
			writeJSON(w, 409, map[string]any{"ok": false, "code": "revision_conflict", "error": "设备分组已被其他页面修改，请刷新后重试"})
			return
		}
		err := saveDeviceGroupsState(incoming)
		saved := loadDeviceGroupsState()
		deviceGroupsMu.Unlock()
		if err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		lastAppliedGroupMapMu.Lock()
		lastAppliedGroupSig = ""
		lastAppliedGroupInited = false
		lastAppliedGroupMapMu.Unlock()
		reconcileDeviceGroupsAndForwards()
		writeJSON(w, 200, map[string]any{"ok": true, "revision": stateRevision(saved)})

	case sub == "assign" && r.Method == http.MethodPost:
		var req struct {
			MAC     string `json:"mac"`
			IP      string `json:"ip"`
			Name    string `json:"name"`
			GroupID string `json:"group_id"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 32*1024)).Decode(&req); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "invalid json"})
			return
		}
		mac := normalizeMAC(req.MAC)
		ip := strings.TrimSpace(req.IP)
		if mac == "" && ip == "" {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "MAC 或 IP 不能为空"})
			return
		}
		if mac == "" {
			mac = "IP-" + ip
		}
		deviceGroupsMu.Lock()
		st := loadDeviceGroupsState()
		found := false
		for i := range st.Members {
			if normalizeMAC(st.Members[i].MAC) == mac {
				if req.GroupID == "" || req.GroupID == "default" {
					st.Members = append(st.Members[:i], st.Members[i+1:]...)
				} else {
					st.Members[i].GroupID = req.GroupID
					if ip != "" {
						st.Members[i].LastIP = ip
					}
					if req.Name != "" {
						st.Members[i].Name = req.Name
					}
					st.Members[i].UpdatedAt = time.Now().Format("2006-01-02 15:04:05")
				}
				found = true
				break
			}
		}
		if !found && req.GroupID != "" && req.GroupID != "default" {
			st.Members = append(st.Members, DeviceGroupMember{
				MAC:       mac,
				LastIP:    ip,
				Name:      strings.TrimSpace(req.Name),
				GroupID:   req.GroupID,
				UpdatedAt: time.Now().Format("2006-01-02 15:04:05"),
			})
		}
		err := saveDeviceGroupsState(st)
		deviceGroupsMu.Unlock()
		if err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		lastAppliedGroupMapMu.Lock()
		lastAppliedGroupSig = ""
		lastAppliedGroupInited = false
		lastAppliedGroupMapMu.Unlock()
		reconcileDeviceGroupsAndForwards()
		writeJSON(w, 200, map[string]any{"ok": true})

	case sub == "reconcile" && r.Method == http.MethodPost:
		lastAppliedGroupMapMu.Lock()
		lastAppliedGroupSig = ""
		lastAppliedGroupInited = false
		lastAppliedGroupMapMu.Unlock()
		reconcileDeviceGroupsAndForwards()
		writeJSON(w, 200, map[string]any{"ok": true})

	default:
		writeJSON(w, 404, map[string]any{"ok": false, "error": "unknown device-groups endpoint"})
	}
}
