package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	mcpStateFile       = "/etc/mihomo/mcp-state.json"
	mcpProtocolVersion = "2024-11-05"
	defaultMCPTokenTTL = 720 // 30 days
	maxMCPTokenTTL     = 8760
)

var (
	mcpMu       sync.Mutex
	mcpIPv4Full = regexp.MustCompile(`^\d{1,3}(\.\d{1,3}){3}$`)
)

type MCPConfig struct {
	Enabled       bool   `json:"enabled"`
	AllowWrite    bool   `json:"allow_write"`
	Token         string `json:"token"`
	TokenIssuedAt int64  `json:"token_issued_at,omitempty"`
	TokenTTLHours int    `json:"token_ttl_hours,omitempty"`
}

type mcpToolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	WriteOp     bool           `json:"-"`
	Category    string         `json:"-"`
}

func generateMCPToken() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("无法生成安全的 MCP 随机令牌: %w", err)
	}
	return "mam_" + hex.EncodeToString(b), nil
}

func normalizeMCPTokenTTL(hours int) int {
	if hours <= 0 {
		return defaultMCPTokenTTL
	}
	if hours > maxMCPTokenTTL {
		return maxMCPTokenTTL
	}
	return hours
}

func mcpTokenExpiresAt(cfg MCPConfig) int64 {
	return cfg.TokenIssuedAt + int64(normalizeMCPTokenTTL(cfg.TokenTTLHours))*3600
}

func loadMCPConfigLocked() MCPConfig {
	cfg := MCPConfig{
		Enabled:       true,
		AllowWrite:    false,
		TokenTTLHours: defaultMCPTokenTTL,
	}
	if b, err := os.ReadFile(mcpStateFile); err == nil {
		_ = json.Unmarshal(b, &cfg)
	}
	cfg.TokenTTLHours = normalizeMCPTokenTTL(cfg.TokenTTLHours)
	now := time.Now().Unix()
	changed := false
	rotate := func() {
		tok, err := generateMCPToken()
		if err != nil {
			cfg.Enabled = false
			return
		}
		cfg.Token = tok
		cfg.TokenIssuedAt = now
		changed = true
	}
	if strings.TrimSpace(cfg.Token) == "" {
		rotate()
	}
	if cfg.TokenIssuedAt <= 0 {
		cfg.TokenIssuedAt = now
		changed = true
	}
	if now >= mcpTokenExpiresAt(cfg) {
		rotate()
	}
	if changed && cfg.Token != "" {
		_ = saveMCPConfigLocked(cfg)
	}
	return cfg
}

func saveMCPConfigLocked(cfg MCPConfig) error {
	if err := os.MkdirAll(filepath.Dir(mcpStateFile), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(mcpStateFile, append(b, '\n'), 0o600)
}

func allMCPTools() []mcpToolDef {
	return []mcpToolDef{
		{
			Name:        "mam_overview",
			Category:    "诊断查询",
			Description: "获取 m@m 网关总览：运行状态、分核 CPU/内存占用、实时全屋流量与网络优化健康分",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			Name:        "mam_list_groups_and_nodes",
			Category:    "诊断查询",
			Description: "列出所有地区策略组、当前选中节点、实时延迟及候选节点清单（强制脱敏密钥与订阅）",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			Name:        "mam_query_dns_logs",
			Category:    "诊断查询",
			Description: "按域名或客户端 IP 检索最近 DNS 解析审计日志（完整 IPv4 自动精确匹配，残缺网段模糊匹配）",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query": map[string]any{"type": "string", "description": "域名关键字或客户端 IP（可选）"},
					"limit": map[string]any{"type": "integer", "description": "返回条数上限，默认 30，最大 150"},
				},
			},
		},
		{
			Name:        "mam_get_dns_rankings",
			Category:    "诊断查询",
			Description: "获取 DNS 审计排行：热门域名(domain)、活跃设备(client) 或最慢查询(slowest)",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"dim":   map[string]any{"type": "string", "enum": []string{"domain", "client", "slowest"}, "description": "排行维度，默认 domain"},
					"limit": map[string]any{"type": "integer", "description": "返回条数，默认 15，最大 50"},
				},
			},
		},
		{
			Name:        "mam_query_connections",
			Category:    "诊断查询",
			Description: "按主机域名、来源设备 IP 或出口节点筛选 Mihomo 实时活跃连接",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query": map[string]any{"type": "string", "description": "域名、来源 IP 或节点关键字（可选）"},
					"limit": map[string]any{"type": "integer", "description": "返回条数上限，默认 30，最大 100"},
				},
			},
		},
		{
			Name:        "mam_ecmp_status",
			Category:    "诊断查询",
			Description: "查看原生 ECMP 4 路快路竞速通道的实时快路命中率、最小/均/最大 RTT 与活跃连接数",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			Name:        "mam_list_clients",
			Category:    "诊断查询",
			Description: "列出局域网设备 IP、备注名、在线状态、活跃连接、累计流量与当前设备分流策略",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			Name:        "mam_network_doctor",
			Category:    "诊断查询",
			Description: "执行一键全链路网络医生体检（8 项核心引擎/DNS/路由/分流/节点/证书检查），返回综合健康分与修复建议",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			Name:        "mam_trace_traffic",
			Category:    "诊断查询",
			Description: "对指定域名或 IP 执行 5 步全链路流量追踪（设备策略 → MosDNS 解析 → 代理规则命中 → 节点链路 → HTTPS 连通性实测）",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"target"},
				"properties": map[string]any{
					"target":    map[string]any{"type": "string", "description": "要追踪的域名、URL 或 IP，如 www.youtube.com"},
					"client_ip": map[string]any{"type": "string", "description": "可选：指定内网设备 IP 以模拟该设备的分组/专属策略"},
				},
			},
		},
		{
			Name:        "mam_switch_node",
			Category:    "受控操作",
			WriteOp:     true,
			Description: "切换指定策略组（如 🇯🇵 日本节点）当前使用的落地节点",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"group", "node"},
				"properties": map[string]any{
					"group": map[string]any{"type": "string", "description": "策略组名称，如 🇯🇵 日本节点"},
					"node":  map[string]any{"type": "string", "description": "目标节点名称，如 ⚡ JP-ECMP-快路"},
				},
			},
		},
		{
			Name:        "mam_ecmp_probe",
			Category:    "受控操作",
			WriteOp:     true,
			Description: "对指定节点发起双峰延迟 + 自动路由分叉复核 ECMP 探测，判断是否值得启用 ECMP 竞速",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"node"},
				"properties": map[string]any{
					"node":   map[string]any{"type": "string", "description": "节点名称，如 JP-VLESS-Vision"},
					"rounds": map[string]any{"type": "integer", "description": "探测轮数（4~12），默认 8"},
				},
			},
		},
		{
			Name:        "mam_set_client_policy",
			Category:    "受控操作",
			WriteOp:     true,
			Description: "为指定局域网 IPv4 设备设置独立分流策略（DIRECT / 地区组名，留空恢复默认规则分流）并热重载",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"ip"},
				"properties": map[string]any{
					"ip":     map[string]any{"type": "string", "description": "局域网设备 IPv4，如 192.168.0.24"},
					"target": map[string]any{"type": "string", "description": "目标策略，如 DIRECT / 🇭🇰 香港节点；空字符串表示恢复默认分流"},
				},
			},
		},
	}
}

func visibleMCPTools(allowWrite bool) []mcpToolDef {
	var out []mcpToolDef
	for _, t := range allMCPTools() {
		if t.WriteOp && !allowWrite {
			continue
		}
		out = append(out, t)
	}
	return out
}

func handleMCPConfigAPI(w http.ResponseWriter, r *http.Request) {
	mcpMu.Lock()
	cfg := loadMCPConfigLocked()
	if r.Method == http.MethodGet {
		mcpMu.Unlock()
		toolsInfo := make([]map[string]any, 0, len(allMCPTools()))
		for _, t := range allMCPTools() {
			toolsInfo = append(toolsInfo, map[string]any{
				"name":        t.Name,
				"category":    t.Category,
				"write_op":    t.WriteOp,
				"description": t.Description,
				"active":      cfg.Enabled && (!t.WriteOp || cfg.AllowWrite),
			})
		}
		tokenOut := maskSecret(cfg.Token)
		masked := true
		if r.URL.Query().Get("reveal") == "1" && isAuthEnabledAndVerified(r) {
			tokenOut = cfg.Token
			masked = false
		}
		writeJSON(w, 200, map[string]any{
			"ok":               true,
			"enabled":          cfg.Enabled,
			"allow_write":      cfg.AllowWrite,
			"token":            tokenOut,
			"token_masked":     masked,
			"token_issued_at":  cfg.TokenIssuedAt,
			"token_expires_at": mcpTokenExpiresAt(cfg),
			"token_ttl_hours":  cfg.TokenTTLHours,
			"endpoint":         "/mcp",
			"tools":            toolsInfo,
		})
		return
	}
	if r.Method != http.MethodPost {
		mcpMu.Unlock()
		writeJSON(w, 405, map[string]any{"ok": false, "error": "GET/POST only"})
		return
	}
	var req struct {
		Enabled       *bool `json:"enabled"`
		AllowWrite    *bool `json:"allow_write"`
		Rotate        bool  `json:"rotate_token"`
		TokenTTLHours *int  `json:"token_ttl_hours"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		mcpMu.Unlock()
		writeJSON(w, 400, map[string]any{"ok": false, "error": "invalid json"})
		return
	}
	if req.Enabled != nil {
		cfg.Enabled = *req.Enabled
	}
	if req.AllowWrite != nil {
		cfg.AllowWrite = *req.AllowWrite
	}
	if req.TokenTTLHours != nil {
		ttl := normalizeMCPTokenTTL(*req.TokenTTLHours)
		if ttl != cfg.TokenTTLHours {
			cfg.TokenTTLHours = ttl
			cfg.TokenIssuedAt = time.Now().Unix()
		}
	}
	if req.Rotate {
		tok, terr := generateMCPToken()
		if terr != nil {
			mcpMu.Unlock()
			writeJSON(w, 500, map[string]any{"ok": false, "error": terr.Error()})
			return
		}
		cfg.Token = tok
		cfg.TokenIssuedAt = time.Now().Unix()
	}
	err := saveMCPConfigLocked(cfg)
	mcpMu.Unlock()
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	tokenOut := maskSecret(cfg.Token)
	masked := true
	if isAuthEnabledAndVerified(r) {
		tokenOut = cfg.Token
		masked = false
	}
	writeJSON(w, 200, map[string]any{
		"ok":               true,
		"enabled":          cfg.Enabled,
		"allow_write":      cfg.AllowWrite,
		"token":            tokenOut,
		"token_masked":     masked,
		"token_issued_at":  cfg.TokenIssuedAt,
		"token_expires_at": mcpTokenExpiresAt(cfg),
		"token_ttl_hours":  cfg.TokenTTLHours,
	})
}

func checkMCPAuth(r *http.Request, expectedToken string) bool {
	if expectedToken == "" {
		return false
	}
	got := ""
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if strings.HasPrefix(strings.ToLower(auth), "bearer ") {
		got = strings.TrimSpace(auth[7:])
	}
	if got == "" {
		got = strings.TrimSpace(r.Header.Get("X-MCP-Token"))
	}
	return len(got) == len(expectedToken) && subtle.ConstantTimeCompare([]byte(got), []byte(expectedToken)) == 1
}

type jsonRPCReq struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

func writeJSONRPCResult(w http.ResponseWriter, id any, result any) {
	writeJSON(w, 200, map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"result":  result,
	})
}

func writeJSONRPCError(w http.ResponseWriter, id any, code int, msg string) {
	writeJSON(w, 200, map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"error": map[string]any{
			"code":    code,
			"message": msg,
		},
	})
}

func handleMCPEndpoint(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-MCP-Token, Mcp-Session-Id")
	w.Header().Set("Access-Control-Allow-Methods", "POST, GET, OPTIONS")
	if r.Method == http.MethodOptions {
		w.WriteHeader(204)
		return
	}

	mcpMu.Lock()
	cfg := loadMCPConfigLocked()
	mcpMu.Unlock()

	if !cfg.Enabled {
		writeJSON(w, 503, map[string]any{"ok": false, "error": "MCP server is disabled"})
		return
	}
	if !checkMCPAuth(r, cfg.Token) {
		writeJSON(w, 401, map[string]any{"ok": false, "error": "unauthorized: missing or invalid Bearer token"})
		return
	}
	if r.Method == http.MethodGet {
		writeJSON(w, 200, map[string]any{
			"name":            "mam-gateway-mcp",
			"version":         "1.0.0",
			"protocolVersion": mcpProtocolVersion,
			"allow_write":     cfg.AllowWrite,
			"tools_count":     len(visibleMCPTools(cfg.AllowWrite)),
		})
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST required for MCP JSON-RPC"})
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeJSONRPCError(w, nil, -32700, "read body failed")
		return
	}
	var req jsonRPCReq
	if err := json.Unmarshal(body, &req); err != nil {
		writeJSONRPCError(w, nil, -32700, "invalid JSON-RPC request")
		return
	}

	switch req.Method {
	case "initialize":
		writeJSONRPCResult(w, req.ID, map[string]any{
			"protocolVersion": mcpProtocolVersion,
			"capabilities": map[string]any{
				"tools": map[string]any{"listChanged": false},
			},
			"serverInfo": map[string]any{
				"name":    "mam-gateway-mcp",
				"version": "1.0.0",
			},
		})
	case "notifications/initialized":
		w.WriteHeader(202)
	case "ping":
		writeJSONRPCResult(w, req.ID, map[string]any{})
	case "tools/list":
		writeJSONRPCResult(w, req.ID, map[string]any{
			"tools": visibleMCPTools(cfg.AllowWrite),
		})
	case "tools/call":
		var p struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			writeJSONRPCError(w, req.ID, -32602, "invalid tools/call params")
			return
		}
		t0 := time.Now()
		out, isErr := executeMCPTool(p.Name, p.Arguments, cfg.AllowWrite)
		status := 200
		if isErr {
			status = 500
		}
		appendAuditLog(AuditLogEntry{
			Time:       t0.Format("2006-01-02 15:04:05"),
			TS:         t0.Unix(),
			IP:         clientRemoteIP(r),
			Method:     "MCP",
			Path:       "/mcp/" + strings.NewReplacer("\r", "", "\n", "").Replace(p.Name),
			Status:     status,
			DurationMs: time.Since(t0).Milliseconds(),
		})
		txtBytes, _ := json.MarshalIndent(out, "", "  ")
		writeJSONRPCResult(w, req.ID, map[string]any{
			"content": []map[string]any{
				{"type": "text", "text": string(txtBytes)},
			},
			"isError": isErr,
		})
	default:
		writeJSONRPCError(w, req.ID, -32601, "method not found: "+req.Method)
	}
}

func mcpMatchQuery(text, q string) bool {
	q = strings.TrimSpace(q)
	if q == "" {
		return true
	}
	if mcpIPv4Full.MatchString(q) {
		re := regexp.MustCompile(`(^|[^\d.])` + regexp.QuoteMeta(q) + `([^\d.]|$)`)
		return re.MatchString(text)
	}
	return strings.Contains(strings.ToLower(text), strings.ToLower(q))
}

func mcpArgString(args map[string]any, key string) string {
	if args == nil {
		return ""
	}
	if v, ok := args[key]; ok && v != nil {
		return strings.TrimSpace(fmt.Sprint(v))
	}
	return ""
}

func mcpArgInt(args map[string]any, key string, def, minV, maxV int) int {
	if args == nil {
		return def
	}
	v, ok := args[key]
	if !ok || v == nil {
		return def
	}
	var n int
	switch x := v.(type) {
	case float64:
		n = int(x)
	case int:
		n = x
	default:
		return def
	}
	if n < minV {
		return minV
	}
	if n > maxV {
		return maxV
	}
	return n
}

func executeMCPTool(name string, args map[string]any, allowWrite bool) (any, bool) {
	switch name {
	case "mam_overview", "ldm_overview":
		totalMB, usedMB := readMemInfo()
		load1, uptimeSec := readLoadAndUptime()
		cpuPct, procs := readCoreProcessStats(totalMB, load1)
		backend := getBackendInfo()
		netopt := inspectNetOpt("")
		trafficBarState.mu.Lock()
		tb := trafficBarState.latest
		trafficBarState.mu.Unlock()
		return map[string]any{
			"system": map[string]any{
				"cpus":         runtime.NumCPU(),
				"cpu_pct":      cpuPct,
				"mem_used_mb":  usedMB,
				"mem_total_mb": totalMB,
				"load1":        load1,
				"uptime_sec":   uptimeSec,
				"procs":        procs,
			},
			"backend":      backend,
			"traffic":      tb,
			"netopt_score": netopt.Score,
		}, false

	case "mam_list_groups_and_nodes", "ldm_list_groups_and_nodes":
		b, code, err := mihomoReq("GET", "/proxies", nil)
		if err != nil || code >= 400 {
			return map[string]any{"error": fmt.Sprintf("mihomo /proxies failed: %v (%d)", err, code)}, true
		}
		var raw struct {
			Proxies map[string]struct {
				Type    string   `json:"type"`
				Now     string   `json:"now"`
				All     []string `json:"all"`
				History []struct {
					Delay int `json:"delay"`
				} `json:"history"`
			} `json:"proxies"`
		}
		_ = json.Unmarshal(b, &raw)
		groups := []map[string]any{}
		for gName, p := range raw.Proxies {
			if len(p.All) == 0 || gName == "GLOBAL" {
				continue
			}
			dly := 0
			if nowP, ok := raw.Proxies[p.Now]; ok && len(nowP.History) > 0 {
				dly = nowP.History[len(nowP.History)-1].Delay
			}
			groups = append(groups, map[string]any{
				"group":    gName,
				"type":     p.Type,
				"now":      p.Now,
				"delay_ms": dly,
				"count":    len(p.All),
				"members":  p.All,
			})
		}
		sort.Slice(groups, func(i, j int) bool { return groups[i]["group"].(string) < groups[j]["group"].(string) })
		return map[string]any{"groups": groups, "count": len(groups)}, false

	case "mam_network_doctor":
		return runNetworkDoctor(), false

	case "mam_trace_traffic":
		target := mcpArgString(args, "target")
		clientIP := mcpArgString(args, "client_ip")
		res, err := runTrafficTrace(target, clientIP)
		if err != nil {
			return map[string]any{"error": err.Error()}, true
		}
		return res, false

	case "mam_query_dns_logs", "ldm_query_dns_logs":
		m := getMosDNSMetrics()
		return map[string]any{
			"engine":  "mosdns",
			"active":  readMosDNSActiveCached() == "active",
			"metrics": m,
		}, false

	case "mam_get_dns_rankings", "ldm_get_dns_rankings":
		return map[string]any{
			"engine":  "mosdns",
			"metrics": getMosDNSMetrics(),
		}, false

	case "mam_query_connections", "ldm_query_connections":
		q := mcpArgString(args, "query")
		limit := mcpArgInt(args, "limit", 30, 1, 100)
		b, code, err := mihomoReq("GET", "/connections", nil)
		if err != nil || code >= 400 {
			return map[string]any{"error": fmt.Sprintf("mihomo /connections failed: %v (%d)", err, code)}, true
		}
		var raw struct {
			DownloadTotal int64            `json:"downloadTotal"`
			UploadTotal   int64            `json:"uploadTotal"`
			Connections   []map[string]any `json:"connections"`
		}
		_ = json.Unmarshal(b, &raw)
		out := []map[string]any{}
		for _, c := range raw.Connections {
			m, _ := c["metadata"].(map[string]any)
			line := fmt.Sprintf("%v %v %v %v %v", m["host"], m["sourceIP"], m["destinationIP"], c["rule"], c["chains"])
			if !mcpMatchQuery(line, q) {
				continue
			}
			out = append(out, map[string]any{
				"host":      m["host"],
				"source_ip": m["sourceIP"],
				"dest_ip":   m["destinationIP"],
				"dest_port": m["destinationPort"],
				"network":   m["network"],
				"rule":      c["rule"],
				"chains":    c["chains"],
				"download":  c["download"],
				"upload":    c["upload"],
			})
			if len(out) >= limit {
				break
			}
		}
		return map[string]any{
			"query":          q,
			"matched":        len(out),
			"total_conns":    len(raw.Connections),
			"download_total": raw.DownloadTotal,
			"upload_total":   raw.UploadTotal,
			"connections":    out,
		}, false

	case "mam_ecmp_status", "ldm_ecmp_status":
		ecmpMu.Lock()
		st := loadECMPState()
		items := make([]map[string]any, 0, len(st.Items))
		totalActive := int64(0)
		for _, it := range st.Items {
			var snap ECMPStats
			if rt, ok := ecmpRuntimes[it.ID]; ok {
				snap = rt.snapshot()
				totalActive += snap.ActiveConns
			}
			items = append(items, map[string]any{
				"id":          it.ID,
				"name":        it.Name,
				"source_node": it.SourceNode,
				"group":       it.Group,
				"target":      fmt.Sprintf("%s:%d", it.TargetHost, it.TargetPort),
				"local_port":  it.LocalPort,
				"race_count":  it.RaceCount,
				"fast_ms":     it.FastMs,
				"enabled":     it.Enabled,
				"stats":       snap,
			})
		}
		ecmpMu.Unlock()
		return map[string]any{"active_conns": totalActive, "items": items}, false

	case "mam_list_clients", "ldm_list_clients":
		aliases := loadClientAliases()
		policies := loadClientPolicies()
		liveAgg := sampleClientProxyTrafficOnce()
		persisted, _ := getClientStatsSnapshot()
		byIP := map[string]map[string]any{}
		for ip, agg := range liveAgg {
			if isGatewaySelfIP(ip) {
				continue
			}
			rec := persisted[ip]
			byIP[ip] = map[string]any{
				"ip":           ip,
				"alias":        aliases[ip],
				"policy":       policies[ip],
				"active_conns": agg.ActiveConns,
				"download":     rec.ProxyDownload,
				"upload":       rec.ProxyUpload,
				"dns_queries":  rec.DNSQueries,
			}
		}
		for ip, rec := range persisted {
			if isGatewaySelfIP(ip) {
				continue
			}
			if _, ok := byIP[ip]; !ok {
				byIP[ip] = map[string]any{
					"ip":           ip,
					"alias":        aliases[ip],
					"policy":       policies[ip],
					"active_conns": 0,
					"download":     rec.ProxyDownload,
					"upload":       rec.ProxyUpload,
					"dns_queries":  rec.DNSQueries,
				}
			}
		}
		for ip, pol := range policies {
			if _, ok := byIP[ip]; !ok {
				byIP[ip] = map[string]any{"ip": ip, "alias": aliases[ip], "policy": pol, "active_conns": 0, "download": uint64(0), "upload": uint64(0), "dns_queries": uint64(0)}
			}
		}
		list := make([]map[string]any, 0, len(byIP))
		for _, v := range byIP {
			list = append(list, v)
		}
		sort.Slice(list, func(i, j int) bool { return list[i]["active_conns"].(int) > list[j]["active_conns"].(int) })
		return map[string]any{"count": len(list), "clients": list, "policy_options": availableClientPolicyOptions()}, false

	case "mam_switch_node", "ldm_switch_node":
		if !allowWrite {
			return map[string]any{"error": "write operations are disabled in MCP config"}, true
		}
		grp := mcpArgString(args, "group")
		node := mcpArgString(args, "node")
		if grp == "" || node == "" {
			return map[string]any{"error": "group and node are required"}, true
		}
		payload, _ := json.Marshal(map[string]string{"name": node})
		b, code, err := mihomoReq("PUT", "/proxies/"+url.PathEscape(grp), payload)
		if err != nil || code >= 400 {
			return map[string]any{"error": fmt.Sprintf("switch failed (%d): %s %v", code, strings.TrimSpace(string(b)), err)}, true
		}
		flushProxyConnectionsAsync()
		return map[string]any{"ok": true, "group": grp, "switched_to": node, "conns_flushed": true}, false

	case "mam_ecmp_probe", "ldm_ecmp_probe":
		if !allowWrite {
			return map[string]any{"error": "write operations are disabled in MCP config"}, true
		}
		nodeName := mcpArgString(args, "node")
		rounds := mcpArgInt(args, "rounds", 8, 4, 12)
		if nodeName == "" {
			return map[string]any{"error": "node is required"}, true
		}
		cands := discoverProviderNodes()
		var target *ecmpCandidateNode
		for i := range cands {
			if cands[i].Name == nodeName {
				target = &cands[i]
				break
			}
		}
		if target == nil {
			return map[string]any{"error": "node not found: " + nodeName}, true
		}
		res := probeNodeECMP(*target, detectPrimaryIPv4(), rounds)
		return res, false

	case "mam_set_client_policy", "ldm_set_client_policy":
		if !allowWrite {
			return map[string]any{"error": "write operations are disabled in MCP config"}, true
		}
		ip := mcpArgString(args, "ip")
		target := mcpArgString(args, "target")
		parsed := net.ParseIP(ip)
		if parsed == nil || parsed.To4() == nil {
			return map[string]any{"error": "invalid IPv4 address"}, true
		}
		ip = parsed.To4().String()

		clientPolicyMu.Lock()
		defer clientPolicyMu.Unlock()
		policies := loadClientPolicies()
		if target == "" {
			delete(policies, ip)
		} else {
			policies[ip] = target
		}
		if err := applyClientPoliciesToGateway(policies); err != nil {
			return map[string]any{"error": err.Error()}, true
		}
		if err := saveClientPolicies(policies); err != nil {
			return map[string]any{"error": err.Error()}, true
		}
		return map[string]any{"ok": true, "ip": ip, "policy": target}, false

	default:
		return map[string]any{"error": "unknown tool: " + name}, true
	}
}
