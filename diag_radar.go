package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

type egressProbeResult struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Mode      string `json:"mode"` // "direct" | "proxy"
	OK        bool   `json:"ok"`
	IP        string `json:"ip"`
	Loc       string `json:"loc"`
	Colo      string `json:"colo"`
	ISP       string `json:"isp,omitempty"`
	LatencyMs int64  `json:"latency_ms"`
	Error     string `json:"error,omitempty"`
}

type unlockProbeResult struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Category   string `json:"category"` // "ai" | "video" | "local"
	Status     string `json:"status"`   // "unlocked" | "originals_only" | "blocked" | "error"
	Region     string `json:"region"`
	Colo       string `json:"colo"`
	LatencyMs  int64  `json:"latency_ms"`
	Detail     string `json:"detail"`
	LeafNode   string `json:"leaf_node,omitempty"`
	RuleID     string `json:"rule_id,omitempty"`
	RuleKey    string `json:"rule_key,omitempty"`
	RuleTarget string `json:"rule_target,omitempty"`
	Domain     string `json:"domain,omitempty"`
}

func newRadarHTTPClient(useProxy bool, timeout time.Duration) *http.Client {
	tr := &http.Transport{
		DisableKeepAlives:     true,
		TLSHandshakeTimeout:   6 * time.Second,
		ResponseHeaderTimeout: timeout,
	}
	if useProxy {
		pURL, _ := url.Parse("http://127.0.0.1:7890")
		tr.Proxy = http.ProxyURL(pURL)
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
}

func fetchWithUA(cli *http.Client, targetURL string) (int, http.Header, string, int64, error) {
	ctx, cancel := context.WithTimeout(context.Background(), cli.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return 0, nil, "", 0, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	start := time.Now()
	resp, err := cli.Do(req)
	ms := time.Since(start).Milliseconds()
	if err != nil {
		return 0, nil, "", ms, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 32*1024))
	return resp.StatusCode, resp.Header, string(b), ms, nil
}

func parseCFTrace(body string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(body, "\n") {
		if idx := strings.IndexByte(line, '='); idx > 0 {
			out[strings.TrimSpace(line[:idx])] = strings.TrimSpace(line[idx+1:])
		}
	}
	return out
}

func loadROSWANIPMap(cfg rosTelemetryConfig) map[string]string {
	out := map[string]string{}
	raw, err := rosRESTReq(cfg, "GET", "/rest/ip/address?.proplist=address,interface,disabled", nil)
	if err != nil {
		return out
	}
	var rows []struct {
		Address   string `json:"address"`
		Interface string `json:"interface"`
		Disabled  string `json:"disabled"`
	}
	if json.Unmarshal(raw, &rows) != nil {
		return out
	}
	for _, r := range rows {
		if strings.EqualFold(r.Disabled, "true") {
			continue
		}
		ip := strings.Split(strings.TrimSpace(r.Address), "/")[0]
		iface := strings.TrimSpace(r.Interface)
		if ip == "" || iface == "" || iface == cfg.LANIface {
			continue
		}
		out[ip] = friendlyWANLabel(iface) + " (" + iface + ")"
	}
	return out
}

func handleDiagEgress(w http.ResponseWriter, r *http.Request) {
	directCli := newRadarHTTPClient(false, 5*time.Second)
	proxyCli := newRadarHTTPClient(true, 7*time.Second)

	rosCfg, rosOK := loadROSTelemetryConfig()
	var results []egressProbeResult
	var wg sync.WaitGroup

	if rosOK {
		wanMap := loadROSWANIPMap(rosCfg)
		// 4 domestic ISP targets + 3 overseas proxy targets = 7 cards
		results = make([]egressProbeResult, 7)
		domSpecs := []struct {
			idx   int
			id    string
			label string
			host  string
			port  string
		}{
			{0, "cn_cmcc", "国内直连 · 移动目标", "36.160.2.81", "80"},
			{1, "cn_cu", "国内直连 · 联通目标", "112.83.140.14", "80"},
			{2, "cn_ct", "国内直连 · 电信目标", "101.227.131.220", "80"},
			{3, "cn_other", "国内直连 · 其他(教育网)", "202.38.64.43", "80"},
		}
		// Keep all 4 domestic probes open simultaneously so a single ROS conntrack query catches all of them
		conns := make([]net.Conn, len(domSpecs))
		var domWG sync.WaitGroup
		for i, sp := range domSpecs {
			i, sp := i, sp
			domWG.Add(1)
			go func() {
				defer domWG.Done()
				res := egressProbeResult{ID: sp.id, Label: sp.label, Mode: "direct"}
				target := net.JoinHostPort(sp.host, sp.port)
				start := time.Now()
				c, err := net.DialTimeout("tcp4", target, 3*time.Second)
				if err != nil {
					res.LatencyMs = time.Since(start).Milliseconds()
					res.Error = err.Error()
					results[sp.idx] = res
					return
				}
				conns[i] = c
				_ = c.SetDeadline(time.Now().Add(450 * time.Millisecond))
				if sp.port == "80" {
					_, _ = c.Write([]byte("HEAD / HTTP/1.1\r\nHost: " + sp.host + "\r\nConnection: keep-alive\r\n\r\n"))
				} else {
					// Minimal 2-byte TCP DNS length prefix + query header for 114.114.114.114:53
					_, _ = c.Write([]byte{0x00, 0x11, 0x12, 0x34, 0x01, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x01, 'a', 0x00, 0x00, 0x01, 0x00, 0x01})
				}
				buf := make([]byte, 32)
				_, _ = c.Read(buf)
				res.LatencyMs = time.Since(start).Milliseconds()
				res.OK = true
				res.Loc = "CN"
				res.IP = sp.host
				res.ISP = "直连可达 → " + sp.host
				results[sp.idx] = res
			}()
		}
		// Run proxy CF probes in parallel
		cfTargets := []struct {
			idx   int
			id    string
			label string
			url   string
		}{
			{4, "proxy_default", "默认代理出口 (CF)", "https://www.cloudflare.com/cdn-cgi/trace"},
			{5, "ai_chatgpt", "ChatGPT 出口 (CF)", "https://chatgpt.com/cdn-cgi/trace"},
			{6, "ai_claude", "Claude 出口 (CF)", "https://claude.ai/cdn-cgi/trace"},
		}
		for _, t := range cfTargets {
			t := t
			wg.Add(1)
			go func() {
				defer wg.Done()
				res := egressProbeResult{ID: t.id, Label: t.label, Mode: "proxy"}
				code, _, body, ms, err := fetchWithUA(proxyCli, t.url)
				res.LatencyMs = ms
				if err != nil {
					res.Error = err.Error()
				} else if code == 200 {
					kv := parseCFTrace(body)
					res.IP = kv["ip"]
					res.Loc = kv["loc"]
					res.Colo = kv["colo"]
					res.OK = res.IP != "" || res.Loc != ""
				} else {
					res.Error = fmt.Sprintf("HTTP %d", code)
				}
				results[t.idx] = res
			}()
		}

		domWG.Wait()
		// Single ROS conntrack snapshot while sockets are active
		raw, rerr := rosRESTReq(rosCfg, "GET", "/rest/ip/firewall/connection?.proplist=src-address,dst-address,reply-dst-address,connection-mark", nil)
		if rerr != nil {
			for _, sp := range domSpecs {
				if results[sp.idx].OK {
					results[sp.idx].ISP = "ROS查询异常: " + rerr.Error()
				}
			}
		} else {
			var rows []struct {
				Src      string `json:"src-address"`
				Dst      string `json:"dst-address"`
				ReplyDst string `json:"reply-dst-address"`
				Mark     string `json:"connection-mark"`
			}
			if json.Unmarshal(raw, &rows) == nil {
				for _, sp := range domSpecs {
					if !results[sp.idx].OK {
						continue
					}
					matched := false
					for _, row := range rows {
						if !strings.Contains(row.Dst, sp.host) {
							continue
						}
						wanIP := strings.Split(strings.TrimSpace(row.ReplyDst), ":")[0]
						if wanIP == "" {
							continue
						}
						matched = true
						results[sp.idx].IP = wanIP
						if wLabel, ok := wanMap[wanIP]; ok {
							results[sp.idx].Colo = strings.Split(wLabel, " ")[0]
							results[sp.idx].ISP = wLabel + " → " + sp.host
						} else if row.Mark != "" {
							results[sp.idx].Colo = row.Mark
							results[sp.idx].ISP = "标记 " + row.Mark + " → " + sp.host
						} else {
							results[sp.idx].ISP = "ROS 出口 → " + sp.host
						}
						break
					}
					if !matched {
						sample := ""
						if len(rows) > 0 {
							sample = rows[0].Src + "->" + rows[0].Dst + "/" + rows[0].ReplyDst
						}
						results[sp.idx].ISP = fmt.Sprintf("直连可达(表%d条未命中 %s, 样例:%s)", len(rows), sp.host, sample)
					}
				}
			}
		}
		for _, c := range conns {
			if c != nil {
				_ = c.Close()
			}
		}
		wg.Wait()
		writeJSON(w, 200, map[string]any{"ok": true, "egress": results})
		return
	}

	// Fallback when ROS is not configured (public edition)
	results = make([]egressProbeResult, 4)
	wg.Add(4)
	go func() {
		defer wg.Done()
		res := egressProbeResult{ID: "cn_ipip", Label: "国内直连出口", Mode: "direct"}
		code, _, body, ms, err := fetchWithUA(directCli, "https://myip.ipip.net/json")
		res.LatencyMs = ms
		if err == nil && code == 200 {
			var j struct {
				Data struct {
					IP       string   `json:"ip"`
					Location []string `json:"location"`
				} `json:"data"`
			}
			if json.Unmarshal([]byte(body), &j) == nil && j.Data.IP != "" {
				res.OK = true
				res.IP = j.Data.IP
				res.Loc = "CN"
				res.ISP = strings.TrimSpace(strings.Join(j.Data.Location, " "))
				results[0] = res
				return
			}
		}
		res.Error = "探测失败"
		results[0] = res
	}()
	cfTargets := []struct {
		idx   int
		id    string
		label string
		url   string
	}{
		{1, "proxy_default", "默认代理出口 (CF)", "https://www.cloudflare.com/cdn-cgi/trace"},
		{2, "ai_chatgpt", "ChatGPT 出口 (CF)", "https://chatgpt.com/cdn-cgi/trace"},
		{3, "ai_claude", "Claude 出口 (CF)", "https://claude.ai/cdn-cgi/trace"},
	}
	for _, t := range cfTargets {
		t := t
		go func() {
			defer wg.Done()
			res := egressProbeResult{ID: t.id, Label: t.label, Mode: "proxy"}
			code, _, body, ms, err := fetchWithUA(proxyCli, t.url)
			res.LatencyMs = ms
			if err != nil {
				res.Error = err.Error()
			} else if code == 200 {
				kv := parseCFTrace(body)
				res.IP = kv["ip"]
				res.Loc = kv["loc"]
				res.Colo = kv["colo"]
				res.OK = res.IP != "" || res.Loc != ""
			} else {
				res.Error = fmt.Sprintf("HTTP %d", code)
			}
			results[t.idx] = res
		}()
	}
	wg.Wait()
	writeJSON(w, 200, map[string]any{"ok": true, "egress": results})
}

func blockedRegion(loc string, blocked []string) bool {
	u := strings.ToUpper(strings.TrimSpace(loc))
	if u == "" {
		return false
	}
	for _, b := range blocked {
		if u == b {
			return true
		}
	}
	return false
}

func handleDiagUnlock(w http.ResponseWriter, r *http.Request) {
	proxyCli := newRadarHTTPClient(true, 8*time.Second)
	out := runUnlockProbesWithClient(proxyCli, "")
	writeJSON(w, 200, map[string]any{"ok": true, "items": out, "checked_at": time.Now().Format("15:04:05")})
}

func runUnlockProbesWithClient(proxyCli *http.Client, overrideLeaf string) []unlockProbeResult {

	// Map known rule IDs & custom domains to current resolved leaf node, key & target
	ruleLeaf := map[string]string{}
	ruleTarget := map[string]string{}
	ruleKey := map[string]string{}
	st := loadRulesState()
	for _, it := range st.Items {
		if !it.Enabled {
			continue
		}
		ids := []string{}
		if it.ID != "" {
			ids = append(ids, it.ID)
		}
		if strings.HasPrefix(it.Key, "DOMAIN-SUFFIX,") {
			dom := strings.TrimPrefix(it.Key, "DOMAIN-SUFFIX,")
			if dom == "kktv.me" {
				ids = append(ids, "kktv")
			} else if dom == "tvbanywhere.com" {
				ids = append(ids, "radar-tvb")
			} else if dom == "dmm.com" {
				ids = append(ids, "dmm")
			}
		}
		for _, id := range ids {
			ruleTarget[id] = it.Target
			ruleKey[id] = it.Key
			if it.Target == "DIRECT" || it.Target == "REJECT" {
				ruleLeaf[id] = it.Target
			} else if _, leaf, _ := resolveMihomoOutboundChain(it.Target); leaf != "" {
				ruleLeaf[id] = leaf
			}
		}
	}
	_, defaultLeaf, _ := resolveMihomoOutboundChain("🚀 默认代理")

	presetKeyMap := map[string]string{}
	for _, p := range presetRuleCatalog() {
		if p.ID != "" && p.Key != "" {
			presetKeyMap[p.ID] = p.Key
		}
	}

	domainHint := map[string]string{
		"kktv": "kktv.me",
		"tvb":  "tvbanywhere.com",
		"dmm":  "dmm.com",
	}

	type probeSpec struct {
		id       string
		name     string
		cat      string
		ruleID   string
		run      func() unlockProbeResult
	}

	cfProbe := func(id, name, cat, ruleID, u string, exclude []string, only []string) probeSpec {
		return probeSpec{
			id: id, name: name, cat: cat, ruleID: ruleID,
			run: func() unlockProbeResult {
				res := unlockProbeResult{ID: id, Name: name, Category: cat}
				code, _, body, ms, err := fetchWithUA(proxyCli, u)
				res.LatencyMs = ms
				if err != nil {
					res.Status = "error"
					res.Detail = "请求超时或连接失败"
					return res
				}
				kv := parseCFTrace(body)
				res.Region = kv["loc"]
				res.Colo = kv["colo"]
				if code == 403 || code == 451 {
					res.Status = "blocked"
					res.Detail = fmt.Sprintf("HTTP %d 地区受限", code)
					return res
				}
				if len(only) > 0 {
					if blockedRegion(res.Region, only) {
						res.Status = "unlocked"
						res.Detail = "地区符合限定白名单"
					} else {
						res.Status = "blocked"
						res.Detail = fmt.Sprintf("仅限 %s，当前 %s", strings.Join(only, "/"), res.Region)
					}
					return res
				}
				if blockedRegion(res.Region, exclude) {
					res.Status = "blocked"
					res.Detail = fmt.Sprintf("当前出口 %s 在限制区", res.Region)
					return res
				}
				res.Status = "unlocked"
				res.Detail = "CF 边缘与地区校验通过"
				return res
			},
		}
	}

	specs := []probeSpec{
		// AI (6)
		{
			id: "chatgpt", name: "ChatGPT", cat: "ai", ruleID: "openai",
			run: func() unlockProbeResult {
				res := unlockProbeResult{ID: "chatgpt", Name: "ChatGPT", Category: "ai"}
				code, _, body, ms, err := fetchWithUA(proxyCli, "https://chatgpt.com/cdn-cgi/trace")
				res.LatencyMs = ms
				if err != nil {
					res.Status = "error"
					res.Detail = "连接失败"
					return res
				}
				kv := parseCFTrace(body)
				res.Region, res.Colo = kv["loc"], kv["colo"]
				if code == 403 || blockedRegion(res.Region, []string{"CN", "HK", "MO", "RU", "BY", "IR", "KP", "SY"}) {
					res.Status = "blocked"
					res.Detail = fmt.Sprintf("出口 %s 不支持 OpenAI", res.Region)
					return res
				}
				// Verify against OpenAI official compliance endpoint (inspired by 1ms.dog/unlock-check)
				if c2, _, b2, _, e2 := fetchWithUA(proxyCli, "https://api.openai.com/compliance/cookie_requirements"); e2 == nil {
					low := strings.ToLower(b2)
					if c2 == 403 || strings.Contains(low, "unsupported_country") || strings.Contains(low, "not available in your country") {
						res.Status = "blocked"
						res.Detail = fmt.Sprintf("OpenAI 官方合规 API 拒绝 (%s)", res.Region)
						return res
					}
					if c2 == 200 {
						res.Status = "unlocked"
						res.Detail = "OpenAI 官方合规 API + CF 地区双重通过"
						return res
					}
				}
				res.Status = "unlocked"
				res.Detail = "OpenAI 地区支持"
				return res
			},
		},
		cfProbe("claude", "Claude", "ai", "anthropic", "https://claude.ai/cdn-cgi/trace", []string{"CN", "HK", "MO", "RU", "BY", "IR", "KP", "SY"}, nil),
		{
			id: "gemini", name: "Google Gemini", cat: "ai", ruleID: "gemini",
			run: func() unlockProbeResult {
				res := unlockProbeResult{ID: "gemini", Name: "Google Gemini", Category: "ai"}
				code, _, body, ms, err := fetchWithUA(proxyCli, "https://gemini.google.com/")
				res.LatencyMs = ms
				if err != nil {
					res.Status = "error"
					res.Detail = "连接失败"
					return res
				}
				if code == 200 && strings.Contains(body, "45631641,null,true") {
					res.Status = "unlocked"
					res.Detail = "页面特性校验已解锁"
				} else if code == 200 && !strings.Contains(strings.ToLower(body), "not available in your country") {
					res.Status = "unlocked"
					res.Detail = "可正常访问"
				} else {
					res.Status = "blocked"
					res.Detail = fmt.Sprintf("地区受限 (HTTP %d)", code)
				}
				return res
			},
		},
		cfProbe("grok", "Grok (xAI)", "ai", "xai", "https://grok.com/cdn-cgi/trace", []string{"CN", "HK", "MO", "CU", "IR", "KP", "SY"}, nil),
		cfProbe("copilot", "Copilot", "ai", "bing", "https://copilot.microsoft.com/cdn-cgi/trace", []string{"CN", "HK", "RU", "BY", "CU", "IR", "KP", "SY"}, nil),
		cfProbe("perplexity", "Perplexity", "ai", "perplexity", "https://www.perplexity.ai/cdn-cgi/trace", []string{"CN", "CU", "IR", "KP", "SY"}, nil),

		// International Video / Music (6)
		{
			id: "netflix", name: "Netflix", cat: "video", ruleID: "netflix",
			run: func() unlockProbeResult {
				res := unlockProbeResult{ID: "netflix", Name: "Netflix", Category: "video"}
				c1, h1, _, ms1, err1 := fetchWithUA(proxyCli, "https://www.netflix.com/title/80018499")
				res.LatencyMs = ms1
				if err1 != nil {
					res.Status = "error"
					res.Detail = "连接失败"
					return res
				}
				if c1 == 403 || c1 == 404 {
					res.Status = "blocked"
					res.Detail = fmt.Sprintf("未解锁 (HTTP %d)", c1)
					return res
				}
				if loc := h1.Get("X-Originating-URL"); loc != "" {
					if parts := strings.Split(strings.TrimPrefix(loc, "https://www.netflix.com/"), "/"); len(parts) > 0 && len(parts[0]) == 2 {
						res.Region = strings.ToUpper(parts[0])
					}
				}
				c2, _, _, _, err2 := fetchWithUA(proxyCli, "https://www.netflix.com/title/70143836")
				if err2 == nil && c2 == 200 {
					res.Status = "unlocked"
					res.Detail = "完整解锁（含非自制剧）"
				} else {
					res.Status = "originals_only"
					res.Detail = "仅解锁自制剧"
				}
				return res
			},
		},
		{
			id: "disney", name: "Disney+", cat: "video", ruleID: "disney",
			run: func() unlockProbeResult {
				res := unlockProbeResult{ID: "disney", Name: "Disney+", Category: "video"}
				ctx, cancel := context.WithTimeout(context.Background(), proxyCli.Timeout)
				defer cancel()
				req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://www.disneyplus.com/", nil)
				if err != nil {
					res.Status = "error"
					res.Detail = "请求构造失败"
					return res
				}
				req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
				start := time.Now()
				resp, err := proxyCli.Do(req)
				res.LatencyMs = time.Since(start).Milliseconds()
				if err != nil {
					res.Status = "error"
					res.Detail = "连接失败"
					return res
				}
				defer resp.Body.Close()
				finalPath := ""
				if resp.Request != nil && resp.Request.URL != nil {
					finalPath = strings.ToLower(resp.Request.URL.Path)
				}
				// Extract region from redirect path like /en-sg or /ja-jp
				for _, seg := range strings.Split(finalPath, "/") {
					if len(seg) == 5 && seg[2] == '-' {
						res.Region = strings.ToUpper(seg[3:5])
						break
					}
				}
				if resp.StatusCode == 403 || resp.StatusCode == 451 || strings.Contains(finalPath, "unavailable") || strings.Contains(finalPath, "sorry") {
					res.Status = "blocked"
					res.Detail = fmt.Sprintf("地区受限 (HTTP %d)", resp.StatusCode)
				} else if resp.StatusCode == 200 || resp.StatusCode == 302 {
					res.Status = "unlocked"
					res.Detail = "主页直达可用"
				} else {
					res.Status = "blocked"
					res.Detail = fmt.Sprintf("HTTP %d", resp.StatusCode)
				}
				return res
			},
		},
		{
			id: "youtube", name: "YouTube Premium", cat: "video", ruleID: "youtube",
			run: func() unlockProbeResult {
				res := unlockProbeResult{ID: "youtube", Name: "YouTube Premium", Category: "video"}
				code, _, body, ms, err := fetchWithUA(proxyCli, "https://www.youtube.com/premium")
				res.LatencyMs = ms
				if err != nil {
					res.Status = "error"
					res.Detail = "连接失败"
					return res
				}
				if idx := strings.Index(body, `"GL":"`); idx > 0 && idx+8 < len(body) {
					res.Region = body[idx+6 : idx+8]
				}
				if code == 200 && !strings.Contains(body, "YouTube Premium is not available in your country") {
					res.Status = "unlocked"
					res.Detail = "支持 Premium"
				} else {
					res.Status = "blocked"
					res.Detail = "该地区不支持 Premium"
				}
				return res
			},
		},
		{
			id: "tiktok", name: "TikTok", cat: "video", ruleID: "tiktok",
			run: func() unlockProbeResult {
				res := unlockProbeResult{ID: "tiktok", Name: "TikTok", Category: "video"}
				code, _, body, ms, err := fetchWithUA(proxyCli, "https://www.tiktok.com/explore")
				res.LatencyMs = ms
				if err != nil {
					res.Status = "error"
					res.Detail = "连接失败"
					return res
				}
				if idx := strings.Index(body, `"region":"`); idx > 0 && idx+12 < len(body) {
					res.Region = strings.ToUpper(body[idx+10 : idx+12])
				}
				if code == 200 && !blockedRegion(res.Region, []string{"CN", "HK", "MO", "IN"}) {
					res.Status = "unlocked"
					res.Detail = "正常解锁"
				} else {
					res.Status = "blocked"
					res.Detail = fmt.Sprintf("受限 (HTTP %d / %s)", code, res.Region)
				}
				return res
			},
		},
		{
			id: "spotify", name: "Spotify", cat: "video", ruleID: "spotify",
			run: func() unlockProbeResult {
				res := unlockProbeResult{ID: "spotify", Name: "Spotify", Category: "video"}
				code, _, _, ms, err := fetchWithUA(proxyCli, "https://open.spotify.com/")
				res.LatencyMs = ms
				if err != nil {
					res.Status = "error"
					res.Detail = "连接失败"
					return res
				}
				if code == 200 {
					res.Status = "unlocked"
					res.Detail = "可正常访问"
				} else {
					res.Status = "blocked"
					res.Detail = fmt.Sprintf("HTTP %d", code)
				}
				return res
			},
		},
		{
			id: "hbo", name: "HBO / Max", cat: "video", ruleID: "hbo",
			run: func() unlockProbeResult {
				res := unlockProbeResult{ID: "hbo", Name: "HBO / Max", Category: "video"}
				code, _, body, ms, err := fetchWithUA(proxyCli, "https://www.max.com/")
				res.LatencyMs = ms
				if err != nil {
					res.Status = "error"
					res.Detail = "连接失败"
					return res
				}
				if code == 200 && !strings.Contains(strings.ToLower(body), "not available in your region") {
					res.Status = "unlocked"
					res.Detail = "可正常访问"
				} else {
					res.Status = "blocked"
					res.Detail = fmt.Sprintf("地区受限 (HTTP %d)", code)
				}
				return res
			},
		},
		{
			id: "primevideo", name: "Prime Video", cat: "video", ruleID: "primevideo",
			run: func() unlockProbeResult {
				res := unlockProbeResult{ID: "primevideo", Name: "Prime Video", Category: "video"}
				code, _, body, ms, err := fetchWithUA(proxyCli, "https://www.primevideo.com/")
				res.LatencyMs = ms
				if err != nil {
					res.Status = "error"
					res.Detail = "连接失败"
					return res
				}
				if idx := strings.Index(body, `"currentTerritory":"`); idx > 0 && idx+22 < len(body) {
					res.Region = body[idx+20 : idx+22]
				}
				if code == 200 && !strings.Contains(strings.ToLower(body), "is currently unavailable") {
					res.Status = "unlocked"
					res.Detail = "地区可用"
				} else {
					res.Status = "blocked"
					res.Detail = fmt.Sprintf("地区受限 (HTTP %d)", code)
				}
				return res
			},
		},
		{
			id: "appletv", name: "Apple TV+", cat: "video", ruleID: "apple-tvplus",
			run: func() unlockProbeResult {
				res := unlockProbeResult{ID: "appletv", Name: "Apple TV+", Category: "video"}
				code, _, _, ms, err := fetchWithUA(proxyCli, "https://tv.apple.com/")
				res.LatencyMs = ms
				if err != nil {
					res.Status = "error"
					res.Detail = "连接失败"
					return res
				}
				if code == 200 || code == 302 {
					res.Status = "unlocked"
					res.Detail = "可正常访问"
				} else {
					res.Status = "blocked"
					res.Detail = fmt.Sprintf("HTTP %d", code)
				}
				return res
			},
		},
		{
			id: "twitch", name: "Twitch", cat: "video", ruleID: "twitch",
			run: func() unlockProbeResult {
				res := unlockProbeResult{ID: "twitch", Name: "Twitch", Category: "video"}
				code, _, _, ms, err := fetchWithUA(proxyCli, "https://www.twitch.tv/robots.txt")
				res.LatencyMs = ms
				if err != nil {
					res.Status = "error"
					res.Detail = "连接失败"
					return res
				}
				if code == 200 {
					res.Status = "unlocked"
					res.Detail = "直达可用"
				} else {
					res.Status = "blocked"
					res.Detail = fmt.Sprintf("HTTP %d", code)
				}
				return res
			},
		},

		// HK / TW / JP Regional (6)
		cfProbe("bahamut", "巴哈姆特动画疯", "local", "bahamut", "https://ani.gamer.com.tw/cdn-cgi/trace", nil, []string{"TW"}),
		{
			id: "kktv", name: "KKTV (台)", cat: "local", ruleID: "kktv",
			run: func() unlockProbeResult {
				res := unlockProbeResult{ID: "kktv", Name: "KKTV (台)", Category: "local"}
				code, _, body, ms, err := fetchWithUA(proxyCli, "https://api.kktv.me/v3/ipcheck")
				res.LatencyMs = ms
				if err != nil || code != 200 {
					res.Status = "error"
					res.Detail = "接口不可达"
					return res
				}
				var j struct {
					Data struct {
						Country   string `json:"country"`
						IsAllowed bool   `json:"is_allowed"`
					} `json:"data"`
				}
				if json.Unmarshal([]byte(body), &j) == nil {
					res.Region = j.Data.Country
					if j.Data.IsAllowed {
						res.Status = "unlocked"
						res.Detail = "官方 IPCheck 允许"
					} else {
						res.Status = "blocked"
						res.Detail = fmt.Sprintf("仅限 TW，当前 %s", j.Data.Country)
					}
					return res
				}
				res.Status = "error"
				res.Detail = "解析失败"
				return res
			},
		},
		{
			id: "viu", name: "Viu (港台)", cat: "local", ruleID: "viu",
			run: func() unlockProbeResult {
				res := unlockProbeResult{ID: "viu", Name: "Viu (港台)", Category: "local"}
				ctx, cancel := context.WithTimeout(context.Background(), proxyCli.Timeout)
				defer cancel()
				req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://www.viu.com/", nil)
				req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 Chrome/131.0.0.0 Safari/537.36")
				start := time.Now()
				resp, err := proxyCli.Do(req)
				res.LatencyMs = time.Since(start).Milliseconds()
				if err != nil {
					res.Status = "error"
					res.Detail = "连接失败"
					return res
				}
				defer resp.Body.Close()
				fp := ""
				if resp.Request != nil && resp.Request.URL != nil {
					fp = strings.ToLower(resp.Request.URL.Path)
				}
				if strings.Contains(fp, "no-service") || resp.StatusCode == 403 {
					res.Status = "blocked"
					res.Detail = "当前地区无服务"
				} else {
					res.Status = "unlocked"
					res.Detail = "地区可用"
				}
				return res
			},
		},
		{
			id: "abema", name: "ABEMA (日)", cat: "local", ruleID: "abema",
			run: func() unlockProbeResult {
				res := unlockProbeResult{ID: "abema", Name: "ABEMA (日)", Category: "local"}
				code, _, body, ms, err := fetchWithUA(proxyCli, "https://api.abema.io/v1/ip/check?device=android")
				res.LatencyMs = ms
				if err != nil {
					res.Status = "error"
					res.Detail = "连接失败"
					return res
				}
				if code == 200 && strings.Contains(body, `"isoCountryCode":"JP"`) {
					res.Status = "unlocked"
					res.Region = "JP"
					res.Detail = "官方校验 JP 原生"
				} else {
					res.Status = "blocked"
					res.Detail = "仅限日本节点"
				}
				return res
			},
		},
		{
			id: "tvb", name: "TVB Anywhere+", cat: "local", ruleID: "radar-tvb",
			run: func() unlockProbeResult {
				res := unlockProbeResult{ID: "tvb", Name: "TVB Anywhere+", Category: "local"}
				code, _, body, ms, err := fetchWithUA(proxyCli, "https://uapisfm.tvbanywhere.com.sg/geoip/check/platform/android")
				res.LatencyMs = ms
				if err != nil || code != 200 {
					res.Status = "error"
					res.Detail = "接口不可达"
					return res
				}
				var j struct {
					AllowInThisCountry bool   `json:"allow_in_this_country"`
					Country            string `json:"country"`
				}
				if json.Unmarshal([]byte(body), &j) == nil {
					res.Region = j.Country
					if j.AllowInThisCountry {
						res.Status = "unlocked"
						res.Detail = "官方 GeoIP 允许"
					} else {
						res.Status = "blocked"
						res.Detail = fmt.Sprintf("当前地区 %s 受限", j.Country)
					}
					return res
				}
				res.Status = "error"
				res.Detail = "解析失败"
				return res
			},
		},
		{
			id: "dmm", name: "DMM TV (日)", cat: "local", ruleID: "dmm",
			run: func() unlockProbeResult {
				res := unlockProbeResult{ID: "dmm", Name: "DMM TV (日)", Category: "local"}
				code, _, body, ms, err := fetchWithUA(proxyCli, "https://api.beacon.dmm.com/v1/streaming/start")
				res.LatencyMs = ms
				if err != nil {
					res.Status = "error"
					res.Detail = "连接失败"
					return res
				}
				if code == 403 || strings.Contains(body, "not available") {
					res.Status = "blocked"
					res.Detail = "仅限 JP 原生"
				} else {
					res.Status = "unlocked"
					res.Region = "JP"
					res.Detail = "DMM 接口响应正常"
				}
				return res
			},
		},

		// Social / Dev / Core Rulesets (8)
		{
			id: "telegram", name: "Telegram", cat: "social", ruleID: "telegram-dom",
			run: func() unlockProbeResult {
				res := unlockProbeResult{ID: "telegram", Name: "Telegram", Category: "social"}
				code, _, _, ms, err := fetchWithUA(proxyCli, "https://telegram.org/")
				res.LatencyMs = ms
				if err != nil {
					res.Status = "error"
					res.Detail = "连接失败"
					return res
				}
				if code == 200 {
					res.Status = "unlocked"
					res.Detail = "直达畅通"
				} else {
					res.Status = "blocked"
					res.Detail = fmt.Sprintf("HTTP %d", code)
				}
				return res
			},
		},
		{
			id: "discord", name: "Discord", cat: "social", ruleID: "discord",
			run: func() unlockProbeResult {
				res := unlockProbeResult{ID: "discord", Name: "Discord", Category: "social"}
				code, _, _, ms, err := fetchWithUA(proxyCli, "https://discord.com/robots.txt")
				res.LatencyMs = ms
				if err != nil {
					res.Status = "error"
					res.Detail = "连接失败"
					return res
				}
				if code == 200 {
					res.Status = "unlocked"
					res.Detail = "直达畅通"
				} else {
					res.Status = "blocked"
					res.Detail = fmt.Sprintf("HTTP %d", code)
				}
				return res
			},
		},
		cfProbe("twitter", "Twitter / X", "social", "twitter", "https://x.com/cdn-cgi/trace", []string{"CN", "KP", "IR", "RU"}, nil),
		{
			id: "instagram", name: "Instagram", cat: "social", ruleID: "instagram",
			run: func() unlockProbeResult {
				res := unlockProbeResult{ID: "instagram", Name: "Instagram", Category: "social"}
				code, _, _, ms, err := fetchWithUA(proxyCli, "https://www.instagram.com/robots.txt")
				res.LatencyMs = ms
				if err != nil {
					res.Status = "error"
					res.Detail = "连接失败"
					return res
				}
				if code == 200 {
					res.Status = "unlocked"
					res.Detail = "直达畅通"
				} else {
					res.Status = "blocked"
					res.Detail = fmt.Sprintf("HTTP %d", code)
				}
				return res
			},
		},
		{
			id: "github", name: "GitHub", cat: "social", ruleID: "github",
			run: func() unlockProbeResult {
				res := unlockProbeResult{ID: "github", Name: "GitHub", Category: "social"}
				code, _, _, ms, err := fetchWithUA(proxyCli, "https://github.com/robots.txt")
				res.LatencyMs = ms
				if err != nil {
					res.Status = "error"
					res.Detail = "连接失败"
					return res
				}
				if code == 200 {
					res.Status = "unlocked"
					res.Detail = "直达畅通"
				} else {
					res.Status = "blocked"
					res.Detail = fmt.Sprintf("HTTP %d", code)
				}
				return res
			},
		},
		{
			id: "google", name: "Google", cat: "social", ruleID: "google",
			run: func() unlockProbeResult {
				res := unlockProbeResult{ID: "google", Name: "Google", Category: "social"}
				code, _, _, ms, err := fetchWithUA(proxyCli, "https://www.google.com/generate_204")
				res.LatencyMs = ms
				if err != nil {
					res.Status = "error"
					res.Detail = "连接失败"
					return res
				}
				if code == 204 || code == 200 {
					res.Status = "unlocked"
					res.Detail = "直达畅通"
				} else {
					res.Status = "blocked"
					res.Detail = fmt.Sprintf("HTTP %d", code)
				}
				return res
			},
		},
		{
			id: "steam", name: "Steam 商店", cat: "social", ruleID: "steam-global",
			run: func() unlockProbeResult {
				res := unlockProbeResult{ID: "steam", Name: "Steam 商店", Category: "social"}
				code, _, _, ms, err := fetchWithUA(proxyCli, "https://store.steampowered.com/robots.txt")
				res.LatencyMs = ms
				if err != nil {
					res.Status = "error"
					res.Detail = "连接失败"
					return res
				}
				if code == 200 {
					res.Status = "unlocked"
					res.Detail = "商店与社区畅通"
				} else {
					res.Status = "blocked"
					res.Detail = fmt.Sprintf("HTTP %d", code)
				}
				return res
			},
		},
		cfProbe("cloudflare", "Cloudflare", "social", "cloudflare", "https://www.cloudflare.com/cdn-cgi/trace", nil, nil),
	}

	out := make([]unlockProbeResult, len(specs))
	var wg sync.WaitGroup
	for i, sp := range specs {
		i, sp := i, sp
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := sp.run()
			r.RuleID = sp.ruleID
			r.Domain = domainHint[sp.id]
			if rk := ruleKey[sp.ruleID]; rk != "" {
				r.RuleKey = rk
			} else if pk := presetKeyMap[sp.ruleID]; pk != "" {
				r.RuleKey = pk
			}
			if tgt := ruleTarget[sp.ruleID]; tgt != "" {
				r.RuleTarget = tgt
			} else if sp.cat == "ai" && ruleTarget["ai-other"] != "" {
				r.RuleTarget = ruleTarget["ai-other"]
				if r.RuleKey == "" {
					r.RuleKey = "mrs-ai-noncn"
				}
			} else {
				r.RuleTarget = "🚀 默认代理"
			}
			if overrideLeaf != "" {
				r.LeafNode = overrideLeaf
			} else if leaf := ruleLeaf[sp.ruleID]; leaf != "" {
				r.LeafNode = leaf
			} else if sp.cat == "ai" && ruleLeaf["ai-other"] != "" {
				r.LeafNode = ruleLeaf["ai-other"]
			} else if defaultLeaf != "" {
				r.LeafNode = defaultLeaf
			}
			out[i] = r
		}()
	}
	wg.Wait()
	return out
}

// geoIPCNMatch loads /etc/mosdns/rules/geoip_cn.txt (cached by mtime) to classify Real-IP addresses.
var (
	geoIPCNMu    sync.RWMutex
	geoIPCNMtime time.Time
	geoIPCNNets  []*net.IPNet
)

func isChinaOrPrivateIP(ipStr string) bool {
	ip := net.ParseIP(strings.TrimSpace(ipStr))
	if ip == nil {
		return false
	}
	if ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return true
	}
	v4 := ip.To4()
	if v4 == nil {
		return false
	}
	const geoFile = "/etc/mosdns/rules/geoip_cn.txt"
	fi, err := os.Stat(geoFile)
	if err == nil {
		geoIPCNMu.RLock()
		needReload := len(geoIPCNNets) == 0 || !fi.ModTime().Equal(geoIPCNMtime)
		geoIPCNMu.RUnlock()
		if needReload {
			if data, rerr := os.ReadFile(geoFile); rerr == nil {
				var nets []*net.IPNet
				for _, line := range strings.Split(string(data), "\n") {
					s := strings.TrimSpace(line)
					if s == "" || strings.HasPrefix(s, "#") {
						continue
					}
					if _, n, perr := net.ParseCIDR(s); perr == nil {
						nets = append(nets, n)
					}
				}
				geoIPCNMu.Lock()
				geoIPCNNets = nets
				geoIPCNMtime = fi.ModTime()
				geoIPCNMu.Unlock()
			}
		}
	}
	geoIPCNMu.RLock()
	nets := geoIPCNNets
	geoIPCNMu.RUnlock()
	for _, n := range nets {
		if n.Contains(v4) {
			return true
		}
	}
	return false
}

func handleDiagInspect(w http.ResponseWriter, r *http.Request) {
	raw := strings.TrimSpace(r.URL.Query().Get("domains"))
	if raw == "" {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "domains required"})
		return
	}
	parts := strings.Split(raw, ",")
	if len(parts) > 40 {
		parts = parts[:40]
	}

	mosCfg := loadMosDNSConfig()
	isRealIPMode := mosCfg.Mode != "" && mosCfg.Mode != "fakeip"

	// Resolve default proxy leaf node once for fallback display
	_, defaultLeaf, _ := resolveMihomoOutboundChain("🚀 默认代理")

	// Snapshot active Mihomo connections once (support both Host and SniffHost for Real-IP)
	type connHit struct {
		rule  string
		leaf  string
		chain []string
	}
	connMap := map[string]connHit{}
	ipConnMap := map[string]connHit{}
	if b, code, err := mihomoReq("GET", "/connections", nil); err == nil && code == 200 {
		var cResp struct {
			Connections []struct {
				Rule        string   `json:"rule"`
				RulePayload string   `json:"rulePayload"`
				Chains      []string `json:"chains"`
				Metadata    struct {
					Host          string `json:"host"`
					SniffHost     string `json:"sniffHost"`
					DestinationIP string `json:"destinationIP"`
				} `json:"metadata"`
			} `json:"connections"`
		}
		if json.Unmarshal(b, &cResp) == nil {
			for _, c := range cResp.Connections {
				rName := c.RulePayload
				if rName == "" {
					rName = c.Rule
				}
				leaf := ""
				if len(c.Chains) > 0 {
					leaf = c.Chains[0]
				}
				hit := connHit{rule: rName, leaf: leaf, chain: c.Chains}
				for _, cand := range []string{c.Metadata.Host, c.Metadata.SniffHost} {
					h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(cand), "."))
					if h != "" {
						if _, exists := connMap[h]; !exists {
							connMap[h] = hit
						}
					}
				}
				if dip := strings.TrimSpace(c.Metadata.DestinationIP); dip != "" {
					if _, exists := ipConnMap[dip]; !exists {
						ipConnMap[dip] = hit
					}
				}
			}
		}
	}

	type inspectItem struct {
		Domain     string `json:"domain"`
		IsFakeIP   bool   `json:"is_fakeip"`
		DNSVerdict string `json:"dns_verdict"`
		Rule       string `json:"rule"`
		LeafNode   string `json:"leaf_node"`
	}

	out := make([]inspectItem, len(parts))
	var wg sync.WaitGroup
	for i, d := range parts {
		i := i
		dom := strings.ToLower(strings.TrimSpace(d))
		if dom == "" {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			dl := probeMosDNSLayer(dom)
			it := inspectItem{
				Domain:     dom,
				IsFakeIP:   dl.IsFakeIP,
				DNSVerdict: dl.Verdict,
			}
			// 1. Prefer live connection match (most accurate in both Fake-IP and Real-IP modes)
			if cm, ok := connMap[dom]; ok {
				it.Rule = cm.rule
				it.LeafNode = cm.leaf
				if isRealIPMode && !dl.IsFakeIP && len(dl.IPs) > 0 && cm.leaf != "DIRECT" {
					it.DNSVerdict = "Real-IP 境外解析 (" + dl.IPs[0] + ")"
				}
			} else if dl.IsFakeIP {
				// 2. Fake-IP mode proxy route
				it.Rule = "Fake-IP 代理"
				it.LeafNode = defaultLeaf
			} else if isRealIPMode && len(dl.IPs) > 0 {
				// 3. Real-IP mode: classify by destination IP connection match or GeoIP CN
				var ipHit connHit
				var hasIPHit bool
				for _, ip := range dl.IPs {
					if h, ok := ipConnMap[ip]; ok {
						ipHit = h
						hasIPHit = true
						break
					}
				}
				if hasIPHit {
					it.Rule = ipHit.rule
					it.LeafNode = ipHit.leaf
					if ipHit.leaf == "DIRECT" {
						it.DNSVerdict = "Real-IP 国内直连 (" + dl.IPs[0] + ")"
					} else {
						it.DNSVerdict = "Real-IP 境外解析 (" + dl.IPs[0] + ")"
					}
				} else if isChinaOrPrivateIP(dl.IPs[0]) {
					it.DNSVerdict = "Real-IP 国内直连 (" + dl.IPs[0] + ")"
					it.Rule = "国内直连 (GeoIP CN)"
					it.LeafNode = "DIRECT"
				} else {
					it.DNSVerdict = "Real-IP 境外解析 (" + dl.IPs[0] + ")"
					it.Rule = "Real-IP 代理分流"
					it.LeafNode = defaultLeaf
				}
			} else if len(dl.IPs) > 0 {
				// 4. Fake-IP mode returned real IP => direct
				it.Rule = "MosDNS 直连"
				it.LeafNode = "DIRECT"
			} else {
				it.Rule = "待解析"
				it.LeafNode = defaultLeaf
			}
			out[i] = it
		}()
	}
	wg.Wait()
	writeJSON(w, 200, map[string]any{"ok": true, "items": out})
}
