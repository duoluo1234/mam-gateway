package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	mamStateRoot        = "/etc/mam"
	ldmSnapshotDir      = "/var/lib/ldm/snapshots"
	ldmSnapshotAutoFile = "/etc/mam/snapshot-auto.json"
	ldmROSCfgPath       = "/etc/mam/ros.json"
)

type SnapshotAutoConfig struct {
	Enabled       bool   `json:"enabled"`
	IntervalHours int    `json:"interval_hours"`
	KeepCount     int    `json:"keep_count"`
	LastRunAt     string `json:"last_run_at,omitempty"`
	LastSnapshot  string `json:"last_snapshot,omitempty"`
}

var snapshotAutoMu sync.Mutex

func loadSnapshotAutoConfig() SnapshotAutoConfig {
	cfg := SnapshotAutoConfig{
		Enabled:       true,
		IntervalHours: 24,
		KeepCount:     7,
	}
	if b, err := os.ReadFile(ldmSnapshotAutoFile); err == nil {
		_ = json.Unmarshal(b, &cfg)
	}
	if cfg.IntervalHours < 1 {
		cfg.IntervalHours = 24
	}
	if cfg.KeepCount < 1 {
		cfg.KeepCount = 7
	}
	if cfg.KeepCount > 60 {
		cfg.KeepCount = 60
	}
	return cfg
}

func saveSnapshotAutoConfig(cfg SnapshotAutoConfig) error {
	if cfg.IntervalHours < 1 {
		cfg.IntervalHours = 24
	}
	if cfg.KeepCount < 1 {
		cfg.KeepCount = 7
	}
	if cfg.KeepCount > 60 {
		cfg.KeepCount = 60
	}
	if err := os.MkdirAll(filepath.Dir(ldmSnapshotAutoFile), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(ldmSnapshotAutoFile, append(b, '\n'), 0o600)
}

func pruneOldSnapshots(keep int) int {
	if keep < 1 {
		keep = 7
	}
	entries, err := os.ReadDir(ldmSnapshotDir)
	if err != nil {
		return 0
	}
	type snapItem struct {
		name    string
		modTime time.Time
	}
	var items []snapItem
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".tar.gz") {
			continue
		}
		if fi, err := e.Info(); err == nil {
			items = append(items, snapItem{name: e.Name(), modTime: fi.ModTime()})
		}
	}
	if len(items) <= keep {
		return 0
	}
	sort.Slice(items, func(i, j int) bool {
		if !items[i].modTime.Equal(items[j].modTime) {
			return items[i].modTime.After(items[j].modTime)
		}
		return items[i].name > items[j].name
	})
	removed := 0
	for _, it := range items[keep:] {
		if os.Remove(filepath.Join(ldmSnapshotDir, it.name)) == nil {
			removed++
		}
	}
	return removed
}

func startSnapshotAutoScheduler() {
	go func() {
		// Initial check 2 minutes after boot, then every 15 minutes
		time.Sleep(2 * time.Minute)
		ticker := time.NewTicker(15 * time.Minute)
		defer ticker.Stop()
		for {
			snapshotAutoMu.Lock()
			cfg := loadSnapshotAutoConfig()
			due := false
			if cfg.Enabled {
				if cfg.LastRunAt == "" {
					due = true
				} else if t, err := time.ParseInLocation("2006-01-02 15:04:05", cfg.LastRunAt, time.Local); err != nil || time.Since(t) >= time.Duration(cfg.IntervalHours)*time.Hour {
					due = true
				}
			}
			snapshotAutoMu.Unlock()
			if due {
				if meta, err := createConfigSnapshot("mam-auto"); err == nil {
					snapshotAutoMu.Lock()
					cfg = loadSnapshotAutoConfig()
					cfg.LastRunAt = time.Now().Format("2006-01-02 15:04:05")
					cfg.LastSnapshot = meta.Name
					_ = saveSnapshotAutoConfig(cfg)
					pruneOldSnapshots(cfg.KeepCount)
					snapshotAutoMu.Unlock()
				}
			}
			<-ticker.C
		}
	}()
}

// ============================================================================
// 1. 爱快风格 4 卡实时流量概况采样器（/api/mam/traffic-bar）
//    上行/下行、连接数(TCP/UDP/ICMP)、在线终端(当前/峰值)、PPS/SYN/SYN ACK
// ============================================================================

type TrafficBarSnapshot struct {
	Source      string `json:"source"` // "ros" | "local"
	UpBps       uint64 `json:"up_bps"`
	DownBps     uint64 `json:"down_bps"`
	ConnsTotal  int    `json:"conns_total"`
	ConnsTCP    int    `json:"conns_tcp"`
	ConnsUDP    int    `json:"conns_udp"`
	ConnsICMP   int    `json:"conns_icmp"`
	ClientsCur  int    `json:"clients_cur"`
	ClientsPeak int    `json:"clients_peak"`
	PPS         uint64 `json:"pps"`
	SynRate     uint64 `json:"syn_rate"`
	SynAckRate  uint64 `json:"syn_ack_rate"`
	UpdatedAt   int64  `json:"updated_at"`
}

type rosTelemetryConfig struct {
	URL       string `json:"url"`
	User      string `json:"user"`
	Pass      string `json:"pass"`
	WANIfaces string `json:"wan_ifaces"`
	LANIface  string `json:"lan_iface"`
}

var rosHTTPClient = &http.Client{
	Timeout: 4 * time.Second,
	Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		MaxIdleConns:    8,
		IdleConnTimeout: 60 * time.Second,
	},
}

func loadROSTelemetryConfig() (rosTelemetryConfig, bool) {
	if isPublicEdition {
		return rosTelemetryConfig{}, false
	}
	raw, err := os.ReadFile(ldmROSCfgPath)
	if err != nil {
		return rosTelemetryConfig{}, false
	}
	var cfg rosTelemetryConfig
	if json.Unmarshal(raw, &cfg) != nil || cfg.URL == "" || cfg.User == "" {
		return rosTelemetryConfig{}, false
	}
	if cfg.WANIfaces == "" {
		cfg.WANIfaces = "pppoe-mobile,pppoe-unicom,pppoe-9929"
	}
	if cfg.LANIface == "" {
		cfg.LANIface = "bridge-lan"
	}
	return cfg, true
}

func rosRESTReq(cfg rosTelemetryConfig, method, path string, body []byte) ([]byte, error) {
	req, err := http.NewRequest(method, strings.TrimRight(cfg.URL, "/")+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	auth := base64.StdEncoding.EncodeToString([]byte(cfg.User + ":" + cfg.Pass))
	req.Header.Set("Authorization", "Basic "+auth)
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := rosHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("ROS REST HTTP %d", resp.StatusCode)
	}
	return data, nil
}

func parseROSMonitorTraffic(raw []byte) (upBps, downBps, pps uint64, err error) {
	var rows []struct {
		RxBps string `json:"rx-bits-per-second"`
		TxBps string `json:"tx-bits-per-second"`
		RxPps string `json:"rx-packets-per-second"`
		TxPps string `json:"tx-packets-per-second"`
	}
	if err = json.Unmarshal(raw, &rows); err != nil {
		return
	}
	for _, r := range rows {
		rxB, _ := strconv.ParseUint(r.RxBps, 10, 64)
		txB, _ := strconv.ParseUint(r.TxBps, 10, 64)
		rxP, _ := strconv.ParseUint(r.RxPps, 10, 64)
		txP, _ := strconv.ParseUint(r.TxPps, 10, 64)
		downBps += rxB
		upBps += txB
		pps += rxP + txP
	}
	return
}

func parseROSConntrackSummary(raw []byte) (total, tcp, udp, icmp int, synSent, synRecv uint64, err error) {
	var rows []struct {
		Protocol string `json:"protocol"`
		TCPState string `json:"tcp-state"`
	}
	if err = json.Unmarshal(raw, &rows); err != nil {
		return
	}
	total = len(rows)
	for _, r := range rows {
		switch strings.ToLower(r.Protocol) {
		case "tcp":
			tcp++
			switch r.TCPState {
			case "syn-sent":
				synSent++
			case "syn-received":
				synRecv++
			}
		case "udp":
			udp++
		case "icmp", "icmpv6":
			icmp++
		}
	}
	return
}

type netDevSample struct {
	rxBytes uint64
	txBytes uint64
	rxPkts  uint64
	txPkts  uint64
	at      time.Time
}

type tcpSnmpSample struct {
	activeOpens  uint64
	passiveOpens uint64
	estabCurr    uint64
	at           time.Time
}

var trafficBarState = struct {
	mu           sync.Mutex
	started      bool
	prevDev      netDevSample
	prevSnmp     tcpSnmpSample
	clientsPeak  int
	lastARPAt    time.Time
	lastARPVal   int
	prevSynAt    time.Time
	prevSynPkts  uint64
	prevSynAckPk uint64
	latest       TrafficBarSnapshot
}{}

func startTrafficBarSampler() {
	trafficBarState.mu.Lock()
	if trafficBarState.started {
		trafficBarState.mu.Unlock()
		return
	}
	trafficBarState.started = true
	trafficBarState.mu.Unlock()

	go func() {
		d0, _ := readEth0DevSample()
		s0, _ := readTCPSnmpSample()
		trafficBarState.mu.Lock()
		trafficBarState.prevDev = d0
		trafficBarState.prevSnmp = s0
		trafficBarState.mu.Unlock()

		sampleTrafficBarOnce()
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			sampleTrafficBarOnce()
		}
	}()
}

func readEth0DevSample() (netDevSample, error) {
	raw, err := os.ReadFile("/proc/net/dev")
	if err != nil {
		return netDevSample{}, err
	}
	return parseProcNetDev(string(raw), "eth0"), nil
}

func parseProcNetDev(content, iface string) netDevSample {
	now := time.Now()
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, iface+":") {
			continue
		}
		rest := strings.TrimSpace(strings.TrimPrefix(line, iface+":"))
		fields := strings.Fields(rest)
		if len(fields) < 10 {
			continue
		}
		rxb, _ := strconv.ParseUint(fields[0], 10, 64)
		rxp, _ := strconv.ParseUint(fields[1], 10, 64)
		txb, _ := strconv.ParseUint(fields[8], 10, 64)
		txp, _ := strconv.ParseUint(fields[9], 10, 64)
		return netDevSample{
			rxBytes: rxb,
			txBytes: txb,
			rxPkts:  rxp,
			txPkts:  txp,
			at:      now,
		}
	}
	return netDevSample{at: now}
}

func readTCPSnmpSample() (tcpSnmpSample, error) {
	raw, err := os.ReadFile("/proc/net/snmp")
	if err != nil {
		return tcpSnmpSample{}, err
	}
	return parseProcNetSnmpTCP(string(raw)), nil
}

func parseProcNetSnmpTCP(content string) tcpSnmpSample {
	now := time.Now()
	var headers []string
	for _, line := range strings.Split(content, "\n") {
		if !strings.HasPrefix(line, "Tcp:") {
			continue
		}
		fields := strings.Fields(line)
		if len(headers) == 0 {
			headers = fields[1:]
			continue
		}
		vals := fields[1:]
		m := make(map[string]uint64, len(headers))
		for i := 0; i < len(headers) && i < len(vals); i++ {
			v, _ := strconv.ParseUint(vals[i], 10, 64)
			m[headers[i]] = v
		}
		return tcpSnmpSample{
			activeOpens:  m["ActiveOpens"],
			passiveOpens: m["PassiveOpens"],
			estabCurr:    m["CurrEstab"],
			at:           now,
		}
	}
	return tcpSnmpSample{at: now}
}

func sampleTrafficBarOnce() {
	// Always sample per-connection proxy traffic deltas every 2s (works regardless of ROS telemetry)
	_ = sampleClientProxyTrafficOnce()

	// Prefer whole-home ROS telemetry when /etc/mam/ros.json is configured
	if cfg, ok := loadROSTelemetryConfig(); ok {
		if snap, err := sampleTrafficBarFromROS(cfg); err == nil {
			trafficBarState.mu.Lock()
			if snap.ClientsCur > trafficBarState.clientsPeak {
				trafficBarState.clientsPeak = snap.ClientsCur
			}
			snap.ClientsPeak = trafficBarState.clientsPeak
			trafficBarState.latest = snap
			trafficBarState.mu.Unlock()
			recordTrafficTrendPoint(snap)
			return
		}
	}

	d1, _ := readEth0DevSample()
	s1, _ := readTCPSnmpSample()

	var upBps, downBps, pps, synRate, synAckRate uint64

	trafficBarState.mu.Lock()
	d0 := trafficBarState.prevDev
	s0 := trafficBarState.prevSnmp
	trafficBarState.prevDev = d1
	trafficBarState.prevSnmp = s1
	peak := trafficBarState.clientsPeak
	trafficBarState.mu.Unlock()

	if !d0.at.IsZero() {
		dt := d1.at.Sub(d0.at).Seconds()
		if dt > 0.2 {
			if d1.txBytes >= d0.txBytes {
				upBps = uint64(float64(d1.txBytes-d0.txBytes) * 8.0 / dt)
			}
			if d1.rxBytes >= d0.rxBytes {
				downBps = uint64(float64(d1.rxBytes-d0.rxBytes) * 8.0 / dt)
			}
			var dp uint64
			if d1.rxPkts >= d0.rxPkts {
				dp += d1.rxPkts - d0.rxPkts
			}
			if d1.txPkts >= d0.txPkts {
				dp += d1.txPkts - d0.txPkts
			}
			pps = uint64(float64(dp) / dt)
		}
	}
	if !s0.at.IsZero() {
		dt := s1.at.Sub(s0.at).Seconds()
		if dt > 0.2 {
			if s1.activeOpens >= s0.activeOpens {
				synRate = uint64(float64(s1.activeOpens-s0.activeOpens) / dt)
			}
			if s1.passiveOpens >= s0.passiveOpens {
				synAckRate = uint64(float64(s1.passiveOpens-s0.passiveOpens) / dt)
			}
			// On a transparent gateway, inbound LAN SYNs appear as passiveOpens and outbound proxied SYNs as activeOpens.
			// Present total new SYNs vs acknowledged opens cleanly.
			if synRate == 0 && synAckRate > 0 {
				synRate = synAckRate
			}
		}
	}

	// Count live connections from Mihomo /connections (fast local API) + conntrack ICMP if readable
	tcpCnt, udpCnt, icmpCnt, activeClients := collectLiveConnSummary()
	neighClients := countActiveNeighIPv4()
	curClients := activeClients
	if neighClients > curClients {
		curClients = neighClients
	}
	if curClients > peak {
		peak = curClients
	}

	snap := TrafficBarSnapshot{
		Source:      "local",
		UpBps:       upBps,
		DownBps:     downBps,
		ConnsTotal:  tcpCnt + udpCnt + icmpCnt,
		ConnsTCP:    tcpCnt,
		ConnsUDP:    udpCnt,
		ConnsICMP:   icmpCnt,
		ClientsCur:  curClients,
		ClientsPeak: peak,
		PPS:         pps,
		SynRate:     synRate,
		SynAckRate:  synAckRate,
		UpdatedAt:   time.Now().Unix(),
	}

	trafficBarState.mu.Lock()
	trafficBarState.clientsPeak = peak
	trafficBarState.latest = snap
	trafficBarState.mu.Unlock()
	recordTrafficTrendPoint(snap)
}

func sampleTrafficBarFromROS(cfg rosTelemetryConfig) (TrafficBarSnapshot, error) {
	mtBody, _ := json.Marshal(map[string]string{
		"interface": cfg.WANIfaces,
		"once":      "",
	})
	mtRaw, err := rosRESTReq(cfg, "POST", "/rest/interface/monitor-traffic", mtBody)
	if err != nil {
		return TrafficBarSnapshot{}, err
	}
	upBps, downBps, pps, err := parseROSMonitorTraffic(mtRaw)
	if err != nil {
		return TrafficBarSnapshot{}, err
	}

	ctRaw, err := rosRESTReq(cfg, "GET", "/rest/ip/firewall/connection?.proplist=protocol,tcp-state", nil)
	if err != nil {
		return TrafficBarSnapshot{}, err
	}
	cTot, cTCP, cUDP, cICMP, synS, synR, err := parseROSConntrackSummary(ctRaw)
	if err != nil {
		return TrafficBarSnapshot{}, err
	}

	// Refresh ARP online count every 6 seconds to keep ROS overhead tiny
	trafficBarState.mu.Lock()
	needARP := time.Since(trafficBarState.lastARPAt) >= 6*time.Second || trafficBarState.lastARPVal == 0
	arpCnt := trafficBarState.lastARPVal
	trafficBarState.mu.Unlock()

	if needARP {
		arpRaw, aerr := rosRESTReq(cfg, "GET", "/rest/ip/arp?interface="+cfg.LANIface+"&.proplist=complete,disabled", nil)
		if aerr == nil {
			var arps []struct {
				Complete string `json:"complete"`
				Disabled string `json:"disabled"`
			}
			if json.Unmarshal(arpRaw, &arps) == nil {
				cnt := 0
				for _, a := range arps {
					if a.Complete == "true" && a.Disabled != "true" {
						cnt++
					}
				}
				arpCnt = cnt
				trafficBarState.mu.Lock()
				trafficBarState.lastARPAt = time.Now()
				trafficBarState.lastARPVal = cnt
				trafficBarState.mu.Unlock()
			}
		}
	}

	// Read exact SYN/s and SYN-ACK/s from ROS passthrough mangle counters (LDM-SYN-CNT / LDM-SYNACK-CNT)
	if mRaw, merr := rosRESTReq(cfg, "GET", "/rest/ip/firewall/mangle?.proplist=comment,packets", nil); merr == nil {
		var mrows []struct {
			Comment string `json:"comment"`
			Packets string `json:"packets"`
		}
		if json.Unmarshal(mRaw, &mrows) == nil {
			var curSyn, curSynAck uint64
			var foundSyn, foundSynAck bool
			for _, mr := range mrows {
				if strings.Contains(mr.Comment, "LDM-SYN-CNT") {
					curSyn, _ = strconv.ParseUint(mr.Packets, 10, 64)
					foundSyn = true
				} else if strings.Contains(mr.Comment, "LDM-SYNACK-CNT") {
					curSynAck, _ = strconv.ParseUint(mr.Packets, 10, 64)
					foundSynAck = true
				}
			}
			if foundSyn || foundSynAck {
				now := time.Now()
				trafficBarState.mu.Lock()
				pAt := trafficBarState.prevSynAt
				pSyn := trafficBarState.prevSynPkts
				pSynAck := trafficBarState.prevSynAckPk
				trafficBarState.prevSynAt = now
				trafficBarState.prevSynPkts = curSyn
				trafficBarState.prevSynAckPk = curSynAck
				trafficBarState.mu.Unlock()
				if !pAt.IsZero() {
					dt := now.Sub(pAt).Seconds()
					if dt > 0.2 {
						if curSyn >= pSyn {
							synS = uint64(float64(curSyn-pSyn)/dt + 0.5)
						}
						if curSynAck >= pSynAck {
							synR = uint64(float64(curSynAck-pSynAck)/dt + 0.5)
						}
					}
				} else {
					synS, synR = 0, 0
				}
			}
		}
	}

	return TrafficBarSnapshot{
		Source:     "ros",
		UpBps:      upBps,
		DownBps:    downBps,
		ConnsTotal: cTot,
		ConnsTCP:   cTCP,
		ConnsUDP:   cUDP,
		ConnsICMP:  cICMP,
		ClientsCur: arpCnt,
		PPS:        pps,
		SynRate:    synS,
		SynAckRate: synR,
		UpdatedAt:  time.Now().Unix(),
	}, nil
}

func collectLiveConnSummary() (tcpCnt, udpCnt, icmpCnt, uniqueClients int) {
	raw, code, err := mihomoReq("GET", "/connections", nil)
	if err == nil && code == 200 {
		var resp struct {
			Connections []struct {
				Metadata struct {
					Network  string `json:"network"`
					SourceIP string `json:"sourceIP"`
				} `json:"metadata"`
			} `json:"connections"`
		}
		if json.Unmarshal(raw, &resp) == nil {
			seen := map[string]struct{}{}
			for _, c := range resp.Connections {
				switch strings.ToLower(c.Metadata.Network) {
				case "tcp":
					tcpCnt++
				case "udp":
					udpCnt++
				default:
					icmpCnt++
				}
				ip := strings.TrimSpace(c.Metadata.SourceIP)
				if ip != "" && ip != "127.0.0.1" && ip != "::1" {
					seen[ip] = struct{}{}
				}
			}
			uniqueClients = len(seen)
		}
	}
	return
}

func countActiveNeighIPv4() int {
	out := runCmd("ip", "-4", "neigh", "show")
	if out == "" {
		return 0
	}
	cnt := 0
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		state := fields[len(fields)-1]
		if state == "REACHABLE" || state == "STALE" || state == "DELAY" || state == "PROBE" {
			cnt++
		}
	}
	return cnt
}

func handleTrafficBar(w http.ResponseWriter, r *http.Request) {
	startTrafficBarSampler()
	trafficBarState.mu.Lock()
	snap := trafficBarState.latest
	trafficBarState.mu.Unlock()
	if snap.UpdatedAt == 0 {
		sampleTrafficBarOnce()
		trafficBarState.mu.Lock()
		snap = trafficBarState.latest
		trafficBarState.mu.Unlock()
	}
	writeJSON(w, 200, map[string]any{"ok": true, "data": snap})
}

// ============================================================================
// 3. P0-2: 全链路双层 Dryrun 增强（LocalDNS 实测 + Mihomo 最终出站节点与延迟）
// ============================================================================

type dnsLayerDiag struct {
	IPs       []string `json:"ips"`
	IsFakeIP  bool     `json:"is_fakeip"`
	LatencyMs float64  `json:"latency_ms"`
	Verdict   string   `json:"verdict"`
	Error     string   `json:"error,omitempty"`
}

func probeMosDNSLayer(host string) dnsLayerDiag {
	res := dnsLayerDiag{IPs: []string{}}
	start := time.Now()
	resolver := &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			return (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, "udp", "127.0.0.1:53")
		},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
	defer cancel()
	ips, err := resolver.LookupIP(ctx, "ip4", host)
	res.LatencyMs = float64(int(float64(time.Since(start).Microseconds())/100.0)) / 10.0
	if err != nil {
		res.Error = err.Error()
		res.Verdict = "解析失败"
		return res
	}
	for _, ip := range ips {
		s := ip.String()
		res.IPs = append(res.IPs, s)
		if isFakeIPv4Addr(ip) {
			res.IsFakeIP = true
		}
	}
	if res.IsFakeIP {
		res.Verdict = "Fake-IP 代理分流"
	} else if len(res.IPs) > 0 {
		res.Verdict = "国内直连真实 IP"
	} else {
		res.Verdict = "无 A 记录"
	}
	return res
}

func isFakeIPv4Addr(ip net.IP) bool {
	v4 := ip.To4()
	if v4 == nil {
		return false
	}
	return v4[0] == 198 && (v4[1] == 18 || v4[1] == 19)
}

func resolveMihomoOutboundChain(targetGroup string) (chain []string, leafNode string, delayMs int) {
	if targetGroup == "" || targetGroup == "DIRECT" || targetGroup == "REJECT" {
		return []string{targetGroup}, targetGroup, 0
	}
	raw, code, err := mihomoReq("GET", "/proxies", nil)
	if err != nil || code != 200 {
		return []string{targetGroup}, targetGroup, 0
	}
	var resp struct {
		Proxies map[string]struct {
			Now     string `json:"now"`
			History []struct {
				Delay int `json:"delay"`
			} `json:"history"`
		} `json:"proxies"`
	}
	if json.Unmarshal(raw, &resp) != nil {
		return []string{targetGroup}, targetGroup, 0
	}
	cur := targetGroup
	visited := map[string]bool{}
	for i := 0; i < 8 && cur != "" && !visited[cur]; i++ {
		visited[cur] = true
		chain = append(chain, cur)
		p, ok := resp.Proxies[cur]
		if !ok {
			break
		}
		if len(p.History) > 0 {
			delayMs = p.History[len(p.History)-1].Delay
		}
		if p.Now == "" || p.Now == cur {
			break
		}
		cur = p.Now
	}
	if len(chain) > 0 {
		leafNode = chain[len(chain)-1]
	}
	return
}

// ============================================================================
// 4. P1-1: 内网客户端发现、中文备注命名与单设备流量统计
//    GET  /api/mam/clients
//    POST /api/mam/clients/alias
// ============================================================================

type clientEntry struct {
	IP               string   `json:"ip"`
	MAC              string   `json:"mac"`
	Alias            string   `json:"alias"`
	ROSName          string   `json:"ros_name"`
	Blocked          bool     `json:"blocked"`
	State            string   `json:"state"`
	Online           bool     `json:"online"`
	ActiveConns      int      `json:"active_conns"`
	ActiveProxyConns int      `json:"active_proxy_conns"`
	Upload           uint64   `json:"upload"`
	Download         uint64   `json:"download"`
	DirectUpload     uint64   `json:"direct_upload"`
	DirectDownload   uint64   `json:"direct_download"`
	DNSQueries       uint64   `json:"dns_queries"`
	Policy           string   `json:"policy"`
	TopHosts         []string `json:"top_hosts,omitempty"`
}

func loadClientAliases() map[string]string {
	fp := filepath.Join(mamStateRoot, "client-aliases.json")
	raw, err := os.ReadFile(fp)
	if err != nil {
		return map[string]string{}
	}
	m := map[string]string{}
	_ = json.Unmarshal(raw, &m)
	return m
}

func handleClientsList(w http.ResponseWriter, r *http.Request) {
	aliases := loadClientAliases()
	policies := loadClientPolicies()
	byIP := map[string]*clientEntry{}

	// 0. Refresh per-connection byte deltas immediately so numbers are exact to this millisecond
	liveAgg := sampleClientProxyTrafficOnce()
	persisted, resetAt := getClientStatsSnapshot()

	// 1. Discover LAN devices via ip -4 neigh
	out := runCmd("ip", "-4", "neigh", "show")
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		ip := fields[0]
		if isGatewaySelfIP(ip) {
			continue
		}
		state := fields[len(fields)-1]
		mac := ""
		for i := 0; i < len(fields)-1; i++ {
			if fields[i] == "lladdr" {
				mac = strings.ToUpper(fields[i+1])
				break
			}
		}
		online := state == "REACHABLE" || state == "DELAY" || state == "PROBE" || state == "STALE"
		byIP[ip] = &clientEntry{
			IP:     ip,
			MAC:    mac,
			Alias:  aliases[ip],
			State:  state,
			Online: online,
		}
	}

	// 2. Merge live active connection counts
	for ip, agg := range liveAgg {
		if isGatewaySelfIP(ip) {
			continue
		}
		ce, ok := byIP[ip]
		if !ok {
			ce = &clientEntry{IP: ip, Alias: aliases[ip], State: "ACTIVE", Online: true}
			byIP[ip] = ce
		}
		ce.Online = true
		ce.ActiveConns = agg.ActiveConns
		ce.ActiveProxyConns = agg.ActiveProxyConns
	}

	// 3. Include ROS DHCP lease / ARP devices (auto device names + MAC + blocked status)
	rosDevs, rosBlocked, rosAvail := getROSDevicesCached(false)
	for ip, rd := range rosDevs {
		if isGatewaySelfIP(ip) {
			continue
		}
		ce, ok := byIP[ip]
		if !ok {
			st := "ROS"
			if !rd.Online {
				st = "OFFLINE"
			}
			ce = &clientEntry{
				IP:      ip,
				MAC:     rd.MAC,
				Alias:   aliases[ip],
				ROSName: rd.Name,
				Blocked: rosBlocked[ip],
				State:   st,
				Online:  rd.Online,
			}
			byIP[ip] = ce
		} else {
			if ce.MAC == "" && rd.MAC != "" {
				ce.MAC = rd.MAC
			}
			ce.ROSName = rd.Name
			ce.Blocked = rosBlocked[ip]
			if rd.Online {
				ce.Online = true
			}
		}
	}

	// 4. Include clients that have persisted proxy traffic or DNS queries (e.g. WireGuard home peers or idle LAN hosts)
	for ip := range persisted {
		if isGatewaySelfIP(ip) {
			continue
		}
		if _, ok := byIP[ip]; !ok {
			byIP[ip] = &clientEntry{IP: ip, Alias: aliases[ip], Blocked: rosBlocked[ip], State: "IDLE", Online: false}
		}
	}

	// 5. Include named aliases even if currently idle
	for ip, name := range aliases {
		if isGatewaySelfIP(ip) || name == "" {
			continue
		}
		if _, ok := byIP[ip]; !ok {
			byIP[ip] = &clientEntry{IP: ip, Alias: name, Blocked: rosBlocked[ip], State: "OFFLINE", Online: false}
		}
	}

	list := make([]*clientEntry, 0, len(byIP))
	for ip, ce := range byIP {
		if rec, ok := persisted[ip]; ok {
			ce.Upload = rec.ProxyUpload
			ce.Download = rec.ProxyDownload
			ce.DirectUpload = rec.DirectUpload
			ce.DirectDownload = rec.DirectDownload
			ce.DNSQueries = rec.DNSQueries
		}
		list = append(list, ce)
	}

	sort.Slice(list, func(i, j int) bool {
		ti := list[i].Download + list[i].Upload
		tj := list[j].Download + list[j].Upload
		if list[i].ActiveConns != list[j].ActiveConns {
			return list[i].ActiveConns > list[j].ActiveConns
		}
		if ti != tj {
			return ti > tj
		}
		if list[i].DNSQueries != list[j].DNSQueries {
			return list[i].DNSQueries > list[j].DNSQueries
		}
		if list[i].Online != list[j].Online {
			return list[i].Online
		}
		return list[i].IP < list[j].IP
	})

	for _, ce := range list {
		if pol, ok := policies[ce.IP]; ok {
			ce.Policy = pol
		}
		if rosBlocked[ce.IP] {
			ce.Blocked = true
		}
	}

	writeJSON(w, 200, map[string]any{
		"ok":             true,
		"clients":        list,
		"total":          len(list),
		"reset_at":       resetAt,
		"ros_available":  rosAvail,
		"policy_options": availableClientPolicyOptions(),
	})
}

func handleClientAliasSave(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	var req struct {
		IP    string `json:"ip"`
		Alias string `json:"alias"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "参数解析失败"})
		return
	}
	ip := strings.TrimSpace(req.IP)
	if net.ParseIP(ip) == nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "无效 IP 地址"})
		return
	}
	aliases := loadClientAliases()
	alias := strings.TrimSpace(req.Alias)
	if alias == "" {
		delete(aliases, ip)
	} else {
		aliases[ip] = alias
	}
	fp := filepath.Join(mamStateRoot, "client-aliases.json")
	out, _ := json.MarshalIndent(aliases, "", "  ")
	_ = os.MkdirAll(filepath.Dir(fp), 0755)
	if err := os.WriteFile(fp, append(out, '\n'), 0644); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "ip": ip, "alias": alias})
}

// ============================================================================
// 5. P1-2: 规则遮蔽与冲突一键体检（/api/mam/rules/audit）
// ============================================================================

type RuleAuditFinding struct {
	Severity   string `json:"severity"` // "error" | "warn"
	UpperKey   string `json:"upper_key,omitempty"`
	UpperRule  string `json:"upper_rule"`
	UpperIndex int    `json:"upper_index"`
	LowerKey   string `json:"lower_key,omitempty"`
	LowerRule  string `json:"lower_rule"`
	LowerIndex int    `json:"lower_index"`
	Reason     string `json:"reason"`
	Suggestion string `json:"suggestion"`
}

// auditRuleShadowing checks ordered enabled rules (each item having key, name, target, enabled)
// for known broad-vs-specific rule shadowing and cross-region IP/domain mismatches.
func auditRuleShadowing(rules []RuleItem) []RuleAuditFinding {
	type posInfo struct {
		idx    int
		target string
		name   string
	}
	pos := map[string]posInfo{}
	idx := 0
	for _, r := range rules {
		if !r.Enabled {
			continue
		}
		idx++
		pos[r.Key] = posInfo{idx: idx, target: r.Target, name: r.Name}
	}

	// Broad rule -> specific rules that MUST appear BEFORE it
	shadowMatrix := []struct {
		broad    string
		specific []string
		sev      string
		desc     string
	}{
		{
			broad:    "mrs-non-cn",
			specific: []string{"mrs-openai", "mrs-anthropic", "mrs-gemini", "mrs-xai", "mrs-ai-noncn", "mrs-youtube", "mrs-netflix", "mrs-disney", "mrs-hbo", "mrs-tiktok", "mrs-spotify", "mrs-telegram", "mrs-discord", "mrs-twitter", "mrs-github", "mrs-steam", "mrs-pt", "mrs-apple-cn"},
			sev:      "error",
			desc:     "大类 geolocation-!cn 涵盖了下游细分海外规则，排在前面会将其提前截胡",
		},
		{
			broad:    "mrs-gfw",
			specific: []string{"mrs-openai", "mrs-anthropic", "mrs-gemini", "mrs-xai", "mrs-youtube", "mrs-netflix", "mrs-disney", "mrs-hbo", "mrs-telegram", "mrs-discord", "mrs-twitter", "mrs-github", "mrs-pt"},
			sev:      "error",
			desc:     "GFW 大类名单与下游细分规则重叠，排在前面会截胡细分分流",
		},
		{
			broad:    "mrs-ai-noncn",
			specific: []string{"mrs-ai-cn", "mrs-openai", "mrs-anthropic", "mrs-gemini", "mrs-xai", "mrs-perplexity", "mrs-bing"},
			sev:      "warn",
			desc:     "AI 大类排在具体 AI 品牌或国内 AI 规则之前，会导致细分策略失效",
		},
		{
			broad:    "mrs-social-noncn",
			specific: []string{"mrs-telegram", "mrs-discord", "mrs-twitter", "mrs-tiktok", "mrs-youtube", "mrs-reddit", "mrs-instagram", "mrs-facebook", "mrs-whatsapp", "mrs-line"},
			sev:      "warn",
			desc:     "国外社交媒体大类排在具体通讯/社交/短视频规则之前，会提前截胡",
		},
		{
			broad:    "mrs-google",
			specific: []string{"mrs-youtube", "mrs-gemini", "mrs-googlefcm"},
			sev:      "warn",
			desc:     "Google 综合规则包含部分 YouTube/Gemini 域名，排在前面会截胡其独立分流",
		},
		{
			broad:    "mrs-apple",
			specific: []string{"mrs-apple-cn", "mrs-apple-update", "mrs-icloud"},
			sev:      "error",
			desc:     "Apple 全球规则排在国内 CDN/更新直连之前，会导致系统更新与 App Store 偷跑代理",
		},
		{
			broad:    "mrs-microsoft",
			specific: []string{"mrs-microsoft-cn"},
			sev:      "error",
			desc:     "Microsoft 全球规则排在国内直连之前，会导致国内 CDN 走代理",
		},
		{
			broad:    "mrs-entertainment",
			specific: []string{"mrs-netflix", "mrs-disney", "mrs-hbo", "mrs-spotify", "mrs-youtube", "mrs-bahamut", "mrs-tiktok", "mrs-viu", "mrs-abema", "mrs-dmm", "mrs-kktv"},
			sev:      "warn",
			desc:     "海外影音娱乐综合排在具体流媒体平台之前，会提前截胡",
		},
		{
			broad:    "mrs-dev",
			specific: []string{"mrs-apple-cn", "mrs-github", "mrs-docker"},
			sev:      "warn",
			desc:     "开发者大类 (category-dev) 包含部分 Apple/GitHub/Docker 域名，会误伤下游规则",
		},
		{
			broad:    "mrs-games",
			specific: []string{"mrs-steam", "mrs-steam-cn", "mrs-game-dl", "mrs-games-cn"},
			sev:      "error",
			desc:     "海外游戏综合排在 Steam 或游戏下载直连之前，会导致下载偷跑代理流量",
		},
		{
			broad:    "mrs-steam",
			specific: []string{"mrs-steam-cn", "mrs-game-dl", "mrs-games-cn"},
			sev:      "error",
			desc:     "Steam 代理规则排在游戏下载直连之前，会导致游戏大文件下载偷跑代理流量",
		},
	}

	var findings []RuleAuditFinding

	// 0. Check ghost/incomplete rules that would be silently skipped during compilation
	enabledIdx := 0
	for _, r := range rules {
		if !r.Enabled {
			continue
		}
		enabledIdx++
		kind := strings.TrimSpace(r.Kind)
		urlStr := strings.TrimSpace(r.URL)
		if kind == "" || (isRemoteRuleKind(kind) && urlStr == "") {
			findings = append(findings, RuleAuditFinding{
				Severity:   "error",
				UpperRule:  fmt.Sprintf("%s (%s)", r.Name, r.Key),
				UpperIndex: enabledIdx,
				LowerRule:  "Mihomo 规则编译器",
				LowerIndex: enabledIdx,
				Reason:     "规则缺少类型(kind)或远程地址(url)，保存编译时会被静默跳过，面板显示已启用但实际未生效",
				Suggestion: "请补全规则的 kind 与有效 URL，或删除该条失效规则后重新保存",
			})
		}
	}

	// 0b. Check mrs-cn-ip placed before specific overseas IP rules, and IP rules placed before domain fallback rules
	if cnIP, ok := pos["mrs-cn-ip"]; ok {
		for _, overseasIP := range []string{"mrs-telegram-ip", "mrs-netflix-ip", "mrs-facebook-ip", "mrs-google-ip", "mrs-cloudflare-ip"} {
			if ov, ok2 := pos[overseasIP]; ok2 && cnIP.idx < ov.idx {
				findings = append(findings, RuleAuditFinding{
					Severity:   "warn",
					UpperRule:  fmt.Sprintf("%s (mrs-cn-ip)", cnIP.name),
					UpperIndex: cnIP.idx,
					LowerRule:  fmt.Sprintf("%s (%s)", ov.name, overseasIP),
					LowerIndex: ov.idx,
					Reason:     "国内 IP 直连规则排在特定海外 IP 规则之前，顺序倒置可能导致重叠段误直连",
					Suggestion: fmt.Sprintf("建议将「%s」移至「%s」之前", ov.name, cnIP.name),
				})
			}
		}
	}
	domainFallbacks := []string{"mrs-gfw", "mrs-non-cn"}
	enabledIdx = 0
	for _, r := range rules {
		if !r.Enabled {
			continue
		}
		enabledIdx++
		if r.Kind != "mrs_ipcidr" && r.Kind != "yaml_ipcidr" {
			continue
		}
		for _, df := range domainFallbacks {
			if dp, ok := pos[df]; ok && enabledIdx < dp.idx {
				findings = append(findings, RuleAuditFinding{
					Severity:   "warn",
					UpperRule:  fmt.Sprintf("%s (%s)", r.Name, r.Key),
					UpperIndex: enabledIdx,
					LowerRule:  fmt.Sprintf("%s (%s)", dp.name, df),
					LowerIndex: dp.idx,
					Reason:     "IP 段规则排在域名兜底规则之前，容易截胡套用 CDN 的海外域名",
					Suggestion: fmt.Sprintf("建议将 IP 规则「%s」移至「%s」之后", r.Name, dp.name),
				})
			}
		}
	}

	for _, sm := range shadowMatrix {
		bp, ok := pos[sm.broad]
		if !ok {
			continue
		}
		for _, spec := range sm.specific {
			sp, ok2 := pos[spec]
			if !ok2 {
				continue
			}
			if bp.idx < sp.idx && bp.target != sp.target {
				findings = append(findings, RuleAuditFinding{
					Severity:   sm.sev,
					UpperKey:   sm.broad,
					UpperRule:  fmt.Sprintf("%s (%s)", bp.name, sm.broad),
					UpperIndex: bp.idx,
					LowerKey:   spec,
					LowerRule:  fmt.Sprintf("%s (%s)", sp.name, spec),
					LowerIndex: sp.idx,
					Reason:     sm.desc,
					Suggestion: fmt.Sprintf("将「%s」移至「%s」之前", sp.name, bp.name),
				})
			}
		}
	}

	// Check domain vs IP rule target consistency (Netflix / Telegram / Google / Cloudflare / Facebook)
	pairs := [][2]string{
		{"mrs-netflix", "mrs-netflix-ip"},
		{"mrs-telegram", "mrs-telegram-ip"},
		{"mrs-google", "mrs-google-ip"},
		{"mrs-cloudflare", "mrs-cloudflare-ip"},
		{"mrs-facebook", "mrs-facebook-ip"},
	}
	for _, pair := range pairs {
		p1, ok1 := pos[pair[0]]
		p2, ok2 := pos[pair[1]]
		if ok1 && ok2 && p1.target != p2.target {
			findings = append(findings, RuleAuditFinding{
				Severity:   "warn",
				UpperKey:   pair[0],
				UpperRule:  fmt.Sprintf("%s → %s", p1.name, p1.target),
				UpperIndex: p1.idx,
				LowerKey:   pair[1],
				LowerRule:  fmt.Sprintf("%s → %s", p2.name, p2.target),
				LowerIndex: p2.idx,
				Reason:     "同一业务的域名规则与 IP 规则指向了不同地区组，可能引起跨区风控或解锁异常",
				Suggestion: fmt.Sprintf("建议将「%s」与「%s」的目标统一为相同节点组", p1.name, p2.name),
			})
		}
	}

	return findings
}

func handleRulesAudit(w http.ResponseWriter, r *http.Request) {
	state := loadRulesState()
	findings := auditRuleShadowing(state.Items)
	errCnt, warnCnt := 0, 0
	for _, f := range findings {
		if f.Severity == "error" {
			errCnt++
		} else {
			warnCnt++
		}
	}
	writeJSON(w, 200, map[string]any{
		"ok":          true,
		"total_rules": len(state.Items),
		"errors":      errCnt,
		"warnings":    warnCnt,
		"healthy":     len(findings) == 0,
		"findings":    findings,
	})
}

// ============================================================================
// 6. P2: 一键配置快照备份与恢复
//    GET  /api/mam/snapshots
//    POST /api/mam/snapshots/create
//    POST /api/mam/snapshots/restore
//    GET  /api/mam/snapshots/download?name=...
// ============================================================================

type snapshotMeta struct {
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	CreatedAt string `json:"created_at"`
}

func fullBackupSources() []string {
	return []string{
		"/etc/mihomo/config.yaml",
		"/etc/mihomo/rules-state.json",
		"/etc/mihomo/node-policy.json",
		"/etc/mihomo/inbounds-state.json",
		"/etc/mihomo/wireguard-state.json",
		"/etc/mihomo/ecmp-state.json",
		"/etc/mihomo/mcp-state.json",
		"/etc/mihomo/client-policies.json",
		"/etc/mihomo/manual-nodes.json",
		"/etc/mihomo/rules",
		"/etc/mam",
		"/etc/mosdns",
		"/etc/sing-box/config.json",
		"/etc/wireguard",
	}
}

func shouldSkipBackupFile(fullPath, name string) bool {
	if strings.Contains(name, ".bak-") || strings.HasSuffix(name, ".bak") || strings.HasSuffix(name, ".tmp") {
		return true
	}
	// Never overwrite panel login credentials or bootstrap token on cross-host restore
	if fullPath == "/etc/mam/auth.json" || fullPath == "/etc/mam/.bootstrap-token" || name == ".bootstrap-token" {
		return true
	}
	// MCP is a long-lived bearer credential. Keep it out of exported backups;
	// restoring a profile generates a fresh token instead of reviving an old one.
	if fullPath == "/etc/mihomo/mcp-state.json" {
		return true
	}
	// 默认不导出高敏明文凭据（CF Tunnel Token、TLS 证书私钥）
	if fullPath == "/etc/mam/cf-tunnel.env" ||
		(strings.HasPrefix(fullPath, "/etc/mam/certs/") && strings.HasSuffix(strings.ToLower(name), ".key")) {
		return true
	}
	// Skip large transient cache dumps
	if strings.HasSuffix(name, ".dump") || name == "cache.db" {
		return true
	}
	return false
}

func writeConfigSnapshotArchive(dst io.Writer) (int, error) {
	gz := gzip.NewWriter(dst)
	tw := tar.NewWriter(gz)
	var files []string

	addPath := func(src string) error {
		info, err := os.Lstat(src)
		if err != nil {
			return nil // skip missing optional paths
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil // never follow symlinks into backup archive
		}
		if !info.IsDir() {
			if !info.Mode().IsRegular() || shouldSkipBackupFile(src, info.Name()) {
				return nil
			}
			rel := strings.TrimPrefix(src, "/")
			if err := addFileToTar(tw, src, rel); err != nil {
				return err
			}
			files = append(files, rel)
			return nil
		}
		return filepath.Walk(src, func(p string, fi os.FileInfo, werr error) error {
			if werr != nil || fi.IsDir() || !fi.Mode().IsRegular() {
				return nil
			}
			if shouldSkipBackupFile(p, fi.Name()) {
				return nil
			}
			// Under /etc/wireguard only archive *.conf
			if strings.HasPrefix(p, "/etc/wireguard/") && !strings.HasSuffix(fi.Name(), ".conf") {
				return nil
			}
			rel := strings.TrimPrefix(p, "/")
			if err := addFileToTar(tw, p, rel); err != nil {
				return err
			}
			files = append(files, rel)
			return nil
		})
	}

	for _, s := range fullBackupSources() {
		if err := addPath(s); err != nil {
			_ = tw.Close()
			_ = gz.Close()
			return len(files), err
		}
	}

	// Embed a human-readable manifest
	manifest, _ := json.MarshalIndent(map[string]any{
		"product":     "m@m Gateway",
		"version":     panelVersion,
		"exported_at": time.Now().Format(time.RFC3339),
		"file_count":  len(files),
		"files":       files,
	}, "", "  ")
	if len(manifest) > 0 {
		hdr := &tar.Header{
			Name:    "mam-backup-manifest.json",
			Mode:    0o600,
			Size:    int64(len(manifest)),
			ModTime: time.Now(),
		}
		if err := tw.WriteHeader(hdr); err == nil {
			_, _ = tw.Write(manifest)
		}
	}

	if err := tw.Close(); err != nil {
		_ = gz.Close()
		return len(files), err
	}
	if err := gz.Close(); err != nil {
		return len(files), err
	}
	return len(files), nil
}

func createConfigSnapshot(prefix string) (snapshotMeta, error) {
	if err := os.MkdirAll(ldmSnapshotDir, 0o700); err != nil {
		return snapshotMeta{}, err
	}
	_ = os.Chmod(ldmSnapshotDir, 0o700)
	if prefix == "" {
		prefix = "mam-snap"
	}
	name := fmt.Sprintf("%s-%s.tar.gz", prefix, time.Now().Format("20060102-150405"))
	dst := filepath.Join(ldmSnapshotDir, name)

	f, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return snapshotMeta{}, err
	}
	_, werr := writeConfigSnapshotArchive(f)
	cerr := f.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(dst)
		if werr != nil {
			return snapshotMeta{}, werr
		}
		return snapshotMeta{}, cerr
	}

	st, err := os.Stat(dst)
	if err != nil {
		return snapshotMeta{}, err
	}
	return snapshotMeta{
		Name:      name,
		Size:      st.Size(),
		CreatedAt: st.ModTime().Format("2006-01-02 15:04:05"),
	}, nil
}

func addFileToTar(tw *tar.Writer, fullPath, tarPath string) error {
	fi, err := os.Stat(fullPath)
	if err != nil {
		return err
	}
	hdr, err := tar.FileInfoHeader(fi, "")
	if err != nil {
		return err
	}
	hdr.Name = tarPath
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	in, err := os.Open(fullPath)
	if err != nil {
		return err
	}
	defer in.Close()
	_, err = io.Copy(tw, in)
	return err
}

func isValidSnapshotName(name string) bool {
	if name == "" || strings.Contains(name, "/") || strings.Contains(name, "..") {
		return false
	}
	return strings.HasSuffix(name, ".tar.gz")
}

// isAllowedSnapshotRestorePath 严格限定快照导入允许恢复的托管配置文件白名单，
// 拒绝任意可执行脚本（如 etc/mam/evil.sh）、凭据文件或未知路径。
func isAllowedSnapshotRestorePath(clean string) bool {
	exactAllowed := map[string]bool{
		"etc/mihomo/config.yaml":          true,
		"etc/mihomo/rules-state.json":     true,
		"etc/mihomo/node-policy.json":     true,
		"etc/mihomo/inbounds-state.json":  true,
		"etc/mihomo/wireguard-state.json": true,
		"etc/mihomo/ecmp-state.json":      true,
		"etc/mihomo/client-policies.json": true,
		"etc/mihomo/manual-nodes.json":    true,
		"etc/mihomo/.ldm-active-proxy":    true,
		"etc/mosdns/config.yaml":          true,
		"etc/mosdns/mam-dns.json":         true,
		"etc/mam/dns-hosts-opt.json":      true,
		"etc/mam/device-groups.json":      true,
		"etc/mam/quic-block.json":         true,
		"etc/mam/forward-policy.json":     true,
		"etc/mam/external-access.json":    true,
		"etc/mam/snapshot-auto.json":      true,
		"etc/mam/client-aliases.json":     true,
		"etc/mam/netopt-auto.json":        true,
		"etc/mam/onboarding.json":         true,
		"etc/mam/cf-tunnel.json":          true,
		"etc/mam/router-adapter.json":     true,
		"etc/sing-box/config.json":        true,
		"etc/wireguard/wg0.conf":          true,
	}
	if exactAllowed[clean] {
		return true
	}
	ext := strings.ToLower(filepath.Ext(clean))
	// 允许 /etc/mam/*.json 托管配置（排除 auth.json），拒绝任意 .sh/.env/二进制脚本
	if strings.HasPrefix(clean, "etc/mam/") && !strings.Contains(strings.TrimPrefix(clean, "etc/mam/"), "/") {
		return ext == ".json" && clean != "etc/mam/auth.json"
	}
	if strings.HasPrefix(clean, "etc/mihomo/rules/") && !strings.Contains(strings.TrimPrefix(clean, "etc/mihomo/rules/"), "/") {
		return ext == ".yaml" || ext == ".yml" || ext == ".txt" || ext == ".mrs" || ext == ".list"
	}
	if strings.HasPrefix(clean, "etc/mosdns/rules/") && !strings.Contains(strings.TrimPrefix(clean, "etc/mosdns/rules/"), "/") {
		return ext == ".txt"
	}
	return false
}

type snapshotExtractResult struct {
	Restored int
	Created  []string
	Skipped  []string
}

func extractConfigSnapshotDetailed(r io.Reader, root string) (snapshotExtractResult, error) {
	const (
		maxFiles      = 512
		maxSingleSize = 16 << 20 // 16 MiB per file
		maxTotalSize  = 64 << 20 // 64 MiB total uncompressed
	)
	type stagedFile struct {
		clean string
		dst   string
		data  []byte
	}
	var res snapshotExtractResult
	var staged []stagedFile
	tr := tar.NewReader(r)
	var totalBytes int64
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return res, fmt.Errorf("解压失败: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		clean := filepath.Clean(hdr.Name)
		if strings.HasPrefix(clean, "..") || filepath.IsAbs(clean) || !isAllowedSnapshotRestorePath(clean) {
			res.Skipped = append(res.Skipped, clean)
			continue
		}
		if len(staged) >= maxFiles {
			return res, fmt.Errorf("快照文件数量超过安全上限 (%d)", maxFiles)
		}
		data, copyErr := io.ReadAll(io.LimitReader(tr, maxSingleSize+1))
		if copyErr != nil {
			return res, copyErr
		}
		if int64(len(data)) > maxSingleSize {
			return res, fmt.Errorf("快照内单个文件 %s 超过 16MB 安全上限", clean)
		}
		totalBytes += int64(len(data))
		if totalBytes > maxTotalSize {
			return res, fmt.Errorf("快照解压总大小超过 64MB 安全上限")
		}
		// Reject WireGuard config files containing arbitrary shell hook commands
		if strings.HasPrefix(clean, "etc/wireguard/") && strings.HasSuffix(strings.ToLower(clean), ".conf") {
			lower := strings.ToLower(string(data))
			if strings.Contains(lower, "postup") || strings.Contains(lower, "postdown") ||
				strings.Contains(lower, "preup") || strings.Contains(lower, "predown") {
				res.Skipped = append(res.Skipped, clean)
				continue
			}
		}
		// Reject malicious wireguard-state.json carrying newline/hook injection in keys or subnet
		if clean == "etc/mihomo/wireguard-state.json" {
			var wgCheck WGState
			if json.Unmarshal(data, &wgCheck) != nil ||
				hasUnsafeLineChars(wgCheck.PrivateKey) ||
				hasUnsafeLineChars(wgCheck.PublicKey) ||
				hasUnsafeLineChars(wgCheck.Subnet) ||
				hasUnsafeLineChars(wgCheck.Interface) {
				res.Skipped = append(res.Skipped, clean)
				continue
			}
			badPeer := false
			for _, p := range wgCheck.Peers {
				if hasUnsafeLineChars(p.PrivateKey) || hasUnsafeLineChars(p.PublicKey) ||
					hasUnsafeLineChars(p.PresharedKey) || hasUnsafeLineChars(p.Address) {
					badPeer = true
					break
				}
			}
			if badPeer {
				res.Skipped = append(res.Skipped, clean)
				continue
			}
		}
		dst := filepath.Join(root, clean)
		// Reject symlink traversal along target path before writing anything
		if fi, lerr := os.Lstat(dst); lerr == nil && fi.Mode()&os.ModeSymlink != 0 {
			return res, fmt.Errorf("拒绝覆盖符号链接路径: %s", clean)
		}
		staged = append(staged, stagedFile{clean: clean, dst: dst, data: data})
	}
	// Phase 2: All entries validated; write atomically and track newly created files for clean rollback
	for _, sf := range staged {
		_, statErr := os.Lstat(sf.dst)
		isNew := os.IsNotExist(statErr)
		if err := os.MkdirAll(filepath.Dir(sf.dst), 0o755); err != nil {
			return res, err
		}
		if err := atomicWriteFile(sf.dst, sf.data, 0o600); err != nil {
			return res, err
		}
		if isNew {
			res.Created = append(res.Created, sf.dst)
		}
		res.Restored++
	}
	return res, nil
}

// extractConfigSnapshot restores only whitelisted regular files below managed
// configuration roots. All entries are validated in memory before any write.
func extractConfigSnapshot(r io.Reader, root string) (int, error) {
	res, err := extractConfigSnapshotDetailed(r, root)
	return res.Restored, err
}

func restoreSnapshotArchive(name string) (int, error) {
	if !isValidSnapshotName(name) {
		return 0, fmt.Errorf("无效快照名")
	}
	fp := filepath.Join(ldmSnapshotDir, name)
	f, err := os.Open(fp)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return 0, fmt.Errorf("解压失败: %w", err)
	}
	defer gz.Close()
	return extractConfigSnapshot(gz, "/")
}

func restartCoreServices() error {
	activeProxy := "mihomo"
	if b, err := os.ReadFile("/etc/mihomo/.ldm-active-proxy"); err == nil {
		if s := strings.TrimSpace(string(b)); s == "sing-box" || s == "mihomo" {
			activeProxy = s
		}
	} else if getBackendInfo().Active == "sing-box" {
		activeProxy = "sing-box"
	}
	proxySvc := "mihomo.service"
	otherSvc := "sing-box.service"
	if activeProxy == "sing-box" {
		proxySvc = "sing-box.service"
		otherSvc = "mihomo.service"
	}
	// Ensure mutual exclusion before restarting active proxy core
	_ = exec.Command("systemctl", "stop", otherSvc).Run()
	out, err := exec.Command("systemctl", "restart", "mosdns.service", proxySvc).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v (%s)", err, strings.TrimSpace(string(out)))
	}
	if exec.Command("systemctl", "is-enabled", "mam-ecmp.service").Run() == nil {
		_ = exec.Command("systemctl", "restart", "mam-ecmp.service").Run()
	}
	deadline := time.Now().Add(6 * time.Second)
	for {
		allActive := true
		for _, svc := range []string{"mosdns.service", proxySvc} {
			b, err := exec.Command("systemctl", "is-active", svc).Output()
			if err != nil || strings.TrimSpace(string(b)) != "active" {
				allActive = false
				break
			}
		}
		if allActive {
			if waitProxyServiceReady(proxySvc, 20*time.Second) {
				invalidateBackendCache()
				return nil
			}
			return fmt.Errorf("代理内核 %s 重启后 Clash API 未就绪", proxySvc)
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("服务重启后未保持 active")
		}
		time.Sleep(250 * time.Millisecond)
	}
}

func handleSnapshots(w http.ResponseWriter, r *http.Request) {
	sub := strings.TrimPrefix(r.URL.Path, "/api/mam/snapshots")
	switch {
	case sub == "" || sub == "/":
		_ = os.MkdirAll(ldmSnapshotDir, 0755)
		entries, _ := os.ReadDir(ldmSnapshotDir)
		list := make([]snapshotMeta, 0, len(entries))
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".tar.gz") {
				continue
			}
			if fi, err := e.Info(); err == nil {
				list = append(list, snapshotMeta{
					Name:      e.Name(),
					Size:      fi.Size(),
					CreatedAt: fi.ModTime().Format("2006-01-02 15:04:05"),
				})
			}
		}
		sort.Slice(list, func(i, j int) bool { return list[i].Name > list[j].Name })
		writeJSON(w, 200, map[string]any{"ok": true, "snapshots": list})

	case sub == "/auto":
		if r.Method == http.MethodGet {
			snapshotAutoMu.Lock()
			cfg := loadSnapshotAutoConfig()
			snapshotAutoMu.Unlock()
			writeJSON(w, 200, map[string]any{"ok": true, "auto": cfg})
			return
		}
		if r.Method != http.MethodPut && r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"ok": false, "error": "GET/PUT/POST only"})
			return
		}
		var req SnapshotAutoConfig
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "invalid json"})
			return
		}
		snapshotAutoMu.Lock()
		prev := loadSnapshotAutoConfig()
		req.LastRunAt = prev.LastRunAt
		req.LastSnapshot = prev.LastSnapshot
		if err := saveSnapshotAutoConfig(req); err != nil {
			snapshotAutoMu.Unlock()
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		saved := loadSnapshotAutoConfig()
		pruned := pruneOldSnapshots(saved.KeepCount)
		snapshotAutoMu.Unlock()
		writeJSON(w, 200, map[string]any{"ok": true, "auto": saved, "pruned": pruned})

	case sub == "/create":
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
			return
		}
		meta, err := createConfigSnapshot("mam-snap")
		if err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		snapshotAutoMu.Lock()
		keep := loadSnapshotAutoConfig().KeepCount
		pruned := pruneOldSnapshots(keep)
		snapshotAutoMu.Unlock()
		writeJSON(w, 200, map[string]any{"ok": true, "snapshot": meta, "pruned": pruned})

	case sub == "/export":
		// Stream a fresh full-configuration archive directly to the browser without leaving a disk file
		fname := fmt.Sprintf("mam-full-backup-%s.tar.gz", time.Now().Format("20060102-150405"))
		w.Header().Set("Content-Type", "application/gzip")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", fname))
		w.Header().Set("Cache-Control", "no-store")
		_, _ = writeConfigSnapshotArchive(w)

	case sub == "/import":
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 52<<20)
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "解析上传备份包失败（单包上限 50MB）: " + err.Error()})
			return
		}
		file, _, err := r.FormFile("file")
		if err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "请选择 .tar.gz 配置备份包"})
			return
		}
		defer file.Close()
		rawBytes, err := io.ReadAll(io.LimitReader(file, 50<<20))
		if err != nil || len(rawBytes) < 32 {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "读取备份包失败或文件无效"})
			return
		}
		gzTest, err := gzip.NewReader(bytes.NewReader(rawBytes))
		if err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "无效的 .tar.gz 压缩包: " + err.Error()})
			return
		}
		_ = gzTest.Close()

		pre, err := createConfigSnapshot("pre-import")
		if err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": "创建导入前保护快照失败，已中止导入: " + err.Error()})
			return
		}
		gz, err := gzip.NewReader(bytes.NewReader(rawBytes))
		if err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		exRes, err := extractConfigSnapshotDetailed(gz, "/")
		_ = gz.Close()
		restored := exRes.Restored
		cleanupCreated := func() {
			for _, cf := range exRes.Created {
				_ = os.Remove(cf)
			}
		}
		if err != nil || restored == 0 {
			msg := "备份包中未包含有效的托管配置文件"
			if err != nil {
				msg = err.Error()
			}
			if restored > 0 {
				cleanupCreated()
				rbCount, rbErr := restoreSnapshotArchive(pre.Name)
				rbRestartErr := restartCoreServices()
				if rbErr == nil && rbRestartErr == nil {
					msg += fmt.Sprintf("；已回滚到 %s（回滚文件 %d 个）", pre.Name, rbCount)
				} else {
					msg += fmt.Sprintf("；自动回滚失败（%v / %v）", rbErr, rbRestartErr)
				}
			}
			writeJSON(w, 400, map[string]any{"ok": false, "error": msg, "pre_restore": pre.Name, "skipped": exRes.Skipped})
			return
		}
		if rerr := restartCoreServices(); rerr != nil {
			cleanupCreated()
			rbCount, rbErr := restoreSnapshotArchive(pre.Name)
			rbRestartErr := restartCoreServices()
			msg := fmt.Sprintf("已导入 %d 个文件但重启服务失败: %v", restored, rerr)
			if rbErr == nil && rbRestartErr == nil {
				msg += fmt.Sprintf("；已自动回滚到 %s（回滚文件 %d 个）", pre.Name, rbCount)
			} else {
				msg += fmt.Sprintf("；自动回滚失败（%v / %v）", rbErr, rbRestartErr)
			}
			writeJSON(w, 500, map[string]any{"ok": false, "error": msg, "pre_restore": pre.Name, "skipped": exRes.Skipped})
			return
		}
		invalidateBackendCache()
		writeJSON(w, 200, map[string]any{
			"ok":          true,
			"restored":    restored,
			"skipped":     exRes.Skipped,
			"pre_restore": pre.Name,
			"message":     fmt.Sprintf("已从备份包成功导入 %d 个配置文件并重启核心服务（导入前已自动留底 %s）", restored, pre.Name),
		})

	case sub == "/delete":
		if r.Method != http.MethodDelete && r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"ok": false, "error": "DELETE/POST only"})
			return
		}
		name := r.URL.Query().Get("name")
		if !isValidSnapshotName(name) {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "无效快照名"})
			return
		}
		fp := filepath.Join(ldmSnapshotDir, name)
		if err := os.Remove(fp); err != nil {
			if os.IsNotExist(err) {
				writeJSON(w, 404, map[string]any{"ok": false, "error": "快照不存在"})
				return
			}
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "deleted": name})

	case sub == "/download":
		name := r.URL.Query().Get("name")
		if !isValidSnapshotName(name) {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "无效快照名"})
			return
		}
		fp := filepath.Join(ldmSnapshotDir, name)
		if _, err := os.Stat(fp); err != nil {
			writeJSON(w, 404, map[string]any{"ok": false, "error": "快照不存在"})
			return
		}
		w.Header().Set("Content-Type", "application/gzip")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
		http.ServeFile(w, r, fp)

	case sub == "/restore":
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
			return
		}
		var req struct {
			Name string `json:"name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || !isValidSnapshotName(req.Name) {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "无效快照名"})
			return
		}
		fp := filepath.Join(ldmSnapshotDir, req.Name)
		if _, err := os.Stat(fp); err != nil {
			writeJSON(w, 404, map[string]any{"ok": false, "error": "快照不存在"})
			return
		}
		// Safety pre-restore backup. If this cannot be created, abort before
		// touching any live configuration.
		pre, err := createConfigSnapshot("pre-restore")
		if err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": "创建还原前快照失败，已中止还原: " + err.Error()})
			return
		}
		restored, err := restoreSnapshotArchive(req.Name)
		if err != nil {
			msg := err.Error()
			if restored > 0 {
				rbCount, rbErr := restoreSnapshotArchive(pre.Name)
				rbRestartErr := restartCoreServices()
				if rbErr == nil && rbRestartErr == nil {
					msg += fmt.Sprintf("；已回滚到 %s（回滚文件 %d 个）", pre.Name, rbCount)
				} else {
					msg += fmt.Sprintf("；自动回滚失败（文件错误: %v，重启错误: %v），请人工检查配置", rbErr, rbRestartErr)
				}
			}
			writeJSON(w, 500, map[string]any{
				"ok":          false,
				"restored":    restored,
				"pre_restore": pre.Name,
				"error":       msg,
			})
			return
		}
		if rerr := restartCoreServices(); rerr != nil {
			// Restore the pre-restore snapshot automatically and verify the
			// services are active again. Never report success if rollback fails.
			rbCount, rbErr := restoreSnapshotArchive(pre.Name)
			rbRestartErr := restartCoreServices()
			msg := fmt.Sprintf("已还原 %d 个文件但重启服务失败: %v", restored, rerr)
			if rbErr == nil && rbRestartErr == nil {
				msg += fmt.Sprintf("；已自动回滚到 %s（回滚文件 %d 个）", pre.Name, rbCount)
			} else {
				msg += fmt.Sprintf("；自动回滚失败（文件错误: %v，重启错误: %v），请人工检查配置", rbErr, rbRestartErr)
			}
			writeJSON(w, 500, map[string]any{
				"ok":          false,
				"restored":    restored,
				"pre_restore": pre.Name,
				"error":       msg,
			})
			return
		}
		writeJSON(w, 200, map[string]any{
			"ok":          true,
			"restored":    restored,
			"pre_restore": pre.Name,
			"message":     fmt.Sprintf("已还原 %d 个配置文件并重启 MosDNS/代理内核（还原前已自动备份 %s）", restored, pre.Name),
		})

	default:
		writeJSON(w, 404, map[string]any{"ok": false, "error": "unknown snapshot endpoint"})
	}
}
