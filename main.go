package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"crypto/tls"
	"embed"
	"encoding/hex"
	"encoding/json"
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
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed static/index.html static/mam.css static/mam.js
var staticFS embed.FS

var (
	listenAddr     = flag.String("listen", ":80", "HTTP listen address")
	mihomoAPI      = flag.String("mihomo-api", "http://127.0.0.1:9090", "mihomo Clash API base URL")
	mihomoSecret   = flag.String("mihomo-secret", "", "mihomo Clash API secret")
	trustedProxies = flag.String("trusted-proxies", "127.0.0.1/8,::1/128", "comma-separated trusted reverse proxy IPs/CIDRs for client IP headers")
	mosdnsAPI      = flag.String("mosdns-api", "http://127.0.0.1:9099", "MosDNS API base URL")
	mihomoCfgPath  = flag.String("mihomo-config", "/etc/mihomo/config.yaml", "mihomo config.yaml path")
	customDir      = flag.String("custom-dir", "/etc/mihomo/rules", "custom rule yaml directory")
	httpClient     = &http.Client{
		Timeout: 15 * time.Second,
		Transport: &http.Transport{
			MaxIdleConns:        64,
			MaxIdleConnsPerHost: 16,
			IdleConnTimeout:     90 * time.Second,
		},
	}
	sysCache struct {
		mu          sync.Mutex
		groState    string
		groAt       time.Time
		mosdnsState string
		mosdnsAt    time.Time
		mosdnsVer   string
		mosdnsVerAt time.Time
	}
)

type precompressedAsset struct {
	raw  []byte
	gz   []byte
	etag string
	ct   string
}

func makePrecompressedAsset(path, contentType string) precompressedAsset {
	raw, _ := staticFS.ReadFile(path)
	var buf bytes.Buffer
	gw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	_, _ = gw.Write(raw)
	_ = gw.Close()
	sum := sha256.Sum256(raw)
	return precompressedAsset{
		raw:  raw,
		gz:   buf.Bytes(),
		etag: `"` + hex.EncodeToString(sum[:8]) + `"`,
		ct:   contentType,
	}
}

func servePrecompressedAsset(a precompressedAsset) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", a.ct)
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("ETag", a.etag)
		w.Header().Set("Vary", "Accept-Encoding")
		if r.Header.Get("If-None-Match") == a.etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") && len(a.gz) > 0 {
			w.Header().Set("Content-Encoding", "gzip")
			_, _ = w.Write(a.gz)
			return
		}
		_, _ = w.Write(a.raw)
	}
}

func readUtunMTU() string {
	if b, err := os.ReadFile("/sys/class/net/utun/mtu"); err == nil {
		return strings.TrimSpace(string(b))
	}
	return ""
}

func readEth0GROCached() string {
	sysCache.mu.Lock()
	if sysCache.groState != "" && time.Since(sysCache.groAt) < 60*time.Second {
		v := sysCache.groState
		sysCache.mu.Unlock()
		return v
	}
	sysCache.mu.Unlock()
	groState := "unknown"
	if out := runCmd("ethtool", "-k", "eth0"); out != "" {
		for _, l := range strings.Split(out, "\n") {
			if strings.HasPrefix(l, "generic-receive-offload:") {
				groState = strings.TrimSpace(strings.TrimPrefix(l, "generic-receive-offload:"))
			}
		}
	}
	sysCache.mu.Lock()
	sysCache.groState = groState
	sysCache.groAt = time.Now()
	sysCache.mu.Unlock()
	return groState
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func mihomoReq(method, path string, body []byte) ([]byte, int, error) {
	req, err := http.NewRequest(method, strings.TrimRight(*mihomoAPI, "/")+path, bytes.NewReader(body))
	if err != nil {
		return nil, 500, err
	}
	if *mihomoSecret != "" {
		req.Header.Set("Authorization", "Bearer "+*mihomoSecret)
	}
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, 502, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return b, resp.StatusCode, nil
}

func runCmd(name string, args ...string) string {
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		return strings.TrimSpace(string(out))
	}
	return strings.TrimSpace(string(out))
}

func readMemInfo() (totalMB, usedMB int) {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, 0
	}
	var totalKB, freeKB, availKB, buffersKB, cachedKB, sreclaimKB int
	for _, line := range strings.Split(string(b), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		v, _ := strconv.Atoi(fields[1])
		switch fields[0] {
		case "MemTotal:":
			totalKB = v
		case "MemFree:":
			freeKB = v
		case "MemAvailable:":
			availKB = v
		case "Buffers:":
			buffersKB = v
		case "Cached:":
			cachedKB = v
		case "SReclaimable:":
			sreclaimKB = v
		}
	}
	// 采用与 free 命令一致的真实应用已用口径，避免 ARM/嵌入式 CMA 保留区与 PageCache 导致 MemTotal-MemAvailable 虚高
	usedKB := totalKB - freeKB - buffersKB - cachedKB - sreclaimKB
	if freeKB == 0 || usedKB < 0 {
		usedKB = totalKB - availKB
		if usedKB < 0 {
			usedKB = 0
		}
	}
	return totalKB / 1024, usedKB / 1024
}

var panelStartUnix = time.Now().Unix()

func readLoadAndUptime() (load1 float64, uptimeSec int64) {
	if b, err := os.ReadFile("/proc/loadavg"); err == nil {
		fields := strings.Fields(string(b))
		if len(fields) > 0 {
			load1, _ = strconv.ParseFloat(fields[0], 64)
		}
	}
	if b, err := os.ReadFile("/proc/uptime"); err == nil {
		fields := strings.Fields(string(b))
		if len(fields) > 0 {
			if f, err := strconv.ParseFloat(fields[0], 64); err == nil {
				uptimeSec = int64(f)
			}
		}
	}
	return
}

type coreProcStat struct {
	Key    string  `json:"key"`
	Label  string  `json:"label"`
	Color  string  `json:"color"`
	CPUPct float64 `json:"cpu_pct"`
	MemMB  float64 `json:"mem_mb"`
}

var procSampleState struct {
	mu       sync.Mutex
	sysTotal uint64
	sysIdle  uint64
	procCPU  map[string]uint64
	lastCPUP float64
	lastMap  map[string]float64
	hasPrev  bool
}

func readSystemCPUTicks() (total, idle uint64, ok bool) {
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0, 0, false
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "cpu ") {
			fs := strings.Fields(line)[1:]
			for i, f := range fs {
				v, _ := strconv.ParseUint(f, 10, 64)
				total += v
				if i == 3 || i == 4 {
					idle += v
				}
			}
			return total, idle, total > 0
		}
	}
	return 0, 0, false
}

func readCoreProcessStats(totalMemMB int, load1 float64) (float64, []coreProcStat) {
	_ = totalMemMB
	defs := []struct {
		key   string
		label string
		color string
	}{
		{"proxy", "Mihomo", "#3b82f6"},
		{"mosdns", "MosDNS", "#34d399"},
		{"panel", "m@m 面板", "#a78bfa"},
	}

	curTicks := map[string]uint64{}
	curRSSKB := map[string]uint64{}
	proxyName := "Mihomo"

	entries, _ := os.ReadDir("/proc")
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		if len(name) == 0 || name[0] < '0' || name[0] > '9' {
			continue
		}
		commB, err := os.ReadFile("/proc/" + name + "/comm")
		if err != nil {
			continue
		}
		comm := strings.TrimSpace(string(commB))
		role := ""
		switch comm {
		case "mihomo":
			role = "proxy"
			proxyName = "Mihomo"
		case "sing-box":
			role = "proxy"
			proxyName = "sing-box"
		case "mosdns":
			role = "mosdns"
		case "mam-panel":
			role = "panel"
		default:
			continue
		}

		if statB, err := os.ReadFile("/proc/" + name + "/stat"); err == nil {
			s := string(statB)
			if rp := strings.LastIndex(s, ")"); rp > 0 && rp+2 < len(s) {
				fs := strings.Fields(s[rp+2:])
				if len(fs) > 13 {
					ut, _ := strconv.ParseUint(fs[11], 10, 64)
					st, _ := strconv.ParseUint(fs[12], 10, 64)
					curTicks[role] += ut + st
				}
			}
		}
		if stB, err := os.ReadFile("/proc/" + name + "/status"); err == nil {
			for _, line := range strings.Split(string(stB), "\n") {
				if strings.HasPrefix(line, "VmRSS:") {
					fs := strings.Fields(line)
					if len(fs) >= 2 {
						kb, _ := strconv.ParseUint(fs[1], 10, 64)
						curRSSKB[role] += kb
					}
					break
				}
			}
		}
	}

	sysTot, sysIdle, hasSys := readSystemCPUTicks()
	procSampleState.mu.Lock()
	defer procSampleState.mu.Unlock()

	if procSampleState.procCPU == nil {
		procSampleState.procCPU = map[string]uint64{}
		procSampleState.lastMap = map[string]float64{}
	}

	sysPct := procSampleState.lastCPUP
	if hasSys && procSampleState.hasPrev && sysTot > procSampleState.sysTotal {
		dTot := float64(sysTot - procSampleState.sysTotal)
		dIdle := float64(0)
		if sysIdle >= procSampleState.sysIdle {
			dIdle = float64(sysIdle - procSampleState.sysIdle)
		}
		if dTot >= 10 {
			busy := dTot - dIdle
			if busy < 0 {
				busy = 0
			}
			sysPct = math.Round((busy/dTot)*1000) / 10
			if sysPct > 100 {
				sysPct = 100
			}
			procSampleState.lastCPUP = sysPct

			for _, d := range defs {
				prev := procSampleState.procCPU[d.key]
				cur := curTicks[d.key]
				if cur >= prev {
					p := math.Round((float64(cur-prev)/dTot)*1000) / 10
					if p > 100 {
						p = 100
					}
					procSampleState.lastMap[d.key] = p
				}
			}
			procSampleState.sysTotal = sysTot
			procSampleState.sysIdle = sysIdle
			for _, d := range defs {
				procSampleState.procCPU[d.key] = curTicks[d.key]
			}
		}
	} else if hasSys {
		procSampleState.sysTotal = sysTot
		procSampleState.sysIdle = sysIdle
		for _, d := range defs {
			procSampleState.procCPU[d.key] = curTicks[d.key]
		}
		procSampleState.hasPrev = true
		cpus := float64(runtime.NumCPU())
		if cpus < 1 {
			cpus = 1
		}
		sysPct = math.Round(math.Min(100, (load1/cpus)*100)*10) / 10
		procSampleState.lastCPUP = sysPct
	}

	out := make([]coreProcStat, 0, len(defs))
	for _, d := range defs {
		lbl := d.label
		if d.key == "proxy" {
			lbl = proxyName
		}
		out = append(out, coreProcStat{
			Key:    d.key,
			Label:  lbl,
			Color:  d.color,
			CPUPct: procSampleState.lastMap[d.key],
			MemMB:  math.Round((float64(curRSSKB[d.key])/1024.0)*10) / 10,
		})
	}
	return sysPct, out
}

func handleOverview(w http.ResponseWriter, r *http.Request) {
	totalMB, usedMB := readMemInfo()
	load1, uptimeSec := readLoadAndUptime()
	var mVer map[string]any
	if b, code, err := mihomoReq("GET", "/version", nil); err == nil && code == 200 {
		_ = json.Unmarshal(b, &mVer)
	}
	var conns struct {
		DownloadTotal int64            `json:"downloadTotal"`
		UploadTotal   int64            `json:"uploadTotal"`
		Connections   []map[string]any `json:"connections"`
	}
	if b, code, err := mihomoReq("GET", "/connections", nil); err == nil && code == 200 {
		_ = json.Unmarshal(b, &conns)
	}
	utunMTU := readUtunMTU()
	groState := readEth0GROCached()
	cpuPct, procs := readCoreProcessStats(totalMB, load1)
	backend := getBackendInfo()
	mosCfg := loadMosDNSConfig()
	mosMetrics := getMosDNSMetrics()
	mosVer := readMosDNSVersionCached()
	mosActive := readMosDNSActiveCached()
	proxyState := backend.Mihomo
	if backend.Active == "sing-box" {
		proxyState = backend.SingBox
	}
	writeJSON(w, 200, map[string]any{
		"ok":            true,
		"panel_version": panelVersion,
		"system": map[string]any{
			"mem_total_mb": totalMB,
			"mem_used_mb":  usedMB,
			"cpus":         runtime.NumCPU(),
			"cpu_pct":      cpuPct,
			"procs":        procs,
			"load1":        load1,
			"uptime_sec":   uptimeSec,
			"utun_mtu":     utunMTU,
			"eth0_gro":     groState,
		},
		"services": map[string]any{
			"mihomo":  backend.Mihomo,
			"singbox": backend.SingBox,
			"proxy":   proxyState,
			"mosdns":  mosActive,
		},
		"mosdns": map[string]any{
			"version":        mosVer,
			"mode":           mosCfg.Mode,
			"query_total":    mosMetrics.QueryTotal,
			"cache_hit_rate": mosMetrics.CacheHitRate,
			"cache_size":     mosMetrics.CacheSize,
		},
		"backend": backend,
		"updates": buildCoreUpdatesSummary(mosVer, backend.MihomoVer, backend.SingVer),
		"mihomo": map[string]any{
			"version":        mVer,
			"download_total": conns.DownloadTotal,
			"upload_total":   conns.UploadTotal,
			"active_conns":   len(conns.Connections),
		},
	})
}

func handleProxies(w http.ResponseWriter, r *http.Request) {
	b, code, err := mihomoReq("GET", "/proxies", nil)
	if err != nil {
		writeJSON(w, 502, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if code != 200 {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(code)
		_, _ = w.Write(b)
		return
	}
	var root struct {
		Proxies map[string]any `json:"proxies"`
	}
	if err := json.Unmarshal(b, &root); err != nil || root.Proxies == nil {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(code)
		_, _ = w.Write(b)
		return
	}
	// Merge leaf nodes from /providers/proxies so UI and delay lookups see all subscription nodes
	if pb, pcode, perr := mihomoReq("GET", "/providers/proxies", nil); perr == nil && pcode == 200 {
		var provResp struct {
			Providers map[string]struct {
				Proxies []map[string]any `json:"proxies"`
			} `json:"providers"`
		}
		if json.Unmarshal(pb, &provResp) == nil {
			for _, prov := range provResp.Providers {
				for _, node := range prov.Proxies {
					if name, ok := node["name"].(string); ok && name != "" {
						if _, exists := root.Proxies[name]; !exists {
							root.Proxies[name] = node
						}
					}
				}
			}
		}
	}
	writeJSON(w, 200, root)
}

func handleProxySelect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	var body struct {
		Group string `json:"group"`
		Node  string `json:"node"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Group == "" || body.Node == "" {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "group and node required"})
		return
	}
	if policyMgr != nil {
		snap := policyMgr.snapshot()
		if gp, ok := snap.Groups[body.Group]; ok && isNodeDisabled(gp, body.Node) {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "该节点已停用，请先启用后再选择"})
			return
		}
	}
	payload, _ := json.Marshal(map[string]string{"name": body.Node})
	b, code, err := mihomoReq("PUT", "/proxies/"+url.PathEscape(body.Group), payload)
	if err != nil {
		writeJSON(w, 502, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if code >= 400 {
		writeJSON(w, code, map[string]any{"ok": false, "error": string(b)})
		return
	}
	flushProxyConnectionsAsync()
	writeJSON(w, 200, map[string]any{"ok": true, "conns_flushed": true})
}

func handleProxyDelay(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	var body struct {
		Group string `json:"group"`
		Node  string `json:"node"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	testURL := url.QueryEscape("http://cp.cloudflare.com/generate_204")
	var ep string
	if body.Group != "" {
		ep = fmt.Sprintf("/group/%s/delay?timeout=5000&url=%s", url.PathEscape(body.Group), testURL)
	} else if body.Node != "" {
		ep = fmt.Sprintf("/proxies/%s/delay?timeout=5000&url=%s", url.PathEscape(body.Node), testURL)
	} else {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "group or node required"})
		return
	}
	b, code, err := mihomoReq("GET", ep, nil)
	if err != nil {
		writeJSON(w, 502, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	// Fallback for sing-box / reF1nd where /proxies/{node}/delay may return 404:
	// test the smallest selector/urltest group containing this node and extract its delay.
	if code == 404 && body.Node != "" {
		if proxies, perr := fetchMihomoProxies(); perr == nil {
			bestGrp := ""
			bestLen := 1 << 30
			for gName, g := range proxies {
				if len(g.All) == 0 {
					continue
				}
				for _, m := range g.All {
					if m == body.Node {
						if len(g.All) < bestLen {
							bestLen = len(g.All)
							bestGrp = gName
						}
						break
					}
				}
			}
			if bestGrp != "" {
				gep := fmt.Sprintf("/group/%s/delay?timeout=5000&url=%s", url.PathEscape(bestGrp), testURL)
				if gb, gcode, gerr := mihomoReq("GET", gep, nil); gerr == nil && gcode == 200 {
					var delays map[string]int
					if json.Unmarshal(gb, &delays) == nil {
						if d, ok := delays[body.Node]; ok && d > 0 {
							writeJSON(w, 200, map[string]any{"delay": d})
							return
						}
						writeJSON(w, 504, map[string]any{"ok": false, "error": "节点测速超时或不可达"})
						return
					}
				}
			}
		}
	}
	if code == 200 && body.Group != "" && policyMgr != nil {
		if _, err := policyMgr.evaluateGroupStrict(body.Group, false, false, true); err == nil {
			// Also evaluate any smart child region groups referenced inside a business group
			if proxies, err := fetchMihomoProxies(); err == nil {
				if g, ok := proxies[body.Group]; ok {
					snap := policyMgr.snapshot()
					for _, child := range g.All {
						if gp, exists := snap.Groups[child]; exists && isAutoMode(gp.Mode) {
							_, _ = policyMgr.evaluateGroupStrict(child, false, false, gp.Mode == "smart")
						}
					}
				}
			}
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_, _ = w.Write(b)
}

func extractProviderURLs(cfgText string) map[string]string {
	res := map[string]string{}
	cfgText = strings.ReplaceAll(cfgText, "\r\n", "\n")
	lines := strings.Split(cfgText, "\n")
	// 兼容 flow 写法: proxy-providers: {sub: {type: http, url: "...", ...}}
	if ps, pe, rest := topLevelSectionRange(lines, "proxy-providers"); ps >= 0 && strings.HasPrefix(strings.TrimSpace(rest), "{") {
		joined, _ := flowSectionText(lines, ps, pe, rest)
		if inner, bracket, ok := flowInner(joined); ok && bracket == '{' {
			for _, item := range splitYAMLFlowItems(inner) {
				k, v, ok := parseYAMLKeyAt(strings.TrimSpace(item))
				if !ok {
					continue
				}
				pname := unquoteYAMLScalar(k)
				if pname == "" {
					continue
				}
				if subInner, sb, ok2 := flowInner(v); ok2 && sb == '{' {
					for _, kv := range splitYAMLFlowItems(subInner) {
						sk, sv, ok3 := parseYAMLKeyAt(strings.TrimSpace(kv))
						if ok3 && sk == "url" {
							res[pname] = unquoteYAMLScalar(sv)
							break
						}
					}
				}
			}
		}
		return res
	}
	inProviders := false
	curName := ""
	for _, raw := range lines {
		trim := strings.TrimSpace(raw)
		if !strings.HasPrefix(raw, " ") && strings.HasSuffix(trim, ":") {
			inProviders = (trim == "proxy-providers:")
			curName = ""
			continue
		}
		if !inProviders {
			continue
		}
		if strings.HasPrefix(raw, "  ") && !strings.HasPrefix(raw, "    ") && strings.HasSuffix(trim, ":") {
			curName = unquoteYAMLScalar(strings.TrimSuffix(trim, ":"))
			continue
		}
		if curName != "" && strings.HasPrefix(raw, "    ") && !strings.HasPrefix(raw, "      ") && strings.HasPrefix(trim, "url:") {
			u := strings.TrimSpace(strings.TrimPrefix(trim, "url:"))
			u = strings.Trim(u, `"'`)
			res[curName] = u
		}
	}
	return res
}

func hasUnsafeLineChars(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f || r == 0x85 || r == 0x2028 || r == 0x2029 {
			return true
		}
	}
	return false
}

func updateProviderURLInConfig(cfgText, name, newURL string) (string, error) {
	if hasUnsafeLineChars(newURL) {
		return "", fmt.Errorf("订阅 URL 包含非法控制符或换行符")
	}
	lines := strings.Split(cfgText, "\n")
	inProviders := false
	curName := ""
	updated := false
	for i, raw := range lines {
		trim := strings.TrimSpace(raw)
		if !strings.HasPrefix(raw, " ") && strings.HasSuffix(trim, ":") {
			inProviders = (trim == "proxy-providers:")
			curName = ""
			continue
		}
		if !inProviders {
			continue
		}
		if strings.HasPrefix(raw, "  ") && !strings.HasPrefix(raw, "    ") && strings.HasSuffix(trim, ":") {
			curName = strings.TrimSuffix(trim, ":")
			continue
		}
		if curName == name && strings.HasPrefix(raw, "    ") && !strings.HasPrefix(raw, "      ") && strings.HasPrefix(trim, "url:") {
			indent := raw[:len(raw)-len(strings.TrimLeft(raw, " "))]
			lines[i] = fmt.Sprintf(`%surl: %q`, indent, newURL)
			updated = true
			break
		}
	}
	if !updated {
		return "", fmt.Errorf("provider %q not found in config", name)
	}
	return strings.Join(lines, "\n"), nil
}

func handleProviders(w http.ResponseWriter, r *http.Request) {
	b, code, err := mihomoReq("GET", "/providers/proxies", nil)
	if err != nil {
		writeJSON(w, 502, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	var raw map[string]any
	_ = json.Unmarshal(b, &raw)
	cfgBytes, _ := os.ReadFile(*mihomoCfgPath)
	urls := extractProviderURLs(string(cfgBytes))
	mounted := listProviderUseMap(string(cfgBytes))
	writeJSON(w, code, map[string]any{
		"ok":        code == 200,
		"providers": raw["providers"],
		"urls":      urls,
		"mounted":   mounted,
	})
}

func handleProviderRefresh(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if body.Name == "" {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "name required"})
		return
	}
	// 刷新前快照：更新时间 + 节点数，刷新后必须真变化/有节点才报成功。
	type providerSnap struct {
		UpdatedAt string
		Nodes     int
		Found     bool
	}
	snap := func() providerSnap {
		var s providerSnap
		pb, pcode, perr := mihomoReq("GET", "/providers/proxies/"+url.PathEscape(body.Name), nil)
		if perr != nil || pcode != 200 {
			return s
		}
		var p struct {
			UpdatedAt string           `json:"updatedAt"`
			Proxies   []map[string]any `json:"proxies"`
		}
		if json.Unmarshal(pb, &p) == nil {
			s = providerSnap{UpdatedAt: p.UpdatedAt, Nodes: len(p.Proxies), Found: true}
		}
		return s
	}
	before := snap()
	b, code, err := mihomoReq("PUT", "/providers/proxies/"+url.PathEscape(body.Name), nil)
	if err != nil || code >= 400 {
		// 给可行动的诊断而不是内核原文：订阅源不可达（隔离网/内网地址
		// 被挡/WAN 未通）时旧节点保留，刷新失败不等于订阅丢失。
		hint := "请检查 WAN 是否已连通、订阅地址是否可达；旧节点已保留，可稍后重试"
		if cfgBytes, rerr := os.ReadFile(*mihomoCfgPath); rerr == nil {
			if u := extractProviderURLs(string(cfgBytes))[body.Name]; u != "" {
				if pu, perr := url.Parse(u); perr == nil {
					if ip := net.ParseIP(pu.Hostname()); ip != nil && ip.IsPrivate() {
						hint = fmt.Sprintf("订阅源是内网地址 %s，当前网络若与该内网隔离（如测试台隔离网）必然刷新失败；旧节点已保留，连通该内网或换公网订阅地址后重试", pu.Host)
					}
				}
			}
		}
		detail := strings.TrimSpace(string(b))
		if err != nil {
			detail = err.Error()
		}
		writeJSON(w, 502, map[string]any{"ok": false,
			"error": fmt.Sprintf("订阅 %s 刷新失败：%s。%s", body.Name, detail, hint)})
		return
	}
	after := snap()
	if after.Found && after.Nodes == 0 {
		writeJSON(w, 502, map[string]any{"ok": false,
			"error": fmt.Sprintf("订阅 %s 刷新后节点数为 0，已保留旧缓存，请检查订阅内容是否有效", body.Name)})
		return
	}
	flushProxyConnectionsAsync()
	writeJSON(w, 200, map[string]any{"ok": true, "conns_flushed": true,
		"nodes": after.Nodes, "updated_at": after.UpdatedAt,
		"changed": !before.Found || before.UpdatedAt != after.UpdatedAt})
}

func handleProviderURL(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "PUT only"})
		return
	}
	mihomoTxnMu.Lock()
	defer mihomoTxnMu.Unlock()
	var body struct {
		Name string `json:"name"`
		URL  string `json:"url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Name == "" || !strings.HasPrefix(body.URL, "http") {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "valid name and http(s) url required"})
		return
	}
	raw, err := os.ReadFile(*mihomoCfgPath)
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	next, err := updateProviderURLInConfig(string(raw), body.Name, body.URL)
	if err != nil {
		writeJSON(w, 404, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if err := applyConfigWithRollback(next); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "应用订阅 URL 失败已回滚: " + err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "conns_flushed": true})
}

// normalizeCustomDomainValue returns a lowercase, validated domain value.
// It accepts an optional +. / . suffix marker on input; callers decide exact
// versus suffix semantics before calling it.
func normalizeCustomDomainValue(raw string) (string, bool) {
	d := strings.ToLower(strings.TrimSpace(raw))
	d = strings.TrimPrefix(d, "+.")
	d = strings.TrimPrefix(d, ".")
	d = strings.Trim(d, `"'`)
	if d == "" || hasUnsafeLineChars(d) || strings.ContainsAny(d, " \t/\\,:;|&$`'\"") {
		return "", false
	}
	for _, r := range d {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_' {
			continue
		}
		return "", false
	}
	return d, true
}

// parsePayloadYAML preserves the on-disk distinction used by
// formatPayloadYAML: a plain entry is an exact match, while a +. entry is a
// suffix match. The returned list uses the same exact: / +. prefixes as the
// HTTP API so a load/save round-trip cannot widen an exact rule into a suffix.
func parsePayloadYAML(text string) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		s := strings.TrimSpace(line)
		if !strings.HasPrefix(s, "- ") {
			continue
		}
		item := strings.TrimSpace(strings.TrimPrefix(s, "- "))
		item = strings.Trim(item, `"'`)
		lower := strings.ToLower(item)
		switch {
		case strings.HasPrefix(lower, "exact:"):
			if d, ok := normalizeCustomDomainValue(item[len("exact:"):]); ok {
				out = append(out, "exact:"+d)
			}
		case strings.HasPrefix(item, "+.") || strings.HasPrefix(item, "."):
			if d, ok := normalizeCustomDomainValue(item); ok {
				out = append(out, "+."+d)
			}
		default:
			if d, ok := normalizeCustomDomainValue(item); ok {
				out = append(out, "exact:"+d)
			}
		}
	}
	return out
}

func formatPayloadYAML(domains []string) string {
	var b strings.Builder
	b.WriteString("payload:\n")
	seen := map[string]bool{}
	for _, raw := range domains {
		raw = strings.TrimSpace(raw)
		if raw == "" || strings.HasPrefix(raw, "#") || hasUnsafeLineChars(raw) || strings.ContainsAny(raw, "'\"\\ ") {
			continue
		}
		lower := strings.ToLower(raw)
		exact := false
		if strings.HasPrefix(lower, "exact:") {
			exact = true
			raw = strings.TrimSpace(raw[len("exact:"):])
		} else if strings.HasPrefix(lower, "full:") {
			exact = true
			raw = strings.TrimSpace(raw[len("full:"):])
		}
		d, ok := normalizeCustomDomainValue(raw)
		if !ok {
			continue
		}
		entry := "+." + d
		if exact {
			entry = d
		}
		if seen[entry] {
			continue
		}
		seen[entry] = true
		b.WriteString("  - '" + entry + "'\n")
	}
	if len(seen) == 0 {
		return "payload: []\n"
	}
	return b.String()
}

func customEntryMatches(host, entry string) bool {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	e := strings.ToLower(strings.TrimSpace(entry))
	if strings.HasPrefix(e, "exact:") {
		return host == strings.TrimPrefix(e, "exact:")
	}
	return domainMatchesSuffix(host, strings.TrimPrefix(e, "+."))
}

func splitCustomDomains(entries []string) (suffixes, exact []string) {
	for _, entry := range entries {
		e := strings.ToLower(strings.TrimSpace(entry))
		if strings.HasPrefix(e, "exact:") {
			if d, ok := normalizeCustomDomainValue(strings.TrimPrefix(e, "exact:")); ok {
				exact = append(exact, d)
			}
			continue
		}
		if d, ok := normalizeCustomDomainValue(e); ok {
			suffixes = append(suffixes, d)
		}
	}
	return suffixes, exact
}

func handleRules(w http.ResponseWriter, r *http.Request) {
	b, code, err := mihomoReq("GET", "/rules", nil)
	if err != nil {
		writeJSON(w, 502, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	var raw map[string]any
	_ = json.Unmarshal(b, &raw)
	dirB, _ := os.ReadFile(filepath.Join(*customDir, "custom-direct.yaml"))
	prxB, _ := os.ReadFile(filepath.Join(*customDir, "custom-proxy.yaml"))
	writeJSON(w, code, map[string]any{
		"ok":            code == 200,
		"rules":         raw["rules"],
		"custom_direct": parsePayloadYAML(string(dirB)),
		"custom_proxy":  parsePayloadYAML(string(prxB)),
	})
}

func handleCustomRulesSave(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "PUT only"})
		return
	}
	// Serialize custom-rule writes with read-modify-apply config transactions.
	mihomoTxnMu.Lock()
	defer mihomoTxnMu.Unlock()
	var body struct {
		CustomDirect []string `json:"custom_direct"`
		CustomProxy  []string `json:"custom_proxy"`
		Direct       []string `json:"direct"`
		Proxy        []string `json:"proxy"`
		SyncDNS      *bool    `json:"sync_dns"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "invalid json"})
		return
	}
	directList := body.CustomDirect
	if directList == nil {
		directList = body.Direct
	}
	proxyList := body.CustomProxy
	if proxyList == nil {
		proxyList = body.Proxy
	}
	_ = os.MkdirAll(*customDir, 0755)
	if err := atomicWriteFile(filepath.Join(*customDir, "custom-direct.yaml"), []byte(formatPayloadYAML(directList)), 0o600); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if err := atomicWriteFile(filepath.Join(*customDir, "custom-proxy.yaml"), []byte(formatPayloadYAML(proxyList)), 0o600); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	syncDNS := true
	if body.SyncDNS != nil {
		syncDNS = *body.SyncDNS
	}
	dnsSynced := false
	if syncDNS {
		var syncErr error
		dnsSynced, syncErr = syncProxyCustomDomainsToMosDNS(directList, proxyList)
		if syncErr != nil {
			writeJSON(w, 500, map[string]any{
				"ok":         false,
				"synced_dns": false,
				"error":      "自定义规则已写入，但同步 MosDNS 失败: " + syncErr.Error(),
			})
			return
		}
	}
	if getBackendInfo().Active == "sing-box" {
		cfgBytes, _, cerr := compileSingBoxConfig()
		if cerr != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": "sing-box 配置编译失败: " + cerr.Error()})
			return
		}
		if _, verr := validateSingBoxConfig(cfgBytes); verr != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": "sing-box 配置校验失败: " + verr.Error()})
			return
		}
		if werr := atomicWriteFile(singboxCfgPath, cfgBytes, 0o600); werr != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": "写入 sing-box 配置失败: " + werr.Error()})
			return
		}
		if out, rerr := exec.Command("systemctl", "restart", singboxSvcName).CombinedOutput(); rerr != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": fmt.Sprintf("重启 sing-box 失败: %v (%s)", rerr, strings.TrimSpace(string(out)))})
			return
		}
		flushMosDNSCache()
	} else {
		reloadPayload, _ := json.Marshal(map[string]string{"path": *mihomoCfgPath})
		rb, rcode, rerr := mihomoReq("PUT", "/configs?force=true", reloadPayload)
		if rerr != nil || rcode < 200 || rcode >= 300 {
			writeJSON(w, 500, map[string]any{
				"ok":    false,
				"error": fmt.Sprintf("Mihomo 重载配置失败 (HTTP %d): %v %s", rcode, rerr, strings.TrimSpace(string(rb))),
			})
			return
		}
		flushProxyConnectionsAsync()
	}
	writeJSON(w, 200, map[string]any{"ok": true, "conns_flushed": true, "synced_dns": dnsSynced})
}

func domainMatchesSuffix(host, suffix string) bool {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	suffix = strings.ToLower(strings.TrimPrefix(strings.TrimSuffix(strings.TrimSpace(suffix), "."), "+."))
	if host == "" || suffix == "" {
		return false
	}
	return host == suffix || strings.HasSuffix(host, "."+suffix)
}

func findLiveConnMatch(host string) (rule, rulePayload string, chains []string, ok bool) {
	b, code, err := mihomoReq("GET", "/connections", nil)
	if err != nil || code != 200 {
		return "", "", nil, false
	}
	var cResp struct {
		Connections []struct {
			Rule        string   `json:"rule"`
			RulePayload string   `json:"rulePayload"`
			Chains      []string `json:"chains"`
			Metadata    struct {
				Host string `json:"host"`
			} `json:"metadata"`
		} `json:"connections"`
	}
	if json.Unmarshal(b, &cResp) != nil {
		return "", "", nil, false
	}
	for i := len(cResp.Connections) - 1; i >= 0; i-- {
		c := cResp.Connections[i]
		if strings.EqualFold(strings.TrimSuffix(strings.TrimSpace(c.Metadata.Host), "."), host) {
			return c.Rule, c.RulePayload, c.Chains, true
		}
	}
	return "", "", nil, false
}

func probeLiveProxyRuleMatch(host string) (rule, rulePayload string, chains []string, ok bool) {
	if host == "" || hasUnsafeLineChars(host) || strings.ContainsAny(host, " \t/@?\\") {
		return "", "", nil, false
	}
	conn, err := net.DialTimeout("tcp", "127.0.0.1:7890", 2*time.Second)
	if err != nil {
		return "", "", nil, false
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(4 * time.Second))
	if _, err := fmt.Fprintf(conn, "CONNECT %s:443 HTTP/1.1\r\nHost: %s:443\r\n\r\n", host, host); err != nil {
		return "", "", nil, false
	}
	br := bufio.NewReader(conn)
	line, err := br.ReadString('\n')
	if err != nil {
		return "", "", nil, false
	}
	if !strings.Contains(line, "200") {
		// 仍尝试查一次连接表（例如命中 REJECT 时）
		if r, rp, ch, found := findLiveConnMatch(host); found {
			return r, rp, ch, true
		}
		return "", "", nil, false
	}
	// 读取完 CONNECT 响应头（直到空行）
	for {
		hl, err := br.ReadString('\n')
		if err != nil || hl == "\r\n" || hl == "\n" {
			break
		}
	}
	// 发起极轻量 TLS 握手，触发 Mihomo/sing-box 真正执行规则匹配与出站建连
	tconn := tls.Client(conn, &tls.Config{ServerName: host, InsecureSkipVerify: true})
	_ = tconn.SetDeadline(time.Now().Add(4 * time.Second))
	_ = tconn.Handshake()
	// 此时隧道保持开启且远端已建连，立刻读取 /connections 必中真实规则与节点链
	for attempt := 0; attempt < 3; attempt++ {
		if r, rp, ch, found := findLiveConnMatch(host); found {
			return r, rp, ch, true
		}
		time.Sleep(40 * time.Millisecond)
	}
	return "", "", nil, false
}

func handleRulesDryRun(w http.ResponseWriter, r *http.Request) {
	rawHost := strings.TrimSpace(r.URL.Query().Get("host"))
	rawHost = strings.TrimPrefix(rawHost, "http://")
	rawHost = strings.TrimPrefix(rawHost, "https://")
	if idx := strings.IndexAny(rawHost, "/?#"); idx >= 0 {
		rawHost = rawHost[:idx]
	}
	if idx := strings.LastIndex(rawHost, ":"); idx > 0 && !strings.Contains(rawHost, "]") {
		rawHost = rawHost[:idx]
	}
	host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(rawHost), "."))
	if host == "" || len(host) > 253 || hasUnsafeLineChars(host) || strings.ContainsAny(host, " \t@\\") {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "请输入合法的域名或公网 IP"})
		return
	}
	if ip := net.ParseIP(host); ip != nil {
		if !isAllowedHostsProbeIP(ip) {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "禁止探测回环或内网私网地址"})
			return
		}
	} else if !isSafeHostsDomain(host) {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "域名格式不合法"})
		return
	}

	result := map[string]any{
		"ok":       true,
		"host":     host,
		"matched":  false,
		"rule":     "",
		"ruleType": "",
		"proxy":    "",
		"source":   "mihomo",
		"note":     "",
	}

	// 1. Check highest-priority custom-direct / custom-proxy lists
	dirB, _ := os.ReadFile(filepath.Join(*customDir, "custom-direct.yaml"))
	for _, d := range parsePayloadYAML(string(dirB)) {
		if customEntryMatches(host, d) {
			result["matched"] = true
			result["ruleType"] = "CUSTOM-DIRECT"
			result["rule"] = d
			result["proxy"] = "DIRECT"
			result["note"] = "命中最高优先级自定义直连域名"
			break
		}
	}
	if !result["matched"].(bool) {
		prxB, _ := os.ReadFile(filepath.Join(*customDir, "custom-proxy.yaml"))
		for _, d := range parsePayloadYAML(string(prxB)) {
			if customEntryMatches(host, d) {
				result["matched"] = true
				result["ruleType"] = "CUSTOM-PROXY"
				result["rule"] = d
				result["proxy"] = "🚀 默认代理"
				result["note"] = "命中最高优先级自定义代理域名"
				break
			}
		}
	}
	cfAutoMatchedRule := ""
	if cfB, err := os.ReadFile(filepath.Join(*customDir, "cf-auto-direct.yaml")); err == nil {
		for _, d := range parsePayloadYAML(string(cfB)) {
			if customEntryMatches(host, d) {
				cfAutoMatchedRule = d
				break
			}
		}
	}

	// 2. Scan live Mihomo rules for explicit domain rules or fallback MATCH
	var fallbackProxy string
	var rulesetHints []string
	if b, code, err := mihomoReq("GET", "/rules", nil); err == nil && code == 200 {
		var rResp struct {
			Rules []struct {
				Type    string `json:"type"`
				Payload string `json:"payload"`
				Proxy   string `json:"proxy"`
			} `json:"rules"`
		}
		if json.Unmarshal(b, &rResp) == nil {
			for _, item := range rResp.Rules {
				rt := strings.ToUpper(item.Type)
				pl := strings.TrimSpace(item.Payload)
				if !result["matched"].(bool) {
					switch rt {
					case "DOMAIN":
						if strings.EqualFold(host, pl) {
							result["matched"] = true
							result["ruleType"] = rt
							result["rule"] = pl
							result["proxy"] = item.Proxy
						}
					case "DOMAIN-SUFFIX":
						if domainMatchesSuffix(host, pl) {
							result["matched"] = true
							result["ruleType"] = rt
							result["rule"] = pl
							result["proxy"] = item.Proxy
						}
					case "DOMAIN-KEYWORD":
						if pl != "" && strings.Contains(host, strings.ToLower(pl)) {
							result["matched"] = true
							result["ruleType"] = rt
							result["rule"] = pl
							result["proxy"] = item.Proxy
						}
					case "DOMAIN-REGEX":
						if re, err := regexp.Compile(pl); err == nil && re.MatchString(host) {
							result["matched"] = true
							result["ruleType"] = rt
							result["rule"] = pl
							result["proxy"] = item.Proxy
						}
					case "RULESET", "RULE-SET":
						if len(rulesetHints) < 6 {
							rulesetHints = append(rulesetHints, pl+" → "+item.Proxy)
						}
					case "MATCH":
						fallbackProxy = item.Proxy
					}
				} else if rt == "MATCH" && fallbackProxy == "" {
					fallbackProxy = item.Proxy
				}
			}
		}
	}

	// 3. Probe live MosDNS layer first so domestic direct domains don't get falsely attributed to MATCH
	dnsLayer := probeMosDNSLayer(host)
	result["dns_layer"] = dnsLayer

	mosMode := loadMosDNSConfig().Mode
	if !result["matched"].(bool) && (mosMode == "" || mosMode == "fakeip") && !dnsLayer.IsFakeIP && len(dnsLayer.IPs) > 0 {
		result["matched"] = true
		result["ruleType"] = "MOSDNS-DIRECT"
		result["rule"] = "MosDNS 返回国内真实 IP (" + strings.Join(dnsLayer.IPs, ", ") + ")"
		result["proxy"] = "DIRECT"
		result["source"] = "mosdns"
		result["note"] = "域名已在 MosDNS 层判定为国内直连，流量直接走宽带本地路由，不经过代理内核"
	}

	// 4. If still unmatched (binary .mrs ruleset), check live Mihomo connections first;
	// if absent, open a lightweight CONNECT tunnel via local mixed port (127.0.0.1:7890)
	// so the proxy kernel evaluates all binary .mrs rulesets in real time.
	if !result["matched"].(bool) {
		rName, rPayload, chains, found := findLiveConnMatch(host)
		srcTag := "mihomo-live-conn"
		srcNote := "来自代理内核实时活跃连接的真实规则命中结果"
		if !found {
			if pr, pp, pch, ok := probeLiveProxyRuleMatch(host); ok {
				rName, rPayload, chains, found = pr, pp, pch, true
				srcTag = "mihomo-live-probe"
				srcNote = "经本机代理内核实时评估全部 .mrs 规则集后的实锤命中结果"
			}
		}
		if found {
			result["matched"] = true
			result["ruleType"] = rName
			if rPayload != "" {
				result["rule"] = rPayload
			} else {
				result["rule"] = rName
			}
			if len(chains) > 0 {
				// Mihomo/sing-box chains are ordered leaf -> top group; reverse for display
				rev := make([]string, len(chains))
				for i := range chains {
					rev[i] = chains[len(chains)-1-i]
				}
				result["proxy"] = rev[0]
				result["chain"] = rev
				result["selected_node"] = chains[0]
			}
			result["source"] = srcTag
			result["note"] = srcNote
		}
	}

	if !result["matched"].(bool) && cfAutoMatchedRule != "" {
		result["matched"] = true
		result["ruleType"] = "CF-AUTO-DIRECT"
		result["rule"] = cfAutoMatchedRule
		result["proxy"] = "DIRECT"
		result["source"] = "cf-auto-direct"
		result["note"] = "命中 CF 自动优选分层直连规则（位于 AI / Telegram / GFW 代理规则之后）"
	}

	if !result["matched"].(bool) {
		result["ruleType"] = "UNVERIFIED (MRS)"
		result["rule"] = "未命中明文自定义规则，需由内核评估二进制 .mrs 规则集"
		result["proxy"] = ""
		result["unverified"] = true
		result["note"] = "已走 Fake-IP 进入代理内核，但静态测试无法展开二进制 .mrs 规则集；请访问一次该域名后重测以读取实时连接命中，切勿误判为落入漏网之鱼"
		result["ruleset_hints"] = rulesetHints
	}

	// 5. Attach latest MosDNS querylog entry for this host if available
	if resp, err := httpClient.Get(strings.TrimRight(*mosdnsAPI, "/") + "/api/v1/querylog/entries?limit=150"); err == nil {
		defer resp.Body.Close()
		if resp.StatusCode == 200 {
			var qResp struct {
				Logs []map[string]any `json:"logs"`
			}
			if json.NewDecoder(resp.Body).Decode(&qResp) == nil {
				for _, entry := range qResp.Logs {
					qn, _ := entry["query_name"].(string)
					if strings.EqualFold(strings.TrimSuffix(qn, "."), host) {
						result["dns_log"] = entry
						break
					}
				}
			}
		}
	}

	// 6. Resolve Mihomo outbound node chain & delay when proxy target is verified
	if proxyTarget, _ := result["proxy"].(string); proxyTarget != "" && result["chain"] == nil {
		chain, leaf, delay := resolveMihomoOutboundChain(proxyTarget)
		result["chain"] = chain
		result["selected_node"] = leaf
		result["node_delay_ms"] = delay
	}

	writeJSON(w, 200, result)
}

func handleConnections(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		b, code, err := mihomoReq("GET", "/connections", nil)
		if err != nil {
			writeJSON(w, 502, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(code)
		_, _ = w.Write(b)
		return
	}
	if r.Method == http.MethodDelete {
		id := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/api/mam/connections"), "/")
		ep := "/connections"
		if id != "" {
			ep += "/" + url.PathEscape(id)
		}
		_, code, err := mihomoReq("DELETE", ep, nil)
		if err != nil {
			writeJSON(w, 502, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": code < 400})
		return
	}
	writeJSON(w, 405, map[string]any{"ok": false, "error": "method not allowed"})
}

func handleServiceAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	action := strings.TrimPrefix(r.URL.Path, "/api/mam/service/")
	switch action {
	case "reload":
		if getBackendInfo().Active == "sing-box" {
			cfgBytes, _, err := compileSingBoxConfig()
			if err != nil {
				writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			if _, err := validateSingBoxConfig(cfgBytes); err != nil {
				writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			_ = os.WriteFile(singboxCfgPath, cfgBytes, 0o600)
			out := runCmd("systemctl", "restart", singboxSvcName)
			writeJSON(w, 200, map[string]any{"ok": true, "msg": "sing-box 配置已重新编译并重载", "out": out})
			return
		}
		payload, _ := json.Marshal(map[string]string{"path": *mihomoCfgPath})
		b, code, err := mihomoReq("PUT", "/configs?force=true", payload)
		if err != nil || code >= 400 {
			writeJSON(w, 500, map[string]any{"ok": false, "error": fmt.Sprintf("%v %s", err, string(b))})
			return
		}
		flushProxyConnectionsAsync()
		writeJSON(w, 200, map[string]any{"ok": true, "msg": "mihomo 配置已热重载并无感切至新连接"})
	case "restart-mihomo":
		if getBackendInfo().Active == "sing-box" {
			out := runCmd("systemctl", "restart", singboxSvcName)
			writeJSON(w, 200, map[string]any{"ok": true, "msg": "sing-box 已重启", "out": out})
			return
		}
		out := runCmd("systemctl", "restart", "mihomo.service")
		writeJSON(w, 200, map[string]any{"ok": true, "msg": "mihomo 已重启", "out": out})
	case "restart-singbox":
		out := runCmd("systemctl", "restart", singboxSvcName)
		writeJSON(w, 200, map[string]any{"ok": true, "msg": "sing-box 已重启", "out": out})
	case "restart-mosdns":
		out := runCmd("systemctl", "restart", "mosdns.service")
		writeJSON(w, 200, map[string]any{"ok": true, "msg": "MosDNS 已重启", "out": out})
	default:
		writeJSON(w, 400, map[string]any{"ok": false, "error": "unknown action"})
	}
}

func handleLogs(w http.ResponseWriter, r *http.Request) {
	unitMap := map[string]string{
		"mihomo":    "mihomo.service",
		"sing-box":  "sing-box.service",
		"singbox":   "sing-box.service",
		"mam-panel": "mam-panel.service",
		"mosdns":    "mosdns.service",
	}
	unit := unitMap[r.URL.Query().Get("unit")]
	if unit == "" {
		unit = "mihomo.service"
	}
	lines, _ := strconv.Atoi(r.URL.Query().Get("lines"))
	if lines < 10 || lines > 500 {
		lines = 120
	}
	out := runCmd("journalctl", "-u", unit, "-n", strconv.Itoa(lines), "--no-pager", "-o", "short-iso")
	writeJSON(w, 200, map[string]any{"ok": true, "unit": unit, "logs": out})
}

func main() {
	showVer := flag.Bool("version", false, "print panel version and exit")
	ecmpDaemon := flag.Bool("ecmp-daemon", false, "run standalone ECMP relay daemon")
	hardenForward := flag.Bool("harden-forward", false, "apply FORWARD allow-list rules and set default policy DROP, then exit")
	flag.Parse()
	if *showVer {
		fmt.Printf("m@m panel %s\n", panelVersion)
		return
	}
	if *ecmpDaemon {
		runECMPDaemonMode()
		return
	}
	if *hardenForward {
		iface := detectPrimaryIface()
		applied, err := applyForwardPolicy(iface)
		for _, line := range applied {
			fmt.Println(line)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "FORWARD 加固失败: "+err.Error())
			os.Exit(1)
		}
		if err := saveForwardPolicyState(iface, len(forwardAllowRules(iface))); err != nil {
			fmt.Fprintln(os.Stderr, "FORWARD 策略已生效，但保存启用状态失败: "+err.Error())
			os.Exit(1)
		}
		exe, err := os.Executable()
		if err != nil {
			fmt.Fprintln(os.Stderr, "FORWARD 策略已生效，但无法确定当前可执行文件: "+err.Error())
			os.Exit(1)
		}
		if err := ensureForwardPolicyUnit(exe); err != nil {
			fmt.Fprintln(os.Stderr, "FORWARD 策略已生效，但持久化服务配置失败: "+err.Error())
			os.Exit(1)
		}
		fmt.Printf("FORWARD 默认策略已设为 DROP（主网卡 %s，%d 条定向放行规则）\n", iface, len(forwardAllowRules(iface)))
		return
	}
	_ = ensureMihomoGeoData(*mihomoCfgPath)
	if err := syncCNDomainRuleToConfig(*mihomoCfgPath); err != nil {
		log.Printf("[rules] 同步国内直连规则失败: %v", err)
	}
	if secret, changed, err := ensureMihomoControllerSecret(*mihomoCfgPath); err != nil {
		log.Printf("[security] 读取/生成 Mihomo 控制 API secret 失败: %v", err)
	} else if secret != "" {
		*mihomoSecret = secret
		if changed {
			// 首启随机化/占位轮换后必须让正在跑的 Mihomo 真正用上新 secret，
			// 否则旧占位 secret 继续生效。重启失败只记日志（API 仅绑环回）。
			log.Printf("[security] Mihomo 控制 API secret 已随机化/同步，重启 Mihomo 使其生效")
			if out, rerr := exec.Command("systemctl", "restart", "mihomo.service").CombinedOutput(); rerr != nil {
				log.Printf("[security] 重启 Mihomo 使新 secret 生效失败: %v (%s)", rerr, strings.TrimSpace(string(out)))
			}
		}
	}
	if err := hardenProviderCachePermissions(filepath.Join(filepath.Dir(*mihomoCfgPath), "providers")); err != nil {
		log.Printf("[security] 收紧 provider 缓存权限失败: %v", err)
	}
	ensureMosDNSRuleFiles()
	policyMgr = newPolicyManager(*policyFilePath)
	policyMgr.startAutoLoop()
	nodeGuardMgr = newNodeGuardManager(nodeUnlockCachePath)
	nodeGuardMgr.startGuardLoops()

	mux := http.NewServeMux()
	mux.HandleFunc("/api/mam/auth/status", handleAuthStatus)
	mux.HandleFunc("/api/mam/auth/login", handleAuthLogin)
	mux.HandleFunc("/api/mam/auth/logout", handleAuthLogout)
	mux.HandleFunc("/api/mam/auth/setup", handleAuthSetup)
	mux.HandleFunc("/api/mam/auth/disable", handleAuthDisable)
	mux.HandleFunc("/api/mam/audit-logs", handleAuditLogs)
	mux.HandleFunc("/api/mam/overview", handleOverview)

	// MosDNS 专属控制面 API
	mux.HandleFunc("/api/mam/dns/status", handleMosDNSStatus)
	mux.HandleFunc("/api/mam/dns/config", handleMosDNSConfig)
	mux.HandleFunc("/api/mam/dns/rules", handleMosDNSRules)
	mux.HandleFunc("/api/mam/dns/rules/update-geo", handleMosDNSUpdateGeo)
	mux.HandleFunc("/api/mam/dns/cache/flush", handleMosDNSCacheFlush)
	mux.HandleFunc("/api/mam/dns/yaml", handleMosDNSYAML)
	mux.HandleFunc("/api/mam/dns/test", handleMosDNSTest)
	mux.HandleFunc("/api/mam/dns/leak-test", handleDNSLeakTest)
	mux.HandleFunc("/api/mam/dns/upstreams-health", handleDNSUpstreamsHealth)
	mux.HandleFunc("/api/mam/dns/debug-capture", handleMosDNSDebugCapture)
	mux.HandleFunc("/api/mam/dns/learn/sync", handleMosDNSLearnSync)
	mux.HandleFunc("/api/mam/dns/querylog", handleDNSQueryLogAPI)
	mux.HandleFunc("/api/mam/proxy/quic-block", handleProxyQUICBlock)
	mux.HandleFunc("/api/mam/mosdns/status", handleMosDNSKernelStatus)
	mux.HandleFunc("/api/mam/mosdns/upgrade", handleMosDNSKernelUpgrade)
	mux.HandleFunc("/api/mam/mosdns/upload", handleMosDNSKernelUpload)
	mux.HandleFunc("/api/mam/mosdns/rollback", handleMosDNSKernelRollback)
	// MosDNS 兼容 LDM 概览指标的 /api/v1/* 只读接口
	mux.HandleFunc("/api/v1/status", handleMosDNSCompatV1Status)
	mux.HandleFunc("/api/v1/querylog/stats", handleMosDNSCompatV1QueryStats)
	mux.HandleFunc("/api/v1/querylog/entries", handleMosDNSCompatV1EmptyLogs)
	mux.HandleFunc("/api/v1/querylog/rank/", handleMosDNSCompatV1EmptyLogs)
	// 通用开源版 ROS 桩路由（返回 available: false，避免前端 404）
	mux.HandleFunc("/api/mam/ros/devices", handleROSDevices)
	mux.HandleFunc("/api/mam/ros/wans", handleROSWans)
	mux.HandleFunc("/api/mam/ros/health", handleROSHealth)
	mux.HandleFunc("/api/mam/ros/nat/sync", handleROSNATSync)
	mux.HandleFunc("/api/mam/ros/client-block", handleROSClientBlock)

	// 代理核心（Mihomo / sing-box 双核）与网络增强 API
	mux.HandleFunc("/api/mam/proxies", handleProxies)
	mux.HandleFunc("/api/mam/proxies/select", handleProxySelect)
	mux.HandleFunc("/api/mam/proxies/delay", handleProxyDelay)
	mux.HandleFunc("/api/mam/groups/add", handleGroupAdd)
	mux.HandleFunc("/api/mam/groups/auto-regions", handleGroupsAutoRegions)
	mux.HandleFunc("/api/mam/groups/", handleGroupDelete)
	mux.HandleFunc("/api/mam/policy", handlePolicyGet)
	mux.HandleFunc("/api/mam/policy/group", handlePolicyGroup)
	mux.HandleFunc("/api/mam/policy/node", handlePolicyNode)
	mux.HandleFunc("/api/mam/policy/eval", handlePolicyEval)
	mux.HandleFunc("/api/mam/policy/order", handlePolicyOrder)
	mux.HandleFunc("/api/mam/nodes/unlock", handleNodesUnlockGet)
	mux.HandleFunc("/api/mam/nodes/unlock/scan", handleNodesUnlockScan)
	mux.HandleFunc("/api/mam/nodes/breaker/reset", handleNodesBreakerReset)
	mux.HandleFunc("/api/mam/providers", handleProviders)
	mux.HandleFunc("/api/mam/providers/refresh", handleProviderRefresh)
	mux.HandleFunc("/api/mam/providers/url", handleProviderURL)
	mux.HandleFunc("/api/mam/providers/add", handleProviderAdd)
	mux.HandleFunc("/api/mam/providers/mount", handleProviderMountToggle)
	mux.HandleFunc("/api/mam/providers/", handleProviderDelete)
	mux.HandleFunc("/api/mam/nodes/manual", handleManualNodesAPI)
	mux.HandleFunc("/api/mam/nodes/manual/", handleManualNodesAPI)
	mux.HandleFunc("/api/mam/rules", handleRules)
	mux.HandleFunc("/api/mam/rules/dryrun", handleRulesDryRun)
	mux.HandleFunc("/api/mam/rules/custom", handleCustomRulesSave)
	mux.HandleFunc("/api/mam/rules/catalog", handleMRSCatalog)
	mux.HandleFunc("/api/mam/rules/repo", handleCustomRepoScan)
	mux.HandleFunc("/api/mam/rules/managed", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			handleManagedRulesGet(w, r)
		} else {
			handleManagedRulesSave(w, r)
		}
	})
	mux.HandleFunc("/api/mam/rules/audit", handleRulesAudit)
	mux.HandleFunc("/api/mam/connections", handleConnections)
	mux.HandleFunc("/api/mam/connections/", handleConnections)
	mux.HandleFunc("/api/mam/service/", handleServiceAction)
	mux.HandleFunc("/api/mam/kernel/status", handleKernelStatus)
	mux.HandleFunc("/api/mam/kernel/upgrade", handleKernelUpgrade)
	mux.HandleFunc("/api/mam/kernel/upload", handleKernelUpload)
	mux.HandleFunc("/api/mam/kernel/rollback", handleKernelRollback)
	mux.HandleFunc("/api/mam/singbox/status", handleSingBoxKernelStatus)
	mux.HandleFunc("/api/mam/singbox/upgrade", handleSingBoxKernelUpgrade)
	mux.HandleFunc("/api/mam/singbox/upload", handleSingBoxKernelUpload)
	mux.HandleFunc("/api/mam/singbox/rollback", handleSingBoxKernelRollback)
	mux.HandleFunc("/api/mam/backend/check", handleBackendCheck)
	mux.HandleFunc("/api/mam/backend/switch", handleBackendSwitch)
	mux.HandleFunc("/api/mam/dataplane", handleDataPlaneAPI)
	mux.HandleFunc("/api/mam/netopt/status", handleNetOptStatus)
	mux.HandleFunc("/api/mam/netopt/apply", handleNetOptApply)
	mux.HandleFunc("/api/mam/netopt/auto-heal", handleNetOptAutoHeal)
	mux.HandleFunc("/api/mam/inbounds", handleInbounds)
	mux.HandleFunc("/api/mam/inbounds/", handleInbounds)
	mux.HandleFunc("/api/mam/wg", handleWireGuard)
	mux.HandleFunc("/api/mam/wg/", handleWireGuard)
	mux.HandleFunc("/api/mam/panel/status", handlePanelStatus)
	mux.HandleFunc("/api/mam/panel/upgrade", handlePanelUpgrade)
	mux.HandleFunc("/api/mam/panel/rollback", handlePanelRollback)
	mux.HandleFunc("/api/mam/logs", handleLogs)
	mux.HandleFunc("/api/mam/traffic-bar", handleTrafficBar)
	mux.HandleFunc("/api/mam/clients", handleClientsList)
	mux.HandleFunc("/api/mam/clients/alias", handleClientAliasSave)
	mux.HandleFunc("/api/mam/clients/policy", handleClientPolicySave)
	mux.HandleFunc("/api/mam/clients/reset-stats", handleClientsResetStats)
	mux.HandleFunc("/api/mam/updates/check", handleCoreUpdatesCheck)
	mux.HandleFunc("/api/mam/traffic-trend", handleTrafficTrend)
	mux.HandleFunc("/api/mam/mcp/config", handleMCPConfigAPI)
	mux.HandleFunc("/mcp", handleMCPEndpoint)
	mux.HandleFunc("/api/mam/diag/egress", handleDiagEgress)
	mux.HandleFunc("/api/mam/diag/egress-lens", handleDiagEgressLens)
	mux.HandleFunc("/api/mam/diag/ip-quality", handleDiagIPQuality)
	mux.HandleFunc("/api/mam/diag/node-probe", handleDiagNodeProbe)
	mux.HandleFunc("/api/mam/diag/unlock", handleDiagUnlock)
	mux.HandleFunc("/api/mam/diag/inspect", handleDiagInspect)
	mux.HandleFunc("/api/mam/doctor/run", handleNetworkDoctorRun)
	mux.HandleFunc("/api/mam/doctor/fix", handleNetworkDoctorFix)
	mux.HandleFunc("/api/mam/doctor/trace", handleNetworkDoctorTrace)
	mux.HandleFunc("/api/mam/snapshots", handleSnapshots)
	mux.HandleFunc("/api/mam/snapshots/", handleSnapshots)
	mux.HandleFunc("/api/mam/healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"ok": true, "version": panelVersion})
	})
	mux.HandleFunc("/api/mam/ecmp", handleECMP)
	mux.HandleFunc("/api/mam/ecmp/", handleECMP)
	mux.HandleFunc("/api/mam/system/timezone", handleSystemTimezone)

	// 5 大进化模块：多主路由自动对接器 · 设备分组与定时管控 · Hosts/CF 优选 · 外网入口四合一 · 90天长期趋势
	mux.HandleFunc("/api/mam/router-adapter/", handleRouterAdapterAPI)
	mux.HandleFunc("/api/mam/device-groups", handleDeviceGroupsAPI)
	mux.HandleFunc("/api/mam/device-groups/", handleDeviceGroupsAPI)
	mux.HandleFunc("/api/mam/dns/hosts-opt", handleDNSHostsOptAPI)
	mux.HandleFunc("/api/mam/dns/hosts-opt/probe", handleDNSHostsOptAPI)
	mux.HandleFunc("/api/mam/dns/cfopt/run", handleDNSHostsOptAPI)
	mux.HandleFunc("/api/mam/dns/cfopt/scan", handleDNSHostsOptAPI)
	mux.HandleFunc("/api/mam/dns/cfopt/recheck", handleDNSHostsOptAPI)
	mux.HandleFunc("/api/mam/dns/learner", handleDNSLearnerAPI)
	mux.HandleFunc("/api/mam/dns/learner/", handleDNSLearnerAPI)
	mux.HandleFunc("/api/mam/external/", handleExternalAccessAPI)
	mux.HandleFunc("/api/mam/analytics/", handleAnalyticsAPI)
	mux.HandleFunc("/api/mam/onboarding/status", handleOnboardingStatus)
	mux.HandleFunc("/api/mam/onboarding/complete", handleOnboardingComplete)

	startTrafficBarSampler()
	startClientDNSSniffer()
	startCoreUpdateChecker()

	htmlAsset := makePrecompressedAsset("static/index.html", "text/html; charset=utf-8")
	cssAsset := makePrecompressedAsset("static/mam.css", "text/css; charset=utf-8")
	jsAsset := makePrecompressedAsset("static/mam.js", "application/javascript; charset=utf-8")
	mux.HandleFunc("/mam.css", servePrecompressedAsset(cssAsset))
	mux.HandleFunc("/mam.js", servePrecompressedAsset(jsAsset))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" && r.URL.Path != "/index.html" {
			http.NotFound(w, r)
			return
		}
		servePrecompressedAsset(htmlAsset)(w, r)
	})

	reconcileDataPlaneOnStartup()
	startInboundActivitySampler()
	initECMPManager()
	startNetOptAutoHealLoop()
	startMosDNSAutoLearnLoop()
	startMosDNSGeoAutoUpdateLoop()
	startDeviceGroupWatcherLoop()
	startDNSHostsOptScheduler()
	startExternalAccessManager()
	startSnapshotAutoScheduler()
	log.Printf("m@m Panel listening on %s (MosDNS=%s, ProxyAPI=%s)", *listenAddr, *mosdnsAPI, *mihomoAPI)
	panelListenAddr = *listenAddr
	srv := &http.Server{
		Addr:              *listenAddr,
		Handler:           withPanelTimeouts(authMiddleware(mux)),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    64 << 10,
	}
	if err := srv.ListenAndServe(); err != nil {
		log.Fatal(err)
	}
}
