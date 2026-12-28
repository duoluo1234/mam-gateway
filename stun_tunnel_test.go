package main

import (
	"encoding/binary"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func TestSTUNBindingRequestAndXorMappedParse(t *testing.T) {
	req, txID := buildSTUNBindingRequest()
	if len(req) != 20 {
		t.Fatalf("expected 20-byte request, got %d", len(req))
	}
	if binary.BigEndian.Uint16(req[0:2]) != stunMsgBindReq {
		t.Fatalf("unexpected msg type")
	}
	if binary.BigEndian.Uint32(req[4:8]) != stunMagicCookie {
		t.Fatalf("unexpected magic cookie")
	}

	// Build a synthetic RFC 5389 Binding Response with XOR-MAPPED-ADDRESS (203.0.113.42:54321)
	resp := make([]byte, 32)
	binary.BigEndian.PutUint16(resp[0:2], stunMsgBindResp)
	binary.BigEndian.PutUint16(resp[2:4], 12) // attr header (4) + value (8)
	binary.BigEndian.PutUint32(resp[4:8], stunMagicCookie)
	copy(resp[8:20], txID[:])
	// XOR-MAPPED-ADDRESS attribute
	binary.BigEndian.PutUint16(resp[20:22], stunAttrXorMap)
	binary.BigEndian.PutUint16(resp[22:24], 8)
	resp[24] = 0
	resp[25] = 0x01 // IPv4
	binary.BigEndian.PutUint16(resp[26:28], uint16(54321)^uint16(stunMagicCookie>>16))
	rawIP := net.IPv4(203, 0, 113, 42).To4()
	for i := 0; i < 4; i++ {
		resp[28+i] = rawIP[i] ^ resp[4+i]
	}

	gotIP, gotPort, err := parseSTUNBindingResponse(resp, txID)
	if err != nil {
		t.Fatalf("parseSTUNBindingResponse failed: %v", err)
	}
	if gotIP.String() != "203.0.113.42" || gotPort != 54321 {
		t.Fatalf("got %s:%d, want 203.0.113.42:54321", gotIP.String(), gotPort)
	}

	// Mismatched txID must be rejected
	var badTx [12]byte
	badTx[0] = txID[0] ^ 0xff
	if _, _, err := parseSTUNBindingResponse(resp, badTx); err == nil {
		t.Fatal("expected error for mismatched Transaction ID")
	}
}

func TestRenderSTUNWebhookBody(t *testing.T) {
	rule := STUNTunnelRule{Name: "回家入站", Protocol: "tcp"}
	def := renderSTUNWebhookBody("", rule, "1.2.3.4", 43210)
	if !strings.Contains(def, `"addr":"1.2.3.4:43210"`) || !strings.Contains(def, `"port":43210`) {
		t.Fatalf("unexpected default webhook body: %s", def)
	}
	custom := renderSTUNWebhookBody("new=#{addr} proto=#{proto} name=#{name}", rule, "1.2.3.4", 43210)
	if custom != "new=1.2.3.4:43210 proto=TCP name=回家入站" {
		t.Fatalf("unexpected custom webhook body: %s", custom)
	}
}

func TestValidateSTUNWebhookURL(t *testing.T) {
	if err := validateSTUNWebhookURL(""); err != nil {
		t.Fatalf("empty webhook url should be allowed: %v", err)
	}
	if err := validateSTUNWebhookURL("http://127.0.0.1:8080/hook"); err == nil {
		t.Fatal("loopback webhook url must be rejected")
	}
	if err := validateSTUNWebhookURL("ftp://example.com/hook"); err == nil {
		t.Fatal("non-http scheme must be rejected")
	}
}

func TestSTUNLiveProbe(t *testing.T) {
	if os.Getenv("MAM_LIVE_STUN_TEST") != "1" {
		t.Skip("set MAM_LIVE_STUN_TEST=1 to run live STUN probe")
	}
	nat := detectNATType()
	t.Logf("NAT_TEST: ok=%v type=%q punchable=%v ip=%s m1=%s(%s) m2=%s(%s) iface=%s err=%s",
		nat.OK, nat.NATType, nat.Punchable, nat.PublicIP, nat.Mapping1, nat.Server1, nat.Mapping2, nat.Server2, nat.PhysIface, nat.Error)

	// Start a tiny local HTTP echo target on 127.0.0.1:18899 so external client (e.g. Guangzhou) can verify real end-to-end TCP punch
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, "STUN_E2E_OK from=%s host=%s\n", r.RemoteAddr, os.Getenv("MAM_LIVE_TAG"))
	})
	srv := &http.Server{Addr: "127.0.0.1:18899", Handler: mux}
	go func() { _ = srv.ListenAndServe() }()
	defer srv.Close()

	tcpRule := STUNTunnelRule{ID: "live-tcp", Name: "live-tcp", Enabled: true, Protocol: "tcp", ListenPort: 15556, TargetAddr: "127.0.0.1:18899", KeepAliveSec: 25}
	udpRule := STUNTunnelRule{ID: "live-udp", Name: "live-udp", Enabled: true, Protocol: "udp", ListenPort: 15557, TargetAddr: "127.0.0.1:53", KeepAliveSec: 25}
	rTCP := startSTUNRunner(tcpRule)
	defer rTCP.stop()
	rUDP := startSTUNRunner(udpRule)
	defer rUDP.stop()
	time.Sleep(4 * time.Second)
	sTCP := rTCP.snapshot()
	sUDP := rUDP.snapshot()
	t.Logf("TCP_STUN: running=%v pub=%s err=%q beat=%s", sTCP.Running, sTCP.PublicAddr, sTCP.LastError, sTCP.LastBeatAt)
	t.Logf("UDP_STUN: running=%v pub=%s err=%q beat=%s", sUDP.Running, sUDP.PublicAddr, sUDP.LastError, sUDP.LastBeatAt)
	if sTCP.PublicAddr != "" {
		_ = os.WriteFile("/tmp/stun_tcp_pub.txt", []byte(sTCP.PublicAddr+"\n"), 0o644)
	}
	if os.Getenv("MAM_LIVE_HOLD_SEC") != "" {
		time.Sleep(15 * time.Second)
		sTCP2 := rTCP.snapshot()
		t.Logf("TCP_STUN_AFTER_EXT: rx=%d tx=%d conns=%d", sTCP2.RxBytes, sTCP2.TxBytes, sTCP2.ActiveConns)
	}
}
