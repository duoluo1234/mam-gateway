package main

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	dnsQueryLogRingCap       = 1000
	dnsPendingMapCap         = 4096
	dnsPendingExpireAfter    = 5 * time.Second
	dnsRespDedupWindow       = 1500 * time.Millisecond
	dnsRespDedupMapCap       = 4096
)

var dnsQueryLogCfgPath = "/etc/mam/dns-querylog.json"

type dnsQueryLogConfig struct {
	Enabled bool `json:"enabled"`
}

// DNSQueryLogEntry represents one observed client DNS query/response pair.
type DNSQueryLogEntry struct {
	ID         uint64   `json:"id"`
	Timestamp  int64    `json:"ts"`         // Unix milliseconds
	ClientIP   string   `json:"client_ip"`
	Domain     string   `json:"domain"`
	QType      string   `json:"qtype"`
	RCode      string   `json:"rcode"`
	Answers    []string `json:"answers,omitempty"`     // e.g. ["foo.cdn.net. (CNAME)", "1.2.3.4 (A)"]
	AnswerText string   `json:"answer_text"`           // formatted summary or "-"
	ElapsedMs  float64  `json:"elapsed_ms"`            // -1 if query timestamp unavailable
	IsFakeIP   bool     `json:"is_fakeip,omitempty"`
}

type dnsPendingKey struct {
	clientIP   string
	clientPort uint16
	txID       uint16
}

type dnsRespDedupKey struct {
	clientIP   string
	clientPort uint16
	txID       uint16
	domain     string
	qtype      string
}

type dnsPendingVal struct {
	ts     time.Time
	domain string
	qtype  string
}

type dnsQueryLogHub struct {
	mu           sync.Mutex
	ring         []DNSQueryLogEntry
	head         int // next write index
	count        int
	nextID       uint64
	pending      map[dnsPendingKey]dnsPendingVal
	recentResp   map[dnsRespDedupKey]time.Time // dedup bridge/VLAN/multi-iface duplicate response packets
	lastSweepAt  time.Time
	enabled      atomic.Bool
	cfgLoaded    bool
	snifferState string // "running" | "paused" | "failed" | "unsupported" | "init"
	snifferError string
}

var globalDNSQueryLog = newDNSQueryLogHub()

func newDNSQueryLogHub() *dnsQueryLogHub {
	h := &dnsQueryLogHub{
		ring:         make([]DNSQueryLogEntry, dnsQueryLogRingCap),
		pending:      make(map[dnsPendingKey]dnsPendingVal, 256),
		recentResp:   make(map[dnsRespDedupKey]time.Time, 256),
		snifferState: "init",
	}
	h.enabled.Store(true)
	return h
}

func (h *dnsQueryLogHub) ensureConfigLoaded() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.cfgLoaded {
		return
	}
	h.cfgLoaded = true
	data, err := os.ReadFile(dnsQueryLogCfgPath)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("[dns-querylog] 读取配置失败，按 fail-closed 暂停抓包: %v", err)
			h.enabled.Store(false)
		}
		return
	}
	var cfg dnsQueryLogConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		log.Printf("[dns-querylog] 配置文件损坏，按 fail-closed 暂停抓包: %v", err)
		h.enabled.Store(false)
		return
	}
	h.enabled.Store(cfg.Enabled)
}

func (h *dnsQueryLogHub) setEnabled(en bool) error {
	raw, err := json.MarshalIndent(dnsQueryLogConfig{Enabled: en}, "", "  ")
	if err != nil {
		return err
	}

	h.mu.Lock()
	path := dnsQueryLogCfgPath
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		h.mu.Unlock()
		return err
	}
	// Persist to disk FIRST; only update in-memory state if disk write succeeds
	if err := atomicWriteFile(path, raw, 0600); err != nil {
		h.mu.Unlock()
		return err
	}
	h.cfgLoaded = true
	h.enabled.Store(en)
	if !en {
		h.pending = make(map[dnsPendingKey]dnsPendingVal, 64)
		h.recentResp = make(map[dnsRespDedupKey]time.Time, 64)
	}
	h.mu.Unlock()

	notifyDNSSnifferPowerState()
	return nil
}

func isDNSQueryLogEnabled() bool {
	globalDNSQueryLog.ensureConfigLoaded()
	return globalDNSQueryLog.enabled.Load()
}

func (h *dnsQueryLogHub) setSnifferStatus(state, errMsg string) {
	h.mu.Lock()
	h.snifferState = state
	h.snifferError = errMsg
	h.mu.Unlock()
}

func setDNSQueryLogSnifferStatus(state, errMsg string) {
	globalDNSQueryLog.setSnifferStatus(state, errMsg)
}

// parsedDNSPacket holds decoded fields from a raw UDP DNS message.
type parsedDNSPacket struct {
	TxID     uint16
	IsResp   bool
	RCode    uint8
	Domain   string
	QType    uint16
	Answers  []string
	IsFakeIP bool
}

func dnsTypeName(t uint16) string {
	switch t {
	case 1:
		return "A"
	case 2:
		return "NS"
	case 5:
		return "CNAME"
	case 6:
		return "SOA"
	case 12:
		return "PTR"
	case 15:
		return "MX"
	case 16:
		return "TXT"
	case 28:
		return "AAAA"
	case 33:
		return "SRV"
	case 64:
		return "SVCB"
	case 65:
		return "HTTPS"
	case 255:
		return "ANY"
	default:
		return fmt.Sprintf("TYPE%d", t)
	}
}

func dnsRCodeName(rc uint8) string {
	switch rc {
	case 0:
		return "NOERROR"
	case 1:
		return "FORMERR"
	case 2:
		return "SERVFAIL"
	case 3:
		return "NXDOMAIN"
	case 4:
		return "NOTIMP"
	case 5:
		return "REFUSED"
	default:
		return fmt.Sprintf("RCODE%d", rc)
	}
}

// decodeDNSName decodes an RFC 1035 domain name with compression pointer loop protection.
func decodeDNSName(msg []byte, offset int) (string, int, bool) {
	if offset < 0 || offset >= len(msg) {
		return "", 0, false
	}
	var labels []string
	cur := offset
	nextOffset := -1
	jumped := false
	for steps := 0; steps < 64; steps++ {
		if cur >= len(msg) {
			return "", 0, false
		}
		l := int(msg[cur])
		if l == 0 {
			if !jumped {
				nextOffset = cur + 1
			}
			break
		}
		if (l & 0xc0) == 0xc0 {
			if cur+1 >= len(msg) {
				return "", 0, false
			}
			ptr := int(binary.BigEndian.Uint16(msg[cur:cur+2]) & 0x3fff)
			if ptr >= len(msg) {
				return "", 0, false
			}
			if !jumped {
				nextOffset = cur + 2
				jumped = true
			}
			cur = ptr
			continue
		}
		if (l & 0xc0) != 0 {
			return "", 0, false
		}
		cur++
		if cur+l > len(msg) {
			return "", 0, false
		}
		labels = append(labels, string(msg[cur:cur+l]))
		cur += l
	}
	if nextOffset < 0 {
		return "", 0, false
	}
	if len(labels) == 0 {
		return ".", nextOffset, true
	}
	return strings.Join(labels, "."), nextOffset, true
}

func isFakeIPv4Bytes(b []byte) bool {
	// 198.18.0.0/15 (RFC 2544, standard Clash/Mihomo/sing-box Fake-IP range)
	return len(b) == 4 && b[0] == 198 && (b[1] == 18 || b[1] == 19)
}

func isFakeIPv6Bytes(b []byte) bool {
	// fc00::/7 or fdfe::/16 commonly used for IPv6 Fake-IP
	return len(b) == 16 && b[0] == 0xfc && b[1] == 0x00 && b[2] == 0x00 && b[3] == 0x00
}

// parseDNSMessage parses a raw DNS wire payload (UDP payload, without 2-byte TCP length prefix).
func parseDNSMessage(msg []byte) (parsedDNSPacket, bool) {
	var out parsedDNSPacket
	if len(msg) < 12 {
		return out, false
	}
	out.TxID = binary.BigEndian.Uint16(msg[0:2])
	flags := binary.BigEndian.Uint16(msg[2:4])
	out.IsResp = (flags & 0x8000) != 0
	out.RCode = uint8(flags & 0x000f)
	qdCount := int(binary.BigEndian.Uint16(msg[4:6]))
	anCount := int(binary.BigEndian.Uint16(msg[6:8]))

	off := 12
	for i := 0; i < qdCount; i++ {
		name, nextOff, ok := decodeDNSName(msg, off)
		if !ok || nextOff+4 > len(msg) {
			return out, false
		}
		qtype := binary.BigEndian.Uint16(msg[nextOff : nextOff+2])
		if i == 0 {
			out.Domain = strings.TrimSuffix(strings.ToLower(name), ".")
			out.QType = qtype
		}
		off = nextOff + 4
	}

	if !out.IsResp || anCount == 0 {
		return out, true
	}

	if anCount > 32 {
		anCount = 32
	}
	for i := 0; i < anCount && off < len(msg); i++ {
		_, nextOff, ok := decodeDNSName(msg, off)
		if !ok || nextOff+10 > len(msg) {
			break
		}
		rtype := binary.BigEndian.Uint16(msg[nextOff : nextOff+2])
		rdlen := int(binary.BigEndian.Uint16(msg[nextOff+8 : nextOff+10]))
		rdataOff := nextOff + 10
		if rdataOff+rdlen > len(msg) {
			break
		}
		rdata := msg[rdataOff : rdataOff+rdlen]
		switch rtype {
		case 1: // A
			if rdlen == 4 {
				if isFakeIPv4Bytes(rdata) {
					out.IsFakeIP = true
				}
				out.Answers = append(out.Answers, net.IPv4(rdata[0], rdata[1], rdata[2], rdata[3]).String()+" (A)")
			}
		case 28: // AAAA
			if rdlen == 16 {
				if isFakeIPv6Bytes(rdata) {
					out.IsFakeIP = true
				}
				ip := make(net.IP, 16)
				copy(ip, rdata)
				out.Answers = append(out.Answers, ip.String()+" (AAAA)")
			}
		case 5: // CNAME
			if target, _, ok := decodeDNSName(msg, rdataOff); ok && target != "" {
				out.Answers = append(out.Answers, strings.TrimSuffix(target, ".")+". (CNAME)")
			}
		case 12: // PTR
			if target, _, ok := decodeDNSName(msg, rdataOff); ok && target != "" {
				out.Answers = append(out.Answers, strings.TrimSuffix(target, ".")+". (PTR)")
			}
		case 2: // NS
			if target, _, ok := decodeDNSName(msg, rdataOff); ok && target != "" {
				out.Answers = append(out.Answers, strings.TrimSuffix(target, ".")+". (NS)")
			}
		case 15: // MX
			if rdlen > 2 {
				if target, _, ok := decodeDNSName(msg, rdataOff+2); ok && target != "" {
					out.Answers = append(out.Answers, strings.TrimSuffix(target, ".")+". (MX)")
				}
			}
		case 16: // TXT
			if rdlen > 1 {
				tlen := int(rdata[0])
				if tlen > 0 && 1+tlen <= rdlen {
					s := string(rdata[1 : 1+tlen])
					if len(s) > 64 {
						s = s[:64] + "..."
					}
					out.Answers = append(out.Answers, s+" (TXT)")
				}
			}
		case 64, 65: // SVCB / HTTPS
			if rdlen > 2 {
				if target, _, ok := decodeDNSName(msg, rdataOff+2); ok && target != "" {
					out.Answers = append(out.Answers, target+" ("+dnsTypeName(rtype)+")")
				}
			}
		}
		off = rdataOff + rdlen
	}
	return out, true
}

// recordQuery records an incoming DNS query and returns true only when it is a new (non-duplicate)
// query while capture is enabled, allowing callers to deduplicate bridge/VLAN client counters too.
func (h *dnsQueryLogHub) recordQuery(clientIP string, clientPort uint16, payload []byte, now time.Time) bool {
	if !h.enabled.Load() {
		return false
	}
	pkt, ok := parseDNSMessage(payload)
	if !ok || pkt.IsResp || pkt.Domain == "" {
		return false
	}
	key := dnsPendingKey{clientIP: clientIP, clientPort: clientPort, txID: pkt.TxID}
	val := dnsPendingVal{ts: now, domain: pkt.Domain, qtype: dnsTypeName(pkt.QType)}

	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.pending) >= dnsPendingMapCap || now.Sub(h.lastSweepAt) > 10*time.Second {
		for k, v := range h.pending {
			if now.Sub(v.ts) > dnsPendingExpireAfter {
				delete(h.pending, k)
			}
		}
		for k, ts := range h.recentResp {
			if now.Sub(ts) > dnsRespDedupWindow {
				delete(h.recentResp, k)
			}
		}
		// Hard cap safety if under flood
		if len(h.pending) >= dnsPendingMapCap {
			h.pending = make(map[dnsPendingKey]dnsPendingVal, 256)
		}
		if len(h.recentResp) >= dnsRespDedupMapCap {
			h.recentResp = make(map[dnsRespDedupKey]time.Time, 256)
		}
		h.lastSweepAt = now
	}
	// Keep the earliest arrival timestamp when the same packet traverses bridge + physical NIC
	if prev, exists := h.pending[key]; exists && prev.domain == val.domain && prev.qtype == val.qtype && now.Sub(prev.ts) < dnsRespDedupWindow {
		return false
	}
	h.pending[key] = val
	return true
}

func (h *dnsQueryLogHub) recordResponse(clientIP string, clientPort uint16, payload []byte, now time.Time) {
	if !h.enabled.Load() {
		return
	}
	pkt, ok := parseDNSMessage(payload)
	if !ok || !pkt.IsResp {
		return
	}
	key := dnsPendingKey{clientIP: clientIP, clientPort: clientPort, txID: pkt.TxID}

	h.mu.Lock()
	defer h.mu.Unlock()

	elapsedMs := -1.0
	domain := pkt.Domain
	qtype := dnsTypeName(pkt.QType)
	if pv, found := h.pending[key]; found {
		if domain == "" {
			domain = pv.domain
		}
		if pkt.QType == 0 && pv.qtype != "" {
			qtype = pv.qtype
		}
		if pv.domain == domain {
			delete(h.pending, key)
			us := now.Sub(pv.ts).Microseconds()
			if us < 0 {
				us = 0
			}
			elapsedMs = math.Round(float64(us)/10.0) / 100.0 // 0.01 ms precision
		}
	}
	if domain == "" {
		return
	}

	// Deduplicate identical response packets seen across bridge/VLAN/veth interfaces within 1.5s
	dedupKey := dnsRespDedupKey{
		clientIP:   clientIP,
		clientPort: clientPort,
		txID:       pkt.TxID,
		domain:     domain,
		qtype:      qtype,
	}
	if h.recentResp == nil {
		h.recentResp = make(map[dnsRespDedupKey]time.Time, 256)
	}
	if prevTS, dup := h.recentResp[dedupKey]; dup && now.Sub(prevTS) < dnsRespDedupWindow {
		return
	}
	h.recentResp[dedupKey] = now

	ansText := "-"
	if len(pkt.Answers) > 0 {
		ansText = strings.Join(pkt.Answers, ", ")
	}
	h.nextID++
	entry := DNSQueryLogEntry{
		ID:         h.nextID,
		Timestamp:  now.UnixMilli(),
		ClientIP:   clientIP,
		Domain:     domain,
		QType:      qtype,
		RCode:      dnsRCodeName(pkt.RCode),
		Answers:    pkt.Answers,
		AnswerText: ansText,
		ElapsedMs:  elapsedMs,
		IsFakeIP:   pkt.IsFakeIP,
	}
	h.ring[h.head] = entry
	h.head = (h.head + 1) % len(h.ring)
	if h.count < len(h.ring) {
		h.count++
	}
}

func (h *dnsQueryLogHub) snapshot(limit int, qFilter, clientFilter, statusFilter, qtypeFilter string) ([]DNSQueryLogEntry, int, float64, int) {
	if limit <= 0 || limit > dnsQueryLogRingCap {
		limit = 200
	}
	qf := strings.ToLower(strings.TrimSpace(qFilter))
	cf := strings.ToLower(strings.TrimSpace(clientFilter))
	sf := strings.ToLower(strings.TrimSpace(statusFilter))
	tf := strings.ToUpper(strings.TrimSpace(qtypeFilter))

	h.mu.Lock()
	total := h.count
	raw := make([]DNSQueryLogEntry, 0, total)
	for i := 0; i < total; i++ {
		idx := (h.head - 1 - i + len(h.ring)) % len(h.ring)
		raw = append(raw, h.ring[idx])
	}
	h.mu.Unlock()

	var sumMs float64
	var cntMs int
	var subMsCnt int
	out := make([]DNSQueryLogEntry, 0, limit)
	for _, e := range raw {
		if e.ElapsedMs >= 0 {
			sumMs += e.ElapsedMs
			cntMs++
			if e.ElapsedMs < 1.0 {
				subMsCnt++
			}
		}
		if cf != "" && !strings.Contains(strings.ToLower(e.ClientIP), cf) {
			continue
		}
		if tf != "" {
			if tf == "OTHER" {
				if e.QType == "A" || e.QType == "AAAA" || e.QType == "HTTPS" || e.QType == "SVCB" {
					continue
				}
			} else if strings.ToUpper(e.QType) != tf {
				continue
			}
		}
		if sf == "fakeip" && !e.IsFakeIP {
			continue
		} else if sf == "error" && e.RCode == "NOERROR" {
			continue
		} else if sf == "ok" && e.RCode != "NOERROR" {
			continue
		}
		if qf != "" {
			if !strings.Contains(strings.ToLower(e.Domain), qf) &&
				!strings.Contains(strings.ToLower(e.AnswerText), qf) &&
				!strings.Contains(strings.ToLower(e.ClientIP), qf) &&
				!strings.Contains(strings.ToLower(e.QType), qf) {
				continue
			}
		}
		if len(out) < limit {
			out = append(out, e)
		}
	}
	avgMs := 0.0
	if cntMs > 0 {
		avgMs = math.Round((sumMs/float64(cntMs))*100.0) / 100.0
	}
	return out, total, avgMs, subMsCnt
}

func (h *dnsQueryLogHub) clear() {
	h.mu.Lock()
	h.head = 0
	h.count = 0
	h.pending = make(map[dnsPendingKey]dnsPendingVal, 256)
	h.recentResp = make(map[dnsRespDedupKey]time.Time, 256)
	h.mu.Unlock()
}

func recordDNSQueryPacket(clientIP string, clientPort uint16, payload []byte) bool {
	globalDNSQueryLog.ensureConfigLoaded()
	return globalDNSQueryLog.recordQuery(clientIP, clientPort, payload, time.Now())
}

func recordDNSResponsePacket(clientIP string, clientPort uint16, payload []byte) {
	globalDNSQueryLog.ensureConfigLoaded()
	globalDNSQueryLog.recordResponse(clientIP, clientPort, payload, time.Now())
}

func handleDNSQueryLogAPI(w http.ResponseWriter, r *http.Request) {
	globalDNSQueryLog.ensureConfigLoaded()
	if r.Method == http.MethodDelete {
		globalDNSQueryLog.clear()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "已清空实时查询明细"})
		return
	}
	if r.Method == http.MethodPost {
		var body struct {
			Action  string `json:"action"`
			Enabled *bool  `json:"enabled"`
		}
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body)
		switch body.Action {
		case "clear":
			globalDNSQueryLog.clear()
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "已清空实时查询明细"})
			return
		case "toggle":
			if body.Enabled == nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "missing enabled field"})
				return
			}
			if err := globalDNSQueryLog.setEnabled(*body.Enabled); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
			msg := "已开启实时查询明细抓包"
			if !*body.Enabled {
				msg = "已暂停实时查询明细抓包"
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "enabled": *body.Enabled, "message": msg})
			return
		default:
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "unsupported action"})
			return
		}
	}
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	limit := 200
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= dnsQueryLogRingCap {
			limit = n
		}
	}
	q := r.URL.Query().Get("q")
	client := r.URL.Query().Get("client")
	status := r.URL.Query().Get("status")
	qtype := r.URL.Query().Get("qtype")
	entries, total, avgMs, subMs := globalDNSQueryLog.snapshot(limit, q, client, status, qtype)
	globalDNSQueryLog.mu.Lock()
	snState := globalDNSQueryLog.snifferState
	snErr := globalDNSQueryLog.snifferError
	globalDNSQueryLog.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"entries":       entries,
		"total":         total,
		"avg_ms":        avgMs,
		"sub_ms_count":  subMs,
		"ring_capacity": dnsQueryLogRingCap,
		"enabled":       globalDNSQueryLog.enabled.Load(),
		"sniffer_state": snState,
		"sniffer_error": snErr,
	})
}
