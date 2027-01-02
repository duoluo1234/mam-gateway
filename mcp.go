package main

import (
	"context"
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
	"os/exec"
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
			Description: "检索实时 DNS 查询明细（含客户端 IP、查询类型、完整 CNAME/A/AAAA 应答、Fake-IP 标记与 0.01ms 耗时），支持按域名/IP/类型/状态筛选",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query":  map[string]any{"type": "string", "description": "域名、应答 IP 或客户端 IP 关键字（可选）"},
					"client": map[string]any{"type": "string", "description": "按客户端 IP 筛选（可选）"},
					"qtype":  map[string]any{"type": "string", "description": "按记录类型筛选：A / AAAA / HTTPS / OTHER（可选）"},
					"status": map[string]any{"type": "string", "enum": []string{"", "ok", "fakeip", "error"}, "description": "按状态筛选（可选）"},
					"limit":  map[string]any{"type": "integer", "description": "返回条数上限，默认 30，最大 150"},
				},
			},
		},
		{
			Name:        "mam_get_dns_rankings",
			Category:    "诊断查询",
			Description: "基于近期实时查询明细聚合 DNS 排行：热门域名(domain)、活跃设备(client)、最慢查询(slowest) 或 异常/NXDOMAIN(errors)",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"dim":   map[string]any{"type": "string", "enum": []string{"domain", "client", "slowest", "errors"}, "description": "排行维度，默认 domain"},
					"limit": map[string]any{"type": "integer", "description": "返回条数，默认 15，最大 50"},
				},
			},
		},
		{
			Name:        "mam_dataplane_status",
			Category:    "诊断查询",
			Description: "查看数据面模式（TUN / TPROXY）、底层后端（nft / iptables）、内核 TPROXY 能力、端口监听与活跃代理核心",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			Name:        "mam_dns_learner_status",
			Category:    "诊断查询",
			Description: "查询白盒 DNS 路由自动学习状态（记忆直连/代理/纠偏层条目数与命中明细），支持按域名检索排查误学习",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query": map[string]any{"type": "string", "description": "域名关键字（可选）"},
					"limit": map[string]any{"type": "integer", "description": "返回条目上限，默认 30，最大 100"},
				},
			},
		},
		{
			Name:        "mam_get_service_logs",
			Category:    "诊断查询",
			Description: "读取白名单核心服务最近日志（自动适配 systemd/OpenWrt procd 并脱敏），支持按关键字/告警过滤，用于 AI 定位断流或报错根因",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"service"},
				"properties": map[string]any{
					"service": map[string]any{"type": "string", "enum": []string{"mosdns", "mihomo", "sing-box", "mam-ecmp", "mam-panel"}, "description": "目标核心服务名"},
					"lines":   map[string]any{"type": "integer", "description": "拉取末尾行数（10~200），默认 60"},
					"filter":  map[string]any{"type": "string", "description": "可选关键字过滤（如 error / warn / timeout）"},
				},
			},
		},
		{
			Name:        "mam_diagnose_bundle",
			Category:    "诊断查询",
			Description: "一键生成 AI 排障诊断包：聚合系统状态、核心服务健康、网络医生体检、数据面状态、近期 DNS 异常/慢查询与服务告警摘要，一次调用即可定位大多数网关故障",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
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
			Description: "执行一键全链路网络医生体检（11 项核心引擎/DNS 分流与泄漏/路由/节点/证书/安全基线检查），返回综合健康分与修复建议",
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
		{
			Name:        "mam_flush_dns_cache",
			Category:    "受控操作",
			WriteOp:     true,
			Description: "清空 MosDNS 内存缓存（用于排查 DNS 污染或规则更新后残留旧记录）",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			Name:        "mam_restart_core",
			Category:    "受控操作",
			WriteOp:     true,
			Description: "安全重启指定白名单核心服务（仅允许 mosdns / mihomo / sing-box / mam-ecmp，禁止重启面板或系统服务）",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"service"},
				"properties": map[string]any{
					"service": map[string]any{"type": "string", "enum": []string{"mosdns", "mihomo", "sing-box", "mam-ecmp"}, "description": "要重启的核心服务"},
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
		q := mcpArgString(args, "query")
		client := mcpArgString(args, "client")
		qtype := mcpArgString(args, "qtype")
		status := mcpArgString(args, "status")
		limit := mcpArgInt(args, "limit", 30, 1, 150)
		globalDNSQueryLog.ensureConfigLoaded()
		entries, total, avgMs, subMs := globalDNSQueryLog.snapshot(limit, q, client, status, qtype)
		globalDNSQueryLog.mu.Lock()
		snState := globalDNSQueryLog.snifferState
		snErr := globalDNSQueryLog.snifferError
		globalDNSQueryLog.mu.Unlock()
		return map[string]any{
			"engine":        "mosdns",
			"active":        readMosDNSActiveCached() == "active",
			"enabled":       globalDNSQueryLog.enabled.Load(),
			"sniffer_state": snState,
			"sniffer_error": snErr,
			"total":         total,
			"avg_ms":        avgMs,
			"sub_ms_count":  subMs,
			"entries":       entries,
			"metrics":       getMosDNSMetrics(),
		}, false

	case "mam_get_dns_rankings", "ldm_get_dns_rankings":
		dim := strings.ToLower(mcpArgString(args, "dim"))
		if dim == "" {
			dim = "domain"
		}
		limit := mcpArgInt(args, "limit", 15, 1, 50)
		globalDNSQueryLog.ensureConfigLoaded()
		entries, total, avgMs, subMs := globalDNSQueryLog.snapshot(dnsQueryLogRingCap, "", "", "", "")
		return map[string]any{
			"engine":       "mosdns",
			"dim":          dim,
			"total":        total,
			"avg_ms":       avgMs,
			"sub_ms_count": subMs,
			"ranking":      buildMCPDNSRanking(entries, dim, limit),
			"metrics":      getMosDNSMetrics(),
		}, false

	case "mam_dataplane_status":
		cfg := loadDataPlaneConfig()
		cap := probeTProxyCapability()
		return map[string]any{
			"config":      cfg,
			"capability":  cap,
			"active_core": getBackendInfo().Active,
		}, false

	case "mam_dns_learner_status":
		q := strings.ToLower(mcpArgString(args, "query"))
		limit := mcpArgInt(args, "limit", 30, 1, 100)
		dnsLearnerMu.Lock()
		st := loadDNSLearnerStateLocked()
		dnsLearnerMu.Unlock()
		counts := map[string]int{"direct": 0, "proxy": 0, "override": 0}
		matched := make([]*LearnedEntry, 0, limit)
		for _, e := range st.Entries {
			if e == nil {
				continue
			}
			counts[e.Category]++
			if q != "" && !strings.Contains(strings.ToLower(e.Domain), q) && !strings.Contains(strings.ToLower(e.Category), q) {
				continue
			}
			matched = append(matched, e)
		}
		sort.Slice(matched, func(i, j int) bool { return matched[i].LastHit > matched[j].LastHit })
		if len(matched) > limit {
			matched = matched[:limit]
		}
		return map[string]any{
			"counts":            counts,
			"override_pending":  len(st.OverrideCandidates),
			"seen_hashes":       len(st.SeenLogHashes),
			"ttl_seconds":       st.TTLSeconds,
			"max_entries":       st.MaxEntries,
			"override_min_hits": st.OverrideMinHits,
			"entries":           matched,
		}, false

	case "mam_get_service_logs":
		svc := mcpArgString(args, "service")
		lines := mcpArgInt(args, "lines", 60, 10, 200)
		filter := mcpArgString(args, "filter")
		logLines, err := readMCPServiceLogs(svc, lines, filter)
		if err != nil {
			return map[string]any{"error": err.Error()}, true
		}
		return map[string]any{
			"service": svc,
			"filter":  filter,
			"count":   len(logLines),
			"lines":   logLines,
		}, false

	case "mam_diagnose_bundle":
		return buildMCPDiagnoseBundle(), false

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

	case "mam_flush_dns_cache":
		if !allowWrite {
			return map[string]any{"error": "write operations are disabled in MCP config"}, true
		}
		resp, err := httpClient.Get(strings.TrimRight(*mosdnsAPI, "/") + "/plugins/lazy_cache/flush")
		if err != nil {
			return map[string]any{"error": fmt.Sprintf("flush mosdns cache failed: %v", err)}, true
		}
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		if resp.StatusCode >= 400 {
			return map[string]any{"error": fmt.Sprintf("mosdns cache flush returned HTTP %d", resp.StatusCode)}, true
		}
		return map[string]any{"ok": true, "message": "MosDNS 缓存已清空"}, false

	case "mam_restart_core":
		if !allowWrite {
			return map[string]any{"error": "write operations are disabled in MCP config"}, true
		}
		svc := mcpArgString(args, "service")
		allowed := map[string]bool{"mosdns": true, "mihomo": true, "sing-box": true, "mam-ecmp": true}
		if !allowed[svc] {
			return map[string]any{"error": "invalid or forbidden service: " + svc}, true
		}
		out, err := systemctlTimeout(30*time.Second, "restart", svc+".service")
		if err != nil {
			return map[string]any{"error": fmt.Sprintf("restart %s failed: %v (%s)", svc, err, strings.TrimSpace(string(out)))}, true
		}
		return map[string]any{"ok": true, "service": svc, "restarted": true}, false

	default:
		return map[string]any{"error": "unknown tool: " + name}, true
	}
}

func buildMCPDNSRanking(entries []DNSQueryLogEntry, dim string, limit int) []map[string]any {
	type agg struct {
		key   string
		count int
		maxMs float64
		sumMs float64
		msCnt int
	}
	switch dim {
	case "slowest":
		sorted := make([]DNSQueryLogEntry, 0, len(entries))
		for _, e := range entries {
			if e.ElapsedMs >= 0 {
				sorted = append(sorted, e)
			}
		}
		sort.Slice(sorted, func(i, j int) bool { return sorted[i].ElapsedMs > sorted[j].ElapsedMs })
		if len(sorted) > limit {
			sorted = sorted[:limit]
		}
		out := make([]map[string]any, 0, len(sorted))
		for _, e := range sorted {
			out = append(out, map[string]any{
				"domain":      e.Domain,
				"qtype":       e.QType,
				"client_ip":   e.ClientIP,
				"rcode":       e.RCode,
				"answer_text": e.AnswerText,
				"elapsed_ms":  e.ElapsedMs,
			})
		}
		return out
	case "errors":
		m := map[string]*agg{}
		for _, e := range entries {
			if e.RCode == "NOERROR" {
				continue
			}
			k := e.Domain + " [" + e.RCode + "]"
			a := m[k]
			if a == nil {
				a = &agg{key: k}
				m[k] = a
			}
			a.count++
		}
		arr := make([]*agg, 0, len(m))
		for _, a := range m {
			arr = append(arr, a)
		}
		sort.Slice(arr, func(i, j int) bool { return arr[i].count > arr[j].count })
		if len(arr) > limit {
			arr = arr[:limit]
		}
		out := make([]map[string]any, 0, len(arr))
		for _, a := range arr {
			out = append(out, map[string]any{"key": a.key, "count": a.count})
		}
		return out
	default: // "domain" or "client"
		m := map[string]*agg{}
		for _, e := range entries {
			k := e.Domain
			if dim == "client" {
				k = e.ClientIP
			}
			if k == "" {
				continue
			}
			a := m[k]
			if a == nil {
				a = &agg{key: k}
				m[k] = a
			}
			a.count++
			if e.ElapsedMs >= 0 {
				a.sumMs += e.ElapsedMs
				a.msCnt++
				if e.ElapsedMs > a.maxMs {
					a.maxMs = e.ElapsedMs
				}
			}
		}
		arr := make([]*agg, 0, len(m))
		for _, a := range m {
			arr = append(arr, a)
		}
		sort.Slice(arr, func(i, j int) bool { return arr[i].count > arr[j].count })
		if len(arr) > limit {
			arr = arr[:limit]
		}
		out := make([]map[string]any, 0, len(arr))
		for _, a := range arr {
			avg := 0.0
			if a.msCnt > 0 {
				avg = float64(int((a.sumMs/float64(a.msCnt))*100)) / 100
			}
			out = append(out, map[string]any{"key": a.key, "count": a.count, "avg_ms": avg, "max_ms": a.maxMs})
		}
		return out
	}
}

var mcpSecretRedactor = regexp.MustCompile(`(?i)(Bearer\s+[A-Za-z0-9._-]+|(?:password|secret|token|apikey|api_key)\s*[:=]\s*"?[^\s"',;]+)`)

func readMCPServiceLogs(svc string, lines int, filter string) ([]string, error) {
	allowed := map[string]bool{
		"mosdns": true, "mihomo": true, "sing-box": true, "mam-ecmp": true, "mam-panel": true,
	}
	if !allowed[svc] {
		return nil, fmt.Errorf("unsupported service: %s", svc)
	}
	if lines < 10 {
		lines = 10
	}
	if lines > 200 {
		lines = 200
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "journalctl", "-u", svc+".service", "-n", fmt.Sprintf("%d", lines), "--no-pager").CombinedOutput()
	if err != nil {
		// Fallback to OpenWrt/Docker log file
		if b, ferr := os.ReadFile("/var/log/mam/" + svc + ".log"); ferr == nil {
			out = b
		} else {
			return nil, fmt.Errorf("read %s logs failed: %v", svc, err)
		}
	}
	rawLines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
	if len(rawLines) > lines {
		rawLines = rawLines[len(rawLines)-lines:]
	}
	fl := strings.ToLower(strings.TrimSpace(filter))
	res := make([]string, 0, len(rawLines))
	for _, ln := range rawLines {
		ln = strings.TrimSpace(ln)
		if ln == "" {
			continue
		}
		if fl != "" && !strings.Contains(strings.ToLower(ln), fl) {
			continue
		}
		res = append(res, mcpSecretRedactor.ReplaceAllString(ln, "[REDACTED]"))
	}
	return res, nil
}

func buildMCPDiagnoseBundle() map[string]any {
	totalMB, usedMB := readMemInfo()
	load1, uptimeSec := readLoadAndUptime()
	backend := getBackendInfo()
	dpCfg := loadDataPlaneConfig()
	dpCap := probeTProxyCapability()

	svcs := map[string]string{}
	for _, s := range []string{"mosdns", "mihomo", "sing-box", "mam-ecmp", "mam-panel"} {
		out, err := systemctlTimeout(3*time.Second, "is-active", s+".service")
		if err == nil {
			svcs[s] = strings.TrimSpace(string(out))
		} else {
			svcs[s] = "inactive"
		}
	}

	globalDNSQueryLog.ensureConfigLoaded()
	errEntries, totalDNS, avgMs, subMs := globalDNSQueryLog.snapshot(15, "", "", "error", "")
	allDNS, _, _, _ := globalDNSQueryLog.snapshot(dnsQueryLogRingCap, "", "", "", "")
	slowDNS := buildMCPDNSRanking(allDNS, "slowest", 10)

	recentWarns := map[string][]string{}
	for _, s := range []string{"mosdns", "mihomo", "mam-ecmp"} {
		if lns, err := readMCPServiceLogs(s, 80, "warn"); err == nil && len(lns) > 0 {
			if len(lns) > 10 {
				lns = lns[len(lns)-10:]
			}
			recentWarns[s] = lns
		}
	}

	return map[string]any{
		"generated_at": time.Now().Format(time.RFC3339),
		"version":      panelVersion,
		"system": map[string]any{
			"cpus":         runtime.NumCPU(),
			"mem_used_mb":  usedMB,
			"mem_total_mb": totalMB,
			"load1":        load1,
			"uptime_sec":   uptimeSec,
		},
		"services":    svcs,
		"active_core": backend.Active,
		"dataplane": map[string]any{
			"mode":       dpCfg.Mode,
			"backend":    dpCap.Backend,
			"supported":  dpCap.Supported,
			"tproxy_port": dpCfg.TProxyPort,
		},
		"dns_summary": map[string]any{
			"total_observed": totalDNS,
			"avg_ms":         avgMs,
			"sub_ms_count":   subMs,
			"recent_errors":  errEntries,
			"slowest_top10":  slowDNS,
		},
		"network_doctor": runNetworkDoctor(),
		"recent_warns":   recentWarns,
	}
}
