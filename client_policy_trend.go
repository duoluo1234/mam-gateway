package main

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	clientPoliciesFile    = "/etc/mihomo/client-policies.json"
	clientPolicyBeginMark = "  # BEGIN LDM-CLIENT-POLICIES"
	clientPolicyEndMark   = "  # END LDM-CLIENT-POLICIES"
	trafficTrendMaxPoints = 300 // 2s * 300 = 10 minutes
)

var (
	clientPolicyMu sync.Mutex

	trafficTrendState struct {
		mu           sync.Mutex
		points       []TrafficTrendPoint
		lastDNSTotal int64
		lastDNSTs    time.Time
		lastDNSQPS   float64
	}
)

type TrafficTrendPoint struct {
	TS      int64   `json:"ts"`
	UpBps   uint64  `json:"up_bps"`
	DownBps uint64  `json:"down_bps"`
	DNSQPS  float64 `json:"dns_qps"`
	Conns   int     `json:"conns"`
}

func sampleDNSQPS() float64 {
	m := getMosDNSMetrics()
	if m.QueryTotal <= 0 {
		return trafficTrendState.lastDNSQPS
	}
	now := time.Now()
	if !trafficTrendState.lastDNSTs.IsZero() && m.QueryTotal >= trafficTrendState.lastDNSTotal {
		dt := now.Sub(trafficTrendState.lastDNSTs).Seconds()
		if dt >= 1.0 {
			qps := float64(m.QueryTotal-trafficTrendState.lastDNSTotal) / dt
			if qps < 0 {
				qps = 0
			}
			trafficTrendState.lastDNSQPS = float64(int(qps*10+0.5)) / 10.0
			trafficTrendState.lastDNSTotal = m.QueryTotal
			trafficTrendState.lastDNSTs = now
		}
	} else {
		trafficTrendState.lastDNSTotal = m.QueryTotal
		trafficTrendState.lastDNSTs = now
	}
	return trafficTrendState.lastDNSQPS
}

func recordTrafficTrendPoint(snap TrafficBarSnapshot) {
	qps := sampleDNSQPS()
	pt := TrafficTrendPoint{
		TS:      snap.UpdatedAt,
		UpBps:   snap.UpBps,
		DownBps: snap.DownBps,
		DNSQPS:  qps,
		Conns:   snap.ConnsTotal,
	}
	trafficTrendState.mu.Lock()
	trafficTrendState.points = append(trafficTrendState.points, pt)
	if len(trafficTrendState.points) > trafficTrendMaxPoints {
		trafficTrendState.points = trafficTrendState.points[len(trafficTrendState.points)-trafficTrendMaxPoints:]
	}
	trafficTrendState.mu.Unlock()
	recordLongTermAnalyticsSample(snap)
}

func handleTrafficTrend(w http.ResponseWriter, r *http.Request) {
	trafficTrendState.mu.Lock()
	pts := make([]TrafficTrendPoint, len(trafficTrendState.points))
	copy(pts, trafficTrendState.points)
	trafficTrendState.mu.Unlock()
	writeJSON(w, 200, map[string]any{
		"ok":     true,
		"points": pts,
		"count":  len(pts),
	})
}

func loadClientPolicies() map[string]string {
	raw, err := os.ReadFile(clientPoliciesFile)
	if err != nil {
		return map[string]string{}
	}
	m := map[string]string{}
	if err := json.Unmarshal(raw, &m); err != nil {
		return map[string]string{}
	}
	return m
}

func saveClientPolicies(m map[string]string) error {
	if err := os.MkdirAll(filepath.Dir(clientPoliciesFile), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(clientPoliciesFile, append(b, '\n'), 0o600)
}

func isSafeYAMLRuleValue(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f || r == 0x85 || r == 0x2028 || r == 0x2029 || r == ',' {
			return false
		}
	}
	return true
}

func buildClientPolicyBlock(policies map[string]string) string {
	if len(policies) == 0 {
		return ""
	}
	ips := make([]string, 0, len(policies))
	for ip, tgt := range policies {
		if strings.TrimSpace(ip) != "" && strings.TrimSpace(tgt) != "" {
			ips = append(ips, ip)
		}
	}
	sort.Strings(ips)
	if len(ips) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString(clientPolicyBeginMark + "\n")
	for _, ip := range ips {
		tgt := strings.TrimSpace(policies[ip])
		parsed := net.ParseIP(ip)
		if !isSafeYAMLRuleValue(tgt) || parsed == nil {
			continue
		}
		normalized := parsed.String()
		bits := 128
		if v4 := parsed.To4(); v4 != nil {
			normalized = v4.String()
			bits = 32
		}
		// Quote YAML string safely so special characters/quotes cannot break YAML structure
		sb.WriteString(fmt.Sprintf("  - %q\n", fmt.Sprintf("SRC-IP-CIDR,%s/%d,%s", normalized, bits, tgt)))
	}
	sb.WriteString(clientPolicyEndMark + "\n")
	return sb.String()
}

func applyClientPoliciesToYAML(cfgText string, policies map[string]string) (string, error) {
	// Remove existing managed block if present
	if bIdx := strings.Index(cfgText, clientPolicyBeginMark); bIdx >= 0 {
		if eIdx := strings.Index(cfgText[bIdx:], clientPolicyEndMark); eIdx >= 0 {
			endPos := bIdx + eIdx + len(clientPolicyEndMark)
			if endPos < len(cfgText) && cfgText[endPos] == '\n' {
				endPos++
			}
			cfgText = cfgText[:bIdx] + cfgText[endPos:]
		}
	}
	block := buildClientPolicyBlock(policies)
	if block == "" {
		return cfgText, nil
	}
	marker := "\nrules:\n"
	idx := strings.Index(cfgText, marker)
	if idx < 0 {
		if strings.HasPrefix(cfgText, "rules:\n") {
			return "rules:\n" + block + cfgText[len("rules:\n"):], nil
		}
		return "", fmt.Errorf("rules section not found in mihomo config")
	}
	insertAt := idx + len(marker)
	return cfgText[:insertAt] + block + cfgText[insertAt:], nil
}

func kickProxyConnectionsForIPs(ips []string) {
	if len(ips) == 0 {
		return
	}
	ipSet := map[string]bool{}
	for _, ip := range ips {
		if s := strings.TrimSpace(ip); s != "" {
			ipSet[s] = true
		}
	}
	b, code, err := mihomoReq("GET", "/connections", nil)
	if err != nil || code != 200 {
		return
	}
	var resp struct {
		Connections []struct {
			ID       string `json:"id"`
			Metadata struct {
				SourceIP string `json:"sourceIP"`
			} `json:"metadata"`
		} `json:"connections"`
	}
	if json.Unmarshal(b, &resp) != nil {
		return
	}
	for _, c := range resp.Connections {
		if c.ID != "" && ipSet[strings.TrimSpace(c.Metadata.SourceIP)] {
			_, _, _ = mihomoReq("DELETE", "/connections/"+url.PathEscape(c.ID), nil)
		}
	}
}

// applyClientPoliciesToGateway runs one read-modify-apply transaction for the
// managed client-policy block. Callers serialize policy mutations with
// clientPolicyMu; this helper adds the Mihomo config transaction lock and avoids
// flushing unrelated LAN connections by surgically closing only affected IPs.
func applyClientPoliciesToGateway(policies map[string]string) error {
	mihomoTxnMu.Lock()
	defer mihomoTxnMu.Unlock()
	rawCfg, err := os.ReadFile(*mihomoCfgPath)
	if err != nil {
		return err
	}
	newCfg, err := applyClientPoliciesToYAML(string(rawCfg), policies)
	if err != nil {
		return err
	}
	if newCfg == string(rawCfg) {
		return nil
	}
	if err := applyConfigWithRollbackOpts(newCfg, false); err != nil {
		return err
	}
	affected := make([]string, 0, len(policies))
	for ip := range policies {
		affected = append(affected, ip)
	}
	go kickProxyConnectionsForIPs(affected)
	go syncDirectClientsToMosDNS()
	return nil
}

func availableClientPolicyOptions() []string {
	return []string{
		"DIRECT",
		"🚀 默认代理",
		"🇯🇵 日本节点",
		"🇭🇰 香港节点",
		"🇸🇬 新加坡节点",
		"🇹🇼 台湾节点",
		"🇺🇸 美国节点",
	}
}

func handleClientPolicySave(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	var req struct {
		IP     string `json:"ip"`
		Target string `json:"target"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "invalid json"})
		return
	}
	req.IP = strings.TrimSpace(req.IP)
	req.Target = strings.TrimSpace(req.Target)
	if req.Target != "" && !isSafeYAMLRuleValue(req.Target) {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "策略目标包含非法控制符、换行符或逗号"})
		return
	}
	parsed := net.ParseIP(req.IP)
	if parsed == nil || parsed.To4() == nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "仅支持有效 IPv4 地址"})
		return
	}
	req.IP = parsed.To4().String()

	clientPolicyMu.Lock()
	policies := loadClientPolicies()
	if req.Target == "" {
		delete(policies, req.IP)
	} else {
		policies[req.IP] = req.Target
	}
	if err := saveClientPolicies(policies); err != nil {
		clientPolicyMu.Unlock()
		writeJSON(w, 500, map[string]any{"ok": false, "error": "保存策略状态失败: " + err.Error()})
		return
	}
	clientPolicyMu.Unlock()

	// Reconcile merged manual + device-group policies so saving a single device never wipes group/kids rules
	lastAppliedGroupMapMu.Lock()
	lastAppliedGroupInited = false
	lastAppliedGroupMapMu.Unlock()
	reconcileDeviceGroupsAndForwards()
	go kickProxyConnectionsForIPs([]string{req.IP})
	writeJSON(w, 200, map[string]any{"ok": true, "ip": req.IP, "target": req.Target, "policies": policies})
}
