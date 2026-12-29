package main

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type ClientTrafficRecord struct {
	ProxyUpload    uint64 `json:"proxy_upload"`
	ProxyDownload  uint64 `json:"proxy_download"`
	DirectUpload   uint64 `json:"direct_upload"`
	DirectDownload uint64 `json:"direct_download"`
	DNSQueries     uint64 `json:"dns_queries"`
	UpdatedAt      int64  `json:"updated_at"`
}

type clientStatsPersist struct {
	ResetAt int64                          `json:"reset_at"`
	Clients map[string]ClientTrafficRecord `json:"clients"`
}

type connByteSnapshot struct {
	ip       string
	isProxy  bool
	isDirect bool
	up       uint64
	down     uint64
}

var clientStatsMgr = struct {
	mu           sync.Mutex
	loaded       bool
	dirty        bool
	resetAt      int64
	lastSaveAt   time.Time
	records      map[string]*ClientTrafficRecord
	seenConns    map[string]connByteSnapshot
	localIPs     map[string]bool
	localIPsAt   time.Time
	v6ToV4Cache  map[string]string
	v6CacheAt    time.Time
}{
	records:     map[string]*ClientTrafficRecord{},
	seenConns:      map[string]connByteSnapshot{},
	localIPs:       map[string]bool{},
	v6ToV4Cache:    map[string]string{},
}

var clientStatsBaselineSeeded bool

func clientStatsFilePath() string {
	return filepath.Join(mamStateRoot, "client-stats.json")
}

func ensureClientStatsLoadedLocked() {
	if clientStatsMgr.loaded {
		return
	}
	clientStatsMgr.loaded = true
	clientStatsMgr.resetAt = time.Now().Unix()
	raw, err := os.ReadFile(clientStatsFilePath())
	if err != nil {
		return
	}
	var p clientStatsPersist
	if json.Unmarshal(raw, &p) == nil {
		if p.ResetAt > 0 {
			clientStatsMgr.resetAt = p.ResetAt
		}
		for ip, rec := range p.Clients {
			cp := rec
			clientStatsMgr.records[ip] = &cp
		}
	}
}

func saveClientStatsLocked(force bool) {
	if !clientStatsMgr.dirty && !force {
		return
	}
	if !force && !clientStatsMgr.lastSaveAt.IsZero() && time.Since(clientStatsMgr.lastSaveAt) < 25*time.Second {
		return
	}
	p := clientStatsPersist{
		ResetAt: clientStatsMgr.resetAt,
		Clients: make(map[string]ClientTrafficRecord, len(clientStatsMgr.records)),
	}
	for ip, rec := range clientStatsMgr.records {
		if rec == nil {
			continue
		}
		if rec.ProxyUpload == 0 && rec.ProxyDownload == 0 && rec.DirectUpload == 0 && rec.DirectDownload == 0 && rec.DNSQueries == 0 {
			continue
		}
		p.Clients[ip] = *rec
	}
	if err := os.MkdirAll(filepath.Dir(clientStatsFilePath()), 0o755); err != nil {
		return
	}
	b, err := json.Marshal(p)
	if err != nil {
		return
	}
	tmp := clientStatsFilePath() + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, clientStatsFilePath())
		clientStatsMgr.dirty = false
		clientStatsMgr.lastSaveAt = time.Now()
	}
}

func isGatewaySelfIP(ip string) bool {
	ip = strings.TrimSpace(ip)
	if ip == "" || ip == "127.0.0.1" || ip == "::1" || strings.HasPrefix(ip, "127.") {
		return true
	}
	clientStatsMgr.mu.Lock()
	if time.Since(clientStatsMgr.localIPsAt) > 60*time.Second {
		m := map[string]bool{"127.0.0.1": true, "::1": true}
		if addrs, err := net.InterfaceAddrs(); err == nil {
			for _, a := range addrs {
				if ipn, ok := a.(*net.IPNet); ok && ipn.IP != nil {
					m[ipn.IP.String()] = true
				}
			}
		}
		clientStatsMgr.localIPs = m
		clientStatsMgr.localIPsAt = time.Now()
	}
	isSelf := clientStatsMgr.localIPs[ip]
	clientStatsMgr.mu.Unlock()
	return isSelf
}

// classifyConnectionChains determines whether a Clash/Mihomo/sing-box connection
// actually exited via a proxy outbound vs DIRECT vs REJECT/drop.
func classifyConnectionChains(chains []string) (isProxy bool, isDirect bool) {
	if len(chains) == 0 {
		return false, false
	}
	// In Clash / Mihomo / sing-box external_controller API, chains[0] is the final leaf outbound.
	leaf := strings.ToUpper(strings.TrimSpace(chains[0]))
	switch leaf {
	case "", "REJECT", "REJECT-DROP", "DROP", "PASS", "COMPATIBLE":
		return false, false
	case "DIRECT":
		return false, true
	default:
		if strings.HasPrefix(leaf, "DIRECT") {
			return false, true
		}
		if strings.HasPrefix(leaf, "REJECT") {
			return false, false
		}
		return true, false
	}
}

func normalizeClientIPKeyLocked(ip string) string {
	ip = strings.TrimSpace(ip)
	if ip == "" {
		return ""
	}
	if strings.Contains(ip, ":") {
		// Refresh IPv6 -> IPv4 neighbor MAC correlation every 30s so dual-stack LAN devices merge cleanly
		if time.Since(clientStatsMgr.v6CacheAt) > 30*time.Second {
			macToV4 := map[string]string{}
			out4 := runCmd("ip", "-4", "neigh", "show")
			for _, line := range strings.Split(out4, "\n") {
				f := strings.Fields(line)
				for i := 0; i < len(f)-1; i++ {
					if f[i] == "lladdr" && len(f) > 0 {
						macToV4[strings.ToUpper(f[i+1])] = f[0]
						break
					}
				}
			}
			v6Map := map[string]string{}
			if len(macToV4) > 0 {
				out6 := runCmd("ip", "-6", "neigh", "show")
				for _, line := range strings.Split(out6, "\n") {
					f := strings.Fields(line)
					for i := 0; i < len(f)-1; i++ {
						if f[i] == "lladdr" && len(f) > 0 {
							if v4, ok := macToV4[strings.ToUpper(f[i+1])]; ok {
								v6Map[f[0]] = v4
							}
							break
						}
					}
				}
			}
			clientStatsMgr.v6ToV4Cache = v6Map
			clientStatsMgr.v6CacheAt = time.Now()
		}
		if v4, ok := clientStatsMgr.v6ToV4Cache[ip]; ok && v4 != "" {
			return v4
		}
	}
	return ip
}

type liveClientConnAgg struct {
	ActiveConns      int
	ActiveProxyConns int
}

var clientTrafficSampleMu sync.Mutex

// sampleClientProxyTrafficOnce tracks per-connection byte deltas across polls so
// short-lived / closed connections never lose bytes and DIRECT traffic is never mixed into proxy traffic.
func sampleClientProxyTrafficOnce() map[string]liveClientConnAgg {
	clientTrafficSampleMu.Lock()
	defer clientTrafficSampleMu.Unlock()

	liveAgg := map[string]liveClientConnAgg{}
	raw, code, err := mihomoReq("GET", "/connections", nil)
	if err != nil || code != 200 {
		return liveAgg
	}
	var resp struct {
		Connections []struct {
			ID       string   `json:"id"`
			Upload   uint64   `json:"upload"`
			Download uint64   `json:"download"`
			Chains   []string `json:"chains"`
			Metadata struct {
				SourceIP string `json:"sourceIP"`
			} `json:"metadata"`
		} `json:"connections"`
	}
	if json.Unmarshal(raw, &resp) != nil {
		return liveAgg
	}

	_ = isGatewaySelfIP("127.0.0.1") // 确保本机网卡 IP 缓存已刷新（避免在持锁期间重入）
	nowUnix := time.Now().Unix()
	clientStatsMgr.mu.Lock()
	defer clientStatsMgr.mu.Unlock()
	ensureClientStatsLoadedLocked()

	activeIDs := make(map[string]struct{}, len(resp.Connections))
	for _, c := range resp.Connections {
		src := strings.TrimSpace(c.Metadata.SourceIP)
		if src == "" {
			continue
		}
		// Check self IP without re-locking clientStatsMgr.mu
		if src == "127.0.0.1" || src == "::1" || strings.HasPrefix(src, "127.") || clientStatsMgr.localIPs[src] {
			continue
		}
		key := normalizeClientIPKeyLocked(src)
		if key == "" {
			continue
		}
		isProxy, isDirect := classifyConnectionChains(c.Chains)

		agg := liveAgg[key]
		agg.ActiveConns++
		if isProxy {
			agg.ActiveProxyConns++
		}
		liveAgg[key] = agg

		if c.ID == "" {
			continue
		}
		activeIDs[c.ID] = struct{}{}

		prev, existed := clientStatsMgr.seenConns[c.ID]
		var dUp, dDown uint64
		if !existed {
			// On the very first sample after panel startup, only seed baseline for already-open connections
			// so their historical bytes are not double-counted.
			if clientStatsBaselineSeeded {
				dUp = c.Upload
				dDown = c.Download
			}
		} else {
			if c.Upload >= prev.up {
				dUp = c.Upload - prev.up
			}
			if c.Download >= prev.down {
				dDown = c.Download - prev.down
			}
		}
		clientStatsMgr.seenConns[c.ID] = connByteSnapshot{
			ip:       key,
			isProxy:  isProxy,
			isDirect: isDirect,
			up:       c.Upload,
			down:     c.Download,
		}

		if dUp > 0 || dDown > 0 {
			rec := clientStatsMgr.records[key]
			if rec == nil {
				rec = &ClientTrafficRecord{}
				clientStatsMgr.records[key] = rec
			}
			if isProxy {
				rec.ProxyUpload += dUp
				rec.ProxyDownload += dDown
				rec.UpdatedAt = nowUnix
				clientStatsMgr.dirty = true
			} else if isDirect {
				rec.DirectUpload += dUp
				rec.DirectDownload += dDown
				rec.UpdatedAt = nowUnix
				clientStatsMgr.dirty = true
			}
		}
	}

	// Prune closed connections from seenConns
	for id := range clientStatsMgr.seenConns {
		if _, ok := activeIDs[id]; !ok {
			delete(clientStatsMgr.seenConns, id)
		}
	}
	clientStatsBaselineSeeded = true

	saveClientStatsLocked(false)
	return liveAgg
}

func recordClientDNSQueryFromIP(srcIP string) {
	if isGatewaySelfIP(srcIP) {
		return
	}
	nowUnix := time.Now().Unix()
	clientStatsMgr.mu.Lock()
	ensureClientStatsLoadedLocked()
	key := normalizeClientIPKeyLocked(srcIP)
	if key != "" && !clientStatsMgr.localIPs[key] {
		rec := clientStatsMgr.records[key]
		if rec == nil {
			rec = &ClientTrafficRecord{}
			clientStatsMgr.records[key] = rec
		}
		rec.DNSQueries++
		rec.UpdatedAt = nowUnix
		clientStatsMgr.dirty = true
		saveClientStatsLocked(false)
	}
	clientStatsMgr.mu.Unlock()
}

func getClientStatsSnapshot() (map[string]ClientTrafficRecord, int64) {
	_ = isGatewaySelfIP("127.0.0.1") // ensure localIPs cache populated
	clientStatsMgr.mu.Lock()
	defer clientStatsMgr.mu.Unlock()
	ensureClientStatsLoadedLocked()
	out := make(map[string]ClientTrafficRecord, len(clientStatsMgr.records))
	for k, v := range clientStatsMgr.records {
		if v != nil {
			out[k] = *v
		}
	}
	return out, clientStatsMgr.resetAt
}

func handleClientsResetStats(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	var req struct {
		IP string `json:"ip"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	targetIP := strings.TrimSpace(req.IP)

	// Refresh live connections first so seenConns baselines are up to date and won't re-add old bytes
	_ = sampleClientProxyTrafficOnce()

	clientStatsMgr.mu.Lock()
	ensureClientStatsLoadedLocked()
	if targetIP != "" {
		delete(clientStatsMgr.records, targetIP)
	} else {
		clientStatsMgr.records = map[string]*ClientTrafficRecord{}
		clientStatsMgr.resetAt = time.Now().Unix()
	}
	clientStatsMgr.dirty = true
	saveClientStatsLocked(true)
	resetAt := clientStatsMgr.resetAt
	clientStatsMgr.mu.Unlock()

	writeJSON(w, 200, map[string]any{
		"ok":       true,
		"ip":       targetIP,
		"reset_at": resetAt,
	})
}
