package main

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func buildTestDNSQuery(txID uint16, qname string, qtype uint16) []byte {
	buf := make([]byte, 12)
	binary.BigEndian.PutUint16(buf[0:2], txID)
	binary.BigEndian.PutUint16(buf[2:4], 0x0100) // standard query, RD=1
	binary.BigEndian.PutUint16(buf[4:6], 1)      // QDCOUNT=1
	buf = appendDNSNameWire(buf, qname)
	buf = binary.BigEndian.AppendUint16(buf, qtype)
	buf = binary.BigEndian.AppendUint16(buf, 1) // IN
	return buf
}

func appendDNSNameWire(dst []byte, name string) []byte {
	cur := 0
	for cur < len(name) {
		end := cur
		for end < len(name) && name[end] != '.' {
			end++
		}
		if end > cur {
			dst = append(dst, byte(end-cur))
			dst = append(dst, name[cur:end]...)
		}
		cur = end + 1
	}
	return append(dst, 0)
}

func buildTestDNSResponseWithCNAMEAndA(txID uint16, qname, cname string, ip [4]byte) []byte {
	buf := make([]byte, 12)
	binary.BigEndian.PutUint16(buf[0:2], txID)
	binary.BigEndian.PutUint16(buf[2:4], 0x8180) // QR=1, RD=1, RA=1, NOERROR
	binary.BigEndian.PutUint16(buf[4:6], 1)      // QDCOUNT=1
	binary.BigEndian.PutUint16(buf[6:8], 2)      // ANCOUNT=2
	buf = appendDNSNameWire(buf, qname)
	buf = binary.BigEndian.AppendUint16(buf, 1) // QTYPE=A
	buf = binary.BigEndian.AppendUint16(buf, 1) // QCLASS=IN

	// Answer 1: pointer to qname (offset 12) -> CNAME
	cnameWire := appendDNSNameWire(nil, cname)
	buf = append(buf, 0xc0, 0x0c)
	buf = binary.BigEndian.AppendUint16(buf, 5) // CNAME
	buf = binary.BigEndian.AppendUint16(buf, 1) // IN
	buf = binary.BigEndian.AppendUint32(buf, 60)
	buf = binary.BigEndian.AppendUint16(buf, uint16(len(cnameWire)))
	cnameStart := len(buf)
	buf = append(buf, cnameWire...)

	// Answer 2: pointer to cname -> A
	buf = append(buf, 0xc0|byte(cnameStart>>8), byte(cnameStart&0xff))
	buf = binary.BigEndian.AppendUint16(buf, 1) // A
	buf = binary.BigEndian.AppendUint16(buf, 1) // IN
	buf = binary.BigEndian.AppendUint32(buf, 60)
	buf = binary.BigEndian.AppendUint16(buf, 4)
	buf = append(buf, ip[:]...)
	return buf
}

func TestDNSQueryLogPairAndFormat(t *testing.T) {
	hub := newDNSQueryLogHub()
	t0 := time.Date(2027, 1, 1, 3, 0, 0, 0, time.UTC)
	q := buildTestDNSQuery(0x1234, "time.apple.com", 1)
	r := buildTestDNSResponseWithCNAMEAndA(0x1234, "time.apple.com", "time.g.aaplimg.com", [4]byte{17, 253, 114, 35})

	hub.recordQuery("192.168.0.58", 54321, q, t0)
	hub.recordResponse("192.168.0.58", 54321, r, t0.Add(60*time.Microsecond))

	entries, total, avgMs, subMs := hub.snapshot(10, "", "", "", "")
	if total != 1 || len(entries) != 1 {
		t.Fatalf("expected 1 entry, got total=%d len=%d", total, len(entries))
	}
	e := entries[0]
	if e.Domain != "time.apple.com" || e.QType != "A" || e.RCode != "NOERROR" {
		t.Fatalf("unexpected header fields: %+v", e)
	}
	wantAns := "time.g.aaplimg.com. (CNAME), 17.253.114.35 (A)"
	if e.AnswerText != wantAns {
		t.Fatalf("AnswerText = %q, want %q", e.AnswerText, wantAns)
	}
	if e.ElapsedMs != 0.06 || avgMs != 0.06 || subMs != 1 {
		t.Fatalf("unexpected latency: elapsed=%.2f avg=%.2f subMs=%d", e.ElapsedMs, avgMs, subMs)
	}
	if e.IsFakeIP {
		t.Fatal("17.253.114.35 must not be marked FakeIP")
	}

	// Fake-IP detection test
	q2 := buildTestDNSQuery(0x5678, "www.google.com", 1)
	r2 := buildTestDNSResponseWithCNAMEAndA(0x5678, "www.google.com", "google.com", [4]byte{198, 18, 0, 42})
	hub.recordQuery("192.168.0.58", 54322, q2, t0.Add(time.Second))
	hub.recordResponse("192.168.0.58", 54322, r2, t0.Add(time.Second+40*time.Microsecond))

	fakeOnly, _, _, _ := hub.snapshot(10, "", "", "fakeip", "A")
	if len(fakeOnly) != 1 || !fakeOnly[0].IsFakeIP || fakeOnly[0].Domain != "www.google.com" {
		t.Fatalf("expected 1 fakeip entry, got %+v", fakeOnly)
	}
}

func TestDNSQueryLogBridgeDedupAndToggle(t *testing.T) {
	tmp := t.TempDir()
	oldCfg := dnsQueryLogCfgPath
	dnsQueryLogCfgPath = filepath.Join(tmp, "dns-querylog.json")
	t.Cleanup(func() { dnsQueryLogCfgPath = oldCfg })

	hub := newDNSQueryLogHub()
	t0 := time.Date(2027, 1, 1, 3, 10, 0, 0, time.UTC)
	q := buildTestDNSQuery(0xabcd, "www.example.com", 1)
	r := buildTestDNSResponseWithCNAMEAndA(0xabcd, "www.example.com", "cdn.example.com", [4]byte{1, 2, 3, 4})

	// Simulate bridge + physical NIC delivering the same query & response twice within microseconds
	if !hub.recordQuery("192.168.0.58", 40001, q, t0) {
		t.Fatal("first query should return true (count once)")
	}
	if hub.recordQuery("192.168.0.58", 40001, q, t0.Add(20*time.Microsecond)) {
		t.Fatal("duplicate bridge/VLAN query should return false (must not double-count client)")
	}
	hub.recordResponse("192.168.0.58", 40001, r, t0.Add(80*time.Microsecond))
	hub.recordResponse("192.168.0.58", 40001, r, t0.Add(110*time.Microsecond))

	entries, total, _, _ := hub.snapshot(10, "", "", "", "")
	if total != 1 || len(entries) != 1 {
		t.Fatalf("expected bridge/VLAN duplicate packet to be deduped to 1 entry, got total=%d len=%d", total, len(entries))
	}
	if entries[0].ElapsedMs != 0.08 {
		t.Fatalf("expected elapsed based on earliest arrival (0.08ms), got %.2fms", entries[0].ElapsedMs)
	}

	// Same clientPort + txID but different domain must NOT be falsely deduped
	qDiff := buildTestDNSQuery(0xabcd, "other.example.com", 1)
	rDiff := buildTestDNSResponseWithCNAMEAndA(0xabcd, "other.example.com", "cdn2.example.com", [4]byte{9, 9, 9, 9})
	if !hub.recordQuery("192.168.0.58", 40001, qDiff, t0.Add(200*time.Millisecond)) {
		t.Fatal("different domain with same txID/port should be recorded")
	}
	hub.recordResponse("192.168.0.58", 40001, rDiff, t0.Add(201*time.Millisecond))
	_, totalWithDiff, _, _ := hub.snapshot(10, "", "", "", "")
	if totalWithDiff != 2 {
		t.Fatalf("different domain should not be deduped, got total=%d", totalWithDiff)
	}

	// Disable capture and persist
	if err := hub.setEnabled(false); err != nil {
		t.Fatalf("setEnabled(false) failed: %v", err)
	}
	q2 := buildTestDNSQuery(0xbcde, "disabled.example.com", 1)
	r2 := buildTestDNSResponseWithCNAMEAndA(0xbcde, "disabled.example.com", "cdn.example.com", [4]byte{5, 6, 7, 8})
	if hub.recordQuery("192.168.0.58", 40002, q2, t0.Add(time.Second)) {
		t.Fatal("disabled capture must return false on recordQuery")
	}
	hub.recordResponse("192.168.0.58", 40002, r2, t0.Add(time.Second+50*time.Microsecond))
	_, totalAfter, _, _ := hub.snapshot(10, "", "", "", "")
	if totalAfter != 2 {
		t.Fatalf("disabled capture must not record new entries, got total=%d", totalAfter)
	}

	// Verify config persistence on reload
	hub2 := newDNSQueryLogHub()
	hub2.ensureConfigLoaded()
	if hub2.enabled.Load() {
		t.Fatal("expected reloaded hub to preserve enabled=false from disk")
	}

	// Verify sniffer failure status visibility
	hub2.setSnifferStatus("failed", "CAP_NET_RAW missing")
	if hub2.snifferState != "failed" || hub2.snifferError != "CAP_NET_RAW missing" {
		t.Fatalf("unexpected sniffer status: %q %q", hub2.snifferState, hub2.snifferError)
	}

	// Verify corrupted config file fails closed (enabled=false)
	corruptPath := filepath.Join(tmp, "corrupt-querylog.json")
	if err := os.WriteFile(corruptPath, []byte("{bad json"), 0600); err != nil {
		t.Fatalf("write corrupt cfg: %v", err)
	}
	dnsQueryLogCfgPath = corruptPath
	hubCorrupt := newDNSQueryLogHub()
	hubCorrupt.ensureConfigLoaded()
	if hubCorrupt.enabled.Load() {
		t.Fatal("corrupted dns-querylog.json must fail-closed (enabled=false)")
	}
}
