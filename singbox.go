package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	singboxBinPath         = "/usr/local/bin/sing-box"
	singboxOfficialBinPath = "/usr/local/bin/sing-box-official"
	singboxRef1ndBinPath   = "/usr/local/bin/sing-box-ref1nd"
	singboxBakPath         = "/usr/local/bin/sing-box.bak"
	singboxFlavorFile      = "/etc/sing-box/.flavor"
	singboxCfgPath         = "/etc/sing-box/config.json"
	singboxSvcName         = "sing-box.service"
	mihomoSvcName          = "mihomo.service"
)

var (
	cachedSBReleases struct {
		mu           sync.Mutex
		stable       *KernelRelease
		alpha        *KernelRelease
		ref1ndStable *KernelRelease
		ref1ndAlpha  *KernelRelease
		checkedAt    time.Time
	}
	backendCache struct {
		mu        sync.Mutex
		info      BackendInfo
		at        time.Time
		mihomoVer string
		mihomoMod time.Time
		singVer   string
		singMod   time.Time
	}
)

func invalidateBackendCache() {
	backendCache.mu.Lock()
	backendCache.at = time.Time{}
	backendCache.mu.Unlock()
}

type BackendInfo struct {
	Active        string `json:"active"` // "mihomo" | "sing-box" | "none"
	Mihomo        string `json:"mihomo"`
	SingBox       string `json:"singbox"`
	MihomoVer     string `json:"mihomo_version"`
	SingVer       string `json:"singbox_version"`
	SingFlavor    string `json:"singbox_flavor,omitempty"` // "official" | "ref1nd"
	SingReady     bool   `json:"singbox_installed"`
	OfficialReady bool   `json:"singbox_official_cached"`
	Ref1ndReady   bool   `json:"singbox_ref1nd_cached"`
}

type SingBoxCompileReport struct {
	OK           bool     `json:"ok"`
	Target       string   `json:"target"`
	TotalNodes   int      `json:"total_nodes"`
	Converted    int      `json:"converted_nodes"`
	SkippedNodes []string `json:"skipped_nodes"`
	GroupCount   int      `json:"group_count"`
	RulesetCount int      `json:"ruleset_count"`
	CheckOutput  string   `json:"check_output,omitempty"`
	Error        string   `json:"error,omitempty"`
}

func detectSingBoxVersion(binPath string) string {
	out, err := exec.Command(binPath, "version").CombinedOutput()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "sing-box version ") {
			return "v" + strings.TrimSpace(strings.TrimPrefix(line, "sing-box version "))
		}
	}
	return ""
}

func getBackendInfo() BackendInfo {
	backendCache.mu.Lock()
	if !backendCache.at.IsZero() && time.Since(backendCache.at) < 4*time.Second {
		v := backendCache.info
		backendCache.mu.Unlock()
		return v
	}
	mVer, mMod := backendCache.mihomoVer, backendCache.mihomoMod
	sVer, sMod := backendCache.singVer, backendCache.singMod
	backendCache.mu.Unlock()

	mState := runCmd("systemctl", "is-active", mihomoSvcName)
	sState := runCmd("systemctl", "is-active", singboxSvcName)
	active := "none"
	if sState == "active" {
		active = "sing-box"
	} else if mState == "active" {
		active = "mihomo"
	}

	if fi, err := os.Stat(mihomoBinPath); err == nil {
		if mVer == "" || !fi.ModTime().Equal(mMod) {
			mVer = detectMihomoVersion(mihomoBinPath)
			mMod = fi.ModTime()
		}
	}
	sReady := false
	if fi, err := os.Stat(singboxBinPath); err == nil {
		sReady = true
		if sVer == "" || !fi.ModTime().Equal(sMod) {
			sVer = detectSingBoxVersion(singboxBinPath)
			sMod = fi.ModTime()
		}
	} else {
		sVer = ""
	}

	sFlavor := "official"
	if strings.Contains(strings.ToLower(sVer), "ref1nd") {
		sFlavor = "ref1nd"
	} else if fb, ferr := os.ReadFile(singboxFlavorFile); ferr == nil && strings.TrimSpace(string(fb)) == "ref1nd" {
		sFlavor = "ref1nd"
	}
	_, errOff := os.Stat(singboxOfficialBinPath)
	_, errRef := os.Stat(singboxRef1ndBinPath)
	offReady := errOff == nil || (sReady && sFlavor == "official")
	refReady := errRef == nil || (sReady && sFlavor == "ref1nd")

	info := BackendInfo{
		Active:        active,
		Mihomo:        mState,
		SingBox:       sState,
		MihomoVer:     mVer,
		SingVer:       sVer,
		SingFlavor:    sFlavor,
		SingReady:     sReady,
		OfficialReady: offReady,
		Ref1ndReady:   refReady,
	}
	backendCache.mu.Lock()
	backendCache.info = info
	backendCache.at = time.Now()
	backendCache.mihomoVer, backendCache.mihomoMod = mVer, mMod
	backendCache.singVer, backendCache.singMod = sVer, sMod
	backendCache.mu.Unlock()
	return info
}

// mrsURLToSRS maps official MetaCubeX .mrs URLs to their sing-box .srs equivalents.
func mrsURLToSRS(u string) string {
	if !strings.HasSuffix(strings.ToLower(u), ".mrs") {
		return u
	}
	s := strings.Replace(u, "/meta/geo/", "/sing/geo/", 1)
	if s == u {
		// Do not silently rewrite an arbitrary .mrs URL into a .srs URL that
		// may not exist. Only MetaCubeX-style /meta/geo/ URLs have a known
		// sing-box mirror layout.
		return u
	}
	s = strings.TrimSuffix(s, ".mrs") + ".srs"
	return s
}

// parseCNRouteLists parses the MosDNS-maintained CN domain list for use in
// sing-box domain/domain_suffix matchers. The list uses plain domains plus
// "full:" entries for exact matches. Invalid or dangerous values are discarded.
func parseCNRouteLists(content string) (suffixes, exact []string) {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	seenSuffix := make(map[string]struct{})
	seenExact := make(map[string]struct{})
	for _, raw := range strings.Split(content, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if idx := strings.IndexByte(line, '#'); idx >= 0 {
			line = strings.TrimSpace(line[:idx])
		}
		if line == "" {
			continue
		}
		lower := strings.ToLower(line)
		isExact := false
		switch {
		case strings.HasPrefix(lower, "full:"):
			isExact = true
			line = line[len("full:"):]
		case strings.HasPrefix(lower, "domain:"):
			line = line[len("domain:"):]
		case strings.HasPrefix(line, "+."):
			line = line[2:]
		case strings.HasPrefix(line, "."):
			line = line[1:]
		}
		line = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(line)), ".")
		if line == "" || !isSafeHostsDomain(line) {
			continue
		}
		if isExact {
			if _, ok := seenExact[line]; ok {
				continue
			}
			seenExact[line] = struct{}{}
			exact = append(exact, line)
		} else {
			if _, ok := seenSuffix[line]; ok {
				continue
			}
			seenSuffix[line] = struct{}{}
			suffixes = append(suffixes, line)
		}
		if len(suffixes)+len(exact) >= 250000 {
			break
		}
	}
	return
}

func loadCNRouteLists() (suffixes, exact []string) {
	b, err := os.ReadFile(filepath.Join(mosdnsRulesDir, "geosite_cn.txt"))
	if err != nil {
		return nil, nil
	}
	return parseCNRouteLists(string(b))
}

func parseProviderProxies(cfgDir string, providerNames []string) (map[string][]map[string]any, []map[string]any, error) {
	byProv := map[string][]map[string]any{}
	var all []map[string]any
	seen := map[string]bool{}
	for _, pname := range providerNames {
		fp := filepath.Join(cfgDir, "providers", pname+".yaml")
		b, err := os.ReadFile(fp)
		if err != nil {
			return nil, nil, fmt.Errorf("读取 provider %s 缓存失败: %w", pname, err)
		}
		var list []map[string]any
		for lineNo, raw := range strings.Split(string(b), "\n") {
			t := strings.TrimSpace(raw)
			if t == "" || strings.HasPrefix(t, "#") || t == "proxies:" {
				continue
			}
			if !strings.HasPrefix(t, "- {") {
				if strings.HasPrefix(t, "- ") || t == "-" {
					return nil, nil, fmt.Errorf("provider %s 第 %d 行使用块式 YAML 节点，当前 sing-box 编译器无法安全解析；已拒绝切换", pname, lineNo+1)
				}
				continue
			}
			jsonPart := strings.TrimSpace(strings.TrimPrefix(t, "-"))
			var m map[string]any
			if err := json.Unmarshal([]byte(jsonPart), &m); err != nil {
				return nil, nil, fmt.Errorf("provider %s 第 %d 行节点格式无效: %w", pname, lineNo+1, err)
			}
			list = append(list, m)
			name, _ := m["name"].(string)
			if name != "" && !seen[name] {
				seen[name] = true
				all = append(all, m)
			}
		}
		if len(list) == 0 {
			return nil, nil, fmt.Errorf("provider %s 没有可解析的节点；已拒绝切换以失败关闭", pname)
		}
		byProv[pname] = list
	}
	return byProv, all, nil
}

func strVal(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if s, ok := v.(string); ok && s != "" {
				return s
			}
		}
	}
	return ""
}

func intVal(m map[string]any, key string) int {
	v, ok := m[key]
	if !ok {
		return 0
	}
	switch x := v.(type) {
	case float64:
		return int(x)
	case int:
		return x
	case json.Number:
		n, _ := x.Int64()
		return int(n)
	}
	return 0
}

func boolVal(m map[string]any, key string) bool {
	v, ok := m[key]
	if !ok {
		return false
	}
	b, _ := v.(bool)
	return b
}

func strSliceVal(m map[string]any, key string) []string {
	v, ok := m[key]
	if !ok {
		return nil
	}
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	var out []string
	for _, it := range arr {
		if s, ok := it.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}

func buildTLSBlock(m map[string]any, forceEnable bool) map[string]any {
	enabled := forceEnable || boolVal(m, "tls")
	if !enabled {
		return nil
	}
	tlsObj := map[string]any{"enabled": true}
	if sni := strVal(m, "servername", "sni"); sni != "" {
		tlsObj["server_name"] = sni
	}
	if boolVal(m, "skip-cert-verify") {
		tlsObj["insecure"] = true
	}
	if alpn := strSliceVal(m, "alpn"); len(alpn) > 0 {
		tlsObj["alpn"] = alpn
	}
	if fp := strVal(m, "client-fingerprint"); fp != "" {
		tlsObj["utls"] = map[string]any{"enabled": true, "fingerprint": fp}
	}
	if ro, ok := m["reality-opts"].(map[string]any); ok {
		pub := strVal(ro, "public-key")
		if pub != "" {
			rObj := map[string]any{"enabled": true, "public_key": pub}
			if sid := strVal(ro, "short-id"); sid != "" {
				rObj["short_id"] = sid
			}
			tlsObj["reality"] = rObj
		}
	}
	return tlsObj
}

func buildTransportBlock(m map[string]any) map[string]any {
	net := strings.ToLower(strVal(m, "network"))
	switch net {
	case "ws":
		tr := map[string]any{"type": "ws"}
		if opts, ok := m["ws-opts"].(map[string]any); ok {
			if p := strVal(opts, "path"); p != "" {
				tr["path"] = p
			}
			if hdrs, ok := opts["headers"].(map[string]any); ok && len(hdrs) > 0 {
				tr["headers"] = hdrs
			}
		}
		return tr
	case "grpc":
		tr := map[string]any{"type": "grpc"}
		if opts, ok := m["grpc-opts"].(map[string]any); ok {
			if sn := strVal(opts, "grpc-service-name"); sn != "" {
				tr["service_name"] = sn
			}
		}
		return tr
	}
	return nil
}

func convertMihomoNodeToSingBox(m map[string]any) (map[string]any, error) {
	tag := strVal(m, "name")
	typ := strings.ToLower(strVal(m, "type"))
	server := strVal(m, "server")
	port := intVal(m, "port")
	if tag == "" || server == "" || port <= 0 {
		return nil, fmt.Errorf("missing name/server/port")
	}

	switch typ {
	case "vless":
		out := map[string]any{
			"type":        "vless",
			"tag":         tag,
			"server":      server,
			"server_port": port,
			"uuid":        strVal(m, "uuid"),
		}
		if flow := strVal(m, "flow"); flow != "" {
			out["flow"] = flow
		}
		if pe := strVal(m, "packet-encoding"); pe != "" {
			out["packet_encoding"] = pe
		}
		if tlsObj := buildTLSBlock(m, false); tlsObj != nil {
			out["tls"] = tlsObj
		}
		if tr := buildTransportBlock(m); tr != nil {
			out["transport"] = tr
		}
		return out, nil

	case "trojan":
		out := map[string]any{
			"type":        "trojan",
			"tag":         tag,
			"server":      server,
			"server_port": port,
			"password":    strVal(m, "password"),
		}
		if tlsObj := buildTLSBlock(m, true); tlsObj != nil {
			out["tls"] = tlsObj
		}
		if tr := buildTransportBlock(m); tr != nil {
			out["transport"] = tr
		}
		return out, nil

	case "vmess":
		out := map[string]any{
			"type":        "vmess",
			"tag":         tag,
			"server":      server,
			"server_port": port,
			"uuid":        strVal(m, "uuid"),
			"security":    strVal(m, "cipher"),
			"alter_id":    intVal(m, "alterId"),
		}
		if out["security"] == "" {
			out["security"] = "auto"
		}
		if tlsObj := buildTLSBlock(m, false); tlsObj != nil {
			out["tls"] = tlsObj
		}
		if tr := buildTransportBlock(m); tr != nil {
			out["transport"] = tr
		}
		return out, nil

	case "ss", "shadowsocks":
		return map[string]any{
			"type":        "shadowsocks",
			"tag":         tag,
			"server":      server,
			"server_port": port,
			"method":      strVal(m, "cipher"),
			"password":    strVal(m, "password"),
		}, nil

	case "hysteria2", "hy2":
		out := map[string]any{
			"type":        "hysteria2",
			"tag":         tag,
			"server":      server,
			"server_port": port,
			"password":    strVal(m, "password"),
		}
		if tlsObj := buildTLSBlock(m, true); tlsObj != nil {
			out["tls"] = tlsObj
		}
		return out, nil

	case "tuic":
		out := map[string]any{
			"type":               "tuic",
			"tag":                tag,
			"server":             server,
			"server_port":        port,
			"uuid":               strVal(m, "uuid"),
			"password":           strVal(m, "password"),
			"congestion_control": strVal(m, "congestion-controller"),
		}
		if out["congestion_control"] == "" {
			out["congestion_control"] = "bbr"
		}
		if tlsObj := buildTLSBlock(m, true); tlsObj != nil {
			out["tls"] = tlsObj
		}
		return out, nil
	}
	return nil, fmt.Errorf("unsupported protocol %q", typ)
}

type parsedMihomoGroup struct {
	Name    string
	Type    string
	Proxies []string
	Use     []string
	Filter  string
}

func parseMihomoGroups(cfgText string) []parsedMihomoGroup {
	var groups []parsedMihomoGroup
	lines := strings.Split(cfgText, "\n")
	inGroups := false
	var cur *parsedMihomoGroup
	flush := func() {
		if cur != nil && cur.Name != "" {
			groups = append(groups, *cur)
		}
		cur = nil
	}
	parseInlineList := func(val string) []string {
		val = strings.TrimSpace(val)
		val = strings.TrimPrefix(val, "[")
		val = strings.TrimSuffix(val, "]")
		var out []string
		for _, part := range strings.Split(val, ",") {
			s := strings.TrimSpace(part)
			s = strings.Trim(s, `"'`)
			if s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	listMode := "" // "" | "proxies" | "use"
	for _, raw := range lines {
		trim := strings.TrimSpace(raw)
		if !strings.HasPrefix(raw, " ") && strings.HasSuffix(trim, ":") {
			if inGroups {
				flush()
			}
			inGroups = (trim == "proxy-groups:")
			listMode = ""
			continue
		}
		if !inGroups || trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		if strings.HasPrefix(raw, "  - name:") {
			flush()
			listMode = ""
			name := strings.TrimSpace(strings.TrimPrefix(trim, "- name:"))
			if uq, err := strconv.Unquote(name); err == nil {
				name = uq
			} else {
				name = strings.Trim(name, `"'`)
			}
			cur = &parsedMihomoGroup{Name: name, Type: "select"}
			continue
		}
		if cur == nil {
			continue
		}
		if strings.HasPrefix(trim, "- ") && listMode != "" {
			val := strings.TrimSpace(strings.TrimPrefix(trim, "- "))
			if uq, err := strconv.Unquote(val); err == nil {
				val = uq
			} else {
				val = strings.Trim(val, `"'`)
			}
			if val != "" {
				if listMode == "proxies" {
					cur.Proxies = append(cur.Proxies, val)
				} else if listMode == "use" {
					cur.Use = append(cur.Use, val)
				}
			}
			continue
		}
		listMode = ""
		if strings.HasPrefix(trim, "type:") {
			cur.Type = strings.Trim(strings.TrimSpace(strings.TrimPrefix(trim, "type:")), `"'`)
		} else if strings.HasPrefix(trim, "proxies:") {
			rest := strings.TrimSpace(strings.TrimPrefix(trim, "proxies:"))
			if rest == "" {
				listMode = "proxies"
			} else {
				cur.Proxies = parseInlineList(rest)
			}
		} else if strings.HasPrefix(trim, "use:") {
			rest := strings.TrimSpace(strings.TrimPrefix(trim, "use:"))
			if rest == "" {
				listMode = "use"
			} else {
				cur.Use = parseInlineList(rest)
			}
		} else if strings.HasPrefix(trim, "filter:") {
			fv := strings.TrimSpace(strings.TrimPrefix(trim, "filter:"))
			if uq, err := strconv.Unquote(fv); err == nil {
				cur.Filter = uq
			} else {
				cur.Filter = strings.Trim(fv, `"'`)
			}
		}
	}
	flush()
	return groups
}

func collectEffectiveClientPoliciesForSingBox() map[string]string {
	merged := loadClientPolicies()
	st := loadDeviceGroupsState()
	now := time.Now()
	groupByID := map[string]DeviceGroupDef{}
	for _, g := range st.Groups {
		groupByID[g.ID] = g
	}
	macIPv6s := collectLiveMACToIPv6Map()
	for _, mem := range st.Members {
		g, ok := groupByID[mem.GroupID]
		if !ok {
			continue
		}
		tgt, _ := effectiveGroupTarget(g, now)
		if ip := strings.TrimSpace(mem.LastIP); net.ParseIP(ip) != nil {
			if tgt == "" {
				delete(merged, ip)
			} else {
				merged[ip] = tgt
			}
		}
		for _, v6 := range macIPv6s[normalizeMAC(mem.MAC)] {
			if tgt == "" {
				delete(merged, v6)
			} else {
				merged[v6] = tgt
			}
		}
	}
	return merged
}

func compileSingBoxConfig() ([]byte, SingBoxCompileReport, error) {
	rep := SingBoxCompileReport{Target: "sing-box"}
	cfgBytes, err := os.ReadFile(*mihomoCfgPath)
	if err != nil {
		rep.Error = "读取 Mihomo 配置失败: " + err.Error()
		return nil, rep, err
	}
	cfgText := string(cfgBytes)
	cfgDir := filepath.Dir(*mihomoCfgPath)

	urls := extractProviderURLs(cfgText)
	var provNames []string
	for k := range urls {
		provNames = append(provNames, k)
	}
	sort.Strings(provNames)
	byProv, allRaw, err := parseProviderProxies(cfgDir, provNames)
	if err != nil {
		rep.Error = err.Error()
		return nil, rep, err
	}
	// Include static ECMP proxies from mihomo config.yaml
	for _, line := range strings.Split(extractManagedBlock(cfgText, ecmpManagedProxiesBegin, ecmpManagedProxiesEnd), "\n") {
		trim := strings.TrimSpace(line)
		if !strings.HasPrefix(trim, "- {") {
			continue
		}
		var rawNode map[string]any
		if json.Unmarshal([]byte(strings.TrimSpace(strings.TrimPrefix(trim, "-"))), &rawNode) == nil {
			if nm := strVal(rawNode, "name"); nm != "" {
				allRaw = append(allRaw, rawNode)
			}
		}
	}
	rep.TotalNodes = len(allRaw)

	// Convert leaf nodes
	var outbounds []map[string]any
	validNodeTags := map[string]bool{}
	for _, raw := range allRaw {
		sb, err := convertMihomoNodeToSingBox(raw)
		if err != nil {
			rep.SkippedNodes = append(rep.SkippedNodes, fmt.Sprintf("%s (%v)", strVal(raw, "name"), err))
			continue
		}
		tag := sb["tag"].(string)
		validNodeTags[tag] = true
		outbounds = append(outbounds, sb)
	}
	rep.Converted = len(validNodeTags)
	if len(rep.SkippedNodes) > 0 {
		err := fmt.Errorf("有 %d 个节点无法转换为 sing-box，拒绝带着静默丢节点继续切换: %s", len(rep.SkippedNodes), strings.Join(rep.SkippedNodes, "; "))
		rep.Error = err.Error()
		return nil, rep, err
	}

	// Add DIRECT outbound
	outbounds = append(outbounds, map[string]any{"type": "direct", "tag": "DIRECT"})

	// Build selector groups from mihomo proxy-groups (honoring node-policy.json priority & disabled state)
	mGroups := parseMihomoGroups(cfgText)
	groupNames := map[string]bool{"DIRECT": true}
	for _, g := range mGroups {
		groupNames[g.Name] = true
	}
	var policySnap PolicyConfig
	if policyMgr != nil {
		policySnap = policyMgr.snapshot()
	}

	var groupOutbounds []map[string]any
	for _, g := range mGroups {
		var gp *GroupPolicy
		if policySnap.Groups != nil {
			gp = policySnap.Groups[g.Name]
		}
		var members []string
		seenMem := map[string]bool{}
		addMem := func(tag string) {
			if tag == "" || tag == "REJECT" || seenMem[tag] {
				return
			}
			if gp != nil && isNodeDisabled(gp, tag) {
				return
			}
			if validNodeTags[tag] || groupNames[tag] {
				seenMem[tag] = true
				members = append(members, tag)
			}
		}
		for _, p := range g.Proxies {
			addMem(p)
		}
		var re *regexp.Regexp
		if g.Filter != "" {
			var rerr error
			re, rerr = regexp.Compile(g.Filter)
			if rerr != nil {
				err := fmt.Errorf("代理组 %q 的过滤正则 %q 无效: %v", g.Name, g.Filter, rerr)
				rep.Error = err.Error()
				return nil, rep, err
			}
		}
		for _, prov := range g.Use {
			for _, raw := range byProv[prov] {
				name := strVal(raw, "name")
				if !validNodeTags[name] {
					continue
				}
				if re != nil && !re.MatchString(name) {
					continue
				}
				addMem(name)
			}
		}
		// Sort members by P1 -> P2 -> P3 priority so default selection aligns with Mihomo policy
		if gp != nil && len(members) > 1 {
			var p1, p2, p3 []string
			for _, m := range members {
				switch nodePriority(gp, m) {
				case 1:
					p1 = append(p1, m)
				case 3:
					p3 = append(p3, m)
				default:
					p2 = append(p2, m)
				}
			}
			members = append(append(p1, p2...), p3...)
		}
		if len(members) == 0 {
			err := fmt.Errorf("代理组 %q 没有可用节点，拒绝回落到 DIRECT", g.Name)
			rep.Error = err.Error()
			return nil, rep, err
		}
		// 非直连策略组若同时包含代理节点与 DIRECT，将 DIRECT 置尾，避免切换至 sing-box 后默认选中 DIRECT 导致代理失效
		if len(members) > 1 && !strings.Contains(g.Name, "直连") && !strings.Contains(strings.ToUpper(g.Name), "DIRECT") {
			var nonDirect, directs []string
			for _, m := range members {
				if m == "DIRECT" {
					directs = append(directs, m)
				} else {
					nonDirect = append(nonDirect, m)
				}
			}
			if len(nonDirect) > 0 && len(directs) > 0 {
				members = append(nonDirect, directs...)
			}
		}
		groupOutbounds = append(groupOutbounds, map[string]any{
			"type":      "selector",
			"tag":       g.Name,
			"outbounds": members,
			"default":   members[0],
		})
	}
	rep.GroupCount = len(groupOutbounds)
	// Put groups first so Clash API displays them prominently, followed by leaf nodes & DIRECT
	finalOutbounds := append(groupOutbounds, outbounds...)

	// Build route rules & rule_sets from rules-state.json + custom-direct / custom-proxy
	var routeRules []map[string]any
	var ruleSets []map[string]any
	seenRS := map[string]bool{}

	// Determine detour for remote .srs rule-sets so CN networks never fail fetching raw.githubusercontent.com
	hasRealProxyNodes := rep.Converted > 0
	srsDetour := "DIRECT"
	if hasRealProxyNodes {
		if groupNames["🚀 默认代理"] {
			srsDetour = "🚀 默认代理"
		} else if groupNames["🐟 漏网之鱼"] {
			srsDetour = "🐟 漏网之鱼"
		}
	}
	resolveSRSURL := func(rawURL string) string {
		if !hasRealProxyNodes {
			const ghPrefix = "https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/sing/"
			if strings.HasPrefix(rawURL, ghPrefix) {
				return "https://fastly.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@sing/" + strings.TrimPrefix(rawURL, ghPrefix)
			}
		}
		return rawURL
	}

	mosCfg := loadMosDNSConfig()
	isFakeIPMode := mosCfg.Mode == "" || mosCfg.Mode == "fakeip"

	// 1. Hijack DNS inbound (127.0.0.1:7874 for LocalDNS Fake-IP), sniff, and block mixed-in SSRF to loopback/link-local
	// Note: sing-box 1.11+ route rule {"action": "sniff"} has no "override_destination" field (sniffing updates destination automatically).
	// In Real-IP mode, immediately reject stale 198.18.0.0/15 / fc00::/18 connections so clients holding old Fake-IP cache
	// re-resolve real IPs in 1ms instead of hanging 5s on DIRECT dial timeout.
	if isFakeIPMode {
		routeRules = append(routeRules, map[string]any{"inbound": "dns-in", "action": "hijack-dns"})
	} else {
		routeRules = append(routeRules, map[string]any{"ip_cidr": []string{"198.18.0.0/15", "fc00::/18"}, "action": "reject"})
	}
	routeRules = append(routeRules,
		map[string]any{"inbound": "mixed-in", "ip_cidr": []string{"127.0.0.0/8", "::1/128", "169.254.0.0/16", "fe80::/10"}, "action": "reject"},
		map[string]any{"action": "sniff"},
		map[string]any{"protocol": "dns", "action": "hijack-dns"},
	)

	// 1.5 Inject merged client policies & MAC device groups (including kids-bedtime REJECT)
	if mergedPols := collectEffectiveClientPoliciesForSingBox(); len(mergedPols) > 0 {
		pKeys := make([]string, 0, len(mergedPols))
		for k := range mergedPols {
			pKeys = append(pKeys, k)
		}
		sort.Strings(pKeys)
		for _, ipStr := range pKeys {
			tgt := strings.TrimSpace(mergedPols[ipStr])
			if tgt == "" {
				continue
			}
			cidr := ipStr
			if !strings.Contains(cidr, "/") {
				if parsed := net.ParseIP(cidr); parsed != nil {
					if parsed.To4() != nil {
						cidr += "/32"
					} else {
						cidr += "/128"
					}
				}
			}
			if strings.EqualFold(tgt, "REJECT") {
				routeRules = append(routeRules, map[string]any{"source_ip_cidr": []string{cidr}, "action": "reject"})
			} else if groupNames[tgt] || validNodeTags[tgt] {
				routeRules = append(routeRules, map[string]any{"source_ip_cidr": []string{cidr}, "outbound": tgt})
			}
		}
	}

	// 2. Custom direct / proxy domains (placed before QUIC block to match Mihomo priority)
	if dirB, err := os.ReadFile(filepath.Join(*customDir, "custom-direct.yaml")); err == nil {
		if doms := parsePayloadYAML(string(dirB)); len(doms) > 0 {
			suffixes, exact := splitCustomDomains(doms)
			if len(suffixes) > 0 {
				routeRules = append(routeRules, map[string]any{"domain_suffix": suffixes, "outbound": "DIRECT"})
			}
			if len(exact) > 0 {
				routeRules = append(routeRules, map[string]any{"domain": exact, "outbound": "DIRECT"})
			}
		}
	}
	if prxB, err := os.ReadFile(filepath.Join(*customDir, "custom-proxy.yaml")); err == nil {
		if doms := parsePayloadYAML(string(prxB)); len(doms) > 0 {
			tgt := "🚀 默认代理"
			if !groupNames[tgt] {
				tgt = "DIRECT"
			}
			suffixes, exact := splitCustomDomains(doms)
			if len(suffixes) > 0 {
				routeRules = append(routeRules, map[string]any{"domain_suffix": suffixes, "outbound": tgt})
			}
			if len(exact) > 0 {
				routeRules = append(routeRules, map[string]any{"domain": exact, "outbound": tgt})
			}
		}
	}

	// 2.5 Sync QUIC UDP/443 block with managed rule "block-quic" AND /etc/mam/quic-block.json
	// Use binary geosite-cn.srs instead of inlining tens of thousands of CN domains into JSON.
	st := loadRulesState()
	blockQuic := isProxyQUICBlockConfigured()
	blockQuicExcludeCN := true
	for _, it := range st.Items {
		if it.ID == "block-quic" {
			blockQuic = it.Enabled && strings.EqualFold(strings.TrimSpace(it.Target), "REJECT")
			blockQuicExcludeCN = strings.Contains(strings.ToUpper(it.Key), "GEOIP,CN")
			break
		}
	}
	if blockQuic {
		if blockQuicExcludeCN {
			cnIPTag := "__mam_geoip_cn"
			for i := 1; seenRS[cnIPTag]; i++ {
				cnIPTag = fmt.Sprintf("__mam_geoip_cn_%d", i)
			}
			seenRS[cnIPTag] = true
			ruleSets = append(ruleSets, map[string]any{
				"tag":             cnIPTag,
				"type":            "remote",
				"format":          "binary",
				"url":             resolveSRSURL("https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/sing/geo/geoip/cn.srs"),
				"download_detour": srsDetour,
				"update_interval": "24h",
			})
			cnSiteTag := "__mam_geosite_cn"
			for i := 1; seenRS[cnSiteTag]; i++ {
				cnSiteTag = fmt.Sprintf("__mam_geosite_cn_%d", i)
			}
			seenRS[cnSiteTag] = true
			ruleSets = append(ruleSets, map[string]any{
				"tag":             cnSiteTag,
				"type":            "remote",
				"format":          "binary",
				"url":             resolveSRSURL("https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/sing/geo/geosite/cn.srs"),
				"download_detour": srsDetour,
				"update_interval": "24h",
			})
			routeRules = append(routeRules, map[string]any{
				"type": "logical",
				"mode": "and",
				"rules": []map[string]any{
					{"network": "udp", "port": 443},
					{"ip_is_private": true, "invert": true},
					{"rule_set": []string{cnIPTag, cnSiteTag}, "invert": true},
				},
				"action": "reject",
			})
		} else {
			routeRules = append(routeRules, map[string]any{"network": "udp", "port": 443, "action": "reject"})
		}
	}

	// 3. Managed rules from rules-state.json (with cf-auto-direct layered after mrs-gfw and before non-cn/IP rules)
	var cfAutoSuffixes, cfAutoExact []string
	if cfB, err := os.ReadFile(filepath.Join(*customDir, "cf-auto-direct.yaml")); err == nil {
		if doms := parsePayloadYAML(string(cfB)); len(doms) > 0 {
			cfAutoSuffixes, cfAutoExact = splitCustomDomains(doms)
		}
	}
	cfAutoInserted := false
	insertSingBoxCFAuto := func() {
		if cfAutoInserted {
			return
		}
		cfAutoInserted = true
		if len(cfAutoSuffixes) > 0 {
			routeRules = append(routeRules, map[string]any{"domain_suffix": cfAutoSuffixes, "outbound": "DIRECT"})
		}
		if len(cfAutoExact) > 0 {
			routeRules = append(routeRules, map[string]any{"domain": cfAutoExact, "outbound": "DIRECT"})
		}
	}
	sbHasGFW := false
	for _, it := range st.Items {
		if it.Enabled && sanitizeKey(it.Key) == "mrs-gfw" {
			sbHasGFW = true
			break
		}
	}
	for _, it := range st.Items {
		if !it.Enabled || it.ID == "block-quic" {
			continue
		}
		itKey := sanitizeKey(it.Key)
		if !cfAutoInserted && !sbHasGFW {
			if itKey == "mrs-cloudflare" || itKey == "mrs-non-cn" ||
				it.Kind == "mrs_ipcidr" || it.Kind == "yaml_ipcidr" {
				insertSingBoxCFAuto()
			}
		}
		target := it.Target
		isReject := (target == "REJECT")
		if !isReject && !groupNames[target] {
			if validNodeTags[target] {
				// Direct leaf outbound tag is natively supported in sing-box
			} else if groupNames["🎯 "+target] {
				target = "🎯 " + target
			} else {
				target = "🚀 默认代理"
				if !groupNames[target] {
					target = "DIRECT"
				}
			}
		}
		switch it.Kind {
		case "mrs_domain", "mrs_ipcidr":
			if it.URL == "" || it.Key == "" {
				continue
			}
			srsURL := resolveSRSURL(mrsURLToSRS(it.URL))
			if !seenRS[it.Key] {
				seenRS[it.Key] = true
				ruleSets = append(ruleSets, map[string]any{
					"tag":             it.Key,
					"type":            "remote",
					"format":          "binary",
					"url":             srsURL,
					"download_detour": srsDetour,
					"update_interval": "24h",
				})
			}
			r := map[string]any{"rule_set": it.Key}
			if isReject {
				r["action"] = "reject"
			} else {
				r["outbound"] = target
			}
			routeRules = append(routeRules, r)
		case "yaml_classical", "yaml_domain", "yaml_ipcidr":
			// Split each matcher kind into separate sing-box route rules so they compose with OR semantics (not AND)
			key := sanitizeKey(it.Key)
			_, _, ext := resolveRuleProviderSpec(it)
			cacheFile := filepath.Join(cfgDir, "ruleset", key+"."+ext)
			if rawB, err := os.ReadFile(cacheFile); err == nil && len(rawB) > 0 {
				var doms, sufs, kws, cidrs []string
				for _, line := range strings.Split(string(rawB), "\n") {
					t := strings.TrimSpace(line)
					if t == "" || strings.HasPrefix(t, "#") || t == "payload:" {
						continue
					}
					t = strings.TrimPrefix(t, "- ")
					t = strings.Trim(strings.TrimSpace(t), `"'`)
					if t == "" {
						continue
					}
					if it.Kind == "yaml_domain" {
						if strings.HasPrefix(t, "+.") || strings.HasPrefix(t, ".") {
							sufs = append(sufs, strings.TrimPrefix(strings.TrimPrefix(t, "+."), "."))
						} else {
							doms = append(doms, t)
						}
						continue
					}
					if it.Kind == "yaml_ipcidr" {
						cidrs = append(cidrs, t)
						continue
					}
					parts := strings.Split(t, ",")
					if len(parts) >= 2 {
						switch strings.ToUpper(strings.TrimSpace(parts[0])) {
						case "DOMAIN":
							doms = append(doms, strings.TrimSpace(parts[1]))
						case "DOMAIN-SUFFIX":
							sufs = append(sufs, strings.TrimSpace(parts[1]))
						case "DOMAIN-KEYWORD":
							kws = append(kws, strings.TrimSpace(parts[1]))
						case "IP-CIDR", "IP-CIDR6":
							cidrs = append(cidrs, strings.TrimSpace(parts[1]))
						}
					}
				}
				appendKindRule := func(field string, vals []string) {
					if len(vals) == 0 {
						return
					}
					r := map[string]any{field: vals}
					if isReject {
						r["action"] = "reject"
					} else {
						r["outbound"] = target
					}
					routeRules = append(routeRules, r)
				}
				appendKindRule("domain", doms)
				appendKindRule("domain_suffix", sufs)
				appendKindRule("domain_keyword", kws)
				appendKindRule("ip_cidr", cidrs)
			}
		case "custom":
			parts := strings.Split(it.Key, ",")
			if len(parts) < 2 {
				continue
			}
			val := strings.TrimSpace(parts[1])
			r := map[string]any{}
			switch strings.ToUpper(strings.TrimSpace(parts[0])) {
			case "DOMAIN":
				r["domain"] = []string{val}
			case "DOMAIN-SUFFIX":
				r["domain_suffix"] = []string{val}
			case "DOMAIN-KEYWORD":
				r["domain_keyword"] = []string{val}
			case "DOMAIN-REGEX":
				r["domain_regex"] = []string{val}
			case "IP-CIDR", "IP-CIDR6":
				r["ip_cidr"] = []string{val}
			case "SRC-IP-CIDR":
				r["source_ip_cidr"] = []string{val}
			case "DST-PORT":
				if p, perr := strconv.Atoi(val); perr == nil && p > 0 && p <= 65535 {
					r["port"] = []int{p}
				} else {
					continue
				}
			case "NETWORK":
				r["network"] = strings.ToLower(val)
			case "IN-NAME":
				inbTag := ""
				if strings.EqualFold(val, "mixed") || strings.EqualFold(val, "mixed-in") {
					inbTag = "mixed-in"
				} else {
					rawVal := strings.TrimPrefix(val, "home-")
					for _, cib := range loadInboundsState().Items {
						if !cib.Enabled || cib.Port <= 0 {
							continue
						}
						sk := sanitizeKey(cib.ID)
						if strings.EqualFold(rawVal, sk) || strings.EqualFold(rawVal, cib.ID) || strings.EqualFold(val, cib.Name) {
							inbTag = "home-" + sk
							break
						}
					}
				}
				if inbTag == "" {
					// Skip disabled/deleted custom inbound rules so sing-box check never fails on dangling tags
					continue
				}
				r["inbound"] = []string{inbTag}
			default:
				continue
			}
			if isReject {
				r["action"] = "reject"
			} else {
				r["outbound"] = target
			}
			routeRules = append(routeRules, r)
		}
		if sbHasGFW && itKey == "mrs-gfw" {
			insertSingBoxCFAuto()
		}
	}
	insertSingBoxCFAuto()
	rep.RulesetCount = len(ruleSets)

	// Private IP always direct
	routeRules = append(routeRules, map[string]any{"ip_is_private": true, "outbound": "DIRECT"})

	finalTag := "🐟 漏网之鱼"
	if !groupNames[finalTag] {
		if groupNames["🚀 默认代理"] {
			finalTag = "🚀 默认代理"
		} else {
			err := fmt.Errorf("未找到可用的默认代理组（%q 或 %q），拒绝将未匹配流量回落到 DIRECT", "🐟 漏网之鱼", "🚀 默认代理")
			rep.Error = err.Error()
			return nil, rep, err
		}
	}

	// 为 MosDNS 指定国家组/代理节点的本地 SOCKS5 端口追加路由锁定规则
	for _, db := range mosdnsSocksBindings(loadMosDNSConfig()) {
		routeRules = append([]map[string]any{{
			"inbound":  db.Tag,
			"outbound": db.ProxyNode,
		}}, routeRules...)
	}

	dnsServers := []map[string]any{
		{"type": "https", "tag": "dns-local", "server": "223.5.5.5", "path": "/dns-query"},
	}
	dnsRules := []map[string]any{}
	if isFakeIPMode {
		dnsServers = append(dnsServers, map[string]any{
			"type":        "fakeip",
			"tag":         "dns-fakeip",
			"inet4_range": "198.18.0.0/15",
			"inet6_range": "fc00::/18",
		})
		dnsRules = append(dnsRules, map[string]any{
			"inbound":    "dns-in",
			"query_type": []string{"A", "AAAA"},
			"server":     "dns-fakeip",
		})
	}
	// 对齐 Mihomo hosts 托管块：利用 sing-box 原生 hosts DNS server 保障 Real-IP sniff 覆盖目标后
	// 直连拨号 0ms 内存命中优选 IP，不再经 223.5.5.5 重解回慢速默认 IP。
	if hostsMap := collectEffectiveHostsOptMap(loadDNSHostsOptState()); len(hostsMap) > 0 {
		predefined := make(map[string][]string, len(hostsMap))
		var hDoms []string
		for d, ips := range hostsMap {
			if len(ips) > 0 {
				predefined[d] = ips
				hDoms = append(hDoms, d)
			}
		}
		sort.Strings(hDoms)
		if len(hDoms) > 0 {
			dnsServers = append(dnsServers, map[string]any{
				"type":       "hosts",
				"tag":        "dns-hosts",
				"predefined": predefined,
			})
			dnsRules = append(dnsRules, map[string]any{
				"domain": hDoms,
				"server": "dns-hosts",
			})
		}
	}

	dpCfg := loadDataPlaneConfig()
	var primaryInbounds []map[string]any
	if dpCfg.Mode == "tproxy" {
		primaryInbounds = append(primaryInbounds, map[string]any{
			"type":        "tproxy",
			"tag":         "tproxy-in",
			"listen":      "127.0.0.1",
			"listen_port": dpCfg.TProxyPort,
		})
		if dpCfg.EnableIPv6 {
			primaryInbounds = append(primaryInbounds, map[string]any{
				"type":        "tproxy",
				"tag":         "tproxy-in6",
				"listen":      "::1",
				"listen_port": tproxyIPv6Port(dpCfg),
			})
		}
	} else {
		primaryInbounds = append(primaryInbounds, map[string]any{
			"type":                  "tun",
			"tag":                   "tun-in",
			"interface_name":        "utun",
			"address":               []string{"172.19.0.1/30", "fdfe:dcba:9876::1/126"},
			"mtu":                   9000,
			"auto_route":            true,
			"strict_route":          false,
			"stack":                 "system",
			"route_exclude_address": []string{"192.168.0.0/16", "10.0.0.0/8", "172.16.0.0/12", "100.64.0.0/10", "223.5.5.5/32", "223.6.6.6/32", "1.12.12.12/32", "119.29.29.29/32", "180.184.1.1/32", "120.53.53.53/32", "fe80::/10", "fd00::/8"},
		})
	}
	routeObj := map[string]any{
		"rules":                   routeRules,
		"rule_set":                ruleSets,
		"final":                   finalTag,
		"auto_detect_interface":   true,
		"default_domain_resolver": "dns-local",
	}
	if dpCfg.Mode == "tproxy" {
		routeObj["default_mark"] = dpCfg.RoutingMark
	}

	sbCfg := map[string]any{
		"log": map[string]any{
			"level":     "warn",
			"timestamp": true,
		},
		"dns": map[string]any{
			"servers":  dnsServers,
			"rules":    dnsRules,
			"final":    "dns-local",
			"strategy": "prefer_ipv4",
		},
		"inbounds": append(append(primaryInbounds,
			map[string]any{
				"type":        "mixed",
				"tag":         "mixed-in",
				"listen":      "127.0.0.1",
				"listen_port": 7890,
			},
			map[string]any{
				"type":        "direct",
				"tag":         "dns-in",
				"listen":      "127.0.0.1",
				"listen_port": 7874,
			},
		), buildSingBoxCustomInbounds()...),
		"outbounds": finalOutbounds,
		"route":     routeObj,
		"experimental": map[string]any{
			"cache_file": map[string]any{
				"enabled":      true,
				"path":         "/etc/sing-box/cache.db",
				"store_fakeip": isFakeIPMode,
			},
			"clash_api": map[string]any{
				"external_controller": "127.0.0.1:9090",
				"secret":              *mihomoSecret,
			},
		},
	}

	b, err := json.MarshalIndent(sbCfg, "", "  ")
	if err != nil {
		rep.Error = err.Error()
		return nil, rep, err
	}
	rep.OK = true
	return b, rep, nil
}

func validateSingBoxConfig(cfgBytes []byte) (string, error) {
	if _, err := os.Stat(singboxBinPath); err != nil {
		return "", fmt.Errorf("未安装 sing-box 二进制 (%s)", singboxBinPath)
	}
	tf, err := os.CreateTemp("", "mam-sb-check-*.json")
	if err != nil {
		return "", fmt.Errorf("创建临时校验文件失败: %v", err)
	}
	tmpPath := tf.Name()
	defer os.Remove(tmpPath)
	if err := tf.Chmod(0o600); err != nil {
		_ = tf.Close()
		return "", err
	}
	if _, err := tf.Write(cfgBytes); err != nil {
		_ = tf.Close()
		return "", err
	}
	if err := tf.Close(); err != nil {
		return "", err
	}
	out, err := exec.Command(singboxBinPath, "check", "-c", tmpPath).CombinedOutput()
	if err != nil {
		return strings.TrimSpace(string(out)), fmt.Errorf("sing-box check 失败: %s", strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

func handleBackendCheck(w http.ResponseWriter, r *http.Request) {
	target := strings.TrimSpace(r.URL.Query().Get("target"))
	if target == "" {
		target = "sing-box"
	}
	if target == "mihomo" {
		out, err := exec.Command(mihomoBinPath, "-t", "-d", filepath.Dir(*mihomoCfgPath), "-f", *mihomoCfgPath).CombinedOutput()
		if err != nil {
			writeJSON(w, 200, map[string]any{"ok": false, "target": "mihomo", "error": strings.TrimSpace(string(out))})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "target": "mihomo", "check_output": "mihomo 配置校验通过"})
		return
	}
	cfgBytes, rep, err := compileSingBoxConfig()
	if err != nil {
		writeJSON(w, 200, rep)
		return
	}
	chkOut, err := validateSingBoxConfig(cfgBytes)
	rep.CheckOutput = chkOut
	if err != nil {
		rep.OK = false
		rep.Error = err.Error()
	}
	writeJSON(w, 200, rep)
}

func waitClashAPIReady(timeout time.Duration) bool {
	return waitProxyServiceReady("", timeout)
}

// waitProxyServiceReady 轮询本机 Clash API (/version) 直到就绪：
// - 一旦返回 HTTP 200 立即放行（不浪费额外等待）；
// - 若指定了 systemd 服务名且其状态明确变为 failed/inactive，立即提前返回 false 触发快速回滚；
// - 若进程仍处于 active/activating（例如 sing-box 正在加载 45 个 .srs 规则集），耐心等满 timeout 绝不误杀。
func waitProxyServiceReady(svcName string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	// 给进程 1 秒的冷启动宽限期再检查 is-active
	startedAt := time.Now()
	for time.Now().Before(deadline) {
		if _, code, err := mihomoReq("GET", "/version", nil); err == nil && code == 200 {
			return true
		}
		if svcName != "" && time.Since(startedAt) > 1500*time.Millisecond {
			st := strings.TrimSpace(runCmd("systemctl", "is-active", svcName))
			if st == "failed" || st == "inactive" || st == "deactivating" {
				return false
			}
		}
		time.Sleep(350 * time.Millisecond)
	}
	return false
}

func flushLocalDNSCache() {
	_ = flushMosDNSCache()
}

func singboxCachePathForFlavor(flavor string) string {
	if flavor == "ref1nd" {
		return singboxRef1ndBinPath
	}
	return singboxOfficialBinPath
}

func copyFileAtomicMode(src, dst string, mode os.FileMode) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if len(data) < 1024*1024 {
		return fmt.Errorf("内核文件 %s 体积异常", src)
	}
	return atomicWriteFile(dst, data, mode)
}

// archiveCurrentSingBoxToFlavorCache 将当前 /usr/local/bin/sing-box 归档到对应分支缓存文件，
// 避免官方版与 reF1nd 互切时重复在线下载。
func archiveCurrentSingBoxToFlavorCache() {
	if _, err := os.Stat(singboxBinPath); err != nil {
		return
	}
	curVer := detectSingBoxVersion(singboxBinPath)
	curFlavor := "official"
	if strings.Contains(strings.ToLower(curVer), "ref1nd") {
		curFlavor = "ref1nd"
	} else if fb, ferr := os.ReadFile(singboxFlavorFile); ferr == nil && strings.TrimSpace(string(fb)) == "ref1nd" {
		curFlavor = "ref1nd"
	}
	cachePath := singboxCachePathForFlavor(curFlavor)
	if _, err := os.Stat(cachePath); os.IsNotExist(err) {
		_ = copyFileAtomicMode(singboxBinPath, cachePath, 0o755)
	}
}

// ensureSingBoxFlavorBinary 确保 /usr/local/bin/sing-box 就绪为指定分支（"official" | "ref1nd"）。
// 若本地缓存已存在则纯本地秒切（0 下载）；仅首次缺失时在线下载一次并校验 SHA-256 永久缓存。
func ensureSingBoxFlavorBinary(wantFlavor string) (bool, error) {
	if wantFlavor != "ref1nd" {
		wantFlavor = "official"
	}
	archiveCurrentSingBoxToFlavorCache()
	cachePath := singboxCachePathForFlavor(wantFlavor)
	downloaded := false
	if _, err := os.Stat(cachePath); err != nil {
		// 首次缺失：从上游 Release 下载并校验 SHA-256
		st, _, rs, _, _, err := fetchSingBoxReleases(false)
		if err != nil {
			return false, err
		}
		var rel *KernelRelease
		if wantFlavor == "ref1nd" {
			rel = rs
		} else {
			rel = st
		}
		if rel == nil || rel.DownloadURL == "" || rel.SHA256 == "" {
			return false, fmt.Errorf("未找到可用的 %s 分支安装包或缺少 SHA-256 校验值", wantFlavor)
		}
		resp, err := downloadViaProxy(rel.DownloadURL)
		if err != nil {
			return false, fmt.Errorf("下载 %s 失败: %w", wantFlavor, err)
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 400 {
			return false, fmt.Errorf("下载 %s 返回 HTTP %d", wantFlavor, resp.StatusCode)
		}
		rawPkg, err := io.ReadAll(io.LimitReader(resp.Body, 180*1024*1024))
		if err != nil {
			return false, fmt.Errorf("读取 %s 安装包失败: %w", wantFlavor, err)
		}
		sum := sha256.Sum256(rawPkg)
		gotSHA := hex.EncodeToString(sum[:])
		if !strings.EqualFold(gotSHA, rel.SHA256) {
			return false, fmt.Errorf("SHA-256 校验不匹配（期望 %s，实际 %s）", rel.SHA256, gotSHA)
		}
		tfBin, err := os.CreateTemp("", "mam-sb-cache-*")
		if err != nil {
			return false, err
		}
		tmpBin := tfBin.Name()
		_ = tfBin.Close()
		defer os.Remove(tmpBin)
		if err := unpackSingBoxBinary(bytes.NewReader(rawPkg), tmpBin); err != nil {
			return false, err
		}
		if err := os.Chmod(tmpBin, 0o755); err != nil {
			return false, err
		}
		if detectSingBoxVersion(tmpBin) == "" {
			return false, fmt.Errorf("解压后的 %s 内核无法运行", wantFlavor)
		}
		if err := copyFileAtomicMode(tmpBin, cachePath, 0o755); err != nil {
			return false, err
		}
		downloaded = true
	}
	if err := copyFileAtomicMode(cachePath, singboxBinPath, 0o755); err != nil {
		return downloaded, err
	}
	_ = os.MkdirAll("/etc/sing-box", 0o755)
	_ = atomicWriteFile(singboxFlavorFile, []byte(wantFlavor+"\n"), 0o644)
	return downloaded, nil
}

func handleBackendSwitch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	var body struct {
		Target string `json:"target"` // "mihomo" | "sing-box" | "ref1nd"
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "invalid json"})
		return
	}
	target := strings.TrimSpace(body.Target)
	if target != "mihomo" && target != "sing-box" && target != "ref1nd" {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "target must be mihomo, sing-box, or ref1nd"})
		return
	}

	mihomoTxnMu.Lock()
	defer mihomoTxnMu.Unlock()

	// 切换内核前自动按 L1→L5 稳定归位跨层乱序规则（如 IP 规则误排在 GFW/海外兜底之前），切换后免手动点修复排序
	_ = ensureNormalizedRulesStateOrder()

	curInfo := getBackendInfo()
	cur := curInfo.Active
	if target == "mihomo" && cur == "mihomo" {
		writeJSON(w, 200, map[string]any{"ok": true, "active": "mihomo", "msg": "当前已在运行 Mihomo 内核"})
		return
	}
	if target == "sing-box" || target == "ref1nd" {
		wantFlavor := "official"
		wantLabel := "sing-box 官方版"
		if target == "ref1nd" {
			wantFlavor = "ref1nd"
			wantLabel = "sing-box reF1nd"
		}
		if cur == "sing-box" && curInfo.SingFlavor == wantFlavor {
			writeJSON(w, 200, map[string]any{"ok": true, "active": "sing-box", "flavor": wantFlavor, "msg": "当前已在运行 " + wantLabel})
			return
		}
		prevBin, _ := os.ReadFile(singboxBinPath)
		prevFlavor := curInfo.SingFlavor
		if prevFlavor == "" {
			prevFlavor = "official"
		}
		downloaded, ferr := ensureSingBoxFlavorBinary(wantFlavor)
		if ferr != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": "准备 " + wantLabel + " 内核失败: " + ferr.Error()})
			return
		}
		cfgBytes, rep, err := compileSingBoxConfig()
		if err != nil {
			if len(prevBin) > 0 {
				_ = atomicWriteFile(singboxBinPath, prevBin, 0o755)
				_ = atomicWriteFile(singboxFlavorFile, []byte(prevFlavor+"\n"), 0o644)
			}
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error(), "report": rep})
			return
		}
		if _, err := validateSingBoxConfig(cfgBytes); err != nil {
			if len(prevBin) > 0 {
				_ = atomicWriteFile(singboxBinPath, prevBin, 0o755)
				_ = atomicWriteFile(singboxFlavorFile, []byte(prevFlavor+"\n"), 0o644)
			}
			writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error(), "report": rep})
			return
		}
		_ = os.MkdirAll(filepath.Dir(singboxCfgPath), 0755)
		if err := atomicWriteFile(singboxCfgPath, cfgBytes, 0o600); err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		_ = exec.Command("systemctl", "stop", mihomoSvcName).Run()
		_ = exec.Command("systemctl", "disable", mihomoSvcName).Run()
		_ = exec.Command("systemctl", "enable", singboxSvcName).Run()
		dpCfg := loadDataPlaneConfig()
		sbReady := func() bool {
			if !waitProxyServiceReady(singboxSvcName, 20*time.Second) {
				return false
			}
			if dpCfg.Mode == "tproxy" && !waitTProxyPortsListening(dpCfg, 6*time.Second) {
				return false
			}
			return true
		}
		if out, err := exec.Command("systemctl", "restart", singboxSvcName).CombinedOutput(); err != nil || !sbReady() {
			// Rollback to previous core/flavor
			if len(prevBin) > 0 {
				_ = atomicWriteFile(singboxBinPath, prevBin, 0o755)
				_ = atomicWriteFile(singboxFlavorFile, []byte(prevFlavor+"\n"), 0o644)
			}
			if cur == "mihomo" {
				_ = exec.Command("systemctl", "stop", singboxSvcName).Run()
				_ = exec.Command("systemctl", "disable", singboxSvcName).Run()
				_ = exec.Command("systemctl", "enable", "--now", mihomoSvcName).Run()
				_ = atomicWriteFile("/etc/mihomo/.ldm-active-proxy", []byte("mihomo\n"), 0o644)
			} else {
				_ = exec.Command("systemctl", "restart", singboxSvcName).Run()
			}
			invalidateBackendCache()
			writeJSON(w, 500, map[string]any{"ok": false, "error": wantLabel + " 启动或探活失败，已自动回滚: " + strings.TrimSpace(string(out))})
			return
		}
		_ = atomicWriteFile("/etc/mihomo/.ldm-active-proxy", []byte("sing-box\n"), 0o644)
		invalidateBackendCache()
		flushLocalDNSCache()
		if policyMgr != nil {
			go policyMgr.evalAllSmart(false)
		}
		modeNote := "本地秒切"
		if downloaded {
			modeNote = "已缓存至本地，后续秒切"
		}
		writeJSON(w, 200, map[string]any{"ok": true, "active": "sing-box", "flavor": wantFlavor, "report": rep, "msg": fmt.Sprintf("已切换至 %s（%s）", wantLabel, modeNote)})
		return
	}

	// Switch back to mihomo: sync latest dataplane, listeners, cf-auto-direct & hosts-opt before starting mihomo so switching never drifts
	dpCfg := loadDataPlaneConfig()
	if rawCfg, rerr := os.ReadFile(*mihomoCfgPath); rerr == nil && len(rawCfg) > 0 {
		synced := applyDataPlaneToMihomoConfig(string(rawCfg), dpCfg)
		synced = replaceListenersSectionInConfig(synced, loadInboundsState())
		if synced != string(rawCfg) {
			_ = atomicWriteFile(*mihomoCfgPath, []byte(synced), 0o600)
		}
	}
	_ = ensureCFAutoDirectInMihomoConfig()
	_ = syncHostsOptToMihomoConfig(collectEffectiveHostsOptMap(loadDNSHostsOptState()))
	_ = exec.Command("systemctl", "stop", singboxSvcName).Run()
	_ = exec.Command("systemctl", "disable", singboxSvcName).Run()
	mhReady := func() bool {
		if !waitProxyServiceReady(mihomoSvcName, 12*time.Second) {
			return false
		}
		if dpCfg.Mode == "tproxy" && !waitTProxyPortsListening(dpCfg, 6*time.Second) {
			return false
		}
		return true
	}
	if out, err := exec.Command("systemctl", "enable", "--now", mihomoSvcName).CombinedOutput(); err != nil || !mhReady() {
		_ = exec.Command("systemctl", "stop", mihomoSvcName).Run()
		if cur == "sing-box" {
			_ = exec.Command("systemctl", "enable", "--now", singboxSvcName).Run()
			_ = atomicWriteFile("/etc/mihomo/.ldm-active-proxy", []byte("sing-box\n"), 0o644)
		}
		invalidateBackendCache()
		writeJSON(w, 500, map[string]any{"ok": false, "error": "mihomo 启动失败，已自动回滚: " + strings.TrimSpace(string(out))})
		return
	}
	_ = atomicWriteFile("/etc/mihomo/.ldm-active-proxy", []byte("mihomo\n"), 0o644)
	invalidateBackendCache()
	flushLocalDNSCache()
	writeJSON(w, 200, map[string]any{"ok": true, "active": "mihomo", "msg": "已无缝切换至 Mihomo 内核（已同步刷新 DNS 缓存）"})
}

func pickSingBoxAMD64Asset(assets []struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}) (string, string) {
	arch := runtime.GOARCH
	if arch != "amd64" && arch != "arm64" {
		arch = "amd64"
	}
	needle := "linux-" + arch + ".tar.gz"
	for _, a := range assets {
		if strings.Contains(a.Name, needle) && !strings.Contains(a.Name, "musl") && !strings.Contains(a.Name, "legacy") && !strings.Contains(a.Name, "glibc") {
			return a.Name, a.BrowserDownloadURL
		}
	}
	for _, a := range assets {
		if strings.Contains(a.Name, needle) && !strings.Contains(a.Name, "musl") {
			return a.Name, a.BrowserDownloadURL
		}
	}
	return "", ""
}

func fetchSingBoxReleases(force bool) (*KernelRelease, *KernelRelease, *KernelRelease, *KernelRelease, time.Time, error) {
	cachedSBReleases.mu.Lock()
	if !force && (cachedSBReleases.stable != nil || cachedSBReleases.ref1ndStable != nil) && time.Since(cachedSBReleases.checkedAt) < 30*time.Minute {
		st, al, rs, ra, ts := cachedSBReleases.stable, cachedSBReleases.alpha, cachedSBReleases.ref1ndStable, cachedSBReleases.ref1ndAlpha, cachedSBReleases.checkedAt
		cachedSBReleases.mu.Unlock()
		return st, al, rs, ra, ts, nil
	}
	cachedSBReleases.mu.Unlock()

	type ghRel struct {
		TagName     string `json:"tag_name"`
		Prerelease  bool   `json:"prerelease"`
		PublishedAt string `json:"published_at"`
		Assets      []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
			UpdatedAt          string `json:"updated_at"`
			Digest             string `json:"digest"`
		} `json:"assets"`
	}
	type plainAsset struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
	}
	toPlain := func(in []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
		UpdatedAt          string `json:"updated_at"`
		Digest             string `json:"digest"`
	}) []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} {
		out := make([]struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		}, len(in))
		for i, a := range in {
			out[i].Name = a.Name
			out[i].BrowserDownloadURL = a.BrowserDownloadURL
		}
		return out
	}
	_ = plainAsset{}

	var stable, alpha, ref1ndStable, ref1ndAlpha *KernelRelease
	if b, err := ghGetJSON("https://api.github.com/repos/SagerNet/sing-box/releases/latest"); err == nil {
		var r ghRel
		if json.Unmarshal(b, &r) == nil && r.TagName != "" {
			name, dl := pickSingBoxAMD64Asset(toPlain(r.Assets))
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
	if b, err := ghGetJSON("https://api.github.com/repos/SagerNet/sing-box/releases?per_page=8"); err == nil {
		var list []ghRel
		if json.Unmarshal(b, &list) == nil {
			for _, r := range list {
				if r.Prerelease {
					name, dl := pickSingBoxAMD64Asset(toPlain(r.Assets))
					if dl != "" {
						digest := ""
						for _, a := range r.Assets {
							if a.Name == name {
								digest = githubAssetDigestSHA256(a.Digest)
								break
							}
						}
						alpha = &KernelRelease{Tag: r.TagName, PublishedAt: r.PublishedAt, AssetName: name, DownloadURL: dl, SHA256: digest}
						break
					}
				}
			}
		}
	}
	// reF1nd fork builds (auto-select v3 or v1 by host CPU ISA)
	if b, err := ghGetJSON("https://api.github.com/repos/DustinWin/proxy-tools/releases/tags/sing-box"); err == nil {
		var r ghRel
		if json.Unmarshal(b, &r) == nil {
			wantSuffix := "-linux-arm64.upx"
			if runtime.GOARCH != "arm64" {
				cpuLvl, _ := detectCPUx86Level()
				wantSuffix = "-linux-amd64-" + cpuLvl + ".upx"
			}
			for _, a := range r.Assets {
				if a.Name == "sing-box-ref1nd-stable"+wantSuffix {
					tag := "reF1nd Stable"
					if len(a.UpdatedAt) >= 10 {
						tag = "reF1nd Stable (" + a.UpdatedAt[:10] + ")"
					}
					ref1ndStable = &KernelRelease{Tag: tag, PublishedAt: a.UpdatedAt, AssetName: a.Name, DownloadURL: a.BrowserDownloadURL, SHA256: githubAssetDigestSHA256(a.Digest)}
				} else if a.Name == "sing-box-ref1nd-testing"+wantSuffix {
					tag := "reF1nd Testing"
					if len(a.UpdatedAt) >= 10 {
						tag = "reF1nd Testing (" + a.UpdatedAt[:10] + ")"
					}
					ref1ndAlpha = &KernelRelease{Tag: tag, PublishedAt: a.UpdatedAt, AssetName: a.Name, DownloadURL: a.BrowserDownloadURL, SHA256: githubAssetDigestSHA256(a.Digest)}
				}
			}
		}
	}
	if stable == nil && alpha == nil && ref1ndStable == nil && ref1ndAlpha == nil {
		return nil, nil, nil, nil, time.Time{}, fmt.Errorf("无法连接 GitHub 获取 sing-box 发布列表")
	}
	now := time.Now()
	cachedSBReleases.mu.Lock()
	cachedSBReleases.stable = stable
	cachedSBReleases.alpha = alpha
	cachedSBReleases.ref1ndStable = ref1ndStable
	cachedSBReleases.ref1ndAlpha = ref1ndAlpha
	cachedSBReleases.checkedAt = now
	cachedSBReleases.mu.Unlock()
	return stable, alpha, ref1ndStable, ref1ndAlpha, now, nil
}

// unpackSingBoxBinary supports .tar.gz archives, .gz single binaries, and raw ELF binaries.
func unpackSingBoxBinary(src io.Reader, dstPath string) error {
	raw, err := io.ReadAll(io.LimitReader(src, 160*1024*1024))
	if err != nil || len(raw) < 1024 {
		return fmt.Errorf("内核文件过小或读取失败")
	}
	var binBytes []byte
	if isGzipMagic(raw) {
		gz, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return fmt.Errorf("gzip 解压失败: %w", err)
		}
		defer gz.Close()
		unpacked, err := io.ReadAll(io.LimitReader(gz, 200*1024*1024))
		if err != nil {
			return fmt.Errorf("解压内容读取失败: %w", err)
		}
		// Check if it is a tar archive containing sing-box binary
		tr := tar.NewReader(bytes.NewReader(unpacked))
		foundTar := false
		for {
			hdr, terr := tr.Next()
			if terr == io.EOF {
				break
			}
			if terr != nil {
				break
			}
			if hdr.Typeflag == tar.TypeReg && filepath.Base(hdr.Name) == "sing-box" {
				binBytes, err = io.ReadAll(io.LimitReader(tr, 200*1024*1024))
				if err != nil {
					return err
				}
				foundTar = true
				break
			}
		}
		if !foundTar {
			binBytes = unpacked
		}
	} else {
		binBytes = raw
	}
	if len(binBytes) < 1024*1024 {
		return fmt.Errorf("解压后文件仅 %d 字节，疑似不是有效的 sing-box 二进制", len(binBytes))
	}
	if err := os.WriteFile(dstPath, binBytes, 0o755); err != nil {
		return err
	}
	return os.Chmod(dstPath, 0o755)
}

func validateAndSwapSingBox(tmpBin string) (string, error) {
	// 1. Validate binary runs (version)
	ver := detectSingBoxVersion(tmpBin)
	if ver == "" {
		return "", fmt.Errorf("新内核无法执行 (sing-box version 校验失败)")
	}
	// 2. Validate against compiled config (check) using private 0600 temp file; never skip check on error
	cfgBytes, _, err := compileSingBoxConfig()
	if err != nil {
		return "", fmt.Errorf("编译现网 sing-box 配置失败，已中止换核: %v", err)
	}
	tf, terr := os.CreateTemp("", "mam-sb-check-*.json")
	if terr != nil {
		return "", fmt.Errorf("创建临时校验文件失败，已中止换核: %v", terr)
	}
	tmpCfg := tf.Name()
	defer os.Remove(tmpCfg)
	if cerr := tf.Chmod(0o600); cerr != nil {
		_ = tf.Close()
		return "", fmt.Errorf("设置临时校验文件权限失败: %v", cerr)
	}
	if _, werr := tf.Write(cfgBytes); werr != nil {
		_ = tf.Close()
		return "", fmt.Errorf("写入临时校验配置失败: %v", werr)
	}
	if cerr := tf.Close(); cerr != nil {
		return "", fmt.Errorf("关闭临时校验配置失败: %v", cerr)
	}
	if out, cerr := exec.Command(tmpBin, "check", "-c", tmpCfg).CombinedOutput(); cerr != nil {
		return "", fmt.Errorf("新 sing-box 校验现网配置失败: %s", strings.TrimSpace(string(out)))
	}
	// 3. Backup current binary
	oldBytes, err := os.ReadFile(singboxBinPath)
	if err != nil {
		return "", fmt.Errorf("读取当前 sing-box 内核失败，已中止更新: %w", err)
	}
	if len(oldBytes) == 0 {
		return "", fmt.Errorf("当前 sing-box 内核为空，无法创建可靠备份，已中止更新")
	}
	if err := atomicWriteFile(singboxBakPath, oldBytes, 0o755); err != nil {
		return "", fmt.Errorf("备份当前 sing-box 内核失败，已中止更新: %w", err)
	}

	isRunning := (getBackendInfo().Active == "sing-box")
	if isRunning {
		_ = exec.Command("systemctl", "stop", singboxSvcName).Run()
	}
	// 4. Replace binary
	if err := os.Rename(tmpBin, singboxBinPath); err != nil {
		b, rerr := os.ReadFile(tmpBin)
		if rerr != nil {
			if isRunning {
				_ = exec.Command("systemctl", "start", singboxSvcName).Run()
			}
			return "", err
		}
		if werr := atomicWriteFile(singboxBinPath, b, 0o755); werr != nil {
			if isRunning {
				_ = exec.Command("systemctl", "start", singboxSvcName).Run()
			}
			return "", werr
		}
		_ = os.Remove(tmpBin)
	}
	_ = os.Chmod(singboxBinPath, 0o755)
	invalidateBackendCache()

	if !isRunning {
		return ver, nil
	}
	// 5. Restart & health check; auto-rollback on failure
	_ = exec.Command("systemctl", "start", singboxSvcName).Run()
	if waitProxyServiceReady(singboxSvcName, 20*time.Second) {
		invalidateBackendCache()
		return ver, nil
	}
	rolledBack := false
	if bakBytes, err := os.ReadFile(singboxBakPath); err == nil && len(bakBytes) > 0 {
		_ = exec.Command("systemctl", "stop", singboxSvcName).Run()
		if werr := atomicWriteFile(singboxBinPath, bakBytes, 0o755); werr == nil {
			_ = exec.Command("systemctl", "start", singboxSvcName).Run()
			rolledBack = true
		}
	}
	if rolledBack {
		return "", fmt.Errorf("新 sing-box 启动探活超时，已自动回滚至旧版内核")
	}
	return "", fmt.Errorf("新 sing-box 启动探活超时，且自动回滚旧版内核失败，请人工检查 %s", singboxBinPath)
}

func handleSingBoxKernelStatus(w http.ResponseWriter, r *http.Request) {
	_, isaDesc := detectCPUx86Level()
	st := KernelStatus{
		CurrentVersion: detectSingBoxVersion(singboxBinPath),
		CPUISA:         isaDesc,
	}
	if _, err := os.Stat(singboxBakPath); err == nil {
		st.HasBackup = true
		st.BackupVersion = detectSingBoxVersion(singboxBakPath)
	}
	if r.URL.Query().Get("check") == "1" {
		force := r.URL.Query().Get("refresh") == "1"
		stable, alpha, rStable, rAlpha, ts, err := fetchSingBoxReleases(force)
		if err != nil {
			st.CheckError = err.Error()
		} else {
			st.Stable = stable
			st.Alpha = alpha
			st.Ref1ndStable = rStable
			st.Ref1ndAlpha = rAlpha
			st.CheckedAt = ts.Format(time.RFC3339)
		}
	}
	writeJSON(w, 200, map[string]any{"ok": true, "kernel": st})
}

func handleSingBoxKernelUpgrade(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	if !kernelMu.TryLock() {
		writeJSON(w, 409, map[string]any{"ok": false, "error": "已有内核更换任务正在进行"})
		return
	}
	defer kernelMu.Unlock()

	var body struct {
		Channel string `json:"channel"` // "stable" | "alpha"
		URL     string `json:"url"`
		SHA256  string `json:"sha256"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "invalid json"})
		return
	}
	dlURL := strings.TrimSpace(body.URL)
	expectedSHA := ""
	if dlURL == "" {
		st, al, rs, ra, _, err := fetchSingBoxReleases(false)
		if err != nil {
			writeJSON(w, 502, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		switch body.Channel {
		case "alpha":
			if al == nil {
				writeJSON(w, 404, map[string]any{"ok": false, "error": "未找到 sing-box Pre-release 版本"})
				return
			}
			dlURL = al.DownloadURL
			expectedSHA = al.SHA256
		case "ref1nd_stable":
			if rs == nil {
				writeJSON(w, 404, map[string]any{"ok": false, "error": "未找到 sing-box reF1nd 稳定版"})
				return
			}
			dlURL = rs.DownloadURL
			expectedSHA = rs.SHA256
		case "ref1nd_alpha":
			if ra == nil {
				writeJSON(w, 404, map[string]any{"ok": false, "error": "未找到 sing-box reF1nd 测试版"})
				return
			}
			dlURL = ra.DownloadURL
			expectedSHA = ra.SHA256
		default:
			if st == nil {
				writeJSON(w, 404, map[string]any{"ok": false, "error": "未找到 sing-box 稳定版本"})
				return
			}
			dlURL = st.DownloadURL
			expectedSHA = st.SHA256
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
		writeJSON(w, 502, map[string]any{"ok": false, "error": "下载失败: " + err.Error()})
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
	tfBin, err := os.CreateTemp("", "mam-sing-box-new-*.bin")
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "创建临时文件失败: " + err.Error()})
		return
	}
	tmpBin := tfBin.Name()
	_ = tfBin.Close()
	defer os.Remove(tmpBin)
	if err := unpackSingBoxBinary(bytes.NewReader(rawPkg), tmpBin); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	ver, err := validateAndSwapSingBox(tmpBin)
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	flavor := "official"
	if body.Channel == "ref1nd_stable" || body.Channel == "ref1nd_alpha" || strings.Contains(strings.ToLower(ver), "ref1nd") {
		flavor = "ref1nd"
	}
	_ = os.MkdirAll("/etc/sing-box", 0o755)
	_ = copyFileAtomicMode(singboxBinPath, singboxCachePathForFlavor(flavor), 0o755)
	_ = atomicWriteFile(singboxFlavorFile, []byte(flavor+"\n"), 0o644)
	invalidateBackendCache()
	writeJSON(w, 200, map[string]any{"ok": true, "version": ver, "flavor": flavor})
}

func handleSingBoxKernelUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	if !kernelMu.TryLock() {
		writeJSON(w, 409, map[string]any{"ok": false, "error": "已有内核更换任务正在进行"})
		return
	}
	defer kernelMu.Unlock()

	if err := r.ParseMultipartForm(150 << 20); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "上传解析失败: " + err.Error()})
		return
	}
	f, _, err := r.FormFile("file")
	if err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "缺少 file 字段"})
		return
	}
	defer f.Close()

	tfBin, err := os.CreateTemp("", "mam-sing-box-upload-*.bin")
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "创建临时文件失败: " + err.Error()})
		return
	}
	tmpBin := tfBin.Name()
	_ = tfBin.Close()
	defer os.Remove(tmpBin)
	if err := unpackSingBoxBinary(f, tmpBin); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	ver, err := validateAndSwapSingBox(tmpBin)
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	flavor := "official"
	if strings.Contains(strings.ToLower(ver), "ref1nd") {
		flavor = "ref1nd"
	}
	_ = os.MkdirAll("/etc/sing-box", 0o755)
	_ = copyFileAtomicMode(singboxBinPath, singboxCachePathForFlavor(flavor), 0o755)
	_ = atomicWriteFile(singboxFlavorFile, []byte(flavor+"\n"), 0o644)
	invalidateBackendCache()
	writeJSON(w, 200, map[string]any{"ok": true, "version": ver, "flavor": flavor})
}

func handleSingBoxKernelRollback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	if !kernelMu.TryLock() {
		writeJSON(w, 409, map[string]any{"ok": false, "error": "已有内核更换任务正在进行"})
		return
	}
	defer kernelMu.Unlock()

	bakBytes, err := os.ReadFile(singboxBakPath)
	if err != nil || len(bakBytes) == 0 {
		writeJSON(w, 404, map[string]any{"ok": false, "error": "没有可回滚的 sing-box 备份内核"})
		return
	}
	isRunning := (getBackendInfo().Active == "sing-box")
	if isRunning {
		_ = exec.Command("systemctl", "stop", singboxSvcName).Run()
	}
	if err := atomicWriteFile(singboxBinPath, bakBytes, 0o755); err != nil {
		if isRunning {
			_ = exec.Command("systemctl", "start", singboxSvcName).Run()
		}
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if isRunning {
		_ = exec.Command("systemctl", "start", singboxSvcName).Run()
		_ = waitProxyServiceReady(singboxSvcName, 20*time.Second)
	}
	rbVer := detectSingBoxVersion(singboxBinPath)
	rbFlavor := "official"
	if strings.Contains(strings.ToLower(rbVer), "ref1nd") {
		rbFlavor = "ref1nd"
	}
	_ = os.MkdirAll("/etc/sing-box", 0o755)
	_ = copyFileAtomicMode(singboxBinPath, singboxCachePathForFlavor(rbFlavor), 0o755)
	_ = atomicWriteFile(singboxFlavorFile, []byte(rbFlavor+"\n"), 0o644)
	invalidateBackendCache()
	writeJSON(w, 200, map[string]any{"ok": true, "version": rbVer, "flavor": rbFlavor})
}
